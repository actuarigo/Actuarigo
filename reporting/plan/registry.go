package plan

// The registries behind "named, never silent": the functions a derived or
// compose step may name, the capabilities the engine has and the solve
// targets a run step may name. The regime phases fill them by plain calls
// (each regime package's Register(reg *plan.Registry), called explicitly by
// the reporting entry point); there is no init()-time registry. The loader
// checks every name against them and lists what is not there as Missing.

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// ArgKind is the kind of value a function argument takes.
type ArgKind string

const (
	ArgNumber ArgKind = "number"
	ArgRate   ArgKind = "rate" // a decimal, as every rate in the model
	ArgString ArgKind = "string"
	ArgBool   ArgKind = "bool"
	ArgList   ArgKind = "list"
	ArgMap    ArgKind = "map"
	ArgAny    ArgKind = "any"
)

// ArgSpec declares one argument of a function.
type ArgSpec struct {
	Name     string
	Kind     ArgKind
	Required bool
}

// FuncUse is where a function may be named: a derived step's fn or a
// compose step's fn.
type FuncUse string

const (
	UseDerived FuncUse = "derived"
	UseCompose FuncUse = "compose"
)

// FuncSpec declares a function: its name, where it is used and the
// arguments a derived step's args may carry.
type FuncSpec struct {
	Name string
	Use  FuncUse
	Args []ArgSpec
	// TakesAbsent: the function is handed a read on a rung that has no
	// value (no ladder, or no such member on that rung: IF1b) marked
	// absent, and decides what it means. A function without it is never
	// handed an absent read: its step is then a requirement naming the
	// read.
	TakesAbsent bool
}

// Registry holds what the engine and the regime phases have registered.
// The zero value is not usable; use NewRegistry.
type Registry struct {
	funcs    map[string]FuncSpec
	caps     map[string]bool
	targets  map[string]bool
	settings map[string]SettingDecl
}

// NewRegistry is an empty registry: every name a plan uses is then Missing.
func NewRegistry() *Registry {
	return &Registry{funcs: map[string]FuncSpec{}, caps: map[string]bool{}, targets: map[string]bool{}, settings: map[string]SettingDecl{}}
}

// RegisterSetting declares a setting the engine reads (VB01_12d: the
// collar's collar_earned_base_share), with its default: every plan loaded
// with the registry takes it (Plan.Registered), so the reporting setup's
// settings for a regime may give it, and without a value the default
// applies. A plan may not declare a registered setting itself. A second
// registration of a name, a bad name or kind, or no default is an error.
func (r *Registry) RegisterSetting(d SettingDecl) error {
	switch {
	case !settingName.MatchString(d.Name):
		return fmt.Errorf("plan registry: setting name %q must be lower case letters, digits and _", d.Name)
	case !slices.Contains(settingKinds, d.Kind) || d.Kind == "choice":
		return fmt.Errorf("plan registry: setting %q: kind %q: use one of %s but choice", d.Name, d.Kind, strings.Join(settingKinds, ", "))
	case d.Default == nil:
		return fmt.Errorf("plan registry: setting %q needs a default", d.Name)
	}
	if _, dup := r.settings[d.Name]; dup {
		return fmt.Errorf("plan registry: setting %q is already registered", d.Name)
	}
	r.settings[d.Name] = d
	return nil
}

// Setting returns a registered setting.
func (r *Registry) Setting(name string) (SettingDecl, bool) {
	d, ok := r.settings[name]
	return d, ok
}

// RegisteredSettings are the registered settings, sorted by name.
func (r *Registry) RegisteredSettings() []SettingDecl {
	var out []SettingDecl
	for _, n := range keys(r.settings) {
		out = append(out, r.settings[n])
	}
	return out
}

// RegisterFunction adds a function; a second registration of a name is an
// error.
func (r *Registry) RegisterFunction(f FuncSpec) error {
	if f.Name == "" {
		return fmt.Errorf("plan registry: a function needs a name")
	}
	if f.Use != UseDerived && f.Use != UseCompose {
		return fmt.Errorf("plan registry: function %q: use must be %q or %q", f.Name, UseDerived, UseCompose)
	}
	if _, dup := r.funcs[f.Name]; dup {
		return fmt.Errorf("plan registry: function %q is already registered", f.Name)
	}
	seen := map[string]bool{}
	for _, a := range f.Args {
		if a.Name == "" || seen[a.Name] {
			return fmt.Errorf("plan registry: function %q: argument names must be set and distinct", f.Name)
		}
		seen[a.Name] = true
	}
	r.funcs[f.Name] = f
	return nil
}

// RegisterCapability adds a capability the engine has.
func (r *Registry) RegisterCapability(name string) error {
	return add(r.caps, "capability", name)
}

// RegisterSolveTarget adds a solve target a run step may name.
func (r *Registry) RegisterSolveTarget(name string) error {
	return add(r.targets, "solve target", name)
}

func add(m map[string]bool, what, name string) error {
	if name == "" {
		return fmt.Errorf("plan registry: a %s needs a name", what)
	}
	if m[name] {
		return fmt.Errorf("plan registry: %s %q is already registered", what, name)
	}
	m[name] = true
	return nil
}

// Function returns a registered function.
func (r *Registry) Function(name string) (FuncSpec, bool) {
	f, ok := r.funcs[name]
	return f, ok
}

// HasCapability reports whether the engine has the capability.
func (r *Registry) HasCapability(name string) bool { return r.caps[name] }

// HasSolveTarget reports whether the solve target is registered.
func (r *Registry) HasSolveTarget(name string) bool { return r.targets[name] }

// Functions, Capabilities and SolveTargets list the registered names, sorted.
func (r *Registry) Functions() []string    { return keys(r.funcs) }
func (r *Registry) Capabilities() []string { return keys(r.caps) }
func (r *Registry) SolveTargets() []string { return keys(r.targets) }

func keys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Missing kinds.
const (
	MissingFunction   = "function"
	MissingCapability = "capability"
	MissingSolve      = "solve_target"
)

// Missing is a name a plan uses that nobody has registered: not a load
// error, a requirement. Step is the step's id ("" for a capability the plan
// requests as a whole), Name the function, capability or target, Kind one
// of the Missing constants.
type Missing struct {
	Step, Name, Kind string
}
