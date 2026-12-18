//go:build audit

package gui

import (
	"io"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/layout"
)

// gui-rb-av-01: a fixed strategy's ceiling is not in its read-back.
func TestAuditFixedCeilingReadBack(t *testing.T) {
	w := wordsFor(t, `{name: F, method: fixed, declared_rate_by_policy_year: [0.04], ceiling: 0.03}`)
	t.Logf("credit: %s\nread-back: %s", w.Credit, w.ReadBack)
	if !strings.Contains(w.ReadBack, "3%") {
		t.Errorf("ceiling 0.03 on a declared 0.04: the read-back says the strategy takes 4.00%% (the engine credits min(ceiling, max(floor, 0.04)) = 3.00%%): %q", w.ReadBack)
	}
	w = wordsFor(t, `{name: F, method: fixed, declared_rate_by_policy_year: [0.25]}`)
	t.Logf("default ceiling: credit: %s\nread-back: %s", w.Credit, w.ReadBack)
	if !strings.Contains(w.ReadBack, "20%") {
		t.Errorf("declared 0.25, default ceiling 0.20: the read-back says %q (the engine credits 20%%)", w.ReadBack)
	}
}

// gui-rb-av-02: a fixed strategy declared from the pool's earned rate
// (earned_rate: portfolio) reads back as 0.00%.
func TestAuditFixedPortfolioReadBack(t *testing.T) {
	for _, y := range []string{
		`{name: F, method: fixed, declared_rate_by_policy_year: {earned_rate: portfolio, target_spread: 0.01}}`,
		`{name: F, method: fixed, declared_rate_by_policy_year: {earned_rate: {portfolio: ALL, income: gross}, target_spread: 0.01}}`,
	} {
		s, err := assumptions.ReadStrategy([]byte(y), "s")
		if err != nil {
			t.Fatalf("%s: %v", y, err)
		}
		src := s.DeclaredRate.Values()[0].Source
		w := wordsOf(s)
		t.Logf("source %+v\ncredit: %s\nread-back: %s", *src, w.Credit, w.ReadBack)
		if !strings.Contains(strings.ToLower(w.ReadBack), "earned rate") {
			t.Errorf("%s: read-back %q; the engine credits %v × the pool's earned rate %+v", y, w.ReadBack, src.Scalar, src.Spread)
		}
	}
}

// gui-rb-av-03: a glwb_rider code matched to a design by case only reads as
// matched on the page; the engine looks a design up by its exact name.
func TestAuditGLWBRiderCase(t *testing.T) {
	cf := &codedField{Column: "RIDER", Codes: []codeRow{{Code: "gold", Policies: 10, Value: "gold"}}}
	resolveRiderCodes(cf, nil, []string{"GOLD"})
	t.Logf("page: %+v unmatched %d", cf.Codes[0], cf.Unmatched)
	terms := assumptions.ContractTerms{GLWBDesigns: []*assumptions.GLWB{{Name: "GOLD"}}}
	engine := terms.GLWBDesign("gold") // projection/glwb.go glwbDesign reads the record's glwb_rider through this
	if cf.Unmatched == 0 && engine == nil {
		t.Errorf("code gold: page matched to %q with 0 unmatched; the engine's GLWBDesign(%q) = nil (glwbDesign: \"glwb_rider \\\"gold\\\" is not a design\")", cf.Codes[0].Value, "gold")
	}
}

// gui-rb-av-04: the premium guarantees' read-backs on withdrawals.
func TestAuditSGWithdrawalWords(t *testing.T) {
	g, err := assumptions.ReadSecondaryGuarantee([]byte(`{name: m, kind: cumulative_premium, lifetime: true, minimum_premium_annual: 1200, withdrawals_reduce_premiums_paid: false}`), "g", "")
	if err != nil {
		t.Fatal(err)
	}
	txt := sgText(g)
	t.Logf("cumulative, withdrawals do not count: %s", txt)
	if strings.Contains(txt, "premiums paid less withdrawals") && strings.Contains(txt, "Withdrawals do not count against it") {
		t.Errorf("cumulative premium with withdrawals_reduce_premiums_paid false: the read-back says both %q and %q", "premiums paid less withdrawals", "Withdrawals do not count against it")
	}
	g, err = assumptions.ReadSecondaryGuarantee([]byte(`{name: s, kind: specified_premium, lifetime: true, specified_premium_annual: 1200}`), "g", "")
	if err != nil {
		t.Fatal(err)
	}
	txt = sgText(g)
	t.Logf("specified: %s", txt)
	if !strings.Contains(txt, "withdrawal") {
		t.Errorf("specified premium: the engine reduces the premiums paid by withdrawals (ulGuarantees: WithdrawalsReducePaid: true; secondary_guarantees.md: \"premiums paid less withdrawals\"); the read-back says none: %q", txt)
	}
}

// gui-rb-av-05: the strategies row's add-up check is 0.005, the engine's
// 0.01 (projection/fia.go fiaAVTolerance).
func TestAuditStrategiesAddUpScan(t *testing.T) {
	row := &listRow{Group: strategiesGroup}
	data := "ID,AV,S1,S2\nA,1000.00,600.00,399.993\nB,1000.00,600.00,400.00\n"
	open := func() (io.ReadCloser, error) { return io.NopCloser(strings.NewReader(data)), nil }
	p := scanPlan{av: 1, amtScale: 1, avScale: 1, amount: []int{2, 3}, names: []string{"S1", "S2"}}
	scanList(open, layout.CSVSpec{Delimiter: ',', Header: true}, p, row)
	t.Logf("rows %d, with AV %d, add up %d", row.Rows, row.TotalRows, row.AddUp)
	if row.AddUp != row.TotalRows {
		t.Errorf("record A: strategy values sum to 999.993 against AV 1000 (diff 0.007, inside the engine's fiaAVTolerance 0.01, so the reader accepts it); the page counts %d of %d adding up and warns", row.AddUp, row.TotalRows)
	}
}

// Handoff assump-av-02: what the strategy page reads back when the order
// matters but spread_applies is not required.
