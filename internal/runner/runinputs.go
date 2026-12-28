package runner

import (
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// runInputs are the files a run read, for run_inputs.csv: which exact
// inputs produced the outputs. Each is recorded once, with its role (the
// first it is recorded under), in the order the run loaded them. They are
// collected from what the loaders return (the files each names, read and
// extends), never from the GUI's own reads during the run. A nil
// *runInputs records nothing (Check).
//
// Every file a run opens goes through yamlx.Open or yamlx.ReadFile; the
// runner's tests check, on every run, that the record lists exactly the
// files the run opened (verifyInputs).
type runInputs struct {
	mu    sync.Mutex
	files []inputFile
	at    map[string]int // by absolute path: the index in files
	// notes are rows on how the run went, after the program's: role and
	// text (in the file column), such as the asset pool's earned rate's
	// passes (earnedrate.go).
	notes [][3]string
	// unopened are files recorded that the run did not open (by absolute
	// path): a line written from the LCF store reads no in-force file
	// (notOpened); verifyInputs does not look for their opening.
	unopened map[string]bool
	// solves are the earned rate solve's rows, one per scenario (and
	// sensitivity × scenario) solved, for earned_rate_solve.csv
	// (earnedrate.go).
	solves []earnedSolve
	// absent are the columns formats name that the run's files lack, as
	// read (absentcolumns.go; root only).
	absent []absentRecord

	// parent and scope make a view (scoped): what the view records goes to
	// the parent's record, and is also attributed to the scope, for the
	// manifest (manifest.go). A root has neither.
	parent *runInputs
	scope  string
	// reads are, by scope, the paths recorded under it (root only).
	reads map[string]map[string]bool
	// scenarioNums are the scenarios the run projected, and sensLines the
	// lines each sensitivity re-projects (root only).
	scenarioNums []int
	sensLines    map[string][]string
	// keys are the LCF keys of the lines' results (root only, keyResult):
	// by sensitivity, line and scenario, and by sensitivity and line alone
	// (the last recorded), for the manifest's key and reused.
	keys map[resultAt]resultKey
	// final is the record as run_inputs.csv wrote it, each file with its
	// hash (root only, set by write).
	final []inputFile
}

// inputFile is one row of run_inputs.csv; sha is "" until known (a hash
// the run already computed, or the one write computes). read is set when
// the file was hashed as the run read it (addRead): its size and time then,
// which write records whatever the file has become since.
type inputFile struct {
	role, path, sha string
	read            *fileRead
}

// fileRead is a file's size, modification time and SHA-256 when read.
type fileRead struct {
	size int64
	mod  time.Time
}

func newRunInputs() *runInputs {
	return &runInputs{at: map[string]int{}, reads: map[string]map[string]bool{}}
}

// root is the record a view writes to.
func (r *runInputs) root() *runInputs {
	if r != nil && r.parent != nil {
		return r.parent
	}
	return r
}

// scoped returns a view that records into r and attributes what it
// records to scope (a manifest scope, see manifest.go).
func (r *runInputs) scoped(scope string) *runInputs {
	if r == nil {
		return nil
	}
	return &runInputs{parent: r.root(), scope: scope}
}

// setScenarios records the scenarios the run projected.
func (r *runInputs) setScenarios(nums []int) {
	if r = r.root(); r == nil {
		return
	}
	r.mu.Lock()
	r.scenarioNums = slices.Clone(nums)
	r.mu.Unlock()
}

// setSensitivityLines records the lines a sensitivity re-projects.
func (r *runInputs) setSensitivityLines(name string, lines []string) {
	if r = r.root(); r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.sensLines == nil {
		r.sensLines = map[string][]string{}
	}
	r.sensLines[name] = slices.Clone(lines)
}

// resultAt names a line's result for keyResult: its sensitivity ("" for
// the base run), line, and scenario (-1 for any).
type resultAt struct {
	sens, line string
	scenario   int
}

// resultKey is a line's result's LCF key, and whether it was served from
// the store (on disk or in memory) rather than projected.
type resultKey struct {
	key    string
	reused bool
}

// keyResult records the LCF key of a line's result under the sensitivity
// sens ("" for the base run) on scenario (0 for a line reading none), and
// whether it was reused. A later record of the same result (the earned
// rate solve's next pass) replaces it.
func (r *runInputs) keyResult(sens, line string, scenario int, key string, reused bool) {
	if r = r.root(); r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.keys == nil {
		r.keys = map[resultAt]resultKey{}
	}
	v := resultKey{key: key, reused: reused}
	r.keys[resultAt{sens, line, scenario}] = v
	r.keys[resultAt{sens, line, -1}] = v
}

// add records the file at path under role, unless it is recorded already:
// "" and none name no file, and neither does a built-in layout.
func (r *runInputs) add(role, path string) {
	r.addHashed(role, path, "")
}

// addHashed records a file as add does, with its SHA-256 when the run
// already has it ("" for none).
func (r *runInputs) addHashed(role, path, sha string) {
	r.addFile(role, path, sha, nil)
}

// addRead records a file as add does, with its size, time and SHA-256 as
// they are now, when the run has just read it: a file edited later in the
// run is recorded as the run read it, so Home calls the run out of date.
func (r *runInputs) addRead(role, path string) {
	path = strings.TrimSpace(path)
	if r == nil || path == "" || path == "none" || layout.Builtin(path) {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	root := r.root()
	root.mu.Lock()
	i, ok := root.at[path]
	done := ok && root.files[i].read != nil
	root.mu.Unlock()
	if done {
		r.addFile(role, path, "", nil)
		return
	}
	st, err := os.Stat(path)
	if err != nil {
		r.addFile(role, path, "", nil)
		return
	}
	sha, err := fileSHA256(path)
	if err != nil {
		r.addFile(role, path, "", nil)
		return
	}
	r.addFile(role, path, sha, &fileRead{size: st.Size(), mod: st.ModTime()})
}

func (r *runInputs) addFile(role, path, sha string, read *fileRead) {
	path = strings.TrimSpace(path)
	if r == nil || path == "" || path == "none" || layout.Builtin(path) {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	scope := r.scope
	r = r.root()
	r.mu.Lock()
	defer r.mu.Unlock()
	if scope != "" {
		if r.reads[scope] == nil {
			r.reads[scope] = map[string]bool{}
		}
		r.reads[scope][path] = true
	}
	if i, ok := r.at[path]; ok {
		if read != nil && r.files[i].read == nil {
			r.files[i].sha, r.files[i].read = sha, read
		} else if r.files[i].sha == "" {
			r.files[i].sha = sha
		}
		return
	}
	r.at[path] = len(r.files)
	r.files = append(r.files, inputFile{role: role, path: path, sha: sha, read: read})
}

// notOpened marks a recorded file the run did not open, as recorded: the
// in-force file of a line written from the LCF store.
func (r *runInputs) notOpened(path string) {
	if r = r.root(); r == nil {
		return
	}
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.unopened == nil {
		r.unopened = map[string]bool{}
	}
	r.unopened[path] = true
}

// note records a row on how the run went: role, and the text in the file
// column.
func (r *runInputs) note(role, text string) {
	r.noteHash(role, text, "")
}

// noteHash records a row on how the run went: role, the text in the file
// column and a hash in the sha256 column (a line written from the LCF
// store: lcf_reused, the line, its key's hash).
func (r *runInputs) noteHash(role, text, sha string) {
	if r = r.root(); r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.notes = append(r.notes, [3]string{role, text, sha})
}

// addAll records each of paths under role.
func (r *runInputs) addAll(role string, paths []string) {
	for _, p := range paths {
		r.add(role, p)
	}
}

// basis records a liability assumptions file, the bases it extends, and
// the files it read: scenario files and their data, and tables.
func (r *runInputs) basis(b *assumptions.Basis) {
	if b == nil {
		return
	}
	for _, p := range b.SourceFiles {
		r.addRead("assumptions", p)
	}
	for _, f := range b.InputFiles {
		role := "table"
		if strings.Contains(f.Key, "_scenarios") {
			role = "scenarios"
		}
		r.addRead(role, f.Path)
	}
}

// write writes run_inputs.csv into dir: the program (the build's stamp,
// buildstamp), when the run started and finished (RFC 3339, UTC, in the
// file column), the notes on how the run went (note), then each file with
// its size, modification time (RFC 3339, UTC) and SHA-256, in the order
// recorded. A file hashed as the run read it
// (addRead) is recorded as it was then; another's hash is the one the run
// computed, or its contents'.
func (r *runInputs) write(dir string, rec runRecord) error {
	if r == nil || dir == "" {
		return nil
	}
	r.mu.Lock()
	files, notes := slices.Clone(r.files), slices.Clone(r.notes)
	r.mu.Unlock()
	var final []inputFile
	f, err := createOutput(filepath.Join(dir, "run_inputs.csv"))
	if err != nil {
		return err
	}
	w := csv.NewWriter(f)
	w.Write([]string{"role", "file", "size_bytes", "modified", "sha256"})
	w.Write([]string{"program", rec.program, "", "", ""})
	w.Write([]string{"started", rec.startedText(), "", "", ""})
	w.Write([]string{"finished", rec.finishedText(), "", "", ""})
	for _, n := range notes {
		w.Write([]string{n[0], n[1], "", "", n[2]})
	}
	for _, in := range files {
		st, err := os.Stat(in.path)
		if err == nil && in.sha == "" {
			in.sha, err = fileSHA256(in.path)
		}
		if err != nil {
			f.Abort()
			return fmt.Errorf("run_inputs.csv: %w", err)
		}
		size, mod := st.Size(), st.ModTime()
		if in.read != nil {
			size, mod = in.read.size, in.read.mod
		}
		w.Write([]string{in.role, in.path, strconv.FormatInt(size, 10), mod.UTC().Format(time.RFC3339), in.sha})
		final = append(final, in)
	}
	r.mu.Lock()
	r.final = final
	r.mu.Unlock()
	return flushClose(w, f)
}

// fileSHA256 is the hex SHA-256 of the file's contents.
func fileSHA256(path string) (string, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// verifyInputs, set by the runner's tests (TestMain), makes every run check
// its record against the files it opened (yamlx.SetOpenHook): a run that
// opened a file it does not record, or records one it did not open (but
// the run file, read before the run), fails. The runner's tests run one at
// a time, so a run sees only its own opens.
var verifyInputs bool

// watchInputs starts watching the files a run opens when verifyInputs is
// set; check, called when the run has finished, compares them with r.
func watchInputs(r *runInputs) (check func() error, stop func()) {
	if !verifyInputs {
		return func() error { return nil }, func() {}
	}
	var mu sync.Mutex
	opened := map[string]bool{}
	stop = yamlx.SetOpenHook(func(path string) {
		if abs, err := filepath.Abs(path); err == nil {
			path = abs
		}
		mu.Lock()
		opened[path] = true
		mu.Unlock()
	})
	check = func() error {
		mu.Lock()
		defer mu.Unlock()
		r.mu.Lock()
		defer r.mu.Unlock()
		var errs []string
		for p := range opened {
			if _, ok := r.at[p]; !ok {
				errs = append(errs, "opened, not recorded: "+p)
			}
		}
		for _, f := range r.files {
			if !opened[f.path] && f.role != "run" && !r.unopened[f.path] {
				errs = append(errs, "recorded ("+f.role+"), not opened: "+f.path)
			}
		}
		if len(errs) == 0 {
			return nil
		}
		slices.Sort(errs)
		return fmt.Errorf("run_inputs.csv: %s", strings.Join(errs, "; "))
	}
	return check, stop
}

// recordLines records what load read for the lines: each line's reserve
// and nonforfeiture bases, treaty files and ledger, with the tables they
// read (lineFiles).
func (sh shared) recordLines(lines []projection.Line) {
	if sh.inputs == nil {
		return
	}
	for _, l := range lines {
		r := sh.lineIn(l.Name)
		for _, f := range sh.lineFiles(l.Name) {
			r.addHashed(f.role, f.path, f.sha)
		}
	}
}

// lineFile is a file a line's result reads, beside its liability basis:
// its run_inputs.csv role, path and SHA-256 when the loader has it ("" for
// none). treaty marks a treaty file or a table a treaty reads (a run
// without treaties, Options.Gross, reads none).
type lineFile struct {
	role, path, sha string
	treaty          bool
}

// lineFiles are the files load read for the line, in the order
// run_inputs.csv records them (recordLines): the files its reserve method
// reads (us_stat: the legacy settings file and its tables), its
// nonforfeiture basis and the tables it reads, each treaty file (every
// joined file and the files each extends) and the tables it reads, the
// tables its allowance overrides read, and its ledger. The line's LCF key
// holds each (lcfKey).
func (sh shared) lineFiles(line string) []lineFile {
	var out []lineFile
	if rb := sh.resBasis[line]; rb != nil {
		files := rb.InputFiles()
		for _, role := range []string{"valuation_basis", "rate_table", "table"} {
			for _, p := range files[role] {
				out = append(out, lineFile{role: role, path: p})
			}
		}
	}
	if nf := sh.nfBasis[line]; nf != nil {
		out = append(out, lineFile{role: "nonforfeiture", path: nf.SourceFile, sha: nf.SourceSHA256})
		for _, p := range nf.TableFiles() {
			out = append(out, lineFile{role: "table", path: p})
		}
	}
	if ts := sh.treaties[line]; ts != nil {
		files := ts.Joined
		if files == nil {
			files = []*reinsurance.Treaties{ts}
		}
		for _, f := range files {
			for _, p := range f.SourceFiles {
				out = append(out, lineFile{role: "reinsurance", path: p, treaty: true})
			}
			for _, p := range f.TableFiles {
				out = append(out, lineFile{role: "table", path: p, treaty: true})
			}
		}
		for _, p := range ts.OverrideTables {
			out = append(out, lineFile{role: "table", path: p, treaty: true})
		}
	}
	if led := sh.ledgers[line]; led != nil {
		out = append(out, lineFile{role: "ledger", path: led.Path})
	}
	return out
}

// recordFinancials records the statements' files: the financials file and
// its bases, and its asset portfolio's files.
func (sh shared) recordFinancials() {
	r, cfg := sh.companyIn(), sh.finCfg
	if r == nil || cfg == nil {
		return
	}
	r.addAll("financials", cfg.SourceFiles)
	r.addAll("table", cfg.TableFiles) // nier's table by projection year
	r.recordAssets(cfg.Assets)
}

// recordAssets records an asset config's files: its interest rate
// scenarios, then its pool's (portfolio assumptions, holdings and cash
// flow files with their layouts, the strategy and its universe, the
// tables). Nothing for nil.
func (r *runInputs) recordAssets(a *assets.Config) { poolFiles(a, r.addHashed) }

// poolFiles calls each with every file the pool a read: its role in
// run_inputs.csv, its path and its SHA-256 when the pool hashed it ("" when
// not).
func poolFiles(a *assets.Config, each func(role, path, sha string)) {
	if a == nil {
		return
	}
	all := func(role string, paths []string) {
		for _, p := range paths {
			each(role, p, "")
		}
	}
	if ir := a.InterestRates; ir != nil {
		each("scenarios", ir.LayoutFile, ir.LayoutSHA256)
		each("scenarios", ir.DataFile, ir.DataSHA256)
	}
	file := func(f assets.FileInfo) {
		role := "holdings"
		if f.Role == "universe" {
			role = "universe"
		}
		each(role, f.File, f.SHA256)
		each("layout", f.Layout, "")
		all("table", f.Tables)
	}
	for _, p := range a.Pool.Portfolios {
		all("portfolio", p.Assumptions.SourceFiles)
		all("table", p.Assumptions.TableFiles)
		for _, c := range p.Classes { // the classes' files are the portfolio's assumptions too (the AoC's non_economic rung, its scalar shift)
			all("portfolio", c.Assumptions.SourceFiles)
			all("table", c.Assumptions.TableFiles)
		}
		for _, f := range p.Files {
			file(f)
		}
	}
	if s := a.Pool.Strategy; s != nil {
		all("strategy", s.SourceFiles)
		all("table", s.TableFiles)
		if s.Universe != nil {
			file(*s.Universe)
		}
	}
	all("table", a.TableFiles())
}

// recordRecords records where a line's records come from (recordFiles).
func (sh shared) recordRecords(line projection.Line, layout *projection.InforceLayout, plan *Plan) {
	r := sh.lineIn(line.Name)
	if r == nil {
		return
	}
	for _, f := range recordFiles(line, layout, plan) {
		if f.role == "table" {
			r.addRead(f.role, f.path)
		} else {
			r.add(f.role, f.path)
		}
	}
}

// recordFiles are the files a line's records come from, in the order
// run_inputs.csv records them: its layout and in-force file, or its
// sales plan's layout, the plan (with the files it extends), cells and
// their layout. The line's LCF key holds each (lcfKey).
func recordFiles(line projection.Line, layout *projection.InforceLayout, plan *Plan) []lineFile {
	var out []lineFile
	if plan == nil {
		out = []lineFile{{role: "layout", path: layout.SourceFile}, {role: "inforce", path: line.Inforce}}
		if line.FundByDepositYear != "" {
			out = append(out, lineFile{role: "fund_by_deposit_year", path: line.FundByDepositYear})
		}
	} else {
		out = []lineFile{{role: "layout", path: line.InforceLayout}}
		for _, p := range plan.Sources {
			out = append(out, lineFile{role: "new_business", path: p})
		}
		out = append(out, lineFile{role: "new_business", path: plan.CellsFile}, lineFile{role: "layout", path: layout.SourceFile})
		if plan.Inherited != "" {
			out = append(out, lineFile{role: "inforce", path: plan.Inherited}) // what the cells inherit (inherit.go)
		}
	}
	// The effective layout (including a sales plan's cells layout) has
	// already dropped fields the basis overrides.
	for _, path := range assets.DerivedFiles(layout.Layout) {
		out = append(out, lineFile{role: "table", path: path})
	}
	return out
}

// recordOverrides records a sensitivity's override files, before their
// loaders record what they read (each under its own role): the lines'
// assumptions and plans, all_lines, financials, the portfolios' and
// all_portfolios. A strategy file is the pool's (recordFinancials).
func (sh shared) recordOverrides(s Sensitivity) {
	r := sh.inputs.scoped(sensitivityScope(s.Name))
	if r == nil {
		return
	}
	for _, name := range s.LineOrder {
		r.add("override", s.Lines[name])
		r.add("override", s.Plans[name])
	}
	r.add("override", s.AllLines)
	r.add("override", s.Financials)
	for _, name := range s.PortfolioOrder {
		r.add("override", s.Portfolios[name])
	}
	r.add("override", s.AllPortfolios)
}
