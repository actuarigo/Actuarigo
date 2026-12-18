package runner

import (
	"bytes"
	"context"
	"encoding/csv"
	"math"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Each expense and commission item is a column of the policy detail and of
// the line's and the company's aggregate cash flows, after every other
// column: in a policy's detail the expense items add up to its expenses
// less premium tax and the commission items to its commissions; the
// company file holds both lines' items, each zero in the other line's rows.
func TestCostItemColumns(t *testing.T) {
	in := "../../testdata/golden/inputs/"
	o := Options{Projection: in + "projection_items.yaml", Nonforfeiture: "none", Financials: "none",
		Detail: "T10_M30_A,THREE_F40_B", Out: t.TempDir(), Workers: 1}
	if err := Check(o); err != nil {
		t.Fatal(err)
	}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"term_items/T10_M30_A_cashflows.csv", "iul_items/THREE_F40_B_cashflows.csv", "term_items/aggregate_cashflows.csv", "iul_items/aggregate_cashflows.csv"} {
		rows := readCSV(t, filepath.Join(o.Out, f))
		head := rows[0]
		items := head[len(withoutItems(head)):]
		if len(items) < 10 {
			t.Fatalf("%s: item columns %v", f, items)
		}
		exp, comm, tax, cs := colOf(t, head, "expenses"), colOf(t, head, "commissions"), colOf(t, head, "premium_tax"), len(head)-len(items)
		for _, r := range rows[1:] {
			e, c := 0.0, 0.0
			for j, name := range items {
				if strings.HasPrefix(name, "expense_") {
					e += fnum(t, r[cs+j])
				} else {
					c += fnum(t, r[cs+j])
				}
			}
			if want := fnum(t, r[exp]) - fnum(t, r[tax]); math.Abs(e-want) > 1e-5*math.Max(1, math.Abs(want)) {
				t.Fatalf("%s month %s: expense items %v, expenses less tax %v", f, r[1], e, want)
			}
			if want := fnum(t, r[comm]); math.Abs(c-want) > 1e-5*math.Max(1, math.Abs(want)) {
				t.Fatalf("%s month %s: commission items %v, commissions %v", f, r[1], c, want)
			}
		}
	}
	company := readCSV(t, filepath.Join(o.Out, "aggregate_cashflows.csv"))
	head := company[0]
	for _, c := range []struct{ name, group, other string }{
		{"expense_premiums_paid_to_date", "term_items", "iul_items"},
		{"commission_indexed_trail", "iul_items", "term_items"},
	} {
		j := slices.Index(head, c.name)
		if j < 0 {
			t.Fatalf("company file: no column %s in %v", c.name, head)
		}
		seen := false
		for _, r := range company[1:] {
			switch r[0] {
			case c.other:
				if fnum(t, r[j]) != 0 {
					t.Fatalf("company file: %s is %s in %s's rows", c.name, r[j], c.other)
				}
			case c.group:
				seen = seen || fnum(t, r[j]) != 0
			}
		}
		if !seen {
			t.Errorf("company file: %s is 0 in every %s row", c.name, c.group)
		}
	}
}

// itemColumn reports whether a heading is an expense or commission item's
// column (costitem_output.go), not one of the standard columns sharing its
// prefix.
func itemColumn(name string) bool {
	switch name {
	case "commission_chargebacks", "commission_base_per_policy":
		return false
	}
	return strings.HasPrefix(name, "expense_") || strings.HasPrefix(name, "commission_") || strings.HasPrefix(name, "item_")
}

// withoutItems is a header without its trailing item columns: the columns a
// file had before the items had columns.
func withoutItems(head []string) []string {
	n := len(head)
	for n > 0 && itemColumn(head[n-1]) {
		n--
	}
	return head[:n]
}

// withoutItemColumns is a CSV file's bytes with its trailing item columns
// dropped from the header and from every row as long: the file as written
// before the items had columns. A file without them is returned as is.
func withoutItemColumns(raw []byte) []byte {
	r := csv.NewReader(bytes.NewReader(raw))
	r.FieldsPerRecord = -1
	rows, err := r.ReadAll()
	if err != nil || len(rows) == 0 {
		return raw
	}
	width := len(rows[0])
	keep := len(withoutItems(rows[0]))
	if keep == width {
		return raw
	}
	var out bytes.Buffer
	w := csv.NewWriter(&out)
	for _, row := range rows {
		if len(row) == width {
			row = row[:keep]
		}
		_ = w.Write(row)
	}
	w.Flush()
	return out.Bytes()
}

// withoutItemRows is a read CSV's rows without its trailing item columns
// (withoutItems): the file before the items had columns.
func withoutItemRows(rows [][]string) [][]string {
	if len(rows) == 0 {
		return rows
	}
	width, keep := len(rows[0]), len(withoutItems(rows[0]))
	out := make([][]string, len(rows))
	for i, r := range rows {
		if len(r) == width {
			r = r[:keep]
		}
		out[i] = r
	}
	return out
}
