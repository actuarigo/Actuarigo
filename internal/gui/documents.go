package gui

// Generic documents: every file the page edits (liability assumptions,
// treaties, the asset portfolio, sensitivities, financials, the projection
// and the run file) is a document kind with a schema: its fields, in the
// field table's shape (assumptionField), read from the loader's own file
// struct (the yaml tags of the struct each package's FileShape returns), and
// named and explained by a table here. A key the loader takes and the table
// does not name fails TestDocumentSchemasMatchLoaders, as the liability
// table's keys do TestAssumptionFieldsMatchLoader.

import (
	"fmt"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// The generic kinds, beside the liability table's.
const (
	kindBool     = "bool"
	kindInteger  = "integer"
	kindDate     = "date"
	kindVector   = "vector"    // numbers, as a list
	kindTextList = "text_list" // words, as a list
	kindMap      = "map"       // name -> number
	kindYAML     = "yaml"      // a value with no widget of its own: edited as YAML text
	kindVYAML    = "v_yaml"    // a Varying value with no widget of its own
	kindVText    = "v_text"    // a Varying string
	kindList     = "list"      // a list of items, each a form over Item
	// kindGroupAmounts is a list of amounts by a group the program names
	// (US4: VM-20's by exclusion test group): a row per group, never typed.
	kindGroupAmounts = "group_amounts"
	kindBlock        = "block"  // one item (a block of keys), or none
	kindItems        = "items"  // one item every record holds, or a list of named items (a GLWB's designs), or none
	kindVList        = "v_list" // a Varying list of items: rules whose values are lists of items
	kindPairs        = "pairs"  // name -> text, in order: [[name, text], ...]
)

// docKind names a document kind.
type docKind string

const (
	docLiability     docKind = "liability"
	docReinsurance   docKind = "reinsurance"
	docSensitivities docKind = "sensitivities"
	docFinancials    docKind = "financials"
	docProjection    docKind = "projection"
	docRun           docKind = "run"
	docGenerator     docKind = "generator"
	docPortfolio     docKind = "portfolio"   // a portfolio assumptions file (spec 18a): its portfolio-wide keys (AC1)
	docAssetClass    docKind = "asset_class" // an asset class's assumptions file (AC1)
	// docPortfolioStress is a sensitivity's portfolio override or
	// all-portfolios file (AC1): the portfolio's keys and its classes'
	// per-holding keys, each merged over its own file.
	docPortfolioStress docKind = "portfolio_stress"
	docStrategy        docKind = "strategy"      // a reinvestment strategy file (spec 18a)
	docPlan            docKind = "plan"          // a line's sales plan (spec 45)
	docMarket          docKind = "market"        // a market data snapshot (VB01_1e); generic editor only
	docAssetOverlay    docKind = "asset_overlay" // a regime's asset overlay (VB01_2h)
	docEntities        docKind = "entities"      // a model's entity file (VB01_1d); no page yet
	docBlocks          docKind = "blocks"        // a model's block file (VB01_1d)
	docSegments        docKind = "segments"      // a model's segment file (VB01_1d)
	docValuation       docKind = "valuation"     // a valuation's file (EB2a); the Reporting setup page edits it, no menu item
)

// documentSchema is a document kind as the page sees it.
type documentSchema struct {
	Kind   docKind           `json:"kind"`
	Label  string            `json:"label"`
	Fields []assumptionField `json:"fields"`
	// Sections are the kind's own sections, in page order; empty means
	// the liability list (Sections).
	Sections []string `json:"sections,omitempty"`
	// NotAvailable marks a kind this build cannot edit yet.
	NotAvailable bool `json:"not_available,omitempty"`
	// Header is the comment a whole file written from the page starts
	// with; "" writes a line naming the kind.
	Header string `json:"-"`
}

// meta names and explains one key of a generic document: what the page
// shows. Kind, Options and Unit override what the loader's type gives.
type meta struct {
	Name, Help, Unit, Kind, Section string
	// Placeholder is the gray text of an empty input, in place of the
	// default (assumptionField.Placeholder).
	Placeholder string
	// Example is a worked example of the value, behind the help's i
	// button (assumptionField.Example).
	Example   string
	Options   []string
	Choices   []productTypeInfo
	Default   any
	Defaulted bool
	// Prefill: a new list item starts with this key filled (its first
	// option, or default): a starting value, never a required input.
	Prefill bool
	// PrefillWith are the values a Prefill choice starts on, the first
	// the page offers, when not its first option
	// (assumptionField.PrefillWith).
	PrefillWith []string
	Legacy      bool // assumptionField.Legacy
	AbsOutside  bool // assumptionField.AbsOutside
	VecStart    int
	First       any // assumptionField.First
	// Blank is the key's blank meaning in words (assumptionField.Blank):
	// declared once, here, and shown by the page.
	Blank     string
	DependsOn *dependsOn
	Feature   string
	// Table is the shape of the table a path key names, declared once
	// here (tableSpread: a spread table): the page draws the key as the
	// standard source field on Table and its table page in that shape,
	// whatever page places it (assumptionField.TableShape).
	Table string
}

// typeKind is the field kind a Go type of a file struct reads as, and the
// struct an item or block expands to (nil for a leaf).
func typeKind(t reflect.Type) (string, reflect.Type) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if strings.HasPrefix(t.Name(), "HoldingRules[") && t.PkgPath() == "github.com/actuarigo/actuarigo/assumptions" {
		return kindVNumber, nil
	}
	if strings.HasPrefix(t.Name(), "Varying[") && t.PkgPath() == "github.com/actuarigo/actuarigo/assumptions" {
		rules, _ := t.FieldByName("rules")
		val, _ := rules.Type.Elem().FieldByName("value")
		inner, _ := typeKind(val.Type)
		switch inner {
		case kindNumber, kindInteger:
			return kindVNumber, nil
		case kindVector:
			return kindVVector, nil
		case kindText:
			return kindVText, nil
		}
		return kindVYAML, nil
	}
	if reflect.PointerTo(t).Implements(unmarshalerOld) || reflect.PointerTo(t).Implements(unmarshalerNew) {
		return kindYAML, nil
	}
	switch t.Kind() {
	case reflect.String:
		return kindText, nil
	case reflect.Float64, reflect.Float32:
		return kindNumber, nil
	case reflect.Int, reflect.Int64, reflect.Int32:
		return kindInteger, nil
	case reflect.Bool:
		return kindBool, nil
	case reflect.Interface:
		return kindYAML, nil
	case reflect.Map:
		if t.Elem().Kind() == reflect.Float64 {
			return kindMap, nil
		}
		return kindYAML, nil
	case reflect.Slice:
		e := t.Elem()
		switch e.Kind() {
		case reflect.Float64:
			return kindVector, nil
		case reflect.String:
			return kindTextList, nil
		case reflect.Struct:
			return kindList, e
		}
		return kindYAML, nil
	case reflect.Struct:
		return kindBlock, t
	}
	return kindYAML, nil
}

// isHoldingRules reports whether a file struct's field is an asset
// assumption that varies by holding (assumptions.HoldingRules).
func isHoldingRules(t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return strings.HasPrefix(t.Name(), "HoldingRules[") && t.PkgPath() == "github.com/actuarigo/actuarigo/assumptions"
}

var (
	unmarshalerOld = reflect.TypeOf((*interface {
		UnmarshalYAML(func(any) error) error
	})(nil)).Elem()
	unmarshalerNew = reflect.TypeOf((*interface{ UnmarshalYAML([]byte) error })(nil)).Elem()
)

// yamlTag is a struct field's yaml key, "" for a field the file does not
// name, and whether it is inline.
func yamlTag(f reflect.StructField) (string, bool) {
	tag := f.Tag.Get("yaml")
	name, opts, _ := strings.Cut(tag, ",")
	if strings.Contains(opts, "inline") || f.Anonymous && tag == "" {
		return "", true
	}
	if name == "-" || name == "" {
		return "", false
	}
	return name, false
}

// reflectFields lists a file struct's keys as fields: nested blocks as
// dotted keys, lists of structs as list fields with their item's fields.
// Deprecated keys (a deprecated tag) are left out.
func reflectFields(t reflect.Type, prefix string) []assumptionField {
	return reflectFieldsOf(t, prefix, false)
}

// itemReadsType is a list item's per-policy reads (assumptions.ItemReads):
// a file struct holding it reads each of its numbers per policy (UI03).
var itemReadsType = reflect.TypeFor[assumptions.ItemReads]()

// readsPerPolicy reports whether struct t's numbers read per policy.
func readsPerPolicy(t reflect.Type) bool {
	for i := 0; i < t.NumField(); i++ {
		if t.Field(i).Type == itemReadsType {
			return true
		}
	}
	return false
}

// reflectFieldsOf is reflectFields; perPolicy: the struct is a list item
// (or a block in one) whose numbers read per policy (assumptions.ItemReads),
// so each number is a varied number on the page (Default, Value, In-force,
// Table, Varies by…).
func reflectFieldsOf(t reflect.Type, prefix string, perPolicy bool) []assumptionField {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	perPolicy = perPolicy || readsPerPolicy(t)
	var out []assumptionField
	for i := 0; i < t.NumField(); i++ {
		sf := t.Field(i)
		if sf.Tag.Get("deprecated") != "" {
			continue
		}
		key, inline := yamlTag(sf)
		if inline {
			out = append(out, reflectFieldsOf(sf.Type, prefix, perPolicy)...)
			continue
		}
		if key == "" {
			continue
		}
		kind, sub := typeKind(sf.Type)
		if sf.Tag.Get("form") == "map" {
			kind = kindMap
		}
		wholeScalar := perPolicy && kind == kindInteger
		if perPolicy && (kind == kindNumber || kind == kindInteger) {
			kind = kindVNumber
		}
		switch {
		case kind == kindBlock && sf.Tag.Get("form") != "block":
			out = append(out, reflectFieldsOf(sub, prefix+key+".", perPolicy)...)
		case kind == kindList || kind == kindBlock:
			out = append(out, assumptionField{Key: prefix + key, Kind: kind, Item: reflectFields(sub, "")})
		default:
			f := assumptionField{Key: prefix + key, Kind: kind, Indexes: assumptions.FieldIndexes(sf)}
			t := sf.Type
			for t.Kind() == reflect.Pointer {
				t = t.Elem()
			}
			f.WholeScalar = wholeScalar
			f.ExactInteger = kind == kindInteger && t.Kind() == reflect.Int64
			if b := yamlx.BlankOf(sf); b.Class != "" {
				f.BlankDefault = &b
			}
			if isHoldingRules(sf.Type) {
				f.Rules = holdingRules
			}
			out = append(out, f)
		}
	}
	return out
}

// tableFileKeys are the path keys that name a table of no declared shape
// (meta.Table), by their last part: the default costs' and spreads'.
var tableFileKeys = []string{"expected_loss_table", "downgrade_table", "pbr_rating_table", "rating_columns"}

// applyMeta names each field from its meta (by key, an item's keys as
// LIST[].KEY), orders it by its section in sections, and reports the keys
// the table does not name.
func applyMeta(fields []assumptionField, metas map[string]meta, sections []string, prefix string, missing *[]string) {
	for i := range fields {
		f := &fields[i]
		full := prefix + f.Key
		m, ok := metas[full]
		if !ok {
			*missing = append(*missing, full)
		}
		f.Name, f.Label, f.Help, f.Unit, f.Example = m.Name, m.Name, m.Help, m.Unit, m.Example
		if b := f.BlankDefault; b != nil && b.NoRow != "" { // the declaration's words, as the page's coverage line gives them
			f.Help += " A policy that its table has no row for is " + b.NoRow + "."
		}
		f.Rate, f.Share = rateUnit(f.Unit)
		if m.Kind != "" {
			f.Kind = m.Kind
		}
		f.Options, f.Default, f.Defaulted, f.Prefill, f.VecStart, f.AbsOutside = m.Options, m.Default, m.Defaulted, m.Prefill, m.VecStart, m.AbsOutside
		f.PrefillWith = m.PrefillWith
		f.DependsOn, f.Feature, f.Choices, f.First = m.DependsOn, m.Feature, m.Choices, m.First
		f.TableShape = m.Table
		f.IsTable = m.Table != "" || f.Kind == kindPath && slices.Contains(tableFileKeys, full[strings.LastIndex(full, ".")+1:])
		if m.Blank != "" {
			f.Blank = m.Blank
		}
		if b := f.BlankDefault; b != nil && b.Class == yamlx.Multiplicative {
			f.Blank = b.Readback()
			if x, ok := b.Number(); ok {
				f.First = x
			}
		} else if b != nil && f.Blank != "" {
			b.Value, b.Help = f.Blank, ""
		}
		f.Legacy = m.Legacy
		f.Placeholder = m.Placeholder
		f.Section = m.Section
		if f.Section == "" {
			f.Section = "General"
		}
		if f.Name == "" {
			f.Name = humanKey(f.Key)
			f.Label = f.Name
		}
		if len(f.Item) > 0 {
			applyMeta(f.Item, metas, sections, full+"[].", missing)
		}
		f.Order = (slices.Index(sections, f.Section)+1)*10000 + i
	}
}

// humanKey is a key in words, for a field the table has not named yet.
func humanKey(key string) string {
	k := key[strings.LastIndex(key, ".")+1:]
	k = strings.ReplaceAll(k, "_", " ")
	if k == "" {
		return key
	}
	return strings.ToUpper(k[:1]) + k[1:]
}

// liabilityLists are the item schemas of the liability table's list and
// block fields, from the loader's structs.
var liabilityLists = func() map[string][]assumptionField {
	out := map[string][]assumptionField{}
	for k, v := range assumptions.FileShapes() {
		out[k] = reflectFields(reflect.TypeOf(v), "")
	}
	return out
}()

// listShape is a liability list or block field's item schema and whether
// it is a list (or a block), by its list key (listKey); nil for a field
// that is neither.
func listShape(key string) ([]assumptionField, string) {
	switch k := listKey(key); k {
	case "strategies", "secondary_guarantees", "riders", "expenses.items", "commissions.items":
		return liabilityLists[k], kindList
	case "survival_benefits", "rate_by_declaration":
		return liabilityLists[k], kindVList
	case "glwb":
		return liabilityLists[k], kindItems
	}
	return nil, ""
}

// listKey names a liability list field's items (assumptions.FileShapes,
// liabilityItemMeta's prefix): the expenses' and commissions' items by
// their whole key, the rest by the key's last part (a FIA's or IUL's
// strategies alike).
func listKey(key string) string {
	if key == "expenses.items" || key == "commissions.items" {
		return key
	}
	return key[strings.LastIndex(key, ".")+1:]
}

// buildSchema builds a generic document kind's schema from its file
// struct and meta table, its fields ordered by the kind's own sections
// (none: the liability list); missing lists the keys the table does not
// name.
func buildSchema(kind docKind, label string, shape any, metas map[string]meta, sections ...string) (documentSchema, []string) {
	fields := reflectFields(reflect.TypeOf(shape), "")
	var missing []string
	applyMeta(fields, metas, sectionsOr(sections), "", &missing)
	vecLabels(fields)
	markBlocks(fields)
	return documentSchema{Kind: kind, Label: label, Fields: fields, Sections: sections}, missing
}

// vecLabels names each vector's cells from its key: projection year for
// *_by_projection_year, policy year for *_by_policy_year, else year.
func vecLabels(fields []assumptionField) {
	for i := range fields {
		f := &fields[i]
		if strings.Contains(f.Kind, "vector") {
			switch {
			case strings.HasSuffix(f.Key, "_by_projection_year"):
				f.VecLabel = "projection year"
			case strings.HasSuffix(f.Key, "_by_policy_year"):
				f.VecLabel = "policy year"
			case f.Key == "prepayment.cpr": // by loan year from origination
				f.VecLabel = "loan year"
			default:
				f.VecLabel = "year"
			}
		}
		vecLabels(f.Item)
	}
}

// sectionsOr is a kind's own sections, or the liability list when it has
// none.
func sectionsOr(own []string) []string {
	if len(own) > 0 {
		return own
	}
	return Sections
}

// assetShapes are the asset kinds whose loaders read operators, with the
// shape each file decodes into (assets.NumericKeys); and the financials,
// whose earned rate a sensitivity's override may scale or add to (SN3a §4).
var assetShapes = map[docKind]any{
	docPortfolio:       assets.PortfolioFileShape(),
	docAssetClass:      assets.ClassFileShape(),
	docPortfolioStress: assets.PortfolioLayerShape(),
	docStrategy:        assets.StrategyFileShape(),
	docFinancials:      financials.FileShape(),
}

// operatorsOf marks the fields of an asset kind's schema that take an
// operator ({times: x}, {plus: x}): its loader's number keys
// (assets.NumericKeys), as a liability field's Operator is
// assumptions.NumericKeys'. Declared by the loader's types, never by a
// list here.
func operatorsOf(s documentSchema, missing []string) (documentSchema, []string) {
	numeric := map[string]bool{}
	for _, k := range assets.NumericKeys(assetShapes[s.Kind]) {
		numeric[k.Key] = true
	}
	for i := range s.Fields {
		s.Fields[i].Operator = numeric[s.Fields[i].Key]
	}
	return s, missing
}

// runFileShape is the run file as its yaml tags give it.
type runFileShape = runner.RunFile

// documentSchemas are every kind's schema, and the keys each kind's table
// leaves unnamed (TestDocumentSchemasMatchLoaders reports them).
var documentSchemas, unnamedKeys = func() (map[docKind]documentSchema, map[docKind][]string) {
	out := map[docKind]documentSchema{}
	missing := map[docKind][]string{}
	add := func(s documentSchema, m []string) {
		out[s.Kind] = s
		missing[s.Kind] = m
	}
	add(buildSchema(docReinsurance, "Reinsurance treaties", reinsurance.FileShape(), treatyMeta))
	add(operatorsOf(buildSchema(docPortfolio, "Portfolio assumptions", assets.PortfolioFileShape(), portfolioMeta, portfolioSections...)))
	add(operatorsOf(buildSchema(docAssetClass, "Class assumptions", assets.ClassFileShape(), classMeta, classSections...)))
	add(operatorsOf(buildSchema(docPortfolioStress, "Portfolio sensitivity", assets.PortfolioLayerShape(), stressMeta(), classSections...)))
	add(operatorsOf(buildSchema(docStrategy, "Reinvestment strategy", assets.StrategyFileShape(), strategyMeta, strategySections...)))
	sens, m := buildSchema(docSensitivities, "Sensitivities", runner.SensitivitiesFileShape(), sensitivityMeta)
	sens.Header = sensitivitiesHeader
	add(sens, m)
	add(operatorsOf(buildSchema(docFinancials, "Financial statements", financials.FileShape(), financialsMeta, financialsSections...)))
	add(buildSchema(docProjection, "Projection", projection.SettingsFileShape(), projectionMeta))
	add(buildSchema(docRun, "Run", runFileShape{}, runMeta))
	add(buildSchema(docGenerator, "Scenario generator", generate.FileShape(), generatorMeta(), generatorSections...))
	add(buildSchema(docPlan, "Sales plan", runner.PlanFileShape(), planMeta))
	add(buildSchema(docMarket, "Market data snapshot", scenarios.MarketFileShape(), marketMeta))
	// The asset overlay is a regime package's file: no menu item shows it
	// until the reporting pages (the 02_gui series) open package files.
	overlay, om := buildSchema(docAssetOverlay, "Asset overlay", assets.OverlayFileShape(), overlayMeta, overlaySections...)
	overlay.NotAvailable = true
	add(overlay, om)
	// The valuation file: the Reporting setup page saves its keys (P11);
	// its rows declare every key's blank, the US stat basis's us_stat:
	// among them (US2b §4).
	valuation, vm := buildSchema(docValuation, "Valuation", reporting.ValuationFileShape(), valuationMeta)
	valuation.NotAvailable = true
	add(valuation, vm)
	// The structure files have no page yet (VB02's Structure page): the
	// generic /api/doc reads and writes them, no menu item shows them.
	for _, st := range []struct {
		kind  docKind
		label string
		shape any
		metas map[string]meta
	}{{docEntities, "Entities", projection.EntitiesFileShape(), entitiesMeta}, {docBlocks, "Blocks", projection.BlocksFileShape(), blocksMeta},
		{docSegments, "Segments", projection.SegmentsFileShape(), segmentsMeta}} {
		sch, m := buildSchema(st.kind, st.label, st.shape, st.metas)
		sch.NotAvailable = true
		add(sch, m)
	}
	return out, missing
}()

// liabilitySchema is the liability table with its list and block fields'
// item schemas.
func liabilitySchema() documentSchema {
	fields := liabilityFields()
	for i := range fields {
		fields[i].Described = hasDescriber(fields[i].Key)
	}
	return documentSchema{Kind: docLiability, Label: "Liability assumptions", Fields: fields}
}

// liabilityFields are the liability fields as the schema serves them, the
// lists' item schemas filled in, without the read-back flag (which reads
// the describers, some of which read these).
func liabilityFields() []assumptionField {
	fields := cloneSchemaFields(assumptionFields)
	for i := range fields {
		if item, shape := listShape(fields[i].Key); item != nil {
			var missing []string
			fields[i].Item = cloneSchemaFields(item)
			applyMeta(fields[i].Item, liabilityItemMeta, Sections, listKey(fields[i].Key)+"[].", &missing)
			fields[i].Shape = shape
			if keys := assumptions.ItemKeys(fields[i].Key); isNamedList(fields[i].Key) {
				for j := range fields[i].Item {
					fields[i].Item[j].HeldWith = keys[fields[i].Item[j].Key].All()
				}
			}
		}
	}
	vecLabels(fields)
	markBlocks(fields)
	return fields
}

// cloneSchemaFields copies the field tree and blank defaults so applyMeta,
// vecLabels, and markBlocks never write into the shared schema templates.
func cloneSchemaFields(fields []assumptionField) []assumptionField {
	out := slices.Clone(fields)
	for i := range out {
		f := &out[i]
		f.Item = cloneSchemaFields(f.Item)
		if f.BlankDefault != nil {
			b := *f.BlankDefault
			f.BlankDefault = &b
		}
	}
	return out
}

// schemaFor returns a kind's schema.
// upgradeKind is the upgrade package's kind of a document kind: a
// portfolio sensitivity file is a portfolio file's.
func upgradeKind(kind docKind) string {
	if kind == docPortfolioStress {
		return upgrade.KindPortfolio
	}
	return string(kind)
}

func schemaFor(kind docKind) (documentSchema, error) {
	if kind == docLiability {
		return liabilitySchema(), nil
	}
	s, ok := documentSchemas[kind]
	if !ok {
		return documentSchema{}, fmt.Errorf("unknown document kind %q", kind)
	}
	return s, nil
}
