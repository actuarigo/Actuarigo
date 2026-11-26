package gui

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
)

// Every read-back and formula line a class layout draws has a class
// describer, and every class describer is drawn by some class layout.
func TestClassDescriberCoverage(t *testing.T) {
	drawn := map[string]bool{}
	for typ, l := range classLayouts() {
		l.walk(func(it layoutItem, _ string) {
			if it.Kind != itemReadBack && it.Kind != itemFormula {
				return
			}
			drawn[it.Key] = true
			if classDescribers[it.Key] == nil {
				t.Errorf("%s: %s has no class describer", typ, it.Key)
			}
		})
	}
	for k := range classDescribers {
		if !drawn[k] {
			t.Errorf("class describer %s: no class layout draws it", k)
		}
	}
}

// A CML class's pages (AC3a): the rows of each section in order, the
// balloon extension's rows under its switch, the read-only Already
// extended drawn only while mapped, the default method's row and the
// read-backs.
func TestCMLClassLayout(t *testing.T) {
	l := classLayout(assets.ClassCML)
	got := map[string][]string{}
	for _, sec := range l.Sections {
		ls := pageLayout{Sections: []layoutSection{sec}}
		ls.walk(func(it layoutItem, feature string) {
			k := it.Key
			if it.Kind == itemFeature {
				k = "switch:" + it.Feature
			}
			if it.Kind == itemCrumb {
				k = "crumb:" + it.Sub + "/" + it.SubPage
			}
			got[sec.ID] = append(got[sec.ID], k)
		})
	}
	want := map[string]string{
		asecPrincipal: "maturity_date payment_frequency amortization_months io_months " + cdScheduleFormula +
			" switch:balloon_extension extension.trigger extension.share extension.months extension.refinance_term_years " + cdExtensionFormula + " extended " + cdPrincipal,
		asecCoupon:      "coupon_type coupon_rate index spread cap floor " + cdCouponFormula + " " + cdCoupon,
		asecPrepayments: "prepayment.cpr lockout_end_date penalty_type crumb:holdings/penalties " + cdPrepayFormula + " " + cdPrepayments,
		asecCredit:      "defaults.rate defaults.method default_survival " + cdCreditFormula + " defaults.scalar_by_projection_year " + cdCredit,
		asecExpenses:    "investment_expense " + cdExpenses,
	}
	for sec, w := range want {
		if g := strings.Join(got[sec], " "); g != w {
			t.Errorf("%s:\n got %s\nwant %s", sec, g, w)
		}
	}
	for _, sec := range l.Sections {
		for _, b := range sec.Blocks {
			if sec.ID == asecExpenses && b.Heading != "" && b.Heading != grpReadBack {
				t.Errorf("Investment expenses' row has a heading %q", b.Heading)
			}
		}
	}
	// Every class type with Credit has the default method's row and the
	// two read-backs' shared sections.
	for _, ct := range classTypes {
		has := map[string]bool{}
		classLayout(ct.ID).walk(func(it layoutItem, _ string) { has[it.Key] = true })
		if has["defaults.rate"] && (!has["defaults.method"] || !has[cdCredit] || !has[cdCreditFormula]) {
			t.Errorf("%s: Credit lacks the default method's row or its words", ct.ID)
		}
		if has["investment_expense"] && !has[cdExpenses] {
			t.Errorf("%s: Investment expenses lacks its read-back", ct.ID)
		}
	}
}

// The balloon a level-payment loan leaves at maturity on its schedule: an
// interest-only loan leaves its par; one amortising fully by maturity
// leaves none; a 30-year schedule over 10 years leaves the closed-form
// balance.
func TestScheduledBalloon(t *testing.T) {
	val := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC)
	loan := func(amort, io int, rate float64) *assets.Bond {
		return &assets.Bond{Par: 1e6, CouponRate: rate, Frequency: 12, Maturity: time.Date(2036, 1, 31, 0, 0, 0, 0, time.UTC),
			Mortgage: &assets.MortgageTerms{Origination: time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), AmortizationMonths: amort, IOMonths: io}}
	}
	if b := scheduledBalloon(loan(0, 0, 0.06), val); math.Abs(b-1e6) > 1e-6 {
		t.Errorf("interest only to maturity: %v", b)
	}
	if b := scheduledBalloon(loan(120, 0, 0.06), val); math.Abs(b) > 1e-6 {
		t.Errorf("fully amortising: %v", b)
	}
	i := 0.06 / 12
	want := 1e6 * (math.Pow(1+i, 360) - math.Pow(1+i, 120)) / (math.Pow(1+i, 360) - 1)
	if b := scheduledBalloon(loan(360, 0, 0.06), val); math.Abs(b-want) > 1e-3 {
		t.Errorf("30-year schedule over 10 years: %v, want %v", b, want)
	}
}

// A rule on holdings reads from_holdings in the file and from_inforce on
// the page: read and written back unchanged.
func TestHoldingRulesFromHoldings(t *testing.T) {
	f, ok := classField("investment_expense")
	if !ok || f.Rules != holdingRules {
		t.Fatalf("investment_expense: %+v", f)
	}
	page, err := normalize(f, map[string]any{"from_holdings": "inv_exp", "default": 0.001})
	if err != nil {
		t.Fatal(err)
	}
	rules := page.([]any)
	raw := rules[0].(map[string]any)["raw"].(map[string]any)
	if raw["from_inforce"] != "inv_exp" || raw["from_holdings"] != nil {
		t.Errorf("on the page: %v", raw)
	}
	back, err := rawOf(f, page)
	if err != nil {
		t.Fatal(err)
	}
	if got := flow(back.(rawYAML).v); got != "{from_holdings: inv_exp, default: 0.001}" {
		t.Errorf("written back: %s", got)
	}
}

// The words: a CPR by loan year, a multiplier, basis points.
func TestClassWords(t *testing.T) {
	if got := cprWords([]float64{0, 0.02, 0.05}); got != "0 in loan year 1, 2% in year 2, 5% from year 3" {
		t.Errorf("cprWords: %q", got)
	}
	if a, b := scalarWords([]float64{1.5, 1.25, 1.1, 1}); a+b != "× 1.5 in year 1 falling to 1 from year 4" {
		t.Errorf("scalarWords: %q", a+b)
	}
	for x, want := range map[float64]string{0.0012: "12 bps", 0.0005: "5 bps", 0.02: "200 bps", 0.00125: "12.5 bps"} {
		if got := bps(x); got != want {
			t.Errorf("bps(%v) = %q, want %q", x, got, want)
		}
	}
}

// AC4: a blank balloon extension key, as the page sends it (absent, or a
// rule list with no value), reads as blank in the formula with the keys'
// blank meaning, never as each loan's own value; a value by holding does.
func TestExtensionFormulaBlanks(t *testing.T) {
	blankRules := []any{map[string]any{"value": nil}}
	for _, values := range []map[string]any{{}, {"extension.share": []any{}, "extension.months": blankRules, "extension.trigger": ""}} {
		for _, typ := range []string{assets.ClassCML, assets.ClassCMBS} {
			f := describeExtensionFormula(&classContext{typ: typ}, values).Text
			if strings.Contains(f, "'s own") || !strings.Contains(f, "the share of it extends the months") || !strings.HasSuffix(f, "Blank: "+extensionOff+".") {
				t.Errorf("%s, %v: extension formula %q", typ, values, f)
			}
		}
	}
	byRating := []any{map[string]any{"when": map[string]any{"rating": "A"}, "value": 0.5}, map[string]any{"value": 0.25}}
	f := describeExtensionFormula(&classContext{typ: assets.ClassCML}, map[string]any{"extension.share": byRating, "extension.months": []any{map[string]any{"value": 24}}, "extension.trigger": []any{map[string]any{"value": 0.01}}}).Text
	if !strings.Contains(f, "each loan's own share") || strings.Contains(f, "Blank:") {
		t.Errorf("extension formula by rating %q", f)
	}
}
