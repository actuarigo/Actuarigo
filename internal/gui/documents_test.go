package gui

import (
	"encoding/json"
	"maps"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/financials"
)

// Every key a generic document's loader takes has a name and help on the
// page (docmeta.go), and every list item's key too; a key the table names
// that the loader no longer takes is reported.
func TestDocumentSchemasMatchLoaders(t *testing.T) {
	for kind, missing := range unnamedKeys {
		for _, k := range missing {
			t.Errorf("%s: the loader takes %q but docmeta.go does not name it", kind, k)
		}
	}
	var missing []string
	for _, f := range liabilitySchema().Fields {
		if f.Item != nil {
			applyMeta(slices.Clone(f.Item), liabilityItemMeta, Sections, listKey(f.Key)+"[].", &missing)
		}
	}
	for _, k := range missing {
		t.Errorf("liability: the loader takes %q but liabilityItemMeta does not name it", k)
	}
	all := map[string]bool{}
	var walk func(fs []assumptionField, prefix string)
	walk = func(fs []assumptionField, prefix string) {
		for _, f := range fs {
			all[prefix+f.Key] = true
			// A block's own key names the block (the deal's assets:,
			// over assets.kind and assets.portfolio).
			for k := prefix + f.Key; strings.Contains(k, "."); {
				k = k[:strings.LastIndex(k, ".")]
				all[k] = true
			}
			walk(f.Item, prefix+f.Key+"[].")
		}
	}
	for _, s := range documentSchemas {
		walk(s.Fields, "")
	}
	for k := range liabilityLists {
		walk(liabilityLists[k], k+"[].")
	}
	for _, metas := range []map[string]meta{treatyMeta, sensitivityMeta, financialsMeta, projectionMeta, runMeta, liabilityItemMeta} {
		for k := range metas {
			if !all[k] {
				t.Errorf("docmeta.go names %q, which no loader takes", k)
			}
		}
	}
	// The asset keys an overlay replaces or sets (overlayMeta) are taken
	// there.
	for k := range assetMeta {
		if !all[k] && !all["replace."+k] {
			t.Errorf("docmeta.go names %q, which no loader takes", k)
		}
	}
}

func lastDot(s string) int {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == '.' {
			return i
		}
	}
	return -1
}

// GET /api/schema returns every document kind, the registry and the
// sections.
func TestSchemaEndpoint(t *testing.T) {
	rec := httptest.NewRecorder()
	handle((&Server{}).getSchema)(rec, httptest.NewRequest("GET", "/api/schema", nil))
	var out struct {
		Kinds    map[string]documentSchema `json:"kinds"`
		Features []feature                 `json:"features"`
		Sections []string                  `json:"sections"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	for _, k := range []docKind{docLiability, docReinsurance, docSensitivities, docFinancials, docProjection, docRun, docGenerator} {
		if _, ok := out.Kinds[string(k)]; !ok {
			t.Errorf("no %s schema", k)
		}
	}
	if g := out.Kinds["generator"]; g.NotAvailable || len(g.Fields) == 0 {
		t.Errorf("the generator kind should be editable, with fields: %+v", g)
	}
	if len(out.Features) < 10 || len(out.Sections) != len(Sections) {
		t.Errorf("%d features, %d sections", len(out.Features), len(out.Sections))
	}
}

// The schema sends two sets of varies-by conditions: the policy's, as
// before holding rules (17a), and the holding's, each with its name on the
// page; varies.js takes a field's set from its rules.
func TestRuleDimensionSets(t *testing.T) {
	rec := httptest.NewRecorder()
	handle((&Server{}).getSchema)(rec, httptest.NewRequest("GET", "/api/schema", nil))
	var out struct {
		Dims          []string                     `json:"rule_dims"`
		DimFields     map[string]map[string]string `json:"rule_dim_fields"`
		HoldingDims   []string                     `json:"holding_rule_dims"`
		HoldingFields map[string]map[string]string `json:"holding_rule_dim_fields"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if want := assumptions.BuiltinRuleKeys(); !slices.Equal(out.Dims, want) {
		t.Errorf("policy dims %v, want %v", out.Dims, want)
	}
	fields := assumptions.BuiltinRuleFields()
	if len(fields) != len(out.Dims) || len(out.DimFields) != len(out.Dims) {
		t.Errorf("policy dim fields %v, the loader's %v", out.DimFields, fields)
	}
	for i, d := range out.Dims {
		if i >= len(fields) || out.DimFields[d]["field"] != fields[i] || out.DimFields[d]["name"] == "" {
			t.Errorf("policy dim %s: %v", d, out.DimFields[d])
		}
	}
	if got := slices.Sorted(maps.Keys(characteristicLabels)); !slices.Equal(got, slices.Sorted(slices.Values(fields))) {
		t.Errorf("characteristicLabels names %v, the loader's fields are %v", got, fields)
	}
	if want := assumptions.HoldingRuleKeys(); !slices.Equal(out.HoldingDims, want) {
		t.Errorf("holding dims %v, want %v", out.HoldingDims, want)
	}
	for _, d := range out.HoldingDims {
		if out.HoldingFields[d]["name"] == "" || out.HoldingFields[d]["field"] == "" {
			t.Errorf("holding dim %s has no field or name: %v", d, out.HoldingFields[d])
		}
		if slices.Contains(out.Dims, d) {
			t.Errorf("%s is in both sets", d)
		}
	}
	if len(out.HoldingFields) != len(out.HoldingDims) {
		t.Errorf("holding dim fields %v", out.HoldingFields)
	}
}

// Every generic kind's fields sit in its own sections (the liability list
// for a kind with none); every asset key has a section of the asset list,
// none left in General, and the kind sends its list in page order.
func TestDocumentSections(t *testing.T) {
	for kind, s := range documentSchemas {
		for _, err := range checkSchema(s.Fields, sectionsOr(s.Sections)) {
			if strings.Contains(err.Error(), "section") {
				t.Errorf("%s: %v", kind, err)
			}
		}
	}
	g := documentSchemas[docGenerator]
	if !slices.Equal(g.Sections, generatorSections) {
		t.Errorf("generator sections %v, want %v", g.Sections, generatorSections)
	}
	for _, f := range g.Fields {
		if !slices.Contains(generatorSections, f.Section) {
			t.Errorf("generator: %s is in section %q", f.Key, f.Section)
		}
	}
	// Financials: the statement settings (drawn on Projections › Settings)
	// apart from the investment income (the financials document's page).
	fin := documentSchemas[docFinancials]
	if !slices.Equal(fin.Sections, financialsSections) {
		t.Errorf("financials sections %v, want %v", fin.Sections, financialsSections)
	}
	for _, f := range fin.Fields {
		if !slices.Contains(financialsSections, f.Section) {
			t.Errorf("financials: %s is in section %q", f.Key, f.Section)
		}
		// The earned rate, a number or a table, takes a sensitivity's
		// operator (Scale ×, Add +: SN3a §4).
		if f.Key == "nier" && !f.Operator {
			t.Error("financials: nier takes no operator")
		}
	}
	// Portfolio assumptions and strategies: every field in one of the
	// kind's sections.
	for kind, want := range map[docKind][]string{docPortfolio: portfolioSections, docAssetClass: classSections, docPortfolioStress: classSections, docStrategy: strategySections, docAssetOverlay: overlaySections} {
		d := documentSchemas[kind]
		if !slices.Equal(d.Sections, want) {
			t.Errorf("%s sections %v, want %v", kind, d.Sections, want)
		}
		for _, f := range d.Fields {
			if !slices.Contains(want, f.Section) {
				t.Errorf("%s: %s is in section %q", kind, f.Key, f.Section)
			}
		}
	}
	for _, s := range documentSchemas {
		if !slices.Contains([]docKind{docGenerator, docFinancials, docPortfolio, docAssetClass, docPortfolioStress, docStrategy, docAssetOverlay}, s.Kind) && len(s.Sections) > 0 {
			t.Errorf("%s has sections of its own; the test names only the generator, financials, portfolio, asset class, portfolio sensitivity, strategy and asset overlay kinds'", s.Kind)
		}
	}
}

// "+ year" starts an empty multiplier or scale list at 1, every other list
// at 0: each vector field whose key or name says scalar, multiplier,
// multiple, factor or scale has first 1, and no other does. Each vector
// names its cells by its key's year (a CPR by loan year, AM5a).
func TestVectorFirstValues(t *testing.T) {
	scaled := regexp.MustCompile(`(?i)scalar|multiplier|multiple|factor|scale`)
	var walk func(kind, prefix string, fs []assumptionField)
	walk = func(kind, prefix string, fs []assumptionField) {
		for _, f := range fs {
			walk(kind, prefix+f.Key+"[].", f.Item)
			if !strings.Contains(f.Kind, "vector") {
				continue
			}
			key := prefix + f.Key
			want := scaled.MatchString(f.Key + " " + f.Name)
			if f.BlankDefault != nil {
				want = want || f.BlankDefault.Class == "multiplicative"
			}
			if got := f.First == 1.0; got != want {
				t.Errorf("%s %s (%s): first %v", kind, key, f.Name, f.First)
			}
			label := "year"
			if strings.HasSuffix(f.Key, "_by_projection_year") {
				label = "projection year"
			} else if strings.HasSuffix(f.Key, "_by_policy_year") {
				label = "policy year"
			} else if f.Key == "prepayment.cpr" {
				label = "loan year"
			}
			if f.VecLabel != label {
				t.Errorf("%s %s: cells named %q, want %q", kind, key, f.VecLabel, label)
			}
		}
	}
	for kind, s := range documentSchemas {
		walk(string(kind), "", s.Fields)
	}
	walk("liability", "", liabilitySchema().Fields)
}

func TestPolicyLoanDescriptor(t *testing.T) {
	for _, f := range documentSchemas[docFinancials].Fields {
		if f.Key != "policy_loans" {
			continue
		}
		var ids []string
		for _, c := range f.Choices {
			if c.Label == "" {
				t.Errorf("no label for %q", c.ID)
			}
			ids = append(ids, c.ID)
		}
		if !slices.Equal(ids, financials.LoanTreatments) || !slices.Equal(f.Options, ids) || !f.Defaulted || f.Default != financials.LoansLiabilityOffset {
			t.Fatalf("statement choices %v, options %v, default %v", ids, f.Options, f.Default)
		}
		return
	}
	t.Fatal("missing policy loan descriptor")
}
