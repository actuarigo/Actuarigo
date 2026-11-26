package plan

import "sort"

// SourceDecl is an input role declared by snapshot steps, independent of any
// regime. RequiredBy names the plan steps; it is not a guessed filename.
type SourceDecl struct {
	Role, Label string
	RequiredBy  []string
}

func ExternalSources(plans []*Plan) []SourceDecl {
	labels := map[string]string{"inforce": "In-force files", "holdings": "Holdings files", "market": "Market snapshot", "assumptions": "Assumptions snapshot", "actuals": "Actuals snapshot", "tables": "Tables", "rolled": "Rolled snapshot"}
	byRole := map[string]*SourceDecl{}
	var add func(*Plan, string, string)
	add = func(p *Plan, basis, prefix string) {
		for _, step := range p.Steps {
			if step.Snapshot != nil {
				role := step.Snapshot.Source
				entry := byRole[role]
				if entry == nil {
					label := labels[role]
					if label == "" {
						label = role
					}
					entry = &SourceDecl{Role: role, Label: label}
					byRole[role] = entry
				}
				entry.RequiredBy = append(entry.RequiredBy, basis+"/"+prefix+step.ID)
			}
			if step.Nested != nil && step.Nested.Loaded != nil {
				add(step.Nested.Loaded, basis, prefix+step.ID+".")
			}
		}
	}
	for _, p := range plans {
		add(p, p.Regime, "")
	}
	roles := []string{}
	for role := range byRole {
		roles = append(roles, role)
	}
	sort.Strings(roles)
	out := []SourceDecl{}
	for _, role := range roles {
		out = append(out, *byRole[role])
	}
	return out
}
