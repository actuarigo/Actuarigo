package period

import (
	"fmt"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"slices"
	"strings"
)

func BuildResultDetails(pl *plan.Plan, nodes []NodeReadback, aliases map[string]string) []DisplayResultDetail {
	out := []DisplayResultDetail{}
	for _, node := range nodes {
		id := node.ID
		if !strings.HasPrefix(id, pl.Regime+"/") {
			for alias, to := range aliases {
				if to == id && strings.HasPrefix(alias, pl.Regime+"/") {
					id = alias
					break
				}
			}
		}
		st := Declaration([]*plan.Plan{pl}, id)
		label := node.ID
		if st != nil && st.Label != "" {
			label = st.Label
		}
		member, level := "", ""
		if len(node.Scalars) > 0 {
			member, level = node.Scalars[0].Owner, node.Scalars[0].Level
		}
		base := DisplayResultDetail{Label: label, Member: member, Level: level, Node: node.ID, Notes: node.Notes, Stress: st != nil && st.Run != nil && len(st.Run.Stresses) > 0}
		if table := node.Scenarios; table != nil {
			binding := slices.Index(table.Columns, "binding")
			primary := -1
			for i, name := range table.Columns {
				if name != "binding" {
					primary = i
					break
				}
			}
			if primary >= 0 {
				detail := base
				detail.Kind = "scenarios"
				detail.Table = &DisplayScenarioTable{Rows: []DisplayScenarioRow{}, Summary: table.Note}
				for _, r := range table.Rows {
					if primary < len(r.Values) {
						detail.Table.Rows = append(detail.Table.Rows, DisplayScenarioRow{Number: r.Scenario, Name: r.Name, Value: r.Values[primary], Binding: binding >= 0 && binding < len(r.Values) && r.Values[binding] != 0})
					}
				}
				out = append(out, detail)
			}
		}
		if st != nil && st.Derived != nil && st.Derived.Fn == "cost_of_capital" {
			detail := base
			detail.Kind = "cost_of_capital"
			detail.Readback = node.CostOfCapitalReadback
			detail.Parts = map[string][]DisplayPathValue{}
			rows := func(path []float64) []DisplayPathValue {
				out := []DisplayPathValue{}
				for year, value := range path {
					row := DisplayPathValue{Year: year, Value: value, Label: fmt.Sprintf("Year %d", year)}
					if node.PathMonths != nil && len(node.PathMonths) == len(path) {
						month := node.PathMonths[year]
						row.Month = &month
						row.Label = fmt.Sprintf("Month %d", month)
					}
					out = append(out, row)
				}
				return out
			}
			if node.Path != nil {
				detail.Parts["path.csv"] = rows(node.Path)
			}
			for name, path := range node.Parts {
				detail.Parts[name] = rows(path)
			}
			out = append(out, detail)
		}
		for _, scalar := range node.Scalars {
			if strings.HasSuffix(scalar.Name, ".excluded_assets") && scalar.Value != 0 {
				detail := base
				detail.Kind = "excluded"
				detail.Member = scalar.Owner
				detail.Text = fmt.Sprintf("Excluded from %s: %g", label, scalar.Value)
				out = append(out, detail)
			}
			if (strings.HasSuffix(scalar.Name, ".deficit") || (st != nil && st.Compose != nil && st.Compose.Fn == "standalone_deficits")) && scalar.Value > 0 {
				detail := base
				detail.Kind = "deficit"
				detail.Member = scalar.Owner
				detail.Text = fmt.Sprintf("Deficit: required assets exceed the segment by %g. The entity total excludes this deficit (no offset).", scalar.Value)
				out = append(out, detail)
			}
		}
	}
	return out
}
