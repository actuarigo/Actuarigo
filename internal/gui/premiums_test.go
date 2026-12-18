package gui

import (
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// The Premiums block's read-back, built through the loader: each source in
// words, the keys of another source left out (as a save leaves them), the
// premium change by policy year, the modal factors, a single premium, the
// bonus and load, and a loader error on the block.
func TestDescribePremium(t *testing.T) {
	for _, c := range []struct {
		name, product string
		vals          map[string]any
		want          string
	}{
		{"nothing set", projection.ProductTerm, map[string]any{premiumTypeKey: nil},
			"Each policy pays its own premium from the in-force file. Premiums are paid for each policy's premium-paying years."},
		{"rate per 1,000", projection.ProductWholeLife, map[string]any{premiumTypeKey: "rate_per_1000", premiumTableKey: flatRule("rates.csv"),
			premiumFeeKey: flatRule(60.0), premiumScaleKey: flatRule([]any{1.0, 1.0, 1.0, 1.0, 1.0, 1.6})},
			"Each policy pays the annual rate per 1,000 for its issue age and policy year (rates.csv), times its face at issue ÷ 1,000, plus $60, and 1.6 times that from year 6. " +
				"The annual premium is split evenly over the due dates. Premiums are paid for each policy's premium-paying years."},
		{"modal factors", projection.ProductTerm, map[string]any{premiumTypeKey: "rate_per_1000", premiumTableKey: flatRule("rates.csv"),
			premiumModalKey: flatRule(map[string]any{"monthly": 0.0875})},
			"Each policy pays the annual rate per 1,000 for its issue age and policy year (rates.csv), times its face at issue ÷ 1,000. " +
				"Each payment is the mode's share set in the file (mode factors). Premiums are paid for each policy's premium-paying years."},
		{"share of face, the rate table left out", projection.ProductPreneed, map[string]any{premiumTypeKey: "fixed_pct", premiumOfKey: "face",
			premiumPctKey: flatRule([]any{0.03, 0.03, 0.02}), premiumTableKey: flatRule("rates.csv")},
			"Each policy's annual premium is 3% of its face in years 1 to 2, then 2% from year 3, split evenly over its due dates. Premiums are paid for each policy's premium-paying years."},
		{"single premium FDA", projection.ProductFDA, map[string]any{"account_value.premium_type": "single", premiumBonusKey: flatRule([]any{0.03, 0.0})},
			"Each contract pays a single premium at issue: a contract in force has paid it (its premiums paid to date), a new sale pays the single premium set on New sales. A premium bonus of 3% in year 1, none from year 2 is credited to the account value on top of each premium. No front-end load."},
		{"ongoing FDA, a share of account value", projection.ProductFDA, map[string]any{"account_value.premium_type": "flexible", premiumTypeKey: "fixed_pct",
			premiumOfKey: "account_value", premiumPctKey: flatRule([]any{0.01}), premiumLoadKey: flatRule([]any{0.02})},
			"Each policy's annual premium is 1% of its account value in every year, split evenly over its due dates. No premium bonus. " +
				"A front-end load of 2% in every year is kept from each premium. Premiums are paid for each policy's premium-paying years."},
	} {
		got := describePremium(assumptionField{}, c.product, c.vals, premiumTypeKey)
		if len(got.Errors) > 0 || got.Text != c.want {
			t.Errorf("%s:\n got %q %v\nwant %q", c.name, got.Text, got.Errors, c.want)
		}
	}
	got := describePremium(assumptionField{}, projection.ProductTerm, map[string]any{premiumTypeKey: "fixed_pct", premiumOfKey: "face"}, premiumTypeKey)
	// Said in the page's labels, in the words, not as an error.
	if got.Text != "Scheduled premium is blank: give the annual premium as a share of the face, by policy year." || len(got.Errors) != 0 {
		t.Errorf("a share with no shares: %+v", got)
	}
}

// The sources and bases each product is offered: the rate per 1,000 on
// the traditional products only; a share of face where policies have a
// face, of account value where the loader takes it (not ISWL).
func TestPremiumOptions(t *testing.T) {
	values := func(cs []choiceItem) string {
		var out []string
		for _, c := range cs {
			out = append(out, c.Value)
		}
		return strings.Join(out, ",")
	}
	for p, want := range map[string]string{
		projection.ProductTerm: "fixed_amount,rate_per_1000,fixed_pct|face", projection.ProductWholeLife: "fixed_amount,rate_per_1000,fixed_pct|face",
		projection.ProductFDA: "fixed_amount,fixed_pct|account_value", projection.ProductUL: "fixed_amount,fixed_pct|face,account_value",
		projection.ProductISWL: "fixed_amount,fixed_pct|face",
	} {
		if got := values(premiumSources(p)) + "|" + values(premiumBases(p)); got != want {
			t.Errorf("%s: %s, want %s", p, got, want)
		}
	}
}

// The share paid's read-back (SPEC_E1b, PP_1): blank or empty is every
// scheduled premium paid, all 0 no planned premiums; shares by policy
// year, rule by rule when they vary.
func TestDescribePremiumsPaid(t *testing.T) {
	for _, p := range []string{ulPrefix, iulPrefix} {
		key := p + persistencyKey
		if !hasDescriber(key) {
			t.Fatalf("%s has no read-back", key)
		}
		for _, c := range []struct {
			value any
			want  string
		}{
			{nil, "Every scheduled premium is paid."},
			{pageRule([]any{}), "Every scheduled premium is paid."},
			{pageRule([]any{0.0}), "No planned premiums are paid."},
			{[]any{map[string]any{"when": map[string]any{"plan": "A"}, "value": []any{}}, map[string]any{"when": map[string]any{}, "value": []any{0.0}}},
				"For plan A: every planned premium is paid. Every other policy: no planned premium is paid."},
			{pageRule([]any{0.95, 0.95, 0.95, 0.95, 0.95, 0.85}), "Policies pay 95% of their planned premium in years 1–5, then 85%."},
			{pageRule([]any{1.0}), "Policies pay 100% of their planned premium in every year."},
			{[]any{map[string]any{"when": map[string]any{"plan": "A"}, "value": []any{0.0}}, map[string]any{"when": map[string]any{}, "value": []any{1.0, 0.9}}},
				"For plan A: no planned premium is paid. Every other policy: policies pay 100% of their planned premium in year 1, then 90%."},
		} {
			d := describeBlock(t, "ul", key, map[string]any{key: c.value})
			if d.Text != c.want || len(d.Errors) != 0 {
				t.Errorf("%s %v: %q %v\nwant %q", p, c.value, d.Text, d.Errors, c.want)
			}
		}
		if d := describeBlock(t, "ul", key, map[string]any{key: pageRule([]any{1.2})}); d.Text != "" || len(d.Errors) == 0 {
			t.Errorf("a share above 1: %q %v", d.Text, d.Errors)
		}
	}
}

// UL › Premiums (UI01_2, UI01_4e): its groups in the mockup's order, each
// row's key and control, the mode the choice source field, the multiple
// by policy year a grid with no switch, the premium tax varied, and one
// read-back over the page's keys.
func TestULPremiumsLayout(t *testing.T) {
	var sec *layoutSection
	for i, s := range layoutFor(projection.ProductUL).Sections {
		if s.ID == secPremiums {
			sec = &layoutFor(projection.ProductUL).Sections[i]
		}
	}
	if sec == nil {
		t.Fatal("UL has no Premiums section")
	}
	var heads, rows []string
	for _, b := range sec.Blocks {
		heads = append(heads, b.Heading)
		for _, it := range b.Items {
			w := it.Kind + ":" + it.Key
			if it.Widget != "" {
				w += "(" + it.Widget + ")"
			}
			if it.Varied {
				w += "(varied)"
			}
			if it.Kind == itemFeature {
				w = "switch:" + it.Feature
			}
			rows = append(rows, w)
		}
	}
	if got := strings.Join(heads, "|"); got != "Premium type|Scheduled premium|Premium paid|Bonus and load|Read-back" {
		t.Errorf("groups %s", got)
	}
	// Premium paid (PP_1): the formula lines, then the change to the
	// scheduled premium and the share of policies paying, in that order.
	want := "field:premium.type(premium_type)|field:premium.pct_by_policy_year(scheduled_premium)|field:premium.pct_of|field:premium.mode|" +
		"field:universal_life.premium_stop_age(paying_period)|field:expenses.premium_tax(varied)|" +
		"read_back:premium_paid|field:premium.scale_by_policy_year(varied)|field:universal_life.premium_persistency_by_policy_year(varied)|" +
		"switch:premium_bonus|read_back:universal_life.premium_persistency_by_policy_year"
	if got := strings.Join(rows, "|"); got != want {
		t.Errorf("rows\n got %s\nwant %s", got, want)
	}
	for _, b := range sec.Blocks {
		for _, it := range b.Items {
			if it.Widget != "" && !it.Rows {
				t.Errorf("%s: a widget that is not a rows widget", it.Key)
			}
		}
	}
}

// The UL Premiums page's read-back, one paragraph: the scheduled premium,
// when premiums stop, the share paid, the premium tax and where the loads
// are set; the persistency field alone is still the Premiums paid words.
func TestDescribeULPremiums(t *testing.T) {
	f, _ := fieldByKey(ulPrefix + persistencyKey)
	vals := map[string]any{premiumTypeKey: nil, ulPrefix + persistencyKey: flatRule([]any{1.0, 0.95}), ulPrefix + "premium_stop_age": 85,
		"expenses.premium_tax": flatRule(0.02)}
	got := describeULPremiums(f, projection.ProductUL, vals, f.Key)
	// The share paying is the Premium paid block's lines' (PP_1), said
	// here only when none is paid.
	want := "Each policy pays its scheduled premium from the in-force file. No premium bonus. " +
		"Premiums are paid for each policy's premium-paying years, and stop at the anniversary at age 85. " +
		"Premium tax is 2% of each premium. Premium loads are set in COI and charges."
	if len(got.Errors) > 0 || got.Text != want {
		t.Errorf("got %q %v\nwant %q", got.Text, got.Errors, want)
	}
	vals[ulPrefix+persistencyKey] = flatRule([]any{0.0})
	if got := describeULPremiums(f, projection.ProductUL, vals, f.Key); got.Text != "No scheduled premiums are paid. Premium tax is 2% of each premium. Premium loads are set in COI and charges." {
		t.Errorf("none paid: %q", got.Text)
	}
	vals[ulPrefix+persistencyKey] = flatRule([]any{1.0, 0.95})
	vals["expenses.premium_tax"] = []any{map[string]any{"when": map[string]any{"sex": "male"}, "value": 0.03}, map[string]any{"when": map[string]any{}, "value": 0.02}}
	vals[ulPrefix+"premium_stop_age"] = 0
	got = describeULPremiums(f, projection.ProductUL, vals, f.Key)
	if !strings.Contains(got.Text, "as the in-force file gives them.") || !strings.Contains(got.Text, "Premium tax varies by policy.") {
		t.Errorf("varied tax, no stop age: %q", got.Text)
	}
	alone := describeULPremiums(f, projection.ProductUL, flatRule([]any{0.9}), f.Key)
	if alone.Text != describePremiumsPaid(f, projection.ProductUL, flatRule([]any{0.9}), f.Key).Text {
		t.Errorf("the persistency alone: %q", alone.Text)
	}
}

// Premiums right on every product (UI02_3c): no product asks for a single
// premium in force, and the premiums paid to date are not on Premiums but
// on Current balances (CB1, TestBalancesSection).
func TestPremiumsPaidOnEveryPremiumsPage(t *testing.T) {
	for _, p := range projection.ProductTypes {
		var sec *layoutSection
		l := layoutFor(p)
		for i, s := range l.Sections {
			if s.ID == secPremiums {
				sec = &l.Sections[i]
			}
		}
		if sec == nil {
			continue // a payout annuity has no Premiums page
		}
		var paid []string
		for _, b := range sec.Blocks {
			for _, it := range b.Items {
				switch {
				case it.Kind == itemInforce && it.Key == premiumsPaidField:
					paid = append(paid, b.Heading)
				case it.Kind == itemInforce && it.Key == "modal_premium":
					t.Errorf("%s: an in-force premium row %q in %s", p, it.Label, b.Heading)
				}
			}
		}
		if len(paid) > 0 {
			t.Errorf("%s: premiums paid to date on Premiums in %v", p, paid)
		}
	}
}

// UL's and IUL's Premium paid lines (PP_1): each factor's value in effect
// under the formula, then the exceptions that can apply; the scheduled
// premium named as its source field names it, 0 when none is given.
func TestDescribePremiumPaid(t *testing.T) {
	const tail = "\nPremiums stop at the end of the paying period."
	for _, product := range []string{projection.ProductUL, projection.ProductIUL} {
		p := prefixOf(product)
		share := p + persistencyKey
		column := map[string]any{premiumCtxSource: "column:modal_premium", premiumModeKey: flatRule("annual")}
		with := func(extra map[string]any) map[string]any {
			out := maps.Clone(column)
			maps.Copy(out, extra)
			return out
		}
		for _, c := range []struct {
			name string
			vals map[string]any
			want string
		}{
			{"blank", column, "Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"empty", with(map[string]any{share: flatRule([]any{})}), "Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"one", with(map[string]any{share: flatRule([]any{1.0})}), "Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: × 1"},
			{"zero", with(map[string]any{share: flatRule([]any{0.0})}), "Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: × 0"},
			{"0.9", with(map[string]any{share: flatRule([]any{0.9})}), "Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: × 0.9"},
			{"by year", with(map[string]any{share: flatRule([]any{1.0, 0.95}), premiumScaleKey: flatRule([]any{1.0, 1.0, 0.5})}),
				"Scheduled premium: in-force column modal_premium, annual · Change: × 1 in years 1 to 2, × 0.5 from year 3 · Share paying: × 1 in year 1, × 0.95 from year 2"},
			{"varies", with(map[string]any{share: []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": []any{0.5}}, map[string]any{"when": map[string]any{}, "value": []any{1.0}}}}),
				"Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: varies by policy"},
			{"not mapped", map[string]any{}, "Scheduled premium: 0 (no scheduled premium given) · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"all 0", with(map[string]any{premiumCtxZero: true}), "Scheduled premium: 0 (no scheduled premium given) · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"a value", map[string]any{premiumCtxSource: "value:250"}, "Scheduled premium: 250, each record's premium mode · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"a share", map[string]any{premiumTypeKey: "fixed_pct", premiumOfKey: "face", premiumPctKey: flatRule([]any{0.02})},
				"Scheduled premium: 2% of face in every year, each record's premium mode · Change: none (× 1) · Share paying: blank, every policy (× 1)"},
			{"own premiums by year", with(map[string]any{premiumCtxByYear: true}),
				"Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: blank, every policy (× 1)\n" +
					"A record with its own premiums by policy year in the in-force file pays those in place of the scheduled premium × change."},
			{"guarantees", with(map[string]any{sgListKey(p): []any{map[string]any{"name": "nlg"}}}),
				"Scheduled premium: in-force column modal_premium, annual · Change: none (× 1) · Share paying: blank, every policy (× 1)\n" +
					"A record paying the guarantee's minimum premium (premium pattern Minimum) pays exactly that, with no change or share applied."},
		} {
			d := describeBlock(t, product, premiumPaidKey, c.vals)
			if d.Text != c.want+tail || len(d.Errors) != 0 {
				t.Errorf("%s %s:\n got %q %v\nwant %q", product, c.name, d.Text, d.Errors, c.want+tail)
			}
		}
		// The column's header is the user's own name (drawn as such), not a
		// key; 0 for all names none.
		if d := describeBlock(t, product, premiumPaidKey, column); !slices.Equal(d.Names, []string{"modal_premium"}) {
			t.Errorf("%s: names %q, want the column", product, d.Names)
		}
		if d := describeBlock(t, product, premiumPaidKey, with(map[string]any{premiumCtxZero: true})); len(d.Names) != 0 {
			t.Errorf("%s all 0: names %q", product, d.Names)
		}
		// A share that does not load leaves the words out; the page's
		// read-back says why.
		if d := describeBlock(t, product, premiumPaidKey, with(map[string]any{share: flatRule([]any{1.2})})); d.Text != "" {
			t.Errorf("%s a share above 1: %q", product, d.Text)
		}
	}
}

// The share of policies paying has a blank meaning of every premium paid
// (PP_1): its schema row says so, and the zero note does not list it.
func TestPremiumShareBlankMeaning(t *testing.T) {
	for _, p := range []string{ulPrefix, iulPrefix} {
		f, ok := fieldByKey(p + persistencyKey)
		if !ok || f.Blank != "1 (all scheduled premiums paid)" {
			t.Errorf("%s: blank %q", p+persistencyKey, f.Blank)
		}
	}
	raw, err := fs.ReadFile(webFS, "web/model.js")
	if err != nil {
		t.Fatal(err)
	}
	src := string(raw)
	start := strings.Index(src, "export function noneItems(")
	end := strings.Index(src[start:], "\n}\n")
	if start < 0 || end < 0 {
		t.Fatal("model.js has no noneItems")
	}
	if body := src[start : start+end]; strings.Contains(body, "premium_persistency") || strings.Contains(body, "planned premium") {
		t.Errorf("noneItems still lists the share of the planned premium paid:\n%s", body)
	}
}
