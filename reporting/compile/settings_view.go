package compile

import (
	"fmt"
	"maps"
	"slices"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// SettingValues exposes the same choice source the compiler validates. The
// market.curves source is supplied by the caller's actual market snapshot.
func SettingValues(d plan.SettingDecl) ([]string, error) {
	if d.ValuesFrom != "" && d.ValuesFrom != "market.curves" {
		return valuesFrom(d.ValuesFrom)
	}
	return d.Values, nil
}

// SettingValue is an effective value resolved by the same member rules used by
// compiled steps. Requirement is the engine's message when that member lacks it.
type SettingValue struct {
	Declaration plan.SettingDecl
	Member      string
	Value       any
	Set         bool
	Requirement string
}

// EffectiveSettings is a readback, not another settings interpreter. It checks
// the envelopes and member identities, then calls the step resolver per read.
func EffectiveSettings(setup reporting.Setup, p *plan.Plan, model *runner.Model) ([]SettingValue, error) {
	return EffectiveStructureSettings(setup, p, model.Structure())
}
func EffectiveStructureSettings(setup reporting.Setup, p *plan.Plan, structure *projection.Structure) ([]SettingValue, error) {
	settings, err := resolveSettings(p, setup.Settings[p.Regime], nil, nil)
	if err != nil {
		return nil, err
	}
	if err := checkStructureSettingMembers(p, settings, structure); err != nil {
		return nil, err
	}
	selected, limited := setup.Scope[p.Regime]
	allowed := func(entity string) bool {
		return !limited || selected.Entities == nil || slices.Contains(selected.Entities, entity)
	}
	if structure != nil {
		for _, name := range selected.Entities {
			if !slices.ContainsFunc(structure.Entities, func(e projection.Entity) bool { return e.Name == name }) {
				return nil, fmt.Errorf("scope: %s: unknown entity %s", p.Regime, name)
			}
		}
	}
	decls := settingDecls(p)
	out := []SettingValue{}
	for _, name := range slices.Sorted(maps.Keys(decls)) {
		d := decls[name]
		if _, ok := settings[name]; !ok && d.Default != nil {
			settings[name] = d.Default
		}
		members := []string{""}
		if d.Per != "" {
			members = nil
			if structure != nil {
				switch d.Per {
				case "block":
					for _, b := range structure.Blocks {
						if allowed(b.Entity) {
							members = append(members, "block="+b.Name)
						}
					}
				case "line":
					for _, b := range structure.Blocks {
						if allowed(b.Entity) {
							for _, l := range b.Lines {
								members = append(members, "line="+l)
							}
						}
					}
				default:
					for _, e := range structure.Entities {
						if allowed(e.Name) && slices.ContainsFunc(structure.Blocks, func(b projection.Block) bool { return b.Entity == e.Name }) {
							members = append(members, "entity="+e.Name)
						}
					}
				}
			}
		}
		for _, member := range members {
			fs := &fstep{id: "setting " + name, p: p, s: &plan.Step{}, settings: settings}
			resolved, why := structureSettingsForMemberReads(fs, member, []string{name}, structure)
			value, set := resolved.settings[name]
			out = append(out, SettingValue{Declaration: d, Member: member, Value: value, Set: set && why == "", Requirement: why})
		}
	}
	return out, nil
}
