package assets

import (
	"fmt"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/layout"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Asset classes (AC1): a portfolio is a list of classes, each one holdings
// file of one class type with a name, its companion files (a bond class's
// principal and call schedules, a mortgage class's penalties), an external
// class's cash flow files, and its own assumptions file (portfolio.go,
// ClassAssumptions), read for its holdings only. The type is the class's
// record (bond, mortgage, structured or external holdings) and, for some,
// a value its format fixes: a structure (cmbs, clo, abs) or the statement
// schedule BA. A blank type is read from the format; a structured format
// that reads structure from a column is type structured (several
// structures in one file). The engine reads every row as it would without
// a class: the type is checked against the format's record, never against
// the rows.

// The class types, as a class entry's type: names them.
const (
	ClassBonds      = "bonds"
	ClassCML        = "cml"
	ClassCMBS       = "cmbs"
	ClassCLO        = "clo"
	ClassABS        = "abs"
	ClassScheduleBA = "schedule_ba"
	ClassExternal   = "external"
	// ClassStructured is a structured format that reads structure from a
	// column (CMBS, CLO and ABS rows in one file).
	ClassStructured = "structured"
)

// ClassTypes are the class types a class entry may name, in the New asset
// class dialog's order, then structured (read from a format, or named).
var ClassTypes = []string{ClassBonds, ClassCML, ClassCMBS, ClassCLO, ClassABS, ClassScheduleBA, ClassExternal, ClassStructured}

// ClassRecord is the holdings record a class type reads.
func ClassRecord(typ string) string {
	switch typ {
	case ClassBonds, ClassScheduleBA:
		return RecordBondHoldings
	case ClassCML:
		return RecordMortgageHoldings
	case ClassCMBS, ClassCLO, ClassABS, ClassStructured:
		return RecordStructuredHoldings
	case ClassExternal:
		return RecordExternalHoldings
	}
	return ""
}

// ClassCompanions are the companion records a class type takes.
func ClassCompanions(typ string) []string {
	switch typ {
	case ClassBonds, ClassScheduleBA:
		return []string{RecordPrincipalSchedule, RecordBondCallSchedule}
	case ClassCML:
		return []string{RecordMortgagePenalties}
	}
	return nil
}

// layoutConstant is the constant value a layout gives field ("" when it
// reads the field from a column, or does not map it).
func layoutConstant(l *layout.Layout, field string) string {
	for _, m := range l.Mappings() {
		if m.Field == field && m.Constant != nil {
			return strings.TrimSpace(*m.Constant)
		}
	}
	return ""
}

// ClassTypeOf is the class type a holdings format reads: its record, then
// a constant structure (cmbs, clo, abs; structured when it reads structure
// from a column) or a constant statement_schedule BA on a bond format. ""
// for a format that is not a holdings record.
func ClassTypeOf(l *layout.Layout) string {
	switch l.Catalogue().RecordName() {
	case RecordBondHoldings:
		if strings.EqualFold(layoutConstant(l, "statement_schedule"), "BA") {
			return ClassScheduleBA
		}
		return ClassBonds
	case RecordMortgageHoldings:
		return ClassCML
	case RecordStructuredHoldings:
		if s := strings.ToLower(layoutConstant(l, "structure")); slices.Contains(Structures, s) {
			return s
		}
		return ClassStructured
	case RecordExternalHoldings:
		return ClassExternal
	}
	return ""
}

// checkClassType checks a class's format reads its type's record: a cmbs,
// clo or abs format that maps structure as a constant gives that structure.
// legacy is the built-in legacy holdings layout (bonds and external rows in
// one file), which a bonds or external class may read.
func checkClassType(typ string, l *layout.Layout, legacy bool) error {
	if legacy {
		if typ != ClassBonds && typ != ClassExternal {
			return fmt.Errorf("type %s, and its format is %s (bond and external rows): give it type %s or %s", typ, BuiltinLegacyHoldings, ClassBonds, ClassExternal)
		}
		return nil
	}
	rec := l.Catalogue().RecordName()
	if want := ClassRecord(typ); rec != want {
		return fmt.Errorf("type %s reads a %s format, and its format's record is %s: give the class the type of its format, or a %s format", typ, want, rec, want)
	}
	switch typ {
	case ClassCMBS, ClassCLO, ClassABS:
		if s := strings.ToLower(layoutConstant(l, "structure")); s != "" && s != typ {
			return fmt.Errorf("type %s, and its format gives every row structure %s: give the class type %s, or the format structure %s", typ, s, s, typ)
		}
	}
	return nil
}

// The class file keys only some class types take (SN1b), each with the
// types it is for: a sensitivity's layer merges over every class of a
// portfolio, and a key a class's type does not take is left out of that
// class's layer (ClassLayersFor), as an every-product file leaves a
// product alone. A key not listed (investment_expense, defaults) is every
// type's. The GUI's placement table (internal/gui assetHomes) is checked
// against it.
var classKeyTypes = map[string][]string{
	"require_scenario_cashflows": {ClassExternal},
	"calls":                      {ClassBonds, ClassScheduleBA},
	"extension":                  {ClassCML, ClassCMBS, ClassStructured},
	"prepayment":                 {ClassCML},
}

// ClassTakes reports whether a class of type typ takes key, a class file's
// per-holding key (dotted: calls.threshold is calls'). A type not known
// ("": a format that does not load) takes every key.
func ClassTakes(typ, key string) bool {
	top, _, _ := strings.Cut(key, ".")
	types, ok := classKeyTypes[top]
	return !ok || typ == "" || slices.Contains(types, typ)
}

// takes reports whether a class of one of types takes key (nil types: a
// class whose type is not known takes every key).
func takes(types []string, key string) bool {
	return types == nil || slices.ContainsFunc(types, func(t string) bool { return ClassTakes(t, key) })
}

// LayerTypes are the class types a sensitivity's layer sees the class as:
// its own type, else its holdings format's (ClassTypeOf); the built-in
// legacy layout's bonds and external rows; nil when nothing says (a format
// that does not load).
func (k ClassSpec) LayerTypes() []string {
	switch {
	case k.Type != "":
		return []string{k.Type}
	case k.Holdings.Layout == BuiltinLegacyHoldings:
		return []string{ClassBonds, ClassExternal}
	case k.Holdings.Layout == "" || strings.HasPrefix(k.Holdings.Layout, "builtin:"):
		return nil
	}
	l, err := LoadLayout(k.Holdings.Layout)
	if err != nil || ClassTypeOf(l) == "" {
		return nil
	}
	return []string{ClassTypeOf(l)}
}

// NotTaken are the top-level keys of a layer (its parsed tree) a class of
// types (LayerTypes) does not take, in the file's order.
func NotTaken(types []string, doc *yamlx.Node) []string {
	if doc == nil || doc.Kind != yamlx.MapNode {
		return nil
	}
	var out []string
	for _, k := range doc.Keys {
		if slices.Contains(classTopKeys, k) && !takes(types, k) {
			out = append(out, k)
		}
	}
	return out
}

// TakenByNone are the top-level keys of a layer no class of the
// portfolios takes (each class's LayerTypes), in the file's order: a key a
// sensitivity gives that changes nothing, which is its error.
func TakenByNone(ps []PortfolioSpec, doc *yamlx.Node) []string {
	if doc == nil || doc.Kind != yamlx.MapNode {
		return nil
	}
	var classes [][]string
	for _, p := range ps {
		for _, k := range p.Classes {
			classes = append(classes, k.LayerTypes())
		}
	}
	var out []string
	for _, key := range doc.Keys {
		if _, some := classKeyTypes[key]; some && !slices.ContainsFunc(classes, func(types []string) bool { return takes(types, key) }) {
			out = append(out, key)
		}
	}
	return out
}

// ClassLayersFor are layers as a class of types (LayerTypes) takes them:
// each without the keys the class does not take (NotTaken); the layers
// themselves when the types are not known.
func ClassLayersFor(types []string, layers []yamlx.Layer) []yamlx.Layer {
	if types == nil || len(layers) == 0 {
		return layers
	}
	out := make([]yamlx.Layer, len(layers))
	for i, ly := range layers {
		edit := ly.Edit
		out[i] = yamlx.Layer{Path: ly.Path, Edit: func(doc *yamlx.Node) error {
			if edit != nil {
				if err := edit(doc); err != nil {
					return err
				}
			}
			for _, k := range NotTaken(types, doc) {
				doc.Delete(k)
			}
			return nil
		}}
	}
	return out
}

// layers are a portfolio's layers as the class takes them (ClassLayersFor
// its LayerTypes); its format is read only when there are layers.
func (k ClassSpec) layers(layers []yamlx.Layer) []yamlx.Layer {
	if len(layers) == 0 {
		return layers
	}
	return ClassLayersFor(k.LayerTypes(), layers)
}

// CheckTaken is the error for a layer's per-holding keys no class of the
// portfolios takes (TakenByNone), naming the file and the classes, as an
// all-lines file's key no line takes is (internal/runner readAllLines).
func CheckTaken(file string, ps []PortfolioSpec, doc *yamlx.Node) error {
	none := TakenByNone(ps, doc)
	if len(none) == 0 {
		return nil
	}
	var classes []string
	for _, p := range ps {
		for _, k := range p.Classes {
			classes = append(classes, k.Label()+" ("+TypesWord(k.LayerTypes())+")")
		}
	}
	return fmt.Errorf("%s: no asset class of the selected portfolios takes %s (classes %s)", file, strings.Join(none, ", "), strings.Join(classes, ", "))
}

// Label is the class's name: its own, or its holdings file's name without
// the extension.
func (k ClassSpec) Label() string { return k.name() }

// TypesWord names a class's types (LayerTypes): "bonds", "bonds and
// external", "any type" when they are not known.
func TypesWord(types []string) string {
	if len(types) == 0 {
		return "any type"
	}
	return strings.Join(types, " and ")
}
