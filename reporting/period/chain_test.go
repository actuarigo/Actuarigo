package period

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// chainPlan groups the in-force by a sticky rule set beside the fixture's
// snapshot, run, PV and total.
const chainPlan = `format_version: 1
regime: t
steps:
  - {id: market, kind: snapshot, source: market}
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}}
  - {id: base, kind: run}
  - {id: pv, kind: derived, fn: pv_at_curve, of: [base], args: {curve: market.flat_test}}
  - {id: total, kind: compose, fn: sum, level: entity, of: [pv]}
`

const chainRules = "units:\n  name: plans\n  sticky: true\n  key:\n    - map: {field: plan_code, values: {T10: ten, T20: twenty}, default: other}\n"

// chain is the fixture with the chain plan and its rule set.
func chain(t *testing.T) (Model, *Folder, string) {
	t.Helper()
	m, setup := fixture(t, chainPlan)
	dir := filepath.Dir(m.Projection)
	write(t, filepath.Join(dir, "regimes", "t", "rules.yaml"), chainRules)
	return m, open(t, setup, m), dir
}

var valuationLine = regexp.MustCompile(`valuation_date: \S+`)

// setDate sets the model's valuation date (a period is named by it).
func setDate(t *testing.T, m Model, date string) {
	t.Helper()
	raw, err := os.ReadFile(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	write(t, m.Projection, valuationLine.ReplaceAllString(string(raw), "valuation_date: "+date))
}

func newPeriod(t *testing.T, f *Folder, m Model, date, prior string) *Period {
	t.Helper()
	setDate(t, m, date)
	p, err := f.New(m, date, prior)
	if err != nil {
		t.Fatalf("new %s: %v", date, err)
	}
	return p
}

func run(t *testing.T, p *Period) *RunResult {
	t.Helper()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatalf("run %s: %v", p.Date, err)
	}
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		t.Fatalf("run %s: open %v failed %v", p.Date, res.Open, res.Failed)
	}
	return res
}

func sign(t *testing.T, f *Folder, date string) {
	t.Helper()
	p, err := f.Get(date)
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatalf("sign %s: %v", date, err)
	}
}

func scan(t *testing.T, f *Folder) *Index {
	t.Helper()
	x, err := Scan(f.Dir)
	if err != nil {
		t.Fatal(err)
	}
	return x
}

func state(t *testing.T, x *Index, date string) Entry {
	t.Helper()
	e, ok := x.Get(date)
	if !ok {
		t.Fatalf("no %s in the index", date)
	}
	return e
}

// A chain of four periods in each state; needs_rerun on the successor
// after its prior is re-opened, restated and re-signed, gone once the
// successor is re-run and re-signed on the new close. The re-run computes
// again only the nodes keyed on the prior (the grouping node, keyed on the
// carried groups.csv); every other keyed node is cached.
func TestIndexAndRestatement(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	m, f, dir := chain(t)
	d1, d2, d3, d4 := "2025-12-31", "2026-03-31", "2026-06-30", "2026-09-30"
	run(t, newPeriod(t, f, m, d1, ""))
	sign(t, f, d1)
	p2 := newPeriod(t, f, m, d2, d1)
	if _, err := os.Stat(filepath.Join(p2.Dir, GroupsFile)); err != nil {
		t.Errorf("groups.csv not copied from the prior at New: %v", err)
	}
	run(t, p2)
	sign(t, f, d2)
	run(t, newPeriod(t, f, m, d3, d2))
	newPeriod(t, f, m, d4, d3)

	x := scan(t, f)
	for d, want := range map[string]string{d1: StateSigned, d2: StateSigned, d3: StateOpen, d4: StateDraft} {
		if e := state(t, x, d); e.State != want {
			t.Errorf("%s: %s, want %s (%s)", d, e.State, want, e.Note)
		}
	}
	if e := state(t, x, d2); e.Prior != d1 || e.PriorSigned != state(t, x, d1).Signed || e.Label != "2026 Q1" || e.Requirements != 0 {
		t.Errorf("%s: %+v", d2, e)
	}
	if len(x.Findings) != 0 {
		t.Errorf("findings %v", x.Findings)
	}
	signed1 := state(t, x, d1).Signed

	// Re-open the first period: its successor needs a re-run, its folder
	// untouched.
	before, err := Hash(filepath.Join(f.Dir, d2))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Reopen(d1, ""); err == nil {
		t.Error("re-open without a reason")
	}
	p1, err := f.Reopen(d1, "mortality table corrected")
	if err != nil {
		t.Fatal(err)
	}
	if !p1.Open() || len(p1.Meta.History) != 1 || p1.Meta.History[0].Signed != signed1 || p1.Meta.History[0].Reason != "mortality table corrected" || p1.Meta.Signed != nil {
		t.Errorf("re-opened: %s %+v", p1.Dir, p1.Meta)
	}
	if h, _ := p1.Signed(); h != "" {
		t.Error("SIGNED left in the re-opened period")
	}
	// OT2d: the re-opening's history carries the replaced close's blobs,
	// so its period.yaml is at format version 2; the successor, never
	// re-opened, stays at 1.
	for dir, want := range map[string]string{p1.Dir: "\nformat_version: 2\n", filepath.Join(f.Dir, d2): "\nformat_version: 1\n"} {
		if raw, err := os.ReadFile(filepath.Join(dir, PeriodFile)); err != nil || !strings.Contains(string(raw), want) {
			t.Errorf("%s: %v, want %q", dir, err, want)
		}
	}
	if p1.Meta.History[0].Balances == "" || p1.Meta.FormatVersion != 2 {
		t.Errorf("re-opened at version %d with balances %q", p1.Meta.FormatVersion, p1.Meta.History[0].Balances)
	}
	x = scan(t, f)
	if e := state(t, x, d2); e.State != StateNeedsRerun || !strings.Contains(e.Note, "re-opened") {
		t.Errorf("%s after the prior's re-open: %+v", d2, e)
	}
	if after, _ := Hash(filepath.Join(f.Dir, d2)); after != before {
		t.Error("the successor's folder changed")
	}
	if _, err := f.Reopen(d1, "again"); err == nil {
		t.Error("re-open of an open period")
	}

	// A restatement that changes the units: the rule set edited, refreshed.
	write(t, filepath.Join(dir, "regimes", "t", "rules.yaml"), strings.Replace(chainRules, "T20: twenty", "T20: twenty_restated", 1))
	setDate(t, m, d1)
	files, err := p1.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p1.Refresh(files); err != nil {
		t.Fatal(err)
	}
	run(t, p1)
	sign(t, f, d1)
	x = scan(t, f)
	if e := state(t, x, d1); e.State != StateSigned || e.Signed == signed1 || e.Restated != 1 {
		t.Errorf("%s re-signed: %+v", d1, e)
	}
	if e := state(t, x, d2); e.State != StateNeedsRerun || !strings.Contains(e.Note, "later restated") {
		t.Errorf("%s after the restatement: %+v", d2, e)
	}
	if e := state(t, x, d3); e.State != StateOpen {
		t.Errorf("%s: %+v", d3, e)
	}

	// The successor re-run: only the node keyed on the prior runs again.
	p2, err = f.Reopen(d2, "prior restated")
	if err != nil {
		t.Fatal(err)
	}
	res := run(t, p2)
	cached, rerun := 0, []string{}
	for _, n := range res.Report.Nodes {
		if n.Key == "" {
			continue
		}
		switch n.State {
		case rungraph.Cached:
			cached++
		case rungraph.Done:
			rerun = append(rerun, n.ID)
		}
	}
	if cached == 0 || len(rerun) != 1 || rerun[0] != "t/cats" {
		t.Errorf("re-run after the restatement: %d cached, re-run %v", cached, rerun)
	}
	groups, err := readGroups(filepath.Join(p2.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := groups.Get("plans", "term", "T20_M35_M"); !ok || r.Unit != "twenty_restated" || r.Formed != d1 {
		t.Errorf("the successor's units are not the restated close's: %+v", r)
	}
	sign(t, f, d2)
	x = scan(t, f)
	if e := state(t, x, d2); e.State != StateSigned || e.PriorSigned != state(t, x, d1).Signed {
		t.Errorf("%s re-run and re-signed: %+v", d2, e)
	}

	// A second re-run with nothing changed: every keyed node is cached.
	p2, err = f.Reopen(d2, "no change")
	if err != nil {
		t.Fatal(err)
	}
	res = run(t, p2)
	for _, n := range res.Report.Nodes {
		if n.Key != "" && n.State != rungraph.Cached {
			t.Errorf("unchanged re-run: %s is %s", n.ID, n.State)
		}
	}
}

// A run proceeds on an open prior; only sign-off waits (VB01_11e; 7a's
// rule was "refused until the prior is signed"). With no signed close the
// opening is a requirement and prior_signed is empty; on a re-opened prior
// the run reads its last signed close (Reopen's blobs). Once the prior
// signs on another close the index marks the period needs_rerun; a re-run
// and sign-off succeed.
func TestRunWaitsForThePrior(t *testing.T) {
	const d1, d2 = "2025-12-31", "2026-03-31"
	notSigned := "the prior period " + d1 + " is not signed: its closing balances are not final"
	m, f, _ := chain(t)
	newPeriod(t, f, m, d1, "")
	p2 := newPeriod(t, f, m, d2, d1)
	// A prior never signed: no close.
	res, err := p2.Run(context.Background())
	if err != nil {
		t.Fatalf("run on an open prior: %v", err)
	}
	if len(res.Open) != 1 || !strings.Contains(res.Open[0], notSigned) || len(res.Failed) > 0 {
		t.Errorf("run on an open prior: open %v failed %v", res.Open, res.Failed)
	}
	if p2.Meta.PriorSigned != "" {
		t.Errorf("prior_signed %q with no close", p2.Meta.PriorSigned)
	}
	if _, err := os.Stat(filepath.Join(p2.Dir, GroupsFile)); err == nil {
		// The grouping node's own rows only: no carried table.
		if _, ok := p2.Meta.Inputs[groupsRole]; ok {
			t.Error("carried groups with no close")
		}
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign on an open prior: %v", err)
	}
	if e := state(t, scan(t, f), d2); e.State != StateOpen {
		t.Errorf("before the prior signs: %s", e.State)
	}
	// The prior signs: needs_rerun; sign-off waits for the re-run.
	p1, _ := f.Get(d1)
	setDate(t, m, d1)
	run(t, p1)
	sign(t, f, d1)
	p1, _ = f.Get(d1)
	h1, _ := p1.Signed()
	if e := state(t, scan(t, f), d2); e.State != StateNeedsRerun {
		t.Errorf("after the prior signs: %s", e.State)
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign before the re-run: %v", err)
	}
	run(t, p2)
	if p2.Meta.PriorSigned != h1 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h1)
	}
	sign(t, f, d2)
	if e := state(t, scan(t, f), d2); e.State != StateSigned {
		t.Errorf("re-run and signed: %s (%s)", e.State, e.Note)
	}

	// A re-opened prior: the run reads its last signed close.
	p1, err = f.Reopen(d1, "restate")
	if err != nil {
		t.Fatal(err)
	}
	last := p1.Meta.History[len(p1.Meta.History)-1]
	if last.Signed != h1 || last.Balances == "" || last.Groups == "" {
		t.Fatalf("re-opening recorded %+v", last)
	}
	if p2, err = f.Reopen(d2, "prior restated"); err != nil {
		t.Fatal(err)
	}
	run(t, p2) // no requirement: the opening is the last signed close
	if p2.Meta.PriorSigned != h1 {
		t.Errorf("prior_signed %q on the last signed close, want %q", p2.Meta.PriorSigned, h1)
	}
	if g := p2.Meta.Inputs[groupsRole]; len(g) != 1 || g[0] != last.Groups {
		t.Errorf("carried groups %v, want the last signed close's %s", g, last.Groups)
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "is not signed") {
		t.Errorf("sign on a re-opened prior: %v", err)
	}
	setDate(t, m, d1)
	run(t, p1)
	if err := p1.Sign("B. Actuary"); err != nil {
		t.Fatal(err)
	}
	h2, _ := p1.Signed()
	if e := state(t, scan(t, f), d2); h2 == h1 || e.State != StateNeedsRerun {
		t.Errorf("after the restated prior signs: %s", e.State)
	}
	run(t, p2)
	sign(t, f, d2)
	if p2.Meta.PriorSigned != h2 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h2)
	}

	// A prior that does not exist: no close.
	p3 := newPeriod(t, f, m, "2026-06-30", "2026-04-30")
	res, err = p3.Run(context.Background())
	if err != nil {
		t.Fatalf("run on a prior that does not exist: %v", err)
	}
	if len(res.Open) != 1 || !strings.Contains(res.Open[0], "the prior period 2026-04-30 is not signed") {
		t.Errorf("run on a prior that does not exist: open %v", res.Open)
	}
	if err := p3.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "sign-off waits") {
		t.Errorf("sign on a prior that does not exist: %v", err)
	}
}

// Re-open interrupted at each step: the index names it, work on it is
// refused, Reopen completes it and its history is written once.
func TestReopenInterrupted(t *testing.T) {
	m, f, _ := chain(t)
	d := "2025-12-31"
	run(t, newPeriod(t, f, m, d, ""))
	sign(t, f, d)
	crash := errors.New("crash")
	for round, step := range []*func() error{&afterReopenRename, &afterReopenHistory} {
		*step = func() error { return crash }
		if _, err := f.Reopen(d, "restate"); !errors.Is(err, crash) {
			t.Fatalf("crash: %v", err)
		}
		*step = nil
		if e := state(t, scan(t, f), d); e.State != StateInterrupted || e.Note != noteReopenInterrupted {
			t.Errorf("round %d, interrupted re-open: %+v", round, e)
		}
		list, err := f.List()
		if err != nil || len(list) != 1 || list[0].State != StateInterrupted || list[0].Note != noteReopenInterrupted {
			t.Errorf("round %d, list: %+v %v", round, list, err)
		}
		p, err := f.Get(d)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := p.Run(context.Background()); err == nil || !strings.Contains(err.Error(), "re-open interrupted") {
			t.Errorf("round %d, run of an interrupted re-open: %v", round, err)
		}
		if err := p.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "re-open interrupted") {
			t.Errorf("round %d, sign of an interrupted re-open: %v", round, err)
		}
		if p, err = f.Reopen(d, "restate"); err != nil {
			t.Fatal(err)
		}
		if h, _ := p.Signed(); h != "" || len(p.Meta.History) != round+1 {
			t.Errorf("round %d, completed re-open: SIGNED %q, history %+v", round, h, p.Meta.History)
		}
		if e := state(t, scan(t, f), d); e.State != StateOpen {
			t.Errorf("round %d, after completion: %+v", round, e)
		}
		run(t, p)
		sign(t, f, d)
	}
}

// Carried groups: a record formed in period 1 keeps its unit in period 3
// after a rule change in period 2; a new record takes the new rule; a
// record that leaves stays in the table.
func TestCarriedGroups(t *testing.T) {
	m, f, dir := chain(t)
	d1, d2, d3 := "2025-12-31", "2026-03-31", "2026-06-30"
	run(t, newPeriod(t, f, m, d1, ""))
	sign(t, f, d1)

	// Period 2: T10 now maps to "ten_new"; a new T10 record; T30_F30_M left.
	write(t, filepath.Join(dir, "regimes", "t", "rules.yaml"), strings.Replace(chainRules, "T10: ten", "T10: ten_new", 1))
	inforce := filepath.Join(dir, "inforce", "term.csv")
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		if strings.HasPrefix(l, "T30_F30_M,") {
			continue
		}
		lines = append(lines, l)
		if strings.HasPrefix(l, "T10_M30_A,") {
			lines = append(lines, strings.Replace(l, "T10_M30_A,", "T10_NEW,", 1))
		}
	}
	write(t, inforce, strings.Join(lines, "\n")+"\n")
	run(t, newPeriod(t, f, m, d2, d1))
	sign(t, f, d2)
	p3 := newPeriod(t, f, m, d3, d2)
	run(t, p3)

	g, err := readGroups(filepath.Join(p3.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, unit, formed string }{
		{"T10_M30_A", "ten", d1},    // formed in period 1, kept after the rule change
		{"T10_NEW", "ten_new", d2},  // new in period 2: the new rule
		{"T30_F30_M", "other", d1},  // left in period 2: stays
		{"T20_M35_M", "twenty", d1}, // unchanged
	} {
		r, ok := g.Get("plans", "term", c.id)
		if !ok || r.Unit != c.unit || r.Formed != c.formed || r.Basis != "fields" {
			t.Errorf("%s: %+v, want %s formed %s", c.id, r, c.unit, c.formed)
		}
	}
	if g.Len() != 13 {
		t.Errorf("%d rows", g.Len())
	}
	// Verify reproduces groups.csv with the rest.
	sign(t, f, d3)
	if _, err := f.Verify(context.Background(), d3); err != nil {
		t.Error(err)
	}
}

// The opening groups import: a first period starts from the user's
// groups.csv (formed: initial), recorded as an input by hash.
func TestOpeningGroupsImport(t *testing.T) {
	m, f, dir := chain(t)
	opening := write(t, filepath.Join(dir, "opening_groups.csv"),
		"rules,line,id,unit,formed,basis\nplans,term,T10_M30_A,legacy,initial,fields\nplans,term,GONE_1,legacy,initial,fields\n")
	m.Files["groups"] = []string{opening}
	setDate(t, m, "2025-12-31")
	if _, err := f.New(m, "2025-12-31", "2025-09-30"); err == nil || !strings.Contains(err.Error(), "first period") {
		t.Errorf("an opening import with a prior: %v", err)
	}
	p := newPeriod(t, f, m, "2025-12-31", "")
	in, err := p.Inputs()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range in {
		if r.Role == groupsRole && r.File == opening {
			found = true
		}
	}
	if !found {
		t.Errorf("the opening import is not an input: %+v", in)
	}
	run(t, p)
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ id, unit, formed string }{
		{"T10_M30_A", "legacy", projection.FormedInitial},
		{"GONE_1", "legacy", projection.FormedInitial},
		{"T10_F45_M", "ten", "2025-12-31"},
	} {
		if r, ok := g.Get("plans", "term", c.id); !ok || r.Unit != c.unit || r.Formed != c.formed {
			t.Errorf("%s: %+v", c.id, r)
		}
	}
	// A bad import is refused at New.
	write(t, opening, "rules,line,id\n")
	if _, err := f.New(m, "2025-12-31", ""); err == nil {
		t.Error("a bad opening import")
	}
}

// Forks, priors that do not exist and gaps are findings.
func TestChainFindings(t *testing.T) {
	m, f, _ := chain(t)
	newPeriod(t, f, m, "2025-12-31", "")
	newPeriod(t, f, m, "2026-03-31", "2025-12-31")
	newPeriod(t, f, m, "2026-06-30", "2025-12-31") // a fork, and a gap
	newPeriod(t, f, m, "2026-09-30", "2026-08-31") // a prior that does not exist
	x := scan(t, f)
	var errs, warns []string
	for _, fd := range x.Findings {
		switch fd.Level {
		case FindingError:
			errs = append(errs, fd.Text)
		case FindingWarn:
			warns = append(warns, fd.Text)
		}
	}
	want := []string{
		"periods 2026-03-31 and 2026-06-30 both claim 2025-12-31 as their prior for t: the chain forks",
		"period 2026-09-30 names the prior 2026-08-31, which does not exist",
	}
	for _, w := range want {
		found := false
		for _, e := range errs {
			found = found || e == w
		}
		if !found {
			t.Errorf("no finding %q in %v", w, errs)
		}
	}
	if len(warns) != 1 || !strings.Contains(warns[0], "period 2026-06-30's prior is 2025-12-31, 6 months before: a quarter is missing") ||
		!strings.Contains(warns[0], "2026-03-31 is between them") {
		t.Errorf("gaps %v", warns)
	}
	if x.Findings[0].Level != FindingError {
		t.Errorf("errors first: %v", x.Findings)
	}
}

// The grouping node's key covers everything the line's records read: a
// changed keep_records, and separately a changed basis, each make the node
// run again (done, not cached) and groups.csv follows (QA round 1).
func TestGroupKeyCoversRecords(t *testing.T) {
	m, f, dir := chain(t)
	d := "2025-12-31"
	p := newPeriod(t, f, m, d, "")
	cats := func(want rungraph.State) {
		t.Helper()
		res := run(t, p)
		if n, ok := res.Report.Node("t/cats"); !ok || n.State != want {
			t.Errorf("t/cats: %+v, want %s", n, want)
		}
	}
	refresh := func() {
		t.Helper()
		files, err := p.Files()
		if err != nil {
			t.Fatal(err)
		}
		if err := p.Refresh(files); err != nil {
			t.Fatal(err)
		}
	}
	cats(rungraph.Done)
	cats(rungraph.Cached) // nothing changed

	// keep_records leaves the T30, T65, T2065 and TDEC records out.
	raw, err := os.ReadFile(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	write(t, m.Projection, strings.Replace(string(raw), "    assumptions: term.yaml\n",
		"    assumptions: term.yaml\n    keep_records:\n      - {field: plan_code, in: [T10, T20], left_out: [T30, T65, T2065, TDEC]}\n", 1))
	refresh()
	cats(rungraph.Done)
	g, err := readGroups(filepath.Join(p.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := g.Get("plans", "term", "T30_F30_M"); ok || g.Len() != 6 {
		t.Errorf("groups.csv after keep_records: %d rows %+v", g.Len(), g.Rows())
	}
	cats(rungraph.Cached)

	// The liability basis changed.
	basis := filepath.Join(dir, "term.yaml")
	raw, err = os.ReadFile(basis)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "per_policy_annual: 60.00") {
		t.Fatal("the fixture's basis has no per_policy_annual: 60.00")
	}
	write(t, basis, strings.Replace(string(raw), "per_policy_annual: 60.00", "per_policy_annual: 61.00", 1))
	refresh()
	cats(rungraph.Done)
	if g, err = readGroups(filepath.Join(p.Dir, GroupsFile)); err != nil || g.Len() != 6 {
		t.Errorf("groups.csv after the basis change: %v %d rows", err, g.Len())
	}
}

// A result not computed is never cached: its cause may be fixed without
// its key changing (QA round 1).
func TestNotComputedNotCached(t *testing.T) {
	nc := nodeCache{dir: t.TempDir()}
	g := &rungraph.Graph{}
	for _, n := range []struct {
		id, key string
		r       *compile.Result
	}{
		{"missing", strings.Repeat("a", 64), &compile.Result{NotComputed: "not computed: no curve"}},
		{"fine", strings.Repeat("b", 64), &compile.Result{Snapshot: "x"}},
	} {
		r := n.r
		if _, err := g.Add(rungraph.Node{ID: n.id, Key: store.Hash(n.key), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := nc.put(rep); err != nil {
		t.Fatal(err)
	}
	if _, ok := nc.Get(store.Hash(strings.Repeat("a", 64))); ok {
		t.Error("a not computed result was cached")
	}
	if r, ok := nc.Get(store.Hash(strings.Repeat("b", 64))); !ok || r.Snapshot != "x" {
		t.Errorf("a portable result was not cached: %+v %v", r, ok)
	}
	if compile.Portable(&compile.Result{NotComputed: "x"}) {
		t.Error("Portable of a not computed result")
	}
}
