package compile

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func settingDecls(p *plan.Plan) map[string]plan.SettingDecl {
	out := map[string]plan.SettingDecl{}
	for _, d := range p.Registered {
		out[d.Name] = d
	}
	for _, d := range p.Settings {
		out[d.Name] = d
	}
	return out
}

// withoutBlanks is a given setting value with its blanks taken as absent
// (EB1a: a blank runs at its declared meaning), for a setting that carries a
// default or is a file: a nil or empty value, or a member map's nil or empty
// entries; present is false when nothing is left. Any other setting's value
// is returned as given.
func withoutBlanks(d plan.SettingDecl, v any) (any, bool) {
	if d.Default == nil && d.Kind != "file" {
		return v, true
	}
	blank := func(x any) bool {
		if x == nil {
			return true
		}
		s, ok := x.(string)
		return ok && strings.TrimSpace(s) == ""
	}
	if blank(v) {
		return nil, false
	}
	m, ok := v.(map[string]any)
	if !ok {
		return v, true
	}
	out := map[string]any{}
	for k, x := range m {
		if members, ok := x.(map[string]any); ok {
			kept := map[string]any{}
			for name, y := range members {
				if !blank(y) {
					kept[name] = y
				}
			}
			if len(kept) > 0 {
				out[k] = kept
			}
			continue
		}
		if !blank(x) {
			out[k] = x
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	return out, true
}

// checkMemberSetting validates the envelope and every supplied value. An
// omitted member is deliberately allowed: its readers get a requirement.
func checkMemberSetting(d plan.SettingDecl, values map[string]any) error {
	if d.Per == "" {
		return fmt.Errorf("a member map needs a setting declared per: block, entity or line")
	}
	groups := settingMemberGroups(d.Per)
	keys := slices.Sorted(maps.Keys(values))
	for _, key := range keys {
		value := values[key]
		switch {
		case key == "default":
			if _, nested := value.(map[string]any); nested && !shareOrAmountValue(d, value) {
				return fmt.Errorf("default must be a value, not a member map")
			}
			if err := checkSettingAt(d, value, d.Name+".default"); err != nil {
				return memberError("default", err)
			}
		case slices.Contains(groups, key):
			group := key
			members, ok := value.(map[string]any)
			if !ok {
				return fmt.Errorf("%s: expected a map of member names to values", group)
			}
			for _, name := range slices.Sorted(maps.Keys(members)) {
				if _, nested := members[name].(map[string]any); nested && !shareOrAmountValue(d, members[name]) {
					return fmt.Errorf("%s.%s must be a value, not a member map", group, name)
				}
				if err := checkSettingAt(d, members[name], d.Name+"."+group+"."+name); err != nil {
					return memberError(group+"."+name, err)
				}
			}
		default:
			return fmt.Errorf("%q is not default or %s for per: %s", key, strings.Join(groups, " or "), d.Per)
		}
	}
	return nil
}

// memberError is err with the member's place before it, unless err is a
// range refusal, which names the member itself.
func memberError(where string, err error) error {
	if errors.As(err, &rangeError{}) {
		return err
	}
	return fmt.Errorf("%s: %w", where, err)
}

func (c *compiler) checkSettingMembers(p *plan.Plan, settings map[string]any) error {
	return checkStructureSettingMembers(p, settings, c.model.Structure())
}
func checkStructureSettingMembers(p *plan.Plan, settings map[string]any, structure *projection.Structure) error {
	decls := settingDecls(p)
	for _, key := range slices.Sorted(maps.Keys(settings)) {
		value, ok := settings[key].(map[string]any)
		if !ok {
			continue
		}
		d := decls[key]
		if shareOrAmountValue(d, value) {
			continue // a share or an amount for every member, not a member map
		}
		for _, group := range settingMemberGroups(d.Per) {
			members, _ := value[group].(map[string]any)
			known := map[string]bool{}
			if st := structure; st != nil {
				switch group {
				case "blocks":
					for _, b := range st.Blocks {
						known[b.Name] = true
					}
				case "lines":
					for _, b := range st.Blocks {
						for _, l := range b.Lines {
							known[l] = true
						}
					}
				default:
					for _, e := range st.Entities {
						known[e.Name] = true
					}
				}
			}
			for _, name := range slices.Sorted(maps.Keys(members)) {
				if !known[name] {
					return fmt.Errorf("reporting setup: settings: %s: %s: unknown %s %q", p.Regime, key, memberKind(group), name)
				}
			}
		}
	}
	return nil
}

// settingMemberGroup is the key of a per-member setting's map that holds its
// members' values: blocks for per: block, entities for per: entity, lines
// for per: line.
func settingMemberGroup(per string) string {
	switch per {
	case "entity":
		return "entities"
	case "line":
		return "lines"
	}
	return "blocks"
}

// settingMemberGroups are the keys a per-member setting's map may give
// members' values under, the first winning: a line's value over its
// entity's for per: line (IF1a §2.2); the one group for the others.
func settingMemberGroups(per string) []string {
	if per == "line" {
		return []string{"lines", "entities"}
	}
	return []string{settingMemberGroup(per)}
}

// memberKind is a member group's member in words: block, entity, line.
func memberKind(group string) string {
	switch group {
	case "entities":
		return "entity"
	case "lines":
		return "line"
	}
	return "block"
}

// memberSettingValue is a per-member setting's value for one member: given
// (set false when the setup gives none) read at the member's name under its
// group's map (owners: group → the member's name), else at the map's
// default, else the plan's own default; exists is false when none of them
// gives one. A value that is not a member map is every member's.
func memberSettingValue(d plan.SettingDecl, given any, set bool, owners map[string]string) (any, bool) {
	value, exists := given, set
	if values, ok := value.(map[string]any); ok && !shareOrAmountValue(d, value) {
		exists = false
		for _, group := range settingMemberGroups(d.Per) {
			byMember, _ := values[group].(map[string]any)
			if value, exists = byMember[owners[group]]; exists {
				break
			}
		}
		if !exists {
			value, exists = values["default"]
		}
	}
	if !exists && d.Default != nil {
		// The plan's own default (EB1a): a member the setup's map
		// leaves out, with no default of the setup's own, or a file
		// setting the setup leaves blank.
		value, exists = d.Default, true
	}
	return value, exists
}

// At flatten time a member setting cannot constrain every member's scope.
func withoutMemberSettings(p *plan.Plan, settings map[string]any) map[string]any {
	out := maps.Clone(settings)
	for name, d := range settingDecls(p) {
		if d.Per != "" {
			delete(out, name)
		}
	}
	return out
}

func hasMemberWhen(fs *fstep) bool {
	if fs.s.WhenExpr == nil {
		return false
	}
	decls := settingDecls(fs.p)
	sets, _ := fs.s.WhenExpr.Refs()
	return slices.ContainsFunc(sets, func(name string) bool { return decls[name].Per != "" })
}

// settingsForMember makes a private step view: the original flattened step
// remains the complete inventory of members for downstream composition.
func (c *compiler) settingsForMember(fs *fstep, member string) (*fstep, string) {
	copy, why := c.settingsForMemberReads(fs, member, fs.s.SettingReads())
	if why != "" || copy == fs {
		return copy, why
	}
	own, _, err := parseScope(fs.s.Scope, copy.settings)
	if err != nil {
		return copy, fmt.Sprintf("scope of %s for %s: %v: not computed", fs.id, member, err)
	}
	copy.scope = fs.scope.intersect(own)
	return copy, ""
}

func (c *compiler) settingsForMemberReads(fs *fstep, member string, reads []string) (*fstep, string) {
	return structureSettingsForMemberReads(fs, member, reads, c.model.Structure())
}
func structureSettingsForMemberReads(fs *fstep, member string, reads []string, structure *projection.Structure) (*fstep, string) {
	decls := settingDecls(fs.p)
	needed := slices.ContainsFunc(reads, func(name string) bool { return decls[name].Per != "" })
	if !needed {
		return fs, ""
	}
	copy := *fs
	copy.settings = maps.Clone(fs.settings)
	copy.memberContext = member
	kind, name, _ := strings.Cut(member, "=")
	entity := ""
	if kind == "entity" {
		entity = name
	}
	if kind == "block" && structure != nil {
		for _, b := range structure.Blocks {
			if b.Name == name {
				entity = b.Entity
				break
			}
		}
	}
	if kind == "line" && structure != nil {
		if b := structure.BlockOf(name); b != nil {
			entity = b.Entity
		}
	}
	for _, key := range reads {
		d := decls[key]
		if d.Per == "" {
			continue
		}
		owner := name
		if d.Per == "entity" {
			owner = entity
		}
		if (d.Per == "block" && kind != "block") || (d.Per == "line" && kind != "line") || owner == "" {
			copy.settingRef = key
			return &copy, fmt.Sprintf("step %s reads per-%s setting %s above its member level: %s not computed", fs.id, d.Per, key, fs.id)
		}
		given, set := fs.settings[key]
		owners := map[string]string{settingMemberGroup(d.Per): owner}
		if d.Per == "line" {
			owners["entities"] = entity
		}
		value, exists := memberSettingValue(d, given, set, owners)
		if !exists {
			delete(copy.settings, key)
			copy.settingRef = key
			return &copy, fmt.Sprintf("%s is not set for %s %s: %s for %s not computed", key, d.Per, owner, fs.id, owner)
		}
		copy.settings[key] = value
	}
	// Typed argument consumers (curves, numeric solve arguments) receive the
	// resolved value just as number() already resolves numeric settings.
	step := *fs.s
	copy.s = &step
	if step.Derived != nil {
		derived := *step.Derived
		derived.Args = resolveMemberArgs(derived.Args, copy.settings)
		step.Derived = &derived
	}
	if step.Run != nil && step.Run.Solve != nil {
		run, solve := *step.Run, *step.Run.Solve
		solve.Args = resolveMemberArgs(solve.Args, copy.settings)
		run.Solve = &solve
		step.Run = &run
	}
	return &copy, ""
}

func resolveMemberArgs(args, settings map[string]any) map[string]any {
	out := maps.Clone(args)
	for key, value := range out {
		if s, ok := value.(string); ok {
			if name, read := strings.CutPrefix(s, "setting."); read {
				if v, set := settings[name]; set {
					out[key] = v
				}
			}
		}
	}
	return out
}

// memberEmitter keys only a member's own result, leaving shared LCF nodes
// keyed by their original projection inputs. Dependency fingerprints retain
// the content of unkeyed intermediate nodes without reading other members.
func (c *compiler) memberEmitter(fs *fstep, member string) emitter {
	if fs.memberContext == "" || fs.missing != "" {
		return nil
	}
	return c.resultEmitter(fs, member, c.emitStatic)
}

// resultEmitter keys a portable derived result with its semantic inputs.
// Member expansion and path-derived functions share this implementation.
func (c *compiler) resultEmitter(fs *fstep, member string, emit emitter) emitter {
	used := map[string]any{}
	for _, key := range fs.s.SettingReads() {
		used[key] = fs.settings[key]
	}
	// Argument resolution removes setting references; keep the original read
	// inventory from the flattened step as well.
	if original := c.byID[fs.b.name+"/"+fs.id]; original != nil {
		for _, key := range original.s.SettingReads() {
			used[key] = fs.settings[key]
		}
	}
	encoded, _ := json.Marshal(used)
	body, bodyErr := semanticMemberStep(fs)
	return func(n rungraph.Node) (string, error) {
		if n.ID == nodeID(fs, member) && fs.missing == "" {
			if bodyErr != nil {
				return "", bodyErr
			}
			semanticID := func(id string) string { return strings.TrimPrefix(id, fs.b.prefix) }
			parts := []string{"member settings", semanticID(n.ID), string(n.Key), string(body), string(encoded)}
			nodes := map[string]rungraph.Node{}
			for _, dep := range c.g.Nodes() {
				nodes[dep.ID] = dep
			}
			aliases := c.g.Aliases()
			seen := map[string]bool{}
			var walkErr error
			var walk func(string)
			walk = func(id string) {
				if target, ok := aliases[id]; ok {
					id = target
				}
				if seen[id] {
					return
				}
				seen[id] = true
				dep := nodes[id]
				if dep.Key != "" {
					parts = append(parts, "dependency "+string(dep.Key))
					return
				}
				parts = append(parts, semanticID(id))
				if dep.Key == "" {
					semantic := semanticID(id)
					stepID, remainder, _ := strings.Cut(strings.TrimPrefix(semantic, fs.b.name+"/"), "/")
					if source := c.byID[fs.b.name+"/"+stepID]; source != nil {
						sourceMember, _, _ := strings.Cut(remainder, "/")
						local, _ := c.settingsForMember(source, sourceMember)
						sourceStep, err := semanticMemberStep(local)
						if err != nil {
							walkErr = err
							return
						}
						sourceSettings := map[string]any{}
						for _, key := range source.s.SettingReads() {
							sourceSettings[key] = local.settings[key]
						}
						data, _ := json.Marshal(struct {
							Step     json.RawMessage
							Settings map[string]any
							Missing  string
						}{sourceStep, sourceSettings, local.missing})
						parts = append(parts, string(data))
					}
				}
				for _, next := range dep.Deps {
					walk(next)
				}
			}
			for _, dep := range n.Deps {
				walk(dep)
			}
			if walkErr != nil {
				return "", walkErr
			}
			oldKey := n.Key
			n.Key = hashText(parts...)
			if runs, ok := c.runByKey[oldKey]; ok {
				c.runByKey[n.Key] = runs
			}
		}
		return emit(n)
	}
}

func (c *compiler) allMembersDropped(fs *fstep, member string) bool {
	if len(fs.s.Of) == 0 {
		return false
	}
	for _, ref := range fs.s.Of {
		step, _ := c.refStep(fs, ref)
		ids, _ := c.depsOne(fs, member, ref, "")
		if step == nil || (!step.dropped && !(step.memberWhen && step.built && len(ids) == 0)) {
			return false
		}
	}
	return true
}

// evalMemberWhen can decide a boolean from its member settings even while
// step outputs are unknown (false and X is false; true or X is true).
func evalMemberWhen(e *plan.Expr, settings map[string]any) (bool, bool) {
	if e.Op == "cmp" {
		return evalWhen(e, settings, nil)
	}
	if e.Op == "ref" {
		return false, false
	}
	left, lok := evalMemberWhen(e.L, settings)
	if e.Op == "not" {
		return !left, lok
	}
	right, rok := evalMemberWhen(e.R, settings)
	if e.Op == "and" {
		if (lok && !left) || (rok && !right) {
			return false, true
		}
		return left && right, lok && rok
	}
	if e.Op == "or" {
		if (lok && left) || (rok && right) {
			return true, true
		}
		return left || right, lok && rok
	}
	return false, false
}

// prepareMember decides its gate before requiring any body inputs.
// addSettingInput records a member's missing input. Body readers share an
// input cause. Missing gate decisions retain their separate branch
// requirements, before either body is read.
func (c *compiler) addSettingInput(in MissingInput, body bool) {
	if c.built {
		return
	}
	if body && in.Kind == "setting" {
		if c.bodyInputRequirements == nil {
			c.bodyInputRequirements = map[memberInputSource]int{}
		}
		key := memberInputSource{in.Basis, in.Ref, in.Member}
		if index, ok := c.bodyInputRequirements[key]; ok {
			prior := &c.req.Inputs[index]
			prior.Nodes = append(prior.Nodes, in.Nodes...)
			return
		}
		c.bodyInputRequirements[key] = len(c.req.Inputs)
	}
	c.req.Inputs = append(c.req.Inputs, in)
}

// requireMemberSetting is a body reader's requirement for a member's
// setting: a stress run reading its shock (EB1a) shares the setting's one
// requirement with the setting's other readers.
func (c *compiler) requireMemberSetting(fs *fstep, setting, member, why, node string) {
	c.addSettingInput(MissingInput{Basis: fs.b.name, What: why, Nodes: []string{node}, Kind: "setting", Ref: setting, Member: member}, true)
}

func (c *compiler) prepareMember(fs *fstep, member string) (*fstep, bool, error) {
	gateKnown := false
	required := func(local *fstep, why string, body bool) (*fstep, bool, error) {
		local.missing = why
		in := MissingInput{Basis: fs.b.name, What: why, Nodes: []string{nodeID(fs, member)}}
		if local.settingRef != "" {
			in.Kind, in.Ref, in.Member = "setting", local.settingRef, member
		}
		c.addSettingInput(in, body)
		return local, false, nil
	}
	if fs.memberWhen && fs.missing == "" {
		reads, _ := fs.s.WhenExpr.Refs()
		gateFS, why := c.settingsForMemberReads(fs, member, reads)
		if why != "" {
			return required(gateFS, why, false)
		}
		value, known := evalMemberWhen(fs.s.WhenExpr, gateFS.settings)
		gateKnown = known
		if known && !value {
			c.recordInactive(fs, member)
			return nil, true, nil
		}
		if !known {
			for _, key := range reads {
				if _, set := gateFS.settings[key]; !set {
					gateFS.settingRef = key
					return required(gateFS, fmt.Sprintf("setting %s of %s is not set: %s for %s not computed", key, fs.p.Regime, fs.id, member), false)
				}
			}
		}
	}
	local, why := c.settingsForMember(fs, member)
	if why != "" && local.missing == "" {
		return required(local, why, true)
	}
	if local.missing == "" && fs.memberWhen && !gateKnown {
		if err := c.ensureGate(local); err != nil {
			return nil, false, err
		}
		local.gates = append(slices.Clone(local.gates), local.gate)
		c.memberGates = append(c.memberGates, local.gate)
	}
	return local, false, nil
}

// noMemberUsesStep drops an entirely inactive branch before records and
// input checks (an all-standard model needs no SBA scenarios or overlay).
func (c *compiler) noMemberUsesStep(fs *fstep) bool {
	st := c.model.Structure()
	if st == nil {
		return false
	}
	var members []string
	switch fs.s.Per {
	case "block", "stress":
		if fs.s.Per == "stress" && !blockStressRun(fs) {
			return false
		}
		for _, block := range st.Blocks {
			if c.blockInScope(fs, block) {
				members = append(members, "block="+block.Name)
			}
		}
	case "entity":
		for _, entity := range st.Entities {
			for _, block := range st.Blocks {
				if block.Entity == entity.Name && c.blockInScope(fs, block) {
					members = append(members, "entity="+entity.Name)
					break
				}
			}
		}
	default:
		return false
	}
	if len(members) == 0 {
		return false
	}
	reads, _ := fs.s.WhenExpr.Refs()
	for _, member := range members {
		local, why := c.settingsForMemberReads(fs, member, reads)
		if why != "" {
			return false
		}
		value, known := evalMemberWhen(fs.s.WhenExpr, local.settings)
		if !known || value {
			return false
		}
	}
	for _, member := range members {
		c.recordInactive(fs, member)
	}
	return true
}

// shareOrAmountValue reports whether v is one value of a share_or_amount
// setting ({share: <rate>} or {amount: <number>}), not a member map.
func shareOrAmountValue(d plan.SettingDecl, v any) bool {
	m, ok := v.(map[string]any)
	if !ok || d.Kind != plan.KindShareOrAmount || len(m) == 0 {
		return false
	}
	for k := range m {
		if k != "share" && k != "amount" {
			return false
		}
	}
	return true
}

// checkShareOrAmount checks one value of a share_or_amount setting: a map
// giving exactly one of share (a rate, 0 or more) and amount (a number, 0
// or more); key names where it was given.
func checkShareOrAmount(v any, key string) error {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return fmt.Errorf("%v is not {share: <rate>} or {amount: <number>}", v)
	}
	for k, x := range m {
		f, ok := yamlx.YAMLNumber(x)
		if !ok {
			return fmt.Errorf("%s: %v is not a number", k, x)
		}
		if err := yamlx.AtLeast(key+"."+k, f, 0); err != nil {
			return rangeError{err}
		}
	}
	return nil
}
