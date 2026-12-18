package plan

import (
	"fmt"
	"path/filepath"
	"slices"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

func (l *loader) stressDeclarations(n *yamlx.Node, p *Plan, settings map[string]*SettingDecl) []error {
	if n == nil {
		return nil
	}
	if n.Kind != yamlx.SeqNode {
		return []error{fmt.Errorf("%s: stresses: a list of {file:, shock_setting:}", where(n))}
	}
	var errs []error
	seen := map[string]bool{}
	for _, item := range n.Items {
		var stress StressDecl
		if err := checkKeys(item, "a required stress", []string{"name", "file", "shock_setting", "change"}); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := item.Decode(&stress); err != nil {
			errs = append(errs, err)
			continue
		}
		if c := stress.Change; c != nil {
			// A stress declared by what it changes (EB1a): the engine writes
			// its file from the shock.
			if err := checkKeys(item.Get("change"), "a stress change", []string{"target", "targets", "operator", "direction"}); err != nil {
				errs = append(errs, err)
				continue
			}
			if stress.File != "" {
				errs = append(errs, fmt.Errorf("%s: a stress declared by its change has no file:", where(item)))
				continue
			}
			if !stepID.MatchString(stress.Name) || stress.ShockSetting == "" || (c.Target == "") == (len(c.Targets) == 0) || slices.Contains(c.Targets, "") || !slices.Contains([]string{"times", "plus"}, c.Operator) || !slices.Contains([]string{"up", "down"}, c.Direction) {
				errs = append(errs, fmt.Errorf("%s: a stress change names the stress (name:), a shock setting, a target (or targets:, a list of keys changed together), a times or plus operator and an up or down direction", where(item)))
				continue
			}
			if seen["name:"+stress.Name] {
				errs = append(errs, fmt.Errorf("%s: stress %s is declared twice", where(item), stress.Name))
				continue
			}
			seen["name:"+stress.Name] = true
		} else {
			if stress.Name != "" {
				errs = append(errs, fmt.Errorf("%s: name: belongs to a stress declared by its change; a stress file is named by its file", where(item)))
				continue
			}
			if stress.File == "" || stress.File == "none" {
				errs = append(errs, fmt.Errorf("%s: a required stress needs file:", where(item)))
				continue
			}
			stress.File = filepath.Clean(yamlx.Resolve(p.Dir, stress.File))
			if seen[stress.File] {
				errs = append(errs, fmt.Errorf("%s: stress file %s is declared twice", where(item), stress.File))
				continue
			}
			seen[stress.File] = true
		}
		if stress.ShockSetting != "" {
			d, ok := settings[stress.ShockSetting]
			if !ok {
				if registered, found := l.reg.Setting(stress.ShockSetting); found {
					d = &registered
					ok = true
				}
			}
			if !ok || !settingName.MatchString(stress.ShockSetting) {
				errs = append(errs, fmt.Errorf("%s: shock_setting %q is not a declared setting", where(item), stress.ShockSetting))
				continue
			}
			if !slices.Contains([]string{"rate", "number", "integer"}, d.Kind) {
				errs = append(errs, fmt.Errorf("%s: shock_setting %s must be numeric", where(item), stress.ShockSetting))
				continue
			}
		}
		p.Stresses = append(p.Stresses, stress)
	}
	return errs
}
