package compile

import (
	"context"
	"maps"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// ifrs17StatementReport is a report of the given groups' CSM nodes (unit →
// statement), each in its own line of the entity co.
func ifrs17StatementReport(t *testing.T, groups map[string]*IFRS17GroupStatement) *rungraph.Report {
	t.Helper()
	var g rungraph.Graph
	for unit, s := range groups {
		v := &IFRS17CSMValues{Items: map[string]float64{}, Unit: unit, Lines: []string{"l" + strings.ReplaceAll(unit, "/", "_")}, Statement: s}
		r := &Result{IFRS17CSM: v}
		if _, err := g.Add(rungraph.Node{ID: "ifrs17/csm/unit=" + unit, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

func coPlace(string) (string, string) { return "blk", "co" }

// The reconciliations close exactly: a gap of 0.50 at a scale of 1e10 is a
// defect naming the group (QA's probe); the rows' own roundings, carried as
// their terms, are not; a row that is not its terms' sum rounded is.
func TestIFRS17ReconcileExact(t *testing.T) {
	open := [3]float64{1e10, 0, 0}
	gapped := &IFRS17GroupStatement{Kind: IFRS17KindExisting,
		Recon101: []IFRS17Row{{Row: RowOpening, Values: open}, {Row: RowCashFlows, Values: [3]float64{0.5, 0, 0}}, {Row: RowClosing, Values: open}},
		Recon100: []IFRS17Row{{Row: RowOpening, Values: open}, {Row: RowClosing, Values: open}}}
	_, _, _, def := IFRS17Statements(ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{"a/term/2026/other/co": gapped}), coPlace)
	found := false
	for _, d := range def {
		found = found || strings.Contains(d.What, GroupLabelWords("a/term/2026/other/co")+" (paragraph 101) does not close by 0.5")
	}
	if !found {
		t.Errorf("a gap of 0.50 at 1e10 is no defect: %+v", def)
	}
	// 0.1 + 0.2 rounds to 0.30000000000000004: the row carries its terms,
	// so its own rounding is taken out and the closing 0.3 (0.1 + 0.2's
	// exact sum, rounded) closes.
	a, b := 0.1, 0.2
	rounded := &IFRS17GroupStatement{Kind: IFRS17KindExisting,
		Recon101: []IFRS17Row{{Row: RowOpening}, {Row: RowCashFlows, Values: [3]float64{a + b, 0, 0}, Terms: [3][]float64{{a, b}}},
			{Row: RowClosing, Values: [3]float64{0.3, 0, 0}, Terms: [3][]float64{{a, b}}}},
		Recon100: []IFRS17Row{{Row: RowOpening}, {Row: RowClosing}}}
	if _, _, _, def := IFRS17Statements(ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{"b/term/2026/other/co": rounded}), coPlace); len(def) != 0 {
		t.Errorf("the rows' own roundings are a defect: %+v", def)
	}
	// The same row 1e-9 off its terms is a defect.
	off := &IFRS17GroupStatement{Kind: IFRS17KindExisting,
		Recon101: []IFRS17Row{{Row: RowOpening}, {Row: RowCashFlows, Values: [3]float64{a + b + 1e-9, 0, 0}, Terms: [3][]float64{{a, b}}},
			{Row: RowClosing, Values: [3]float64{0.3, 0, 0}, Terms: [3][]float64{{a, b}}}},
		Recon100: []IFRS17Row{{Row: RowOpening}, {Row: RowClosing}}}
	if _, _, _, def := IFRS17Statements(ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{"c/term/2026/other/co": off}), coPlace); len(def) == 0 {
		t.Error("a row 1e-9 off its terms is no defect")
	}
}

// Every part of the IFRS 17 steps has its words.
func TestIFRS17PartWords(t *testing.T) {
	var parts []string
	parts = append(parts, IFRS17Components...)
	parts = append(parts, IFRS17CUBands...)
	parts = append(parts, IFRS17RAParts()...)
	parts = append(parts, IFRS17CSMParts...)
	for _, p := range parts {
		if w := IFRS17PartWords(p); w == "" || strings.Contains(w, "_") {
			t.Errorf("part %s reads %q", p, w)
		}
	}
}

// A cohort opened from imported balances at a first close has no
// reconciliation, but its measured liability is its block's and its
// entity's financial position (owner, 2026-12-10). Worked by hand, the
// audit's payout fixture: current FCF 3,109,667.46 + risk adjustment 0 +
// closing CSM 38,978.86 = 3,148,646.32 liability for remaining coverage;
// no incurred claims, so the block's liability is 3,148,646.32. Beside it
// a block in an asset position of 100: the entity's totals are assets
// 100.00 and liabilities 3,148,646.32 (each side summed, not netted).
func TestIFRS17OpenedPositionShown(t *testing.T) {
	asset := &IFRS17GroupStatement{Kind: IFRS17KindExisting,
		Recon101: []IFRS17Row{{Row: RowOpening, Values: [3]float64{-100, 0, 0}}, {Row: RowClosing, Values: [3]float64{-100, 0, 0}}},
		Recon100: []IFRS17Row{{Row: RowOpening, Values: [3]float64{-100, 0, 0}}, {Row: RowClosing, Values: [3]float64{-100, 0, 0}}}}
	opened := &IFRS17GroupStatement{Kind: IFRS17KindOpened, LRC: 3109667.46 + 0 + 38978.86}
	st, _, _, _ := IFRS17Statements(ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{"a/term/2026/other/co": asset, "b/term/2026/other/co": opened}), coPlace)
	var rows int
	for _, r := range st {
		col := func(name string) string { return r[slices.Index(IFRS17StatementHeader, name)] }
		switch {
		case r[0] == "total":
			rows++
			if col("insurance_contract_assets") != "100.000000" || col("insurance_contract_liabilities") != "3148646.320000" {
				t.Errorf("the entity's totals %q and %q, want 100.000000 and 3148646.320000", col("insurance_contract_assets"), col("insurance_contract_liabilities"))
			}
		case r[2] == "a":
			if col("insurance_contract_assets") != "100.000000" || col("insurance_contract_liabilities") != "0.000000" {
				t.Errorf("the asset portfolio: %q", r)
			}
		case r[2] == "b":
			if col("insurance_contract_assets") != "0.000000" || col("insurance_contract_liabilities") != "3148646.320000" || col("liability_for_remaining_coverage") != "3148646.320000" {
				t.Errorf("the opened portfolio: %q", r)
			}
		}
	}
	if rows != 1 {
		t.Errorf("%d total rows: %q", rows, st)
	}
}

// A block whose liability for remaining coverage is not computed (a group
// with no closing row that was not opened from imported balances) leaves
// both of its entity's totals blank, never a partial sum.
func TestIFRS17TotalsBlankWhenNotComputed(t *testing.T) {
	asset := &IFRS17GroupStatement{Kind: IFRS17KindExisting,
		Recon101: []IFRS17Row{{Row: RowOpening, Values: [3]float64{-100, 0, 0}}, {Row: RowClosing, Values: [3]float64{-100, 0, 0}}},
		Recon100: []IFRS17Row{{Row: RowOpening, Values: [3]float64{-100, 0, 0}}, {Row: RowClosing, Values: [3]float64{-100, 0, 0}}}}
	missing := &IFRS17GroupStatement{Kind: IFRS17KindExisting}
	st, _, _, _ := IFRS17Statements(ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{"a/term/2026/other/co": asset, "b/term/2026/other/co": missing}), coPlace)
	for _, r := range st {
		col := func(name string) string { return r[slices.Index(IFRS17StatementHeader, name)] }
		if (r[0] == "total" || r[2] == "b") && (col("insurance_contract_assets") != "" || col("insurance_contract_liabilities") != "") {
			t.Errorf("not computed, want blank: %q", r)
		}
	}
}

// The statements' levels (IP1 §4.8): a block by product type has a row
// per product and its own row, a block by whole block its own row only,
// then the entity's total; the reconciliations have each cohort's, each
// block's and the entity's rows, a block's its cohorts' sums; the
// disclosures are per block and per entity. A cohort's words name its
// product, issue year, profitability and block.
func TestIFRS17StatementLevels(t *testing.T) {
	st := func(x float64) *IFRS17GroupStatement {
		return &IFRS17GroupStatement{Kind: IFRS17KindExisting,
			Recon101: []IFRS17Row{{Row: RowOpening, Values: [3]float64{x, 0, 0}}, {Row: RowCashFlows, Values: [3]float64{1, 0, 0}}, {Row: RowClosing, Values: [3]float64{x + 1, 0, 0}}},
			Recon100: []IFRS17Row{{Row: RowOpening, Values: [3]float64{x, 0, 0}}, {Row: RowPremiums, Values: [3]float64{1, 0, 0}}, {Row: RowClosing, Values: [3]float64{x + 1, 0, 0}}}}
	}
	rep := ifrs17StatementReport(t, map[string]*IFRS17GroupStatement{
		"life/term/2026/other/co": st(10), "life/whole_life/2026/other/co": st(20), "life/whole_life/2025/onerous/co": st(30),
		"annuity/whole_block/2026/other/co": st(-5)})
	statement, recon, disc, defects := IFRS17Statements(rep, coPlace)
	if len(defects) != 0 {
		t.Fatalf("defects %+v", defects)
	}
	col := func(r []string, h []string, name string) string { return r[slices.Index(h, name)] }
	var rows []string
	for _, r := range statement {
		rows = append(rows, r[0]+" "+col(r, IFRS17StatementHeader, "block")+" "+col(r, IFRS17StatementHeader, "product")+" "+col(r, IFRS17StatementHeader, "liability_for_remaining_coverage"))
	}
	want := []string{"block annuity  -4.000000", "product life Term life 11.000000", "product life Whole life 52.000000", "block life  63.000000", "total   "}
	if !slices.Equal(rows, want) {
		t.Errorf("statement rows\n%q\nwant\n%q", rows, want)
	}
	if total := statement[len(statement)-1]; col(total, IFRS17StatementHeader, "insurance_contract_assets") != "4.000000" || col(total, IFRS17StatementHeader, "insurance_contract_liabilities") != "63.000000" {
		t.Errorf("the entity's total %q", total)
	}
	levels := map[string]float64{}
	for _, r := range recon {
		if col(r, IFRS17ReconciliationHeader, "row") == RowClosing && col(r, IFRS17ReconciliationHeader, "table") == IFRS17Reconcile101 {
			key := col(r, IFRS17ReconciliationHeader, "level") + " " + col(r, IFRS17ReconciliationHeader, "block") + " " + col(r, IFRS17ReconciliationHeader, "product") + " " + col(r, IFRS17ReconciliationHeader, "issue_year")
			levels[key] = num(t, col(r, IFRS17ReconciliationHeader, "pv_future_cash_flows"))
		}
	}
	for key, x := range map[string]float64{"cohort life Term life 2026": 11, "cohort life Whole life 2025": 31, "cohort annuity  2026": -4, "block life  ": 63, "block annuity  ": -4, "entity   ": 59} {
		if got, ok := levels[key]; !ok || got != x {
			t.Errorf("reconciliation %q closing %v (%v), want %v", key, got, ok, x)
		}
	}
	if len(levels) != 7 {
		t.Errorf("reconciliation levels %v", levels)
	}
	seen := map[string]bool{}
	for _, r := range disc {
		seen[col(r, IFRS17DisclosuresHeader, "level")+" "+col(r, IFRS17DisclosuresHeader, "block")] = true
	}
	if !slices.Equal(slices.Sorted(maps.Keys(seen)), []string{"block annuity", "block life", "entity "}) {
		t.Errorf("disclosures' levels %v", slices.Sorted(maps.Keys(seen)))
	}
	for label, want := range map[string]string{
		"retained_life/whole_life/2025/other/ifrs_co":    "cohort Whole life 2025 · Other, Retained life",
		"retained_life/whole_block/2025/onerous/ifrs_co": "cohort 2025 · Onerous, Retained life",
		"ifrs_co/spia/2026/no_significant_risk/ifrs_co":  "cohort Payout annuity (SPIA / DIA) 2026 · No significant possibility of becoming onerous, Ifrs co",
		"held/coins_term_50/2026/ifrs_co":                "cohort of reinsurance held under Coins term 50, 2026, Ifrs co",
		"block_7/category":                               "group block_7, category",
	} {
		if got := GroupLabelWords(label); got != want {
			t.Errorf("%s reads %q, want %q", label, got, want)
		}
	}
	// A cohort's label (the cohort column, the actuals and opening
	// balances files): its words without the block, which the row's block
	// column gives.
	for label, want := range map[string]string{
		"retained_life/whole_life/2025/other/ifrs_co":    "Whole life 2025 · Other",
		"retained_life/whole_block/2025/onerous/ifrs_co": "2025 · Onerous",
		"held/coins_term_50/2026/ifrs_co":                "2026",
		"block_7/category":                               "block_7/category",
	} {
		if got := IFRS17CohortWords(label); got != want {
			t.Errorf("%s's label %q, want %q", label, got, want)
		}
	}
	// The reconciliation's place columns in words: the 2025 cohort, sorted
	// onerous, carries no loss component, so it is shown not onerous (IF4 I).
	for _, r := range recon {
		if col(r, IFRS17ReconciliationHeader, "level") == IFRS17LevelCohort && col(r, IFRS17ReconciliationHeader, "issue_year") == "2025" && col(r, IFRS17ReconciliationHeader, "profitability") != IFRS17NotOnerous {
			t.Errorf("the 2025 cohort's profitability %q, want %s", col(r, IFRS17ReconciliationHeader, "profitability"), IFRS17NotOnerous)
		}
	}
}

func num(t *testing.T, s string) float64 {
	t.Helper()
	x, err := strconv.ParseFloat(s, 64)
	if err != nil {
		t.Fatal(err)
	}
	return x
}
