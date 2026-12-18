package runner

// Expense and commission item output: one column per item of a line's
// expenses and commissions lists (projection/expenseitems.go), the item's
// amount by month, named expense_<name> and commission_<name> (the name
// lowercased, each run of other characters one _: assumptions.CostItem's
// Column), after every other column:
//
//	aggregate_cashflows.csv  one column per item of the file's lines (the
//	                         union by name, in the order first met)
//	<id>_cashflows.csv       one column per item of the policy's line
//
// A line's items are in its totals already (expenses, commissions); the
// columns only split them. A file with no line with items has none.

import (
	"github.com/actuarigo/actuarigo/projection"
)

// costItemColumns are the item columns of a file; nil when it holds no
// line with items. A group without an item has zeros in its column.
func costItemColumns(table outTable, o *outCtx) func(int) []string {
	switch table {
	case outCashFlows:
		var names []string
		at := map[string]int{}
		keys := o.res.GroupKeys()
		for _, k := range keys {
			for _, c := range o.res.Groups[k].Items {
				if _, ok := at[c.Name]; !ok {
					at[c.Name] = len(names)
					names = append(names, c.Name)
				}
			}
		}
		if len(names) == 0 {
			return nil
		}
		// where[g][i] is group g's column of name i; -1 when it has none.
		where := make(map[*projection.Aggregate][]int, len(keys))
		for _, k := range keys {
			g := o.res.Groups[k]
			w := make([]int, len(names))
			for i := range w {
				w[i] = -1
			}
			for j, c := range g.Items {
				w[at[c.Name]] = j
			}
			where[g] = w
		}
		header := o.appendNamedColumns(nil, "item_", names...)
		return perMonth(o.res, o.months, header, func(g *projection.Aggregate, t int) []string {
			out := make([]string, len(names))
			for i, j := range where[g] {
				x := 0.0
				if j >= 0 && t < len(g.Items[j].Amount) {
					x = g.Items[j].Amount[t]
				}
				out[i] = ff6(x)
			}
			return out
		})
	case outDetail:
		items := o.flows.Items
		if len(items) == 0 {
			return nil
		}
		names := make([]string, len(items))
		for i := range items {
			names[i] = items[i].Name
		}
		return detail(o.flows, o.appendNamedColumns(nil, "item_", names...), func(f *projection.CashFlows, t int) []string {
			out := make([]string, len(f.Items))
			for i := range f.Items {
				out[i] = ff10(f.Items[i].Amount[t])
			}
			return out
		})
	}
	return nil
}
