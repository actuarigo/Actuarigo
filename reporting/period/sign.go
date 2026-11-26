package period

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/goccy/go-yaml"
)

func yamlMarshal(v any) ([]byte, error) { return yaml.Marshal(v) }

// afterRename, set by a test, is called between the rename of <date>.tmp/
// to <date>/ and the write of SIGNED; an error stops Sign there, as a
// crash would.
var afterRename func() error

// Sign signs an open period off: refused while a requirement is open or a
// node failed or was skipped for a failure (nodes a gate turned off are
// fine). It writes period.yaml's signed, computes the period hash, renames
// <date>.tmp/ to <date>/, then writes SIGNED holding the hash (atomic).
// A period whose sign-off was interrupted (renamed, no SIGNED) is
// completed by signing again. Nothing is updated in place after SIGNED.
// Retention runs after (VB01_4a); its error is returned with the period
// signed.
func (p *Period) Sign(by string) error {
	by = strings.TrimSpace(by)
	if by == "" {
		return errors.New("sign-off needs the name of who signs")
	}
	if !p.Open() {
		h, err := p.Signed()
		if err != nil {
			return err
		}
		if h != "" {
			return fmt.Errorf("period %s is signed already", p.Date)
		}
		// Sign-off interrupted between the rename and SIGNED: complete it.
		return p.finish(by)
	}
	if err := p.signReady(); err != nil {
		return err
	}
	return p.finish(by)
}

type signUnavailable struct {
	diagnostic error
	reason     string
}

func (e signUnavailable) Error() string { return e.diagnostic.Error() }

// signReady is shared by Sign and its read-only action readback.
func (p *Period) signReady() error {
	if err := p.reopenInterrupted(); err != nil {
		return err
	}
	open, failed, err := p.Waiting()
	if err != nil {
		return err
	}
	if len(open) > 0 || len(failed) > 0 {
		var parts []string
		if len(open) > 0 {
			parts = append(parts, fmt.Sprintf("%d requirement(s) open (%s)", len(open), open[0]))
		}
		if len(failed) > 0 {
			parts = append(parts, fmt.Sprintf("%d node(s) failed or skipped (%s)", len(failed), failed[0]))
		}
		reason := "Some results are unavailable. Update the inputs and run this period before signing."
		if items := noEntityItems(open); len(items) > 0 && len(failed) == 0 {
			// The one thing open is items in no entity: name them (ST1a).
			verb := "is"
			if len(items) > 1 {
				verb = "are"
			}
			reason = fmt.Sprintf("%s %s in no entity, so this period does not value %s. Give %s an entity on Structure › Mapping, then run this period before signing.",
				itemList(items), verb, pick(len(items) > 1, "them", "it"), pick(len(items) > 1, "them", "it"))
		}
		return signUnavailable{diagnostic: fmt.Errorf("sign-off waits: %s; see %s", strings.Join(parts, "; "), filepath.Join(p.Dir, RequirementsFile)), reason: reason}
	}
	// Sign-off waits for the prior (VB01_11e): it must be signed now, on
	// the close this run opened from. A run on an open prior (on its last
	// signed close, or with no close) waits for it to sign, then a re-run;
	// a re-opened or restated prior leaves this run's opening stale.
	if prior := p.Meta.Prior; !none(prior) {
		c, err := p.f.closeOf(prior, false)
		if err != nil {
			return err
		}
		switch {
		case c.signed == "":
			return fmt.Errorf("sign-off waits: the prior period %s is not signed: sign it off, then re-run this period on its close", prior)
		case c.signed != p.Meta.PriorSigned:
			return fmt.Errorf("sign-off waits: the prior period %s has been re-opened or restated since this run: re-run this period", prior)
		}
	}
	signed := p.f.signedDir(p.Date)
	if _, err := os.Stat(signed); err == nil {
		return fmt.Errorf("%s exists: period %s was signed before; re-open it to restate", signed, p.Date)
	}
	return nil
}

// finish signs: period.yaml's signed, the hash, the rename, SIGNED, then
// retention.
func (p *Period) finish(by string) error {
	p.Meta.Signed = &Signature{At: p.f.o.time().Format("2006-01-02T15:04:05Z"), By: by}
	if err := p.writeMeta(); err != nil {
		return err
	}
	// Balances close: the run's closing rows become balances.csv (a
	// period with no balances writes has the header alone).
	if err := p.closeBalances(); err != nil {
		return err
	}
	for _, d := range []string{filepath.Join(p.Dir, WorkFolder), filepath.Join(p.Dir, ResultsFolder, ".tmp")} {
		if err := os.RemoveAll(d); err != nil {
			return err
		}
	}
	hash, err := Hash(p.Dir)
	if err != nil {
		return err
	}
	if p.Open() {
		signed := p.f.signedDir(p.Date)
		if err := os.Rename(p.Dir, signed); err != nil {
			return err
		}
		p.Dir = signed
		if afterRename != nil {
			if err := afterRename(); err != nil {
				return err
			}
		}
	}
	if err := yamlx.WriteFileAtomic(filepath.Join(p.Dir, SignedFile), []byte(hash+"\n"), 0o644); err != nil {
		return err
	}
	if err := p.f.retain(); err != nil {
		return fmt.Errorf("period %s is signed; retention: %w", p.Date, err)
	}
	return nil
}

// retain applies the default retention policy (VB01_4a) over the periods
// folder: monthly detail kept for the open periods and the last signed;
// the LCF entries and node cache entries only older signed periods
// reference swept (VB01_13b, Q78 and Q81), unless a projection output
// folder's run_manifest.yaml names them (Options.Projections, as Protect).
//
// The store is the model's, shared by every valuation (EB2a §4): the
// periods retention sees are every valuation's closes, each valuation's its
// own chain (rungraph.PeriodRef.Chain), so what another valuation's open
// close or last signed close references is kept. A store another
// projection file's closes also ran on (sharedWith, OT2d) is not swept:
// one line in the log says why, and the sign-off stands.
func (f *Folder) retain() error {
	others, err := f.sharedWith()
	if err != nil {
		return err
	}
	if len(others) > 0 {
		fmt.Fprintf(f.o.log(), "retention: nothing swept from the run store %s: it also holds the results of the closes of %s in the same folder, which this model's retention cannot see\n",
			f.StoreDir, strings.Join(others, ", "))
		return nil
	}
	dirs, err := f.chains()
	if err != nil {
		return err
	}
	var refs []rungraph.PeriodRef
	for _, dir := range dirs {
		list, err := listIn(dir)
		if err != nil {
			return err
		}
		for _, s := range list {
			d, err := time.Parse(time.DateOnly, s.Date)
			if err != nil {
				continue
			}
			stored, err := readStored(s.Dir)
			if err != nil {
				return err
			}
			refs = append(refs, rungraph.PeriodRef{Dir: s.Dir, Date: d, Signed: s.State == StateSigned, Chain: dir, Stored: stored})
		}
	}
	var protect []store.Hash
	for _, dir := range f.o.Projections {
		m, err := runner.ReadManifest(dir)
		if err != nil {
			return fmt.Errorf("projection output %s, whose stored results retention keeps: %w", dir, err)
		}
		protect = append(protect, m.Hashes()...)
	}
	storeDir := f.StoreDir
	_, err = rungraph.Retain(rungraph.RetainPolicy{
		Protect:    protect,
		SweepLCF:   func(keep func(store.Hash) bool) (int, int64, error) { return runner.SweepLCF(storeDir, keep) },
		SweepNodes: nodeCache{dir: filepath.Join(storeDir, "nodes")}.sweep,
	}, refs, f.st)
	return err
}

// What to do with an interrupted period.
const (
	noteSignInterrupted   = "sign-off interrupted: sign again"
	noteReopenInterrupted = "re-open interrupted: re-open again to complete it"
)

// The states of a period folder, as List reads them (the index, Scan,
// adds needs_rerun).
const (
	StateDraft       = "draft"       // <date>.tmp/, never run
	StateOpen        = "open"        // <date>.tmp/, run
	StateSigned      = "signed"      // <date>/ with SIGNED
	StateInterrupted = "interrupted" // <date>/ without SIGNED (sign again), or <date>.tmp/ with SIGNED (re-open again)
	StateNeedsRerun  = "needs_rerun" // signed, on a prior close since restated or re-opened (Scan only, computed)
)

// Summary is one period as List reads it.
type Summary struct {
	Date, Label, State, Dir string
	Note                    string // what to do, for an interrupted sign-off
}

// List reads the periods folder: each period's date, label and state, by
// date. It reads period.yaml and SIGNED only.
func (f *Folder) List() ([]Summary, error) { return listIn(f.Dir) }

// chains are the closes folders of every valuation of the model, the
// folder's own first: retention's periods (EB2a §4.2). A valuation file
// that does not load is an error: retention never sweeps without seeing
// every valuation.
func (f *Folder) chains() ([]string, error) {
	out := []string{f.Dir}
	if f.model == "" {
		return out, nil
	}
	set, err := projection.LoadSettings(f.model)
	if err != nil {
		return nil, fmt.Errorf("the model's valuations: %w", err)
	}
	for _, v := range set.Reporting {
		setup, err := reporting.LoadSetup(v.File, v.Name)
		if err != nil {
			return nil, fmt.Errorf("valuation %s: %w", v.Name, err)
		}
		if !slices.Contains(out, setup.Periods) {
			out = append(out, setup.Periods)
		}
	}
	return out, nil
}

// listIn is List of the closes folder folder.
func listIn(folder string) ([]Summary, error) {
	entries, err := os.ReadDir(folder)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []Summary
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		date, open := strings.CutSuffix(name, openSuffix)
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			continue
		}
		dir := filepath.Join(folder, name)
		meta, err := readMeta(dir)
		if err != nil {
			return nil, err
		}
		s := Summary{Date: date, Label: meta.Label, Dir: dir}
		switch {
		case open:
			s.State = StateDraft
			if _, err := os.Stat(filepath.Join(dir, ResultsFolder)); err == nil {
				s.State = StateOpen
			}
			// Re-open interrupted between the rename and SIGNED's removal.
			if h, err := readSigned(dir); err != nil {
				return nil, err
			} else if h != "" {
				s.State, s.Note = StateInterrupted, noteReopenInterrupted
			}
		default:
			h, err := readSigned(dir)
			if err != nil {
				return nil, err
			}
			s.State = StateSigned
			if h == "" {
				s.State, s.Note = StateInterrupted, noteSignInterrupted
			}
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Date < out[j].Date || out[i].Date == out[j].Date && out[i].Dir < out[j].Dir
	})
	return out, nil
}

// Verified is what Verify compared.
type Verified struct {
	Files  int      // the signed period's result files compared
	Differ []string // the files that do not reproduce, "" when all do
}

// Verify re-runs a signed period from its blobs in a scratch folder, with
// no LCF store (every line projects), and compares every result file and
// requirements.yaml to the byte. It is refused when the folder no longer
// hashes to its SIGNED, or when this engine is not the one it was signed
// with: a re-run on another version is a new run, never the signed one.
func (f *Folder) Verify(ctx context.Context, date string) (*Verified, error) {
	p, err := f.Get(date)
	if err != nil {
		return nil, err
	}
	signed, err := p.Signed()
	if err != nil {
		return nil, err
	}
	if p.Open() || signed == "" {
		return nil, fmt.Errorf("period %s is not signed: only a signed period is verified", date)
	}
	h, err := Hash(p.Dir)
	if err != nil {
		return nil, err
	}
	if h != signed {
		return nil, fmt.Errorf("period %s has changed since sign-off: its files hash to %s, its SIGNED says %s", date, h, signed)
	}
	if now := Engine(f.o.Version); p.Meta.Engine != now {
		return nil, fmt.Errorf("signed with %s; this is %s: a re-run on a newer version is a new run, never the signed one", p.Meta.Engine, now)
	}
	inputs, err := p.Inputs()
	if err != nil {
		return nil, err
	}
	scratch, err := os.MkdirTemp("", "actuarigo-verify-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	op, err := f.opening(p.Meta, inputs, nil)
	if err != nil {
		return nil, err
	}
	// A prior re-opened or restated since sign-off: its close as signed
	// then is gone, so the balances reads are not computed (a period that
	// reads no balances still verifies).
	restated := ""
	if p.Meta.PriorSigned != "" && op.priorSigned != p.Meta.PriorSigned {
		restated = fmt.Sprintf("period %s was signed on the %s close as it was then (SIGNED %s); that period has been re-opened or restated since: re-run and re-sign this period on the new close", date, p.Meta.Prior, p.Meta.PriorSigned)
		op = &opening{key: op.key, why: restated, from: op.from}
	}
	ex, err := f.execute(ctx, p, scratch, p.Meta, inputs, "", op)
	if err != nil {
		return nil, err
	}
	differ, n, err := sameFiles(filepath.Join(p.Dir, ResultsFolder), filepath.Join(scratch, ResultsFolder))
	if err != nil {
		return nil, err
	}
	// A node the run pruned (only cached nodes read it) has its key and
	// no values: the re-run's values for that key reproduce it.
	differ = verifyPruned(differ, filepath.Join(p.Dir, ResultsFolder), ex.rep)
	body, err := ex.req.bytes()
	if err != nil {
		return nil, err
	}
	was, err := yamlx.ReadFile(filepath.Join(p.Dir, RequirementsFile))
	if err != nil {
		return nil, err
	}
	if !bytes.Equal(was, body) {
		differ = append(differ, RequirementsFile)
	}
	if bal, err := yamlx.ReadFile(filepath.Join(p.Dir, BalancesFile)); err != nil || !bytes.Equal(bal, balancesBytes(ex.balances)) {
		differ = append(differ, BalancesFile)
	}
	// The analysis of change (VB01_11b): in both or neither, to the byte.
	mv, errM := yamlx.ReadFile(filepath.Join(p.Dir, MovementsFile))
	if errM != nil && !errors.Is(errM, os.ErrNotExist) {
		return nil, errM
	}
	files := n + 2
	if errM == nil {
		files++
	}
	if (errM == nil) != (ex.movements != nil) || !bytes.Equal(mv, ex.movements) {
		differ = append(differ, MovementsFile)
	}
	// A signed close from before close results were written has no file
	// to reproduce; when present the result is verified byte for byte.
	savedResults, savedErr := yamlx.ReadFile(filepath.Join(p.Dir, CloseResultsFile))
	if savedErr == nil {
		files++
		recomputed, recomputeErr := yamlx.ReadFile(filepath.Join(scratch, CloseResultsFile))
		if recomputeErr != nil || !bytes.Equal(savedResults, recomputed) {
			differ = append(differ, CloseResultsFile)
		}
	} else if !errors.Is(savedErr, os.ErrNotExist) {
		return nil, savedErr
	}
	// The units the run assigned (VB01_7a).
	ga, errA := yamlx.ReadFile(filepath.Join(p.Dir, GroupsFile))
	gb, errB := yamlx.ReadFile(filepath.Join(scratch, GroupsFile))
	if errors.Is(errA, os.ErrNotExist) != errors.Is(errB, os.ErrNotExist) || !bytes.Equal(ga, gb) {
		differ = append(differ, GroupsFile)
	}
	// Name the node of each results file that differs.
	nodes := map[string]string{}
	for _, n := range ex.rep.Nodes {
		nodes[rungraph.FileName(n.ID)] = n.ID
	}
	for i, d := range differ {
		name, rest, _ := strings.Cut(d, " ")
		base, ok := strings.CutSuffix(name, ".scalars.yaml")
		if !ok {
			base, ok = strings.CutSuffix(name, ".scenarios.csv")
		}
		if id, found := nodes[base]; ok && found {
			differ[i] = "node " + id + ": " + name
			if rest != "" {
				differ[i] += " " + rest
			}
		}
	}
	v := &Verified{Files: files, Differ: differ}
	if len(differ) > 0 {
		err := fmt.Errorf("period %s does not reproduce: %d file(s) differ (%s)", date, len(differ), strings.Join(differ, ", "))
		if restated != "" {
			err = fmt.Errorf("%w: %s", err, restated)
		}
		return v, err
	}
	return v, nil
}

// closeBalances writes an open period's balances.csv from its run's
// closing rows (balances.run.csv), the header alone when the run wrote
// none. A period whose sign-off was interrupted has it already.
func (p *Period) closeBalances() error {
	path := filepath.Join(p.Dir, BalancesFile)
	draft := filepath.Join(p.Dir, balancesRun)
	if _, err := os.Stat(draft); err == nil {
		return os.Rename(draft, path)
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	return yamlx.WriteFileAtomic(path, balancesBytes(nil), 0o644)
}

// noEntityItems are the items the open requirements say are in no entity,
// each once, in order; nil when any open requirement is another kind.
func noEntityItems(open []string) []string {
	var out []string
	for _, o := range open {
		item, ok := compile.NoEntityItem(o)
		if !ok {
			return nil
		}
		if !slices.Contains(out, item) {
			out = append(out, item)
		}
	}
	return out
}

// itemList is "a", "a and b" or "a, b and c".
func itemList(xs []string) string {
	if len(xs) < 2 {
		return strings.Join(xs, "")
	}
	return strings.Join(xs[:len(xs)-1], ", ") + " and " + xs[len(xs)-1]
}

// pick is a when cond, else b.
func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
