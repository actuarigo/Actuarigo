package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/projection"
)

// The earned rate fixture's lines, fia and iul, both read the pool's
// earned rate. tr07 is a high-yield trust account (9% coupons), against the
// starter portfolio's 4-6.5%.
const tr07Holdings = `asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate
H1,fixed,120000,120000,121000,0.0900,2,2034-06-30,,,BB,
H2,fixed,60000,60000,60500,0.0950,2,2032-12-31,,,BB,
`

// structuredEarned writes, beside the fixture's projection.yaml, a
// projection with structure: the fixture's text, a tr07 portfolio of
// holdings (when not ""), and blocks and segments files. It returns the
// projection's path.
func structuredEarned(t *testing.T, dir, name, holdings, blocks, segments string) string {
	t.Helper()
	body := readFile(t, filepath.Join(dir, "projection.yaml"))
	if holdings != "" {
		if err := os.WriteFile(filepath.Join(dir, "assets", "tr07.csv"), []byte(holdings), 0o644); err != nil {
			t.Fatal(err)
		}
		body = strings.Replace(body, "asset_strategies:", `  - name: tr07
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - {name: tr07, file: assets/tr07.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}

asset_strategies:`, 1)
	}
	body += "\nstructure: {blocks: " + name + "_blocks.yaml, segments: " + name + "_segments.yaml}\n"
	for f, text := range map[string]string{name + ".yaml": body, name + "_blocks.yaml": blocks, name + "_segments.yaml": segments} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return filepath.Join(dir, name+".yaml")
}

// standaloneFinancials adds to edits the fixture's financials with
// opening_assets.scale_to none: a model with a standalone segment refuses
// any other (VB01_11f).
func standaloneFinancials(t *testing.T, edits map[string]string) map[string]string {
	t.Helper()
	if edits == nil {
		edits = map[string]string{}
	}
	edits["financials.yaml"] = fileText(t, "financials.yaml", "{scale_to: liabilities_plus_surplus}", "{scale_to: none}")
	// The starter holdings sized as scale_to sized them for the general
	// segment (iul's opening liabilities and the surplus, 43,220.00).
	rows := strings.Split(strings.TrimSpace(readFile(t, "../../testdata/earned_portfolio/assets/holdings.csv")), "\n")
	out := rows[0] + "\n"
	for _, r := range rows[1:] {
		cells := strings.Split(r, ",")
		for _, k := range []int{2, 3, 4} { // par, book_value, market_value
			v, err := strconv.ParseFloat(cells[k], 64)
			if err != nil {
				t.Fatal(err)
			}
			cells[k] = strconv.FormatFloat(v*0.0065851396, 'f', 2, 64)
		}
		out += strings.Join(cells, ",") + "\n"
	}
	edits["assets/holdings.csv"] = out
	return edits
}

// runCapture runs o and returns its run log.
func runCapture(t *testing.T, o Options) (string, error) {
	t.Helper()
	var log bytes.Buffer
	o.Log = &log
	err := Run(context.Background(), o)
	return log.String(), err
}

// dropSHA blanks every value in a projection_sha256 column of a CSV.
func dropSHA(b []byte) []byte {
	lines := strings.Split(string(b), "\n")
	head := strings.Split(lines[0], ",")
	k := slices.Index(head, "projection_sha256")
	if k < 0 {
		return b
	}
	for i := 1; i < len(lines); i++ {
		cells := strings.Split(lines[i], ",")
		if k < len(cells) {
			cells[k] = ""
		}
		lines[i] = strings.Join(cells, ",")
	}
	return []byte(strings.Join(lines, "\n"))
}

// csvTree is every CSV under dir by its path relative to dir.
func csvTree(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Ext(p) != ".csv" {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		b, err := os.ReadFile(p)
		out[rel] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// One declared pooled segment of all the fixture's portfolios, one pooled
// block of both lines (the invisible defaults, written out): every CSV the
// run writes is byte-identical to the run without structure, but for
// structure_summary.csv (written only with structure) and run_inputs.csv
// (it names the projection file). The earned rate solve, the statements
// and the asset files go through the segment path (segments.go). The
// second case splits the holdings into two portfolios whose rows carry a
// segment column, and the segment takes them by where (so it loads its own
// holdings and caches them by scenario, assetsFor), on scenarios 1 and 2
// and a sensitivity.
func TestOneSegmentEqualsNoStructure(t *testing.T) {
	verifyInputs = false // the structure files are not recorded in run_inputs.csv (VB01_3c's flag)
	defer func() { verifyInputs = true }()
	holdings := strings.Split(strings.TrimSpace(readFile(t, "../../testdata/earned_portfolio/assets/holdings.csv")), "\n")
	withSegment := func(rows []string) string {
		out := holdings[0] + ",segment\n"
		for _, r := range rows {
			out += r + ",gen\n"
		}
		return out
	}
	for _, c := range []struct {
		name  string
		split bool
	}{{"one portfolio", false}, {"two portfolios by where, scenarios and a sensitivity", true}} {
		t.Run(c.name, func(t *testing.T) {
			var edits map[string]string
			segments := "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter]}\n"
			if c.split {
				half := 1 + (len(holdings)-1)/2
				edits = map[string]string{
					"assets/holdings.csv":  withSegment(holdings[1:half]),
					"assets/holdings2.csv": withSegment(holdings[half:]),
					"formats/assets/starter_bonds.yaml": readFile(t, "../../testdata/earned_portfolio/formats/assets/starter_bonds.yaml") +
						"  segment: {column: segment}\n",
					"projection.yaml": fileText(t, "projection.yaml", "\nasset_strategies:", `  - name: starter2
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - {name: starter2, file: assets/holdings2.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}

asset_strategies:`),
					"assets/interest_scenarios.csv": readFile(t, "../../testdata/earned_portfolio/assets/interest_scenarios.csv") +
						"2,0,0.0300,0.0320,0.0350,0.0380,0.0400\n2,60,0.0200,0.0220,0.0250,0.0280,0.0300\n",
					"sens_financials.yaml": "extends: financials.yaml\ninitial_surplus: 50000\n",
					"sensitivities.yaml":   "format_version: 2\nsensitivities:\n  - name: more_surplus\n    financials: sens_financials.yaml\n",
				}
				segments = "format_version: 1\nsegments:\n  - {name: general, entity: company, portfolios: [starter, starter2], where: {segment: gen}}\n"
			}
			dir := earnedModel(t, edits)
			opts := func(out string) Options {
				o := earnedOptions(dir, filepath.Join(t.TempDir(), out))
				if c.split {
					o.Scenarios = "1,2"
					o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
				}
				return o
			}
			plain := opts("plain")
			if log, err := runCapture(t, plain); err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			p := structuredEarned(t, dir, "one", "",
				"format_version: 1\nblocks:\n  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [fia, iul]}\n",
				segments)
			o := opts("one")
			o.Projection = p
			var pools []*segmentPool // the base run's and each sensitivity's
			lineWritten = func(_ *preparedLine, _ Options, sh shared, _ string, _ *lineResult) error {
				if sh.segments != nil && !slices.Contains(pools, sh.segments.pools[0]) {
					pools = append(pools, sh.segments.pools[0])
				}
				return nil
			}
			defer func() { lineWritten = nil }()
			log, err := runCapture(t, o)
			if err != nil {
				t.Fatalf("%v\n%s", err, log)
			}
			if !strings.Contains(log, "segment     general: pooled") {
				t.Fatalf("the run did not take the segment path:\n%s", log)
			}
			if c.split {
				if len(pools) == 0 {
					t.Fatal("no segment seen")
				}
				for _, sp := range pools {
					if sp.cfg == nil || len(sp.cfg.Portfolios) != 2 || len(sp.byScenario) != 2 {
						t.Errorf("segment %s: want its own holdings of two portfolios, cached for scenarios 1 and 2; cfg %v, cached %d",
							sp.name, sp.cfg != nil, len(sp.byScenario))
					}
				}
			}
			want, got := csvTree(t, plain.Out), csvTree(t, o.Out)
			for _, tree := range []map[string][]byte{want, got} { // the projection file's hash differs by construction
				for f, b := range tree {
					tree[f] = dropSHA(b)
				}
			}
			for _, tree := range []map[string][]byte{want, got} {
				for f := range tree {
					if b := filepath.Base(f); b == "run_inputs.csv" || b == "structure_summary.csv" {
						delete(tree, f)
					}
				}
			}
			if c.split && len(want) < 20 {
				t.Fatalf("only %d files written", len(want))
			}
			for f, w := range want {
				if g, ok := got[f]; !ok {
					t.Errorf("%s: not written with structure", f)
				} else if !bytes.Equal(w, g) {
					t.Errorf("%s differs with one segment of everything", f)
				}
			}
			for f := range got {
				if _, ok := want[f]; !ok {
					t.Errorf("%s: written only with structure", f)
				}
			}
		})
	}
}

// Two segments: fia in a standalone trust block on the high-yield tr07,
// iul in the general block on the starter portfolio. Each line reads its
// own segment's earned rate (its book yield at time 0, and well apart
// after), not the blend; the trust is short of its opening liabilities and
// the run log and structure_summary.csv say so; the company asset files
// are the segments' summed, and each segment's are in assets/<segment>/.
func TestSegmentsCreditOwnEarnedRate(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, standaloneFinancials(t, nil)) // scale_to is refused with a standalone segment (VB01_11f)
	p := structuredEarned(t, dir, "two", tr07Holdings,
		"format_version: 1\nblocks:\n"+
			"  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [iul]}\n"+
			"  - {name: deal7, entity: company, fungibility: standalone, segment: tr07, lines: [fia]}\n",
		"format_version: 1\nsegments:\n"+
			"  - {name: general, entity: company, portfolios: [starter]}\n"+
			"  - {name: tr07, entity: company, portfolios: [tr07], opening_cash: 10000}\n")
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "two"))
	o.Projection = p
	type applied struct {
		segment string
		net     []float64
	}
	last := map[string]applied{}
	earnedApplied = func(line, segment string, net []float64) { last[line] = applied{segment, slices.Clone(net)} }
	defer func() { earnedApplied = nil }()
	var built []*financials.Statement
	segmentStatements = func(_ int, statements []*financials.Statement) { built = statements }
	defer func() { segmentStatements = nil }()
	var logBuf bytes.Buffer
	o.Log = &logBuf
	sh, _ := projectedLines(t, o)
	exactSum(t, built)
	if last["fia"].segment != "tr07" || last["iul"].segment != "general" {
		t.Fatalf("segments read: fia %q, iul %q", last["fia"].segment, last["iul"].segment)
	}
	pool := func(name string) float64 {
		a, err := sh.segments.pool(name).assetsFor(sh.finCfg)
		if err != nil {
			t.Fatal(err)
		}
		return a.BookYield()
	}
	fia, iul := last["fia"].net, last["iul"].net
	if fia[0] != pool("tr07") || iul[0] != pool("general") {
		t.Errorf("time 0: fia reads %v (tr07's book yield %v), iul %v (general's %v)", fia[0], pool("tr07"), iul[0], pool("general"))
	}
	if !(pool("tr07") > pool("general")+0.02) {
		t.Fatalf("the fixture's yields: tr07 %v, general %v", pool("tr07"), pool("general"))
	}
	for _, m := range []int{12, 36, 60} {
		if !(fia[m] > iul[m]+0.01) {
			t.Errorf("month %d: fia credits off %v, iul off %v: fia should read the high-yield trust's rate", m+1, fia[m], iul[m])
		}
	}

	// The company asset files are the two segments' summed.
	company := readCSV(t, filepath.Join(o.Out, "asset_cashflows.csv"))
	segs := [][][]string{readCSV(t, filepath.Join(o.Out, "assets", "general", "asset_cashflows.csv")),
		readCSV(t, filepath.Join(o.Out, "assets", "tr07", "asset_cashflows.csv"))}
	for _, col := range []string{"book_value_eom", "cash_eom", "coupons", "net_investment_income", "liability_cash_flow"} {
		c := column(t, company, col)
		for r := 1; r < len(company); r++ {
			sum := 0.0
			for _, s := range segs {
				sum += num(t, s[r][column(t, s, col)])
			}
			if got := num(t, company[r][c]); math.Abs(got-sum) > 2e-6 {
				t.Fatalf("%s month %s: company %v, segments' sum %v", col, company[r][0], got, sum)
			}
		}
	}
	hold := readCSV(t, filepath.Join(o.Out, "asset_holdings_eoy.csv"))
	if hold[0][len(hold[0])-1] != "segment" {
		t.Errorf("company holdings header %v: want a segment column last", hold[0])
	}
	seen := map[string]bool{}
	for _, r := range hold[1:] {
		seen[r[len(r)-1]] = true
	}
	if !seen["general"] || !seen["tr07"] {
		t.Errorf("company holdings segments %v", seen)
	}

	// The trust holds 181,500 at market + accrued + 10,000 cash against
	// fia's opening liabilities of 200,000.
	log := logBuf.String()
	for _, l := range strings.Split(log, "\n") {
		if strings.HasPrefix(l, "segment ") || strings.HasPrefix(l, "earned rate") || strings.Contains(l, "short by") {
			t.Log(l)
		}
	}
	t.Logf("time 0 / month 13 / month 61 rates: fia (tr07) %.6f %.6f %.6f; iul (general) %.6f %.6f %.6f", fia[0], fia[12], fia[60], iul[0], iul[12], iul[60])
	if !strings.Contains(log, "deal7 (segment tr07): account holds ") {
		t.Errorf("no shortfall note in the run log:\n%s", log)
	}
	summary := readCSV(t, filepath.Join(o.Out, "structure_summary.csv"))
	short := column(t, summary, "segment_short_by")
	for _, r := range summary[1:] {
		if r[1] == "deal7" && !(num(t, r[short]) > 0) {
			t.Errorf("structure_summary.csv: deal7 short by %q", r[short])
		}
		if r[1] == "general" && r[short] != "" {
			t.Errorf("structure_summary.csv: general short by %q", r[short])
		}
	}

	// earned_rate_solve.csv has a row per segment.
	solves := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	if solves[0][2] != "segment" || len(solves) != 3 {
		t.Errorf("earned_rate_solve.csv: %v", solves)
	}
}

// opening_assets.scale_to other than none with a standalone segment is an
// error naming the setting and every standalone segment (VB01_11f); with
// pooled segments only it applies as before (TestOneSegmentEqualsNoStructure
// runs the fixture's scale_to: liabilities_plus_surplus on one pooled
// segment).
func TestScaleToRefusedWithStandalone(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, map[string]string{
		"financials.yaml": fileText(t, "financials.yaml", "{scale_to: liabilities_plus_surplus}", "{scale_to: liabilities}"),
	})
	p := structuredEarned(t, dir, "scaled", tr07Holdings,
		"format_version: 1\nblocks:\n"+
			"  - {name: deal8, entity: company, fungibility: standalone, segment: general, lines: [iul]}\n"+
			"  - {name: deal7, entity: company, fungibility: standalone, segment: tr07, lines: [fia]}\n",
		"format_version: 1\nsegments:\n"+
			"  - {name: general, entity: company, portfolios: [starter], opening_cash: 1000}\n"+
			"  - {name: tr07, entity: company, portfolios: [tr07], opening_cash: 10000}\n")
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "scaled"))
	o.Projection = p
	log, err := runCapture(t, o)
	want := "opening_assets.scale_to liabilities (" + filepath.Join(dir, "financials.yaml") + ") applies to pooled segments only, and the model has standalone segments general and tr07"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("err %v: want %q\n%s", err, want, log)
	}
	if strings.Contains(log, "is not applied to it") {
		t.Errorf("the old run-log note is still printed:\n%s", log)
	}
}

// exactSum checks, to the bit, that the company total's statement's asset
// projection is its segments' results summed, column by column and month
// by month (summed in the segments' order, from 0, as assets.Sum does).
func exactSum(t *testing.T, statements []*financials.Statement) {
	t.Helper()
	var all *financials.Statement
	for _, st := range statements {
		if st.Group == projection.TotalGroup {
			all = st
		}
	}
	if all == nil || all.Portfolio == nil || len(all.Segments) < 2 {
		t.Fatalf("no company statement on two or more segments")
	}
	total := reflect.ValueOf(all.Portfolio).Elem()
	cols := 0
	for k := range total.NumField() {
		f := total.Type().Field(k)
		if f.Type != reflect.TypeFor[[]float64]() || total.Field(k).IsNil() {
			continue
		}
		cols++
		got := total.Field(k).Interface().([]float64)
		for m := range got {
			sum := 0.0
			for _, g := range all.Segments {
				if col := reflect.ValueOf(g.Result).Elem().Field(k); !col.IsNil() {
					sum += col.Index(m).Float()
				}
			}
			if math.Float64bits(got[m]) != math.Float64bits(sum) {
				t.Fatalf("%s month %d: company %v, segments' sum %v", f.Name, m+1, got[m], sum)
			}
		}
	}
	if cols < 20 {
		t.Fatalf("only %d monthly columns checked", cols)
	}
}

// A segment whose pool runs out (a quarter of its liabilities' holdings,
// maturing early: the account is sold down to nothing) fails the run,
// naming the segment.
func TestSegmentPoolRunsOut(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, standaloneFinancials(t, nil)) // scale_to is refused with a standalone segment (VB01_11f)
	short := `asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate
S1,fixed,50000,50000,50000,0.0900,2,2026-07-31,,,BB,
`
	p := structuredEarned(t, dir, "out", short,
		"format_version: 1\nblocks:\n"+
			"  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [iul]}\n"+
			"  - {name: deal7, entity: company, fungibility: standalone, segment: tr07, lines: [fia]}\n",
		"format_version: 1\nsegments:\n"+
			"  - {name: general, entity: company, portfolios: [starter]}\n"+
			"  - {name: tr07, entity: company, portfolios: [tr07]}\n")
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "out"))
	o.Projection = p
	_, err := runCapture(t, o)
	if err == nil || !strings.Contains(err.Error(), "segment tr07's earned rate") || !strings.Contains(err.Error(), "line fia") {
		t.Fatalf("err %v: want the pool's base run out, naming segment tr07", err)
	}
}

// A segment whose pool runs out in one scenario of a multi-scenario run
// fails that scenario only, naming the segment: the trust holds a floating
// rate note maturing in 2030 and is never reinvested (kind: none): at 1%
// (scenario 1) its coupons and principal are paid out before the horizon,
// with fia in force; at 15% (scenario 2) they last it. Scenario 2's outputs are written, scenario 1's are not and
// the files across scenarios leave it out, and earned_rate_solve.csv has
// scenario 1 failed in segment tr07.
func TestSegmentPoolRunsOutOneScenario(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, standaloneFinancials(t, map[string]string{
		"projection.yaml": fileText(t, "projection.yaml",
			"    file: strategies/starter_fixed.yaml\n", "    file: strategies/starter_fixed.yaml\n  - name: hold\n    file: strategies/hold.yaml\n"),
		"strategies/hold.yaml":          "format_version: 3\nkind: none\ncash: {rate: 0, borrowing_rate: 0.04}\n",
		"assets/interest_scenarios.csv": "scenario,time,3m,1y,5y,10y,30y\n1,0,0.01,0.01,0.01,0.01,0.01\n2,0,0.15,0.15,0.15,0.15,0.15\n",
	}))
	float := `asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,default_rate
TF1,float,110000,110000,110000,0.0300,4,2030-01-31,3m,0.0050,A,
`
	p := structuredEarned(t, dir, "out", float,
		"format_version: 1\nblocks:\n"+
			"  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [iul]}\n"+
			"  - {name: deal7, entity: company, fungibility: standalone, segment: tr07, strategy: hold, lines: [fia]}\n",
		"format_version: 1\nsegments:\n"+
			"  - {name: general, entity: company, portfolios: [starter]}\n"+
			"  - {name: tr07, entity: company, portfolios: [tr07], opening_cash: 10000}\n")
	o := earnedOptions(dir, t.TempDir())
	o.Projection = p
	o.Scenarios = "1,2"
	log := runLogged(t, o)
	if want := "earned rate scenario 1: failed in pass "; !strings.Contains(log, want) || !strings.Contains(log, "line fia reads segment tr07's earned rate") {
		t.Errorf("log does not fail scenario 1 naming segment tr07:\n%s", log)
	}
	if _, err := os.Stat(filepath.Join(o.Out, "scenario_1")); !os.IsNotExist(err) {
		t.Errorf("the failed scenario has results: %v", err)
	}
	for _, f := range []string{"fia/aggregate_cashflows.csv", "iul/aggregate_cashflows.csv", "asset_cashflows.csv",
		"assets/tr07/asset_cashflows.csv", "assets/general/asset_cashflows.csv"} {
		if _, err := os.Stat(filepath.Join(o.Out, "scenario_2", f)); err != nil {
			t.Errorf("scenario 2 has no %s: %v", f, err)
		}
	}
	summary := readCSV(t, filepath.Join(o.Out, "scenario_summary.csv"))
	c := column(t, summary, "scenario")
	for _, r := range summary[1:] {
		if r[c] != "2" {
			t.Errorf("scenario_summary.csv has scenario %s", r[c])
		}
	}
	rows := readCSV(t, filepath.Join(o.Out, earnedSolveFile))
	if rows[0][2] != "segment" {
		t.Fatalf("earned_rate_solve.csv header %v: want a segment column", rows[0])
	}
	failed := false
	for _, r := range rows[1:] {
		switch {
		case r[1] == "1" && r[6] == "failed":
			failed = true
			if r[2] != "tr07" {
				t.Errorf("earned_rate_solve.csv: scenario 1 failed in segment %q, want tr07", r[2])
			}
		case r[6] == "failed":
			t.Errorf("earned_rate_solve.csv: %v failed", r)
		}
	}
	if !failed {
		t.Errorf("earned_rate_solve.csv has no failed row for scenario 1: %v", rows)
	}
}

// twoEntitySurplus runs the earned rate fixture with two entities, company
// (block general, pooled, segment general: iul) and re_bm (block deal7,
// fungibility re: fia on segment tr07), and initial_surplus surplus (the
// fixture's financials, scale_to liabilities_plus_surplus). It returns the
// company statement's segments, or the run's error.
func twoEntitySurplus(t *testing.T, surplus, re string) ([]financials.SegmentResult, error) {
	t.Helper()
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, map[string]string{"financials.yaml": fileText(t, "financials.yaml", "initial_surplus: 25000", "initial_surplus: "+surplus)})
	p := structuredEarned(t, dir, "two", tr07Holdings,
		"format_version: 1\nblocks:\n"+
			"  - {name: general, entity: company, fungibility: pooled, segment: general, lines: [iul]}\n"+
			"  - {name: deal7, entity: re_bm, fungibility: "+re+", segment: tr07, lines: [fia]}\n",
		"format_version: 1\nsegments:\n"+
			"  - {name: general, entity: company, portfolios: [starter]}\n"+
			"  - {name: tr07, entity: re_bm, portfolios: [tr07]}\n")
	if re == projection.FungibilityStandalone {
		if err := os.WriteFile(filepath.Join(dir, "financials.yaml"), []byte(fileText(t, "financials.yaml", "{scale_to: liabilities_plus_surplus}", "{scale_to: none}", "initial_surplus: 25000", "initial_surplus: "+surplus)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	body := strings.Replace(readFile(t, p), "structure: {blocks:", "structure: {entities: two_entities.yaml, blocks:", 1)
	for f, text := range map[string]string{p: body, filepath.Join(dir, "two_entities.yaml"): "format_version: 1\nentities:\n  - {name: company}\n  - {name: re_bm}\n"} {
		if err := os.WriteFile(f, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	o := earnedOptions(dir, filepath.Join(t.TempDir(), "two"))
	o.Projection = p
	var built []*financials.Statement
	segmentStatements = func(_ int, statements []*financials.Statement) { built = statements }
	defer func() { segmentStatements = nil }()
	if log, err := runCapture(t, o); err != nil {
		return nil, err
	} else if len(built) == 0 {
		t.Fatalf("no statements built\n%s", log)
	}
	for _, st := range built {
		if st.Group == projection.TotalGroup {
			return st.Segments, nil
		}
	}
	t.Fatal("no company statement")
	return nil, nil
}

// Initial surplus per entity (VB01_12e, Q72), on 4e's fixture with two
// entities: each entity's surplus goes to its first pooled segment, so
// each pooled segment's holdings scale to its liabilities plus its
// entity's surplus. The scalar form keeps today's meaning (all of it in the
// first pooled segment). An entity with no pooled segment, or one not in
// the structure, is an error naming it.
func TestInitialSurplusPerEntity(t *testing.T) {
	held := func(segs []financials.SegmentResult) map[string]float64 {
		out := map[string]float64{}
		for _, g := range segs {
			v := 0.0
			for i := range g.Assets.Bonds {
				b := &g.Assets.Bonds[i]
				v += b.BookValue + b.AccruedInterest()
			}
			out[g.Name] = v - g.OpeningLiabilities // the surplus the segment holds
		}
		return out
	}
	check := func(name string, got map[string]float64, want map[string]float64) {
		t.Helper()
		for k, w := range want {
			if math.Abs(got[k]-w) > 1e-6 {
				t.Errorf("%s: segment %s holds a surplus of %.6f, want %.2f", name, k, got[k], w)
			}
		}
	}
	scalar, err := twoEntitySurplus(t, "25000", projection.FungibilityPooled)
	if err != nil {
		t.Fatal(err)
	}
	check("scalar", held(scalar), map[string]float64{"general": 25000, "tr07": 0})
	per, err := twoEntitySurplus(t, "{company: 20000, re_bm: 5000}", projection.FungibilityPooled)
	if err != nil {
		t.Fatal(err)
	}
	check("per entity", held(per), map[string]float64{"general": 20000, "tr07": 5000})
	// The same total in one entity is the scalar form, to the bit.
	one, err := twoEntitySurplus(t, "{company: 25000}", projection.FungibilityPooled)
	if err != nil {
		t.Fatal(err)
	}
	for i := range one {
		if !reflect.DeepEqual(one[i].Result, scalar[i].Result) {
			t.Errorf("segment %s: {company: 25000} differs from the scalar 25000", one[i].Name)
		}
	}

	_, err = twoEntitySurplus(t, "{company: 10000, re_bm: 15000}", projection.FungibilityStandalone)
	if err == nil || !strings.Contains(err.Error(), "initial_surplus gives entity re_bm a surplus, and re_bm has no pooled segment") {
		t.Errorf("an entity with no pooled segment: %v", err)
	}
	_, err = twoEntitySurplus(t, "{company: 10000, nope: 1}", projection.FungibilityPooled)
	if err == nil || !strings.Contains(err.Error(), "initial_surplus names entity nope, which is not an entity") {
		t.Errorf("an unknown entity: %v", err)
	}
}

// initial_surplus per entity on a model with no declared structure
// (VB01_12e QA): a map whose one key is the default entity is the scalar
// form, to the byte; any other name is an error naming it.
func TestInitialSurplusDefaultEntity(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	dir := earnedModel(t, nil)
	run := func(surplus string) (map[string][]byte, error) {
		fin := fileText(t, "financials.yaml", "initial_surplus: 25000", "initial_surplus: "+surplus)
		if err := os.WriteFile(filepath.Join(dir, "financials.yaml"), []byte(fin), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out")
		os.RemoveAll(out)
		if _, err := runCapture(t, earnedOptions(dir, out)); err != nil {
			return nil, err
		}
		tree := csvTree(t, out)
		delete(tree, "run_inputs.csv") // the financials file's hash
		return tree, nil
	}
	scalar, err := run("25000")
	if err != nil {
		t.Fatal(err)
	}
	per, err := run("{" + projection.DefaultEntity + ": 25000}")
	if err != nil {
		t.Fatal(err)
	}
	if len(per) != len(scalar) {
		t.Fatalf("%d files, want %d", len(per), len(scalar))
	}
	for name, b := range scalar {
		if !bytes.Equal(dropSHA(b), dropSHA(per[name])) {
			t.Errorf("%s differs between initial_surplus 25000 and {%s: 25000}", name, projection.DefaultEntity)
		}
	}
	if _, err := run("{other: 25000}"); err == nil || !strings.Contains(err.Error(), "initial_surplus names entity other") {
		t.Errorf("an entity of no structure: %v", err)
	}
}

// initial_surplus as {company: x} with no declared structure, on a model
// whose structure is derived (VB01_12e QA round 2): both lines cede to a
// deal with a trust (tr07), so the run has asset segments and takes the
// segment path; the map must be the scalar form, to the byte.
func TestInitialSurplusDefaultEntityDerived(t *testing.T) {
	verifyInputs = false
	defer func() { verifyInputs = true }()
	deal := "format_version: 2\ndeal: d7\nassets: {kind: trust, portfolio: tr07}\ntreaties:\n" +
		"  - name: coins_50\n    form: coinsurance\n    quota_share: 0.50\n    allowance_pct_of_premium_by_policy_year: [0.05]\n"
	dir := earnedModel(t, standaloneFinancials(t, map[string]string{"deal7.yaml": deal, "assets/tr07.csv": tr07Holdings}))
	body := strings.Replace(readFile(t, filepath.Join(dir, "projection.yaml")), "asset_strategies:", `  - name: tr07
    assumptions: assets/portfolio_assumptions.yaml
    classes:
      - {name: tr07, file: assets/tr07.csv, layout: formats/assets/starter_bonds.yaml, assumptions: assets/bonds_assumptions.yaml}

asset_strategies:`, 1)
	body = strings.ReplaceAll(body, "    reserve_method: account_value\n", "    reserve_method: account_value\n    reinsurance: deal7.yaml\n")
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	fin0 := readFile(t, filepath.Join(dir, "financials.yaml"))
	run := func(surplus string) map[string][]byte {
		t.Helper()
		fin := strings.Replace(fin0, "initial_surplus: 25000", "initial_surplus: "+surplus, 1)
		if err := os.WriteFile(filepath.Join(dir, "financials.yaml"), []byte(fin), 0o644); err != nil {
			t.Fatal(err)
		}
		out := filepath.Join(dir, "out")
		os.RemoveAll(out)
		var built []*financials.Statement
		segmentStatements = func(_ int, statements []*financials.Statement) { built = statements }
		defer func() { segmentStatements = nil }()
		if log, err := runCapture(t, earnedOptions(dir, out)); err != nil {
			t.Fatalf("initial_surplus %s: %v\n%s", surplus, err, log)
		}
		segs := 0
		for _, st := range built {
			if st.Group == projection.TotalGroup {
				segs = len(st.Segments)
			}
		}
		if segs < 1 {
			t.Fatalf("initial_surplus %s: the run took no segment path", surplus)
		}
		tree := csvTree(t, out)
		delete(tree, "run_inputs.csv") // the financials file's hash
		return tree
	}
	scalar := run("25000")
	per := run("{" + projection.DefaultEntity + ": 25000}")
	if len(per) != len(scalar) {
		t.Fatalf("%d files, want %d", len(per), len(scalar))
	}
	for name, b := range scalar {
		if !bytes.Equal(dropSHA(b), dropSHA(per[name])) {
			t.Errorf("%s differs between initial_surplus 25000 and {%s: 25000}", name, projection.DefaultEntity)
		}
	}
}
