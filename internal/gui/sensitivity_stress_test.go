package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// stressPlace is where a stress's page draws a key: the section ids
// holding it as a field, as a row leading elsewhere, and its takers.
func stressPlace(l *pageLayout, key string) (field, moved []string, takers string) {
	for _, sec := range l.Sections {
		var walk func([]layoutItem)
		walk = func(items []layoutItem) {
			for _, it := range items {
				if it.Key == key && it.Kind == itemField {
					field, takers = append(field, sec.ID), it.Takers
				}
				if it.Key == key && it.Kind == itemElsewhere && it.Help == movedHelp {
					moved = append(moved, sec.ID)
				}
				walk(it.Items)
			}
		}
		for _, b := range sec.Blocks {
			walk(b.Items)
		}
	}
	return
}

// SN3a §1: a stress over a portfolio of bonds and mortgage loans draws the
// portfolio's sections, then each type's (in New asset class's order)
// with no holdings section or holdings row; a key every type takes is a
// field on the first type's page and a row leading there on the other's;
// a key one type takes names the classes taking it.
func TestStressLayout(t *testing.T) {
	scope := []assets.PortfolioSpec{{Name: "p", Classes: []assets.ClassSpec{{Name: "Loans", Type: assets.ClassCML}, {Name: "Bonds", Type: assets.ClassBonds}}}}
	l, types := stressLayout(scope)
	var ids []string
	for _, x := range types {
		ids = append(ids, x.ID)
	}
	if strings.Join(ids, ",") != "bonds,cml" {
		t.Errorf("types %v", ids)
	}
	var secs []string
	for _, s := range l.Sections {
		secs = append(secs, s.ID)
		for _, b := range s.Blocks {
			for _, it := range b.Items {
				if it.Kind == itemInforce || it.Kind == itemCrumb {
					t.Errorf("%s draws a holdings row %s", s.ID, it.Key)
				}
			}
		}
	}
	if secs[0] != "ratings" || secs[1] != "sales" {
		t.Errorf("sections %v", secs)
	}
	for _, s := range secs {
		if strings.HasSuffix(s, ".holdings") || strings.HasSuffix(s, ".balances") || strings.HasSuffix(s, ".classification") {
			t.Errorf("a holdings section: %s", s)
		}
	}
	if !slices.Contains(secs, "cml.prepayments") || !slices.Contains(secs, "bonds.credit") || !slices.Contains(secs, "cml.credit") {
		t.Errorf("sections %v", secs)
	}
	field, moved, takers := stressPlace(l, "defaults.rate")
	if strings.Join(field, ",") != "bonds.credit" || strings.Join(moved, ",") != "cml.credit" || takers != "" {
		t.Errorf("default rate: field %v, moved %v, takers %q", field, moved, takers)
	}
	field, moved, takers = stressPlace(l, "prepayment.cpr")
	if strings.Join(field, ",") != "cml.prepayments" || len(moved) != 0 || takers != "Loans; not Bonds" {
		t.Errorf("prepayment: field %v, moved %v, takers %q", field, moved, takers)
	}
	if field, _, _ := stressPlace(l, "sale_priority"); strings.Join(field, ",") != "sales" {
		t.Errorf("sale priority on %v", field)
	}
}

// GET /api/layout/stress: an every-portfolio file's page and a portfolio's,
// the file and the portfolios covered.
func TestStressPageAPI(t *testing.T) {
	s, files := sn1bStresses(t)
	every := callTo(t, s.stressPage, "GET", "/api/layout/stress?name=every", nil)
	if every["file"] != files["all"] || every["every"] != true || len(every["types"].([]any)) != 1 {
		t.Errorf("every: %v", every)
	}
	one := callTo(t, s.stressPage, "GET", "/api/layout/stress?name=up&portfolio=starter", nil)
	if one["file"] != files["portfolio"] || one["every"] != false || strings.Join(anyStrings(one["portfolios"]), ",") != "starter" {
		t.Errorf("one: %v", one)
	}
	fin := callTo(t, s.financialsPage, "GET", "/api/layout/financials", nil)
	if lay, _ := fin["layout"].(map[string]any); lay == nil || len(lay["sections"].([]any)) < 2 {
		t.Errorf("financials: %v", fin)
	}
}

// POST /api/sensitivities/strategy (SN3a §3.2): a model strategy, a
// variant (its file written once, kept when chosen again), and Base (the
// key left out; naming nothing else, an empty every-product file).
func TestSensStrategy(t *testing.T) {
	s, dir := almModel(t)
	sp := filepath.Join(dir, "sensitivities.yaml")
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "hold", Strategy: "none"}); out["ok"] != true {
		t.Fatal(out)
	}
	strategy := func() string {
		list, err := runner.LoadSensitivities(sp)
		if err != nil {
			t.Fatal(err)
		}
		return list[0].Strategy
	}
	if out := callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Variant: true}); out["ok"] != true || strategy() != "sens/strategy_hold.yaml" {
		t.Fatalf("variant: %v %q", out, strategy())
	}
	variant := filepath.Join(dir, "sens", "strategy_hold.yaml")
	os.WriteFile(variant, append(must(os.ReadFile(variant)), []byte("min_trade: 5000\n")...), 0o644)
	if out := callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Strategy: "none"}); out["ok"] != true || strategy() != "none" {
		t.Fatalf("none: %v %q", out, strategy())
	}
	callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Variant: true})
	if text, _ := os.ReadFile(variant); !strings.Contains(string(text), "min_trade: 5000") || strategy() != "sens/strategy_hold.yaml" {
		t.Errorf("the variant was not kept:\n%s", text)
	}
	if out := callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold"}); out["ok"] != true || strategy() != "" {
		t.Errorf("base: %v %q", out, strategy())
	}
	// It named nothing else: an every-product file holding its format
	// version only, so it loads and runs as the base.
	if text, _ := os.ReadFile(filepath.Join(dir, "sens", "all_hold.yaml")); !strings.HasSuffix(string(text), "\nformat_version: 2\n") {
		t.Errorf("every-product file:\n%s", text)
	}
	// The projection's own, chosen: Base, never written (P6).
	callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Strategy: "none"})
	if strategy() != "none" {
		t.Errorf("none: %q", strategy())
	}
	if out := callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Strategy: "starter_fixed"}); out["ok"] != true || strategy() != "" {
		t.Errorf("the projection's own: %v %q", out, strategy())
	}
	if out := callTo(t, s.sensStrategy, "POST", "/api/sensitivities/strategy", sensStrategyReq{Name: "hold", Strategy: "nope"}); out["ok"] != false {
		t.Errorf("an unknown strategy: %v", out)
	}
}

// callTo is call on handler fn.
func callTo(t *testing.T, fn func(*http.Request) (any, error), method, url string, body any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	handle(fn)(rec, httptest.NewRequest(method, url, bytes.NewReader(raw)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

func must(b []byte, err error) []byte {
	if err != nil {
		panic(err)
	}
	return b
}

// The sectors' words cover every sector the loader takes, in its order
// (declared once: docmeta.go sectorChoices over assets.AssetClasses).
func TestSectorChoices(t *testing.T) {
	var ids []string
	for _, c := range sectorChoices {
		ids = append(ids, c.ID)
		if c.Label == "" || c.Label == c.ID {
			t.Errorf("%s has no words", c.ID)
		}
	}
	if !slices.Equal(ids, assets.AssetClasses) {
		t.Errorf("sector choices %v, the loader's %v", ids, assets.AssetClasses)
	}
}
