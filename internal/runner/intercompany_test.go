package runner

import (
	"bytes"
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
)

// icDeal is the fixture's deal file: 50% coinsurance of the whole life line,
// ceded by entity cedant to entity re_bm, which models the same policies as
// the line wl_assumed at half the face.
const icDeal = "format_version: 2\ndeal: Deal 7\nintercompany:\n  assumed_by: [wl_assumed]\ntreaties:\n" +
	"  - name: coins_wl_50\n    form: coinsurance\n    quota_share: 0.50\n    allowance_pct_of_premium_by_policy_year: [0.90, 0.05]\n"

// reinsuranceOf is whole_life's reinsurance: deal7.yaml, and with an
// outside.yaml among files a treaty outside the intercompany deal too.
func reinsuranceOf(dir string, files map[string]string) string {
	if _, ok := files["outside.yaml"]; ok {
		return "[" + filepath.Join(dir, "deal7.yaml") + ", " + filepath.Join(dir, "outside.yaml") + "]"
	}
	return filepath.Join(dir, "deal7.yaml")
}

// icRun writes and runs the intercompany fixture: whole_life (entity
// cedant) cedes deal7 to wl_assumed (entity assumedEntity; its expenses
// per policy assumedExpense), both lines on the reserve method method. files
// override or add the model's files by name. It returns the output folder
// and the run log, or the run's error.
func icRun(t *testing.T, files map[string]string, assumedExpense, method string) (string, string, error) {
	t.Helper()
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	layout, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_standard.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	half := strings.Replace(string(layout), "  face:          {column: face}", "  face:          {column: face, scale: 0.5}", 1)
	half = strings.Replace(half, "  modal_premium: {column: modal_premium}", "  modal_premium: {column: modal_premium, scale: 0.5}", 1)
	model := map[string]string{
		"half.yaml":     half,
		"assumed.yaml":  "format_version: 2\nextends: " + filepath.Join(td, "liability_assumptions_wl.yaml") + "\n" + wlExpenses(assumedExpense),
		"deal7.yaml":    icDeal,
		"entities.yaml": "format_version: 1\nentities:\n  - {name: cedant}\n  - {name: re_bm}\n",
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: cedant, fungibility: pooled, lines: [whole_life]}\n" +
			"  - {name: assumed, entity: re_bm, fungibility: pooled, lines: [wl_assumed]}\n",
	}
	for n, c := range files {
		model[n] = c
	}
	model["projection.yaml"] = "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: whole_life\n    product: whole_life\n    inforce: " + filepath.Join(td, "modelpoints_wl.csv") +
		"\n    inforce_layout: " + filepath.Join(td, "inforce", "actuarigo_standard.yaml") + "\n    assumptions: " + filepath.Join(td, "liability_assumptions_wl.yaml") +
		"\n    reinsurance: " + reinsuranceOf(dir, files) + "\n" +
		"  - name: wl_assumed\n    product: whole_life\n    inforce: " + filepath.Join(td, "modelpoints_wl.csv") +
		"\n    inforce_layout: " + filepath.Join(dir, "half.yaml") + "\n    assumptions: " + filepath.Join(dir, "assumed.yaml") + "\n" +
		"structure: {entities: entities.yaml, blocks: blocks.yaml}\n"
	for n, c := range model {
		if err := os.WriteFile(filepath.Join(dir, n), []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out := filepath.Join(dir, "out")
	// run_inputs.csv does not record the structure files (a known gap).
	verifyInputs = false
	defer func() { verifyInputs = true }()
	var log bytes.Buffer
	nf := "none"
	if method == "cash_value" {
		nf = "../../testdata/nonforfeiture/preneed_us_snfl.yaml"
	}
	err = Run(context.Background(), Options{Projection: withReserveKeys(t, filepath.Join(dir, "projection.yaml"), "reserve_method: "+method), Out: out,
		Nonforfeiture: nf, Financials: "none", Workers: 1, Log: &log})
	return out, log.String(), err
}

// The consolidation holds the ceding line's gross business once: its
// reserves and cash flows are the whole life line's gross ones, and the
// structure summary's consolidation row says what it eliminates.
func TestConsolidationIsCedingGross(t *testing.T) {
	out, _, err := icRun(t, nil, "75.00", "pv_cash_flows")
	if err != nil {
		t.Fatal(err)
	}
	summary := summaryRows(t, filepath.Join(out, "aggregate_summary.csv"))
	rows := readCSV(t, filepath.Join(out, "structure_summary.csv"))
	head := rows[0]
	if head[len(head)-1] != "eliminated" {
		t.Fatalf("header %v", head)
	}
	cons := rows[len(rows)-1]
	if !slices.Equal(cons[:6], []string{"consolidation", "consolidation", "", "", "whole_life", ""}) {
		t.Fatalf("consolidation row %v", cons)
	}
	if !strings.Contains(cons[len(cons)-1], "deal7: assumed lines wl_assumed removed; treaties coins_wl_50 of whole_life added back") {
		t.Errorf("eliminated %q", cons[len(cons)-1])
	}
	wl := summary["whole_life"]
	if got := head[6+len(structureSummaryMeasures) : len(head)-1]; len(got) != len(structureSummaryMeasures) {
		t.Fatalf("eliminated columns %v", got)
	}
	for i, h := range structureSummaryMeasures {
		if head[6+len(structureSummaryMeasures)+i] != "eliminated_"+h {
			t.Errorf("column %d %q, want eliminated_%s", 6+len(structureSummaryMeasures)+i, head[6+len(structureSummaryMeasures)+i], h)
		}
	}
	for i, h := range structureSummaryMeasures {
		want := wl[h]
		switch h {
		case "opening_reserve_net_of_all_reinsurance", "opening_reserve_net_of_coinsurance":
			want = wl["opening_reserve"] // gross: no reinsurance left
		case "pv_net_after_reinsurance":
			want = wl["pv_outgo_less_premiums"]
		}
		if cons[6+i] != want {
			t.Errorf("consolidation %s %s, ceding line gross %s", h, cons[6+i], want)
		}
	}
	// The amounts eliminated (VB01_12e): the gross measures are the assumed
	// line's; the net ones the entities' sum less the consolidation. Block
	// and entity rows leave them blank.
	asm := summary["wl_assumed"]
	at := func(r []string, h string) string { return r[slices.Index(head, h)] }
	for _, h := range structureSummaryMeasures {
		got := at(cons, "eliminated_"+h)
		switch h {
		case "opening_reserve_net_of_all_reinsurance", "opening_reserve_net_of_coinsurance", "pv_net_after_reinsurance":
			var sum float64
			for _, r := range rows[1 : len(rows)-1] {
				if r[0] == "entity" {
					sum += num(t, at(r, h))
				}
			}
			if d := sum - num(t, at(cons, h)); math.Abs(d-num(t, got)) > 1e-5 {
				t.Errorf("eliminated_%s %s, entities less consolidation %.6f", h, got, d)
			}
		default:
			if math.Abs(num(t, got)-num(t, asm[h])) > 1e-5 {
				t.Errorf("eliminated_%s %s, assumed line %s", h, got, asm[h])
			}
		}
		for _, r := range rows[1 : len(rows)-1] {
			if at(r, "eliminated_"+h) != "" {
				t.Errorf("%s %s: eliminated_%s %q, want blank", r[0], r[1], h, at(r, "eliminated_"+h))
			}
		}
	}

	// The entity rows: the cedant net of the deal, the assumer its line.
	for _, r := range rows[1 : len(rows)-1] {
		if r[0] == "entity" && r[1] == "re_bm" && r[6+slices.Index(head[6:], "opening_reserve")] != summary["wl_assumed"]["opening_reserve"] {
			t.Errorf("entity re_bm %v", r)
		}
	}

}

// The reconciliation file: per deal and month, the two sides and their
// differences; making the assumed line's expense differ moves only the
// expense columns.
func TestIntercompanyReconciliation(t *testing.T) {
	// Cash value reserves: the assumed line's reserve does not read its
	// expenses (under pv_cash_flows it would, and move with them).
	base, log, err := icRun(t, nil, "75.00", "cash_value")
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := icRun(t, nil, "90.00", "cash_value")
	if err != nil {
		t.Fatal(err)
	}
	a := readCSV(t, filepath.Join(base, "intercompany_reconciliation.csv"))
	b := readCSV(t, filepath.Join(other, "intercompany_reconciliation.csv"))
	head := a[0]
	if !slices.Equal(head[:6], []string{"deal", "deal_name", "ceding_lines", "assumed_lines", "month", "period_start"}) || !slices.Equal(head[6:], intercompanyColumns) {
		t.Fatalf("header %v", head)
	}
	if len(a) != 121 || len(b) != len(a) {
		t.Fatalf("%d and %d rows", len(a), len(b))
	}
	if !slices.Equal(a[1][:5], []string{"deal7", "Deal 7", "whole_life", "wl_assumed", "1"}) {
		t.Errorf("row %v", a[1])
	}
	moved := map[string]bool{}
	for r := 1; r < len(a); r++ {
		for c := range head {
			if a[r][c] != b[r][c] {
				moved[head[c]] = true
			}
		}
	}
	if !moved["assumed_expenses"] || !moved["expenses_difference"] || len(moved) != 2 {
		t.Errorf("an expense change moved %v", moved)
	}
	// Half the face, half the premium: the assumed premiums are the ceded
	// premiums (50% coinsurance), the difference zero to the cent.
	col := func(row []string, name string) float64 { return num(t, row[slices.Index(head, name)]) }
	for r := 1; r < len(a); r++ {
		if d := col(a[r], "premiums_difference"); d > 0.01 || d < -0.01 {
			t.Fatalf("month %s premiums difference %v", a[r][4], d)
		}
		if d := col(a[r], "benefits_difference"); d > 0.01 || d < -0.01 {
			t.Fatalf("month %s benefits difference %v", a[r][4], d)
		}
		if col(a[r], "reserve_credit") == 0 && r < 13 {
			t.Errorf("month %s: no reserve credit", a[r][4])
		}
	}
	if !strings.Contains(log, "intercompany deal deal7: reserve at the valuation date assumed") {
		t.Errorf("run log has no intercompany line:\n%s", log)
	}
}

// intercompany with one entity is refused; so is an assumed line in the
// ceding entity, and an assumed line that is not a line.
func TestIntercompanyRefused(t *testing.T) {
	_, _, err := icRun(t, map[string]string{
		"entities.yaml": "format_version: 1\nentities:\n  - {name: re_bm}\n",
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: re_bm, fungibility: pooled, lines: [whole_life]}\n" +
			"  - {name: assumed, entity: re_bm, fungibility: pooled, lines: [wl_assumed]}\n",
	}, "75.00", "pv_cash_flows")
	if err == nil || !strings.Contains(err.Error(), "deal deal7 has intercompany: but the model has one entity") {
		t.Errorf("one entity: %v", err)
	}
	_, _, err = icRun(t, map[string]string{
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: re_bm, fungibility: pooled, lines: [whole_life]}\n" +
			"  - {name: assumed, entity: re_bm, fungibility: pooled, lines: [wl_assumed]}\n",
	}, "75.00", "pv_cash_flows")
	if err == nil || !strings.Contains(err.Error(), "deal7 is ceded and assumed inside entity re_bm: an intercompany deal crosses entities") {
		t.Errorf("same entity: %v", err)
	}
	_, _, err = icRun(t, map[string]string{"deal7.yaml": strings.Replace(icDeal, "[wl_assumed]", "[wl_assumed, nope]", 1)}, "75.00", "pv_cash_flows")
	if err == nil || !strings.Contains(err.Error(), "assumed_by names nope, which is not a line of this model") {
		t.Errorf("unknown line: %v", err)
	}
}

// ConsolidationStreams on streams: the sum of the entities less the
// assumed lines plus the ceded flows, computed so the ceding line's gross
// comes out to the bit.
func TestConsolidationStreams(t *testing.T) {
	company := projection.RunResult{Groups: levelLines()}
	order := []string{"l1", "l2", "l3"}
	st := &projection.Structure{
		Entities: []projection.Entity{{Name: "a"}, {Name: "b"}},
		Blocks: []projection.Block{{Name: "ba", Entity: "a", Lines: []string{"l1", "l3"}},
			{Name: "bb", Entity: "b", Lines: []string{"l2"}}},
	}
	// No intercompany deal: the sum of the entities, which is the company total.
	got := ConsolidationStreams(company.Groups, st, order, nil)
	total, _ := sumStreams(company.Groups, order)
	if !slices.Equal(got.Reserves, total.Reserves) || !slices.Equal(got.Premiums, total.Premiums) {
		t.Error("consolidation without intercompany is not the entities' sum")
	}
	// l2 assumes a deal l1 cedes: l2 leaves; l1 merges as is (no treaties
	// in the fixture lines), l3 stays.
	d := &IntercompanyDeal{Name: "deal7", Treaties: []string{"t"}, Ceding: []string{"l1"}, Assumed: []string{"l2"}}
	got = ConsolidationStreams(company.Groups, st, order, []*IntercompanyDeal{d})
	want, _ := sumStreams(company.Groups, []string{"l1", "l3"})
	if !slices.Equal(got.Reserves, want.Reserves) || !slices.Equal(got.DeathBenefits, want.DeathBenefits) {
		t.Error("consolidation keeps the assumed line")
	}
	entities := EntityStreams(company.Groups, st, order)
	for m := range got.Reserves {
		if s := entities["a"].Reserves[m] + entities["b"].Reserves[m] - company.Groups["l2"].Reserves[m]; !near(got.Reserves[m], s, 1e-12) {
			t.Fatalf("month %d: %v, entities less assumed %v", m, got.Reserves[m], s)
		}
	}
}

// withoutTreaties takes a treaty's ceded flows out of the totals; with no
// treaty left, every reinsurance total is zero; with one left, the PVs of
// reinsurance are the treaties' left (VB01_13a).
func TestWithoutTreaties(t *testing.T) {
	a := projection.NewAggregate(2)
	ta := projection.NewTreatyAggregate("t", "coinsurance", 2)
	ta.Premiums[0], ta.ReserveEOM[0], ta.OpeningCededReserve = 10, 50, 60
	keep := projection.NewTreatyAggregate("u", "yrt", 2)
	keep.YRTPremiums[0] = 3
	ta.PV.Ceded.Premiums = 9.5
	keep.PV.YRTPremiums, keep.PV.Ceded.DeathBenefits = 2.75, 1.25
	a.PV.Ceded.Premiums, a.PV.Ceded.DeathBenefits, a.PV.YRTPremiums = 9.5, 1.25, 2.75
	a.ByTreaty = []*projection.TreatyAggregate{ta, keep}
	a.CededPremiums[0], a.CededReserves[0], a.ReserveCredit[0], a.YRTPremiums[0] = 10, 50, 50, 3
	a.OpeningCededReserve, a.OpeningReserveCredit = 60, 60
	a.Reserves[0], a.OpeningReserve = 100, 120
	c := withoutTreaties(a, []string{"t"})
	if c.PV.Ceded.Premiums != 0 || c.PV.Ceded.DeathBenefits != 1.25 || c.PV.YRTPremiums != 2.75 {
		t.Errorf("PVs left %+v, want the yrt treaty's", c.PV)
	}
	if c.CededPremiums[0] != 0 || c.CededReserves[0] != 0 || c.ReserveCredit[0] != 0 || c.YRTPremiums[0] != 3 ||
		c.OpeningReserveCredit != 0 || c.OpeningCededReserve != 0 || len(c.ByTreaty) != 1 || c.Reserves[0] != 100 || c.OpeningReserve != 120 {
		t.Errorf("%+v", c)
	}
	if a.CededPremiums[0] != 10 || len(a.ByTreaty) != 2 {
		t.Error("the line's aggregate changed")
	}
	c = withoutTreaties(a, []string{"t", "u"})
	if c.YRTPremiums[0] != 0 || c.PV.YRTPremiums != 0 || c.ByTreaty != nil {
		t.Errorf("%+v", c)
	}
}

// sum with an eliminate list subtracts the members it names; only sum
// takes one, and it names members only.
func TestComposeEliminate(t *testing.T) {
	ea, eb := Scalar{Name: "bel", Level: LevelEntity, Owner: "a", Value: 100}, Scalar{Name: "bel", Level: LevelEntity, Owner: "b", Value: 45}
	assumed := Scalar{Name: "bel", Level: LevelLine, Owner: "wl_assumed", Value: 45}
	credit := Scalar{Name: "reserve_credit", Level: LevelLine, Owner: "whole_life", Value: -50}
	args := ComposeArgs{Name: "bel", Level: LevelConsolidation, Owner: "consolidation", Eliminate: []string{assumed.ID(), credit.ID()}}
	got, err := Compose("sum", args, []Scalar{ea, eb, assumed, credit})
	if err != nil || got.Value != 150 || len(got.Provenance) != 4 {
		t.Errorf("%+v %v", got, err)
	}
	if _, err := Compose("max", args, []Scalar{ea, eb, assumed, credit}); err == nil || !strings.Contains(err.Error(), "only sum eliminates") {
		t.Errorf("max: %v", err)
	}
	if _, err := Compose("sum", args, []Scalar{ea, eb}); err == nil || !strings.Contains(err.Error(), "not a member") {
		t.Errorf("missing member: %v", err)
	}
}

// A YRT intercompany deal: the ceding side's premiums are the treaty's YRT
// premiums, so assumed premiums matching them leave a zero difference.
func TestIntercompanyYRTPremiums(t *testing.T) {
	ceding := projection.NewAggregate(3)
	ta := projection.NewTreatyAggregate("yrt_wl", reinsurance.YRT, 3)
	ceding.ByTreaty = []*projection.TreatyAggregate{ta}
	assumed := projection.NewAggregate(3)
	for m := range 3 {
		ta.YRTPremiums[m] = 12.5 * float64(m+1)
		assumed.Premiums[m] = ta.YRTPremiums[m]
	}
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{"whole_life": ceding, "wl_assumed": assumed}}
	d := &IntercompanyDeal{Name: "deal7", Treaties: []string{"yrt_wl"}, Ceding: []string{"whole_life"}, Assumed: []string{"wl_assumed"}}
	s := sidesOf(d, company, []string{"whole_life", "wl_assumed"}, 3)
	for m := range 3 {
		if s.ceded[0][m] != ta.YRTPremiums[m] || s.assumed[0][m]-s.ceded[0][m] != 0 {
			t.Errorf("month %d: ceded premiums %v, assumed %v", m, s.ceded[0][m], s.assumed[0][m])
		}
	}
}

// icPlainDeal is icDeal without intercompany: an ordinary deal.
var icPlainDeal = strings.Replace(icDeal, "intercompany:\n  assumed_by: [wl_assumed]\n", "", 1)

// Without an intercompany deal there is no reconciliation file.
func TestNoIntercompanyNoReconciliation(t *testing.T) {
	out, log, err := icRun(t, map[string]string{"deal7.yaml": icPlainDeal}, "75.00", "pv_cash_flows")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "intercompany_reconciliation.csv")); !os.IsNotExist(err) {
		t.Errorf("intercompany_reconciliation.csv without an intercompany deal: %v", err)
	}
	if strings.Contains(log, "intercompany deal") {
		t.Errorf("run log has an intercompany line:\n%s", log)
	}
}

// With one entity, structure_summary.csv is as before 4c: no consolidation
// row and no eliminated column.
func TestStructureSummaryOneEntity(t *testing.T) {
	out, _, err := icRun(t, map[string]string{
		"deal7.yaml":    icPlainDeal,
		"entities.yaml": "format_version: 1\nentities:\n  - {name: cedant}\n",
		"blocks.yaml": "format_version: 1\nblocks:\n  - {name: direct, entity: cedant, fungibility: pooled, lines: [whole_life]}\n" +
			"  - {name: assumed, entity: cedant, fungibility: pooled, lines: [wl_assumed]}\n",
	}, "75.00", "pv_cash_flows")
	if err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "structure_summary.csv"))
	want := append([]string{"level", "name", "entity", "fungibility", "lines", "segment"}, measureNames(measures(structureSummaryMeasures...))...)
	if !slices.Equal(rows[0], want) {
		t.Errorf("header %v, want %v", rows[0], want)
	}
	if len(rows) != 4 { // two blocks, one entity
		t.Fatalf("%d rows", len(rows))
	}
	for _, r := range rows[1:] {
		if r[0] == "consolidation" || len(r) != len(want) {
			t.Errorf("row %v", r)
		}
	}
}

// The run's consolidation streams (ConsolidationStreams on the lines as
// projected) are the ceding line's gross streams to the bit, the
// intercompany treaty added back: no reinsurance left.
func TestConsolidationStreamsRun(t *testing.T) {
	groups := map[string]*projection.Aggregate{}
	var sh0 shared
	lineWritten = func(pl *preparedLine, o Options, sh shared, dir string, lr *lineResult) error {
		groups[pl.line.Name], sh0 = lr.res.Groups[projection.TotalGroup], sh
		return nil
	}
	defer func() { lineWritten = nil }()
	if _, _, err := icRun(t, nil, "75.00", "pv_cash_flows"); err != nil {
		t.Fatal(err)
	}
	wl := groups["whole_life"]
	if wl == nil || len(wl.ByTreaty) != 1 || len(sh0.intercompany) != 1 {
		t.Fatalf("fixture: whole_life %v, deals %v", wl, sh0.intercompany)
	}
	cons := ConsolidationStreams(groups, sh0.structure, []string{"whole_life", "wl_assumed"}, sh0.intercompany)
	if cons == nil {
		t.Fatal("no consolidation")
	}
	gross := map[string][2][]float64{
		"InForce": {cons.InForce, wl.InForce}, "Deaths": {cons.Deaths, wl.Deaths}, "Lapses": {cons.Lapses, wl.Lapses},
		"Premiums": {cons.Premiums, wl.Premiums}, "DeathBenefits": {cons.DeathBenefits, wl.DeathBenefits},
		"Surrenders": {cons.Surrenders, wl.Surrenders}, "Expenses": {cons.Expenses, wl.Expenses},
		"Commissions": {cons.Commissions, wl.Commissions}, "Reserves": {cons.Reserves, wl.Reserves},
	}
	for name, p := range gross {
		if !slices.Equal(p[0], p[1]) {
			t.Errorf("%s: consolidation differs from the ceding line's gross", name)
		}
	}
	if cons.OpeningReserve != wl.OpeningReserve {
		t.Errorf("opening reserve %v, gross %v", cons.OpeningReserve, wl.OpeningReserve)
	}
	moved := false
	for m := range wl.CededPremiums {
		moved = moved || wl.CededPremiums[m] != 0
		if cons.CededPremiums[m] != 0 || cons.Allowances[m] != 0 || cons.CededDeathBenefits[m] != 0 || cons.CededReserves[m] != 0 || cons.ReserveCredit[m] != 0 {
			t.Fatalf("month %d: reinsurance left in the consolidation", m)
		}
	}
	if !moved || cons.OpeningReserveCredit != 0 || cons.OpeningCededReserve != 0 || cons.ByTreaty != nil {
		t.Errorf("ceded %v, opening credit %v, opening ceded %v, treaties %v", moved, cons.OpeningReserveCredit, cons.OpeningCededReserve, cons.ByTreaty)
	}
}

// icModcoDeal is icDeal as 50% modco crediting no interest on the ceded
// reserve, so the modco adjustment is the ceded reserve's change;
// icModcoRateDeal credits 4% a year, so the adjustment is the change less
// the modco interest credit.
var (
	icModcoDeal     = strings.Replace(icDeal, "form: coinsurance\n", "form: modco\n    modco_rate: 0.0\n", 1)
	icModcoRateDeal = strings.Replace(icDeal, "form: coinsurance\n", "form: modco\n    modco_rate: 0.04\n", 1)
)

// A modco intercompany deal (VB01_12e, Q63; OT2d): the reconciliation
// compares the assumer's reserve change with the ceding side's modco
// adjustment plus its modco interest credit (the ceded reserve's change),
// by month, and shows both sides. Where the sides agree the difference is
// 0, with a modco rate as without; a gap in the ceded reserve is the
// difference.
func TestIntercompanyModco(t *testing.T) {
	const months = 3
	ceding := projection.NewAggregate(months)
	ta := projection.NewTreatyAggregate("modco_wl", reinsurance.Modco, months)
	ceding.ByTreaty = []*projection.TreatyAggregate{ta}
	assumed := projection.NewAggregate(months)
	assumed.OpeningReserve = 1000
	prev := assumed.OpeningReserve
	const rate = 0.004 // the month's modco rate
	for m := range months {
		assumed.Reserves[m] = 1000 + 40*float64(m+1)
		ta.ReserveBOM[m], ta.ReserveEOM[m] = prev, assumed.Reserves[m]
		ta.ModcoAdjustment[m] = ta.ReserveEOM[m] - ta.ReserveBOM[m] - ta.ReserveBOM[m]*rate
		prev = assumed.Reserves[m]
	}
	company := projection.RunResult{Groups: map[string]*projection.Aggregate{"whole_life": ceding, "wl_assumed": assumed}}
	d := &IntercompanyDeal{Name: "deal7", Treaties: []string{"modco_wl"}, Ceding: []string{"whole_life"}, Assumed: []string{"wl_assumed"}}
	order := []string{"whole_life", "wl_assumed"}
	s := sidesOf(d, company, order, months)
	if !s.modco {
		t.Fatal("a modco treaty not seen")
	}
	for m := range months {
		if g := s.modcoDifference(m); math.Abs(g) > 1e-9 {
			t.Errorf("month %d: difference %v where the sides agree", m, g)
		}
		if want := ta.ReserveBOM[m] * rate; math.Abs(s.modcoInterest[m]-want) > 1e-9 {
			t.Errorf("month %d: interest credit %v, want %v", m, s.modcoInterest[m], want)
		}
		if g := s.reserveChange(m); g != 40 {
			t.Errorf("month %d: reserve change %v, want 40", m, g)
		}
	}
	// The injected gap: the ceded reserve at month 2's end 7.25 below the
	// assumer's (the adjustment follows it).
	ta.ReserveEOM[1] -= 7.25
	ta.ModcoAdjustment[1] -= 7.25
	s = sidesOf(d, company, order, months)
	for m, want := range []float64{0, 7.25, 0} {
		if g := s.modcoDifference(m); math.Abs(g-want) > 1e-9 {
			t.Errorf("month %d: difference %v, want %v", m, g, want)
		}
	}

	// End to end: the file gains the two sides and the difference, last;
	// with a modco rate the sides still agree; a coinsurance deal's file
	// has none of them.
	for _, deal := range []string{icModcoDeal, icModcoRateDeal} {
		out, _, err := icRun(t, map[string]string{"deal7.yaml": deal}, "75.00", "cash_value")
		if err != nil {
			t.Fatal(err)
		}
		rows := readCSV(t, filepath.Join(out, "intercompany_reconciliation.csv"))
		head := rows[0]
		k := len(head) - len(modcoColumns)
		if !slices.Equal(head[k:], modcoColumns) || !slices.Equal(head[6:k], intercompanyColumns) {
			t.Fatalf("header %v", head)
		}
		credited := false
		for _, r := range rows[1:] {
			change, adj, credit, diff := num(t, r[k]), num(t, r[k+1]), num(t, r[k+2]), num(t, r[k+3])
			credited = credited || credit != 0
			if math.Abs(diff) > 1e-6*math.Max(1, math.Abs(num(t, r[slices.Index(head, "assumed_reserves")]))) {
				t.Errorf("month %s: %s %v on a deal whose sides agree", r[4], modcoColumn, diff)
			}
			if math.Abs(change-adj-credit-diff) > 4e-6 {
				t.Errorf("month %s: %v - %v - %v is not the difference %v", r[4], change, adj, credit, diff)
			}
		}
		if credited != (deal == icModcoRateDeal) {
			t.Errorf("modco interest credited: %v", credited)
		}
	}
	coins, _, err := icRun(t, nil, "75.00", "cash_value")
	if err != nil {
		t.Fatal(err)
	}
	if head := readCSV(t, filepath.Join(coins, "intercompany_reconciliation.csv"))[0]; slices.Contains(head, modcoColumn) || slices.Contains(head, "modco_adjustment") {
		t.Errorf("coinsurance deal header %v", head)
	}
}

// icOutside is a deal outside the intercompany deals: 20% coinsurance.
const icOutside = "format_version: 2\ndeal: Outside\ntreaties:\n" +
	"  - name: coins_out_20\n    form: coinsurance\n    quota_share: 0.20\n    allowance_pct_of_premium_by_policy_year: [0.50, 0.05]\n"

// A line ceding under both an intercompany deal and an outside treaty
// (VB01_13a, Q62): the consolidation row's pv_net_after_reinsurance is
// filled, net of the outside treaty only (PVs ceded kept per treaty): the
// cedant's value when whole_life cedes the outside treaty alone.
func TestConsolidationPVWithOutsideTreaty(t *testing.T) {
	pvNet := func(rows [][]string, level, name string) string {
		col := slices.Index(rows[0], "pv_net_after_reinsurance")
		for _, r := range rows[1:] {
			if r[0] == level && r[1] == name {
				return r[col]
			}
		}
		t.Fatalf("no %s row %s", level, name)
		return ""
	}
	out, log, err := icRun(t, map[string]string{"outside.yaml": icOutside}, "75.00", "pv_cash_flows")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log, "pv_net_after_reinsurance is blank") {
		t.Errorf("run log:\n%s", log)
	}
	mixed := readCSV(t, filepath.Join(out, "structure_summary.csv"))
	got := pvNet(mixed, "consolidation", "consolidation")
	if got == "" {
		t.Fatal("the consolidation row's pv_net_after_reinsurance is blank")
	}
	// The same line ceding the outside treaty only, no intercompany deal.
	alone, _, err := icRun(t, map[string]string{"deal7.yaml": strings.Replace(icOutside, "Outside", "Deal 7", 1)}, "75.00", "pv_cash_flows")
	if err != nil {
		t.Fatal(err)
	}
	want := pvNet(readCSV(t, filepath.Join(alone, "structure_summary.csv")), "entity", "cedant")
	g, _ := strconv.ParseFloat(got, 64)
	w, _ := strconv.ParseFloat(want, 64)
	if !near(g, w, 1e-9*math.Abs(w)) {
		t.Errorf("consolidation pv_net_after_reinsurance %s, the cedant ceding the outside treaty alone %s", got, want)
	}
	if gross := pvNet(mixed, "entity", "cedant"); gross == got {
		t.Errorf("the consolidation equals the cedant ceding both treaties: %s", got)
	}
}

// wlExpenses is liability_assumptions_wl.yaml's expense items with the
// maintenance per policy at perPolicy (a list replaces its base's whole).
func wlExpenses(perPolicy string) string {
	return "expenses:\n  items:\n" +
		"    - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 200.00, inflation: 0.02}\n" +
		"    - {name: \"Acquisition per 1,000 of face\", counts_as: acquisition, charged_on: per_1000_face, rate: 1.50}\n" +
		"    - {name: Acquisition share of first-year premium, counts_as: acquisition, charged_on: premium, rate: 0.10}\n" +
		"    - {name: Maintenance per policy, charged_on: per_policy, rate: " + perPolicy + ", inflation: 0.02}\n" +
		"    - {name: Maintenance share of premium, charged_on: premium, rate: 0.025}\n"
}
