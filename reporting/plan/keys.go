package plan

import (
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Key is a key the plan loader accepts: Where is "top" (the plan file's
// own keys), "setting", "movement", "solve" (a run's solve:), "step" (the
// keys every step has) or a step kind; Name is the key.
type Key struct{ Where, Name string }

// String is "<where>.<name>".
func (k Key) String() string { return k.Where + "." + k.Name }

// AcceptedKeys are every key the loader accepts, from its own tables: the
// top-level keys rawTop decodes plus the ones build and chain take out
// first (steps, settings, movements, format_version, extends, remove), the
// setting and movement keys checkKeys allows, the solve keys rawSolve
// decodes, the common step keys and each kind's (kindKeys). The compiler's
// audit (TestEveryPlanKeyActsOrIsNamed) reads this list, so a key added to
// the loader fails it until the compiler acts on the key or names it.
func AcceptedKeys() []Key {
	var out []Key
	add := func(where string, names ...string) {
		for _, n := range names {
			out = append(out, Key{where, n})
		}
	}
	add("top", yamlTags(rawTop{})...)
	add("top", "steps", "settings", "movements", yamlx.FormatVersionKey, yamlx.ExtendsKey, "remove")
	add("setting", settingKeys...)
	add("movement", movementKeys...)
	add("solve", yamlTags(rawSolve{})...)
	add("step", commonKeys...)
	for _, k := range Kinds {
		add(k, kindKeys[k]...)
	}
	return out
}

// yamlTags are a struct's yaml keys, in field order.
func yamlTags(v any) []string {
	t := reflect.TypeOf(v)
	var out []string
	for i := range t.NumField() {
		name, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ",")
		if name != "" && name != "-" && !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}
