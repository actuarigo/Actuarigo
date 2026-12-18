package period

// Carried groups and the node cache (VB01_7a; handoff 01 §4).
//
// groups.csv carries the reporting units from period to period. At New it
// is copied from the prior signed period (or, for a first period, from an
// opening groups import, the input "groups": the same columns, formed:
// initial allowed), and at each Run it is taken again from the prior's
// current close, so a successor re-run after a restatement reads the
// restated units. It is an input like any other (input:groups in
// inputs.csv, by hash); the grouping nodes assign over it (compile's
// carried table, in their keys) and the run writes the updated table back
// into the period's groups.csv.
//
// The node cache holds the portable outputs (compile.Portable) of keyed
// nodes a run computed, under <store>/nodes/<identity12>/<xx>/<key>.gob.gz
// (identity12 the binary identity's hash prefix, identityDir), so a re-run
// finds them by key (the graph's cached state); LCF and run nodes are found
// in the LCF store. It is a cache: an entry that cannot be read is a miss.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/gob"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// groupsRole is the carried groups.csv's role in inputs.csv.
const groupsRole = RoleInput + compile.GroupsRole

// readGroups reads a groups.csv (an empty table when the file is absent).
func readGroups(path string) (*projection.UnitTable, error) {
	fh, err := yamlx.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return projection.NewUnitTable(), nil
	}
	if err != nil {
		return nil, err
	}
	defer fh.Close()
	t, err := projection.ReadUnits(fh)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return t, nil
}

// writeGroups writes a groups.csv atomically.
func writeGroups(path string, t *projection.UnitTable) error {
	var b bytes.Buffer
	if err := projection.WriteUnits(&b, t); err != nil {
		return err
	}
	return yamlx.WriteFileAtomic(path, b.Bytes(), 0o644)
}

// priorGroups is the prior signed period's groups.csv, "" when the prior
// has none.
func (f *Folder) priorGroups(prior string) string {
	path := f.carriedGroupsFile(prior)
	if _, err := os.Stat(path); err != nil {
		return ""
	}
	return path
}

// carriedGroupsFile is where the prior signed period's groups.csv is,
// absolute, as the model's loader names every other input: a closes
// folder named relative to the working folder (period new -model
// projection.yaml) would otherwise record this input relative and the
// others absolute, and the inputs would share no folder (CommonRoot).
func (f *Folder) carriedGroupsFile(prior string) string {
	path := filepath.Join(f.signedDir(prior), GroupsFile)
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

// priorResults is the results folder (its node outputs, as signed) of the
// close a successor opens from (closeOf, last: the close its opening
// balances and carried groups come from): the prior's current close's,
// or while the prior is re-opened its last signed close's, kept by Reopen
// (SignedResultsFolder); "" for a first close or a close with none: what
// IFRS 17's onerous test reads of the prior close (compile.Inputs.PriorResults).
func (f *Folder) priorResults(prior string) string {
	if none(prior) {
		return ""
	}
	c, err := f.closeOf(prior, true)
	if err != nil || c.signed == "" {
		return ""
	}
	dirs := []string{filepath.Join(c.dir, ResultsFolder)}
	if c.dir == "" {
		dirs = []string{filepath.Join(f.openDir(prior), SignedResultsFolder), filepath.Join(f.signedDir(prior), SignedResultsFolder)}
	}
	for _, dir := range dirs {
		if _, err := os.Stat(dir); err == nil {
			return dir
		}
	}
	return ""
}

// PriorResults is the period's prior signed close's results folder, ""
// for none (compile.Inputs.PriorResults: the analysis of change's rungs
// read it as the close does).
func (p *Period) PriorResults() string { return p.f.priorResults(p.Meta.Prior) }

// priorClose is the close a successor's run opens from (VB01_11e): the
// prior's current close (its SIGNED, read from its signed folder), or,
// while the prior is open (re-opened), sign-interrupted or missing, its
// last signed close (the latest re-opening's: the SIGNED it replaced and
// the balances.csv and groups.csv blobs as signed, Reopening); none when it
// never signed. A run proceeds on any of them: with none, the opening is a
// requirement (why); only sign-off waits for the prior.
type priorClose struct {
	// signed is the close's SIGNED hash, "" for none.
	signed string
	// dir is the prior's signed folder for its current close, "" for a
	// last signed close or none.
	dir string
	// balances and groups are a last signed close's blobs ("" groups: the
	// prior carried none).
	balances, groups store.Hash
	// why is the opening's requirement when there is no close.
	why string
}

// closeOf is the prior's close: its current one, or with last its last
// signed close while it has no current one (Run); without last a prior with
// no current close has none (Verify: a signed period reproduces only on
// the close it was signed on, as signed now).
func (f *Folder) closeOf(prior string, last bool) (*priorClose, error) {
	notSigned := &priorClose{why: fmt.Sprintf("the prior period %s is not signed: its closing balances are not final (sign it, then run this period)", prior)}
	dir := f.signedDir(prior)
	h, err := readSigned(dir)
	if err != nil {
		return nil, err
	}
	if h != "" {
		if _, err := os.Stat(f.openDir(prior)); err != nil {
			return &priorClose{signed: h, dir: dir}, nil
		}
		// Two folders for the prior (an index finding): no current close.
	}
	if !last {
		return notSigned, nil
	}
	// Open (re-opened, or a re-open interrupted), sign-interrupted or
	// missing: the latest re-opening's close, if it recorded one.
	for _, d := range []string{f.openDir(prior), dir} {
		if _, err := os.Stat(filepath.Join(d, PeriodFile)); err != nil {
			continue
		}
		meta, err := readMeta(d)
		if err != nil {
			return nil, err
		}
		n := len(meta.History)
		if n == 0 {
			return notSigned, nil
		}
		r := meta.History[n-1]
		// A re-open interrupted before its history was written: the
		// latest entry is an older close.
		if s, err := readSigned(d); err != nil {
			return nil, err
		} else if s != "" && s != r.Signed {
			return notSigned, nil
		}
		if r.Signed == "" || r.Balances == "" {
			return notSigned, nil // a re-opening recorded before VB01_11e: no blobs
		}
		return &priorClose{signed: r.Signed, balances: r.Balances, groups: r.Groups}, nil
	}
	return notSigned, nil
}

// takeOpening takes the prior's close before a run (closeOf, last): its
// prior_signed ("" for none) and the carried groups.csv (its input row
// replaced, the file copied into the period; none when the close carries
// none or there is no close). A first period keeps the opening import it
// was created with.
func (p *Period) takeOpening(in []Input) ([]Input, *priorClose, error) {
	if p.Meta.Prior == "none" || p.Meta.Prior == "" {
		return in, nil, nil
	}
	c, err := p.f.closeOf(p.Meta.Prior, true)
	if err != nil {
		return nil, nil, err
	}
	p.Meta.PriorSigned = c.signed
	in = slices.DeleteFunc(slices.Clone(in), func(r Input) bool { return r.Role == groupsRole })
	var t *projection.UnitTable
	switch {
	case c.dir != "":
		if carried := p.f.priorGroups(p.Meta.Prior); carried != "" {
			hash, n, err := p.f.put(carried)
			if err != nil {
				return nil, nil, fmt.Errorf("carried groups %s: %w", carried, err)
			}
			in = append(in, Input{Role: groupsRole, File: carried, Hash: hash, Size: n})
			if t, err = readGroups(carried); err != nil {
				return nil, nil, err
			}
		}
	case c.groups != "":
		// The last signed close's groups.csv, named where it was signed.
		name := p.f.carriedGroupsFile(p.Meta.Prior)
		if t, err = p.f.blobGroups(c.groups, name); err != nil {
			return nil, nil, err
		}
		in = append(in, Input{Role: groupsRole, File: name, Hash: c.groups, Size: p.f.blobSize(c.groups)})
	}
	if t == nil {
		if err := os.Remove(filepath.Join(p.Dir, GroupsFile)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, nil, err
		}
	} else if err := writeGroups(filepath.Join(p.Dir, GroupsFile), t); err != nil {
		return nil, nil, err
	}
	if err := writeInputs(p.Dir, in); err != nil {
		return nil, nil, err
	}
	p.Meta.Inputs = map[string][]store.Hash{}
	for _, r := range in {
		p.Meta.Inputs[r.Role] = append(p.Meta.Inputs[r.Role], r.Hash)
	}
	return in, c, nil
}

// blobGroups reads a groups.csv blob (name for messages).
func (f *Folder) blobGroups(h store.Hash, name string) (*projection.UnitTable, error) {
	r, err := f.st.Open(h)
	if err != nil {
		return nil, fmt.Errorf("carried groups %s: %w", name, err)
	}
	defer r.Close()
	t, err := projection.ReadUnits(r)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	return t, nil
}

// blobSize is a blob's size in bytes (0 when it cannot be read).
func (f *Folder) blobSize(h store.Hash) int64 {
	info, err := os.Stat(f.st.Path(h))
	if err != nil {
		return 0
	}
	return info.Size()
}

// groupsAfter is the period's groups.csv after a run: the carried table
// (the materialized input:groups, none for an empty table) with every
// grouping node's rows put over it; nil when there is neither.
func groupsAfter(carried string, rep *rungraph.Report, own map[string]bool) (*projection.UnitTable, error) {
	t := projection.NewUnitTable()
	any := false
	if carried != "" {
		var err error
		if t, err = readGroups(carried); err != nil {
			return nil, err
		}
		any = true
	}
	for _, n := range rep.Nodes {
		if own != nil && !own[n.ID] {
			continue // a rung of the analysis of change's (VB01_11b)
		}
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*compile.Result)
		if !ok || r.Groups == nil {
			continue
		}
		any = true
		for _, row := range r.Groups {
			if err := t.Put(row); err != nil {
				return nil, fmt.Errorf("node %s: %w", n.ID, err)
			}
		}
	}
	if !any {
		return nil, nil
	}
	return t, nil
}

// nodeCache is the period's node cache in the run store folder.
type nodeCache struct {
	dir    string
	engine string
}

const nodeCacheFormat = 3

func (c nodeCache) identity() string {
	if c.engine != "" {
		return c.engine
	}
	return nodeCacheIdentity(Engine(""))
}

// cachedResult is a portable compile.Result as the cache holds it.
type cachedResult struct {
	FormatVersion         int
	Engine                string
	SolverReadback        *compile.SolverReadback
	CostOfCapitalReadback *compile.CostOfCapitalReadback
	Path                  []float64
	PathMonths            []int
	MonthlyPath           []float64
	PathNotComputed       string
	RunOffTerminals       []compile.RunOffTerminal
	Notes                 []string
	NotesPortable         bool
	Scalars               []runner.Scalar
	Scenarios             []int
	Bool                  *bool
	Snapshot              store.Hash
	Units                 map[string]map[string][]string
	Groups                []projection.UnitRow
	Grouped               bool // Groups is set, though maybe empty (gob drops empty slices)
	// A solve's (compile.SolveCarried), its scenarios' names, held amounts
	// kept scenarios and scenario reserves; a per-record reserve's records.
	Solve           *compile.CachedSolve
	ScenarioNames   []string
	Held            map[string]float64
	ScenarioScalars []runner.Scalar
	Records         []compile.RecordValue
	ReserveCells    []compile.ScenarioReserve // ScenarioReserves
}

// identityDirLen is the length of the identity folder's name: a hex prefix
// of the identity's SHA-256.
const identityDirLen = 12

// identityDir is the folder of this identity's entries: binaries of other
// identities (the CLI and the GUI) keep theirs side by side, never evicting
// each other's; each entry still records its identity, checked by Get.
func identityDir(identity string) string {
	sum := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(sum[:])[:identityDirLen]
}

// path is a key's entry, <dir>/<identity12>/<xx>/<key>.gob.gz.
func (c nodeCache) path(key store.Hash) string {
	return filepath.Join(c.dir, identityDir(c.identity()), string(key[:2]), string(key)+".gob.gz")
}

// Get is the output stored under key; a miss when absent or unreadable.
func (c nodeCache) Get(key store.Hash) (*compile.Result, bool) {
	if len(key) < 2 || c.identity() == "" {
		return nil, false
	}
	fh, err := yamlx.Open(c.path(key))
	if err != nil {
		return nil, false
	}
	defer fh.Close()
	zr, err := gzip.NewReader(fh)
	if err != nil {
		return nil, false
	}
	var cr cachedResult
	if err := gob.NewDecoder(io.LimitReader(zr, yamlx.MaxInFlightBytes)).Decode(&cr); err != nil {
		return nil, false
	}
	if cr.FormatVersion != nodeCacheFormat || cr.Engine != c.identity() {
		return nil, false
	}
	out := &compile.Result{SolverReadback: cr.SolverReadback, CostOfCapitalReadback: cr.CostOfCapitalReadback, Scalars: cr.Scalars, Scenarios: cr.Scenarios, Bool: cr.Bool, Snapshot: cr.Snapshot,
		Units: cr.Units, Groups: cr.Groups, Path: cr.Path, PathMonths: cr.PathMonths, MonthlyPath: cr.MonthlyPath, PathNotComputed: cr.PathNotComputed, RunOffTerminals: cr.RunOffTerminals, Notes: cr.Notes, NotesPortable: cr.NotesPortable,
		Solve: cr.Solve.Outcome(), ScenarioNames: cr.ScenarioNames, Held: cr.Held, ScenarioScalars: cr.ScenarioScalars, Records: cr.Records, ScenarioReserves: cr.ReserveCells}
	if cr.Grouped && out.Groups == nil {
		out.Groups = []projection.UnitRow{}
	}
	return out, true
}

// sweep removes the entries whose key keep rejects, under every identity's
// folder (<identity12>/<xx>/<key>.gob.gz) and the old flat layout
// (<xx>/<key>.gob.gz), and returns how many and their bytes (retention's
// SweepNodes, VB01_13b); the tmp folder and anything else is left alone. A
// missing cache is nothing to sweep.
func (c nodeCache) sweep(keep func(store.Hash) bool) (removed int, bytes int64, err error) {
	top, err := os.ReadDir(c.dir)
	if os.IsNotExist(err) {
		return 0, 0, nil
	}
	if err != nil {
		return 0, 0, err
	}
	shard := func(dir string) error {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			key, ok := strings.CutSuffix(e.Name(), ".gob.gz")
			if !ok || e.IsDir() || keep(store.Hash(key)) {
				continue
			}
			info, err := e.Info()
			if err != nil {
				return err
			}
			if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
				return err
			}
			removed++
			bytes += info.Size()
		}
		return nil
	}
	for _, d := range top {
		if !d.IsDir() {
			continue
		}
		switch len(d.Name()) {
		case 2:
			if err := shard(filepath.Join(c.dir, d.Name())); err != nil {
				return removed, bytes, err
			}
		case identityDirLen:
			shards, err := os.ReadDir(filepath.Join(c.dir, d.Name()))
			if err != nil {
				return removed, bytes, err
			}
			for _, sh := range shards {
				if sh.IsDir() && len(sh.Name()) == 2 {
					if err := shard(filepath.Join(c.dir, d.Name(), sh.Name())); err != nil {
						return removed, bytes, err
					}
				}
			}
		}
	}
	return removed, bytes, nil
}

// put stores the portable outputs of the keyed nodes a run computed.
func (c nodeCache) put(rep *rungraph.Report) error {
	if c.identity() == "" {
		return nil
	}
	for _, n := range rep.Nodes {
		if n.State != rungraph.Done || n.Key == "" {
			continue
		}
		out, ok := rep.Output(n.ID)
		if !ok {
			continue
		}
		r, ok := out.(*compile.Result)
		if !ok || !compile.Portable(r) {
			continue
		}
		wr, commit, abort, err := yamlx.CreateAtomic(filepath.Join(c.dir, "tmp"))
		if err != nil {
			return err
		}
		zw := gzip.NewWriter(wr)
		err = gob.NewEncoder(zw).Encode(cachedResult{FormatVersion: nodeCacheFormat, Engine: c.identity(), SolverReadback: r.SolverReadback, CostOfCapitalReadback: r.CostOfCapitalReadback, Scalars: r.Scalars, Scenarios: r.Scenarios, Bool: r.Bool, Snapshot: r.Snapshot,
			Units: r.Units, Groups: r.Groups, Grouped: r.Groups != nil, Path: r.Path, PathMonths: r.PathMonths, MonthlyPath: r.MonthlyPath, PathNotComputed: r.PathNotComputed, RunOffTerminals: r.RunOffTerminals, Notes: r.Notes, NotesPortable: r.NotesPortable,
			Solve: compile.CarrySolve(r.Solve), ScenarioNames: r.ScenarioNames, Held: r.Held, ScenarioScalars: r.ScenarioScalars, Records: r.Records, ReserveCells: r.ScenarioReserves})
		if err == nil {
			err = zw.Close()
		}
		if err == nil {
			dst := c.path(n.Key)
			if err = os.MkdirAll(filepath.Dir(dst), 0o755); err == nil {
				err = commit(dst)
			}
		}
		abort()
		if err != nil {
			return fmt.Errorf("node cache, %s: %w", n.ID, err)
		}
	}
	return nil
}
