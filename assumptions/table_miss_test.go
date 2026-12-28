package assumptions

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// loadTableMiss loads the basis text with misses.csv beside it: a value of
// 0.06 for plan NONE, and no row for any other plan.
func loadTableMiss(t *testing.T, text string, files map[string]string) *Basis {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for name, body := range map[string]string{"misses.csv": "plan_code,value\nNONE,0.06\n", "basis.yaml": text} {
		if _, own := files[name]; own {
			continue
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := loadFixture(t, filepath.Join(dir, "basis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// tableMissForms are the two ways a file reads a number from a table, each
// missing every plan but NONE.
var tableMissForms = []string{"{from_table: misses.csv}", "[{from_table: misses.csv}]"}

// A policy its table has no row for runs a number inside a list item or a
// block as left out, where the blank is not 0 (ACT-359); a policy with a
// row reads it. The numbers a file holds outside lists are in
// TestBlankRuleRunsAsLeftOut (internal/drift).
func TestTableMissIsLeftOut(t *testing.T) {
	fia := renewalFixture(t, "liability_assumptions_fia.yaml")
	riders, err := filepath.Abs("../testdata/riders_preneed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fda, err := filepath.Abs("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	num := func(x *float64) string {
		if x == nil {
			return "left out"
		}
		return fmt.Sprint(*x)
	}
	mva := func(keys string) string {
		if !strings.Contains(fia, "\n  contract:\n") {
			t.Fatal("the fixture has no contract block")
		}
		return strings.Replace(fia, "\n  contract:\n", "\n  contract:\n    market_value_adjustment: {"+keys+"}\n", 1)
	}
	for _, c := range []struct {
		key     string
		text    func(read string) string
		get     func(*Basis, PolicyBasis, Policy) string
		row     string // with a row of 0.06
		leftOut string
	}{
		{"strategies[].renewal.limit", func(read string) string {
			return strings.Replace(fia, "  strategies:\n", "  strategies:\n"+renewalCap+"        limit: "+read+"\n", 1)
		}, func(_ *Basis, b PolicyBasis, _ Policy) string {
			s, _ := b.FixedIndexedAnnuity.Strategy("RENEW")
			return num(s.Renewal.Limit)
		}, "0.06", "left out"},
		{"riders[].commission_pct_of_premium", func(read string) string {
			return "format_version: 2\nextends: " + riders + "\nriders:\n  - {name: R, kind: accidental_death, commission_pct_of_premium: " + read + "}\n"
		}, func(b *Basis, _ PolicyBasis, p Policy) string {
			r, err := b.Riders[0].For(p)
			if err != nil {
				return err.Error()
			}
			return num(r.Commission)
		}, "0.06", "left out"},
		{"riders[].expense_pct_of_premium", func(read string) string {
			return "format_version: 2\nextends: " + riders + "\nriders:\n  - {name: R, kind: accidental_death, expense_pct_of_premium: " + read + "}\n"
		}, func(b *Basis, _ PolicyBasis, p Policy) string {
			r, err := b.Riders[0].For(p)
			if err != nil {
				return err.Error()
			}
			return num(r.Expense)
		}, "0.06", "left out"},
		{"riders[].claim_rate.scalar", func(read string) string {
			return "format_version: 2\nextends: " + riders + "\nriders:\n  - {name: R, kind: accidental_death, claim_rate: {table: " + filepath.Join(filepath.Dir(riders), "riders/adb_q.csv") + ", scalar: " + read + "}}\n"
		}, func(b *Basis, _ PolicyBasis, p Policy) string {
			r, err := b.Riders[0].For(p)
			if err != nil {
				return err.Error()
			}
			return fmt.Sprint(r.ClaimRate.Scalar)
		}, "0.06", "1"},
		{"market_value_adjustment.cap", func(read string) string {
			return mva("market_rate: {tenor: 5y}, cap: " + read)
		}, func(_ *Basis, b PolicyBasis, _ Policy) string { return num(b.FixedIndexedAnnuity.MVA.Cap) }, "0.06", "left out"},
		{"market_value_adjustment.floor", func(read string) string {
			return mva("market_rate: {tenor: 5y}, floor: " + read)
		}, func(_ *Basis, b PolicyBasis, _ Policy) string { return num(b.FixedIndexedAnnuity.MVA.Floor) }, "0.06", "left out"},
		{"market_value_adjustment.market_rate.rate", func(read string) string {
			return mva("market_rate: {rate: " + read + "}")
		}, func(_ *Basis, b PolicyBasis, _ Policy) string {
			if b.FixedIndexedAnnuity.MVA == nil {
				return "no adjustment"
			}
			return fmt.Sprint(b.FixedIndexedAnnuity.MVA.Market.Rate)
		}, "0.06", "no adjustment"},
		{"lapse.dynamic.cap", func(read string) string {
			return "format_version: 2\nextends: " + fda + "\nlapse:\n  dynamic: {market_rate: {rate: 0.05}, sensitivity: 2, cap: " + read + "}\n"
		}, func(_ *Basis, b PolicyBasis, _ Policy) string {
			if b.Lapse.Dynamic.Cap == math.MaxFloat64 {
				return "no cap"
			}
			return fmt.Sprint(b.Lapse.Dynamic.Cap)
		}, "0.06", "no cap"},
		{"market_value_adjustment.reference_rate", func(read string) string {
			return mva("market_rate: {tenor: 5y}, reference_rate: " + read)
		}, func(_ *Basis, b PolicyBasis, _ Policy) string { return num(b.FixedIndexedAnnuity.MVA.ReferenceRate) }, "0.06", "0.01"},
	} {
		for _, read := range append([]string{"~"}, tableMissForms...) {
			t.Run(c.key+" "+read, func(t *testing.T) {
				b := loadTableMiss(t, c.text(read), nil)
				for plan, want := range map[string]string{"NONE": c.row, "OTHER": c.leftOut} {
					if read == "~" {
						want = c.leftOut
					}
					p := Policy{Sex: Male, IssueAge: 60, PlanCode: plan}
					pb, err := b.For(p)
					if err != nil {
						t.Errorf("plan %s: %v", plan, err)
					} else if got := c.get(b, pb, p); got != want {
						t.Errorf("plan %s: %s, want %s", plan, got, want)
					}
				}
			})
		}
	}
}

// A PUA scale by policy with no row for a policy is the dividend scale for
// it, as the table left out (ACT-359), by policy year and by attained age.
func TestPUAScaleTableMissIsScale(t *testing.T) {
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	for by, csv := range map[string]string{
		"issue_age_duration": "plan_code,issue_age,policy_year,rate\nNONE,40,1,9\n",
		"attained_age":       "plan_code,attained_age,rate\nNONE,40,9\n",
	} {
		t.Run(by, func(t *testing.T) {
			b := loadTableMiss(t, "format_version: 2\nextends: "+filepath.Join(td, "liability_assumptions_wl_par.yaml")+
				"\ndividends:\n  pua_scale_by: "+by+"\n  pua_scale: {table: pua.csv}\n", map[string]string{"pua.csv": csv})
			for plan, own := range map[string]bool{"NONE": true, "OTHER": false} {
				pb, err := b.For(Policy{Sex: Male, IssueAge: 40, PlanCode: plan})
				if err != nil {
					t.Fatal(err)
				}
				d := pb.Dividends
				if isScale := d.PUAScaleByAge == nil && d.PUAScale == d.Scale; isScale == own {
					t.Errorf("plan %s: runs on the dividend scale %v, want %v", plan, isScale, !own)
				}
			}
		})
	}
}

// The ages the rating grades off over, from tables with no row for a
// policy: its full rating, as both left out; it stopped the run. A row for
// one age only is refused, as one age blank is.
func TestGradeOffTableMissIsFullRating(t *testing.T) {
	fda, err := filepath.Abs("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	load := func(start, end string) *Basis {
		return loadTableMiss(t, "format_version: 2\nextends: "+fda+"\nmortality:\n  rated_age_grade_off: {start_age: "+start+", end_age: "+end+"}\n",
			map[string]string{"start.csv": "plan_code,value\nNONE,60\n", "end.csv": "plan_code,value\nNONE,85\n"})
	}
	b := load("{from_table: start.csv}", "[{from_table: end.csv}]")
	if g, err := b.MortalityRatedAgeGradeOff.For(Policy{PlanCode: "NONE"}); err != nil || g == nil || g.StartAge != 60 || g.EndAge != 85 {
		t.Errorf("with a row: %+v %v", g, err)
	}
	if g, err := b.MortalityRatedAgeGradeOff.For(Policy{PlanCode: "OTHER"}); err != nil || g != nil {
		t.Errorf("no row: %+v %v, want the full rating", g, err)
	}
	if _, err := load("{from_table: start.csv}", "85").MortalityRatedAgeGradeOff.For(Policy{PlanCode: "OTHER"}); err == nil || !strings.Contains(err.Error(), "one is blank for this policy") {
		t.Errorf("no row for the start age alone: %v", err)
	}
}

// A policy the loan rate gives none, by a rule with no value or a table with
// no row for it, is charged 0, which its record's own loan rate replaces
// (projection's chargedRates); a loan without one never stops the run, as
// NoChargedRate would (owner, 2026-12-22).
func TestLoanRateGivenNoneIsZero(t *testing.T) {
	ul, err := filepath.Abs("../testdata/liability_assumptions_ulsg_loans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range append([]string{"[{plan: NONE, value: 0.06}, {value: ~}]"}, tableMissForms...) {
		b := loadTableMiss(t, "format_version: 2\nextends: "+ul+"\npolicy_loans:\n  charged_rate: "+read+"\n", nil)
		for plan, rate := range map[string]float64{"NONE": 0.06, "OTHER": 0} {
			pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: plan})
			if err != nil {
				t.Fatal(err)
			}
			if l := pb.PolicyLoans; l.NoChargedRate || l.ChargedRate.Rate != rate {
				t.Errorf("%s, plan %s: rate %v, stops without a record's %v; want %v and no stop", read, plan, l.ChargedRate.Rate, l.NoChargedRate, rate)
			}
		}
	}
}

// A policy the specified premium gives none, by a rule with no value or a
// table with no row for it, is tested against its record's own, as the key
// left out; it was tested against 0, which any premium passes.
func TestSpecifiedPremiumLeftOutIsRecords(t *testing.T) {
	ul, err := filepath.Abs("../testdata/liability_assumptions_ulsg_loans.yaml")
	if err != nil {
		t.Fatal(err)
	}
	for _, read := range append([]string{"[{plan: NONE, value: 0.06}, {value: ~}]"}, tableMissForms...) {
		b := loadTableMiss(t, "format_version: 2\nextends: "+ul+"\nuniversal_life:\n  secondary_guarantees:\n    - {name: s, kind: specified_premium, lifetime: true, specified_premium_annual: "+read+"}\n", nil)
		for plan, given := range map[string]bool{"NONE": true, "OTHER": false} {
			g, err := b.UniversalLife.SecondaryGuarantees[0].For(Policy{Sex: Male, IssueAge: 60, PlanCode: plan})
			if err != nil {
				t.Fatal(err)
			}
			if g.HasSpecifiedPremium != given || given && g.SpecifiedPremium != 0.06 {
				t.Errorf("%s, plan %s: given %v, %v", read, plan, g.HasSpecifiedPremium, g.SpecifiedPremium)
			}
		}
	}
}

// An operator over a number inside a block reaches a policy given none (a
// rule with no value, no row in the key's or a rule's own table) where the
// blank stands for a number, and leaves one declared in words alone (owner,
// 2026-12-23), under times and plus: the numbers
// TestBlankBlockNumberRunsAsLeftOut (internal/drift) cannot show, a ceiling
// and a cap among them. Inside a list item an operator is refused.
func TestOperatorOverNoneInBlock(t *testing.T) {
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	growth := func(b PolicyBasis) string {
		return fmt.Sprintf("to %d, at most %v", b.DeathBenefit.ToPolicyYear, b.DeathBenefit.MaxMultiple)
	}
	period := func(m *AVMarketValueAdjustment) string { return fmt.Sprint(m.PeriodMonths) }
	improve := func(b PolicyBasis) string {
		m := b.Mortality.Improvement
		return fmt.Sprintf("from %d, to %d, for %d", m.BaseYear, m.LastYear, m.Years)
	}
	const (
		fda, term, iswl = "liability_assumptions_fda.yaml", "liability_assumptions_term.yaml", "liability_assumptions_iswl.yaml"
		flat            = "mortality:\n  improvement: {scale: ~, base_year: ~, rate: 0.02, %s}\n"
	)
	for _, c := range []struct {
		file, base, key string
		row             float64 // the table's and the rule's, for plan NONE
		times, plus     float64
		get             func(PolicyBasis) string
		scaled, added   string // for a policy given none
	}{
		{fda, "account_value:\n  crediting: {%s}\n", "ceiling", 0.4, 0.5, 0.25, func(b PolicyBasis) string { return fmt.Sprint(DeclaredCeiling(b.AccountValue.Crediting.Ceiling)) }, "0.5", "1.25"},
		{fda, "lapse:\n  dynamic: {market_rate: {rate: 0.05}, sensitivity: 2, %s}\n", "cap", 0.4, 0.5, 0.25, func(b PolicyBasis) string { return fmt.Sprint(b.Lapse.Dynamic.Cap == math.MaxFloat64) }, "true", "true"},
		{fda, "account_value:\n  contract:\n    market_value_adjustment: {market_rate: {tenor: 5y}, %s}\n", "period_months", 6, 2, 6, func(b PolicyBasis) string { return period(b.AccountValue.MVA) }, "12", "12"},
		{iswl, "interest_sensitive_whole_life:\n  market_value_adjustment: {market_rate: {tenor: 5y}, %s}\n", "period_months", 6, 2, 6, func(b PolicyBasis) string { return period(b.ISWL.MVA) }, "12", "12"},
		{term, flat, "years", 5, 2, 1, improve, "from 2015, to 0, for 0", "from 2015, to 0, for 0"},
		{term, flat, "last_year", 2030, 1.01, 1, improve, "from 2015, to 0, for 0", "from 2015, to 0, for 0"},
		{term, strings.Replace(flat, "base_year: ~, ", "", 1), "base_year", 2000, 1, 1, improve, "from 2015, to 0, for 0", "from 2016, to 0, for 0"},
		{term, "death_benefit:\n  face_growth: {%s}\n", "to_policy_year", 5, 2, 1, growth, "to 0, at most 0", "to 0, at most 0"},
		{term, "death_benefit:\n  face_growth: {%s}\n", "max_multiple", 5, 2, 1, growth, "to 0, at most 0", "to 0, at most 0"},
	} {
		for _, read := range append([]string{fmt.Sprintf("[{plan: NONE, value: %v}, {value: ~}]", c.row)}, tableMissForms...) {
			for op, want := range map[string]string{fmt.Sprintf("{times: %v}", c.times): c.scaled, fmt.Sprintf("{plus: %v}", c.plus): c.added} {
				t.Run(c.file[len("liability_assumptions_"):]+" "+c.key+" "+read+" "+op, func(t *testing.T) {
					base := "format_version: 2\nextends: " + filepath.Join(td, c.file) + "\n" + fmt.Sprintf(c.base, c.key+": "+read)
					keys := strings.Split(strings.TrimSpace(c.base), "\n")
					last, _, _ := strings.Cut(keys[len(keys)-1], "{")
					over := "format_version: 2\nextends: base.yaml\n" + strings.Join(append(keys[:len(keys)-1:len(keys)-1], last+"{"+c.key+": "+op+"}"), "\n") + "\n"
					b := loadTableMiss(t, over, map[string]string{"base.yaml": base, "misses.csv": fmt.Sprintf("plan_code,value\nNONE,%v\n", c.row)})
					pb, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "OTHER"})
					if err != nil {
						t.Fatal(err)
					}
					if got := c.get(pb); got != want {
						t.Errorf("%s, want %s", got, want)
					}
				})
			}
		}
	}
}

// An operator over a blank does not make it a value given where the block's
// checks take one key or another: an improvement rate beside a scale, a
// scalar or spread beside a rate, years beside a last year (ACT-359). The
// policy runs as with no operator. Beside the key it goes with, the same
// blank is scaled.
func TestOperatorOverBlankBesideOther(t *testing.T) {
	td, err := filepath.Abs("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	improve := func(b PolicyBasis) string {
		m := b.Mortality.Improvement
		return fmt.Sprintf("rate %v, scale %v, to %d, for %d", m.Rate, m.Scale != nil, m.LastYear, m.Years)
	}
	source := func(s scenarios.RateSource) string {
		return fmt.Sprintf("%v %s × %v + %v", s.Rate, s.Tenor, s.Scalar, s.Spread)
	}
	stub := func(b PolicyBasis) string { return source(b.AccountValue.Crediting.Stub) }
	market := func(b PolicyBasis) string { return source(b.AccountValue.MVA.Market) }
	dynamic := func(b PolicyBasis) string { return source(b.Lapse.Dynamic.Market) }
	const (
		improvement = "mortality:\n  improvement: {%s}\n"
		crediting   = "account_value:\n  crediting:\n    stub: {%s}\n"
		mva         = "account_value:\n  contract:\n    market_value_adjustment:\n      market_rate: {%s}\n"
		lapse       = "lapse:\n  dynamic:\n    sensitivity: 2\n    market_rate: {%s}\n"
	)
	for _, c := range []struct {
		block, beside, key string
		get                func(PolicyBasis) string
		reached            bool
	}{
		{improvement, "", "rate", improve, false}, // the fixture's scale
		{improvement, "scale: ~", "rate", improve, true},
		{improvement, "last_year: 2030", "years", improve, false},
		{improvement, "years: 5", "last_year", improve, false},
		{crediting, "rate: 0.04", "scalar", stub, false},
		{crediting, "rate: 0.04", "spread", stub, false},
		{crediting, "rate: ~, tenor: 5y", "scalar", stub, true},
		{crediting, "rate: ~, tenor: 5y", "spread", stub, true},
		{crediting, "rate: ~, tenor: 5y", "rate", stub, false},
		{mva, "rate: 0.04", "scalar", market, false},
		{mva, "tenor: 5y", "spread", market, true},
		{lapse, "rate: 0.04", "spread", dynamic, false},
		{lapse, "tenor: 5y", "scalar", dynamic, true},
	} {
		if c.beside == "rate: ~, tenor: 5y" && c.key == "rate" {
			c.beside = "tenor: 5y"
		}
		beside := c.beside
		if beside != "" {
			beside += ", "
		}
		for _, read := range append([]string{"[{plan: NONE, value: ~}, {value: ~}]"}, tableMissForms...) {
			for _, op := range []string{"{times: 1.1}", "{plus: 0.01}"} {
				if op == "{times: 1.1}" && c.reached && c.key != "scalar" {
					continue // 0 scaled is 0
				}
				t.Run(c.key+" beside "+c.beside+" "+read+" "+op, func(t *testing.T) {
					run := func(text string, files map[string]string) string {
						pb, err := loadTableMiss(t, text, files).For(Policy{Sex: Male, IssueAge: 60, PlanCode: "OTHER"})
						if err != nil {
							t.Fatal(err)
						}
						return c.get(pb)
					}
					base := "format_version: 2\nextends: " + filepath.Join(td, "liability_assumptions_fda.yaml") + "\n" + fmt.Sprintf(c.block, beside+c.key+": "+read)
					over := "format_version: 2\nextends: base.yaml\n" + strings.Replace(fmt.Sprintf(c.block, c.key+": "+op), "    sensitivity: 2\n", "", 1)
					was, got := run(base, nil), run(over, map[string]string{"base.yaml": base})
					if (was != got) != c.reached {
						t.Errorf("without the operator %s, under it %s: reached %v, want %v", was, got, was != got, c.reached)
					}
				})
			}
		}
	}
}

// A policy the ISWL guaranteed rate's table has no row for has the
// accumulation rate's floor, the input its blank names (blankfrom), and an
// operator applies to that number, as over a rule with no value and the key
// left out.
func TestGuaranteedRateTableMissIsFloor(t *testing.T) {
	iswl, err := filepath.Abs("../testdata/liability_assumptions_iswl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	const block = "interest_sensitive_whole_life:\n  increase: credited_to_fund\n  guaranteed_rate: "
	for _, read := range append([]string{"~", "[{plan: NONE, value: 0.06}, {value: ~}]"}, tableMissForms...) {
		base := "format_version: 2\nextends: " + iswl + "\n" + block + read + "\n"
		for op, want := range map[string]float64{"": 0.015, "{plus: 0.01}": 0.025, "{times: 2}": 0.03} {
			b := loadTableMiss(t, base, nil)
			if op != "" {
				b = loadTableMiss(t, "format_version: 2\nextends: base.yaml\n"+block+op+"\n", map[string]string{"base.yaml": base})
			}
			if got, err := b.ISWL.GuaranteedRate.For(Policy{Sex: Male, IssueAge: 40, PlanCode: "OTHER"}); err != nil || math.Abs(got-want) > 1e-12 {
				t.Errorf("%s under %q: %v %v, want %v", read, op, got, err, want)
			}
		}
	}
}
