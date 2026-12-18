package gui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func roundTripRule(value any) any {
	return []any{map[string]any{"when": map[string]any{}, "value": value}}
}

// roundTripSample supplies page values, not engine configuration. A row
// is exercised on its own against the same initial page values as its
// subsequent clear, so one row's edit cannot mask another row's failure.
func roundTripSample(f assumptionField) any {
	if len(f.Item) > 0 {
		for _, child := range f.Item {
			if !child.Legacy && len(child.Item) == 0 {
				return (fieldFixture{[]assumptionField{f, child}}).value(roundTripSample(child))
			}
		}
	}
	if f.List {
		return []any{"test"}
	}
	switch f.Kind {
	case kindBool:
		return true
	case kindInteger:
		if f.ExactInteger {
			return "2"
		}
		return float64(2)
	case kindNumber:
		return 0.375
	case kindDate:
		return "2028-06-30"
	case kindChoice, kindVChoice:
		v := "test"
		if len(f.Options) > 0 {
			v = f.Options[0]
		}
		for _, option := range f.Options {
			if option != "" && !sameValue(f.Default, option) {
				v = option
				break
			}
		}
		if f.Kind == kindVChoice {
			return roundTripRule(v)
		}
		return v
	case kindCorridor:
		return "none"
	case kindTextList:
		return []any{"test"}
	case kindMap:
		return map[string]any{"test": 0.375}
	case kindPairs:
		return []any{[]any{"test", "test.csv"}}
	case kindVector:
		return []any{0.375, 0.625}
	case kindVVector, kindVVectorEnding:
		return roundTripRule([]any{0.375, 0.625})
	case kindPath:
		return "test.csv"
	case kindVPath, kindVRiderRate:
		return roundTripRule("test.csv")
	case kindVNumber, kindVRate:
		return roundTripRule(0.375)
	case kindVText:
		return roundTripRule("test")
	case kindRateTable:
		return "test.csv"
	case kindAgeSteps:
		return []any{map[string]any{"age": 60, "value": 0.375}}
	case kindVJumpTable:
		return roundTripRule([]any{[]any{1.2, 0.375}})
	case kindVART:
		return roundTripRule(map[string]any{"start_age": 60, "rates": []any{0.375}})
	case kindVCashValue:
		return roundTripRule(map[string]any{"pct_of_face": map[string]any{"by_policy_year": []any{0.375}}})
	case kindVDeathBenefit:
		return roundTripRule(map[string]any{"face_by_policy_year": []any{1, 0.9}})
	case kindVLimitedDeathBenefit:
		return roundTripRule(map[string]any{"periods": []any{map[string]any{"to_month": 12, "face_share": 0.375}}})
	case kindVAgeBands:
		return roundTripRule([]any{map[string]any{"to_age": 64, "share": 0.375}, map[string]any{"share": 0.5}})
	case kindVCrediting:
		return roundTripRule(map[string]any{"guarantee_months": 12})
	case kindVImprove:
		return roundTripRule(map[string]any{"rate": 0.01, "type": "generational", "base_year": 2025})
	case kindVMVA:
		return roundTripRule(map[string]any{"period_months": 12})
	case kindVDynamicLapse:
		return roundTripRule(map[string]any{"sensitivity": 0.375, "floor": 0.5, "cap": 2.0})
	case kindVModalFactors:
		return roundTripRule(map[string]any{"annual": 1, "monthly": 0.085})
	case kindVItemList:
		return roundTripRule([]any{map[string]any{"name": "test"}})
	case kindVYAML:
		return roundTripRule(map[string]any{"test": 0.375})
	case kindYAML, kindGroupAmounts:
		return map[string]any{"test": 0.375}
	default:
		return "test"
	}
}

// fieldFixture maps a row to its page value through its list or block
// ancestors. The remaining items are deliberately left blank.
type fieldFixture struct {
	path []assumptionField
}

func roundTripShape(f assumptionField) string {
	if f.Shape != "" {
		return f.Shape
	}
	return f.Kind
}

func (f fieldFixture) value(v any) any {
	for i := len(f.path) - 2; i >= 0; i-- {
		row := f.path[i]
		out := map[string]any{}
		if v != nil {
			out[f.path[i+1].Key] = v
		}
		v = out
		switch roundTripShape(row) {
		case kindList:
			v = []any{out}
		case kindVList:
			v = roundTripRule([]any{out})
		}
	}
	return v
}

func (f fieldFixture) read(v any) any {
	for i, row := range f.path[:len(f.path)-1] {
		if shape := roundTripShape(row); shape == kindVList {
			rules, _ := decodeRules(v)
			if len(rules) != 1 {
				return nil
			}
			v = rules[0].Value
		}
		if shape := roundTripShape(row); shape == kindList || shape == kindVList {
			list, _ := v.([]any)
			if len(list) != 1 {
				return nil
			}
			v = list[0]
		}
		item, _ := v.(map[string]any)
		v = item[f.path[i+1].Key]
	}
	return v
}

func eachFieldFixture(fields []assumptionField, path []assumptionField, visit func(fieldFixture)) {
	for _, f := range fields {
		if f.Legacy {
			continue
		}
		next := append(slices.Clone(path), f)
		visit(fieldFixture{next})
		eachFieldFixture(f.Item, next, visit)
	}
}

func TestEveryEditableFieldSaveReload(t *testing.T) {
	s := &Server{}
	dir := t.TempDir()
	schemas := maps.Clone(documentSchemas)
	schemas[docLiability] = liabilitySchema()
	count, boolean := 0, 0
	for _, kind := range slices.Sorted(maps.Keys(schemas)) {
		schema := schemas[kind]
		eachFieldFixture(schema.Fields, nil, func(field fieldFixture) {
			count++
			top, leaf := field.path[0], field.path[len(field.path)-1]
			product := ""
			if kind == docLiability {
				for _, p := range productTypeList() {
					if !top.appliesTo(p.ID) {
						continue
					}
					product = p.ID
					if home := layoutFor(product).sectionOf(top.Key); home != "" {
						break
					}
				}
			}
			name := replayName(kind, schema, field, product)
			// Keep the input labels for owner triage and keys for unambiguous
			// subtest names (several inputs share a label on different controls).
			id := fixtureID(kind, field)
			t.Run(id, func(t *testing.T) {
				path := filepath.Join(dir, fmt.Sprintf("edit-%d.yaml", count))
				if err := os.WriteFile(path, []byte("# Blank test file.\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				baseline, err := s.loadDoc(kind, path, product)
				if err != nil {
					t.Fatal(err)
				}
				values := maps.Clone(baseline.Values)
				// A key only drawn for one dividend method uses that method.
				if top.Method != "" {
					values["dividends.method"] = top.Method
				}
				roundTrip := func(step string, edit any) {
					value := edit
					if edit == nil && leaf.Kind == kindVNumber {
						value = roundTripRule(nil)
					}
					values[top.Key] = field.value(value)
					req := docReq{Kind: kind, Path: path, Product: product, Values: values}
					text, _, err := s.emitDoc(req)
					if err != nil {
						t.Fatalf("%s %s: save %v", name, step, err)
					}
					if err := os.WriteFile(path, text, 0o644); err != nil {
						t.Fatal(err)
					}
					again, err := s.loadDoc(kind, path, product)
					if err != nil {
						t.Fatalf("%s %s: reload %v", name, step, err)
					}
					got := field.read(again.Values[top.Key])
					want := edit
					if edit == nil {
						want = field.read(baseline.Values[top.Key])
					}
					// A first edit can open a previously absent feature block.
					// Clearing its field removes the typed value, but the page
					// can now read the declared default of the open block.
					defaulted := edit == nil && kind == docLiability && len(field.path) == 1 && leaf.Defaulted &&
						sameValue(jsonRound(defaultValue(leaf)), got)
					if !defaulted && !sameValue(want, got) {
						t.Errorf("%s %s: reopened %v, want %v", name, step, got, want)
					}
					values = again.Values
				}
				if leaf.Kind == kindBool {
					boolean++
					roundTrip("on", true)
					roundTrip("off", false)
					roundTrip("back on", true)
				} else {
					roundTrip("set", roundTripSample(leaf))
				}
				roundTrip("cleared", nil)
			})
		})
	}
	switches := 0
	for _, ft := range features {
		if ft.Page != "" || ft.Pick != "" {
			continue
		} // neither is a document switch
		product := ""
		for _, id := range productIDs() {
			if takesFeature(ft, id) {
				product = id
				break
			}
		}
		if product == "" {
			continue
		}
		switches++
		t.Run("switch/"+ft.Name, func(t *testing.T) {
			path := filepath.Join(dir, "feature-"+ft.Name+".yaml")
			// Save using the same none-values the shared form sends when
			// switching off. Give on-state fields their form samples.
			for _, want := range []bool{true, false, true} {
				doc, err := s.loadDoc(docLiability, path, product)
				if err != nil {
					t.Fatal(err)
				}
				values := doc.Values
				for _, f := range schemas[docLiability].Fields {
					if f.Feature != ft.Name || !f.appliesTo(product) || f.Legacy {
						continue
					}
					v := ft.None[f.Key]
					switch {
					case want && len(f.Item) != 0:
						v = fieldFixture{[]assumptionField{f, f.Item[0]}}.value(roundTripSample(f.Item[0]))
					case want:
						v = roundTripSample(f)
					case v != nil && f.Shape == kindVList || v != nil && isVarying(f.Kind):
						v = roundTripRule(v)
					}
					values[f.Key] = v
				}
				var on []string
				if want {
					on = []string{ft.Name}
				}
				text, _, err := s.emitDoc(docReq{Kind: docLiability, Path: path, Product: product, Values: values, On: on})
				if err != nil {
					t.Fatalf("%s, %s, set %t: %v", product, ft.Label, want, err)
				}
				if err := os.WriteFile(path, text, 0o644); err != nil {
					t.Fatal(err)
				}
				reopened, err := s.loadDoc(docLiability, path, product)
				if err != nil {
					t.Fatal(err)
				}
				if got := featureOnIn(ft, reopened.Values, product, reopened.On); got != want {
					t.Errorf("%s, %s, reopened %t after setting %t", product, ft.Label, got, want)
				}
			}
		})
	}
	for _, ft := range classFeatures {
		switches++
		t.Run("class-switch/"+ft.Name, func(t *testing.T) {
			path := filepath.Join(dir, "class-feature-"+ft.Name+".yaml")
			for _, on := range []bool{true, false, true} {
				values := map[string]any{}
				for _, f := range schemas[docAssetClass].Fields {
					if on && slices.Contains(ft.Keys, f.Key) {
						values[f.Key] = roundTripSample(f)
					}
				}
				text, _, err := s.emitDoc(docReq{Kind: docAssetClass, Path: path, Values: values})
				if err != nil {
					t.Fatalf("Investment assets › %s, set %t: %v", ft.Label, on, err)
				}
				if err := os.WriteFile(path, text, 0o644); err != nil {
					t.Fatal(err)
				}
				doc, err := s.loadDoc(docAssetClass, path, "")
				if err != nil {
					t.Fatal(err)
				}
				got := true
				for _, key := range ft.All {
					if doc.Values[key] == nil {
						got = false
					}
				}
				if got != on {
					t.Errorf("Investment assets › %s reopened %t after setting %t", ft.Label, got, on)
				}
			}
		})
	}
	t.Logf("exercised %d field declarations, including %d boolean fields, and %d feature switches", count, boolean, switches)
}
