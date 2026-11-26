package gui

import (
	"io/fs"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// One schedule from year 1 splits into its year 1 key and its years 2 on
// key, and joins back: the schedule as it is written (its last value once;
// 0 every year is none), and the two keys as written (the years 2 on with
// its last value once; 0 every year from year 2 is none).
func TestScheduleSplitJoin(t *testing.T) {
	for _, c := range []struct {
		schedule []float64
		first    float64
		rest     []float64
	}{
		{[]float64{0.55, 0.05, 0.05, 0.02}, 0.55, []float64{0.05, 0.05, 0.02}},
		{[]float64{0.05}, 0.05, []float64{0.05}},
		{[]float64{0.55, 0}, 0.55, []float64{}},
		{[]float64{0, 0.02}, 0, []float64{0.02}},
		{[]float64{}, 0, []float64{}},
		{[]float64{0.1, 0.03, 0.03, 0.03}, 0.1, []float64{0.03}},
	} {
		first, rest := splitSchedule(c.schedule)
		if first != c.first || !slices.Equal(rest, normSchedule(c.rest)) && !slices.Equal(rest, trimRepeats(c.rest)) {
			t.Errorf("split(%v) = %v, %v; want %v, %v", c.schedule, first, rest, c.first, c.rest)
		}
		if got, want := joinSchedule(first, rest), normSchedule(c.schedule); !slices.Equal(got, want) {
			t.Errorf("join(split(%v)) = %v, want %v", c.schedule, got, want)
		}
		// The keys round-trip too: split(join(first, rest)) is them as
		// written.
		f2, r2 := splitSchedule(joinSchedule(c.first, c.rest))
		wantRest := trimRepeats(c.rest)
		if allZero(wantRest) {
			wantRest = []float64{}
		}
		if f2 != c.first || !slices.Equal(r2, wantRest) {
			t.Errorf("split(join(%v, %v)) = %v, %v", c.first, c.rest, f2, r2)
		}
	}
	// Every schedule of up to four years over a few values round-trips.
	vals := []float64{0, 0.02, 0.5}
	var walk func(s []float64)
	walk = func(s []float64) {
		if got, want := joinSchedule(splitSchedule(s)), normSchedule(s); !slices.Equal(got, want) {
			t.Errorf("join(split(%v)) = %v, want %v", s, got, want)
		}
		if len(s) == 4 {
			return
		}
		for _, v := range vals {
			walk(append(slices.Clone(s), v))
		}
	}
	walk(nil)
}

// rule is a page's Varying value of one rule for every policy.
func pageRule(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

func describeBlock(t *testing.T, product, key string, values map[string]any) described {
	t.Helper()
	d, err := describeValue(describeRequest{Product: product, Key: key, Value: values})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// The commissions read-back: the schedule, joined from its two keys, then
// the chargebacks through their loader.
func TestDescribeCommissions(t *testing.T) {
	d := describeBlock(t, "whole_life", commissionsKey, map[string]any{
		"commissions.upfront_pct_of_premium":              pageRule(0.55),
		"commissions.trail_pct_of_premium_by_policy_year": pageRule([]any{0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.02}),
		cbLapse: pageRule([]any{1.0, 0.5}),
		cbDeath: pageRule([]any{}),
	})
	want := "Commissions are 55% of premium in year 1, 5% in years 2–10, then 2%. A lapse in year 1 pays back all of the first-year commission, in year 2 half of it; deaths pay nothing back."
	if d.Text != want || len(d.Errors) != 0 {
		t.Errorf("got %q %v\nwant %q", d.Text, d.Errors, want)
	}
	// Chargebacks off; nothing paid.
	d = describeBlock(t, "term", commissionsKey, map[string]any{"commissions.upfront_pct_of_premium": pageRule(0.0), "commissions.trail_pct_of_premium_by_policy_year": pageRule([]any{})})
	if d.Text != "No commissions are paid. There are no chargebacks." {
		t.Errorf("none: %q", d.Text)
	}
	// UL: the split at target, the account value column, the base all.
	d = describeBlock(t, "ul", commissionsKey, map[string]any{
		ulPrefix + "commissions_on_premium.up_to_target_by_policy_year": pageRule([]any{0.8, 0.02}),
		ulPrefix + "commissions_on_premium.excess_by_policy_year":       pageRule([]any{0.03}),
		"commissions.upfront_pct_of_av":                                 pageRule(0.0),
		"commissions.trail_pct_of_av_by_policy_year":                    pageRule([]any{0.0025}),
		cbBase:  "all",
		cbLapse: pageRule([]any{1.0}),
		cbDeath: pageRule([]any{1.0, 1.0}),
	})
	want = "Commissions are 80% of premium up to target in year 1, then 2%; 3% of premium above target in every year; 0.25% of account value per year from year 2. " +
		"A lapse in year 1 pays back all of the commissions paid so far; a death in years 1–2 pays back all of the commissions paid so far."
	if d.Text != want {
		t.Errorf("UL: got %q\nwant %q", d.Text, want)
	}
	// A loader error comes back on its key; a value varying by policy is
	// said so.
	d = describeBlock(t, "term", commissionsKey, map[string]any{
		"commissions.upfront_pct_of_premium": []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": 0.5}, map[string]any{"when": map[string]any{}, "value": 0.4}},
		cbLapse:                              pageRule([]any{1.5}),
		cbDeath:                              pageRule([]any{}),
	})
	if !strings.HasPrefix(d.Text, "The commission on premium varies by policy.") || len(d.Errors) != 1 || d.Errors[0].Key != cbLapse {
		t.Errorf("errors: %q %+v", d.Text, d.Errors)
	}
}

// The expenses read-back: those in use by group, the per-policy amounts
// growing with inflation.
func TestDescribeExpenses(t *testing.T) {
	d := describeBlock(t, "whole_life", expensesKey, map[string]any{
		"expenses.acquisition.per_policy":                pageRule(150.0),
		"expenses.acquisition.per_1000_face":             pageRule(0.0),
		"expenses.acquisition.pct_of_first_year_premium": pageRule(0.2),
		"expenses.per_policy_annual":                     pageRule(60.0),
		"expenses.pct_of_premium":                        pageRule(0.0),
		"expenses.premium_tax":                           pageRule(0.02),
		"expenses.inflation":                             0.025,
	})
	want := "Acquisition: $150 per policy, growing 2.5% per year, and 20% of first-year premium. Each year: $60 per policy, growing 2.5% per year, and premium tax of 2% of each premium."
	if d.Text != want {
		t.Errorf("got %q\nwant %q", d.Text, want)
	}
	d = describeBlock(t, "fda", expensesKey, map[string]any{"expenses.pct_of_av": pageRule(0.0025), "expenses.inflation": 0.03})
	if d.Text != "Each year: 0.25% of account value." {
		t.Errorf("FDA: %q", d.Text)
	}
	if d = describeBlock(t, "term", expensesKey, map[string]any{}); d.Text != "No expenses." {
		t.Errorf("none: %q", d.Text)
	}
	if got := moneyWord(1500) + " " + moneyWord(1.5) + " " + moneyWord(12.25); got != "$1,500 $1.50 $12.25" {
		t.Errorf("money: %s", got)
	}
}

// Every table block's widget is registered in the browser
// (registerEditor(widget, ...)); the Commissions and Expenses pages are
// groups of rows (UI01_4d), not tables or tick lists.
func TestTableWidgetsRegistered(t *testing.T) {
	registered := map[string]bool{}
	call := regexp.MustCompile(`registerEditor\("([^"]+)"`)
	_ = fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		src, _ := fs.ReadFile(webFS, p)
		for _, m := range call.FindAllStringSubmatch(string(src), -1) {
			registered[m[1]] = true
		}
		return nil
	})
	for product, l := range layouts() {
		for _, g := range l.Sections {
			for _, b := range g.Blocks {
				if b.Table != nil && !registered[b.Table.Widget] {
					t.Errorf("%s: table widget %s is not registered", product, b.Table.Widget)
				}
				if g.ID != secCommissions && g.ID != secExpenses {
					continue
				}
				if b.Table != nil {
					t.Errorf("%s: %s › %s is a table", product, g.Title, b.Heading)
				}
			}
		}
	}
}

// The Commissions page's groups on each product (UI01_4d): UL and IUL pay
// on premium up to and above target (they take no upfront or trail), the
// account value products have On account value under a switch, every
// product chargebacks under theirs; the Expenses page's premium tax a
// crumb to Premiums but on a SPIA.
func TestCommissionsExpensesPages(t *testing.T) {
	for _, p := range []string{"ul", "iul", "fda", "fia", "whole_life", "term", "spia", "iswl"} {
		l := layoutFor(p)
		var com, exp layoutSection
		for _, s := range l.Sections {
			switch s.ID {
			case secCommissions:
				com = s
			case secExpenses:
				exp = s
			}
		}
		var heads, keys []string
		for _, b := range com.Blocks {
			heads = append(heads, b.Heading)
			for _, it := range b.Items {
				keys = append(keys, it.Key)
			}
		}
		av := p == "ul" || p == "iul" || p == "fda" || p == "fia" || p == "iswl"
		want := []string{"On premium", "Chargebacks", "Read-back"}
		if av {
			want = []string{"On premium", "On account value", "Chargebacks", "Read-back"}
		}
		if !slices.Equal(heads, want) {
			t.Errorf("%s: commissions groups %v, want %v", p, heads, want)
		}
		ul := p == "ul" || p == "iul"
		if slices.Contains(keys, "commissions.upfront_pct_of_premium") == ul || slices.ContainsFunc(keys, func(k string) bool { return strings.Contains(k, "up_to_target") }) != ul {
			t.Errorf("%s: on premium %v", p, keys)
		}
		heads, keys = nil, nil
		crumb := false
		for _, b := range exp.Blocks {
			heads = append(heads, b.Heading)
			for _, it := range b.Items {
				keys = append(keys, it.Key)
				crumb = crumb || it.Kind == itemCrumb && it.Sub == secPremiums
			}
		}
		if !slices.Equal(heads, []string{"Acquisition", "Each year", "Inflation", "Read-back"}) {
			t.Errorf("%s: expenses groups %v", p, heads)
		}
		if !slices.Contains(keys, "expenses.acquisition.per_1000_face") || slices.Contains(keys, "expenses.premium_tax") != (p == "spia") || crumb == (p == "spia") {
			t.Errorf("%s: expenses %v, premium tax crumb %v", p, keys, crumb)
		}
	}
}
