package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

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

// The commissions read-back: the items by how each is treated (heaped,
// renewal, or heaped in policy year 1 and renewal after), a rate by
// policy year by its runs from the item's first year, then the
// chargebacks through their loader and the items not charged back.
func TestDescribeCommissions(t *testing.T) {
	d := describeBlock(t, "whole_life", commissionsKey, map[string]any{
		commissionItemsKey: pageRule([]any{
			map[string]any{"name": "First-year commission", "charged_on": "premium", "rate": pageRule(0.55), "to_policy_year": 1},
			map[string]any{"name": "Renewal commission", "charged_on": "premium", "rate_by_policy_year": pageRule([]any{0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.05, 0.02}), "from_policy_year": 2},
		}),
		cbLapse: pageRule([]any{1.0, 0.5}),
		cbDeath: pageRule([]any{}),
	})
	want := "Heaped: First-year commission 55% of premium in policy year 1. Renewal: Renewal commission 5% of premium in policy years 2–10, then 2%. " +
		"A lapse in year 1 pays back all of the first-year commission, in year 2 half of it; deaths pay nothing back."
	if d.Text != want || len(d.Errors) != 0 {
		t.Errorf("got %q %v\nwant %q", d.Text, d.Errors, want)
	}
	// Chargebacks off; nothing paid.
	d = describeBlock(t, "term", commissionsKey, map[string]any{commissionItemsKey: pageRule([]any{map[string]any{"name": "First-year commission", "rate": pageRule(0.0)}})})
	if d.Text != "No commissions are paid. There are no chargebacks." {
		t.Errorf("none: %q", d.Text)
	}
	// UL: the split at target, the account value, the base all; an item
	// set heaped, one not charged back.
	d = describeBlock(t, "ul", commissionsKey, map[string]any{
		commissionItemsKey: pageRule([]any{
			map[string]any{"name": "Commission up to target", "charged_on": "premium_up_to_target", "rate_by_policy_year": pageRule([]any{0.8, 0.02})},
			map[string]any{"name": "Commission in excess of target", "charged_on": "premium_excess_of_target", "rate_by_policy_year": pageRule([]any{0.03}), "heaped": true, "charged_back": false},
			map[string]any{"name": "Trail", "charged_on": "account_value", "rate_by_policy_year": pageRule([]any{0.0025}), "from_policy_year": 2},
		}),
		cbBase:  "all",
		cbLapse: pageRule([]any{1.0}),
		cbDeath: pageRule([]any{1.0, 1.0}),
	})
	want = "Heaped: Commission in excess of target 3% of premium in excess of target. Renewal: Trail 0.25% of the account value a year from policy year 2. " +
		"Heaped in policy year 1, renewal after: Commission up to target 80% of premium up to target in policy year 1, then 2%. " +
		"A lapse in year 1 pays back all of the commissions paid so far; a death in years 1–2 pays back all of the commissions paid so far. " +
		"Commission in excess of target is not charged back."
	if d.Text != want {
		t.Errorf("UL: got %q\nwant %q", d.Text, want)
	}
	// A loader error comes back on its key; an item varying by policy is
	// said so, the others in words.
	d = describeBlock(t, "term", commissionsKey, map[string]any{
		commissionItemsKey: pageRule([]any{map[string]any{"name": "First-year commission", "to_policy_year": 1, "rate": []any{map[string]any{"when": map[string]any{"plan": "A"}, "value": 0.5}, map[string]any{"when": map[string]any{}, "value": 0.4}}}}),
		cbLapse:            pageRule([]any{1.5}),
		cbDeath:            pageRule([]any{}),
	})
	if !strings.HasPrefix(d.Text, "Heaped: First-year commission varies by policy.") || len(d.Errors) != 1 || d.Errors[0].Key != cbLapse {
		t.Errorf("errors: %q %+v", d.Text, d.Errors)
	}
}

// The expenses read-back: those in use by what they count as, each by its
// name, the per-policy amounts growing with inflation; the premium tax
// where the page holds it; the scale when not 1.
func TestDescribeExpenses(t *testing.T) {
	item := func(name, counts, on string, rate float64, inflation any) map[string]any {
		m := map[string]any{"name": name, "counts_as": counts, "charged_on": on, "rate": pageRule(rate)}
		if inflation != nil {
			m["inflation"] = pageRule(inflation)
		}
		return m
	}
	d := describeBlock(t, "whole_life", expensesKey, map[string]any{
		expenseItemsKey: pageRule([]any{
			item("Issue cost", "acquisition", "per_policy", 150, 0.025),
			item("Acquisition per 1,000 of face", "acquisition", "per_1000_face", 0, nil),
			item("Issue share of premium", "acquisition", "premium", 0.2, nil),
			item("Administration", "maintenance", "per_policy", 60, 0.025),
			item("Maintenance share of premium", "maintenance", "premium", 0, nil),
		}),
	})
	want := "Acquisition: Issue cost $150 per policy, growing 2.5% a year; Issue share of premium 20% of first-year premium. Maintenance: Administration $60 per policy a year, growing 2.5% a year."
	if d.Text != want {
		t.Errorf("got %q\nwant %q", d.Text, want)
	}
	d = describeBlock(t, "fda", expensesKey, map[string]any{expenseItemsKey: pageRule([]any{item("Home office", "maintenance", "account_value", 0.001, nil)})})
	if d.Text != "Maintenance: Home office 0.1% of the account value a year." {
		t.Errorf("FDA: %q", d.Text)
	}
	d = describeBlock(t, "spia", expensesKey, map[string]any{expenseItemsKey: pageRule([]any{}), premiumTaxKey: pageRule(0.02)})
	if d.Text != "Premium tax: 2% of each premium." {
		t.Errorf("SPIA: %q", d.Text)
	}
	// The scale (EC2a's expenses.scale), when not 1.
	d = describeBlock(t, "term", expensesKey, map[string]any{expenseItemsKey: pageRule([]any{item("Administration", "maintenance", "per_policy", 60, nil)}), expenseScaleKey: pageRule(1.1)})
	if d.Text != "Maintenance: Administration $60 per policy a year. Every expense item is multiplied by 1.1; premium tax and commissions are not." {
		t.Errorf("scale: %q", d.Text)
	}
	if d = describeBlock(t, "term", expensesKey, map[string]any{expenseItemsKey: pageRule([]any{}), expenseScaleKey: pageRule(1.0)}); d.Text != "No expenses." {
		t.Errorf("scale 1: %q", d.Text)
	}
	if d = describeBlock(t, "term", expensesKey, map[string]any{}); d.Text != "No expenses." {
		t.Errorf("none: %q", d.Text)
	}
	if got := moneyWord(1500) + " " + moneyWord(1.5) + " " + moneyWord(12.25); got != "$1,500 $1.50 $12.25" {
		t.Errorf("money: %s", got)
	}
}

// An item's row and sub-page: its rate on its base, its years, its
// growth; a commission's tag; what it counts as.
func TestDescribeCostItem(t *testing.T) {
	exp, _ := fieldByKey(expenseItemsKey)
	comm, _ := fieldByKey(commissionItemsKey)
	for _, c := range []struct {
		f                assumptionField
		item             map[string]any
		summary, tag, rb string
	}{
		{exp, map[string]any{"name": "Administration", "rate": pageRule(75.0), "inflation": pageRule(0.02)}, "$75 per policy a year · growing 2% a year", "",
			"Administration: $75 per policy a year, paid monthly, for the life of the policy, growing 2% a year. Counted as maintenance."},
		{exp, map[string]any{"name": "Home office", "charged_on": "account_value", "rate": pageRule(0.001)}, "0.1% of the account value a year", "",
			"Home office: 0.1% a year of the account value at the start of each month, paid monthly, for the life of the policy. Counted as maintenance."},
		{exp, map[string]any{"name": "Issue cost", "counts_as": "acquisition", "rate": pageRule(150.0), "to_policy_year": pageRule(3.0)}, "$150 per policy", "",
			"Issue cost: $150 per policy, at issue. Counted as acquisition."},
		{exp, map[string]any{"name": "Setup", "counts_as": "acquisition", "charged_on": "premium", "rate": pageRule(0.2)}, "20% of first-year premium", "",
			"Setup: 20% of each premium paid in policy year 1. Counted as acquisition."},
		{exp, map[string]any{"name": "Admin", "rate": pageRule(60.0), "from_policy_year": pageRule(2.0), "to_policy_year": pageRule(10.0)}, "$60 per policy a year in policy years 2–10", "",
			"Admin: $60 per policy a year, paid monthly, in policy years 2–10. Counted as maintenance."},
		{comm, map[string]any{"name": "Agent commission", "rate": pageRule(0.07), "to_policy_year": pageRule(1.0)}, "7% of premium in policy year 1", "Heaped",
			"Agent commission: 7% of each premium paid in policy year 1, heaped."},
		{comm, map[string]any{"name": "Marketing allowance", "rate": pageRule(0.01), "to_policy_year": pageRule(1.0), "charged_back": false}, "1% of premium in policy year 1", "Heaped",
			"Marketing allowance: 1% of each premium paid in policy year 1, heaped. Not charged back."},
		{comm, map[string]any{"name": "Renewal", "rate_by_policy_year": pageRule([]any{0.05, 0.02}), "from_policy_year": pageRule(2.0)}, "5% of premium in policy year 2, then 2%", "Renewal",
			"Renewal: 5% of premium in policy year 2, then 2%, renewal."},
		{comm, map[string]any{"name": "Level", "rate": pageRule(0.03)}, "3% of premium", "Year 1 heaped",
			"Level: 3% of each premium, heaped in policy year 1, renewal after."},
		// EC2a's keys and bases: heaped and charged back as the page writes
		// them (yes, no), inflation and a period on any base.
		{comm, map[string]any{"name": "Bonus", "rate": pageRule(0.02), "heaped": "yes", "charged_back": "no"}, "2% of premium", "Heaped",
			"Bonus: 2% of each premium, heaped. Not charged back."},
		{comm, map[string]any{"name": "Service fee", "charged_on": "per_policy", "rate": pageRule(25.0), "inflation": pageRule(0.03), "heaped": "no", "from_policy_year": pageRule(2.0)},
			"$25 per policy a year from policy year 2 · growing 3% a year", "Renewal",
			"Service fee: $25 per policy a year, paid monthly, from policy year 2, growing 3% a year, renewal."},
		{exp, map[string]any{"name": "Custody", "charged_on": "indexed_account_value", "rate": pageRule(0.0005), "inflation": pageRule(0.01)},
			"0.05% of the indexed account value a year · growing 1% a year", "",
			"Custody: 0.05% a year of the indexed account value at the start of each month, paid monthly, for the life of the policy, growing 1% a year. Counted as maintenance."},
		{exp, map[string]any{"name": "Paid-in", "charged_on": "premiums_paid_to_date", "rate": pageRule(0.001), "to_policy_year": pageRule(10.0)},
			"0.1% of the premiums paid to date a year in policy years 1–10", "",
			"Paid-in: 0.1% a year of the premiums paid to date at the start of each month, paid monthly, in policy years 1–10. Counted as maintenance."},
		{comm, map[string]any{"name": "Trail", "charged_on": "account_value", "rate": []any{
			map[string]any{"when": map[string]any{"plan": "A"}, "value": 0.01}, map[string]any{"when": map[string]any{}, "value": 0.02}}}, "varies by policy", "Year 1 heaped",
			"Trail: charged on account value at a rate that varies by policy, heaped in policy year 1, renewal after."},
		// A varying rate per policy or per 1,000 of face is charged per
		// policy (not "on per policy"); an acquisition item's says when.
		{exp, map[string]any{"name": "Administration", "rate": []any{
			map[string]any{"when": map[string]any{"plan": "A"}, "value": 60.0}, map[string]any{"when": map[string]any{}, "value": 75.0}}, "inflation": pageRule(0.02)}, "varies by policy", "",
			"Administration: charged per policy at a rate that varies by policy, growing 2% a year. Counted as maintenance."},
		{exp, map[string]any{"name": "Issue cost", "counts_as": "acquisition", "charged_on": "per_1000_face", "rate": []any{
			map[string]any{"when": map[string]any{"plan": "A"}, "value": 1.0}, map[string]any{"when": map[string]any{}, "value": 1.5}}}, "varies by policy", "",
			"Issue cost: charged per 1,000 of face at a rate that varies by policy, at issue. Counted as acquisition."},
		{exp, map[string]any{"name": "Setup", "counts_as": "acquisition", "charged_on": "premium", "rate": []any{
			map[string]any{"when": map[string]any{"plan": "A"}, "value": 0.1}, map[string]any{"when": map[string]any{}, "value": 0.2}}}, "varies by policy", "",
			"Setup: charged on premium at a rate that varies by policy in policy year 1. Counted as acquisition."},
	} {
		d := describeCostItem(c.f, "", c.item, c.f.Key+"[0]", "")
		if d.Summary != c.summary || d.Tag != c.tag || d.Text != c.rb {
			t.Errorf("%v:\n got %q %q %q\nwant %q %q %q", c.item["name"], d.Summary, d.Tag, d.Text, c.summary, c.tag, c.rb)
		}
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

// The Commissions and Expenses pages on each product (EC1, EC2b): each
// a listed section whose list's widget draws its rows; its items' bases
// those the product takes, in the pages' order; the chargebacks; the
// premium tax a row of the Expenses page on a SPIA only (else a crumb the
// widget draws).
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
		var heads []string
		var list layoutItem
		for _, b := range com.Blocks {
			heads = append(heads, b.Heading)
			for _, it := range b.Items {
				if it.Key == commissionItemsKey {
					list = it
				}
			}
		}
		if want := []string{"", "Chargebacks", "Read-back"}; !slices.Equal(heads, want) || !com.Listed || list.Widget != widgetCommissions || !list.Groups {
			t.Errorf("%s: commissions groups %v, listed %v, widget %q", p, heads, com.Listed, list.Widget)
		}
		ul := p == "ul" || p == "iul"
		bases := list.ItemOptions["charged_on"]
		if slices.Contains(bases, "premium") == ul || slices.Contains(bases, "premium_up_to_target") != ul {
			t.Errorf("%s: commission bases %v", p, bases)
		}
		// In the loader's order.
		var want []string
		for _, b := range assumptions.CommissionBases {
			if slices.Contains(bases, string(b)) {
				want = append(want, string(b))
			}
		}
		if !slices.Equal(bases, want) {
			t.Errorf("%s: commission bases out of order %v", p, bases)
		}
		heads = nil
		var keys []string
		for _, b := range exp.Blocks {
			heads = append(heads, b.Heading)
			for _, it := range b.Items {
				keys = append(keys, it.Key)
				if it.Key == expenseItemsKey {
					list = it
				}
			}
		}
		if !slices.Equal(heads, []string{"", "All expenses", "Read-back"}) || !exp.Listed || list.Widget != widgetExpenses {
			t.Errorf("%s: expenses groups %v, listed %v, widget %q", p, heads, exp.Listed, list.Widget)
		}
		annuity := p == "spia" || p == "fda" || p == "fia"
		spia := p == "spia"
		if bases := list.ItemOptions["charged_on"]; slices.Contains(bases, "per_1000_face") == annuity || slices.Contains(keys, premiumTaxKey) != spia || slices.Contains(list.Draws, premiumTaxKey) != spia {
			t.Errorf("%s: expense bases %v, keys %v, draws %v", p, bases, keys, list.Draws)
		}
	}
}

// An item's rate given as a table is a place the table is used: on the
// item's sub-page, by the item's name.
func TestCostItemTableUses(t *testing.T) {
	s, td := searchServer(t)
	p := filepath.Join(td, "liability_assumptions_fia.yaml")
	raw, _ := os.ReadFile(p)
	raw = []byte(strings.Replace(string(raw), "rate: 75.00", "rate: {from_table: maint_rates.csv}", 1))
	os.WriteFile(p, raw, 0o644)
	os.WriteFile(filepath.Join(td, "maint_rates.csv"), []byte("issue_age,rate\n40,75\n"), 0o644)
	us := s.tableUsersOf(filepath.Join(td, "maint_rates.csv"))
	if !slices.ContainsFunc(us, func(u tableUse) bool {
		return u.Line == "fia" && u.Words == "fia › Expenses › Maintenance per policy" && u.Href == "#/product/fia/expenses/2" && u.Key == "expenses.items[2].rate"
	}) {
		t.Errorf("the item's table: %+v", us)
	}
}
