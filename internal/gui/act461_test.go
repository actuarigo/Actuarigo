package gui

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// listFollow is a product with a list of named items: a sensitivity changes
// one field of one item, then the product changes another field of that item
// and a field of another item.
type listFollow struct {
	name, product, file, points, layout, reserve, key string
	mine                                              itemEdit // the sensitivity's
	later                                             []itemEdit
	out                                               string // the summary column that shows it
	prep                                              func(t *testing.T, td string)
}

type itemEdit struct {
	item  string
	field string
	value any
}

func setItem(t *testing.T, v any, e itemEdit) {
	t.Helper()
	items, _ := v.([]any)
	for _, it := range items {
		if m := it.(map[string]any); m["name"] == e.item {
			if m[e.field] = jsonRound(e.value); e.value == nil {
				delete(m, e.field)
			}
			return
		}
	}
	t.Fatalf("no item %s in %v", e.item, v)
}

func anyRule(v any) any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }

var listFollows = []listFollow{
	{"commissions", "endowment", "liability_assumptions_endowment.yaml", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "", "commissions.items",
		itemEdit{"First-year commission", "rate", anyRule(0.5)},
		[]itemEdit{{"First-year commission", "to_policy_year", 3}, {"Renewal commission", "rate_by_policy_year", anyRule([]any{0.09})}}, "pv_commissions", nil},
	{"expenses", "endowment", "liability_assumptions_endowment.yaml", "modelpoints_endowment.csv", "actuarigo_standard.yaml", "", "expenses.items",
		itemEdit{"Maintenance per policy", "rate", anyRule(90.0)},
		[]itemEdit{{"Maintenance per policy", "inflation", anyRule(0.08)}}, "pv_expenses", nil},
	{"riders", "term", "riders_term.yaml", "modelpoints_riders_term.csv", "actuarigo_riders.yaml", "", "riders",
		itemEdit{"ADB", "expense_pct_of_premium", anyRule(0.1)},
		[]itemEdit{{"ADB", "to_age", 50}, {"TERM_INS", "term_years", 3}}, "pv_rider_premiums", nil},
	{"strategies", "fia", "liability_assumptions_fia.yaml", "modelpoints_fia.csv", "actuarigo_fia.yaml", "account_value", "fixed_indexed_annuity.strategies",
		itemEdit{"SP500_CAP", "cap_by_policy_year", anyRule([]any{0.03})},
		[]itemEdit{{"SP500_CAP", "participation", anyRule(0.5)}, {"SP500_PAR", "cap_by_policy_year", anyRule([]any{0.02})}}, "pv_surrenders", nil},
	{"guarantees", "ul", "liability_assumptions_ulsg.yaml", "modelpoints_ulsg.csv", "actuarigo_ulsg.yaml", "account_value", "universal_life.secondary_guarantees",
		itemEdit{"nlg", "policy_fee_monthly", anyRule(20.0)},
		[]itemEdit{{"nlg", "pct_of_av_annual", anyRule(0.05)}, {"spec", "to_age", 70}}, "pv_death_benefits", nil},
	{"income riders", "fda", "fda_glwb.yaml", "modelpoints_fda_glwb.csv", "actuarigo_fda_glwb.yaml", "account_value", "account_value.contract.glwb",
		itemEdit{"A", "efficiency", 0.7},
		[]itemEdit{{"A", "fee_pct", 0.05}, {"B", "fee_pct", 0.05}}, "pv_surrenders", twoIncomeRiders("fda_glwb.yaml", "actuarigo_fda_glwb.yaml", "plan_code, values: {SPDA7: A, SPDA5: B}")},
	{"IUL strategies", "iul", "liability_assumptions_iul.yaml", "modelpoints_iul.csv", "actuarigo_iul.yaml", "account_value", "indexed_universal_life.strategies",
		itemEdit{"SP500_CAP", "cap_by_policy_year", anyRule([]any{0.03})},
		[]itemEdit{{"SP500_CAP", "participation", anyRule(0.5)}, {"SP500_PAR", "cap_by_policy_year", anyRule([]any{0.02})}}, "pv_surrenders", nil},
	{"IUL guarantees", "iul", "liability_assumptions_iul.yaml", "modelpoints_iul.csv", "actuarigo_iul.yaml", "account_value", "indexed_universal_life.secondary_guarantees",
		itemEdit{"nlg", "policy_fee_monthly", anyRule(20.0)},
		[]itemEdit{{"nlg", "pct_of_av_annual", anyRule(0.2)}, {"nlg", "to_age", 55}}, "pv_death_benefits", nil},
	{"FIA income riders", "fia", "fia_glwb.yaml", "modelpoints_fia_glwb.csv", "actuarigo_fia_glwb.yaml", "account_value", "fixed_indexed_annuity.contract.glwb",
		itemEdit{"A", "efficiency", 0.7},
		[]itemEdit{{"A", "fee_pct", 0.05}, {"B", "fee_pct", 0.05}}, "pv_surrenders", twoIncomeRiders("fia_glwb.yaml", "actuarigo_fia_glwb.yaml", "sex, values: {F: A, M: B}")},
}

// oneIncomeRider is the FDA fixture as it is: a rider every policy holds.
func oneIncomeRider() listFollow {
	i := slices.IndexFunc(listFollows, func(c listFollow) bool { return c.name == "income riders" })
	c := listFollows[i]
	c.prep = nil
	return c
}

// twoIncomeRiders makes a fixture's one rider two designs, by a column.
func twoIncomeRiders(file, layout, column string) func(t *testing.T, td string) {
	return func(t *testing.T, td string) { splitIncomeRider(t, td, file, layout, column) }
}

func splitIncomeRider(t *testing.T, td, file, layout, column string) {
	t.Helper()
	p := filepath.Join(td, file)
	head, block, _ := strings.Cut(string(readFile(t, p)), "    glwb:\n")
	item := func(name string) string {
		return "      - name: " + name + "\n" + strings.ReplaceAll("\n"+strings.TrimRight(block, "\n"), "\n      ", "\n        ")[1:] + "\n"
	}
	writeTestFile(t, p, head+"    glwb:\n"+item("A")+item("B"))
	l := filepath.Join(td, "inforce", layout)
	writeTestFile(t, l, string(readFile(t, l))+"  glwb_rider: {column: "+column+"}\n")
}

type listModel struct {
	listFollow
	td, base, child, proj string
	s                     *Server
}

func newListModel(t *testing.T, c listFollow) listModel {
	t.Helper()
	td := copyTree(t)
	if c.prep != nil {
		c.prep(t, td)
	}
	m := listModel{c, td, filepath.Join(td, c.file), filepath.Join(td, "sens", "act461.yaml"), filepath.Join(td, "act461_projection.yaml"), nil}
	reserve := "pv_cash_flows"
	if c.reserve != "" {
		reserve = c.reserve
	}
	writeTestFile(t, m.proj, "valuation_date: 2026-01-31\nhorizon_years: 8\ntime_step: monthly\ncash_flow_timing: 0.5\nscenarios:\n  interest: interest_scenarios_3.yaml\n  index: index_scenarios.yaml\n  run: 1\nlines_of_business:\n  - name: line\n    product: "+c.product+"\n    inforce: "+c.points+"\n    inforce_layout: inforce/"+c.layout+"\n    assumptions: "+c.file+"\n    reserve_method: "+reserve+"\n")
	writeTestFile(t, m.child, "format_version: 2\nextends: ../"+c.file+"\nbasis_name: act461\n")
	m.s = sensServer(t, td, m.child)
	return m
}

func (m listModel) edit(t *testing.T, path string, edits ...itemEdit) {
	t.Helper()
	req := reqFrom(apiGetDoc(t, m.s, docLiability, path, m.product), m.product)
	for _, e := range edits {
		setItem(t, req.Values[m.key], e)
	}
	if req.Extends != "" {
		req.Overrides = append(req.Overrides, m.key)
	}
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true {
		t.Fatalf("save %s: %v", path, out["errors"])
	}
}

// run is the summary column of file run as the line's sensitivity (all:
// as its every-product file).
func (m listModel) run(t *testing.T, file, column string, all bool) float64 {
	t.Helper()
	dir := t.TempDir()
	sens := filepath.Join(dir, "sens.yaml")
	target := "lines:\n      line: " + file
	if all {
		target = "all_lines: " + file
	}
	writeTestFile(t, sens, "format_version: 2\nsensitivities:\n  - name: s\n    "+target+"\n")
	o := runner.Options{Projection: m.proj, Out: filepath.Join(dir, "out"), Sensitivities: sens, Nonforfeiture: "none", Financials: "none", Workers: 1, Log: io.Discard}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(o.Out, "sensitivities", "s", "line", "aggregate_summary.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := yamlx.NewCSVReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	for i, h := range rows[0] {
		if h == column {
			x, err := strconv.ParseFloat(rows[len(rows)-1][i], 64)
			if err != nil {
				t.Fatal(err)
			}
			return x
		}
	}
	t.Fatalf("no column %s in %s", column, strings.Join(rows[0], " "))
	return 0
}

// byHand is a sensitivity over a copy of the product with every edit made
// in the product itself.
func (m listModel) byHand(t *testing.T, name string, edits ...itemEdit) string {
	t.Helper()
	copied := filepath.Join(m.td, name+"_product.yaml")
	writeTestFile(t, copied, string(readFile(t, m.base)))
	m.edit(t, copied, edits...)
	child := filepath.Join(m.td, "sens", name+".yaml")
	writeTestFile(t, child, "format_version: 2\nextends: ../"+name+"_product.yaml\nbasis_name: "+name+"\n")
	return child
}

// K01 in a list (ACT-461): a sensitivity changes one field of one item;
// the product's later changes to that item's other fields and to the other
// items reach the sensitivity's run.
func TestSensitivityListItemsFollowProduct(t *testing.T) {
	for _, key := range assumptions.NamedLists {
		if !slices.ContainsFunc(listFollows, func(c listFollow) bool { return c.key == key }) {
			t.Errorf("%s has no case here", key)
		}
	}
	if len(listFollows) < 9 {
		t.Errorf("%d lists, want at least 9", len(listFollows))
	}
	for _, c := range listFollows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := newListModel(t, c)
			m.edit(t, m.child, c.mine)
			before := m.run(t, m.child, c.out, false)
			for i := range c.later {
				t.Run(c.later[i].item+" "+c.later[i].field, func(t *testing.T) {
					want := m.run(t, m.byHand(t, "hand"+strconv.Itoa(i), c.mine, c.later[i]), c.out, false)
					if want == before {
						t.Fatalf("the product's change does not move %s (%v)", c.out, want)
					}
					old := readFile(t, m.base)
					defer writeTestFile(t, m.base, string(old))
					m.edit(t, m.base, c.later[i])
					got := m.run(t, m.child, c.out, false)
					t.Logf("%s: before the product's change %.2f, after it %.2f, by hand %.2f", c.out, before, got, want)
					if got != want {
						t.Errorf("the sensitivity runs %.2f, by hand %.2f\n%s", got, want, readFile(t, m.child))
					}
				})
			}
		})
	}
}

// Lists an earlier version saved: whole (commissions, riders, ...), or the
// changed expense whole. The file runs as it did, untouched or saved
// untouched, or with another input edited. The first save that edits a list
// writes that list alone as changes: that save moves only what it edits, what the product says too then follows the
// product, and what the product had changed before stays the sensitivity's.
func TestSensitivityListsOfEarlierVersion(t *testing.T) {
	c := listFollows[0]
	m := newListModel(t, c)
	old := "format_version: 2\nextends: ../" + c.file + `
basis_name: act461
commissions:
  items:
    - name: First-year commission
      charged_on: premium
      rate: 0.5
      to_policy_year: 1
    - name: Renewal commission
      charged_on: premium
      rate_by_policy_year:
        - {plan: ESP10, value: []}
        - {value: [0.05, 0.05, 0.05, 0.05, 0.02]}
      from_policy_year: 2
expenses:
  items:
    replace_by_name:
      - name: Maintenance per policy
        counts_as: maintenance
        charged_on: per_policy
        rate: 90
        inflation: 0.02
`
	writeTestFile(t, m.child, old)
	commissions, expenses := m.run(t, m.child, "pv_commissions", false), m.run(t, m.child, "pv_expenses", false)
	// The product moved on after the copy: the first year's last year.
	m.edit(t, m.base, itemEdit{"First-year commission", "to_policy_year", 2})
	if got := m.run(t, m.child, "pv_commissions", false); got != commissions {
		t.Fatalf("the file not saved runs %v, was %v", got, commissions)
	}
	req := reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || string(readFile(t, m.child)) != old {
		t.Fatalf("an untouched save changed the file: %v\n%s", out, readFile(t, m.child))
	}
	d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
	if len(d.HeldItems) != 0 {
		t.Errorf("an earlier version's lists shown as changes: %v", d.HeldItems)
	}
	// Another input edited: both lists as they were.
	lists := old[strings.Index(old, "commissions:"):]
	req = reqFrom(d, m.product)
	req.Values["basis_name"], req.Overrides = "act461 saved", append(req.Overrides, "basis_name")
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || !strings.HasSuffix(string(readFile(t, m.child)), lists) {
		t.Fatalf("a save of another input rewrote a list: %v\n%s", out, readFile(t, m.child))
	}
	// The renewal commission given an inflation: that list alone.
	typed := itemEdit{"Renewal commission", "inflation", anyRule(0.03)}
	m.edit(t, m.child, typed)
	text := string(readFile(t, m.child))
	if want := `commissions:
  items:
    change_by_name:
      - name: First-year commission
        charged_on: premium
        rate: 0.5
        to_policy_year: 1
      - name: Renewal commission
        inflation: 0.03
` + old[strings.Index(old, "expenses:"):]; !strings.HasSuffix(strings.ReplaceAll(text, "\n\n", "\n"), want) {
		t.Errorf("saved:\n%s\nwant the end:\n%s", text, want)
	}
	first := itemEdit{"First-year commission", "to_policy_year", 1}
	if a, b := m.run(t, m.child, "pv_commissions", false), m.run(t, m.child, "pv_expenses", false); a != m.run(t, m.byHand(t, "hand_edit", c.mine, first, typed), "pv_commissions", false) || a == commissions || b != expenses {
		t.Errorf("after the edit it runs %v %v, was %v %v", a, b, commissions, expenses)
	}
	// What the product says too follows it now; the other stays.
	later := itemEdit{"Renewal commission", "rate_by_policy_year", anyRule([]any{0.09})}
	m.edit(t, m.base, later)
	want := m.run(t, m.byHand(t, "hand_old", c.mine, first, typed, later), "pv_commissions", false)
	got := m.run(t, m.child, "pv_commissions", false)
	t.Logf("pv_commissions: %.2f, after the product's change %.2f, by hand %.2f", commissions, got, want)
	if got != want || got == commissions {
		t.Errorf("runs %v, by hand %v (was %v)", got, want, commissions)
	}
	// In the new form, an untouched save keeps every byte.
	text = "# mine\n" + text
	writeTestFile(t, m.child, text)
	if out := apiSaveDoc(t, m.s, reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)); out["saved"] != true || string(readFile(t, m.child)) != text {
		t.Errorf("an untouched save changed the file:\n%s", readFile(t, m.child))
	}
}

// Every named list: a field typed stays the sensitivity's own while the
// product matches it, until Base is picked; a rename or removal on the
// product's page is carried into the sensitivity; one made outside the app
// stops the run, naming the item.
func TestSensitivityListItemsHeldRenamedRemoved(t *testing.T) {
	for _, c := range listFollows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := newListModel(t, c)
			m.edit(t, m.child, c.mine)
			own := m.run(t, m.child, c.out, false)
			product := string(readFile(t, m.base))
			// The product comes to say the same; another field is typed.
			m.edit(t, m.base, c.mine)
			d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
			// (With the keys that give it its meaning.)
			if h := d.HeldItems[m.key][c.mine.item]; !slices.ContainsFunc(h, func(x heldField) bool { return x.Field == c.mine.field }) ||
				len(h) != 1+len(assumptions.ItemKeys(m.key)[c.mine.field].All()) {
				t.Fatalf("held %v", d.HeldItems)
			}
			req := reqFrom(d, m.product)
			req.Values["basis_name"] = "again"
			if out := apiSaveDoc(t, m.s, req); out["saved"] != true {
				t.Fatal(out)
			}
			writeTestFile(t, m.base, product)
			if got := m.run(t, m.child, c.out, false); got != own {
				t.Errorf("a field typed did not stay the sensitivity's own: %v, was %v\n%s", got, own, readFile(t, m.child))
			}
			held := string(readFile(t, m.child))
			// Base picked for it while the product matches: gone.
			m.edit(t, m.base, c.mine)
			req = reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)
			req.ReleasedItems = map[string]itemFields{m.key: {c.mine.item: {c.mine.field: nil}}}
			if out := apiSaveDoc(t, m.s, req); out["saved"] != true || strings.Contains(string(readFile(t, m.child)), "by_name") {
				t.Errorf("Base picked, the field is still the file's own: %v\n%s", out, readFile(t, m.child))
			}
			writeTestFile(t, m.base, product)
			writeTestFile(t, m.child, held)
			// Renamed outside the app: the run stops and names the item.
			renamed := strings.Replace(product, "name: "+c.mine.item, "name: RENAMED", 1)
			if renamed == product {
				t.Fatal("the fixture has not the item")
			}
			writeTestFile(t, m.base, renamed)
			_, err := m.s.loadDoc(docLiability, m.child, m.product)
			if err == nil || !strings.Contains(uiErr(err), c.mine.item) || strings.Contains(uiErr(err), "by_name") {
				t.Errorf("renamed outside: %v", err)
			}
			writeTestFile(t, m.base, product)
			// Removed on the product's page.
			req = reqFrom(apiGetDoc(t, m.s, docLiability, m.base, m.product), m.product)
			items := req.Values[m.key].([]any)
			for i, it := range items {
				if expenseName(it) == c.mine.item {
					it.(map[string]any)["name"] = "RENAMED"
					req.Values[m.key] = items
					if out := apiSaveDoc(t, m.s, req); len(followedOf(out)) != 1 || !strings.Contains(string(readFile(t, m.child)), "name: RENAMED") {
						t.Errorf("rename not carried: %v\n%s", out, readFile(t, m.child))
					}
					req.Values[m.key] = append(items[:i:i], items[i+1:]...)
					if out := apiSaveDoc(t, m.s, req); len(followedOf(out)) != 1 || strings.Contains(string(readFile(t, m.child)), "RENAMED") {
						t.Errorf("removal not carried: %v\n%s", out, readFile(t, m.child))
					}
					break
				}
			}
		})
	}
}

// An income rider every policy holds has no name: a sensitivity's file gives
// only the keys changed, and the others follow the product.
func TestSensitivityOneIncomeRiderFollows(t *testing.T) {
	c := oneIncomeRider()
	m := newListModel(t, c)
	set := func(path, field string, v any) {
		t.Helper()
		req := reqFrom(apiGetDoc(t, m.s, docLiability, path, m.product), m.product)
		block, ok := req.Values[m.key].(map[string]any)
		if !ok {
			t.Fatalf("not one block: %v", req.Values[m.key])
		}
		block[field] = jsonRound(v)
		if req.Extends != "" {
			req.Overrides = append(req.Overrides, m.key)
		}
		if out := apiSaveDoc(t, m.s, req); out["saved"] != true {
			t.Fatal(out)
		}
	}
	set(m.child, "efficiency", 0.7)
	if text := string(readFile(t, m.child)); strings.Contains(text, "fee_pct") || strings.Contains(text, "~") || !strings.Contains(text, "efficiency: 0.7") {
		t.Fatalf("not only the key changed:\n%s", text)
	}
	before := m.run(t, m.child, c.out, false)
	set(m.base, "fee_pct", 0.05)
	got := m.run(t, m.child, c.out, false)
	set(m.base, "efficiency", 0.7)
	hand := filepath.Join(m.td, "sens", "one_by_hand.yaml")
	writeTestFile(t, hand, "format_version: 2\nextends: ../"+c.file+"\nbasis_name: hand\n")
	if want := m.run(t, hand, c.out, false); got != want || got == before {
		t.Errorf("runs %v, by hand %v (was %v)", got, want, before)
	}
	t.Logf("%s: %.2f, after the product's change %.2f", c.out, before, got)
}

// Part of a block inside an item (a rider's scale beside its table): the
// file gives that part alone, and the product's table still reaches it. A
// rider charged another way gives the way left as blank.
func TestSensitivityItemBlocksMergeByPart(t *testing.T) {
	c := listFollows[2]
	m := newListModel(t, c)
	rate := func(table string, scalar float64) any {
		return anyRule(map[string]any{"table": table, "scalar": scalar})
	}
	raw := string(readFile(t, filepath.Join(m.td, "riders", "adb_prem_per_1000.csv")))
	writeTestFile(t, filepath.Join(m.td, "riders", "other.csv"), strings.ReplaceAll(raw, ",0.", ",1."))
	const field = "premium_per_1000"
	m.edit(t, m.child, itemEdit{"ADB", field, rate("../riders/adb_prem_per_1000.csv", 1.5)})
	if text := string(readFile(t, m.child)); !strings.Contains(text, "- name: ADB\n      premium_per_1000: {scalar: 1.5}\n") {
		t.Fatalf("not the scale alone:\n%s", text)
	}
	before := m.run(t, m.child, c.out, false)
	m.edit(t, m.base, itemEdit{"ADB", field, rate("riders/other.csv", 1)})
	got := m.run(t, m.child, c.out, false)
	if want := m.run(t, m.byHand(t, "hand_part", itemEdit{"ADB", field, rate("riders/other.csv", 1.5)}), c.out, false); got != want || got == before {
		t.Errorf("runs %v, by hand %v (was %v)", got, want, before)
	}
	t.Logf("%s: %.2f, after the product's new table %.2f", c.out, before, got)

	share := []itemEdit{{"ADB", field, nil}, {"ADB", "premium_pct_of_base_premium", anyRule(0.2)}}
	m.edit(t, m.child, share...)
	if text := string(readFile(t, m.child)); !strings.Contains(text, "premium_per_1000: ~") || !strings.Contains(text, "premium_pct_of_base_premium: 0.2") {
		t.Fatalf("the way left is not blank:\n%s", text)
	}
	if got, want := m.run(t, m.child, c.out, false), m.run(t, m.byHand(t, "hand_share", share...), c.out, false); got != want {
		t.Errorf("charged another way runs %v, by hand %v", got, want)
	}
}

// change_by_name takes no Scale or Add inside an item and no key beside it,
// and an every-product file takes none.
func TestChangeByNameRefusals(t *testing.T) {
	m := newListModel(t, listFollows[0])
	head := string(readFile(t, m.child))
	for text, want := range map[string]string{
		"change_by_name: [{name: Renewal commission, inflation: {times: 1.1}}]":                             "an operator",
		"change_by_name: [{name: Renewal commission, inflation: 0.1}]\n    added: [{name: Bonus, rate: 1}]": "needs only",
	} {
		writeTestFile(t, m.child, head+"commissions:\n  items:\n    "+text+"\n")
		if _, err := assumptions.LoadBasis(m.child); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
	all := filepath.Join(m.td, "sens", "every.yaml")
	writeTestFile(t, all, "format_version: 2\ncommissions:\n  items:\n    change_by_name: [{name: Renewal commission, inflation: 0.1}]\n")
	sens := filepath.Join(m.td, "every_sens.yaml")
	writeTestFile(t, sens, "format_version: 2\nsensitivities:\n  - name: s\n    all_lines: sens/every.yaml\n")
	err := runner.Check(runner.Options{Projection: m.proj, Sensitivities: sens, Nonforfeiture: "none", Financials: "none", Log: io.Discard})
	if err == nil || !strings.Contains(err.Error(), "commissions.items takes a list") {
		t.Errorf("every product: %v", err)
	}
}

// paidLater is the commissions fixture with its first-year commission paid
// for more years, so that the in-force policies are charged it.
func paidLater(t *testing.T) listModel {
	t.Helper()
	m := newListModel(t, listFollows[0])
	m.edit(t, m.base, itemEdit{"First-year commission", "to_policy_year", 9})
	return m
}

// A number and the key that gives it its meaning are held together: the
// product then changes the key (and its own number with it), and the
// sensitivity runs its number on the key it was typed for, as by hand.
func TestSensitivityNumberKeepsItsMeaning(t *testing.T) {
	fees := func(on string, rate float64) []itemEdit {
		return []itemEdit{{"Maintenance per policy", "charged_on", on}, {"Maintenance per policy", "rate", anyRule(rate)}}
	}
	for _, c := range []struct {
		name    string
		list    int
		mine    []itemEdit
		product []itemEdit
		hand    []itemEdit // the sensitivity's number and keys
		want    []string
	}{
		{"commission of premium, then an amount per policy", 0, []itemEdit{{"First-year commission", "rate", anyRule(0.04)}},
			[]itemEdit{{"First-year commission", "charged_on", "per_policy"}, {"First-year commission", "rate", anyRule(25.0)}},
			[]itemEdit{{"First-year commission", "charged_on", "premium"}, {"First-year commission", "rate", anyRule(0.04)}},
			[]string{"charged_on: premium\n        rate: 0.04\n"}},
		{"expense per policy, then a share of premium", 1, fees("per_policy", 90)[1:], fees("premium", 0.02), fees("per_policy", 90),
			[]string{"counts_as: maintenance\n        charged_on: per_policy\n        rate: 90\n"}},
		{"cap, then another method", 3, []itemEdit{{"SP500_CAP", "cap_by_policy_year", anyRule([]any{0.03})}},
			[]itemEdit{{"SP500_CAP", "method", "participation"}, {"SP500_CAP", "participation", anyRule(0.5)}},
			[]itemEdit{{"SP500_CAP", "method", "cap"}, {"SP500_CAP", "cap_by_policy_year", anyRule([]any{0.03})}},
			[]string{"method: cap\n", "term_months: 12\n", "cap_by_policy_year: [0.03]\n"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := listFollows[c.list]
			m := newListModel(t, f)
			if c.list == 0 {
				m = paidLater(t)
			}
			m.edit(t, m.child, c.mine...)
			text := string(readFile(t, m.child))
			for _, w := range c.want {
				if !strings.Contains(text, w) {
					t.Errorf("not held with it (%q):\n%s", w, text)
				}
			}
			before := m.run(t, m.child, f.out, false)
			product := m.byHand(t, "product", c.product...)
			m.edit(t, m.base, c.product...)
			got, want := m.run(t, m.child, f.out, false), m.run(t, m.byHand(t, "hand", c.hand...), f.out, false)
			if now := m.run(t, product, f.out, false); got != want || got == now {
				t.Errorf("runs %.2f, by hand %.2f (the product %.2f)", got, want, now)
			}
			t.Logf("%s: %.2f, after the product's change %.2f, by hand %.2f", f.out, before, got, want)
		})
	}
}

// A rider's claim cost, with what it is per.
func TestSensitivityClaimCostKeepsItsBasis(t *testing.T) {
	m := newListModel(t, listFollows[2])
	raw := string(readFile(t, m.base))
	writeTestFile(t, m.base, raw+"  - name: WP\n    kind: claim_cost\n    benefit_basis: face\n    claim_cost_per_1000: {table: riders/adb_prem_per_1000.csv, scalar: 1}\n    premium_per_1000: {table: riders/adb_prem_per_1000.csv}\n    to_age: 65\n")
	points := filepath.Join(m.td, m.points)
	writeTestFile(t, points, regexp.MustCompile(`ADB[=:][0-9.]+`).ReplaceAllString(string(readFile(t, points)), "WP"))
	const out = "pv_rider_claims"
	cost := func(dir string, scalar float64) itemEdit {
		return itemEdit{"WP", "claim_cost_per_1000", anyRule(map[string]any{"table": dir + "riders/adb_prem_per_1000.csv", "scalar": scalar})}
	}
	basis := itemEdit{"WP", "benefit_basis", "annual_premium"}
	whole := string(readFile(t, m.child)) + "riders:\n  change_by_name:\n    - name: WP\n      kind: claim_cost\n      benefit_basis: face\n      claim_cost_per_1000: {table: ../riders/adb_prem_per_1000.csv, scalar: 1.5}\n"
	m.edit(t, m.child, cost("../", 1.5))
	part := string(readFile(t, m.child))
	if !strings.Contains(part, "benefit_basis: face") || !strings.Contains(part, "{scalar: 1.5}") {
		t.Fatalf("not held with its basis:\n%s", part)
	}
	before := m.run(t, m.child, out, false)
	m.edit(t, m.base, basis)
	// The table is still the product's: part of the number, so it stops.
	if _, err := assumptions.LoadBasis(m.child); err == nil || !strings.Contains(uiErr(err), `the rider "WP"`) || !strings.Contains(uiErr(err), "give all of it") || strings.Contains(uiErr(err), "_") {
		t.Errorf("part of a number under another basis: %v", err)
	}
	// All of it given: it runs on the basis held.
	writeTestFile(t, m.child, whole)
	got := m.run(t, m.child, out, false)
	if want := m.run(t, m.byHand(t, "hand", cost("", 1.5), itemEdit{"WP", "benefit_basis", "face"}), out, false); got != want || got != before {
		t.Errorf("runs %v, by hand %v (was %v)", got, want, before)
	}
}

// Rows left on Base under a key the product changes stop the run, in words
// that name the item and say what to do; the page still opens, and Base on
// the number, or every row typed, repairs it.
func TestSensitivityMixedNumberStops(t *testing.T) {
	c := listFollows[0]
	m := paidLater(t)
	const item, rate = "First-year commission", "rate"
	m.edit(t, m.base, itemEdit{item, rate, bySex(0.3, 0.2, 0.1)})
	m.edit(t, m.child, itemEdit{item, rate, bySex(0.04, 0.2, 0.1)})
	saved := string(readFile(t, m.child))
	if !strings.Contains(saved, "from_base") || !strings.Contains(saved, "charged_on: premium") {
		t.Fatal(saved)
	}
	product := []itemEdit{{item, "charged_on", "per_policy"}, {item, rate, bySex(30.0, 20.0, 10.0)}}
	m.edit(t, m.base, product...)
	_, err := assumptions.LoadBasis(m.child)
	if err == nil {
		t.Fatal("a share of premium beside an amount per policy runs")
	}
	if said := uiErr(err); !strings.Contains(said, `the commission "First-year commission"`) || !strings.Contains(said, "Charged on") || !strings.Contains(said, "Pick Base on") || strings.Contains(said, "_") || strings.Contains(said, ".yaml") {
		t.Errorf("said as %q", said)
	}
	open := func() (docReq, map[string]any) {
		t.Helper()
		d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
		if len(d.Errors) == 0 {
			t.Error("the page does not say it")
		}
		req := reqFrom(d, m.product)
		return req, req.Values[m.key].([]any)[0].(map[string]any)
	}
	// Base on the number lets go of what it is charged on.
	req, it := open()
	it[rate] = jsonRound(bySex(30.0, 20.0, 10.0))
	req.ReleasedItems = map[string]itemFields{m.key: {item: {rate: nil}}}
	out := apiSaveDoc(t, m.s, req)
	if out["saved"] != true || strings.Contains(string(readFile(t, m.child)), "by_name") || out["base_updates"] == nil {
		t.Errorf("Base on the number: %v\n%s", out, readFile(t, m.child))
	}
	if got, want := m.run(t, m.child, c.out, false), m.run(t, m.byHand(t, "hand"), c.out, false); got != want {
		t.Errorf("Base on the number runs %v, the product %v", got, want)
	}
	// Every row typed: the number is the sensitivity's, on the key held.
	writeTestFile(t, m.child, saved)
	req, it = open()
	it[rate] = jsonRound(bySex(0.04, 0.05, 0.06))
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || out["ok"] != true {
		t.Fatal(out)
	}
	if got, want := m.run(t, m.child, c.out, false), m.run(t, m.byHand(t, "hand2", itemEdit{item, "charged_on", "premium"}, itemEdit{item, rate, bySex(0.04, 0.05, 0.06)}), c.out, false); got != want {
		t.Errorf("all of it typed runs %v, by hand %v\n%s", got, want, readFile(t, m.child))
	}
}

// The other way round: a key changed holds the numbers it gives a meaning
// to; Base on it lets go of them.
func TestSensitivityKeyHoldsItsNumbers(t *testing.T) {
	c := listFollows[0]
	m := paidLater(t)
	const item = "First-year commission"
	key := itemEdit{item, "charged_on", "per_1000_face"}
	m.edit(t, m.child, key)
	text := string(readFile(t, m.child))
	if !strings.Contains(text, "charged_on: per_1000_face\n        rate:\n          - {plan: ESP10, value: 0.04}\n          - {value: 0.4}\n") {
		t.Fatalf("the rate is not held whole:\n%s", text)
	}
	before := m.run(t, m.child, c.out, false)
	m.edit(t, m.base, itemEdit{item, "rate", anyRule(0.7)})
	if got := m.run(t, m.child, c.out, false); got != before {
		t.Errorf("the product's rate reached it: %v, was %v", got, before)
	}
	d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
	req := reqFrom(d, m.product)
	req.Values[m.key].([]any)[0].(map[string]any)["charged_on"] = "premium"
	req.ReleasedItems = map[string]itemFields{m.key: {item: {"charged_on": nil}}}
	req.Values[m.key].([]any)[0].(map[string]any)["rate"] = jsonRound(anyRule(0.7))
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || strings.Contains(string(readFile(t, m.child)), "by_name") {
		t.Errorf("Base on the key: %v\n%s", out, readFile(t, m.child))
	}
}

// One rate for a rate by policy year: the way left is on its blank, and a
// blank over a field the product no longer gives changes nothing.
func TestSensitivityRateToRateByYear(t *testing.T) {
	c := listFollows[0]
	m := paidLater(t)
	const item = "First-year commission"
	years := []itemEdit{{item, "rate", nil}, {item, "rate_by_policy_year", anyRule([]any{0.3, 0.1})}}
	m.edit(t, m.child, years...)
	if text := string(readFile(t, m.child)); !strings.Contains(text, "rate: ~\n") || !strings.Contains(text, "rate_by_policy_year: [0.3, 0.1]\n") {
		t.Fatalf("saved:\n%s", text)
	}
	want := m.run(t, m.byHand(t, "hand", years...), c.out, false)
	if got := m.run(t, m.child, c.out, false); got != want {
		t.Errorf("runs %v, by hand %v", got, want)
	}
	m.edit(t, m.base, itemEdit{item, "rate", nil}, itemEdit{item, "rate_by_policy_year", anyRule([]any{0.5})})
	if got := m.run(t, m.child, c.out, false); got != want {
		t.Errorf("over a product with no rate it runs %v, by hand %v", got, want)
	}
}

// The fee of the one income rider alone changed: what it is charged on, which
// the product leaves out, is held with it (as blank) and kept by later saves,
// so the product's later choice of base does not reprice it.
func TestSensitivityOneIncomeRiderFeeKeepsItsBase(t *testing.T) {
	c := oneIncomeRider()
	m := newListModel(t, c)
	set := func(path, field string, v any) { t.Helper(); m.setBlock(t, path, field, v) }
	held := func(when string) {
		t.Helper()
		if text := string(readFile(t, m.child)); !strings.Contains(text, "fee_pct: 0.03") || !strings.Contains(text, "fee_base: ~") {
			t.Fatalf("%s: the fee and its base are not both held:\n%s", when, text)
		}
	}
	set(m.child, "fee_pct", 0.03)
	held("saved")
	before := m.run(t, m.child, c.out, false)
	set(m.child, "", nil)
	held("saved again")
	set(m.child, "efficiency", 0.9)
	held("saved with another edit")
	set(m.base, "fee_base", "account_value")
	held("the product changed")
	if got := m.run(t, m.child, c.out, false); got != before {
		t.Errorf("runs %v, was %v before the product's base changed", got, before)
	}
	set(m.child, "", nil)
	held("saved after the product's change")
	set(m.base, "fee_pct", 0.03)
	hand := filepath.Join(m.td, "sens", "fee_by_hand.yaml")
	writeTestFile(t, hand, "format_version: 2\nextends: ../"+c.file+"\nbasis_name: hand\n")
	if other := m.run(t, hand, c.out, false); other == before {
		t.Errorf("the base of the fee moves nothing here: %v", other)
	}
}

// setBlock saves the one income rider with one setting changed (none for "").
func (m listModel) setBlock(t *testing.T, path, field string, v any) {
	t.Helper()
	req := reqFrom(apiGetDoc(t, m.s, docLiability, path, m.product), m.product)
	if field != "" {
		req.Values[m.key].(map[string]any)[field] = jsonRound(v)
	}
	if req.Extends != "" {
		req.Overrides = append(req.Overrides, m.key)
	}
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true {
		t.Fatal(out)
	}
}

// The same where the product states what the fee is charged on and the file
// already changes the rider: the base held with the fee equals the product's,
// and the save does not take it out as inherited.
func TestSensitivityOneIncomeRiderFeeHoldsStatedBase(t *testing.T) {
	c := oneIncomeRider()
	m := newListModel(t, c)
	m.setBlock(t, m.base, "fee_base", "account_value")
	// The block is in the file the session finds, not made in it.
	writeTestFile(t, m.child, string(readFile(t, m.child))+"account_value:\n  contract:\n    glwb:\n      efficiency: 0.7\n")
	m.setBlock(t, m.child, "fee_pct", 0.03)
	if text := string(readFile(t, m.child)); !strings.Contains(text, "fee_pct: 0.03") || !strings.Contains(text, "fee_base: account_value") {
		t.Fatalf("the fee and its base are not both held:\n%s", text)
	}
	before := m.run(t, m.child, c.out, false)
	m.setBlock(t, m.base, "fee_base", "benefit_base")
	if got := m.run(t, m.child, c.out, false); got != before {
		t.Errorf("runs %v, was %v before the product's base changed", got, before)
	}
}

// A block with no name merges key by key: a column in the place of the
// product's table takes the table away, and the file loads.
func TestSensitivityOneIncomeRiderSources(t *testing.T) {
	c := oneIncomeRider()
	m := newListModel(t, c)
	layout := filepath.Join(m.td, "inforce", c.layout)
	writeTestFile(t, layout, string(readFile(t, layout))+"attributes:\n  bonus_rate: {column: withdrawal}\n")
	points := filepath.Join(m.td, c.points)
	rows := strings.Split(strings.TrimSpace(string(readFile(t, points))), "\n")
	for i := range rows {
		rows[i] += map[bool]string{true: ",withdrawal", false: ",0.04"}[i == 0]
	}
	writeTestFile(t, points, strings.Join(rows, "\n")+"\n")
	writeTestFile(t, filepath.Join(m.td, "bonus.csv"), "plan_code,value\nSPDA7,0.02\nSPDA5,0.03\n")
	raw := string(readFile(t, m.base))
	writeTestFile(t, m.base, strings.Replace(raw, "      ratchet: annual\n", "      ratchet: annual\n      benefit_base_bonus_pct: {from_table: bonus.csv}\n", 1))
	req := reqFrom(apiGetDoc(t, m.s, docLiability, m.child, m.product), m.product)
	req.Values[m.key].(map[string]any)["benefit_base_bonus_pct"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_inforce": "bonus_rate"}}}
	req.Overrides = append(req.Overrides, m.key)
	out := apiSaveDoc(t, m.s, req)
	text := string(readFile(t, m.child))
	if out["saved"] != true || !strings.Contains(text, "from_inforce: bonus_rate") || !strings.Contains(text, "from_table: ~") {
		t.Fatalf("%v\n%s", out, text)
	}
	if m.run(t, m.child, c.out, false) == 0 {
		t.Error("it runs to nothing")
	}
	if d := apiGetDoc(t, m.s, docLiability, m.child, m.product); len(d.HeldItems[m.key][""]) != 1 {
		t.Errorf("held %v", d.HeldItems)
	}
}

// A save that edits another input leaves an earlier version's list as it is
// written, comments and all, and its results where they were: also when the
// product changes, before the page opens or while it is open.
func TestSensitivityUneditedOldListKept(t *testing.T) {
	block := func(raw string) string {
		_, b, _ := strings.Cut(raw, "    glwb:\n")
		return "account_value:\n  contract:\n    glwb:\n      # my rider\n" + strings.Replace(b, "fee_pct: 0.0100", "fee_pct: 0.0200   # mine", 1)
	}
	section := func(key string) func(string) string {
		return func(raw string) string {
			lines := strings.Split(raw[strings.Index(raw, "\n"+key+":\n")+1:], "\n")
			out := []string{lines[0], "  # my copy"}
			for _, l := range lines[1:] {
				if l != "" && l[0] != ' ' && l[0] != '#' {
					break
				}
				out = append(out, l)
			}
			return strings.Join(out, "\n") + "\n"
		}
	}
	add := func(line string) func(string) string {
		return func(raw string) string { return strings.TrimRight(raw, "\n") + "\n" + line + "\n" }
	}
	put := func(a, b string) func(string) string {
		return func(raw string) string { return strings.Replace(raw, a, b, 1) }
	}
	later := put("- name: Maintenance per policy", "- name: Maintenance per policy\n      to_policy_year: 9")
	for _, c := range []struct {
		name    string
		list    listFollow
		own     func(raw string) string
		product func(raw string) string
	}{
		{"a rider's block, a key the product adds that its fee depends on", oneIncomeRider(), block, add("      fee_base: account_value")},
		{"a rider's block, another key the product adds", oneIncomeRider(), block, add("      benefit_base_bonus_pct: 0.02")},
		{"a rider's block, a number the product changes", oneIncomeRider(), block, put("fee_pct: 0.0100", "fee_pct: 0.0300")},
		{"one changed expense", listFollows[1], func(string) string {
			return "expenses:\n  items:\n    replace_by_name:\n      # mine\n      - {name: Acquisition per policy, counts_as: acquisition, charged_on: per_policy, rate: 250.0}\n"
		}, later},
		{"every expense", listFollows[1], section("expenses"), later},
	} {
		for _, open := range []bool{false, true} {
			t.Run(c.name+map[bool]string{true: ", page open"}[open], func(t *testing.T) {
				t.Parallel()
				m := newListModel(t, c.list)
				raw := string(readFile(t, m.base))
				old := "format_version: 2\nextends: ../" + c.list.file + "\nbasis_name: act461\n\n" + c.own(raw)
				writeTestFile(t, m.child, old)
				change := func() {
					now := c.product(raw)
					if now == raw {
						t.Fatal("the product did not change")
					}
					writeTestFile(t, m.base, now)
				}
				if !open {
					change()
				}
				d := apiGetDoc(t, m.s, docLiability, m.child, m.product)
				req := reqFrom(d, m.product)
				req.OpenedBase = map[string]any{m.key: d.BaseValues[m.key]}
				if open {
					change()
				}
				before := m.run(t, m.child, m.out, false)
				req.Values["basis_name"], req.Overrides = "renamed", append(req.Overrides, "basis_name")
				if out := apiSaveDoc(t, m.s, req); out["saved"] != true {
					t.Fatal(out)
				}
				if got, want := string(readFile(t, m.child)), strings.Replace(old, "basis_name: act461", "basis_name: renamed", 1); got != want {
					t.Errorf("the list was written again:\n%s", got)
				}
				if got := m.run(t, m.child, m.out, false); got != before {
					t.Errorf("runs %v, was %v", got, before)
				}
			})
		}
	}
}

// A change that names an item and changes nothing in it goes with the next
// save that edits the list.
func TestSensitivityEmptyChangeDropped(t *testing.T) {
	m := newListModel(t, listFollows[0])
	head := string(readFile(t, m.child))
	writeTestFile(t, m.child, head+"commissions:\n  items:\n    change_by_name:\n      - name: Renewal commission\n")
	m.edit(t, m.child, m.mine)
	if text := string(readFile(t, m.child)); strings.Contains(text, "Renewal commission") || !strings.Contains(text, "First-year commission") {
		t.Errorf("the empty change is kept:\n%s", text)
	}
}

// A change to an item the product no longer has, or has twice, is given
// another item or dropped from the page, for every list. Nothing else in the
// file moves.
func TestSensitivityLostItemRepair(t *testing.T) {
	ask := func(t *testing.T, m listModel) *lostItem {
		t.Helper()
		v, err := m.s.lostItemOf(httptest.NewRequest("GET", "/api/sensitivities/lost-item?path="+url.QueryEscape(m.child), nil))
		if err != nil {
			t.Fatal(err)
		}
		return v.(map[string]any)["lost"].(*lostItem)
	}
	repair := func(t *testing.T, m listModel, l *lostItem, to string) map[string]any {
		t.Helper()
		return sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.repairLostItem }, m.s, lostItemReq{m.child, l.Key, l.Name, l.Item, to})
	}
	for _, c := range listFollows {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			m := newListModel(t, c)
			m.edit(t, m.child, c.mine)
			kept := string(readFile(t, m.child))
			if l := ask(t, m); l != nil {
				t.Fatalf("nothing is lost: %+v", l)
			}
			broken := strings.Replace(kept, "name: "+c.mine.item+"\n", "name: Gone\n", 1)
			if broken == kept {
				t.Fatalf("no change to %s:\n%s", c.mine.item, kept)
			}
			writeTestFile(t, m.child, broken)
			l := ask(t, m)
			_, noun := listNoun(c.key)
			if l == nil || l.Name != "Gone" || l.Noun != noun || !strings.Contains(l.Text, noun) || !slices.Contains(l.Names, c.mine.item) {
				t.Fatalf("lost %+v", l)
			}
			if out := repair(t, m, l, "Not an item"); out["ok"] == true || string(readFile(t, m.child)) != broken {
				t.Fatalf("given an item the product does not have: %v", out)
			}
			if out := repair(t, m, l, c.mine.item); out["ok"] != true || string(readFile(t, m.child)) != kept {
				t.Fatalf("%v\n%s", out, readFile(t, m.child))
			}
			writeTestFile(t, m.child, broken)
			if out := repair(t, m, l, ""); out["ok"] != true {
				t.Fatal(out)
			}
			if text := string(readFile(t, m.child)); strings.Contains(text, "Gone") || ask(t, m) != nil || m.run(t, m.child, c.out, false) == 0 {
				t.Errorf("not dropped:\n%s", text)
			}
		})
	}
}

// Every named list has its own words, and none falls to the plain one.
func TestListNouns(t *testing.T) {
	want := map[string]string{
		"expenses.items": "an expense", "commissions.items": "a commission", "riders": "a rider",
		"fixed_indexed_annuity.strategies": "an index strategy", "indexed_universal_life.strategies": "an index strategy",
		"universal_life.secondary_guarantees": "a secondary guarantee", "indexed_universal_life.secondary_guarantees": "a secondary guarantee",
		"account_value.contract.glwb": "a lifetime income rider", "fixed_indexed_annuity.contract.glwb": "a lifetime income rider",
	}
	for _, key := range assumptions.NamedLists {
		if a, noun := listNoun(key); a+" "+noun != want[key] || want[key] == "" {
			t.Errorf("%s: %s %s, want %q", key, a, noun, want[key])
		}
	}
	if _, noun := listNoun("a.list.no.one.declared"); noun != "item" {
		t.Errorf("an unknown list's items are called %q", noun)
	}
}

// The lists changed by name (assumptions.NamedLists) are the schema's lists
// whose items have a name.
func TestNamedListsMatchSchema(t *testing.T) {
	var named []string
	for _, f := range liabilitySchema().Fields {
		if f.Kind == kindVItemList && slices.ContainsFunc(f.Item, func(g assumptionField) bool { return g.Key == "name" }) {
			named = append(named, f.Key)
		}
	}
	slices.Sort(named)
	if want := slices.Sorted(slices.Values(assumptions.NamedLists)); len(named) < 9 || !slices.Equal(named, want) {
		t.Errorf("the schema's named lists:\n%v\nassumptions.NamedLists:\n%v", named, want)
	}
}
