package aoc

import (
	"bytes"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/goccy/go-yaml"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// entry is one file of an input set: its roles and its blob.
type entry struct {
	roles []string
	hash  store.Hash
}

func (e entry) has(roles []InputRole) bool {
	for _, r := range roles {
		if slices.Contains(e.roles, string(r)) {
			return true
		}
	}
	return false
}

// InputSet is a valuation's inputs: each file by its path relative to the
// inputs' common folder, with its roles and its blob in the store. The
// ladder aligns earlier and later layouts before combining their inputs.
type InputSet struct {
	files map[string]entry
}

// setOf is a period's inputs as a set (the opening balances import aside:
// the balances runtime reads it, not the model), and its common folder.
func setOf(inputs []period.Input) (InputSet, string, error) {
	var paths []string
	for _, in := range inputs {
		if in.Role != period.RoleOpening {
			paths = append(paths, in.File)
		}
	}
	root, err := period.CommonRoot(paths)
	if err != nil {
		return InputSet{}, "", err
	}
	s := InputSet{files: map[string]entry{}}
	for _, in := range inputs {
		if in.Role == period.RoleOpening {
			continue
		}
		rel, err := filepath.Rel(root, in.File)
		if err != nil {
			return InputSet{}, "", err
		}
		e := s.files[rel]
		if e.hash != "" && e.hash != in.Hash {
			return InputSet{}, "", fmt.Errorf("input %s is in the snapshot twice with different contents", in.File)
		}
		e.hash = in.Hash
		if !slices.Contains(e.roles, in.Role) {
			e.roles = append(e.roles, in.Role)
		}
		s.files[rel] = e
	}
	return s, root, nil
}

// alignInputs places the model folder at dir in the ladder's shared
// layout. Each input remains at the same relative path from its recorded
// projection folder, including shared files above that folder.
func alignInputs(set InputSet, mf files, dir string) (InputSet, files, error) {
	from := filepath.Dir(mf.projection)
	if from == dir {
		return set, mf, nil
	}
	move := func(path string) (string, error) {
		rel, err := filepath.Rel(from, path)
		if err != nil {
			return "", err
		}
		dst := filepath.Join(dir, rel)
		if !filepath.IsLocal(dst) {
			return "", fmt.Errorf("input %s is outside the ladder's snapshot", path)
		}
		return dst, nil
	}
	out := InputSet{files: make(map[string]entry, len(set.files))}
	for _, path := range set.paths() {
		dst, err := move(path)
		if err != nil {
			return InputSet{}, files{}, err
		}
		out.files[dst] = set.files[path]
	}
	for _, path := range []*string{&mf.projection, &mf.nonforfeiture, &mf.financials} {
		if *path != "none" {
			dst, err := move(*path)
			if err != nil {
				return InputSet{}, files{}, err
			}
			*path = dst
		}
	}
	return out, mf, nil
}

func (s InputSet) clone() InputSet {
	out := InputSet{files: make(map[string]entry, len(s.files))}
	for k, v := range s.files {
		out.files[k] = entry{roles: slices.Clone(v.roles), hash: v.hash}
	}
	return out
}

// with is s with the files of the roles replaced by from's: every file of
// s with one of the roles dropped, every file of from with one added.
func (s InputSet) with(roles []InputRole, from InputSet) InputSet {
	out := s.clone()
	for rel, e := range out.files {
		if e.has(roles) {
			delete(out.files, rel)
		}
	}
	for rel, e := range from.files {
		if e.has(roles) {
			out.files[rel] = entry{roles: slices.Clone(e.roles), hash: e.hash}
		}
	}
	return out
}

// withNew is s with each file of from that has the role and whose path s
// does not hold put in; a path s holds keeps s's file.
func (s InputSet) withNew(role string, from InputSet) InputSet {
	out := s.clone()
	for rel, e := range from.files {
		if _, ok := out.files[rel]; !ok && slices.Contains(e.roles, role) {
			out.files[rel] = entry{roles: slices.Clone(e.roles), hash: e.hash}
		}
	}
	return out
}

// only is s's files with one of the roles.
func (s InputSet) only(roles ...string) InputSet {
	out := InputSet{files: map[string]entry{}}
	for rel, e := range s.files {
		for _, r := range roles {
			if slices.Contains(e.roles, r) {
				out.files[rel] = entry{roles: slices.Clone(e.roles), hash: e.hash}
				break
			}
		}
	}
	return out
}

// over is s with each of files put in at its path.
func (s InputSet) over(files map[string]entry) InputSet {
	out := s.clone()
	for rel, e := range files {
		out.files[rel] = entry{roles: slices.Clone(e.roles), hash: e.hash}
	}
	return out
}

// holdingsLayouts is s with the files at paths (the holdings' layouts)
// read as holdings, not as layouts: once the expected rung rolled the
// holdings, their layout is the rolled one until a rung takes the holdings
// (experience_asset), never with the in-force layouts.
func (s InputSet) holdingsLayouts(paths []string) InputSet {
	out := s.clone()
	for _, p := range paths {
		e, ok := out.files[p]
		if !ok {
			continue
		}
		e.roles = slices.DeleteFunc(e.roles, func(r string) bool { return r == "layout" })
		if !slices.Contains(e.roles, "holdings") {
			e.roles = append(e.roles, "holdings")
		}
		out.files[p] = e
	}
	return out
}

// paths are the set's files in order.
func (s InputSet) paths() []string {
	out := make([]string, 0, len(s.files))
	for rel := range s.files {
		out = append(out, rel)
	}
	sort.Strings(out)
	return out
}

// Hash is the set's identity: each file's path, roles and blob.
func (s InputSet) Hash() store.Hash {
	h := sha256.New()
	for _, rel := range s.paths() {
		e := s.files[rel]
		roles := slices.Clone(e.roles)
		sort.Strings(roles)
		fmt.Fprintf(h, "%s\x00%s\x00%s\n", filepath.ToSlash(rel), strings.Join(roles, ","), e.hash)
	}
	return store.Hash(hex.EncodeToString(h.Sum(nil)))
}

// role are the set's paths with role, in order.
func (s InputSet) role(role string) []string {
	var out []string
	for _, rel := range s.paths() {
		if slices.Contains(s.files[rel].roles, role) {
			out = append(out, rel)
		}
	}
	return out
}

// Differs are the roles whose files differ between a and b (a file in one
// only, or with another blob), in order.
func Differs(a, b InputSet) []InputRole {
	seen := map[string]bool{}
	note := func(e entry) {
		for _, r := range e.roles {
			seen[r] = true
		}
	}
	for rel, e := range a.files {
		if f, ok := b.files[rel]; !ok || f.hash != e.hash {
			note(e)
			if ok {
				note(f)
			}
		}
	}
	for rel, e := range b.files {
		if _, ok := a.files[rel]; !ok {
			note(e)
		}
	}
	out := make([]InputRole, 0, len(seen))
	for r := range seen {
		out = append(out, InputRole(r))
	}
	slices.Sort(out)
	return out
}

// materialize writes the set into dir, each file a copy read through the
// store (which checks the bytes against the hash), never a link.
func (s InputSet) materialize(st *store.Store, dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return err
	}
	tmp := filepath.Join(dir, ".tmp")
	for _, rel := range s.paths() {
		e := s.files[rel]
		dst := filepath.Join(dir, rel)
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			return err
		}
		if err := copyBlob(st, e.hash, tmp, dst); err != nil {
			return fmt.Errorf("input %s: %w", rel, err)
		}
	}
	return os.RemoveAll(tmp)
}

func copyBlob(st *store.Store, h store.Hash, tmp, dst string) error {
	r, err := st.Open(h)
	if err != nil {
		return err
	}
	defer r.Close()
	w, commit, abort, err := yamlx.CreateAtomic(tmp)
	if err != nil {
		return err
	}
	defer abort()
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	return commit(dst)
}

// months is the whole months from the prior's date to the period's, both
// YYYY-MM-DD (month ends: 2026-03-31 to 2026-06-30 is 3).
func months(prior, date string) (int, error) {
	a, err := time.Parse(time.DateOnly, prior)
	if err != nil {
		return 0, err
	}
	b, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return 0, err
	}
	n := (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
	if n <= 0 {
		return 0, fmt.Errorf("the prior period %s is not before %s", prior, date)
	}
	return n, nil
}

// put stores body as a blob.
func put(st *store.Store, body []byte) (store.Hash, error) {
	h, _, err := st.Put(bytes.NewReader(body))
	return h, err
}

// rolled is the rolled snapshot of the prior's base run at the period's
// date (runner.Model.RollWith, VB01_3e/4d/11d/12b), as files of an input set
// at the paths the prior's model reads them from, with the roles of the
// files they replace, stored as blobs by hash: each line's in-force file
// and layout; the company's holdings and their layout; the portfolio files
// with their default scalars shifted. The market snapshot and the interest
// scenarios are the prior's as they are (keepMarket, CL6). Notes say, per
// role, what was rolled and what was kept.
type rolled struct {
	files map[string]entry
	// inforce are each line's in-force path in the set, and the rolled
	// file's bytes, for the new business rung.
	inforce map[string]string
	bodies  map[string][]byte
	// holdingsLayouts are the paths of the holdings layouts the roll
	// replaced: they move with the holdings, not the in-force layouts.
	holdingsLayouts     []string
	lineLayouts         map[string]string // lines whose shared layout rolled differently: their own rolled layout's path
	rolledAssetEdits    map[rolledClassKey]rolledClassEdit
	actualAssetEdits    map[rolledClassKey]rolledClassEdit
	emptyAssetFiles     map[string]bool
	generatedAssetFiles map[string]bool
	actualHoldings      map[string]bool     // prior destinations proved compatible with actual topology
	builtinHoldings     map[string]bool     // prior holdings files read through a built-in layout: never rolled
	actualCash          map[string]bool     // standalone segments with unchanged membership
	cashFields          map[string][]string // standalone cash fields actually rolled, by structure file
	notes               []string
}

// rollIn is what roll reads: the prior's model loaded from its
// materialized inputs (dir), its input set, the period's model, the months
// between the two and the period's date.
type rollIn struct {
	prior, current *runner.Model
	set, curSet    InputSet
	dir, curDir    string
	t              int
	date           time.Time
}

// roll writes the prior's rolled snapshot at month t under out
// (runner.Model.RollWith with HoldingsOptional: the one call a plan's
// source: rolled snapshot makes too, through Model.Roll) and maps it onto
// the prior's input paths.
func roll(st *store.Store, in rollIn, out string) (*rolled, error) {
	t, dir := in.t, in.dir
	ro, err := in.prior.RollWith(t, out, runner.RollOptions{HoldingsOptional: true, HeldAssets: true, AssetClasses: true})
	if err != nil {
		return nil, fmt.Errorf("the expected rung: %w", err)
	}
	r := &rolled{files: map[string]entry{}, inforce: map[string]string{}, bodies: map[string][]byte{}}
	r.prepareAssetTransition(in)
	rel := func(p string) (string, error) {
		x, err := filepath.Rel(dir, p)
		if err != nil || x == ".." || strings.HasPrefix(x, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("the expected rung: %s is outside the prior's snapshot", p)
		}
		return x, nil
	}
	add := func(path string, body []byte, roles ...string) error {
		h, err := put(st, body)
		if err != nil {
			return err
		}
		if e, ok := r.files[path]; ok && e.hash != h {
			return fmt.Errorf("the expected rung: two lines share %s and roll it differently: give each line its own file", path)
		}
		r.files[path] = entry{roles: roles, hash: h}
		return nil
	}
	note := func(format string, a ...any) { r.notes = append(r.notes, fmt.Sprintf(format, a...)) }
	date := in.date.Format(time.DateOnly)

	var lines []string
	for _, l := range in.prior.Lines() {
		if l.Inforce == "" {
			continue // a new business line: nothing in force at the prior's date
		}
		if l.InforceLayout == "" {
			return nil, fmt.Errorf("the expected rung: line %s reads the built-in layout: name a layout file", l.Name)
		}
		rl := ro.Line(l.Name)
		if rl == nil {
			return nil, fmt.Errorf("the expected rung: line %s: no rolled in-force", l.Name)
		}
		ip, lp, err := rolledPaths(in, l, rel)
		if err != nil {
			return nil, err
		}
		if err := add(ip, rl.Inforce, "inforce"); err != nil {
			return nil, err
		}
		if err := r.addLayout(st, in.set, l.Name, lp, rl.Layout, add); err != nil {
			return nil, err
		}
		r.inforce[l.Name], r.bodies[l.Name] = ip, rl.Inforce
		lines = append(lines, l.Name)
	}
	if len(lines) > 0 {
		note("inforce, layout: lines %s rolled %d months to %s (runner.RollSnapshot)", strings.Join(lines, ", "), t, date)
	}

	r.keepMarket(in, ro, rel, note)
	if err := r.rollHoldings(st, in, out, ro, rel, add, note); err != nil {
		return nil, err
	}
	if err := r.shiftPortfolios(in, add, note); err != nil {
		return nil, err
	}
	return r, nil
}

type (
	addFunc  func(path string, body []byte, roles ...string) error
	noteFunc func(format string, a ...any)
)

// keepMarket notes that the prior's market snapshot and interest scenario
// files stay as they are on the expected rung (CL6): its curves as quoted,
// read as at the period's date (a close reads its curves file as at its own
// date, EB2a §3.5), not rolled to their forwards. The economic steps then
// move by the change in the market inputs between the two closes, and by 0
// where a curve, a parameter or a scenario file is the prior's.
func (r *rolled) keepMarket(in rollIn, ro *runner.Rolled, rel func(string) (string, error), note noteFunc) {
	date := in.date.Format(time.DateOnly)
	if paths := in.set.role(period.RoleInput + "market"); len(paths) > 0 {
		note("input:market: kept the prior's %s: its curves as quoted, read at %s; they move on the economic steps", paths[0], date)
	}
	if ro.Scenarios != nil {
		lp, err := rel(in.prior.Settings().InterestRates.LayoutFile)
		if err != nil {
			lp = in.prior.Settings().InterestRates.LayoutFile
		}
		note("scenarios: kept the prior's %s from its month 0, read at %s; they move on the economic steps", lp, date)
	}
}

// rollHoldings replaces the prior's holdings file and its layout with the
// company's holdings at month t (runner.Model.RollWith's
// rolled/assets/), when the pool reads one holdings file through a layout
// file of record bond_holdings, at the same paths in the period's model.
// What it cannot map is kept, with a note naming why; the rolled cash has
// no file in the model to replace (the statements' opening cash is a
// balance: the opening liabilities plus initial_surplus less the
// holdings), so it is noted.
func (r *rolled) rollHoldings(st *store.Store, in rollIn, out string, ro *runner.Rolled, rel func(string) (string, error), add addFunc, note noteFunc) error {
	if len(ro.Segments) > 0 {
		return r.rollSegments(st, in, ro, rel, add, note)
	}
	files := in.prior.AssetFiles()
	var holdings []assets.FileInfo
	other := 0
	var names []string
	for _, f := range files {
		switch f.Role {
		case "holdings":
			holdings = append(holdings, f)
			if p, err := rel(f.File); err == nil {
				names = append(names, p)
			} else {
				names = append(names, f.File)
			}
		case "cashflows":
			other++
		}
	}
	if len(holdings) == 0 {
		return nil
	}
	kept := func(format string, a ...any) {
		note("holdings: kept the prior's %s: %s", strings.Join(names, ", "), fmt.Sprintf(format, a...))
	}
	adir := filepath.Join(out, "rolled", "assets")
	hf, lf, cf := assets.RolledHoldingsFiles(in.t)
	if errors.Is(ro.HoldingsRefused, runner.ErrBuiltinLayoutRoll) {
		r.noteBuiltin(names, note)
		return nil
	}
	if ro.HoldingsRefused != nil {
		kept("the holdings do not roll: %v", ro.HoldingsRefused)
		return nil
	}
	if _, err := os.Stat(filepath.Join(adir, hf)); err != nil {
		kept("the rolled snapshot rolls the holdings of statements on the asset portfolio (investment_income: asset_portfolio) only")
		return nil
	}
	cash, err := yamlx.ReadFile(filepath.Join(adir, cf))
	if err != nil {
		return err
	}
	_, c, _ := strings.Cut(strings.TrimSpace(string(cash)), "\n")
	note("cash: not applied: the model reads no cash file (the statements' opening cash is the opening liabilities plus initial_surplus less the holdings); the rolled cash at month %d is %s", in.t, c)
	var records []string
	for _, f := range assets.RolledRecordFiles(in.t) {
		if _, err := os.Stat(filepath.Join(adir, f.File)); err == nil {
			records = append(records, f.Record+" ("+f.File+")")
		}
	}
	h := holdings[0]
	switch {
	case len(records) > 0:
		// AM4a: scheduled, callable, mortgage or structured holdings roll as
		// records of their own, beside the bond holdings file.
		kept("the rolled holdings are in more than one file (%s beside %s), and the model's holdings are replaced one file for one: name the rolled files in asset_portfolios", strings.Join(records, ", "), hf)
		return nil
	case len(holdings) > 1:
		kept("the pool reads %d holdings files and the rolled holdings are one file", len(holdings))
		return nil
	case other > 0:
		kept("the pool reads external cash flows: the rolled external holdings and their cash flows (rolled/assets/external_*) are not mapped onto the model's files yet")
		return nil
	case layout.Builtin(h.Layout):
		r.noteBuiltin(names, note)
		return nil
	case h.Record != "bond_holdings":
		kept("its layout reads %s records, not bond_holdings", h.Record)
		return nil
	}
	hp, err := rel(h.File)
	if err != nil {
		return err
	}
	lp, err := rel(h.Layout)
	if _, ok := in.set.files[lp]; err != nil || !ok {
		kept("its layout %s is not a file of the snapshot: the rolled holdings need theirs", h.Layout)
		return nil
	}
	if cur := in.current.AssetFiles(); !sameHoldings(cur, in.curDir, hp, lp) {
		kept("the period's model reads its holdings from another file or layout")
		return nil
	}
	hb, err := yamlx.ReadFile(filepath.Join(adir, hf))
	if err != nil {
		return err
	}
	lb, err := yamlx.ReadFile(filepath.Join(adir, lf))
	if err != nil {
		return err
	}
	if err := add(hp, hb, "holdings"); err != nil {
		return err
	}
	if err := add(lp, lb, "holdings"); err != nil {
		return err
	}
	r.holdingsLayouts = append(r.holdingsLayouts, lp)
	note("holdings: %s and its layout %s replaced by the company's holdings at month %d (runner.RollSnapshot)", hp, lp, in.t)
	return nil
}

// sameHoldings reports whether the period's pool reads one holdings file,
// at hp through the layout lp (paths relative to dir).
func sameHoldings(files []assets.FileInfo, dir, hp, lp string) bool {
	n := 0
	for _, f := range files {
		if f.Role != "holdings" {
			continue
		}
		n++
		a, err1 := filepath.Rel(dir, f.File)
		b, err2 := filepath.Rel(dir, f.Layout)
		if err1 != nil || err2 != nil || a != hp || b != lp {
			return false
		}
	}
	return n == 1
}

// shiftPortfolios shifts each portfolio file's
// defaults.scalar_by_projection_year by the whole years in t (shiftScalars).
func (r *rolled) shiftPortfolios(in rollIn, add addFunc, note noteFunc) error {
	for _, p := range in.set.role("portfolio") {
		body, err := yamlx.ReadFile(filepath.Join(in.dir, p))
		if err != nil {
			return err
		}
		shifted, what, err := shiftScalars(body, in.t)
		if err != nil {
			return fmt.Errorf("the expected rung: %s: %w", p, err)
		}
		if what == "" {
			continue
		}
		if shifted != nil {
			if err := add(p, shifted, slices.Clone(in.set.files[p].roles)...); err != nil {
				return err
			}
		}
		note("portfolio: %s's defaults.scalar_by_projection_year %s", p, what)
	}
	return nil
}

// shiftScalars is a portfolio (or legacy asset) file's body with its
// defaults.scalar_by_projection_year seen from month t: the vector from
// year t/12 + 1 on (the last year's scalar holds after, as the engine reads
// it). A by-year vector shifts by whole years: the shift is exact when t is
// a whole number of years or the vector is constant from that year on, and
// otherwise the months past the whole years are not shifted, which what
// says. what is "" when the file has no such vector; shifted is nil when
// nothing changes. The file is written again from its parsed keys (its
// comments are not kept).
func shiftScalars(body []byte, t int) (shifted []byte, what string, err error) {
	var doc yaml.MapSlice
	if err := yamlx.Unmarshal(body, &doc, yaml.UseOrderedMap()); err != nil {
		return nil, "", err
	}
	di := slices.IndexFunc(doc, func(it yaml.MapItem) bool { return it.Key == "defaults" })
	if di < 0 {
		return nil, "", nil
	}
	defs, ok := doc[di].Value.(yaml.MapSlice)
	if !ok {
		return nil, "", nil
	}
	si := slices.IndexFunc(defs, func(it yaml.MapItem) bool { return it.Key == "scalar_by_projection_year" })
	if si < 0 {
		return nil, "", nil
	}
	list, ok := defs[si].Value.([]any)
	var vals []float64
	for _, v := range list {
		switch x := v.(type) {
		case uint64:
			vals = append(vals, float64(x))
		case int64:
			vals = append(vals, float64(x))
		case float64:
			vals = append(vals, x)
		default:
			ok = false
		}
	}
	if !ok || len(vals) == 0 {
		return nil, "kept: it is not a list of numbers (an operator or a base's), so it is not shifted", nil
	}
	k := t / 12
	constant := true
	for _, v := range vals[min(k, len(vals)-1):] {
		constant = constant && v == vals[len(vals)-1]
	}
	exact := t%12 == 0 || constant
	from := min(k, len(vals)-1)
	switch {
	case from == 0 && exact:
		return nil, "kept: it reads the same seen from month " + fmt.Sprint(t), nil
	case from == 0:
		return nil, fmt.Sprintf("kept: a by-year vector shifts by whole years and month %d is not one, so year 1's scalar still applies for %d months too many", t, t%12), nil
	}
	defs[si].Value = list[from:]
	doc[di].Value = defs
	out, err := yaml.Marshal(doc)
	if err != nil {
		return nil, "", err
	}
	if exact {
		return out, fmt.Sprintf("shifted %d years (month %d)", from, t), nil
	}
	return out, fmt.Sprintf("shifted %d years: a by-year vector shifts by whole years, so the %d months past them are not shifted", from, t%12), nil
}

// rolledPaths are where a line's rolled in-force and its layout go: the
// line's in-force file and layout as the period's model names them, since
// the rungs that read the rolled snapshot run on the period's model. A
// close that gives the line's in-force under a new file name (a dated name
// each close) so reads the same records as one that keeps the name. A
// line the period's model lacks, or gives no in-force, keeps the prior's
// paths; so does a layout the period's model does not name.
func rolledPaths(in rollIn, l projection.Line, rel func(string) (string, error)) (string, string, error) {
	inside := func(p string) (string, error) {
		x, err := filepath.Rel(in.curDir, p)
		if err != nil || x == ".." || strings.HasPrefix(x, ".."+string(filepath.Separator)) {
			return "", fmt.Errorf("the expected rung: %s is outside the period's snapshot", p)
		}
		return x, nil
	}
	if in.current != nil {
		for _, c := range in.current.Lines() {
			if c.Name != l.Name || c.Inforce == "" {
				continue
			}
			ip, err := inside(c.Inforce)
			if err != nil {
				return "", "", err
			}
			if c.InforceLayout == "" {
				lp, err := rel(l.InforceLayout)
				return ip, lp, err
			}
			lp, err := inside(c.InforceLayout)
			return ip, lp, err
		}
	}
	ip, err := rel(l.Inforce)
	if err != nil {
		return "", "", err
	}
	lp, err := rel(l.InforceLayout)
	return ip, lp, err
}

// newIssues is the rolled in-force of each line with the period's records
// issued after the prior's date appended (rows as the period's in-force
// file has them), stored as blobs at the lines' in-force paths. A line
// whose rolled file's columns are not its in-force file's (the roll moved a
// field to a column) keeps the rolled records alone, with a note. With
// leaveOut (a basis that leaves the records the in-force reader rejects out
// of the close: IFRS 17) a rejected row is passed over, never a new issue;
// otherwise it stops the rung.
func newIssues(st *store.Store, r *rolled, current *runner.Model, curDir string, prior time.Time, leaveOut bool) (map[string]entry, []string, int, error) {
	files := map[string]entry{}
	var notes []string
	count := 0
	for _, l := range current.Lines() {
		ip, ok := r.inforce[l.Name]
		if !ok || l.Inforce == "" {
			continue
		}
		if x, err := filepath.Rel(curDir, l.Inforce); err != nil || x != ip {
			return nil, nil, 0, fmt.Errorf("the new business rung: line %s reads %s in this period but its rolled in-force is at %s", l.Name, x, ip)
		}
		lay, err := projection.LoadInforceLayout(l.InforceLayout)
		if err != nil {
			return nil, nil, 0, err
		}
		header, rows, err := newRows(l, lay, prior, leaveOut)
		if err != nil {
			return nil, nil, 0, fmt.Errorf("the new business rung: line %s: %w", l.Name, err)
		}
		if len(rows) == 0 {
			continue
		}
		body := r.bodies[l.Name]
		rh, err := firstRow(body, lay.Layout.Delimiter)
		if err != nil {
			return nil, nil, 0, err
		}
		if !slices.Equal(rh, header) {
			// The rolled file added columns (VB01_13b, Q90): each new
			// record is laid onto the rolled file's columns, its own values
			// under their names and the added columns blank (the field
			// absent: as the record reads), so a new issue is never
			// dropped. A column of the in-force file the rolled file lacks
			// cannot be carried, and is said.
			if lost := extra(header, rh); len(lost) > 0 {
				notes = append(notes, fmt.Sprintf("the new business rung: line %s's rolled file lacks the in-force file's columns %s: its %d new issues are added without them", l.Name, strings.Join(lost, ", "), len(rows)))
			}
			rows = onColumns(rows, header, rh)
		}
		var b bytes.Buffer
		b.Write(body)
		if len(body) > 0 && body[len(body)-1] != '\n' {
			b.WriteByte('\n')
		}
		w := csv.NewWriter(&b)
		w.Comma = lay.Layout.Delimiter
		if err := w.WriteAll(rows); err != nil {
			return nil, nil, 0, err
		}
		h, err := put(st, b.Bytes())
		if err != nil {
			return nil, nil, 0, err
		}
		files[ip] = entry{roles: []string{"inforce"}, hash: h}
		count += len(rows)
	}
	return files, notes, count, nil
}

// onColumns lays rows (with columns from) onto the columns to: each value
// under its column's name, blank where from has no such column.
func onColumns(rows [][]string, from, to []string) [][]string {
	at := make([]int, len(to))
	for j, c := range to {
		at[j] = slices.Index(from, c)
	}
	out := make([][]string, len(rows))
	for i, r := range rows {
		row := make([]string, len(to))
		for j, k := range at {
			if k >= 0 && k < len(r) {
				row[j] = r[k]
			}
		}
		out[i] = row
	}
	return out
}

func extra(a, b []string) []string {
	var out []string
	for _, x := range a {
		if !slices.Contains(b, x) {
			out = append(out, x)
		}
	}
	return out
}

// firstRow is a CSV body's header row.
func firstRow(body []byte, comma rune) ([]string, error) {
	r := yamlx.NewCSVReader(bytes.NewReader(body))
	r.Comma = comma
	r.FieldsPerRecord = -1
	return r.Read()
}

// newRows are the header and the rows of a line's in-force file whose
// records are issued after date, as the file has them; with leaveOut a
// row the reader rejects is passed over (newIssues).
func newRows(l projection.Line, lay *projection.InforceLayout, date time.Time, leaveOut bool) ([]string, [][]string, error) {
	f, err := yamlx.Open(l.Inforce)
	if err != nil {
		return nil, nil, err
	}
	defer f.Close()
	ir, err := projection.NewInforceReader(f, lay)
	if err != nil {
		return nil, nil, err
	}
	if err := ir.SetProduct(l.Product); err != nil {
		return nil, nil, err
	}
	if leaveOut {
		ir.Reject = func(projection.Rejection) {} // left out of the close: said by its information (compile/records.go)
	}
	var last []string
	ir.OnRow(func(row []string) { last = slices.Clone(row) })
	var rows [][]string
	for {
		mp, err := ir.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, nil, err
		}
		if mp.IssueDate.After(date) {
			rows = append(rows, last)
		}
	}
	g, err := yamlx.Open(l.Inforce)
	if err != nil {
		return nil, nil, err
	}
	defer g.Close()
	cr := yamlx.NewCSVReader(g)
	cr.Comma = lay.Layout.Delimiter
	cr.FieldsPerRecord = -1
	var header []string
	for n := 0; n <= lay.Layout.SkipRows; n++ {
		if header, err = cr.Read(); err != nil {
			return nil, nil, err
		}
	}
	return header, rows, nil
}
