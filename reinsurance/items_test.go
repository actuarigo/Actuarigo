package reinsurance

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// treatiesWith is the preneed treaty fixture with each old text replaced by
// its new one, written beside its rate table and extra files, loaded.
func treatiesWith(t *testing.T, repl []string, extra map[string]string) *Treaties {
	t.Helper()
	ts, err := loadTreatiesWith(t, repl, extra)
	if err != nil {
		t.Fatal(err)
	}
	return ts
}

func loadTreatiesWith(t *testing.T, repl []string, extra map[string]string) (*Treaties, error) {
	t.Helper()
	raw, err := os.ReadFile("../testdata/reinsurance_preneed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for i := 0; i+1 < len(repl); i += 2 {
		if !strings.Contains(text, repl[i]) {
			t.Fatalf("the fixture has no %q", repl[i])
		}
		text = strings.Replace(text, repl[i], repl[i+1], 1)
	}
	dir := t.TempDir()
	rates, err := os.ReadFile("../testdata/yrt_rates_made_up.csv")
	if err != nil {
		t.Fatal(err)
	}
	extra["yrt_rates_made_up.csv"] = string(rates)
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "treaties.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path)
}

// A treaty's numbers per policy (UI03 items): the retention from the
// in-force file, the recapture year from a table, the treaty fee by rules,
// the YRT rate one number per policy: each policy's treaty is the treaty
// the same numbers give flat.
func TestTreatyNumbersPerPolicy(t *testing.T) {
	const xs, fee, recap = "    excess_of_retention: 600\n", "    per_policy_annual: 1.00\n", "    recapture_after_policy_year: 10\n"
	flat := treatiesWith(t, []string{xs, "    excess_of_retention: 500\n", recap, "    recapture_after_policy_year: 8\n"}, map[string]string{})
	read := treatiesWith(t, []string{
		xs, "    excess_of_retention: {from_inforce: retention}\n",
		fee, "    per_policy_annual: [{sex: female, value: 1.00}, {value: 2.00}]\n",
		recap, "    recapture_after_policy_year: {from_table: recapture.csv}\n",
	}, map[string]string{"recapture.csv": "plan_code,value\nMP5,8\nMP10,12\n"})
	yrt := read.Treaty("yrt_xs_600")
	if yrt.PerPolicy == nil || read.Treaty("coins_mp5_50").PerPolicy != nil {
		t.Fatalf("per policy: yrt %v, coinsurance %v", yrt.PerPolicy != nil, read.Treaty("coins_mp5_50").PerPolicy != nil)
	}
	if fs := yrt.Fields(); !strings.Contains(strings.Join(fs, ","), "retention") {
		t.Errorf("the treaty's fields %v leave out retention", fs)
	}
	p := assumptions.Policy{Sex: assumptions.Female, IssueAge: 50, PlanCode: "MP5", Attrs: map[string]string{"retention": "500"}}
	want, err := flat.For(p, 1000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	got, err := read.For(p, 1000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		w, g := want[i], got[i]
		if g.Lower() != w.Lower() || g.Share != w.Share || g.RecaptureAfterPolicyYear != w.RecaptureAfterPolicyYear || g.PerPolicyAnnual != w.PerPolicyAnnual || g.File != read.SourceFile {
			t.Errorf("%s: lower %v share %v recapture %d fee %v, want %v %v %d %v", w.Name, g.Lower(), g.Share, g.RecaptureAfterPolicyYear, g.PerPolicyAnnual, w.Lower(), w.Share, w.RecaptureAfterPolicyYear, w.PerPolicyAnnual)
		}
	}
	male, err := read.For(assumptions.Policy{Sex: assumptions.Male, IssueAge: 50, PlanCode: "MP10", Attrs: map[string]string{"retention": "700"}}, 1000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if m := male[1]; m.Lower() != 700 || m.RecaptureAfterPolicyYear != 12 || m.PerPolicyAnnual != 2 {
		t.Errorf("male, MP10: lower %v recapture %d fee %v", m.Lower(), m.RecaptureAfterPolicyYear, m.PerPolicyAnnual)
	}
	if _, err := read.For(assumptions.Policy{Sex: assumptions.Male, PlanCode: "MP10", Attrs: map[string]string{"retention": "-1"}}, 1000, true, ""); err == nil || !strings.Contains(err.Error(), "excess_of_retention") {
		t.Errorf("a retention of -1: %v", err)
	}
}

// The YRT rates as one rate per 1,000 in place of the table (Value), and
// read per policy from the in-force file.
func TestYRTFlatRate(t *testing.T) {
	const rates = "    rates:\n      table: yrt_rates_made_up.csv   # made-up rates per 1,000 of net amount at risk\n      scalar: 1.00\n"
	ts := treatiesWith(t, []string{rates, "    rates: 1.5\n"}, map[string]string{})
	p := assumptions.Policy{Sex: assumptions.Male, IssueAge: 50, PlanCode: "MP5"}
	pts, err := ts.For(p, 1000, true, "")
	if err != nil {
		t.Fatal(err)
	}
	if r, err := pts[1].Rates.Rate(50, 3); err != nil || r != 1.5 {
		t.Errorf("flat rate %v %v, want 1.5", r, err)
	}
	ts = treatiesWith(t, []string{rates, "    rates: {from_inforce: yrt_rate}\n"}, map[string]string{})
	p.Attrs = map[string]string{"yrt_rate": "2.25"}
	if pts, err = ts.For(p, 1000, true, ""); err != nil {
		t.Fatal(err)
	}
	if r, err := pts[1].Rates.Rate(50, 3); err != nil || r != 2.25 {
		t.Errorf("in-force rate %v %v, want 2.25", r, err)
	}
}

// A rule with no value in a treaty's number is that number's blank for
// the policies it matches (owner, 2026-12-13): a layer limit left blank
// for men is no upper edge, a recapture year left blank is no recapture;
// never "no rule matches". A rule giving a number is that number: a
// recapture year of 0 is refused as when typed, never read as left out.
func TestTreatyBlankRule(t *testing.T) {
	const xs, recap = "    excess_of_retention: 600\n", "    recapture_after_policy_year: 10\n"
	female := assumptions.Policy{Sex: assumptions.Female, IssueAge: 50, PlanCode: "MP5"}
	male := assumptions.Policy{Sex: assumptions.Male, IssueAge: 50, PlanCode: "MP5"}
	ts := treatiesWith(t, []string{xs, xs + "    layer_limit: [{sex: female, value: 5000}, {}]\n", recap, "    recapture_after_policy_year: [{sex: female, value: 5}, {value: null}]\n"}, map[string]string{})
	for _, c := range []struct {
		p            assumptions.Policy
		upper        float64
		recaptureAft int
	}{{female, 5000, 5}, {male, math.Inf(1), 0}} {
		got, err := ts.For(c.p, 1000, true, "")
		if err != nil {
			t.Fatalf("%v: %v", c.p.Sex, err)
		}
		yrt := got[1]
		if yrt.Upper() != c.upper || yrt.RecaptureAfterPolicyYear != c.recaptureAft || yrt.Lower() != 600 {
			t.Errorf("%v: band %v–%v recapture %d, want 600–%v recapture %d", c.p.Sex, yrt.Lower(), yrt.Upper(), yrt.RecaptureAfterPolicyYear, c.upper, c.recaptureAft)
		}
	}
	if _, err := loadTreatiesWith(t, []string{recap, "    recapture_after_policy_year: [{sex: female, value: 0}, {value: 4}]\n"}, map[string]string{}); err == nil || !strings.Contains(err.Error(), "recapture_after_policy_year = 0 must be at least 1") || !strings.Contains(err.Error(), "(rule 1)") {
		t.Errorf("a recapture rule of 0: %v, want refused at load, naming the rule", err)
	}
	// A layered treaty's share by a rule with no value is the share left
	// out: all of the layer (decision 3), and the band ladder's largest
	// share counts it.
	share := treatiesWith(t, []string{xs, xs + "    quota_share: [{sex: female, value: 0.5}, {}]\n"}, map[string]string{})
	for _, c := range []struct {
		p    assumptions.Policy
		want float64
	}{{female, 0.5}, {male, 1}} {
		got, err := share.For(c.p, 1000, true, "")
		if err != nil || got[1].LayerShare != c.want {
			t.Errorf("%v: share %v %v, want %v", c.p.Sex, got, err, c.want)
		}
	}
	if m := share.Treaty("yrt_xs_600").MaxShare(); m != 1 {
		t.Errorf("the largest share %v, want 1", m)
	}
}

// How a treaty's number by rules goes with another input stops only a policy
// it stands for, never the load or a save: the other may be the next thing
// typed (ACT-425). A number wrong on its own is refused at load.
func TestTreatyRuleBesideAnotherInput(t *testing.T) {
	const layer = "    layer_limit: [{sex: female, value: 500}, {value: 5000}]\n"
	const name = "  - name: yrt_xs_600\n"
	head := "  - name: band\n    form: coinsurance\n    quota_share: 0.2\n    allowance_pct_of_premium_by_policy_year: []\n"
	female, male := assumptions.Policy{Sex: assumptions.Female}, assumptions.Policy{Sex: assumptions.Male}
	for _, c := range []struct{ name, keys, want string }{
		{"a layer limit below the retention", "    excess_of_retention: 1000\n" + layer, "layer_limit (500) must be greater than excess_of_retention (1000)"},
		{"a ceding commission with no date yet", "    initial_ceding_commission: [{sex: female, value: 40}, {}]\n", "needs effective (the date it is paid)"},
	} {
		ts, err := loadTreatiesWith(t, []string{name, head + c.keys + name}, map[string]string{})
		if err != nil {
			t.Errorf("%s: %v, want loaded", c.name, err)
			continue
		}
		if _, err := ts.For(female, 1000, true, ""); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: female: %v, want %q", c.name, err, c.want)
		}
		if _, err := ts.For(male, 1000, true, ""); err != nil {
			t.Errorf("%s: male: %v", c.name, err)
		}
	}
	_, err := loadTreatiesWith(t, []string{name, head + "    layer_limit: [{sex: female, value: 0}, {value: 5000}]\n" + name}, map[string]string{})
	if err == nil || !strings.Contains(err.Error(), "layer_limit (0) must be greater than excess_of_retention (0): it is the top of the layer (rule 1)") {
		t.Errorf("a layer limit of 0: %v, want refused at load, naming the rule", err)
	}
}
