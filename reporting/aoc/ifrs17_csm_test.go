package aoc

import (
	"context"
	"encoding/csv"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// The IF3a tests: the CSM and the loss component rolled forward through the
// analysis of change, on the payout case first, then on the mixed fixture.
// Every expected value is worked by hand in the test from what a close
// writes (movements.csv, balances.csv, the results' scalars and monthly
// paths, groups.csv) and the fixture's own files; no test calls the CSM
// function.

const (
	csmD1, csmD2, csmD3 = "2026-01-31", "2026-04-30", "2026-07-31"
)

// csmFixture copies the IFRS 17 fixture into a scratch folder and returns
// the folder of the case (payout or the mixed fixture) and its model.
func csmFixture(t *testing.T, payout bool) (string, period.Model) {
	t.Helper()
	return csmFixtureAt(t, t.TempDir(), payout)
}

// csmFixtureAt is csmFixture in the folder root.
func csmFixtureAt(t *testing.T, root string, payout bool) (string, period.Model) {
	t.Helper()
	repo, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(repo, "tables"), filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "testdata"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(filepath.Join(repo, "testdata"))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "reporting" {
			if err := os.Symlink(filepath.Join(repo, "testdata", e.Name()), filepath.Join(root, "testdata", e.Name())); err != nil {
				t.Fatal(err)
			}
		}
	}
	fixture := filepath.Join(root, "testdata", "reporting", "ifrs17")
	if err := os.CopyFS(fixture, os.DirFS(filepath.Join(repo, "testdata", "reporting", "ifrs17"))); err != nil {
		t.Fatal(err)
	}
	dir := fixture
	if payout {
		dir = filepath.Join(fixture, "payout")
	}
	return dir, period.Model{Projection: filepath.Join(dir, "projection.yaml"), Nonforfeiture: "none", Financials: "none"}
}

// csmChain is a run of closes on a copy of the fixture.
type csmChain struct {
	dir   string
	model period.Model
	f     *period.Folder
	st    *store.Store
	ps    []*period.Period
	runs  []*period.RunResult
	// fyStart is the first close's fiscal year's first day (blank: the
	// calendar year's, 2026-01-01).
	fyStart string
}

// csmClose is one close of a chain and the edits made to the model's
// files before it (nil for none).
type csmClose struct {
	date string
	edit func(t *testing.T, dir string)
}

// newCSMChain copies the fixture and opens its period folder (setup edits
// the copy before the folder opens).
func newCSMChain(t *testing.T, payout bool, setup func(t *testing.T, dir string)) *csmChain {
	t.Helper()
	return newCSMChainWith(t, payout, 2, setup)
}

// newCSMChainWith is newCSMChain on the given number of workers.
func newCSMChainWith(t *testing.T, payout bool, workers int, setup func(t *testing.T, dir string)) *csmChain {
	t.Helper()
	return newCSMChainAt(t, t.TempDir(), payout, workers, setup)
}

// newCSMChainAt is newCSMChainWith with the fixture's copy in root.
func newCSMChainAt(t *testing.T, root string, payout bool, workers int, setup func(t *testing.T, dir string)) *csmChain {
	t.Helper()
	dir, model := csmFixtureAt(t, root, payout)
	if setup != nil {
		setup(t, dir)
	}
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	vs, err := period.LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := period.Open(vs, model.Projection, period.Options{Version: "test", Workers: workers, Ladder: Runner{}})
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(reporting.DefaultStore(model.Projection))
	if err != nil {
		t.Fatal(err)
	}
	return &csmChain{dir: dir, model: model, f: f, st: st}
}

// close runs the next close (after its edits) and signs it.
func (c *csmChain) close(t *testing.T, cl csmClose) *period.Period {
	t.Helper()
	setValuationDate(t, c.dir, cl.date)
	if cl.edit != nil {
		cl.edit(t, c.dir)
	}
	prior := ""
	if len(c.ps) > 0 {
		prior = c.ps[len(c.ps)-1].Date
	}
	p, err := c.f.New(c.model, cl.date, prior)
	if err != nil {
		t.Fatal(err)
	}
	res := c.run(t, p)
	if err := p.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	signed, err := c.f.Get(cl.date)
	if err != nil {
		t.Fatal(err)
	}
	c.ps, c.runs = append(c.ps, signed), append(c.runs, res)
	return signed
}

func (c *csmChain) run(t *testing.T, p *period.Period) *period.RunResult {
	t.Helper()
	res, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) > 0 || len(res.Failed) > 0 {
		for _, n := range res.Report.Nodes {
			if n.State == rungraph.Failed {
				t.Logf("failed %s: %s", n.ID, n.Error)
			}
		}
		t.Fatalf("close %s: open %v, failed %v", p.Date, res.Open, res.Failed)
	}
	return res
}

// closes runs the closes in order.
func (c *csmChain) closes(t *testing.T, cls ...csmClose) {
	t.Helper()
	for _, cl := range cls {
		c.close(t, cl)
	}
}

// setValuationDate sets the model's valuation date.
func setValuationDate(t *testing.T, dir, date string) {
	t.Helper()
	path := filepath.Join(dir, "projection.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	for i, l := range lines {
		if strings.HasPrefix(l, "valuation_date:") {
			lines[i] = "valuation_date: " + date
		}
	}
	write(t, path, strings.Join(lines, "\n"))
}

// replaceIn replaces old with new in the file (once, which must be there).
func replaceIn(t *testing.T, path, old, new string) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), old) {
		t.Fatalf("%s has no %q", path, old)
	}
	write(t, path, strings.Replace(string(raw), old, new, 1))
}

// csvRows are a CSV file's rows by header name (# lines skipped).
func csvRows(t *testing.T, path string) []map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var body []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(l, "#") {
			body = append(body, l)
		}
	}
	rows, err := csv.NewReader(strings.NewReader(strings.Join(body, "\n"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]string
	for _, r := range rows[1:] {
		m := map[string]string{}
		for i, h := range rows[0] {
			m[h] = r[i]
		}
		out = append(out, m)
	}
	return out
}

func num(t *testing.T, s string) float64 {
	t.Helper()
	if s == "" {
		return 0
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// units are the groups of the close (groups.csv), each with its records
// by line.
func units(t *testing.T, p *period.Period) map[string]map[string][]string {
	t.Helper()
	out := map[string]map[string][]string{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, "groups.csv")) {
		if r["rules"] != "ifrs17_groups" {
			continue // the groups of reinsurance contracts held: heldUnits
		}
		if out[r["unit"]] == nil {
			out[r["unit"]] = map[string][]string{}
		}
		out[r["unit"]][r["line"]] = append(out[r["unit"]][r["line"]], r["id"])
	}
	return out
}

// heldUnits are the close's groups of reinsurance contracts held, each
// with its lines' records.
func heldUnits(t *testing.T, p *period.Period) map[string]map[string][]string {
	t.Helper()
	out := map[string]map[string][]string{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, "groups.csv")) {
		if r["rules"] != "ifrs17_held_groups" {
			continue
		}
		if out[r["unit"]] == nil {
			out[r["unit"]] = map[string][]string{}
		}
		out[r["unit"]][r["line"]] = append(out[r["unit"]][r["line"]], r["id"])
	}
	return out
}

func sortedUnits(us map[string]map[string][]string) []string {
	var out []string
	for u := range us {
		out = append(out, u)
	}
	slices.Sort(out)
	return out
}

// scalar is the close's node's first scalar.
func scalar(t *testing.T, p *period.Period, id string) float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(p.Dir, period.ResultsFolder), id)
	if err != nil {
		t.Fatal(err)
	}
	if o.NotComputed != "" || len(o.Scalars) == 0 {
		t.Fatalf("%s at %s: no value (%s)", id, p.Date, o.NotComputed)
	}
	return o.Scalars[0].Value
}

// path is the close's node's monthly path (month 0 the close), kept with
// its scalars (path.csv holds the portable annual path).
func path(t *testing.T, p *period.Period, id string) []float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(p.Dir, period.ResultsFolder), id)
	if err != nil {
		t.Fatal(err)
	}
	if o.MonthlyPath == nil {
		t.Fatalf("%s at %s keeps no monthly path", id, p.Date)
	}
	return o.MonthlyPath
}

// sumPath is months 1 to n of a monthly path (month 0 the close).
func sumPath(v []float64, n int) float64 {
	s := 0.0
	for i := 1; i <= n && i < len(v); i++ {
		s += v[i]
	}
	return s
}

// csmItems are the group's CSM step values at the close by part.
func csmItems(t *testing.T, p *period.Period, unit string) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, part := range compile.IFRS17CSMParts {
		id := "ifrs17/csm/unit=" + unit
		if part != compile.IFRS17CSMPart {
			id += "/" + part
		}
		out[part] = scalar(t, p, id)
	}
	return out
}

// moves are the close's movements.csv values by owner (the unit, else the
// entity column), component and row.
func moves(t *testing.T, p *period.Period) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	for _, r := range csvRows(t, filepath.Join(p.Dir, "movements.csv")) {
		owner := r["unit"]
		if owner == "" {
			owner = r["entity"]
		}
		out[owner+"|"+r["component"]+"|"+r["row"]] += num(t, r["value"])
	}
	return out
}

// frRow is a group's change in F + R (fcf_locked and ra) on a rung row of
// movements.csv.
func frRow(mv map[string]float64, unit, row string) float64 {
	return mv[unit+"|fcf_locked|"+row] + mv[unit+"|ra|"+row]
}

// balance is a close's balances.csv row's value and ref.
func balance(t *testing.T, p *period.Period, unit, name string) (float64, string) {
	t.Helper()
	for _, r := range csvRows(t, filepath.Join(p.Dir, "balances.csv")) {
		if r["unit"] == unit && r["name"] == name {
			return num(t, r["value"]), r["ref"]
		}
	}
	t.Fatalf("%s's balances have no %s for %s", p.Date, name, unit)
	return 0, ""
}

// monthsBetween are the whole months from one month end to another.
func monthsBetween(t *testing.T, from, to string) int {
	t.Helper()
	a, err := time.Parse(time.DateOnly, from)
	if err != nil {
		t.Fatal(err)
	}
	b, err := time.Parse(time.DateOnly, to)
	if err != nil {
		t.Fatal(err)
	}
	return (b.Year()-a.Year())*12 + int(b.Month()) - int(a.Month())
}

// curveSpots are a stored one-curve file's spots by month term and its date.
func (c *csmChain) curveSpots(t *testing.T, ref string, months int) ([]float64, string) {
	t.Helper()
	snap, err := scenarios.LoadSnapshot(c.st.Path(store.Hash(ref)))
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Curves) != 1 {
		t.Fatalf("curve file %s holds %d curves", ref, len(snap.Curves))
	}
	s, err := snap.Curves[0].SpotsTo(months)
	if err != nil {
		t.Fatal(err)
	}
	return s, snap.ValuationDate.Format(time.DateOnly)
}

// csmNear is equality to the cent.
func csmNear(a, b float64) bool { return math.Abs(a-b) < 0.005 }

// checkResidual: opening plus the items is the closing, for the CSM and
// the loss component, to the cent.
func checkResidual(t *testing.T, at, unit string, open, it map[string]float64) {
	t.Helper()
	s := it["new"] + it["model_setup"] + it["experience"] + it["non_economic"] + it["premium_experience"] + it["investment_component_experience"]
	csm := open["csm"] + it["accretion"] + s - it["lc_reversal"] + it["loss_on_onerous"] - it["release"]
	lc := open["loss_component"] - it["lc_reversal"] + it["loss_on_onerous"] - it["lc_allocation"]
	if !csmNear(csm, it["csm"]) || !csmNear(lc, it["loss_component"]) {
		t.Errorf("%s %s: opening plus items is CSM %.2f, LC %.2f; the closing is %.2f, %.2f (%v, opening %v)", at, unit, csm, lc, it["csm"], it["loss_component"], it, open)
	}
}

// actualRows are a close's actuals (actuals.csv in the close) by owner (the
// group, else the line) and item.
func actualRows(t *testing.T, p *period.Period) map[string]float64 {
	t.Helper()
	out := map[string]float64{}
	path := filepath.Join(p.Dir, "actuals.csv")
	if _, err := os.Stat(path); err != nil {
		return out
	}
	for _, r := range csvRows(t, path) {
		owner := r["group"]
		if owner == "" {
			owner = r["line"]
		}
		out[owner+"|"+r["item"]] += num(t, r["amount"])
	}
	return out
}

// paidFrom is the premiums each record of the line's in-force file at the
// close p (its snapshot) paid before it, issued on or after from (by id): the premiums paid
// field, else (annual premiums, every record issued under a year before the
// close) one modal premium.
func (c *csmChain) paidFrom(t *testing.T, p *period.Period, line, from string) map[string]float64 {
	t.Helper()
	set, err := projection.LoadSettings(c.model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	file := ""
	for _, l := range set.Lines {
		if l.Name == line {
			file = l.Inforce
		}
	}
	if !filepath.IsAbs(file) {
		file = filepath.Join(c.dir, file)
	}
	snap := ""
	for _, r := range csvRows(t, filepath.Join(p.Dir, "inputs.csv")) {
		if r["role"] == "inforce" && r["file"] == file {
			snap = c.st.Path(store.Hash(r["sha256"]))
		}
	}
	if snap == "" {
		t.Fatalf("close %s has no in-force snapshot of %s", p.Date, file)
	}
	out := map[string]float64{}
	for _, r := range csvRows(t, snap) {
		if r["issue_date"] < from {
			continue
		}
		count := num(t, r["policy_count"])
		if p, ok := r["premiums_paid"]; ok {
			out[r["id"]] = num(t, p) * count
			continue
		}
		if r["premium_mode"] != "annual" {
			t.Fatalf("record %s: the hand calculation takes annual premiums", r["id"])
		}
		out[r["id"]] = num(t, r["modal_premium"]) * count
	}
	return out
}

// handCSM checks every group's CSM, loss component and items at close k by
// hand: initial recognition (§3.2) for a group the prior close has no CSM
// for, subsequent measurement (§3.3) otherwise.
func (c *csmChain) handCSM(t *testing.T, k int) {
	t.Helper()
	p := c.ps[k]
	us := units(t, p)
	act := actualRows(t, p)
	var prior *period.Period
	var priorUnits map[string]map[string][]string
	var mv map[string]float64
	from := "2026-01-01" // the first close's period: the fiscal year to date
	if c.fyStart != "" {
		from = c.fyStart
	}
	if k > 0 {
		prior, priorUnits, mv = c.ps[k-1], units(t, c.ps[k-1]), moves(t, p)
		d, _ := time.Parse(time.DateOnly, prior.Date)
		from = d.AddDate(0, 0, 1).Format(time.DateOnly)
	}
	// Each line's records issued in the period and their premiums paid.
	paid := map[string]map[string]float64{}
	linePaid := map[string]float64{}
	lineUnits := map[string][]string{}
	for _, u := range sortedUnits(us) {
		for line := range us[u] {
			if paid[line] == nil {
				paid[line] = c.paidFrom(t, p, line, from)
				for _, v := range paid[line] {
					linePaid[line] += v
				}
			}
			lineUnits[line] = append(lineUnits[line], u)
		}
	}
	// P₀ by the group's records issued in the period (§3.2): its share of
	// each line's actual rows by premiums paid, else the premiums paid.
	cashBefore := func(u string) (p0 float64, older bool) {
		for line, ids := range us[u] {
			groupPaid := 0.0
			for _, id := range ids {
				v, issued := paid[line][id]
				if !issued {
					older = true
				}
				groupPaid += v
			}
			if groupPaid == 0 {
				continue
			}
			prem := act[line+"|premiums"]
			if prem == 0 {
				p0 += groupPaid
				continue
			}
			// The line's records take at most the whole row.
			share := groupPaid / max(prem, linePaid[line])
			p0 += share * (act[line+"|premiums"] - act[line+"|acquisition"] - act[line+"|claims"] - act[line+"|expenses"])
		}
		return p0, older
	}
	for _, u := range sortedUnits(us) {
		at := p.Date
		it := csmItems(t, p, u)
		_, known := priorUnits[u]
		if !known {
			// Initial recognition: CSM or loss −(F + R − P₀), no other item.
			F := scalar(t, p, "ifrs17/fcf_locked/unit="+u) + scalar(t, p, "ifrs17/ra/unit="+u)
			p0, older := cashBefore(u)
			x := F - p0
			want := map[string]float64{"csm": math.Max(0, -x), "loss_component": math.Max(0, x), "new": -x, "loss_on_onerous": math.Max(0, x)}
			if k == 0 && older && p0 == 0 {
				// A fresh start is not onerous (IP1 §1.2, D1): no loss
				// component, a margin only against an asset.
				want = map[string]float64{"csm": math.Max(0, -F), "new": math.Max(0, -F)}
			}
			for _, part := range compile.IFRS17CSMRollParts {
				if !csmNear(it[part], want[part]) {
					t.Errorf("%s %s at initial recognition: %s %.6f, by hand %.6f (F + R %.6f, P₀ %.6f)", at, u, part, it[part], want[part], F, p0)
				}
			}
			checkResidual(t, at, u, map[string]float64{}, it)
			continue
		}
		open := csmItems(t, prior, u)
		n := monthsBetween(t, prior.Date, p.Date)
		want := map[string]float64{}
		// Accretion at the opening locked-in curve (the prior close's).
		_, ref := balance(t, prior, u, "locked_in_curve")
		spots, _ := c.curveSpots(t, ref, n)
		d := math.Pow(1+spots[n], -float64(n)/12)
		want["accretion"] = open["csm"] * (1/d - 1)
		// Future-service changes off the rungs; the joiners' P₀ with new.
		p0, _ := cashBefore(u)
		want["new"] = -frRow(mv, u, "new_business") + p0
		want["model_setup"] = -frRow(mv, u, "model_setup")
		want["experience"] = -frRow(mv, u, "experience_liability")
		want["non_economic"] = -frRow(mv, u, "non_economic")
		// Premium and investment component experience (B96(a), (c)).
		expectedOf := func(unit, part string) float64 {
			return sumPath(path(t, prior, "ifrs17/fcf_locked/unit="+unit+"/"+part), n)
		}
		actualOf := func(item, part string, lessJoiners bool) float64 {
			a, given := 0.0, false
			for line := range us[u] {
				row, ok := act[line+"|"+item]
				if !ok {
					continue
				}
				given = true
				if lessJoiners {
					row -= min(linePaid[line], row)
				}
				total := 0.0
				for _, other := range lineUnits[line] {
					if _, was := priorUnits[other]; was {
						total += expectedOf(other, part)
					}
				}
				if total != 0 {
					a += row * expectedOf(u, part) / total
				}
			}
			if !given {
				return expectedOf(u, part)
			}
			return a
		}
		if c.premiumExperience() {
			want["premium_experience"] = actualOf("premiums", "premiums", true) - expectedOf(u, "premiums")
		}
		want["investment_component_experience"] = expectedOf(u, "investment_component") - actualOf("investment_components", "investment_component", false)
		// Apply S: the loss component reversed first, or the CSM lowered
		// with the excess to the loss component.
		s := want["new"] + want["model_setup"] + want["experience"] + want["non_economic"] + want["premium_experience"] + want["investment_component_experience"]
		csm, lc := open["csm"]+want["accretion"], open["loss_component"]
		if s >= 0 {
			want["lc_reversal"] = math.Min(lc, s)
			lc -= want["lc_reversal"]
			csm += s - want["lc_reversal"]
		} else {
			drop := math.Min(csm, -s)
			csm -= drop
			want["loss_on_onerous"] = -s - drop
			lc += -s - drop
		}
		// The loss component's share of the release.
		uFuture := scalar(t, p, "ifrs17/fcf_locked/unit="+u+"/cu_future")
		if lc > 0 && (open["loss_component"] > 0 || uFuture == 0) {
			alloc := lc
			if uFuture != 0 {
				rOpen := mv[u+"|ra|opening"]
				rExpected := rOpen + mv[u+"|ra|model_setup"] + mv[u+"|ra|expected"]
				den := scalar(t, prior, "ifrs17/fcf_locked/unit="+u+"/claims") + scalar(t, prior, "ifrs17/fcf_locked/unit="+u+"/expenses") + rOpen
				period := expectedOf(u, "claims") + expectedOf(u, "expenses") + rOpen - rExpected
				alloc = math.Min(lc, math.Max(0, open["loss_component"]/den*period))
			}
			want["lc_allocation"] = alloc
			lc -= alloc
		}
		// The release by coverage units.
		units := expectedOf(u, "cu_future")
		release := csm
		if units+uFuture != 0 {
			release = csm * units / (units + uFuture)
		}
		want["release"] = release
		want["csm"] = math.Max(0, csm-release)
		want["loss_component"] = math.Max(0, lc)
		for _, part := range compile.IFRS17CSMRollParts {
			if !csmNear(it[part], want[part]) {
				t.Errorf("%s %s: %s %.6f, by hand %.6f", at, u, part, it[part], want[part])
			}
		}
		checkResidual(t, at, u, open, it)
	}
}

// premiumExperience reports whether the valuation's premium experience
// adjusts the CSM (future_service, the blank).
func (c *csmChain) premiumExperience() bool {
	raw, err := os.ReadFile(filepath.Join(c.dir, "valuations", "ifrs17.yaml"))
	return err != nil || !strings.Contains(string(raw), "premium_experience: current_service")
}

// mixedClose2 edits the mixed fixture for its second close: the in-force
// files with the contracts issued February to April 2026, an actuals file
// and (unless lapse is "") whole life's lapse rates by policy year changed
// to lapse.
func mixedClose2(lapse string) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		for _, f := range []string{"term", "wl", "spia", "term_coins"} { // the ladder reads the same file names
			raw, err := os.ReadFile(filepath.Join(dir, "inforce", "2026-04-30", f+".csv"))
			if err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(dir, "inforce", f+".csv"), string(raw))
		}
		write(t, filepath.Join(dir, "actuals", "2026-04-30.csv"), "# Synthetic actuals, made up.\nline,cohort,item,amount\n"+
			"term,,premiums,9850.00\nterm,,acquisition,2400.00\nterm,,claims,1200.00\nterm,,expenses,610.00\n"+
			"wl,,premiums,15200.00\nwl,,acquisition,3100.00\nwl,,claims,0.00\nwl,,expenses,520.00\n"+
			"spia,,premiums,410000.00\nspia,,acquisition,9800.00\nspia,,claims,43000.00\nspia,,expenses,380.00\n")
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "2026-04-30: {market: ../market/2026-04-30.yaml}", "2026-04-30: {market: ../market/2026-04-30.yaml, actuals: ../actuals/2026-04-30.csv}")
		if lapse != "" {
			wlLapse(t, dir, "[0.08, 0.06, 0.05, 0.04, 0.03]", lapse)
		}
	}
}

// wlLapse changes whole life's lapse rates by policy year.
func wlLapse(t *testing.T, dir, from, to string) {
	replaceIn(t, filepath.Join(dir, "assumptions", "wl.yaml"), "lapse:\n  rates_by_policy_year: "+from, "lapse:\n  rates_by_policy_year: "+to)
}

// rolledInforce points each line at the prior close's in-force rolled to
// the close (runner.Model.RollWith, the expected rung's roll): with no
// actuals file the close then has no experience and no new contracts.
func rolledInforce(months int) func(t *testing.T, dir string) {
	return func(t *testing.T, dir string) {
		proj := filepath.Join(dir, "projection.yaml")
		set, err := projection.LoadSettings(proj)
		if err != nil {
			t.Fatal(err)
		}
		// The roll starts from the prior's date.
		d := set.ValuationDate.AddDate(0, -months+1, -set.ValuationDate.Day())
		setValuationDate(t, dir, d.Format(time.DateOnly))
		m, err := runner.LoadModel(runner.Options{Projection: proj, Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir(), ReportingProjectionKeys: true})
		if err != nil {
			t.Fatal(err)
		}
		ro, err := m.RollWith(months, t.TempDir(), runner.RollOptions{HoldingsOptional: true})
		if err != nil {
			t.Fatal(err)
		}
		setValuationDate(t, dir, set.ValuationDate.Format(time.DateOnly))
		// Written over the files the lines read (the ladder reads the same
		// file names); lines sharing a layout roll it alike.
		layouts := map[string]string{}
		for _, l := range set.Lines {
			rl := ro.Line(l.Name)
			if rl == nil {
				t.Fatalf("no rolled in-force for %s", l.Name)
			}
			abs := func(p string) string {
				if filepath.IsAbs(p) {
					return p
				}
				return filepath.Join(dir, p)
			}
			write(t, abs(l.Inforce), string(rl.Inforce))
			if was, ok := layouts[abs(l.InforceLayout)]; ok && was != string(rl.Layout) {
				t.Fatalf("lines share %s and roll it differently", l.InforceLayout)
			}
			layouts[abs(l.InforceLayout)] = string(rl.Layout)
		}
		for p, body := range layouts {
			write(t, p, body)
		}
	}
}

// zeroItem reports whether an item is 0 to the cent.
func zeroItem(v float64) bool { return math.Abs(v) < 0.005 }

// TestIFRS17PayoutRollForward (D1, D12): the payout case's groups at
// initial recognition at the first close, with P₀ the January single
// premiums less acquisition costs from the actuals file shared by the
// groups' premiums paid, and by subsequent measurement at the next two
// closes, every item by hand, opening plus items the closing to the cent.
func TestIFRS17PayoutRollForward(t *testing.T) {
	c := newCSMChain(t, true, nil)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2}, csmClose{date: csmD3})
	p := c.ps[0]
	paid := c.paidFrom(t, p, "spia", "2026-01-01")
	total := 0.0
	for _, v := range paid {
		total += v
	}
	if !csmNear(total, 3107520) {
		t.Fatalf("the payout records paid %.2f, the fixture says 3,107,520.00", total)
	}
	us := units(t, p)
	sumP0 := 0.0
	for _, u := range sortedUnits(us) {
		g := 0.0
		for _, id := range us[u]["spia"] {
			g += paid[id]
		}
		p0 := (3107520.00 - 76550.40) * g / 3107520.00
		sumP0 += p0
		x := scalar(t, p, "ifrs17/fcf_locked/unit="+u) + scalar(t, p, "ifrs17/ra/unit="+u) - p0
		it := csmItems(t, p, u)
		if !csmNear(it["csm"], math.Max(0, -x)) || !csmNear(it["loss_component"], math.Max(0, x)) {
			t.Errorf("%s: CSM %.2f, LC %.2f; by hand %.2f, %.2f (P₀ %.2f)", u, it["csm"], it["loss_component"], math.Max(0, -x), math.Max(0, x), p0)
		}
		if it["accretion"] != 0 || it["release"] != 0 {
			t.Errorf("%s at initial recognition: accretion %v, release %v", u, it["accretion"], it["release"])
		}
	}
	if !csmNear(sumP0, 3030969.60) {
		t.Errorf("the groups' P₀ add to %.2f, not the premiums less acquisition 3,030,969.60", sumP0)
	}
	for k := range c.ps {
		c.handCSM(t, k)
	}
	// ifrs17_cohorts.csv: one row per cohort, as valued, the notice first.
	for _, p := range c.ps {
		raw, err := os.ReadFile(filepath.Join(p.Dir, compile.IFRS17GroupsFile))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(raw), "have not been vetted") {
			t.Errorf("%s: %s has no unvetted note", p.Date, compile.IFRS17GroupsFile)
		}
		rows := csvRows(t, filepath.Join(p.Dir, compile.IFRS17GroupsFile))
		us := units(t, p)
		if len(rows) != len(us) {
			t.Fatalf("%s: %d rows for %d groups", p.Date, len(rows), len(us))
		}
		for _, r := range rows {
			u := groupsRowUnit(r)
			if why := cohortColumnWrong(r); why != "" {
				t.Errorf("%s: %s", p.Date, why)
			}
			it := csmItems(t, p, u)
			_, ref := balance(t, p, u, "locked_in_curve")
			lrc := scalar(t, p, "ifrs17/lrc/unit="+u)
			if r["entity"] != "payout_co" || !csmNear(num(t, r["csm"]), it["csm"]) || !csmNear(num(t, r["loss_component"]), it["loss_component"]) ||
				!csmNear(num(t, r["release"]), it["release"]) || !csmNear(num(t, r["lrc"]), lrc) || r["locked_in_curve"] != ref ||
				!csmNear(num(t, r["fcf_locked"]), scalar(t, p, "ifrs17/fcf_locked/unit="+u)) {
				t.Errorf("%s %s: row %v", p.Date, u, r)
			}
		}
	}
	// The payout groups are onerous: their loss component runs off by the
	// allocation, and the experience of the in-force file moves it.
	for _, u := range sortedUnits(units(t, c.ps[2])) {
		for k := 1; k < 3; k++ {
			if it := csmItems(t, c.ps[k], u); it["lc_allocation"] <= 0 {
				t.Errorf("%s %s: no loss component allocation (%v)", c.ps[k].Date, u, it)
			}
		}
	}
}

// mixedChain runs the mixed fixture's three closes: a fresh start, the
// second with contracts initially recognized in the period, an actuals
// file and (lapse, unless "") a lapse change, the third a curve move only
// (the in-force rolled, no actuals; edit3 adds to it).
func mixedChain(t *testing.T, lapse string, edit3 func(t *testing.T, dir string)) *csmChain {
	c := newCSMChain(t, false, nil)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: mixedClose2(lapse)}, csmClose{date: csmD3, edit: func(t *testing.T, dir string) {
		rolledInforce(3)(t, dir)
		if edit3 != nil {
			edit3(t, dir)
		}
	}})
	return c
}

// TestIFRS17CSMHand: every item of every group at each close of the mixed
// fixture equals the hand calculation (handCSM) from the rung values in
// movements.csv, the actuals file, the prior close's paths and the curves.
func TestIFRS17CSMHand(t *testing.T) {
	c := mixedChain(t, "", nil)
	for k := range c.ps {
		c.handCSM(t, k)
	}
	// The second close exercises every kind of item somewhere but the
	// loss component's reversal: at a fresh start no cohort opens with a
	// loss component (IP1 §1), so none is reversed here
	// (TestIFRS17OnerousAndReversal checks a reversal by hand).
	seen := map[string]bool{}
	for _, u := range sortedUnits(units(t, c.ps[1])) {
		for part, v := range csmItems(t, c.ps[1], u) {
			if !zeroItem(v) {
				seen[part] = true
			}
		}
	}
	for _, part := range []string{"new", "accretion", "experience", "premium_experience", "loss_on_onerous", "lc_allocation", "release"} {
		if !seen[part] {
			t.Errorf("no group has a %s item at the second close", part)
		}
	}
}

// TestIFRS17FreshStart: at the first close a group of contracts all
// issued before the period starts fresh (P₀ = 0): CSM and loss are
// max(0, ∓(F + R)); no group has accretion or release.
func TestIFRS17FreshStart(t *testing.T) {
	c := newCSMChain(t, false, nil)
	p := c.close(t, csmClose{date: csmD1})
	c.handCSM(t, 0)
	fresh := 0
	for _, u := range sortedUnits(units(t, p)) {
		it := csmItems(t, p, u)
		if it["accretion"] != 0 || it["release"] != 0 || it["lc_allocation"] != 0 {
			t.Errorf("%s at the first close: accretion %v, release %v, allocation %v", u, it["accretion"], it["release"], it["lc_allocation"])
		}
		if strings.Contains(u, "/2026/") {
			continue // contracts issued in the period: P₀ their premiums paid
		}
		fresh++
		fr := scalar(t, p, "ifrs17/fcf_locked/unit="+u) + scalar(t, p, "ifrs17/ra/unit="+u)
		// IP1 §1.2 (D1): no loss component; a margin only against an asset.
		if !csmNear(it["csm"], math.Max(0, -fr)) || it["loss_component"] != 0 || it["loss_on_onerous"] != 0 {
			t.Errorf("%s: CSM %.2f, LC %.2f; F + R %.2f", u, it["csm"], it["loss_component"], fr)
		}
	}
	if fresh == 0 {
		t.Fatal("no group starts fresh")
	}
	// The liability for remaining coverage: per group F (current) + R +
	// CSM, summed by entity.
	sum := 0.0
	for u := range units(t, p) {
		lrc := scalar(t, p, "ifrs17/fcf_current/unit="+u) + scalar(t, p, "ifrs17/ra/unit="+u) + csmItems(t, p, u)["csm"]
		if got := scalar(t, p, "ifrs17/lrc/unit="+u); !csmNear(got, lrc) {
			t.Errorf("%s: lrc %.2f, by hand %.2f", u, got, lrc)
		}
		sum += lrc
	}
	if got := scalar(t, p, "ifrs17/lrc_entity/entity=ifrs_co"); !csmNear(got, sum) {
		t.Errorf("entity: lrc %.2f, the groups' %.2f", got, sum)
	}
}

// TestIFRS17OnerousAndReversal: whole life's lapses raised at the second
// close make profitable groups onerous (the CSM to 0, a loss component
// built); at the third the lapses go back, the loss component is reversed
// first and the rest raises the CSM; both by hand.
func TestIFRS17OnerousAndReversal(t *testing.T) {
	high := "[0.9]"
	c := mixedChain(t, high, func(t *testing.T, dir string) { wlLapse(t, dir, high, "[0.08, 0.06, 0.05, 0.04, 0.03]") })
	c.handCSM(t, 1)
	c.handCSM(t, 2)
	made := 0
	for _, u := range sortedUnits(units(t, c.ps[1])) {
		if !strings.Contains(u, "/whole_life/") {
			continue
		}
		open, at2, at3 := csmItems(t, c.ps[0], u), csmItems(t, c.ps[1], u), csmItems(t, c.ps[2], u)
		if open["csm"] <= 0 || at2["csm"] != 0 || at2["loss_component"] <= 0 {
			continue
		}
		made++
		if at2["loss_on_onerous"] <= 0 || at2["non_economic"] >= 0 {
			t.Errorf("%s made onerous: %v", u, at2)
		}
		if !csmNear(at3["lc_reversal"], at2["loss_component"]) || at3["csm"] <= 0 || at3["loss_component"] != 0 {
			t.Errorf("%s recovered: the loss component %.2f reversed by %.2f, CSM %.2f, LC %.2f", u, at2["loss_component"], at3["lc_reversal"], at3["csm"], at3["loss_component"])
		}
	}
	if made == 0 {
		t.Fatal("the lapse change made no group onerous")
	}
}

// TestIFRS17CurveMoveLeavesCSM: at the third close only the curves move
// (the in-force as expected, no actuals, no assumption change): every CSM
// changes by accretion and release only, and the loss component by its
// allocation, while the current fulfillment cash flows move on the
// economic rung.
func TestIFRS17CurveMoveLeavesCSM(t *testing.T) {
	c := mixedChain(t, "", nil)
	p, prior := c.ps[2], c.ps[1]
	mv := moves(t, p)
	moved := false
	for _, u := range sortedUnits(units(t, p)) {
		it, open := csmItems(t, p, u), csmItems(t, prior, u)
		for _, part := range []string{"new", "model_setup", "experience", "non_economic", "premium_experience", "investment_component_experience", "lc_reversal", "loss_on_onerous"} {
			if !zeroItem(it[part]) {
				t.Errorf("%s: %s %.6f on a curve move", u, part, it[part])
			}
		}
		if !csmNear(it["csm"], open["csm"]+it["accretion"]-it["release"]) || !csmNear(it["loss_component"], open["loss_component"]-it["lc_allocation"]) {
			t.Errorf("%s: %v from %v", u, it, open)
		}
		if math.Abs(mv[u+"|fcf_current|economic"]) > 1 {
			moved = true
		}
	}
	if !moved {
		t.Fatal("the curve move moved no group's current fulfillment cash flows")
	}
}

// rolledSpots is a curve's annual effective spots by month term (spots[0]
// unused) seen k months on, on its own forwards: D(m) = (1 + s(m))^(−m/12),
// beyond the last term the last one-month forward held; the rolled spot at
// m is (D(m + k) ÷ D(k))^(−12/m) − 1.
func rolledSpots(spots []float64, k int) []float64 {
	last := len(spots) - 1
	d := func(m int) float64 {
		if m <= last {
			return math.Pow(1+spots[m], -float64(m)/12)
		}
		dl, dp := math.Pow(1+spots[last], -float64(last)/12), math.Pow(1+spots[last-1], -float64(last-1)/12)
		return dl * math.Pow(dl/dp, float64(m-last))
	}
	out := make([]float64, len(spots))
	for m := 1; m <= last; m++ {
		out[m] = math.Pow(d(m+k)/d(k), -12/float64(m)) - 1
	}
	return out
}

// TestIFRS17RolledLockedCurve: the locked-in curve each close writes is
// the prior's rolled forward on its own forwards to the close's date, and
// the expected rung's fcf_locked reads that same curve (the model setup
// rung, at the prior's date, the prior's).
func TestIFRS17RolledLockedCurve(t *testing.T) {
	c := newCSMChain(t, true, nil)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2}, csmClose{date: csmD3})
	const terms = 360
	for k := 1; k < 3; k++ {
		p, prior := c.ps[k], c.ps[k-1]
		n := monthsBetween(t, prior.Date, p.Date)
		for _, u := range sortedUnits(units(t, p)) {
			_, was := balance(t, prior, u, "locked_in_curve")
			_, now := balance(t, p, u, "locked_in_curve")
			if was == now {
				t.Fatalf("%s %s: the locked-in curve is not rolled", p.Date, u)
			}
			before, _ := c.curveSpots(t, was, terms+n)
			after, date := c.curveSpots(t, now, terms)
			if date != p.Date {
				t.Errorf("%s %s: the rolled curve is dated %s", p.Date, u, date)
			}
			want := rolledSpots(before, n)
			for m := 1; m <= terms; m++ {
				if math.Abs(after[m]-want[m]) > 1e-12 {
					t.Fatalf("%s %s: rolled spot at %d months %.15g, by hand %.15g", p.Date, u, m, after[m], want[m])
				}
			}
			for rung, ref := range map[string]string{"expected": now, "economic": now, "model_setup": was} {
				o, ok := c.runs[k].Report.Output("aoc/ifrs17/" + rung + "/ifrs17/locked/unit=" + u)
				r, _ := o.(*compile.Result)
				if !ok || r == nil || r.Refs["locked_in_curve"] != ref {
					t.Errorf("%s %s: the %s rung's locked-in curve is not %s (%v)", p.Date, u, rung, ref, o)
				}
			}
			o, ok := c.runs[k].Report.Output("aoc/ifrs17/expected/ifrs17/fcf_locked/unit=" + u)
			if r, _ := o.(*compile.Result); !ok || r == nil || len(r.Scalars) == 0 {
				t.Errorf("%s %s: no fcf_locked on the expected rung", p.Date, u)
			}
		}
	}
}

// TestIFRS17LCRunsOff: groups whose contracts all leave the in-force
// between two closes (an owner question: valued with F = R = 0 and no
// coverage units left). At the later close an onerous group's loss
// component is allocated in full (52) and a profitable group's CSM is
// released in full (44(e), B119); each has balance rows closing at 0 and
// its row in ifrs17_groups.csv, the close signs and Verify reproduces it.
// At the third close neither is valued.
func TestIFRS17LCRunsOff(t *testing.T) {
	c := newCSMChainWith(t, true, 4, addShortLine)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: leaveShort}, csmClose{date: csmD3})
	var shorts []string
	for _, u := range sortedUnits(units(t, c.ps[0])) {
		if len(units(t, c.ps[0])[u]["short"]) > 0 {
			shorts = append(shorts, u)
		}
	}
	onerous, profitable := false, false
	balances := csvRows(t, filepath.Join(c.ps[1].Dir, "balances.csv"))
	groups := csvRows(t, filepath.Join(c.ps[1].Dir, compile.IFRS17GroupsFile))
	for _, short := range shorts {
		at1, at2 := csmItems(t, c.ps[0], short), csmItems(t, c.ps[1], short)
		onerous = onerous || at1["loss_component"] > 0
		profitable = profitable || at1["csm"] > 0
		for _, s := range []string{"fcf_current", "fcf_locked", "ra"} {
			if v := scalar(t, c.ps[1], "ifrs17/"+s+"/unit="+short); v != 0 {
				t.Errorf("%s with no records: %s is %v", short, s, v)
			}
		}
		// The loss component allocated in full, the CSM released in full.
		lc := at1["loss_component"] - at2["lc_reversal"] + at2["loss_on_onerous"]
		csm := at1["csm"] + at2["new"] + at2["accretion"] + at2["model_setup"] + at2["experience"] + at2["non_economic"] + at2["premium_experience"] + at2["investment_component_experience"] - at2["lc_reversal"] + at2["loss_on_onerous"]
		if at2["loss_component"] != 0 || at2["csm"] != 0 || !csmNear(at2["lc_allocation"], lc) || !csmNear(at2["release"], csm) {
			t.Errorf("%s with no contracts left: %v (at the first close %v)", short, at2, at1)
		}
		// A balance row for each, closing at 0, and a row in ifrs17_groups.csv.
		rows := 0
		for _, r := range balances {
			if r["unit"] == short && (r["name"] == "csm" || r["name"] == "loss_component") {
				rows++
				if v, _ := strconv.ParseFloat(r["value"], 64); v != 0 {
					t.Errorf("balance %s %s closes at %v", r["unit"], r["name"], v)
				}
			}
		}
		if rows != 2 {
			t.Errorf("%d CSM and loss component balance rows for %s, want 2", rows, short)
		}
		// Its row at the later close has the entity and block it had.
		row := func(rows []map[string]string) map[string]string {
			for _, r := range rows {
				if groupsRowUnit(r) == short {
					return r
				}
			}
			return nil
		}
		was, now := row(csvRows(t, filepath.Join(c.ps[0].Dir, compile.IFRS17GroupsFile))), row(groups)
		switch {
		case now == nil:
			t.Errorf("no ifrs17_groups.csv row for %s", short)
		case was == nil || now["entity"] == "" || now["block"] == "" || now["entity"] != was["entity"] || now["block"] != was["block"]:
			t.Errorf("%s: entity %q, block %q at the later close, %v at the first", short, now["entity"], now["block"], was)
		}
		// Valued once: not at the third close.
		if o, err := rungraph.ReadScalars(filepath.Join(c.ps[2].Dir, period.ResultsFolder), "ifrs17/csm/unit="+short); err == nil && len(o.Scalars) > 0 {
			t.Errorf("%s is valued again at the third close: %v", short, o.Scalars)
		}
	}
	// At the third close the line has no cohort: its sum is 0, said in words.
	if o, err := rungraph.ReadScalars(filepath.Join(c.ps[2].Dir, period.ResultsFolder), "ifrs17/lrc_line/line=short"); err != nil || len(o.Scalars) == 0 || o.Scalars[0].Value != 0 ||
		!slices.Contains(o.Notes, "No cohort is in the product short.") {
		t.Errorf("the short-term line's sum at the third close: %+v, %v", o, err)
	}
	if !onerous || !profitable {
		t.Fatalf("the short-term line's groups %v: onerous %v, profitable %v", shorts, onerous, profitable)
	}
	if v, err := c.f.Verify(context.Background(), c.ps[1].Date); err != nil {
		t.Errorf("verify %s: %v (%+v)", c.ps[1].Date, err, v)
	}
}

// shortHeader is the short-term line's in-force columns.
const shortHeader = "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"

// addShortLine adds the payout case a line short of three two-year term
// contracts issued 2026-01-10, in the first close's period so they are tested for a loss (one onerous, one profitable group).
func addShortLine(t *testing.T, dir string) {
	write(t, filepath.Join(dir, "inforce", "short.csv"), shortHeader+
		"Q01,T1,M,40,2026-01-10,1000000,0.00,1,annual,2,1500.00,N,,,N,,2,,standard,nonsmoker,short\n"+
		"Q02,T1,F,42,2026-01-10,1000000,0.00,1,annual,2,1500.00,N,,,N,,2,,standard,nonsmoker,short\n"+
		"Q03,T1,F,30,2026-01-10,1000000,0.00,1,annual,2,9000.00,N,,,N,,2,,standard,nonsmoker,short\n")
	raw, err := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "projection.yaml"), string(raw)+"  - name: short\n    product: term\n    inforce: inforce/short.csv\n    inforce_layout: ../inforce/life_layout.yaml\n    assumptions: ../assumptions/term.yaml\n")
}

// leaveShort: every contract of the short-term line has left.
func leaveShort(t *testing.T, dir string) {
	write(t, filepath.Join(dir, "inforce", "short.csv"), shortHeader)
}

// TestIFRS17CSMReopen: re-opening the second close and signing it again
// with another actuals file changes the third close's CSM once it is run
// again, and Verify reproduces both closes, on several workers.
func TestIFRS17CSMReopen(t *testing.T) {
	var second, third map[string]string
	c := newCSMChainWith(t, false, 4, nil)
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: mixedClose2("")})
	second = inforceFiles(t, c.dir)
	c.close(t, csmClose{date: csmD3})
	third = inforceFiles(t, c.dir)
	before := map[string]float64{}
	for _, u := range sortedUnits(units(t, c.ps[2])) {
		before[u] = csmItems(t, c.ps[2], u)["csm"]
	}
	p2, err := c.f.Reopen(csmD2, "restate the actuals")
	if err != nil {
		t.Fatal(err)
	}
	restoreFiles(t, second)
	setValuationDate(t, c.dir, csmD2)
	replaceIn(t, filepath.Join(c.dir, "actuals", "2026-04-30.csv"), "wl,,premiums,15200.00", "wl,,premiums,25200.00")
	if err := p2.Refresh(c.model.Files); err != nil {
		t.Fatal(err)
	}
	c.run(t, p2)
	if err := p2.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	restoreFiles(t, third)
	setValuationDate(t, c.dir, csmD3)
	p3, err := c.f.Reopen(csmD3, "prior restated")
	if err != nil {
		t.Fatal(err)
	}
	if err := p3.Refresh(c.model.Files); err != nil {
		t.Fatal(err)
	}
	c.run(t, p3)
	if err := p3.Sign("A. Actuary"); err != nil {
		t.Fatal(err)
	}
	for i, d := range []string{csmD2, csmD3} {
		if c.ps[i+1], err = c.f.Get(d); err != nil {
			t.Fatal(err)
		}
	}
	c.handCSM(t, 1)
	c.handCSM(t, 2)
	changed := 0
	for u, was := range before {
		if now := csmItems(t, c.ps[2], u)["csm"]; !csmNear(now, was) {
			changed++
		}
	}
	if changed == 0 {
		t.Fatal("the restated actuals changed no CSM at the third close")
	}
	for _, d := range []string{csmD1, csmD2, csmD3} {
		if v, err := c.f.Verify(context.Background(), d); err != nil {
			t.Errorf("verify %s: %v (%+v)", d, err, v)
		}
	}
}

// inforceFiles are the model's in-force folder's files and their bodies.
func inforceFiles(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(filepath.Join(dir, "inforce"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		raw, err := os.ReadFile(p)
		out[p] = string(raw)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func restoreFiles(t *testing.T, files map[string]string) {
	t.Helper()
	for p, body := range files {
		write(t, p, body)
	}
}

// TestIFRS17PremiumExperienceSetting: under premium_experience:
// current_service the CSM has no premium item (the difference goes to
// revenue, IF4, once merged); every other item is unchanged by hand.
func TestIFRS17PremiumExperienceSetting(t *testing.T) {
	c := newCSMChain(t, false, func(t *testing.T, dir string) {
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "  current_curve: ifrs_rf\n", "  current_curve: ifrs_rf\n  premium_experience: current_service\n")
	})
	if c.premiumExperience() {
		t.Fatal("the setting did not take")
	}
	c.closes(t, csmClose{date: csmD1}, csmClose{date: csmD2, edit: mixedClose2("")})
	c.handCSM(t, 1)
	p, prior := c.ps[1], c.ps[0]
	differs := false
	act := actualRows(t, p)
	expected := 0.0
	for _, u := range sortedUnits(units(t, prior)) {
		if strings.Contains(u, "/whole_life/") {
			expected += sumPath(path(t, prior, "ifrs17/fcf_locked/unit="+u+"/premiums"), 3)
		}
	}
	joiners := 0.0
	for _, v := range c.paidFrom(t, p, "wl", "2026-02-01") {
		joiners += v
	}
	differs = !csmNear(act["wl|premiums"]-joiners, expected)
	if !differs {
		t.Fatal("the fixture's whole life premiums are as expected: the setting is not exercised")
	}
	for _, u := range sortedUnits(units(t, p)) {
		if v := csmItems(t, p, u)["premium_experience"]; v != 0 {
			t.Errorf("%s: premium experience %v under current_service", u, v)
		}
	}
}

// TestIFRS17SumsByMember: with two entities (deal_t moved to its own),
// each per-line, per-block and per-entity sum adds only its own cohorts:
// the fulfillment cash flows, risk adjustment and liability for remaining
// coverage of the entity's cohorts, the liability of the line's and
// block's. A cohort is in one block, so never spans entities (IP1 §4.1);
// with the general block by whole block its cohorts span its lines, so
// are in the block's and entity's sums only (IP1 §4.7).
func TestIFRS17SumsByMember(t *testing.T) {
	twoEntities := func(t *testing.T, dir string) {
		write(t, filepath.Join(dir, "entities.yaml"), "format_version: 1\nentities:\n  - {name: ifrs_co, year_end: 12-31}\n  - {name: other_co, year_end: 12-31}\n")
		replaceIn(t, filepath.Join(dir, "blocks.yaml"), "{name: deal_t, entity: ifrs_co", "{name: deal_t, entity: other_co")
	}
	wholeBlock := func(t *testing.T, dir string) {
		replaceIn(t, filepath.Join(dir, "valuations", "ifrs17.yaml"), "ifrs17:\n", "ifrs17:\n  blocks:\n    general: {cohorts_by: whole_block}\n")
	}
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, dir string)
	}{
		{"two entities", twoEntities},
		{"cohorts over a block's lines", wholeBlock},
		{"two entities, one block by whole block", func(t *testing.T, dir string) { twoEntities(t, dir); wholeBlock(t, dir) }},
	} {
		t.Run(tc.name, func(t *testing.T) { checkSumsByMember(t, newCSMChainWith(t, false, 1, tc.setup)) })
	}
}

// checkSumsByMember checks each lrc sum, and the entities' fcf_current and
// ra, against its own groups worked out from each group's records. A line
// or block sums only the groups wholly in it, and says so when it leaves
// out a group over several; the lines' sums plus those groups are the
// entity's.
func checkSumsByMember(t *testing.T, c *csmChain) {
	t.Helper()
	p := c.close(t, csmClose{date: csmD1})
	blockOf := map[string]string{"term": "general", "wl": "general", "spia": "general", "term_coins": "deal_t"}
	entityOf := map[string]string{"general": "ifrs_co", "deal_t": c.entityOf("deal_t")}
	want := map[string]float64{}
	spanning := map[string]float64{} // entity → its groups over several lines
	leftOut := map[string]bool{}     // the line and block sums leaving one out
	for u, lines := range units(t, p) {
		lrc := scalar(t, p, "ifrs17/lrc/unit="+u)
		ents, blocks := map[string]bool{}, map[string]bool{}
		for l := range lines {
			ents[entityOf[blockOf[l]]], blocks[blockOf[l]] = true, true
		}
		if len(ents) != 1 {
			t.Fatalf("%s spans entities %v", u, slices.Sorted(maps.Keys(ents)))
		}
		if len(blocks) != 1 {
			t.Fatalf("%s spans blocks %v", u, slices.Sorted(maps.Keys(blocks)))
		}
		e, b := slices.Collect(maps.Keys(ents))[0], slices.Collect(maps.Keys(blocks))[0]
		if !strings.HasSuffix(u, "/"+e) || !strings.HasPrefix(u, b+"/") {
			t.Errorf("%s: its label does not start with its block %s and end with its entity %s", u, b, e)
		}
		for l := range lines {
			if len(lines) == 1 {
				want["lrc_line/line="+l] += lrc
			} else {
				leftOut["lrc_line/line="+l] = true
			}
		}
		for b := range blocks {
			if len(blocks) == 1 {
				want["lrc_block/block="+b] += lrc
			} else {
				leftOut["lrc_block/block="+b] = true
			}
		}
		if len(lines) > 1 {
			spanning[e] += lrc
		}
		for _, s := range []string{"fcf_current", "ra", "lrc"} {
			want[s+"_entity/entity="+e] += scalar(t, p, "ifrs17/"+s+"/unit="+u)
		}
	}
	for _, e := range slices.Sorted(maps.Values(entityOf)) {
		if want["lrc_entity/entity="+e] == 0 {
			t.Fatalf("entity %s has no liability: the test needs groups in it", e)
		}
	}
	for _, id := range slices.Sorted(maps.Keys(want)) {
		if got := scalar(t, p, "ifrs17/"+id); !csmNear(got, want[id]) {
			t.Errorf("%s: %.2f, its own groups %.2f", id, got, want[id])
		}
	}
	// The note on each line or block sum leaving a group out, on no other.
	for _, kind := range []string{"lrc_line/line=", "lrc_block/block="} {
		for _, m := range []string{"term", "wl", "spia", "term_coins", "general", "deal_t"} {
			o, err := rungraph.ReadScalars(filepath.Join(p.Dir, period.ResultsFolder), "ifrs17/"+kind+m)
			if err != nil {
				continue
			}
			if said := slices.Contains(o.Notes, compile.SpanningNote); said != leftOut[kind+m] {
				t.Errorf("%s%s: spanning note %v, leaves a group out %v (%q)", kind, m, said, leftOut[kind+m], o.Notes)
			}
		}
	}
	// The lines' sums and the groups over several lines are the entity's,
	// with nothing counted twice.
	for _, e := range slices.Sorted(maps.Values(entityOf)) {
		lines := spanning[e]
		for l, b := range blockOf {
			if entityOf[b] == e {
				if o, err := rungraph.ReadScalars(filepath.Join(p.Dir, period.ResultsFolder), "ifrs17/lrc_line/line="+l); err == nil && len(o.Scalars) > 0 {
					lines += o.Scalars[0].Value
				}
			}
		}
		if got := scalar(t, p, "ifrs17/lrc_entity/entity="+e); !csmNear(got, lines) {
			t.Errorf("entity %s: %.2f, its lines' sums and its groups over several lines %.2f", e, got, lines)
		}
	}
	if len(leftOut) > 0 {
		t.Logf("sums leaving out a group over several lines or blocks: %v", slices.Sorted(maps.Keys(leftOut)))
	}
}

// entityOf is a block's entity in the chain's blocks.yaml.
func (c *csmChain) entityOf(block string) string {
	raw, _ := os.ReadFile(filepath.Join(c.dir, "blocks.yaml"))
	_, rest, _ := strings.Cut(string(raw), "{name: "+block+", entity: ")
	e, _, _ := strings.Cut(rest, ",")
	return e
}
