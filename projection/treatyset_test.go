package projection

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios"
)

// treatySet loads a treaty file of YRT treaties (each "name: keys"), every
// one on the test YRT table.
func treatySet(t *testing.T, treaties ...string) *reinsurance.Treaties {
	t.Helper()
	body := "treaties:\n"
	for _, tr := range treaties {
		name, keys, _ := strings.Cut(tr, ":")
		if keys != "" {
			keys = ", " + strings.TrimSpace(keys)
		}
		body += "  - {name: " + name + ", form: yrt" + keys + ", rates: {table: " + yrtTablePath(t) + ", scalar: 1}}\n"
	}
	ts, err := reinsurance.Load(writeTreaties(t, body))
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

// The nar_basis rules on a line's YRT treaties (SPEC_R2a): on a traditional
// product nar_basis defaults to death_benefit and the account value basis is
// refused; on an account value product it must be given, any of the other
// three bases accepted; one basis per line, the default counting as
// death_benefit.
func TestTreatySetNARBasis(t *testing.T) {
	ts := treatySet(t, "excess: excess_of_retention: 1000000")
	if y := ts.Treaties[0]; y.NARBasis != reinsurance.NARDeathBenefit || y.NARBasisSet {
		t.Errorf("no nar_basis: %s (set %v), want the default death_benefit", y.NARBasis, y.NARBasisSet)
	}
	for _, p := range []string{ProductWholeLife, ProductTerm, ProductPreneed, ProductEndowment} {
		if err := CheckTreatySet("wl_base", p, ts); err != nil {
			t.Errorf("%s, no nar_basis: %v", p, err)
		}
	}
	const wlAV = `Line "wl_base", treaty excess: nar_basis is death_benefit_less_account_value, but whole life has no account value. Use death_benefit, or leave nar_basis out.`
	if err := CheckTreatySet("wl_base", ProductWholeLife, treatySet(t, "excess: excess_of_retention: 1000000, nar_basis: death_benefit_less_account_value")); err == nil || err.Error() != wlAV {
		t.Errorf("whole life, less the account value: %v, want %q", err, wlAV)
	}
	for _, b := range []reinsurance.NARBasis{reinsurance.NARDeathBenefit, reinsurance.NARLessCashValue, reinsurance.NARLessReserve} {
		for _, p := range []string{ProductWholeLife, ProductUL, ProductIUL, ProductISWL} {
			if err := CheckTreatySet("x", p, treatySet(t, "a: quota_share: 0.5, nar_basis: "+string(b))); err != nil {
				t.Errorf("%s, %s: %v", p, b, err)
			}
		}
	}
	for p, article := range map[string]string{ProductUL: "a UL", ProductIUL: "an IUL", ProductISWL: "an ISWL"} {
		if err := CheckTreatySet("x", p, treatySet(t, "a: quota_share: 0.5, nar_basis: death_benefit_less_account_value")); err != nil {
			t.Errorf("%s, less the account value: %v", p, err)
		}
		err := CheckTreatySet("x", p, ts)
		if want := `Line "x", treaty excess: set nar_basis. On ` + article + ` product the net amount`; err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s, no nar_basis: %v, want %q…", p, err, want)
		}
	}
	// Products that take no YRT are CheckTreaties': nothing is said here.
	for _, p := range []string{ProductFDA, ProductFIA} {
		if err := CheckTreatySet("x", p, ts); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	// A payout annuity's face layer now has its own refusal, but its
	// unsupported quota-share YRT is still left to CheckTreaties.
	if err := CheckTreatySet("x", ProductSPIA, ts); err == nil || !strings.Contains(err.Error(), "A payout annuity has no face amount") {
		t.Errorf("payout annuity face layer: %v", err)
	}
	if err := CheckTreatySet("x", ProductSPIA, treatySet(t, "quota: quota_share: 0.5")); err != nil {
		t.Errorf("payout annuity quota YRT: %v", err)
	}
	// One basis per line: the default and an explicit death_benefit are
	// one basis; any two others are refused, each treaty named.
	if err := CheckTreatySet("wl", ProductWholeLife, treatySet(t, "a: quota_share: 0.5", "b: quota_share: 0.5, nar_basis: death_benefit")); err != nil {
		t.Errorf("default and death_benefit: %v", err)
	}
	const mixedWL = `Line "wl": the YRT treaties measure the net amount at risk differently — a uses death_benefit, b uses death_benefit_less_cash_value. Use the same nar_basis on every YRT treaty on the line.`
	if err := CheckTreatySet("wl", ProductWholeLife, treatySet(t, "a: quota_share: 0.5", "b: excess_of_retention: 500000, nar_basis: death_benefit_less_cash_value")); err == nil || err.Error() != mixedWL {
		t.Errorf("whole life, two bases in separate layers: %v, want %q", err, mixedWL)
	}
	const mixedUL = `Line "ul_pool": the YRT treaties measure the net amount at risk differently — pool_a uses death_benefit_less_account_value, pool_b uses death_benefit. Use the same nar_basis on every YRT treaty on the line.`
	if err := CheckTreatySet("ul_pool", ProductUL, treatySet(t, "pool_a: excess_of_retention: 50000, quota_share: 0.5, nar_basis: death_benefit_less_account_value",
		"pool_b: excess_of_retention: 50000, quota_share: 0.5, nar_basis: death_benefit")); err == nil || err.Error() != mixedUL {
		t.Errorf("UL, A6b: %v, want %q", err, mixedUL)
	}
}

// A YRT treaty beside coinsurance or modco must apply to the retained net
// amount at risk (F2), whatever the shares add up to; the message names the
// proportional treaties with their shares as written.
func TestTreatySetRetainedBesideProportional(t *testing.T) {
	q := func(name string) *reinsurance.Treaty { return namedQuotaYRT(t, name, 0.3) }
	ts := func(tr ...*reinsurance.Treaty) *reinsurance.Treaties { return &reinsurance.Treaties{Treaties: tr} }
	r := 600.0
	layered := coinsurance("xs", 0.5)
	layered.ExcessOfRetention, layered.QuotaShareSet = &r, true
	for _, c := range []struct {
		name string
		set  *reinsurance.Treaties
		want string // "" for none
	}{
		{"coinsurance 40% and YRT 30%, 70% in all", ts(coinsurance("coins_40", 0.4), q("yrt_30")),
			`Line "wl": yrt_30 cedes from the whole net amount at risk, but the line also has coinsurance (coins_40, 40%), which already cedes 40% of every dollar. Set applies_to_retained: true on yrt_30 so it cedes from what the company keeps after coinsurance.`},
		{"modco", ts(modco("fw", 0.8, scenarios.RateSource{Rate: 0.04}), q("y")),
			`Line "wl": y cedes from the whole net amount at risk, but the line also has modco (fw, 80%), which already cedes 80% of every dollar. Set applies_to_retained: true on y so it cedes from what the company keeps after modco.`},
		{"coinsurance and modco", ts(coinsurance("c", 0.3), modco("m", 0.2, scenarios.RateSource{Rate: 0.04}), q("y")),
			`Line "wl": y cedes from the whole net amount at risk, but the line also has coinsurance and modco (c, 30%; m, 20%), which already cede 50% of every dollar. Set applies_to_retained: true on y so it cedes from what the company keeps after coinsurance and modco.`},
		{"a layer of coinsurance", ts(layered, q("y")),
			`Line "wl": y cedes from the whole net amount at risk, but the line also has coinsurance (xs, 50% of the face above 600), which already cedes a share of the face in its layer. Set applies_to_retained: true on y so it cedes from what the company keeps after coinsurance.`},
		{"coinsurance and a layer of it", ts(coinsurance("c", 0.3), layered, q("y")),
			`Line "wl": y cedes from the whole net amount at risk, but the line also has coinsurance (c, 30%; xs, 50% of the face above 600), which already cede a share of the policies they cover. Set applies_to_retained: true on y so it cedes from what the company keeps after coinsurance.`},
		{"on the retained NAR", ts(coinsurance("c", 0.4), retainedYRT(q("y"))), ""},
		{"YRT alone", ts(q("a"), namedQuotaYRT(t, "b", 0.5)), ""},
	} {
		err := CheckTreatySet("wl", ProductWholeLife, c.set)
		if (err == nil) != (c.want == "") || err != nil && err.Error() != c.want {
			t.Errorf("%s: %v, want %q", c.name, err, c.want)
		}
	}
	byPlan, err := reinsurance.Load(writeTreaties(t, "treaties:\n  - {name: by_plan, form: coinsurance, quota_share: [{plan: A, value: 0.4}, {value: 0.2}], allowance_pct_of_premium_by_policy_year: []}\n"+
		"  - {name: y, form: yrt, quota_share: 0.3, rates: {table: "+yrtTablePath(t)+", scalar: 1}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := CheckTreatySet("wl", ProductWholeLife, byPlan); err == nil || !strings.Contains(err.Error(), "(by_plan, up to 40%), which already cedes a share of the policies it covers.") {
		t.Errorf("a share by plan: %v", err)
	}
	// A layer of coinsurance whose share is read from the in-force file, or
	// varies by plan, is named as such; one with no quota_share cedes all
	// of its layer.
	for _, c := range []struct{ share, says string }{
		{"quota_share: {from_inforce: deal_share, default: 0.80}", "(lay, a share read from the in-force file of the face above 600), which already cedes a share of the face in its layer."},
		{"quota_share: [{plan: A, value: 0.4}, {value: 0.2}]", "(lay, up to 40% of the face above 600), which already cedes a share of the face in its layer."},
		{"layer_limit: 1000", "(lay, 100% of the face from 600 to 1,000), which already cedes a share of the face in its layer."},
	} {
		layer, err := reinsurance.Load(writeTreaties(t, "treaties:\n  - {name: lay, form: coinsurance, excess_of_retention: 600, "+c.share+", allowance_pct_of_premium_by_policy_year: []}\n"+
			"  - {name: y, form: yrt, quota_share: 0.3, rates: {table: "+yrtTablePath(t)+", scalar: 1}}\n"))
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckTreatySet("wl", ProductWholeLife, layer); err == nil || !strings.Contains(err.Error(), c.says) {
			t.Errorf("a layer, %s: %v, want …%q", c.share, err, c.says)
		}
	}
	// A share read from the in-force file (the approximation of a deal net
	// of YRT).
	fromInforce, err := reinsurance.Load(writeTreaties(t, "treaties:\n  - {name: fw, form: modco, quota_share: {from_inforce: deal_share, default: 0.80}, allowance_pct_of_premium_by_policy_year: [], modco_rate: 0.04}\n"+
		"  - {name: y, form: yrt, excess_of_retention: 500000, rates: {table: "+yrtTablePath(t)+", scalar: 1}}\n"))
	if err != nil {
		t.Fatal(err)
	}
	const inforce = `Line "wl": y cedes from the whole net amount at risk, but the line also has modco (fw, a share read from the in-force file), which already cedes a share of the policies it covers. Set applies_to_retained: true on y so it cedes from what the company keeps after modco.`
	if err := CheckTreatySet("wl", ProductWholeLife, fromInforce); err == nil || err.Error() != inforce {
		t.Errorf("a share from the in-force file: %v, want %q", err, inforce)
	}
}
