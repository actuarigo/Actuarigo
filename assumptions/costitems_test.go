package assumptions

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The item options (EC2a) load: heaped and charged_back with their blank
// readings, inflation on any base, expenses.scale, and each item's output
// column; a bad value, a negative scale and two items writing one column
// are load errors.
func TestCostItemOptionsLoad(t *testing.T) {
	body := strings.Replace(validYAML, "commissions:\n  items:\n", `  scale: 1.25
commissions:
  items:
    - name: Heaped
      rate: 0.01
      heaped: "yes"
    - name: Renewal
      rate: 0.01
      heaped: "no"
      charged_back: "no"
      inflation: 0.02
    - name: Per policy
      charged_on: per_policy
      rate: 5
    - name: Paid to date
      charged_on: premiums_paid_to_date
      rate: 0.001
`, 1)
	b, err := LoadBasis(writeBasis(t, body))
	if err != nil {
		t.Fatal(err)
	}
	if b.ExpenseScale.Values()[0] != 1.25 {
		t.Errorf("expenses.scale %v", b.ExpenseScale.Values())
	}
	c := b.CommissionItems
	if c[0].Heaped != HeapedYes || c[0].NoChargeback || c[1].Heaped != HeapedNo || !c[1].NoChargeback || c[2].Heaped != HeapedInferred || c[2].NoChargeback {
		t.Errorf("heaped and charged_back: %+v", c[:3])
	}
	if c[1].Inflation.Values()[0] != 0.02 || c[2].On != OnPerPolicy || c[3].On != OnPremiumsPaidToDate {
		t.Errorf("inflation or bases: %+v", c[1:4])
	}
	if !HeapedInferred.In(1) || HeapedInferred.In(2) || !HeapedYes.In(5) || HeapedNo.In(1) {
		t.Error("Heaped.In")
	}
	exp, comm := b.CostColumns()
	if exp[0] != "expense_acquisition_per_policy" || exp[1] != "expense_acquisition_per_1_000_of_face" || comm[0] != "commission_heaped" || comm[2] != "commission_per_policy" {
		t.Errorf("columns %v %v", exp, comm)
	}
	if got := columnName("expense_", "  Home office (HQ)!"); got != "expense_home_office_hq" {
		t.Errorf("column name %q", got)
	}

	for name, c := range map[string]struct{ from, to, want string }{
		"bad heaped":     {"      rate: 0.9\n", "      rate: 0.9\n      heaped: sometimes\n", "heaped"},
		"bad charged":    {"      rate: 0.9\n", "      rate: 0.9\n      charged_back: maybe\n", "charged_back"},
		"negative scale": {"commissions:\n", "  scale: -1\ncommissions:\n", "expenses.scale"},
		"collision": {"    - name: Maintenance per policy\n", "    - name: Home office\n      rate: 1\n    - name: Home-office\n      rate: 2\n    - name: Maintenance per policy\n",
			"the expense items Home office and Home-office both write the output column expense_home_office: rename one"},
	} {
		if _, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, c.from, c.to, 1))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
	}
}

// An operator written as an item's rate, rate by policy year or inflation
// in a file over a base (what a sensitivity's {times: 1.1} on an old key
// became) is refused in plain words naming the item: applied to the item's
// blank it would give 0. An in-force read keeping an operator in apply: (as
// the IFRS 17 expense stress writes one) loads.
func TestCostItemOperatorRefused(t *testing.T) {
	base := writeBasis(t, validYAML)
	over := func(list, item string) (*Basis, error) {
		p := filepath.Join(filepath.Dir(base), "over.yaml")
		body := "format_version: 2\nextends: basis.yaml\n" + list + ":\n  items:\n    - " + item + "\n"
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return LoadBasis(p)
	}
	for name, c := range map[string]struct{ list, item, want string }{
		"expense rate": {"expenses", "{name: Home office, rate: {times: 1.1}}",
			"expenses.items[0]: Home office: an operator such as × 1.1 can't change one item of a list; write the item's own rate, or use the expense scale"},
		"expense inflation": {"expenses", "{name: Home office, rate: 10, inflation: {plus: 0.01}}",
			"Home office: an operator such as + 0.01 can't change one item of a list; write the item's own inflation"},
		"commission rate": {"commissions", "{name: Agent, rate: {times: 1.1}}",
			"commissions.items[0]: Agent: an operator such as × 1.1 can't change one item of a list; write the item's own rate"},
		"commission by year": {"commissions", "{name: Trail, rate_by_policy_year: {times: 1.1}}",
			"Trail: an operator such as × 1.1 can't change one item of a list; write the item's own rate by policy year"},
	} {
		_, err := over(c.list, c.item)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", name, err, c.want)
		}
		if err != nil && c.list == "commissions" && strings.Contains(err.Error(), "expense scale") {
			t.Errorf("%s: a commission's message names the expense scale: %v", name, err)
		}
	}
	b, err := over("expenses", "{name: Home office, rate: {from_inforce: maint, default: 10, apply: [{times: 1.1}]}}")
	if err != nil {
		t.Fatalf("an in-force read with apply: %v", err)
	}
	if b.ExpenseItems[0].Rate.HasPending() {
		t.Error("an in-force read with apply is taken as an operator over the base")
	}
}
