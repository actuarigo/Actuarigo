package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// dealFile is a deal: 80% funds withheld of a closed block (modco), in
// force from the valuation date, with a ceding commission on the ceded
// reserve.
const dealFile = `deal: Closed block 2026
treaties:
  - name: fw_closed_block
    form: modco
    reinsurer: Reinsurer A
    quota_share: 0.80
    allowance_pct_of_premium_by_policy_year: [0.02]
    modco_rate: 0.04
    effective: valuation_date
    initial_ceding_commission_pct_of_ceded_reserve: 0.03
`

// ownWL is the whole life line's own treaty: YRT above a retention on the
// NAR the deal leaves.
const ownWL = `treaties:
  - name: yrt_excess
    form: yrt
    excess_of_retention: 50000
    applies_to_retained: true
    rates: {table: TD/yrt_rates_made_up.csv, scalar: 1.0}
`

// dealRun is a whole life, an FDA and a term line; reinsurance is each
// line's reinsurance value, by name. files are written next to the
// projection (TD in them is the testdata folder). It returns the output
// folder, or the error of Check.
func dealRun(t *testing.T, files map[string]string, reinsurance map[string]string, scenarios string) (string, error) {
	t.Helper()
	td, _ := filepath.Abs("../../testdata")
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.ReplaceAll(body, "TD/", td+"/")), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	line := func(name, product, inforce, layout, assumptions string) string {
		s := "  - name: " + name + "\n    product: " + product + "\n    inforce: " + td + "/" + inforce + "\n    inforce_layout: " + td + "/inforce/" + layout +
			"\n    assumptions: " + td + "/" + assumptions + "\n"
		if r := reinsurance[name]; r != "" {
			s += "    reinsurance:" + r + "\n"
		}
		return s
	}
	fdaBasis := "liability_assumptions_fda.yaml"
	if scenarios != "" {
		fdaBasis = "fda_three_scenarios.yaml" // reads interest_scenarios_3.yaml
	}
	body := "valuation_date: 2026-01-31\nhorizon_years: 20\ntime_step: monthly\n" + scenarios + "lines_of_business:\n" +
		line("wl", "whole_life", "modelpoints_wl.csv", "actuarigo_standard.yaml", "liability_assumptions_wl.yaml") +
		line("fda", "fda", "modelpoints_fda.csv", "actuarigo_fda.yaml", fdaBasis) +
		line("term", "term", "modelpoints_term.csv", "actuarigo_standard.yaml", "liability_assumptions_term.yaml")
	proj := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(proj, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "out")
	o := Options{Projection: withPVReserves(t, withFixtureScenarios(t, proj)), Nonforfeiture: td + "/nonforfeiture/preneed_us_snfl.yaml", Financials: "none", Out: out, Workers: 1}
	if scenarios != "" {
		o.Scenarios = "all"
	}
	if err := Check(o); err != nil {
		return "", err
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	return out, nil
}

func mustDealRun(t *testing.T, files map[string]string, reinsurance map[string]string, scenarios string) string {
	t.Helper()
	out, err := dealRun(t, files, reinsurance, scenarios)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// dealLines are the lines of the deal tests: the whole life line names the
// deal and its own file, the FDA line the deal alone, and the term line the
// deal with term's own allowance (override) or the deal alone.
func dealLines(override bool) map[string]string {
	term := "\n      - deal.yaml"
	if override {
		term = "\n      - file: deal.yaml\n        allowance_overrides:\n          fw_closed_block: [0.05]"
	}
	return map[string]string{"wl": "\n      - deal.yaml\n      - own_wl.yaml", "fda": " deal.yaml", "term": term}
}

// withoutColumns is a CSV's text with some columns left out.
func withoutColumns(t *testing.T, path string, drop ...string) string {
	t.Helper()
	rows := readCSV(t, path)
	var keep []int
	for i, h := range rows[0] {
		if !slices.Contains(drop, h) {
			keep = append(keep, i)
		}
	}
	var b strings.Builder
	for _, r := range rows {
		for _, i := range keep {
			b.WriteString(r[i] + ",")
		}
		b.WriteString("\n")
	}
	return b.String()
}

// compareFolders reports every file of folder a that differs from b's;
// within the named files, the named columns are left out of the
// comparison.
func compareFolders(t *testing.T, a, b string, ignore map[string][]string) {
	t.Helper()
	names, err := os.ReadDir(a)
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		pa, pb := filepath.Join(a, n.Name()), filepath.Join(b, n.Name())
		if cols, ok := ignore[n.Name()]; ok {
			if x, y := withoutColumns(t, pa, cols...), withoutColumns(t, pb, cols...); x != y {
				t.Errorf("%s differs (besides %s):\n%s\n%s", n.Name(), strings.Join(cols, ", "), x[:min(len(x), 3000)], y[:min(len(y), 3000)])
			}
			continue
		}
		ra, _ := os.ReadFile(pa)
		rb, err := os.ReadFile(pb)
		if err != nil || !bytes.Equal(ra, rb) {
			t.Errorf("%s differs:\n%s\n%s", n.Name(), ra[:min(len(ra), 3000)], rb[:min(len(rb), 3000)])
		}
	}
}

// Two lines name one deal; the whole life line also names its own YRT
// file. The whole life line projects as a one-file line holding the same
// treaties in the same order; reinsurance_deals.csv is the sum of the
// lines' funds withheld blocks, and has no YRT.
func TestDealAcrossLines(t *testing.T) {
	files := map[string]string{"deal.yaml": dealFile, "own_wl.yaml": ownWL,
		"combined.yaml": strings.Replace(strings.Replace(dealFile, "deal: Closed block 2026\n", "", 1), "treaties:\n", "", 1) + strings.Replace(ownWL, "treaties:\n", "", 1)}
	files["combined.yaml"] = "treaties:\n" + files["combined.yaml"]
	out := mustDealRun(t, files, dealLines(true), "")

	// The whole life line as a one-file line of the same treaties.
	one := dealLines(true)
	one["wl"] = " combined.yaml"
	ref := mustDealRun(t, files, one, "")
	compareFolders(t, filepath.Join(out, "wl"), filepath.Join(ref, "wl"), map[string][]string{
		"aggregate_summary.csv":     {"reinsurance_basis", "reinsurance_sha256", "projection_sha256"}, // two projection files
		"reinsurance_cashflows.csv": {"deal"},                                                         // the combined file is no deal
	})
	sum := readTable(t, filepath.Join(out, "wl", "aggregate_summary.csv"))
	if got := sum.rows[0][sum.head["reinsurance_basis"]]; !strings.HasSuffix(got, string(filepath.Separator)+"own_wl.yaml") || !strings.Contains(got, string(filepath.Separator)+"deal.yaml; ") {
		t.Errorf("reinsurance_basis %q", got)
	}

	// The deal and reinsurer columns of a line's file.
	rc := readTable(t, filepath.Join(out, "wl", "reinsurance_cashflows.csv"))
	head := readCSV(t, filepath.Join(out, "wl", "reinsurance_cashflows.csv"))[0]
	if strings.Join(head[:5], ",") != "treaty,deal,form,reinsurer,group" {
		t.Errorf("head %v", head[:5])
	}
	for _, r := range rc.rows {
		deal, re := r[rc.head["deal"]], r[rc.head["reinsurer"]]
		if r[0] == "fw_closed_block" && (deal != "Closed block 2026" || re != "Reinsurer A") || r[0] == "yrt_excess" && (deal != "" || re != "") {
			t.Fatalf("row %v", r[:5])
		}
	}

	// The deal's totals.
	deals := readTable(t, filepath.Join(out, "reinsurance_deals.csv"))
	if len(deals.rows) != 240 {
		t.Fatalf("%d rows, want 240 (one treaty, 20 years)", len(deals.rows))
	}
	r0 := deals.rows[0]
	if r0[deals.head["deal"]] != "Closed block 2026" || r0[deals.head["treaty"]] != "fw_closed_block" || r0[deals.head["reinsurer"]] != "Reinsurer A" ||
		r0[deals.head["form"]] != "modco" || r0[deals.head["lines"]] != "wl;fda;term" {
		t.Fatalf("row %v", r0[:7])
	}
	lineRows := map[string]map[string][]string{}
	lineHead := map[string]table{}
	for _, l := range []string{"wl", "fda", "term"} {
		tb := readTable(t, filepath.Join(out, l, "reinsurance_cashflows.csv"))
		lineRows[l] = map[string][]string{}
		for _, r := range tb.rows {
			if r[0] == "fw_closed_block" && r[tb.head["group"]] == projection.TotalLabel {
				lineRows[l][r[tb.head["month"]]] = r
			}
		}
		lineHead[l] = tb
		for _, r := range deals.rows {
			if lineRows[l][r[deals.head["month"]]] == nil {
				t.Fatalf("%s: no month %s", l, r[deals.head["month"]])
			}
		}
	}
	moved := false
	for _, r := range deals.rows {
		for c := range deals.head {
			if slices.Contains([]string{"deal", "treaty", "reinsurer", "form", "lines", "month", "period_start"}, c) {
				continue
			}
			want := 0.0
			for _, l := range []string{"wl", "fda", "term"} {
				if tb := lineHead[l]; tb.head[c] > 0 {
					want += tb.num(t, lineRows[l][r[deals.head["month"]]], c)
				}
			}
			got := deals.num(t, r, c)
			if math.Abs(got-want) > 2e-6 { // each file rounds to 6 decimals
				t.Fatalf("month %s %s: %v, the lines sum to %v", r[deals.head["month"]], c, got, want)
			}
			moved = moved || got != 0
		}
	}
	if !moved {
		t.Error("the deal ceded nothing")
	}
}

// The deal's totals are the lines' treaty totals added, exactly.
func TestDealTotalsExact(t *testing.T) {
	agg := func(scale float64) *projection.Aggregate {
		a := projection.NewAggregate(3)
		ta := projection.NewTreatyAggregate("fw", reinsurance.Modco, 3)
		for i := range ta.Premiums {
			ta.Premiums[i], ta.Allowances[i], ta.ReserveEOM[i] = 0.1*scale*float64(i+1), 0.03*scale, 1/3.0*scale
		}
		a.ByTreaty = []*projection.TreatyAggregate{ta, projection.NewTreatyAggregate("own", reinsurance.YRT, 3)}
		return a
	}
	deal := &reinsurance.Treaty{Name: "fw", Form: reinsurance.Modco, File: "deal.yaml", Deal: "D"}
	own := &reinsurance.Treaty{Name: "own", Form: reinsurance.YRT, File: "own.yaml"}
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{"a": agg(1), "b": agg(7.1)}}
	lines := []projection.Line{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	treaties := map[string]*reinsurance.Treaties{"a": {Treaties: []*reinsurance.Treaty{deal, own}}, "b": {Treaties: []*reinsurance.Treaty{deal}}}
	got := dealTotals(company, lines, treaties, 3)
	if len(got) != 1 || got[0].total.Name != "fw" || strings.Join(got[0].lines, ";") != "a;b" {
		t.Fatalf("deals %+v", got)
	}
	for i := 0; i < 3; i++ {
		a, b := company.Groups["a"].ByTreaty[0], company.Groups["b"].ByTreaty[0]
		if got[0].total.Premiums[i] != 0+a.Premiums[i]+b.Premiums[i] || got[0].total.ReserveEOM[i] != 0+a.ReserveEOM[i]+b.ReserveEOM[i] {
			t.Fatalf("month %d: %v %v", i, got[0].total.Premiums[i], got[0].total.ReserveEOM[i])
		}
	}
	// No deal: no file.
	dir := t.TempDir()
	if err := writeDeals(dir, company, lines, map[string]*reinsurance.Treaties{"a": {Treaties: []*reinsurance.Treaty{own}}}, 3, projection.Settings{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "reinsurance_deals.csv")); !os.IsNotExist(err) {
		t.Errorf("reinsurance_deals.csv written with no deal: %v", err)
	}
}

// An allowance override on the term line's link changes its allowances
// and nothing on the other lines.
func TestDealAllowanceOverride(t *testing.T) {
	files := map[string]string{"deal.yaml": dealFile, "own_wl.yaml": ownWL}
	with := mustDealRun(t, files, dealLines(true), "")
	without := mustDealRun(t, files, dealLines(false), "")
	for _, l := range []string{"wl", "fda"} {
		compareFolders(t, filepath.Join(with, l), filepath.Join(without, l), map[string][]string{
			"aggregate_summary.csv": {"reinsurance_basis", "projection_sha256"}, // two runs' folders and projection files
		})
	}
	a := readTable(t, filepath.Join(with, "term", "reinsurance_cashflows.csv"))
	b := readTable(t, filepath.Join(without, "term", "reinsurance_cashflows.csv"))
	seen := false
	for i, r := range a.rows {
		x, y := a.num(t, r, "allowances"), b.num(t, b.rows[i], "allowances")
		if y != 0 {
			seen = true
			if math.Abs(x/y-2.5) > 1e-4 && math.Abs(x-2.5*y) > 1e-5 {
				t.Fatalf("row %d: allowance %v with the override, %v without", i, x, y)
			}
		}
		if a.num(t, r, "ceded_premiums") != b.num(t, b.rows[i], "ceded_premiums") {
			t.Fatalf("row %d: ceded premiums moved", i)
		}
	}
	if !seen {
		t.Error("no allowance on the term line")
	}
}

// A line's files are checked together: treaty names unique across them,
// overrides on a coinsurance or modco treaty of the file, and a deal that
// can't cover a product says so.
func TestDealErrors(t *testing.T) {
	for _, c := range []struct {
		name  string
		files map[string]string
		lines map[string]string
		want  []string
	}{
		{"duplicate", map[string]string{"deal.yaml": dealFile, "dup.yaml": strings.Replace(dealFile, "deal: Closed block 2026\n", "", 1)},
			map[string]string{"wl": "\n      - deal.yaml\n      - dup.yaml"}, []string{"line wl", "treaty fw_closed_block is in both", "deal.yaml and ", "dup.yaml"}},
		{"not in file", map[string]string{"deal.yaml": dealFile},
			map[string]string{"term": "\n      - file: deal.yaml\n        allowance_overrides:\n          nope: [0.05]"}, []string{"line term", "deal.yaml", "treaty nope is not in the file"}},
		{"yrt override", map[string]string{"own_wl.yaml": ownWL},
			map[string]string{"wl": "\n      - file: own_wl.yaml\n        allowance_overrides:\n          yrt_excess: [0.05]"}, []string{"line wl", "own_wl.yaml", "treaty yrt_excess is yrt, which has no allowance"}},
		{"other key", map[string]string{"deal.yaml": dealFile},
			map[string]string{"term": "\n      - file: deal.yaml\n        quota_share: 0.5"}, []string{"quota_share"}},
		{"deal on an annuity", map[string]string{"deal.yaml": dealFile + strings.Replace(ownWL, "treaties:\n", "", 1)},
			map[string]string{"fda": " deal.yaml"}, []string{"deal Closed block 2026 (", "deal.yaml) can't cover fda: its treaty yrt_excess is YRT, which fda doesn't take"}},
		{"layer on an annuity", map[string]string{"deal.yaml": strings.Replace(dealFile, "    quota_share: 0.80\n", "    quota_share: 0.80\n    layer_limit: 1000000\n", 1)},
			map[string]string{"fda": " deal.yaml"}, []string{"deal Closed block 2026 (", "can't cover fda: its treaty fw_closed_block has a layer_limit, which fda doesn't take"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := dealRun(t, c.files, c.lines, "")
			if err == nil {
				t.Fatal("no error")
			}
			for _, w := range c.want {
				if !strings.Contains(err.Error(), w) {
					t.Errorf("error %q\nwants %q", err, w)
				}
			}
		})
	}
}

// A multi-scenario run writes reinsurance_deals.csv in each scenario's
// folder.
func TestDealByScenario(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	files := map[string]string{"deal.yaml": strings.Replace(dealFile, "modco_rate: 0.04", "modco_rate: {tenor: 10y}", 1), "own_wl.yaml": ownWL}
	out := mustDealRun(t, files, dealLines(false), "scenarios: {interest: "+td+"/interest_scenarios_3.yaml}\n")
	var firsts []string
	for _, sc := range []string{"1", "2", "3"} {
		tb := readTable(t, filepath.Join(out, "scenario_"+sc, "reinsurance_deals.csv"))
		firsts = append(firsts, tb.rows[100][tb.head["modco_adjustment"]])
	}
	if firsts[0] == firsts[1] || firsts[1] == firsts[2] {
		t.Errorf("modco adjustments by scenario: %v", firsts)
	}
	if _, err := os.Stat(filepath.Join(out, "reinsurance_deals.csv")); !os.IsNotExist(err) {
		t.Errorf("a multi-scenario run's top folder has reinsurance_deals.csv: %v", err)
	}
}
