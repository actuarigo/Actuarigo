package projection

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// newSalesParent is an in-force line for the linked lines below.
const newSalesParent = "  - name: fda\n    product: fda\n    inforce: in.csv\n    inforce_layout: layout.yaml\n    assumptions: a.yaml\n    reserve_method: pv_cash_flows\n    reinsurance: re.yaml\n"

func loadLines(t *testing.T, lines string) (Settings, error) {
	t.Helper()
	p := filepath.Join(t.TempDir(), "p.yaml")
	if err := os.WriteFile(p, []byte(linesHeader+"lines_of_business:\n"+lines), 0o644); err != nil {
		t.Fatal(err)
	}
	return LoadSettings(p)
}

// The three kinds of line: a linked line takes its parent's product,
// layout, bases and treaties, and its assumptions when it gives none; a
// new-sales-only line has no in-force file.
func TestNewSalesLines(t *testing.T) {
	s, err := loadLines(t, newSalesParent+
		"  - name: fda_new_sales\n    new_sales_of: fda\n    new_business: nb.yaml\n"+
		"  - name: fda_2027\n    new_sales_of: fda\n    new_business: nb27.yaml\n    assumptions: a27.yaml\n    reserve_method: account_value\n"+
		"  - name: spda_2028\n    product: fda\n    new_business: nb28.yaml\n    assumptions: a28.yaml\n")
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Lines) != 4 {
		t.Fatalf("lines %+v", s.Lines)
	}
	p, ns, ns27, so := s.Lines[0], s.Lines[1], s.Lines[2], s.Lines[3]
	if p.SalesOnly() || !ns.SalesOnly() || !ns27.SalesOnly() || !so.SalesOnly() {
		t.Errorf("SalesOnly: %v %v %v %v", p.SalesOnly(), ns.SalesOnly(), ns27.SalesOnly(), so.SalesOnly())
	}
	if ns.NewSalesOf != "fda" || ns.Product != "fda" || ns.InforceLayout != p.InforceLayout || ns.Assumptions != p.Assumptions || ns.Reserve != p.Reserve ||
		!reflect.DeepEqual(ns.Reinsurance, p.Reinsurance) || ns.Inforce != "" || ns.Ledger != "" {
		t.Errorf("linked line %+v, parent %+v", ns, p)
	}
	if ns27.Reserve.Method != "account_value" || filepath.Base(ns27.Assumptions) != "a27.yaml" {
		t.Errorf("linked line's own keys: %+v", ns27)
	}
	if so.NewSalesOf != "" || so.InforceLayout != "" || so.Product != "fda" || filepath.Base(so.NewBusiness) != "nb28.yaml" {
		t.Errorf("new-sales-only line %+v", so)
	}
}

// Each load error of the new kinds, one case each.
func TestNewSalesLinesRejected(t *testing.T) {
	linked := func(extra string) string {
		return newSalesParent + "  - name: ns\n    new_sales_of: fda\n    new_business: nb.yaml\n" + extra
	}
	cases := map[string]struct{ lines, want string }{
		"parent missing": {"  - name: ns\n    new_sales_of: nope\n    new_business: nb.yaml\n", "new_sales_of names nope, which is not a line of this projection"},
		"parent linked": {linked("  - name: ns2\n    new_sales_of: ns\n    new_business: nb.yaml\n"),
			"new_sales_of names ns, which is itself a linked new-sales line (of fda)"},
		"parent sales only": {"  - name: so\n    product: fda\n    new_business: nb.yaml\n    assumptions: a.yaml\n  - name: ns\n    new_sales_of: so\n    new_business: nb.yaml\n",
			"which is a new-sales-only line"},
		"linked product":         {linked("    product: fda\n"), "product is not allowed on a linked new-sales line: it comes from the parent, fda"},
		"linked inforce":         {linked("    inforce: x.csv\n"), "inforce is not allowed on a linked new-sales line"},
		"linked inforce_layout":  {linked("    inforce_layout: l.yaml\n"), "inforce_layout is not allowed on a linked new-sales line"},
		"linked ledger":          {linked("    ledger: l.csv\n"), "ledger is not allowed on a linked new-sales line"},
		"linked keep_records":    {linked("    keep_records: [{field: plan_code, in: [A]}]\n"), "keep_records is not allowed on a linked new-sales line"},
		"linked reinsurance":     {linked("    reinsurance: re.yaml\n"), "reinsurance is not allowed on a linked new-sales line"},
		"linked no plan":         {newSalesParent + "  - name: ns\n    new_sales_of: fda\n", "lines_of_business[1].new_business"},
		"sales only no plan":     {"  - name: so\n    product: fda\n    assumptions: a.yaml\n", "lines_of_business[0].inforce"},
		"sales only ledger":      {"  - name: so\n    product: fda\n    new_business: nb.yaml\n    assumptions: a.yaml\n    ledger: l.csv\n", "ledger is not allowed on a new-sales-only line"},
		"sales only keep":        {"  - name: so\n    product: fda\n    new_business: nb.yaml\n    assumptions: a.yaml\n    keep_records: [{field: plan_code, in: [A]}]\n", "keep_records is not allowed on a new-sales-only line"},
		"sales only assumptions": {"  - name: so\n    product: fda\n    new_business: nb.yaml\n", "lines_of_business[0].assumptions"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := loadLines(t, c.lines); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("err = %v, want %q", err, c.want)
			}
		})
	}
}
