package gui

import (
	"bytes"
	"encoding/csv"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// usStatShort is the two-entity fixture's server with entity a's valuation
// at a 3-year horizon (as the fixture's tests of several closes run).
func usStatShort(t *testing.T) (*Server, string) {
	t.Helper()
	s, dir := usStatServer(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, _ := os.ReadFile(file)
	if err := os.WriteFile(file, bytes.Replace(raw, []byte("horizon_years: 60"), []byte("horizon_years: 3"), 1), 0o644); err != nil {
		t.Fatal(err)
	}
	return s, dir
}

// usStatCloseDir is the valuation's current close's folder.
func usStatCloseDir(t *testing.T, closes string) string {
	t.Helper()
	idx, err := period.Scan(closes)
	if err != nil || len(idx.Periods) == 0 {
		t.Fatalf("no close in %s: %v", closes, err)
	}
	return idx.Periods[len(idx.Periods)-1].Dir
}

// closeScalar is a node's scalar of the close (owner "" any).
func closeScalar(t *testing.T, dir, node, name, owner string) float64 {
	t.Helper()
	o, err := rungraph.ReadScalars(filepath.Join(dir, period.ResultsFolder), node)
	if err != nil {
		t.Fatalf("%s: %v", node, err)
	}
	for _, s := range o.Scalars {
		if s.Name == name && (owner == "" || s.Owner == owner) {
			return s.Value
		}
	}
	t.Fatalf("%s has no %s for %q: %+v", node, name, owner, o)
	return 0
}

// closeBalance is a balance of the close's balances.run.csv by entity,
// block and name.
func closeBalance(t *testing.T, dir, entity, block, name string) float64 {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "balances.run.csv"))
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comment = '#'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows[1:] {
		if row[1] == entity && row[2] == block && row[4] == name {
			v, err := strconv.ParseFloat(row[6], 64)
			if err != nil {
				t.Fatal(err)
			}
			return v
		}
	}
	t.Fatalf("no balance %s/%s/%s", entity, block, name)
	return 0
}

// policySums are the close's VM-20 reserves by policy summed by group:
// the minimum net premium reserve and the allocated excess.
func policySums(t *testing.T, dir string) (npr, excess map[string]float64) {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "vm20_reserves.csv"))
	if err != nil {
		t.Fatal(err)
	}
	r := csv.NewReader(bytes.NewReader(raw))
	r.Comment = '#'
	rows, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	g, n, x := slices.Index(rows[0], "group"), slices.Index(rows[0], "minimum_npr"), slices.Index(rows[0], "allocated_excess")
	npr, excess = map[string]float64{}, map[string]float64{}
	for _, row := range rows[1:] {
		a, _ := strconv.ParseFloat(row[n], 64)
		b, _ := strconv.ParseFloat(row[x], 64)
		npr[row[g]] += a
		excess[row[g]] += b
	}
	return npr, excess
}

// tableOf is the results' table of id.
func tableOf(t *testing.T, r valuationResults, id string) resultsTable {
	t.Helper()
	for _, x := range r.Tables {
		if x.ID == id {
			return x
		}
	}
	t.Fatalf("no table %s: %+v", id, r.Tables)
	return resultsTable{}
}

// tableLine is a table's line named name.
func tableLine(t *testing.T, x resultsTable, name string) resultsLine {
	t.Helper()
	for _, l := range x.Lines {
		if l.Name == name {
			return l
		}
	}
	t.Fatalf("table %s has no line %s: %+v", x.ID, name, x.Lines)
	return resultsLine{}
}

// isAmount reports whether a cell holds want as the engine wrote it, to
// the last digit, written as Results writes it.
func isAmount(c resultsCell, want float64) bool {
	return c.Value != nil && math.Abs(*c.Value-want) <= 1e-9*math.Max(1, math.Abs(want)) && c.Text == resultsAmount(&want).Text
}

// UP3 §4.1 and §4.5 on the API: entity a's first close (a 3-year horizon,
// the whole life group certified for the stochastic exclusion ratio test),
// never run then run. Never run, EBS's sentence and a dash on Home. Run,
// every amount is the close's own: each block's reserves its balances,
// the entity's total, credit and reserve before reinsurance its nodes
// (the legacy formula reserves' summed over its blocks; the statutory
// credit the reserve before less after); each group's net premium reserve
// its reserves by policy, its deterministic, stochastic and VM-20
// reserves its nodes; the shaded cell the one that sets the reserve and
// the greatest of the three; "Passed the test" and "Certified" where the
// fixture has them; the exclusion tests' ratios and results; Home's
// headline the statutory reserve.
func TestUSStatResults(t *testing.T) {
	s, dir := usStatShort(t)
	if r := resultsOf(t, s, "a_stat"); r.Empty != resultsNeverRun || len(r.Tables) > 0 {
		t.Fatalf("never run: %+v", r)
	}
	if row := valuationHomeRow(t, s, "a_stat"); row["headline"] != nil {
		t.Errorf("Home's headline before a run: %v", row["headline"])
	}
	usStatSave(t, s, map[string]any{"members": map[string]any{inSetCertfied: map[string]any{"a_wl/all_other": "marked"}}})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "a_stat")
	cd := usStatCloseDir(t, filepath.Join(dir, "a", "closes"))
	if r.Empty != "" || len(r.Missing) != 0 {
		t.Fatalf("after the run: empty %q, note %+v", r.Empty, r.Missing)
	}

	// The statutory reserve by block.
	res := tableOf(t, r, "reserve")
	if want := []string{"Block", "Legacy formula reserves", "VM-20", "Statutory reserve"}; !slices.Equal(res.Columns, want) || res.Heading != "Statutory reserve, after reinsurance" {
		t.Errorf("the reserve's table: %q %q", res.Heading, res.Columns)
	}
	for _, b := range []string{"a_term", "a_ulsg", "a_wl"} {
		l := tableLine(t, res, b)
		for i, name := range []string{"legacy_reserve", "vm20_reserve", "reserve"} {
			if b != "a_term" && name == "legacy_reserve" {
				if l.Cells[i].Value != nil || l.Cells[i].Text != resultsDash {
					t.Errorf("%s holds no legacy record: %+v", b, l.Cells[i])
				}
				continue
			}
			if want := closeBalance(t, cd, "a", b, name); !isAmount(l.Cells[i], want) {
				t.Errorf("%s %s: %+v, the close's %v", b, name, l.Cells[i], want)
			}
		}
	}
	total, credit, pre := tableLine(t, res, "a"), tableLine(t, res, "credit"), tableLine(t, res, "before")
	if total.Kind != "total" || total.Label != "Company A" || credit.Kind != "quiet" || credit.Label != "Credit for reinsurance" || pre.Kind != "quiet" || pre.Label != "Before reinsurance" {
		t.Errorf("the lines beneath the blocks: %+v %+v %+v", total, credit, pre)
	}
	legacy := closeBalance(t, cd, "a", "a_term", "legacy_reserve")
	legacyPre := closeBalance(t, cd, "a", "a_term", "legacy_reserve_pre")
	vm20 := closeScalar(t, cd, "us_stat/vm20.allocation", "vm20_reserve_entity", "a")
	stat := closeScalar(t, cd, "us_stat/reserve_entity/entity=a", "reserve_entity", "a")
	statPre := closeScalar(t, cd, "us_stat/reserve_pre_entity/entity=a", "reserve_pre_entity", "a")
	for i, want := range []float64{legacy, vm20, stat} {
		if !isAmount(total.Cells[i], want) {
			t.Errorf("the entity's total, column %d: %+v, the close's %v", i, total.Cells[i], want)
		}
	}
	for i, want := range []float64{closeBalance(t, cd, "a", "a_term", "legacy_credit"), closeBalance(t, cd, "a", "", "vm20_credit"), statPre - stat} {
		if !isAmount(credit.Cells[i], want) {
			t.Errorf("the credit, column %d: %+v, the close's %v", i, credit.Cells[i], want)
		}
	}
	for i, want := range []float64{legacyPre, closeBalance(t, cd, "a", "", "vm20_reserve_pre"), statPre} {
		if !isAmount(pre.Cells[i], want) {
			t.Errorf("before reinsurance, column %d: %+v, the close's %v", i, pre.Cells[i], want)
		}
	}

	// VM-20 by group.
	groups := tableOf(t, r, "groups")
	if want := []string{"Group", "Net premium reserve", "Deterministic reserve", "Stochastic reserve", "VM-20 reserve"}; !slices.Equal(groups.Columns, want) || groups.Heading != "VM-20 by group" {
		t.Errorf("the groups' table: %q %q", groups.Heading, groups.Columns)
	}
	if !strings.HasSuffix(groups.Line, "The shaded one sets it.") {
		t.Errorf("the line beneath the groups: %q", groups.Line)
	}
	npr, excess := policySums(t, cd)
	var nprTotal, resTotal float64
	for _, g := range []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"} {
		l := tableLine(t, groups, g)
		minimum := closeScalar(t, cd, "us_stat/vm20.minimum", "vm20.minimum", g)
		nprTotal += npr[g]
		resTotal += minimum
		if !isAmount(l.Cells[0], npr[g]) || !isAmount(l.Cells[3], minimum) {
			t.Errorf("%s: net premium reserve %+v (the close's %v), VM-20 reserve %+v (the close's %v)", g, l.Cells[0], npr[g], l.Cells[3], minimum)
		}
		// The whole life group passes both tests: no deterministic reserve.
		if g == "a_wl/all_other" {
			if l.Cells[1].Value != nil || !l.Cells[1].Reason || l.Cells[1].Text != "Passed the test" {
				t.Errorf("%s: deterministic reserve %+v", g, l.Cells[1])
			}
		} else if dr := closeScalar(t, cd, "us_stat/vm20.dr_max/unit="+g, "vm20.dr_max", ""); !isAmount(l.Cells[1], dr) {
			t.Errorf("%s: deterministic reserve %+v, the close's %v", g, l.Cells[1], dr)
		}
		// Each group passes the stochastic exclusion ratio test, or is
		// certified as passing it: no stochastic reserve.
		if want := map[string]string{"a_wl/all_other": "Certified"}[g]; l.Cells[2].Value != nil || !l.Cells[2].Reason || l.Cells[2].Text != cmpOr(want, "Passed the test") {
			t.Errorf("%s: stochastic reserve %+v", g, l.Cells[2])
		}
		var shaded []int
		greatest := 0.0
		for i, c := range l.Cells[:3] {
			if c.Sets {
				shaded = append(shaded, i)
			}
			if c.Value != nil {
				greatest = math.Max(greatest, *c.Value)
			}
		}
		if len(shaded) != 1 || *l.Cells[shaded[0]].Value != greatest {
			t.Errorf("%s: the shaded cell %v is not the greatest of %+v", g, shaded, l.Cells)
		}
		if want := 0; excess[g] > 0 {
			want = 1
			if shaded[0] != want {
				t.Errorf("%s: an excess of %v, and the shaded cell is %d", g, excess[g], shaded[0])
			}
		} else if shaded[0] != want {
			t.Errorf("%s: no excess, and the shaded cell is %d", g, shaded[0])
		}
	}
	gt := tableLine(t, groups, "a")
	if !isAmount(gt.Cells[0], nprTotal) || !isAmount(gt.Cells[3], resTotal) || gt.Cells[1].Text != "" || gt.Cells[2].Text != "" {
		t.Errorf("the groups' total: %+v", gt.Cells)
	}

	// The exclusion tests.
	tests := tableOf(t, r, "tests")
	want := map[string][3]string{
		"a_term/term":    {"%", "Passed", "Not available for term"},
		"a_ulsg/ulsg":    {"%", "Passed", "Failed"},
		"a_wl/all_other": {resultsDash, "Certified", "Passed"},
	}
	for g, w := range want {
		l := tableLine(t, tests, g)
		if w[0] == "%" {
			ratio := closeScalar(t, cd, "us_stat/vm20.set_ok/unit="+g, "vm20.set_ok", "")
			if l.Cells[0].Value == nil || *l.Cells[0].Value != ratio {
				t.Errorf("%s: the ratio %+v, the close's %v", g, l.Cells[0], ratio)
			}
		} else if l.Cells[0].Text != w[0] {
			t.Errorf("%s: the ratio %+v", g, l.Cells[0])
		}
		if l.Cells[1].Text != w[1] || l.Cells[2].Text != w[2] {
			t.Errorf("%s: the tests %q, %q, want %q", g, l.Cells[1].Text, l.Cells[2].Text, w)
		}
	}
	// Both strategies ran: the line names which gave the larger for each.
	if r.AlternativeHeading != "Alternative investment strategy" || !strings.Contains(r.Alternative, "deterministic reserve for") {
		t.Errorf("the strategies' line: %q %q", r.AlternativeHeading, r.Alternative)
	}

	// Home: the statutory reserve after reinsurance.
	if row := valuationHomeRow(t, s, "a_stat"); row["headline"] != "Statutory reserve "+amountText(stat) {
		t.Errorf("Home's headline: %v, the close's %v", row["headline"], stat)
	}
}

// cmpOr is a, or b when a is "".
func cmpOr(a, b string) string {
	if a == "" {
		return b
	}
	return a
}

// valuationHomeRow is Home's row of a valuation.
func valuationHomeRow(t *testing.T, s *Server, name string) map[string]any {
	t.Helper()
	for _, r := range homeRows(homeOf(t, s)) {
		if r["name"] == name {
			return r
		}
	}
	t.Fatalf("Home has no row %s", name)
	return nil
}

// UP3 §4.2 and §4.3 on the API: the stochastic scenario file cleared (and
// the stochastic exclusion ratio test not run, so the stochastic reserve
// is wanted): each stochastic reserve says "No scenario file" and the
// note says so once, linking to Scenarios and rates; the Moody's series
// cleared: every reserve of the groups says "No Moody's series" and the
// note links to Liabilities.
func TestUSStatResultsNotCalculated(t *testing.T) {
	for _, c := range []struct {
		name   string
		values map[string]any
		cell   string
		cells  []int
		note   string
		href   string
	}{
		{"no stochastic scenario file", map[string]any{inRunSet: "false", "market:shock_sets.vm20_stochastic": nil}, "No scenario file", []int{2, 3},
			"Stochastic scenarios is blank, so the stochastic reserve is not calculated.", "#/valuation/a_stat/scenarios"},
		{"no Moody's series", map[string]any{"block:us_stat.vm20.npr_rates.series": nil}, "No Moody's series", []int{1, 2, 3},
			"Moody's monthly average yields is blank, so the net premium reserve is not calculated.", "#/valuation/a_stat/liabilities"},
	} {
		t.Run(c.name, func(t *testing.T) {
			s, _ := usStatShort(t)
			usStatSave(t, s, map[string]any{"values": c.values})
			if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
				t.Fatalf("the run: %+v", end)
			}
			r := resultsOf(t, s, "a_stat")
			if len(r.Missing) != 1 || r.Missing[0].Text != c.note || r.Missing[0].Href != c.href || r.Missing[0].Link == "" {
				t.Errorf("the note: %+v", r.Missing)
			}
			groups := tableOf(t, r, "groups")
			for _, g := range []string{"a_term/term", "a_ulsg/ulsg", "a_wl/all_other"} {
				l := tableLine(t, groups, g)
				for _, i := range c.cells {
					if l.Cells[i].Text != c.cell || !l.Cells[i].Reason || l.Cells[i].Value != nil {
						t.Errorf("%s, column %d: %+v", g, i, l.Cells[i])
					}
				}
			}
		})
	}
}

// UP3 §4.4 on the API: Results carries the refusal for UL_B_M45, a
// legacy guarantee with death benefit option B, once and links to Covered
// business.
func TestUSStatResultsNotValued(t *testing.T) {
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, d := range []string{"regimes", "testdata", "tables"} {
		if err := os.CopyFS(filepath.Join(root, d), os.DirFS(filepath.Join(repo, d))); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(root, "testdata/reporting/us_stat_two_entities")
	refusedBlock(t, dir, "ul_db_b")
	run := filepath.Join(root, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: testdata/reporting/us_stat_two_entities/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	reportingOK(t, s, "POST", "/api/valuation/close?name=a_stat", map[string]any{"date": "2026-01-31"})
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	entries, err := closeEntries(usStatCloseDir(t, filepath.Join(dir, "a", "closes")))
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, e := range entries {
		if e.Category == "information" && strings.Contains(e.Text, " is not valued: ") && !slices.Contains(said, e.Text) {
			said = append(said, e.Text)
		}
	}
	const refusal = "1 universal life record issued 2015-06-01 is not valued: Actuarigo has no AG 38 Step 2 for universal life with a secondary guarantee with a specified amount plus fund death benefit."
	if !slices.Equal(said, []string{refusal}) {
		t.Fatalf("the close's refusals: got %q, want %q for UL_B_M45", said, refusal)
	}
	r := resultsOf(t, s, "a_stat")
	for _, x := range said {
		n := 0
		for _, m := range r.Missing {
			if m.Text == x {
				n++
				if m.Href != "#/valuation/a_stat/covered" || m.Link != "Covered business ›" {
					t.Errorf("%q links %q %q", x, m.Href, m.Link)
				}
			}
		}
		if n != 1 {
			t.Errorf("said %d times, want once: %q", n, x)
		}
	}
	if len(r.Missing) != len(said) {
		t.Errorf("the note's lines %+v, the close's sentences %q", r.Missing, said)
	}
}

// ACT-353 on the page: with a line of block iul crediting the asset
// portfolio's earned rate, no VM-20 figure of the entity is shown over its
// other blocks (its total, credit and before reinsurance, and the total of
// the groups), and the note says why once, linking to Covered business.
func TestUSStatResultsEarnedRateLine(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	root := t.TempDir()
	repo, _ := filepath.Abs("../..")
	for _, d := range []string{"regimes", "testdata", "tables"} {
		if err := os.CopyFS(filepath.Join(root, d), os.DirFS(filepath.Join(repo, d))); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(root, "testdata/us_stat/fixture_iul_assumptions.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	edited := bytes.Replace(raw, []byte("declared_rate_by_policy_year: [0.035]"), []byte("declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}"), 1)
	if bytes.Equal(edited, raw) {
		t.Fatal("the fixture's iul has no declared rate to change")
	}
	valuation := filepath.Join(root, "testdata/reporting/us_stat_all_products/valuation.yaml")
	setup, err := os.ReadFile(valuation)
	if err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(root, "run.yaml")
	for name, text := range map[string]string{
		file:                                   string(edited),
		valuation:                              string(setup) + "financials: ../../../financials.yaml\n",
		filepath.Join(root, "financials.yaml"): "format_version: 3\ninvestment_income: asset_portfolio\ninitial_surplus: 0\n",
		run:                                    "projection: testdata/reporting/us_stat_all_products/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n",
	} {
		if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	s, err := New(run, Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	reportingOK(t, s, "POST", "/api/valuation/close?name=us_stat_all", map[string]any{"date": "2026-01-31"})
	if end := runValuationOf(t, s, "us_stat_all"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	r := resultsOf(t, s, "us_stat_all")
	reserve := tableOf(t, r, "reserve")
	none := func(what string, c resultsCell) {
		t.Helper()
		if c.Value != nil || c.Text != resultsAmount(nil).Text {
			t.Errorf("%s: %+v, want no amount", what, c)
		}
	}
	// Columns: legacy, VM-20, statutory.
	for _, name := range []string{"iul", "co", "credit", "before"} {
		none(name+" VM-20", tableLine(t, reserve, name).Cells[1])
		none(name+" statutory", tableLine(t, reserve, name).Cells[2])
	}
	for _, name := range []string{"term", "wl", "ul", "iswl"} {
		for i, c := range tableLine(t, reserve, name).Cells {
			if c.Value == nil {
				t.Errorf("block %s, column %d has no amount: %+v", name, i, c)
			}
		}
	}
	total := tableLine(t, tableOf(t, r, "groups"), "co").Cells
	none("the groups' net premium reserve", total[0])
	none("the groups' reserve", total[len(total)-1])
	const why = "Block iul is not valued: its line iul credits the asset portfolio's earned rate, and a US statutory close does not value such a line."
	if len(r.Missing) != 1 || r.Missing[0].Text != why || r.Missing[0].Href != "#/valuation/us_stat_all/covered" {
		t.Errorf("the note: %+v, want %q", r.Missing, why)
	}
}
