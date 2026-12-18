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

// ReadsHoldings reports whether a step of the plans, nested plans
// included, reads the model's asset holdings: a holdings snapshot, a run
// on holdings (assets:) or a solve on its block's assets. A step's gate is
// not evaluated: a declared read counts. A valuation whose plans read none
// is not stopped by its model's assets.
func ReadsHoldings(plans []*Plan) bool {
	var reads func(*Plan) bool
	reads = func(p *Plan) bool {
		for i := range p.Steps {
			s := &p.Steps[i]
			if s.Snapshot != nil && s.Snapshot.Source == "holdings" || len(s.ReadsOf(ReadAssets)) > 0 || s.Run != nil && s.Run.Solve != nil {
				return true
			}
			if s.Nested != nil && s.Nested.Loaded != nil && reads(s.Nested.Loaded) {
				return true
			}
		}
		return false
	}
	for _, p := range plans {
		if p != nil && reads(p) {
			return true
		}
	}
	return false
}
