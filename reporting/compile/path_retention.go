package compile

import "github.com/actuarigo/actuarigo/reporting/plan"

// pathOutputStep identifies the existing built-ins that can supply a complete
// portable path. Their results remain live when a cached consumer no longer
// needs to execute them: signing still needs the path itself. Scalar-only
// compositions retain the ordinary dependency-pruning policy.
func (c *compiler) pathOutputStep(fs *fstep, member, unit string, visiting map[*fstep]bool) bool {
	if fs == nil || fs.dropped || visiting[fs] {
		return false
	}
	visiting[fs] = true
	defer delete(visiting, fs)
	switch fs.s.Kind {
	case plan.KindRun:
		return fs.s.Run.Solve != nil && fs.s.Run.Solve.Target == "run_off"
	case plan.KindDerived:
		return fs.s.Derived.Fn == "pv_at_curve" || fs.s.Derived.Fn == "cost_of_capital"
	case plan.KindCompose:
		if fs.s.Compose.Fn != "sum" && fs.s.Compose.Fn != "sum_no_offset" {
			return false
		}
		if fs.unit != "" && unit == "" {
			// A sum per unit read from outside its units: its reads are
			// each unit's, which exist only when the units expand.
			return false
		}
		active := false
		for _, ref := range fs.s.Of {
			source, _ := c.refStep(fs, ref)
			ids, _ := c.depsOne(fs, member, ref, unit)
			if len(ids) == 0 {
				if source != nil && (source.dropped || source.memberWhen && source.built) {
					continue
				}
				return false
			}
			active = true
			if !c.pathOutputStep(source, member, unit, visiting) {
				return false
			}
		}
		return active
	}
	return false
}
