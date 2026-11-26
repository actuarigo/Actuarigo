package gui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The endowment's page is its own layout (SPEC_38e): whole life's keys
// without the maturity age, reduced paid-up, extended term and paid-up
// lapse, plus the endowment block, each placed once in its group, the
// endowment's keys under Contractual terms › Benefits (SPEC_V12); a new
// endowment must enter its maturity benefit, mortality table and lapse
// rates, and its survival benefits once switched on.
func TestEndowmentLayout(t *testing.T) {
	l := layoutFor(projection.ProductEndowment)
	if l != &endowmentLayout {
		t.Fatal("the endowment is drawn by the fallback")
	}
	var titles []string
	for _, g := range l.Sections {
		titles = append(titles, g.Title)
	}
	if want := []string{"Policies", "Current balances", "Product features", "Premiums", "Dividends", "Mortality", "Lapse", "Loans", "Commissions", "Expenses", "Riders", "Reinsurance", "Valuation settings", "Modeling"}; !slices.Equal(titles, want) {
		t.Errorf("sections %v, want %v", titles, want)
	}
	for key, group := range map[string]string{
		"endowment.maturity_pct_of_face": "Product features", "endowment.death_benefit": "Product features", "death_benefit": "Product features",
		"cash_values": "Product features", "premium.type": "Premiums", "commissions.upfront_pct_of_premium": "Commissions",
		"endowment.survival_benefits": "Product features", "endowment.face_after_survival_benefit": "Product features",
		"dividends.method": "Dividends", "dividends.interest_adjustment.dividend_rate": "Dividends",
		"policy_loans.repay_from_survival_benefits": "Loans", "riders": "Riders",
		"mortality.table": "Mortality", "lapse.rates_by_policy_year": "Lapse", "expenses.per_policy_annual": "Expenses", "expenses.premium_tax": "Premiums",
		"discount_rate": "Modeling", "lapse.on_due_date": "Lapse", "lapse_at_horizon": "Modeling",
	} {
		if got := l.sectionOf(key); got != group {
			t.Errorf("%s is in %q, want %q", key, got, group)
		}
	}
	for _, key := range []string{"maturity_age", "rpu_election", "eti_election", "paid_up_lapse.rates_by_policy_year"} {
		if l.sectionOf(key) != "" {
			t.Errorf("%s is on the endowment's page", key)
		}
	}
	type req struct {
		key, chunk string
	}
	var got []req
	l.walk(func(it layoutItem, chunk string) {
		if it.BlankStart {
			got = append(got, req{it.Key, chunk})
		}
	})
	// Nothing is required (UI02_2a): the survival benefits start blank (none);
	// the maturity benefit shows the loader's 100% of the face.
	// The numbers left out load at their default, so they start blank too (UI02_2d).
	want := []req{{"endowment.survival_benefits", "survival_benefits"}, {"endowment.maturity_pct_of_face", ""}, {"premium.policy_fee_annual", ""}, {"expenses.premium_tax", ""},
		{"dividends.dividend_scale_scalar", "dividends"}, {"dividends.first_dividend_year", "dividends"}, {"dividends.bonus.first_bonus_year", "dividends"},
		{"dividends.terminal_dividend_from_year", "dividends"}, {"dividends.terminal_bonus.from_year", "dividends"}, {"mortality.table", ""}, {"mortality.additive", ""},
		{"lapse.rates_by_policy_year", ""}, {"lapse.scalar", ""}, {"lapse.additive", ""}}
	if !slices.Equal(got, want) {
		t.Errorf("required %v, want %v", got, want)
	}
	if l.labelOf("lapse.rates_by_policy_year") != "Lapse rate, by policy year" || l.labelOf("endowment.maturity_pct_of_face") != "At maturity" {
		t.Errorf("labels: %q, %q", l.labelOf("lapse.rates_by_policy_year"), l.labelOf("endowment.maturity_pct_of_face"))
	}
	var switches []string
	for _, sec := range l.Sections {
		if sec.Switch != "" {
			switches = append(switches, sec.Switch)
		}
	}
	if !slices.Equal(switches, []string{"dividends", "policy_loans", "riders"}) {
		t.Errorf("switchable sections %v", switches)
	}
}

// Survival benefits switched off write survival_benefits: [] (the
// feature's off value), the file loads, and it reopens with the feature
// off: the setup card reads No, and its list is not still needed.
func TestEndowmentSurvivalBenefitsOff(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	path := filepath.Join(td, "golden", "inputs", "liability_assumptions_endowment.yaml")
	d := apiGetDoc(t, s, docLiability, path, projection.ProductEndowment)
	if !featureHeld("survival_benefits", d.Values, projection.ProductEndowment) {
		t.Fatal("the fixture's survival benefits read as off")
	}
	// Off, as the setup card's No sends it: each key at its off value, the
	// list as the page holds it (no rules: an empty list).
	req := reqFrom(withPath(d, path), projection.ProductEndowment)
	i := slices.IndexFunc(features, func(ft feature) bool { return ft.Name == "survival_benefits" })
	for k, v := range features[i].None {
		req.Values[k] = v
	}
	if r := apiSaveDoc(t, s, req); r["saved"] != true {
		t.Fatalf("not saved: %v", r["errors"])
	}
	raw := string(readFile(t, path))
	if !strings.Contains(raw, "survival_benefits: []") {
		t.Errorf("off, the survival benefits are not written []:\n%s", raw)
	}
	if _, err := assumptions.LoadBasis(path); err != nil {
		t.Fatalf("the file does not load: %v", err)
	}
	again := apiGetDoc(t, s, docLiability, path, projection.ProductEndowment)
	if featureHeld("survival_benefits", again.Values, projection.ProductEndowment) || slices.Contains(again.On, "survival_benefits") {
		t.Errorf("reopened, the survival benefits read as on")
	}
	for _, e := range again.Errors {
		if strings.HasPrefix(e, "endowment.survival_benefits") {
			t.Errorf("off, the survival benefits are listed: %s", e)
		}
	}
}

// The Benefits block's read-back (SPEC_V12) puts the block in words
// through the loader: the fixture's money-back plans rule by rule; a
// schedule for every policy; no survival benefits; a pure endowment; the
// reduced death benefit; and the loader's errors on their keys.
func TestDescribeEndowment(t *testing.T) {
	rules := func(rs ...any) []any { return rs }
	r := func(plan string, v any) map[string]any {
		when := map[string]any{}
		if plan != "" {
			when["plan"] = []any{plan}
		}
		return map[string]any{"when": when, "value": v}
	}
	sb := func(pairs ...float64) []any {
		var out []any
		for i := 0; i < len(pairs); i += 2 {
			out = append(out, map[string]any{"policy_year": pairs[i], "pct_of_face": pairs[i+1]})
		}
		if out == nil {
			out = []any{}
		}
		return out
	}
	ask := func(v map[string]any) described {
		d, err := describeValue(describeRequest{Product: projection.ProductEndowment, Key: endowmentMaturityKey, Value: v})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, c := range []struct {
		name string
		v    map[string]any
		want string
	}{
		{"by plan, as the spec's example", map[string]any{
			endowmentSurvivalKey: rules(r("MB20", sb(5, 0.2, 10, 0.2, 15, 0.2)), r("", sb())),
			endowmentMaturityKey: rules(r("", 1.0)), endowmentAfterKey: "unchanged", endowmentDeathKey: "face"},
			"Plan MB20 pays 20% of face at the end of years 5, 10 and 15, and the full face at maturity. Every other plan pays nothing before maturity. Deaths pay the full face, including after a survival benefit."},
		{"the fixture: maturity by plan too", map[string]any{
			endowmentSurvivalKey: rules(map[string]any{"when": map[string]any{"plan": []any{"MB20", "MB20L"}}, "value": sb(5, 0.2, 10, 0.2, 15, 0.2)}, r("", sb())),
			endowmentMaturityKey: rules(map[string]any{"when": map[string]any{"plan": []any{"MB20", "MB20L"}}, "value": 0.4}, r("", 1.0))},
			"Plans MB20 and MB20L pay 20% of face at the end of years 5, 10 and 15. Every other plan pays nothing before maturity. At maturity, plans MB20 and MB20L: 40% of face; every other plan: the full face. Deaths pay the full face, including after a survival benefit."},
		{"for every policy, reduced", map[string]any{
			endowmentSurvivalKey: rules(r("", sb(5, 0.1, 10, 0.2, 15, 0.2))), endowmentMaturityKey: rules(r("", 0.5)), endowmentAfterKey: "reduced"},
			"The policy pays 10% of face at the end of year 5 and 20% of face at the end of years 10 and 15, and 50% of face at maturity. Deaths pay the face less the share of face already paid as survival benefits."},
		{"off", map[string]any{endowmentSurvivalKey: []any{}, endowmentMaturityKey: nil},
			"The policy pays the full face at maturity, and no survival benefits before it. Deaths pay the face."},
		{"pure endowment", map[string]any{endowmentSurvivalKey: rules(r("", sb())), endowmentDeathKey: "none"},
			"The policy pays the full face at maturity, and no survival benefits before it. Deaths pay nothing: a pure endowment."},
	} {
		if d := ask(c.v); d.Text != c.want || len(d.Errors) > 0 {
			t.Errorf("%s:\n got %q (%v)\nwant %q", c.name, d.Text, d.Errors, c.want)
		}
	}
	bad := ask(map[string]any{endowmentSurvivalKey: rules(r("", sb(5, 0.6, 10, 0.6))), endowmentAfterKey: "reduced"})
	if bad.Text != "" || len(bad.Errors) != 1 || bad.Errors[0].Key != endowmentSurvivalKey || !strings.Contains(bad.Errors[0].Message, "at most 1") {
		t.Errorf("reduced, adding up to 1.2: %+v", bad)
	}
	zero := 0
	item, err := describeValue(describeRequest{Product: projection.ProductEndowment, Key: endowmentSurvivalKey, Index: &zero, Value: map[string]any{"policy_year": 5.0, "pct_of_face": 0.2}})
	if err != nil || item.Summary != "20% of face at the end of policy year 5" {
		t.Errorf("one survival benefit: %+v %v", item, err)
	}
}
