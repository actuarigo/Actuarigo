package assumptions

// The settings of a block (crediting, a market value adjustment, a rate with
// a floor), read from the loader's own file shapes: which there are, which
// say where a rate comes from, and which stand for one another. An
// every-product sensitivity merges the ones it gives into each product's.

import (
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// alternatives are the settings that stand for one another: a block gives one
// of each group it has.
var alternatives = [][]string{
	{"rate", "scale", "tenor", "earned_rate"},
	{"last_year", "years"},
	{"renewal", "hold_stub"},
	{"nonforfeiture_minimum", "pct_of_face", "greatest_of", "least_of"},
	{"face_growth", "face_by_policy_year"},
}

// SettingsOf are the settings of the block at a dotted key, in the order of
// its file shape; nil for a key that is no block. A field that does not take
// one of its shape's says so (tag without).
func SettingsOf(key string) []string {
	f := reflect.StructField{Type: reflect.TypeFor[liabilityFile]()}
	for _, name := range strings.Split(key, ".") {
		found := false
		eachKey(shapeOf(f.Type), func(k string, sf reflect.StructField) {
			if k == name {
				f, found = sf, true
			}
		})
		if !found {
			return nil
		}
	}
	return slices.DeleteFunc(shapeKeys(shapeOf(f.Type)), func(k string) bool { return k == f.Tag.Get("without") })
}

// SourceKeys are the settings of the block at key that together say where a
// rate comes from (a rate, or a tenor with its scale and spread); nil for a
// block that is no rate.
func SourceKeys(key string) []string {
	keys := SettingsOf(key)
	if !slices.Contains(keys, "tenor") {
		return nil
	}
	source := shapeKeys(reflect.TypeFor[creditingSourceFile]())
	return slices.DeleteFunc(keys, func(k string) bool { return !slices.Contains(source, k) })
}

// Alternatives are the other settings of the block at key that the one named
// name takes the place of.
func Alternatives(key, name string) []string {
	return slices.DeleteFunc(SettingsOf(key), func(k string) bool { return k == name || !alternative(k, name) })
}

func alternative(a, b string) bool {
	return slices.ContainsFunc(alternatives, func(g []string) bool { return slices.Contains(g, a) && slices.Contains(g, b) })
}

// PartsLeft are the settings of the block at key that n, a map of some of
// them, does not give: none where it gives, or clears (~), every one, so that
// nothing of a block it merges into is left. Of settings that stand for one
// another one is enough.
func PartsLeft(key string, n *yamlx.Node) []string {
	var left []string
	keys := SettingsOf(key)
	source := SourceKeys(key)
	for _, k := range keys {
		switch {
		case n.Get(k) != nil,
			slices.Contains(source, k) && !slices.Contains(alternatives[0], k) && !gives(n, "tenor") && !gives(n, "earned_rate"), // a scale or spread, read only beside those
			slices.ContainsFunc(keys, func(o string) bool { return alternative(k, o) && gives(n, o) }),
			slices.ContainsFunc(left, func(o string) bool { return alternative(k, o) }):
			continue
		}
		left = append(left, k)
	}
	return left
}

// shownChosen are the choices a page shows made while the file gives none, the
// loader's blank (an MVA's standard formula, a generational improvement):
// nothing on the page is left to give.
var shownChosen = []string{"formula", "limit_to_surrender_charge", "type", "face", "accidental_deaths"}

// RulesLeft are the settings of the block at key that n must still give to
// replace rules whole: PartsLeft, but those whose blank the page states
// beside what n gives. A crediting's issue rate is its renewal rate (or, the
// current rate kept, needed only by a run with new sales, which says so), and
// its ceiling is drawn only while a rate reads the scenarios or the earned
// rate; an improvement runs without end; a tenor is read with a scale of 1 and
// no spread; an MVA's period is the guarantee period, but for one with a
// reference rate (an FIA's), whose blank is 12 months.
func RulesLeft(key string, n *yamlx.Node) []string {
	reads := slices.ContainsFunc(n.Values, func(v *yamlx.Node) bool { return gives(v, "tenor") || gives(v, "earned_rate") })
	follows := !slices.Contains(SettingsOf(key), "reference_rate")
	return slices.DeleteFunc(PartsLeft(key, n), func(k string) bool {
		return k == "issue" || k == "ceiling" && !reads || k == "last_year" || k == "scalar" || k == "spread" ||
			k == "period_months" && follows || slices.Contains(shownChosen, k)
	})
}

// StandsAlone reports whether n, some settings of the block at key, says all
// a product without that block (base) needs to run it: the settings left out
// are blanks that change nothing, as the crediting's and a rate's are. A
// dynamic lapse, a market value adjustment and an ART scale need every one
// (left out, a market rate reads 0), an improvement its rate or scale, a
// block inside the post-level term a post-level term (the product's, or the
// file's own, doc: its ART scale whole), and a rate of the dividends some
// dividends.
func StandsAlone(key string, n, doc, base *yamlx.Node) bool {
	settings := SettingsOf(key)
	has := func(k string) bool { return slices.Contains(settings, k) }
	art := has("start_age") && has("rates")
	switch parent, _, inside := strings.Cut(key, "."); {
	case key == "dividends":
		return !slices.ContainsFunc(n.Keys, func(k string) bool { return slices.Contains(dividendRates, k) }) ||
			slices.ContainsFunc(n.Keys, func(k string) bool { return !slices.Contains(dividendRates, k) && gives(n, k) })
	case has("scale") && has("base_year"):
		return gives(n, "rate") || gives(n, "scale")
	case inside && parent == "post_level_term" && !gives(base, parent):
		scale := doc.At(artScaleKey)
		return scale != nil && scale.Kind != yamlx.NullNode && (scale.Kind != yamlx.MapNode || len(RulesLeft(artScaleKey, scale)) == 0) &&
			(!art || len(RulesLeft(key, n)) == 0)
	case has("sensitivity"), has("renews"), art:
		return len(RulesLeft(key, n)) == 0
	}
	return true
}

// artScaleKey is what makes a post-level term: its ART premium scale.
const artScaleKey = "post_level_term.art_premium_per_1000"

// dividendRates are the dividends' settings that say what a dividend earns:
// of nothing where no dividend is given.
var dividendRates = []string{"accumulation_rate", "interest_adjustment"}

// SourceClash is the pair of sources the block at key would hold of its rate,
// n's (given) and the one in base that n neither replaces nor clears (own):
// a rate comes from one of them, so no loader takes both. "" with none. (A
// base's rate of 0 beside a tenor is none.)
func SourceClash(key string, n, base *yamlx.Node) (given, own string) {
	settings := SettingsOf(key)
	if base == nil || base.Kind != yamlx.MapNode || !slices.Contains(settings, "rate") || SourceKeys(key) == nil && !slices.Contains(settings, "base_year") {
		return "", ""
	}
	for _, g := range alternatives[0] {
		for _, o := range alternatives[0] {
			if g == o || !slices.Contains(settings, g) || !slices.Contains(settings, o) || !gives(n, g) || n.Get(o) != nil || !gives(base, o) {
				continue
			}
			if x := base.Get(o); o == "rate" && g == "tenor" && x.Kind == yamlx.ScalarNode && x.Raw != "" && strings.Trim(x.Raw, "0.") == "" {
				continue
			}
			return g, o
		}
	}
	return "", ""
}

// shapeOf is the struct a key's map decodes into: through pointers, the
// values of a varied input, and the map form of one that also takes a number.
func shapeOf(t reflect.Type) reflect.Type {
	for {
		if t.Kind() == reflect.Pointer {
			t = t.Elem()
			continue
		}
		if m, ok := t.MethodByName("Values"); ok && m.Type.NumOut() == 1 && m.Type.Out(0).Kind() == reflect.Slice {
			t = m.Type.Out(0).Elem()
			continue
		}
		if f, ok := reflect.New(t).Interface().(mappingForm); ok {
			sf, _ := t.FieldByName(f.mappingField())
			t = sf.Type
			continue
		}
		return t
	}
}

// eachKey calls do with every key of a file shape, its inline blocks' too,
// but one read only to be refused.
func eachKey(t reflect.Type, do func(name string, f reflect.StructField)) {
	if t.Kind() != reflect.Struct {
		return
	}
	for i := range t.NumField() {
		f := t.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("yaml"), ",")
		switch {
		case !f.IsExported() || name == "-" || f.Tag.Get("deprecated") == "refused":
		case strings.Contains(opts, "inline"):
			eachKey(shapeOf(f.Type), do)
		case name != "":
			do(name, f)
		}
	}
}

func shapeKeys(t reflect.Type) []string {
	var out []string
	eachKey(t, func(name string, _ reflect.StructField) { out = append(out, name) })
	return out
}
