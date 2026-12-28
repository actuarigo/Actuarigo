package reinsurance

import (
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// yrtTable is a small made-up select & ultimate table of rates per 1,000.
const yrtTable = "# actuarigo table: 1\n# past last column: continue_by_attained_age\nissue_age,policy_year,rate\n40,1,1.0\n40,2,2.0\n40,3,3.0\n41,1,1.5\n41,2,2.5\n41,3,3.5\n42,1,2.0\n42,2,3.0\n42,3,4.0\n"

// load writes a treaty file (and the YRT table next to it) and loads it.
func load(t *testing.T, body string) (*Treaties, error) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "yrt.csv"), []byte(yrtTable), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "reinsurance.yaml")
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(p)
}

func mustLoad(t *testing.T, body string) *Treaties {
	t.Helper()
	ts, err := load(t, body)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func wantErr(t *testing.T, body string, parts ...string) {
	t.Helper()
	_, err := load(t, body)
	if err == nil {
		t.Fatalf("no error for\n%s", body)
	}
	for _, p := range parts {
		if !strings.Contains(err.Error(), p) {
			t.Errorf("error %q does not mention %q", err, p)
		}
	}
}

const full = `treaties:
  - name: coins_wl_50
    form: coinsurance
    quota_share:
      - {plan: WL, value: 0.50}
      - {value: 0.00}
    allowance_pct_of_premium_by_policy_year: [1.00, 0.10]
    recapture_after_policy_year: 20
  - name: modco_spda
    form: modco
    quota_share: 0.40
    allowance_pct_of_premium_by_policy_year: [0.02]
    modco_rate: 0.045
  - name: yrt_excess
    form: yrt
    excess_of_retention: 100000
    nar_basis: death_benefit_less_cash_value
    rates:
      table: yrt.csv
      scalar: 1.25
    per_policy_annual: 12
    applies_to_treaty_field: true
`

func TestLoadEveryKey(t *testing.T) {
	ts := mustLoad(t, full)
	if got := strings.Join(ts.Names(), ","); got != "coins_wl_50,modco_spda,yrt_excess" {
		t.Fatalf("names %s", got)
	}
	c, m, y := ts.Treaties[0], ts.Treaties[1], ts.Treaties[2]
	if c.Form != Coinsurance || c.RecaptureAfterPolicyYear != 20 || c.ExcessOfRetention != nil || c.AppliesToTreatyField {
		t.Errorf("coinsurance %+v", c)
	}
	if m.Form != Modco || m.ModcoRate.Rate != 0.045 || m.ModcoRate.ReadsScenario() || m.RecaptureAfterPolicyYear != 0 {
		t.Errorf("modco %+v", m)
	}
	if y.Form != YRT || *y.ExcessOfRetention != 100000 || y.NARBasis != NARLessCashValue || y.PerPolicyAnnual != 12 || !y.AppliesToTreatyField {
		t.Errorf("yrt %+v", y)
	}
	if ts.ReadsScenario() {
		t.Error("no treaty reads a scenario")
	}

	wl := assumptions.Policy{PlanCode: "WL", IssueAge: 41}
	pts, err := ts.For(wl, 250000, true, "yrt_excess")
	if err != nil {
		t.Fatal(err)
	}
	if pts[0].Share != 0.5 || len(pts[0].Allowance) != 2 || pts[0].Allowance[1] != 0.10 {
		t.Errorf("coinsurance for WL %+v", pts[0])
	}
	if pts[1].Share != 0.4 || pts[1].Allowance[0] != 0.02 {
		t.Errorf("modco %+v", pts[1])
	}
	// Excess of retention: (250,000 − 100,000) / 250,000.
	if pts[2].Share != 0.6 {
		t.Errorf("excess of retention share %v, want 0.6", pts[2].Share)
	}
	// Rate per 1,000 × scalar, by issue age and policy year.
	if got, err := pts[2].Rates.Rate(41, 2); err != nil || got != 2.5*1.25 {
		t.Errorf("yrt rate %v (%v)", got, err)
	}
	if got, err := pts[2].Rates.Rate(41, 3); err != nil || got != 3.5*1.25 { // ultimate, attained age 43
		t.Errorf("yrt ultimate rate %v (%v)", got, err)
	}

	// Another plan takes the second rule; a record whose treaty field does
	// not name yrt_excess is not ceded under it; a face below the
	// retention cedes nothing.
	other := assumptions.Policy{PlanCode: "TERM", IssueAge: 40}
	pts, err = ts.For(other, 250000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if pts[0].Share != 0 || pts[2].Share != 0 {
		t.Errorf("shares %v %v, want 0 and 0", pts[0].Share, pts[2].Share)
	}
	pts, _ = ts.For(other, 50000, true, "coins_wl_50; yrt_excess")
	if pts[2].Share != 0 {
		t.Errorf("face below the retention: share %v", pts[2].Share)
	}
	if _, err := ts.For(other, 50000, true, "nope"); err == nil || !strings.Contains(err.Error(), `treaty "nope"`) {
		t.Errorf("unknown name in the treaty field: %v", err)
	}
}

func TestRecapture(t *testing.T) {
	ts := mustLoad(t, full)
	pts, err := ts.For(assumptions.Policy{PlanCode: "WL"}, 1000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := pts[0].ShareIn(20); got != 0.5 {
		t.Errorf("policy year 20: %v", got)
	}
	if got := pts[0].ShareIn(21); got != 0 {
		t.Errorf("policy year 21 (recaptured): %v", got)
	}
	if got := pts[1].ShareIn(99); got != 0.4 {
		t.Errorf("no recapture: %v", got)
	}
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: 1}, recapture_after_policy_year: 0}\n",
		"recapture_after_policy_year = 0 must be at least 1")
}

// The coinsurance and modco shares of a policy add up to at most 1; a YRT
// share is independent of them.
func TestSharesAddUpToOne(t *testing.T) {
	body := `treaties:
  - {name: a, form: coinsurance, quota_share: [{plan: X, value: 0.7}, {value: 0.5}], allowance_pct_of_premium_by_policy_year: []}
  - {name: b, form: modco, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: [], modco_rate: 0.04}
  - {name: c, form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: 1}}
`
	ts := mustLoad(t, body)
	if _, err := ts.For(assumptions.Policy{PlanCode: "Y"}, 1000, true, ""); err != nil {
		t.Errorf("0.5 + 0.5 (+ YRT 1): %v", err)
	}
	if _, err := ts.For(assumptions.Policy{PlanCode: "X"}, 1000, true, ""); err == nil || !strings.Contains(err.Error(), "more than 1") {
		t.Errorf("0.7 + 0.5: %v", err)
	}
}

func TestModcoRateSource(t *testing.T) {
	ts := mustLoad(t, "treaties:\n  - {name: m, form: modco, quota_share: 0.8, allowance_pct_of_premium_by_policy_year: [0.02], modco_rate: {tenor: 10y, scalar: 0.9, spread: 0.0025}}\n")
	src := ts.Treaties[0].ModcoRate
	if !src.ReadsScenario() || src.Tenor != "10y" || src.Scalar != 0.9 || src.Spread != 0.0025 || !ts.ReadsScenario() {
		t.Errorf("rate source %+v", src)
	}
	ts = mustLoad(t, "treaties:\n  - {name: m, form: modco, quota_share: 0.8, allowance_pct_of_premium_by_policy_year: [], modco_rate: {rate: 0.03}}\n")
	if ts.Treaties[0].ModcoRate.Rate != 0.03 {
		t.Errorf("rate %+v", ts.Treaties[0].ModcoRate)
	}
	base := "treaties:\n  - {name: m, form: modco, quota_share: 0.8, allowance_pct_of_premium_by_policy_year: [], modco_rate: %s}\n"
	wantErr(t, strings.Replace(base, "%s", "{tenor: 10x}", 1), "modco_rate")
	wantErr(t, strings.Replace(base, "%s", "{rate: 0.03, spread: 0.01}", 1), "modco_rate")
	wantErr(t, strings.Replace(base, "%s", "{scalar: 1}", 1), "modco_rate: give a rate, or a tenor")
	wantErr(t, strings.Replace(base, "%s", "{rate: 0.03, extra: 1}", 1), "extra")
}

func TestRequiredKeys(t *testing.T) {
	wantErr(t, "treaties: []\n", `missing required key "treaties"`)
	wantErr(t, "treaties:\n  - {form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: 1}}\n", `missing required key "name"`)
	wantErr(t, "treaties:\n  - {name: a, quota_share: 1}\n", `missing required key "form"`)
	wantErr(t, "treaties:\n  - {name: a, form: stoploss, quota_share: 1}\n", `form "stoploss" must be coinsurance, modco or yrt`)
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, allowance_pct_of_premium_by_policy_year: []}\n", `missing required key "quota_share" (or excess_of_retention or layer_limit)`)
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1}\n", `missing required key "allowance_pct_of_premium_by_policy_year" (use [] for none)`)
	wantErr(t, "treaties:\n  - {name: a, form: modco, quota_share: 1, allowance_pct_of_premium_by_policy_year: []}\n", `missing required key "modco_rate"`)
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1}\n", `missing required key "rates"`)
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {scalar: 1}}\n", `missing required key "table"`)
}

func TestBadValues(t *testing.T) {
	wantErr(t, "treaties:\n  - {name: 'a b', form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: []}\n", "may use only letters")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: []}\n  - {name: a, form: coinsurance, quota_share: 0, allowance_pct_of_premium_by_policy_year: []}\n", `name "a" is used twice`)
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1.2, allowance_pct_of_premium_by_policy_year: []}\n", "quota_share = 1.2 is outside [0, 1]")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, excess_of_retention: 5, layer_limit: 5, allowance_pct_of_premium_by_policy_year: []}\n", "layer_limit (5) must be greater than excess_of_retention (5)")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, layer_limit: 0, allowance_pct_of_premium_by_policy_year: []}\n", "layer_limit (0) must be greater than excess_of_retention (0)")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, excess_of_retention: -5, allowance_pct_of_premium_by_policy_year: []}\n", "must not be negative")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [-0.1]}\n", "must not be negative")
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, nar_basis: face, rates: {table: yrt.csv, scalar: 1}}\n", `nar_basis "face"`)
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {table: missing.csv, scalar: 1}}\n", "missing.csv")
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: -1}}\n", "scalar = -1 must not be negative")
}

// Keys of another form are errors, not ignored.
func TestFormKeyMismatch(t *testing.T) {
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: 1}, allowance_pct_of_premium_by_policy_year: [0.1]}\n",
		"yrt does not take allowance_pct_of_premium_by_policy_year")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], modco_rate: 0.04}\n",
		"coinsurance does not take modco_rate")
	wantErr(t, "treaties:\n  - {name: a, form: modco, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], modco_rate: 0.04, rates: {table: yrt.csv, scalar: 1}}\n",
		"modco does not take rates")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], nar_basis: death_benefit}\n",
		"coinsurance does not take nar_basis")
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], per_policy_annual: 1}\n",
		"coinsurance does not take per_policy_annual")
}

func TestStrictAndHooks(t *testing.T) {
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], quota: 1}\n", "quota")
	wantErr(t, "treaty: []\n", "treaty")
	for _, k := range []string{"experience_refund", "counterparty_haircut", "expense_charges", "new_business_only"} {
		wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], "+k+": 1}\n", k+" is not yet supported")
	}
}

// A file can extend another; the base's rate table stays the file next to
// the base.
func TestExtends(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "base"), 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"base/yrt.csv":          yrtTable,
		"base/reinsurance.yaml": "treaties:\n  - {name: y, form: yrt, quota_share: 0.5, rates: {table: yrt.csv, scalar: 1}}\n",
		"child.yaml":            "extends: base/reinsurance.yaml\n",
	}
	for p, b := range files {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(b), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ts, err := Load(filepath.Join(dir, "child.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if len(ts.SourceFiles) != 2 || ts.Treaties[0].Rates.Values()[0].Table == nil {
		t.Errorf("sources %v", ts.SourceFiles)
	}
}

// Unknown keys inside a varies-by value are errors too.
func TestStrictInRules(t *testing.T) {
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: {table: yrt.csv, scalar: 1, scale: 2}}\n", "scale")
	wantErr(t, "treaties:\n  - {name: a, form: yrt, quota_share: 1, rates: [{plan: X, value: {table: yrt.csv, scalar: 1, scale: 2}}]}\n", "scale")
}

// applies_to scopes a treaty to the in-force, to new issues, or (the
// default) to both.
func TestAppliesTo(t *testing.T) {
	ts := mustLoad(t, `treaties:
  - {name: a, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}
  - {name: b, form: coinsurance, quota_share: 0.2, allowance_pct_of_premium_by_policy_year: [], applies_to: inforce_only}
  - {name: c, form: coinsurance, quota_share: 0.2, allowance_pct_of_premium_by_policy_year: [], applies_to: new_business_only}
`)
	for i, want := range []struct{ inforce, newIssue bool }{{true, true}, {true, false}, {false, true}} {
		if tr := ts.Treaties[i]; tr.Covers(false) != want.inforce || tr.Covers(true) != want.newIssue {
			t.Errorf("%s (%s): covers in force %v, new issues %v", tr.Name, tr.AppliesTo, tr.Covers(false), tr.Covers(true))
		}
	}
	wantErr(t, "treaties:\n  - {name: a, form: coinsurance, quota_share: 1, allowance_pct_of_premium_by_policy_year: [], applies_to: new}\n", `applies_to "new" must be all, inforce_only or new_business_only`)
}

// The settlement keys: a recapture after a policy year or at a date (not
// both), a fee not used without a recapture, an effective date and a ceding
// commission needing it (not on YRT).
func TestSettlementKeys(t *testing.T) {
	const coins = "treaties:\n  - name: c\n    form: coinsurance\n    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: []\n"
	ts := mustLoad(t, coins+"    recapture_date: 2030-06-30\n    recapture_fee: 5\n    effective: 2026-12-31\n    initial_ceding_commission_pct_of_ceded_reserve: 0.04\n")
	c := ts.Treaties[0]
	if c.RecaptureDate.Format(yamlx.DateLayout) != "2030-06-30" || c.RecaptureFee != 5 || c.Effective == nil || c.Effective.String() != "2026-12-31" ||
		c.InitialCedingCommissionPct != 0.04 || !c.Recaptures() || !c.SettlesRecapture() {
		t.Errorf("treaty %+v", c)
	}
	if ts := mustLoad(t, coins+"    effective: valuation_date\n    initial_ceding_commission: 12\n"); !ts.Treaties[0].Effective.ValuationDate || ts.Treaties[0].InitialCedingCommission != 12 {
		t.Errorf("effective valuation_date: %+v", ts.Treaties[0].Effective)
	}
	if c := mustLoad(t, coins).Treaties[0]; c.Effective != nil || c.Recaptures() || c.SettlesRecapture() {
		t.Errorf("no settlement keys: %+v", c)
	}
	wantErr(t, coins+"    recapture_date: 2030-06-30\n    recapture_after_policy_year: 5\n", "recapture_after_policy_year or recapture_date")
	wantErr(t, coins+"    recapture_date: 30/06/2030\n", "recapture_date", "YYYY-MM-DD")
	// A fee with no recapture loads and is not used (ACT-446), from any
	// source; both fees are still refused.
	for _, fee := range []string{"recapture_fee: 5", "recapture_fee_pct_of_ceded_reserve: 0.1", "recapture_fee: [{sex: M, value: 1}, {value: 2}]",
		"recapture_fee_pct_of_ceded_reserve: [{sex: M, value: 0.1}, {value: 0.2}]", "recapture_fee: {from_inforce: src, default: 3}"} {
		c := mustLoad(t, coins+"    "+fee+"\n").Treaties[0]
		if c.Recaptures() || c.SettlesRecapture() {
			t.Errorf("%s, no recapture: recaptures %v, settles %v", fee, c.Recaptures(), c.SettlesRecapture())
		}
		if pt, err := c.For(assumptions.Policy{Attrs: map[string]string{"src": "4"}}, 1000, true, ""); err != nil || pt.SettlesRecapture() {
			t.Errorf("%s, no recapture, for a policy: settles %v, %v", fee, pt.SettlesRecapture(), err)
		}
	}
	wantErr(t, coins+"    recapture_fee: 5\n    recapture_fee_pct_of_ceded_reserve: 0.1\n", "not both")
	wantErr(t, coins+"    recapture_fee: -5\n", "must not be negative")
	wantErr(t, coins+"    recapture_after_policy_year: 5\n    recapture_fee: 5\n    recapture_fee_pct_of_ceded_reserve: 0.1\n", "not both")
	wantErr(t, coins+"    recapture_after_policy_year: 5\n    recapture_fee: -1\n", "must not be negative")
	wantErr(t, coins+"    effective: soon\n", "effective", "valuation_date or a date")
	wantErr(t, coins+"    initial_ceding_commission: 3\n", "needs effective")
	// A recapture on or before the start date: the treaty would never cede
	// (ACT-175). One day after is a valid file, and valuation_date is
	// placed only by the projection.
	wantErr(t, coins+"    effective: 2026-03-01\n    recapture_date: 2026-03-01\n", "the recapture date 2026-03-01 is not after the date it takes effect, 2026-03-01")
	wantErr(t, coins+"    effective: 2026-03-01\n    recapture_date: 2025-12-31\n", "never cede")
	mustLoad(t, coins+"    effective: 2026-03-01\n    recapture_date: 2026-03-02\n")
	mustLoad(t, coins+"    effective: valuation_date\n    recapture_date: 2026-03-02\n")
	wantErr(t, "treaties:\n  - name: y\n    form: yrt\n    quota_share: 0.5\n    rates: {table: yrt.csv, scalar: 1}\n    effective: valuation_date\n    initial_ceding_commission: 3\n",
		"yrt does not take initial_ceding_commission")
	// A YRT recapture moves no cash unless it has a fee; a coinsurance one does.
	y := mustLoad(t, "treaties:\n  - name: y\n    form: yrt\n    quota_share: 0.5\n    rates: {table: yrt.csv, scalar: 1}\n    recapture_after_policy_year: 3\n").Treaties[0]
	if y.SettlesRecapture() {
		t.Error("a YRT recapture with no fee settles")
	}
}

// Unfinished: the refusal of two keys that do not go together, one read per
// policy, which the loader cannot give as the file's (ACT-446); nil for a
// treaty whose reads are as good typed.
func TestTreatyUnfinished(t *testing.T) {
	const coins = "treaties:\n  - name: c\n    form: coinsurance\n    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: []\n    "
	for _, c := range []struct{ keys, want string }{
		{"initial_ceding_commission: SRC", "needs effective"},
		{"initial_ceding_commission_pct_of_ceded_reserve: SRC", "needs effective"},
		{"effective: valuation_date\n    initial_ceding_commission: SRC", ""},
		{"effective: valuation_date\n    initial_ceding_commission: SRC\n    initial_ceding_commission_pct_of_ceded_reserve: 0.1", "not both"},
		{"recapture_fee: SRC", ""}, // not used without a recapture
		{"recapture_fee: SRC\n    recapture_fee_pct_of_ceded_reserve: 0.1", "not both"},
		{"recapture_after_policy_year: 7\n    recapture_fee: SRC", ""},
		{"recapture_after_policy_year: SRC\n    recapture_fee: 3", ""},
		{"recapture_after_policy_year: 7\n    recapture_fee: SRC\n    recapture_fee_pct_of_ceded_reserve: SRC", "not both"},
		{"recapture_after_policy_year: SRC\n    recapture_date: 2031-12-31", "not both"},
		{"per_policy_annual: SRC", "coinsurance does not take per_policy_annual"},
		{"excess_of_retention: SRC\n    layer_limit: 5000\n    recapture_after_policy_year: SRC", ""},
		{"excess_of_retention: 600\n    layer_limit: SRC", ""},
		// Two typed, whatever else is read: the read hides the file's error.
		{"layer_limit: SRC\n    recapture_fee: 1\n    recapture_fee_pct_of_ceded_reserve: 0.1", "not both"},
	} {
		for _, src := range []string{"{from_inforce: src}", "{from_table: fee.csv}", "[{sex: M, value: 1}, {value: 2}]"} {
			dir := t.TempDir()
			path := filepath.Join(dir, "treaties.yaml")
			keys := strings.ReplaceAll(c.keys, "SRC", src)
			for name, text := range map[string]string{path: "format_version: 2\n" + coins + keys + "\n", filepath.Join(dir, "fee.csv"): "sex,value\nM,1\nF,2\n"} {
				if err := os.WriteFile(name, []byte(text), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			ts, err := Load(path)
			if err != nil {
				t.Fatalf("%s: %v", keys, err)
			}
			err = ts.Treaties[0].Unfinished()
			if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want) || !strings.Contains(err.Error(), "treaties[0] (c): ")) {
				t.Errorf("%s: %v, want %q", keys, err, c.want)
			}
		}
	}
}

func readsKey(t *Treaty, key string) bool {
	_, ok := t.PerPolicy.Source(key)
	return ok
}

// Every number of a treaty that can be read per policy has a stand-in the
// loader takes (readStandIn): a new one it refuses at 0 fails here, rather
// than being listed as a fault of the user's treaty.
func TestReadStandInsTaken(t *testing.T) {
	base := map[Form]string{
		Coinsurance: "    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: []\n    effective: valuation_date\n",
		Modco:       "    quota_share: 0.5\n    allowance_pct_of_premium_by_policy_year: []\n    effective: valuation_date\n    modco_rate: 0.03\n",
		YRT:         "    quota_share: 0.5\n    rates: {rate: 1}\n",
	}
	seen := 0
	try := func(key, text string) {
		t.Helper()
		seen++
		var refused []string
		for form, keys := range base {
			ts, err := load(t, "treaties:\n  - name: c\n    form: "+string(form)+"\n"+keys+text)
			if err != nil {
				t.Fatalf("%s on %s: %v", key, form, err)
			}
			if tr := ts.Treaties[0]; tr.PerPolicy == nil || !readsKey(tr, key) {
				t.Fatalf("%s is not read per policy", key)
			}
			if err := ts.Treaties[0].Unfinished(); err == nil {
				return
			} else {
				refused = append(refused, err.Error())
			}
		}
		t.Errorf("%s read per policy is refused on every form: %v", key, refused)
	}
	numbers := func(x reflect.Type) (out []string) {
		for i := range x.NumField() {
			if k := x.Field(i).Type; k.Kind() == reflect.Pointer && (k.Elem().Kind() == reflect.Float64 || k.Elem().Kind() == reflect.Int) {
				key, _, _ := strings.Cut(x.Field(i).Tag.Get("yaml"), ",")
				out = append(out, key)
			}
		}
		return out
	}
	for _, key := range numbers(reflect.TypeFor[treatyFile]()) {
		try(key, "    "+key+": {from_inforce: src}\n")
	}
	if seen < 8 {
		t.Errorf("%d numbers tried", seen)
	}
}

// The YRT retention and NAR keys: retention_basis on an excess of retention
// (constant for YRT only), nar_basis death_benefit_less_reserve, and
// applies_to_retained on YRT only.
func TestYRTRetentionKeys(t *testing.T) {
	const y = "treaties:\n  - name: y\n    form: yrt\n    rates: {table: yrt.csv, scalar: 1}\n"
	tr := mustLoad(t, y+"    excess_of_retention: 50000\n    retention_basis: constant\n    nar_basis: death_benefit_less_reserve\n    applies_to_retained: true\n").Treaties[0]
	if tr.RetentionBasis != RetentionConstant || tr.NARBasis != NARLessReserve || !tr.AppliesToRetained {
		t.Errorf("treaty %+v", tr)
	}
	if pt, err := tr.For(assumptions.Policy{}, 80000, true, ""); err != nil || pt.Share != 1 {
		t.Errorf("constant retention: share %v (%v), want 1 (of the NAR above the retention)", pt.Share, err)
	}
	if tr := mustLoad(t, y+"    excess_of_retention: 50000\n").Treaties[0]; tr.RetentionBasis != RetentionProportional || tr.AppliesToRetained {
		t.Errorf("defaults: %+v", tr)
	}
	wantErr(t, y+"    quota_share: 0.5\n    retention_basis: constant\n", "retention_basis needs excess_of_retention or layer_limit")
	wantErr(t, y+"    excess_of_retention: 50000\n    retention_basis: level\n", "proportional or constant")
	wantErr(t, "treaties:\n  - name: c\n    form: coinsurance\n    excess_of_retention: 50000\n    retention_basis: constant\n    allowance_pct_of_premium_by_policy_year: []\n",
		"constant is for yrt")
	wantErr(t, "treaties:\n  - name: c\n    form: coinsurance\n    quota_share: 0.5\n    applies_to_retained: true\n    allowance_pct_of_premium_by_policy_year: []\n",
		"coinsurance does not take applies_to_retained")
}

// The retention basis defaults: a YRT excess of retention with
// no retention_basis is constant when it applies to the retained NAR beside
// coinsurance or modco (set when the file loads) or on a policy whose face
// varies (For); an explicit proportional stays, with a warning; a level
// face and no coinsurance keep proportional.
func TestRetentionDefaults(t *testing.T) {
	const coins = "treaties:\n  - {name: c, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: []}\n"
	const y = "  - name: y\n    form: yrt\n    rates: {table: yrt.csv, scalar: 1}\n    excess_of_retention: 200000\n"
	ts := mustLoad(t, coins+y+"    applies_to_retained: true\n")
	if tr := ts.Treaties[1]; tr.RetentionBasis != RetentionConstant || tr.RetentionBasisSet || len(ts.Warnings) != 0 {
		t.Errorf("beside coinsurance on the retained NAR: %v (given %v), warnings %q", tr.RetentionBasis, tr.RetentionBasisSet, ts.Warnings)
	}
	ts = mustLoad(t, coins+y+"    applies_to_retained: true\n    retention_basis: proportional\n")
	if tr := ts.Treaties[1]; tr.RetentionBasis != RetentionProportional || len(ts.Warnings) != 1 ||
		!strings.Contains(ts.Warnings[0], "treaty y: retention_basis proportional with applies_to_retained beside coinsurance") {
		t.Errorf("proportional given: %v, warnings %q", tr.RetentionBasis, ts.Warnings)
	}
	if len(ts.FaceWarnings()) != 1 || !strings.Contains(ts.FaceWarnings()[0], "treaty y: retention_basis proportional on a line whose death benefit can differ from the face holds the retention as a share of the face at the projection start, fixed: constant, the default here, follows the death benefit") {
		t.Errorf("face warnings %q", ts.FaceWarnings())
	}
	for _, body := range []string{coins + y, "treaties:\n" + y + "    applies_to_retained: true\n"} {
		ts := mustLoad(t, body)
		tr := ts.Treaties[len(ts.Treaties)-1]
		if tr.RetentionBasis != RetentionProportional || len(ts.Warnings) != 0 || len(ts.FaceWarnings()) != 0 {
			t.Errorf("%s: %v, warnings %q %q", body, tr.RetentionBasis, ts.Warnings, ts.FaceWarnings())
		}
		// A face that varies: constant, of the NAR above the retention.
		if pt, err := tr.For(assumptions.Policy{}, 250000, false, ""); err != nil || pt.RetentionBasis != RetentionConstant || pt.Share != 1 {
			t.Errorf("a face that varies: %v, share %v (%v)", pt.RetentionBasis, pt.Share, err)
		}
		if pt, err := tr.For(assumptions.Policy{}, 250000, true, ""); err != nil || pt.RetentionBasis != RetentionProportional || pt.Share != 0.2 {
			t.Errorf("a level face: %v, share %v (%v)", pt.RetentionBasis, pt.Share, err)
		}
	}
	// Given proportional, a face that varies keeps the share of the face at the start.
	tr := mustLoad(t, "treaties:\n"+y+"    retention_basis: proportional\n").Treaties[0]
	if pt, _ := tr.For(assumptions.Policy{}, 250000, false, ""); pt.RetentionBasis != RetentionProportional || pt.Share != 0.2 {
		t.Errorf("proportional given on a face that varies: %v, share %v", pt.RetentionBasis, pt.Share)
	}
}

// A sex-distinct YRT rate table (age,male,female) loads, and each sex reads
// its column by attained age.
func TestYRTSexDistinctTable(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mf.csv"), []byte("sex,attained_age,rate\nM,40,1.0\nM,41,1.2\nM,42,1.4\nF,40,0.5\nF,41,0.6\nF,42,0.7\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dir, "reinsurance.yaml")
	if err := os.WriteFile(p, []byte("treaties:\n  - name: y\n    form: yrt\n    quota_share: 0.5\n    rates: {table: mf.csv, scalar: 2}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts, err := Load(p)
	if err != nil {
		t.Fatal(err)
	}
	rate := func(sex assumptions.Sex, issueAge, policyYear int) (float64, error) {
		pt, err := ts.Treaties[0].For(assumptions.Policy{Sex: sex, IssueAge: issueAge}, 1000, true, "")
		if err != nil {
			return 0, err
		}
		return pt.Rates.Rate(issueAge, policyYear)
	}
	if m, err := rate(assumptions.Male, 40, 2); err != nil || m != 2*1.2 {
		t.Errorf("male, attained age 41: %v (%v)", m, err)
	}
	if f, err := rate(assumptions.Female, 40, 3); err != nil || f != 2*0.7 {
		t.Errorf("female, attained age 42: %v (%v)", f, err)
	}
	if f, err := rate(assumptions.Female, 40, 4); err != nil || f != 2*0.7 { // past the table: its last rate
		t.Errorf("female, attained age 43: %v (%v)", f, err)
	}
	if _, err := rate(assumptions.Male, 39, 1); err == nil || !strings.Contains(err.Error(), "issue age 39") {
		t.Errorf("below the table: %v", err)
	}
}

// A sex,smoker keyed YRT rate table gives each policy the rates the rules
// form (a file per cell, picked by sex and smoker rules) gives; a policy
// with no block is an error when the treaty is resolved for it.
func TestYRTKeyedTableMatchesRules(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cells := map[string]string{
		"M,NS": "40,1.0,1.5,2.0\n41,1.1,1.6,2.1\n", "M,S": "40,2.0,2.5,3.0\n41,2.1,2.6,3.1\n",
		"F,NS": "40,0.5,0.7,0.9\n41,0.6,0.8,1.0\n", "F,S": "40,1.5,1.7,1.9\n41,1.6,1.8,2.0\n",
	}
	const rule = "# actuarigo table: 1\n# past last column: continue_by_attained_age\n"
	var keyed strings.Builder
	keyed.WriteString(rule + "sex,smoker,issue_age,policy_year,rate\n")
	for _, k := range []string{"M,NS", "M,S", "F,NS", "F,S"} {
		var single strings.Builder
		single.WriteString(rule + "issue_age,policy_year,rate\n")
		for _, l := range strings.Split(strings.TrimSpace(cells[k]), "\n") {
			age, values, _ := strings.Cut(l, ",")
			for year, rate := range strings.Split(values, ",") {
				row := age + "," + strconv.Itoa(year+1) + "," + rate + "\n"
				single.WriteString(row)
				keyed.WriteString(k + "," + row)
			}
		}
		write(strings.ReplaceAll(k, ",", "_")+".csv", single.String())
	}
	write("keyed.csv", keyed.String())
	write("keyed.yaml", "treaties:\n  - name: y\n    form: yrt\n    quota_share: 0.5\n    rates: {table: keyed.csv, scalar: 2}\n")
	write("rules.yaml", "treaties:\n  - name: y\n    form: yrt\n    quota_share: 0.5\n    rates:\n"+
		"      - {sex: male, smoker: nonsmoker, value: {table: M_NS.csv, scalar: 2}}\n"+
		"      - {sex: male, smoker: smoker, value: {table: M_S.csv, scalar: 2}}\n"+
		"      - {sex: female, smoker: nonsmoker, value: {table: F_NS.csv, scalar: 2}}\n"+
		"      - {sex: female, smoker: smoker, value: {table: F_S.csv, scalar: 2}}\n")
	one, err := Load(filepath.Join(dir, "keyed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := Load(filepath.Join(dir, "rules.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
		for _, sm := range []assumptions.SmokerStatus{assumptions.Smoker, assumptions.Nonsmoker} {
			for _, age := range []int{40, 41} {
				p := assumptions.Policy{Sex: sex, Smoker: sm, IssueAge: age}
				a, err := one.Treaties[0].For(p, 1000, true, "")
				if err != nil {
					t.Fatal(err)
				}
				b, err := rules.Treaties[0].For(p, 1000, true, "")
				if err != nil {
					t.Fatal(err)
				}
				for y := 1; y <= 5; y++ {
					ra, errA := a.Rates.Rate(age, y)
					rb, errB := b.Rates.Rate(age, y)
					if errA != nil || errB != nil || ra != rb {
						t.Fatalf("%v age %d year %d: keyed %v (%v), rules %v (%v)", p, age, y, ra, errA, rb, errB)
					}
				}
			}
		}
	}
	if _, err := one.Treaties[0].For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 40}, 1000, true, ""); err == nil ||
		!strings.Contains(err.Error(), "treaties[0] (y).rates.table (") || !strings.Contains(err.Error(), "keyed.csv) has no rates for male, no smoker status") {
		t.Fatalf("a policy with no smoker status on a smoker-keyed table: %v", err)
	}
}

// A treaty cedes a share of a layer: quota_share with excess_of_retention
// and/or layer_limit is the share of that band (1 when not given), and the
// proportional share of a policy is it × (min(face, limit) − retention) ÷
// face.
func TestLayerKeys(t *testing.T) {
	const y = "treaties:\n  - name: y\n    form: yrt\n    rates: {table: yrt.csv, scalar: 1}\n"
	cases := []struct {
		keys        string
		face, share float64
		lower       float64
		upper       float64
		layerShare  float64
	}{
		{"    excess_of_retention: 1000000\n    quota_share: 0.3\n", 2e6, 0.15, 1e6, -1, 0.3},
		{"    layer_limit: 1000000\n    quota_share: 0.4\n", 4e6, 0.1, 0, 1e6, 0.4},
		{"    layer_limit: 1000000\n", 4e6, 0.25, 0, 1e6, 1},
		{"    excess_of_retention: 1000000\n    layer_limit: 3000000\n    quota_share: 0.5\n", 4e6, 0.25, 1e6, 3e6, 0.5},
		{"    excess_of_retention: 1000000\n    layer_limit: 3000000\n", 5e5, 0, 1e6, 3e6, 1},
		{"    quota_share: 0.4\n", 4e6, 0.4, 0, -1, 0.4},
	}
	for _, c := range cases {
		tr := mustLoad(t, y+c.keys).Treaties[0]
		pt, err := tr.For(assumptions.Policy{}, c.face, true, "")
		if err != nil {
			t.Fatal(err)
		}
		l := pt.Layer()
		upper := c.upper
		if upper < 0 {
			upper = l.Upper // no limit: +Inf
			if upper < 1e300 {
				t.Errorf("%q: upper edge %v, want none", c.keys, l.Upper)
			}
		}
		if pt.Share != c.share || l.Lower != c.lower || l.Upper != upper || l.Share != c.layerShare {
			t.Errorf("%q, face %v: share %v layer %+v, want share %v, layer from %v to %v at %v", c.keys, c.face, pt.Share, l, c.share, c.lower, upper, c.layerShare)
		}
	}
	// A YRT layer limit alone, on a death benefit that is not level, holds
	// the layer constant on the NAR; beside coinsurance on the retained
	// share too (Load).
	tr := mustLoad(t, y+"    layer_limit: 1000000\n").Treaties[0]
	if pt, _ := tr.For(assumptions.Policy{}, 2e6, false, ""); pt.RetentionBasis != RetentionConstant || pt.Share != 1 {
		t.Errorf("not level: %+v", pt)
	}
	ts := mustLoad(t, "treaties:\n  - {name: c, form: coinsurance, quota_share: 0.5, allowance_pct_of_premium_by_policy_year: []}\n"+
		"  - {name: y, form: yrt, layer_limit: 1000000, applies_to_retained: true, rates: {table: yrt.csv, scalar: 1}}\n")
	if b := ts.Treaties[1].RetentionBasis; b != RetentionConstant {
		t.Errorf("retained beside coinsurance: %s, want constant", b)
	}
	if tr := mustLoad(t, y+"    layer_limit: 1000000\n    retention_basis: proportional\n").Treaties[0]; !tr.RetentionBasisSet {
		t.Error("retention_basis with layer_limit alone not taken")
	}
	wantErr(t, y+"    excess_of_retention: 2000000\n    layer_limit: 1000000\n", "layer_limit (1000000) must be greater than excess_of_retention (2000000)")
}

// CoversIssued: by issue date against a dated effective (ACT-175), the
// same at every valuation date; by the valuation date's convention with no
// date or effective: valuation_date; every policy for applies_to all.
func TestCoversIssued(t *testing.T) {
	d := func(s string) time.Time { v, _ := yamlx.ParseDate(s); return v }
	start := &Effective{Date: d("2026-03-15")}
	for _, tc := range []struct {
		eff      *Effective
		scope    Scope
		issued   string
		newIssue bool
		want     bool
	}{
		{start, ScopeInforceOnly, "2026-03-08", false, true},
		{start, ScopeInforceOnly, "2026-03-08", true, true}, // a new issue in force at inception
		{start, ScopeInforceOnly, "2026-03-15", false, false},
		{start, ScopeInforceOnly, "2026-03-25", false, false}, // an in-force record issued after
		{start, ScopeNewBusinessOnly, "2026-03-08", true, false},
		{start, ScopeNewBusinessOnly, "2026-03-15", true, true},
		{start, ScopeNewBusinessOnly, "2026-03-25", false, true},
		{start, ScopeAll, "2026-03-25", false, true},
		{nil, ScopeInforceOnly, "2026-03-25", false, true},
		{nil, ScopeNewBusinessOnly, "2026-03-25", false, false},
		{&Effective{ValuationDate: true}, ScopeNewBusinessOnly, "2020-01-01", true, true},
	} {
		tr := &Treaty{Name: "c", Effective: tc.eff, AppliesTo: tc.scope}
		if got := tr.CoversIssued(d(tc.issued), tc.newIssue); got != tc.want {
			t.Errorf("%v %s issued %s (new issue %v): %v, want %v", tc.eff, tc.scope, tc.issued, tc.newIssue, got, tc.want)
		}
	}
	if !(&Treaty{Effective: start}).InForceAtInception(d("2026-03-08")) || (&Treaty{Effective: start}).InForceAtInception(d("2026-03-15")) ||
		(&Treaty{Effective: &Effective{ValuationDate: true}}).InForceAtInception(d("2020-01-01")) {
		t.Error("InForceAtInception")
	}
}
