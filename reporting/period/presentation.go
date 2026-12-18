package period

// Existing presentation extraction; computations remain the engine's retained evidence.
import (
	"fmt"
	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"slices"
	"strconv"
	"strings"
)

type ReportingScalar = rungraph.Scalar

func Stage(kind string) string {
	return map[string]string{plan.KindSnapshot: "Snapshot", plan.KindRun: "Runs", plan.KindDerived: "Derived", plan.KindCompose: "Compose", plan.KindBalances: "Balances"}[kind]
}

func Declaration(plans []*plan.Plan, id string) *plan.Step {
	parts := strings.Split(id, "/")
	if len(parts) > 3 && parts[0] == "aoc" {
		parts = parts[3:]
	}
	if len(parts) < 2 {
		return nil
	}
	var exact, expanded *plan.Step
	longest := -1
	var visit func(*plan.Plan, string)
	visit = func(p *plan.Plan, prefix string) {
		for i := range p.Steps {
			st := &p.Steps[i]
			key := prefix + st.ID
			if key == parts[1] {
				exact = st
			}
			if strings.HasPrefix(parts[1], key+".") && len(key) > longest {
				expanded, longest = st, len(key)
			}
			if st.Nested != nil && st.Nested.Loaded != nil {
				visit(st.Nested.Loaded, key+".")
			}
		}
	}
	for _, p := range plans {
		if p.Regime == parts[0] {
			visit(p, "")
		}
	}
	if exact != nil {
		return exact
	}
	if expanded != nil {
		return expanded
	}
	return nil
}

func ScenarioDisplay(node map[string]any) map[string]any {
	table, ok := node["scenarios"].(map[string]any)
	if !ok {
		return nil
	}
	columns, ok := table["columns"].([]string)
	if !ok {
		return nil
	}
	primary, binding := -1, slices.Index(columns, "binding")
	for i, column := range columns {
		if column != "binding" {
			primary = i
			break
		}
	}
	if primary < 0 {
		return nil
	}
	rows := []any{}
	for _, item := range table["rows"].([]any) {
		r := item.(map[string]any)
		values := r["values"].([]float64)
		if primary >= len(values) {
			continue
		}
		name, _ := r["name"].(string)
		rows = append(rows, map[string]any{"number": r["scenario"], "name": name, "value": values[primary], "binding": binding >= 0 && binding < len(values) && values[binding] != 0})
	}
	return map[string]any{"rows": rows, "summary": table["note"]}
}

func ResultDetails(pl *plan.Plan, nodes []map[string]any, aliases map[string]string) []any {
	details := []any{}
	for _, n := range nodes {
		id := n["id"].(string)
		declarationID := id
		if !strings.HasPrefix(id, pl.Regime+"/") {
			matches := []string{}
			for alias, target := range aliases {
				if target == id && strings.HasPrefix(alias, pl.Regime+"/") {
					matches = append(matches, alias)
				}
			}
			slices.Sort(matches)
			if len(matches) == 0 {
				continue
			}
			declarationID = matches[0]
		}
		st := Declaration([]*plan.Plan{pl}, declarationID)
		label := id
		if st != nil && st.Label != "" {
			label = st.Label
		}
		stress := st != nil && st.Run != nil && len(st.Run.Stresses) > 0
		scalars := n["scalars"].([]ReportingScalar)
		member := ""
		if len(scalars) > 0 {
			member = scalars[0].Owner
		}
		if scenarios := ScenarioDisplay(n); scenarios != nil {
			details = append(details, map[string]any{"stress": stress, "kind": "scenarios", "label": label, "member": member, "node": id, "table": scenarios, "notes": n["notes"]})
		}
		if st != nil && st.Derived != nil && st.Derived.Fn == "cost_of_capital" {
			details = append(details, map[string]any{"readback": n["cost_of_capital"], "kind": "cost_of_capital", "label": label, "member": member, "node": id, "notes": n["notes"], "parts": n["parts"]})
		}
		for _, scalar := range scalars {
			if strings.HasSuffix(scalar.Name, ".excluded_assets") && scalar.Value != 0 {
				details = append(details, map[string]any{"stress": stress, "kind": "excluded", "member": scalar.Owner, "node": id, "text": fmt.Sprintf("Excluded from %s: %g", label, scalar.Value)})
			}
			if (strings.HasSuffix(scalar.Name, ".deficit") || (st != nil && st.Compose != nil && st.Compose.Fn == "standalone_deficits")) && scalar.Value > 0 {
				details = append(details, map[string]any{"stress": stress, "kind": "deficit", "member": scalar.Owner, "node": id, "text": fmt.Sprintf("Deficit: required assets exceed the segment by %g. The entity total excludes this deficit (no offset).", scalar.Value)})
			}
		}
	}
	return details
}

// Complete a block's declared waterfall only with the compiler's proof that
// a missing component's gate is false. Nil is not a calculated zero.

func InactiveWaterfall(pl *plan.Plan, groups []any, inactive []compile.InactiveStep) []any {
	var total *plan.Step
	for i := range pl.Steps {
		st := &pl.Steps[i]
		if st.Compose != nil && st.Compose.Level == "block" && st.Compose.Fn == "sum" {
			total = st
		}
	}
	if total == nil {
		return groups
	}
	label := func(component string) string {
		for _, st := range pl.Steps {
			if st.ID == component && st.Label != "" {
				return st.Label
			}
		}
		for _, st := range pl.Steps {
			if st.Compose != nil && len(st.Of) == 1 && st.Of[0] == component && st.Label != "" {
				return st.Label
			}
		}
		return component
	}
	for _, item := range groups {
		group := item.(map[string]any)
		if group["level"] != "block" {
			continue
		}
		member := group["member"].(string)
		rows := []any{}
		for _, component := range total.Of {
			found := false
			for _, item := range group["components"].([]any) {
				row := item.(map[string]any)
				if row["step"] == component {
					if row["label"] == "" {
						row["label"] = label(component)
					}
					rows = append(rows, row)
					found = true
					break
				}
			}
			if found {
				continue
			}
			for _, closed := range inactive {
				if closed.Basis == pl.Regime && closed.Step == component && (closed.Member == "block="+member || closed.Member == "") {
					rows = append(rows, map[string]any{"step": component, "label": label(component), "level": "block", "member": member, "node": closed.Node, "computed": false, "value": nil, "note": closed.Reason, "tag": map[string]any{"kind": "gray", "text": "not applicable"}})
					break
				}
			}
		}
		group["components"] = rows
	}
	return groups
}

// Waterfall adapts legacy transport rows to the single typed composition
// implementation, preserving the original row objects and their provenance.
func Waterfall(pl *plan.Plan, rows []any) []any {
	typed := make([]DisplayScalar, 0, len(rows))
	for i, item := range rows {
		row := item.(map[string]any)
		step, _ := row["step"].(string)
		level, _ := row["level"].(string)
		member, _ := row["member"].(string)
		typed = append(typed, DisplayScalar{ID: strconv.Itoa(i), Step: step, Level: level, Member: member})
	}
	out := []any{}
	for _, group := range BuildWaterfall(pl, typed, nil) {
		components := []any{}
		for _, row := range group.Components {
			index, _ := strconv.Atoi(row.ID)
			components = append(components, rows[index])
		}
		index, _ := strconv.Atoi(group.Total.ID)
		out = append(out, map[string]any{"level": group.Level, "member": group.Member, "components": components, "total": rows[index]})
	}
	return out
}

func AOCLanes(graph *DisplayGraph) []any {
	out := []any{}
	if graph == nil {
		return out
	}
	for _, ladder := range graph.Ladders {
		rows := []any{}
		for _, rung := range ladder.Rungs {
			rows = append(rows, map[string]any{"row": rung.Row, "name": RungTitle(rung.Row, rung.Name), "node_ids": LadderNodeIDs(graph, ladder.Basis, rung.Row, rung.Prefix)})
		}
		out = append(out, map[string]any{"basis": ladder.Basis, "label": ladder.Label, "rows": rows})
	}
	return out
}

// The kit's column keys are strings. Disambiguate repeated presentation
// labels with actual component identity so no stored quantity is overwritten.

func AOCComponentColumns(components []any) []string {
	counts := map[string]int{}
	for _, value := range components {
		counts[value.(map[string]any)["label"].(string)]++
	}
	used := map[string]bool{}
	columns := []string{}
	for _, value := range components {
		row := value.(map[string]any)
		label := row["label"].(string)
		readback, actual := row["readback"].(LadderLevel)
		if !actual {
			readback.Component, _ = row["step"].(string)
			readback.Node, _ = row["node"].(string)
		}
		repeated := counts[label] > 1
		if row["computed"] == false {
			label += " (N/A)"
		}
		if repeated {
			label += " (" + readback.Component + ")"
		}
		if used[label] {
			label += " · " + readback.Node
		}
		used[label] = true
		row["column"] = label
		columns = append(columns, label)
	}
	return columns
}

func LadderNodeIDs(graph *DisplayGraph, basis, row, prefix string) []string {
	if row == "opening" {
		return nil
	}
	if prefix == "" {
		prefix = basis + "/"
	}
	ids := []string{}
	for _, node := range graph.Nodes {
		mine := strings.HasPrefix(node.ID, prefix)
		if !mine {
			for alias, to := range graph.Aliases {
				if to == node.ID && strings.HasPrefix(alias, prefix) {
					mine = true
					break
				}
			}
		}
		if mine {
			ids = append(ids, node.ID)
		}
	}
	return ids
}

// Timings remain diagnostic: read the existing run-log tree, never sign them
// into the deterministic graph or interpret an absent observation as zero.

func MovementRecords(rows [][]string) []map[string]string {
	out := []map[string]string{}
	if len(rows) == 0 {
		return out
	}
	for _, values := range rows[1:] {
		row := map[string]string{}
		for i, name := range rows[0] {
			if i < len(values) {
				row[name] = values[i]
			}
		}
		out = append(out, row)
	}
	return out
}

func MovementValue(row map[string]string) (any, error) {
	value, err := yamlx.ParseFinite(row["value"])
	if err != nil {
		return nil, fmt.Errorf("movement %s/%s: %w", row["component"], row["row"], err)
	}
	return value, nil
}

func levelOwner(level LadderLevel) (string, string) {
	if level.Unit != "" {
		return "unit", level.Unit
	}
	if level.Block != "" {
		return "block", level.Block
	}
	return "entity", level.Entity
}

func LadderLevelRows(p *plan.Plan, rung LadderRung) []any {
	rows := []any{}
	for _, value := range rung.Levels {
		level, member := levelOwner(value)
		label := value.Component
		for _, step := range p.Steps {
			if step.ID == value.Step && step.Label != "" {
				label = step.Label
			}
		}
		var number any
		if value.Value != nil {
			number = *value.Value
		}
		stepID := value.Step
		if strings.HasSuffix(value.Component, ".deficit") {
			stepID = value.Component
		}
		rows = append(rows, map[string]any{"step": stepID, "label": label, "level": level, "member": member, "value": number, "node": value.Node, "readback": value})
	}
	return rows
}

func aocMovementMatches(row map[string]string, basis string, level LadderLevel) bool {
	return row["basis"] == basis && row["component"] == level.Component && row["entity"] == level.Entity && row["block"] == level.Block && row["unit"] == level.Unit
}

// The executed ladder supplies the rung order. Additional endpoint movement
// rows retain their order in the engine's CSV, before the closing balance.

func AOCMovementOrder(ladder LadderReadback, records []map[string]string) map[string]int {
	order := map[string]int{}
	add := func(row string) {
		if _, exists := order[row]; !exists {
			order[row] = len(order)
		}
	}
	for _, rung := range ladder.Rungs {
		if rung.Row != "closing" {
			add(rung.Row)
		}
	}
	for _, row := range records {
		if row["basis"] == ladder.Basis && row["row"] != "closing" {
			add(row["row"])
		}
	}
	add("closing")
	return order
}

// Familiar column labels group only the engine's input roles. Every file and
// hash remains available underneath; additional source roles keep a column.

func AOCRoleLabel(role string) string {
	switch role {
	case "inforce", "layout":
		return "In-force"
	case "holdings":
		return "Assets"
	case "assumptions", "table", "reinsurance", "portfolio":
		return "Assumptions"
	case "scenarios", "input:market":
		return "Curves and shocks"
	case "model", "setup", "plan", "structure":
		return "Model and setup"
	case "named":
		return "Referenced inputs"
	default:
		label := strings.ReplaceAll(strings.TrimPrefix(role, "input:"), "_", " ")
		if label == "" {
			return label
		}
		return strings.ToUpper(label[:1]) + label[1:]
	}
}

func AOCRoleReadbacks(ladder LadderReadback, rung LadderRung, labels []string) []any {
	roles := []any{}
	for _, label := range labels {
		inputs := []any{}
		changed, selected := false, false
		origins := []string{}
		for _, role := range rung.ChangedRoles {
			changed = changed || AOCRoleLabel(role) == label
		}
		for _, role := range rung.SelectedRoles {
			selected = selected || AOCRoleLabel(role) == label
		}
		for _, input := range rung.Inputs {
			if !slices.ContainsFunc(input.Roles, func(role string) bool { return AOCRoleLabel(role) == label }) {
				continue
			}
			origin := "rung input"
			if len(ladder.Rungs) > 0 {
				matches := func(r LadderRung) bool {
					return slices.ContainsFunc(r.Inputs, func(other LadderInput) bool { return other.File == input.File && other.Hash == input.Hash })
				}
				prior, current := matches(ladder.Rungs[0]), matches(ladder.Rungs[len(ladder.Rungs)-1])
				switch {
				case prior && current:
					origin = "unchanged"
				case current:
					origin = "current"
				case prior:
					origin = "prior"
				}
			}
			if !slices.Contains(origins, origin) {
				origins = append(origins, origin)
			}
			inputs = append(inputs, map[string]any{"file": input.File, "hash": input.Hash, "changed": input.Changed, "roles": input.Roles, "origin": origin})
		}
		summary := strings.Join(origins, " + ")
		roles = append(roles, map[string]any{"role": label, "changed": changed, "selected": selected, "summary": summary, "inputs": inputs})
	}
	return roles
}

func AOCViews(plans []*plan.Plan, graph *DisplayGraph, records []map[string]string) ([]any, error) {
	out := []any{}
	if graph == nil {
		return out, nil
	}
	for _, ladder := range graph.Ladders {
		var declaration *plan.Plan
		for _, p := range plans {
			if p.Regime == ladder.Basis {
				declaration = p
				break
			}
		}
		if declaration == nil {
			continue
		}
		roleNames := []string{}
		for _, rung := range ladder.Rungs {
			for _, input := range rung.Inputs {
				for _, role := range input.Roles {
					label := AOCRoleLabel(role)
					if label != "" && !slices.Contains(roleNames, label) {
						roleNames = append(roleNames, label)
					}
				}
			}
		}
		primary := []string{"In-force", "Assets", "Assumptions", "Curves and shocks", "Model and setup"}
		slices.SortFunc(roleNames, func(a, b string) int {
			i, j := slices.Index(primary, a), slices.Index(primary, b)
			if i < 0 {
				i = len(primary)
			}
			if j < 0 {
				j = len(primary)
			}
			if i != j {
				return i - j
			}
			return strings.Compare(a, b)
		})
		groups := []any{}
		if len(ladder.Rungs) > 0 {
			closing := ladder.Rungs[len(ladder.Rungs)-1]
			for _, value := range InactiveWaterfall(declaration, Waterfall(declaration, LadderLevelRows(declaration, closing)), graph.Inactive) {
				group := value.(map[string]any)
				components := slices.Clone(group["components"].([]any))
				endpoints := []string{}
				notApplicable := []any{}
				for _, candidate := range LadderLevelRows(declaration, closing) {
					row := candidate.(map[string]any)
					if row["level"] == group["level"] && row["member"] == group["member"] && (strings.HasSuffix(row["readback"].(LadderLevel).Component, ".deficit") || isDeficitStep(declaration, row["readback"].(LadderLevel).Step)) {
						// The generic sum_no_offset result part names the actual
						// standalone deficit; never derive it from BEL in the UI.
						row["label"] = "Deficit"
						components = append(components, row)
					}
				}
				components = append(components, group["total"])
				columns := AOCComponentColumns(components)
				for _, value := range components {
					row := value.(map[string]any)
					if readback, ok := row["readback"].(LadderLevel); ok && readback.EndpointOnly {
						endpoints = append(endpoints, row["label"].(string))
					}
					if row["computed"] == false {
						notApplicable = append(notApplicable, map[string]any{"label": row["label"], "reason": row["note"]})
					}
				}
				movementRows := []any{}
				order := []string{}
				byRow := map[string]map[string]any{}
				for _, value := range components {
					component := value.(map[string]any)
					readback, actual := component["readback"].(LadderLevel)
					if !actual {
						continue
					} // A proven-closed leaf has no scalar or movement.
					for _, record := range records {
						if !aocMovementMatches(record, ladder.Basis, readback) {
							continue
						}
						row := byRow[record["row"]]
						if row == nil {
							row = map[string]any{"label": record["row"], "name": RungTitle(record["row"], record["name"]), "opening": record["row"] == "opening", "closing": record["row"] == "closing", "values": map[string]any{}, "notes": []string{}}
							byRow[record["row"]] = row
							order = append(order, record["row"])
						}
						number, err := MovementValue(record)
						if err != nil {
							return nil, err
						}
						row["values"].(map[string]any)[component["column"].(string)] = number
						if record["note"] != "" {
							row["notes"] = append(row["notes"].([]string), component["label"].(string)+": "+record["note"])
						}
						if record["row"] == "closing" && readback.Residual != nil {
							row["residual"] = *readback.Residual
						}
					}
				}
				rowOrder := AOCMovementOrder(ladder, records)
				slices.SortStableFunc(order, func(a, b string) int { return rowOrder[a] - rowOrder[b] })
				for _, name := range order {
					row := byRow[name]
					// Full engine notes remain available in the group's detail;
					// repeated reconstruction paragraphs do not widen every row.
					row["note"] = ""
					movementRows = append(movementRows, row)
				}
				groups = append(groups, map[string]any{"level": group["level"], "member": group["member"], "components": columns, "rows": movementRows, "endpoint_components": endpoints, "not_applicable": notApplicable})
			}
		}
		rows := []any{}
		for rungIndex, rung := range ladder.Rungs {
			roles := AOCRoleReadbacks(ladder, rung, roleNames)
			totals := []any{}
			for _, item := range Waterfall(declaration, LadderLevelRows(declaration, rung)) {
				group := item.(map[string]any)
				total := group["total"].(map[string]any)
				readback := total["readback"].(LadderLevel)
				var movement any
				for _, record := range records {
					if rung.Row != "opening" && rung.Row != "closing" && record["row"] == rung.Row && aocMovementMatches(record, ladder.Basis, readback) {
						var err error
						movement, err = MovementValue(record)
						if err != nil {
							return nil, err
						}
						break
					}
				}
				totals = append(totals, map[string]any{"level": group["level"], "member": group["member"], "label": total["label"], "value": total["value"], "movement": movement, "note": readback.Note, "residual": readback.Residual})
			}
			bindings := []any{}
			seenBindings := map[string]bool{}
			for _, level := range rung.Levels {
				if level.Binding == nil {
					continue
				}
				if step := Declaration(plans, level.Node); step != nil && step.Per == "stress" {
					continue
				}
				identity := level.Node + "/" + level.Block
				if seenBindings[identity] {
					continue
				}
				seenBindings[identity] = true
				label := strconv.Itoa(*level.Binding)
				if rungIndex > 0 {
					for _, prior := range ladder.Rungs[rungIndex-1].Levels {
						if prior.Component == level.Component && prior.Entity == level.Entity && prior.Block == level.Block && prior.Unit == level.Unit && prior.Binding != nil && *prior.Binding != *level.Binding {
							label = strconv.Itoa(*prior.Binding) + " → " + label
							break
						}
					}
				}
				bindings = append(bindings, map[string]any{"block": level.Block, "entity": level.Entity, "component": level.Component, "text": label})
			}
			rows = append(rows, map[string]any{"row": rung.Row, "name": RungTitle(rung.Row, rung.Name), "prefix": rung.Prefix, "roles": roles, "totals": totals, "bindings": bindings, "cost": rung.Cost, "notes": rung.Notes, "omitted": rung.Omitted})
		}
		out = append(out, map[string]any{"basis": ladder.Basis, "label": ladder.Label, "roles": roleNames, "rows": rows, "groups": groups})
	}
	return out, nil
}

func isDeficitStep(p *plan.Plan, id string) bool {
	for _, step := range p.Steps {
		if step.ID == id && step.Compose != nil && step.Compose.Fn == "standalone_deficits" {
			return true
		}
	}
	return false
}

// MemberWords is a member as the pages name it: "block=deal_7" reads
// "block deal_7", "scenario=3" "scenario 3", a unit an IFRS 17 cohort in
// words ("unit=general/term/2026/other/co" reads "cohort Term 2026 ·
// Other, General", compile.GroupLabelWords).
func MemberWords(member string) string {
	k, v, ok := strings.Cut(member, "=")
	if !ok {
		return member
	}
	if k == "unit" {
		return compile.GroupLabelWords(v) // a unit is a cohort to the user
	}
	return k + " " + v
}

// NodeTitle is a node's step label with its member in words, the title
// the period page's provenance and reads show ("Risk margin · entity company").
func NodeTitle(label, member string) string {
	if member == "" {
		return label
	}
	return label + " · " + MemberWords(member)
}

// rungTitles are the canonical analysis-of-change rows in words, for a row
// the plan's movements give no name.
var rungTitles = map[string]string{
	"opening": "Opening", "model_setup": "Model and setup changes", "expected": "Expected", "new_business": "New business",
	"experience_liability": "Liability experience", "experience_asset": "Asset experience", "non_economic": "Non-economic assumptions",
	"economic": "Economic", "economic_risk_free": "Risk-free rate update", "economic_spreads": "Spread update", "closing": "Closing", "unwind": "Unwind", "other_endpoint": "Other changes at the endpoints",
}

// RungTitle is a ladder row's name on the page: the plan's movement name,
// else the canonical row's title, else the row in words.
func RungTitle(row, name string) string {
	if name != "" && name != row {
		return name
	}
	if t, ok := rungTitles[row]; ok {
		return t
	}
	if row == "" {
		return name
	}
	t := strings.ReplaceAll(row, "_", " ")
	return strings.ToUpper(t[:1]) + t[1:]
}
