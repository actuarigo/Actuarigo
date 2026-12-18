package gui

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// In the beta scope the bar has no Assets menu and no Economics ›
// Generators, New product offers preneed, term, whole life and the FDA only (the
// schema's product_types stay whole, for a model's other lines), the
// search index lands nothing on a hidden page, and /api/state names the
// hidden routes for the router. With the scope empty, all of it is back.
func TestBetaScope(t *testing.T) {
	type state struct {
		Menus []struct {
			ID    string `json:"id"`
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"menus"`
		Hidden []string `json:"hidden_routes"`
	}
	read := func() (items []string, hidden []string, picker []string, all int, index []searchEntry) {
		rec := httptest.NewRecorder()
		handle((&Server{}).getState)(rec, httptest.NewRequest("GET", "/api/state", nil))
		var st state
		if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
			t.Fatalf("%v: %s", err, rec.Body)
		}
		for _, m := range st.Menus {
			for _, it := range m.Items {
				items = append(items, it.ID)
			}
		}
		rec = httptest.NewRecorder()
		handle((&Server{}).getSchema)(rec, httptest.NewRequest("GET", "/api/schema", nil))
		var sch struct {
			All []productTypeInfo `json:"product_types"`
			New []productTypeInfo `json:"new_product_types"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &sch); err != nil {
			t.Fatal(err)
		}
		for _, p := range sch.New {
			picker = append(picker, p.ID)
		}
		s, _ := searchServer(t)
		rec = httptest.NewRecorder()
		handle(s.searchIndex)(rec, httptest.NewRequest("GET", "/api/search-index", nil))
		var resp struct {
			Entries []searchEntry `json:"entries"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
			t.Fatal(err)
		}
		return items, st.Hidden, picker, len(sch.All), resp.Entries
	}
	onHidden := func(index []searchEntry) []string {
		var out []string
		for _, e := range index {
			if e.Menu == "assets" || strings.HasPrefix(e.Item, "assets/") || e.Item == "economics/generators" {
				out = append(out, e.Kind+" "+e.Title+" → "+e.Item)
			}
		}
		return out
	}

	t.Cleanup(func() { Scope = "" })
	Scope = "beta"
	items, hidden, picker, all, index := read()
	want := "liabilities/products liabilities/inforce liabilities/formats liabilities/deals liabilities/tables structure/mapping structure/entities economics/sets sensitivities/all sensitivities/new outputs/runs projection outputs/latest"
	if strings.Join(items, " ") != want {
		t.Errorf("beta bar:\n%s\nwant\n%s", strings.Join(items, " "), want)
	}
	if strings.Join(picker, " ") != "term whole_life preneed fda" {
		t.Errorf("beta picker: %v", picker)
	}
	if all != len(products) {
		t.Errorf("beta schema's product_types: %d, want every product (%d)", all, len(products))
	}
	for _, r := range []string{"assets/classes", "asset/", "assets/portfolios", "portfolio/", "doc/portfolio/", "assets/strategies", "strategy/", "economics/generators", "doc/generator/", "newsales/"} {
		if !slices.Contains(hidden, r) {
			t.Errorf("hidden_routes lacks %s: %v", r, hidden)
		}
	}
	if slices.Contains(hidden, "economics/sets") {
		t.Errorf("hidden_routes hides Scenarios: %v", hidden)
	}
	if got := onHidden(index); len(got) > 0 {
		t.Errorf("beta index lands on hidden pages:\n%s", strings.Join(got, "\n"))
	}

	Scope = ""
	items, hidden, picker, _, index = read()
	if len(items) != strings.Count(want, " ")+1+7 || len(hidden) != 0 || len(picker) != len(products) {
		t.Errorf("full scope: %d items, hidden %v, picker %v", len(items), hidden, picker)
	}
	if len(onHidden(index)) == 0 {
		t.Error("full scope: the index has nothing on Assets or Generators (the beta check above proves nothing)")
	}
}

// Without a valuation no reporting surface is exposed, and with one there
// is no Reporting menu either (VP3c, D1): the bar, its hidden routes and
// the magnifier's index are the same in every state, the old routes are
// never hidden (shell.js redirects them to Home, P12); only reporting_on
// changes, and removing the valuation restores the exact previous state.
func TestReportingOffIsANoOp(t *testing.T) {
	s, td := searchServer(t)
	state := func() string {
		rec := httptest.NewRecorder()
		handle(s.getState)(rec, httptest.NewRequest("GET", "/api/state", nil))
		return rec.Body.String()
	}
	if s.reportingOn() {
		t.Fatal("reportingOn without a reporting key")
	}
	wantState := state()
	var off map[string]any
	if err := json.Unmarshal([]byte(wantState), &off); err != nil {
		t.Fatal(err)
	}
	for _, menu := range off["menus"].([]any) {
		if menu.(map[string]any)["id"] == "reporting" {
			t.Fatal("reporting menu shown while off")
		}
	}
	noReporting := func(when string, st map[string]any) {
		t.Helper()
		for _, menu := range st["menus"].([]any) {
			if menu.(map[string]any)["id"] == "reporting" || menu.(map[string]any)["label"] == "Reporting" {
				t.Errorf("%s: a Reporting menu", when)
			}
		}
		for _, hidden := range st["hidden_routes"].([]any) {
			if hidden == "reporting/" || hidden == "period/" {
				t.Errorf("%s: the old route %s is hidden, not redirected", when, hidden)
			}
		}
		for _, entry := range buildSearchIndexForTest(t, s) {
			if entry.Menu == "reporting" || strings.HasPrefix(entry.Item, "reporting/") || strings.HasPrefix(entry.Item, "period/") || strings.HasPrefix(entry.Route, "#/reporting/") || strings.HasPrefix(entry.Route, "#/period/") {
				t.Errorf("%s: the index has %+v", when, entry)
			}
		}
	}
	noReporting("no valuation", off)
	p := filepath.Join(td, "e2e_projection.yaml")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	setKey := func(value string) {
		t.Helper()
		if err := os.WriteFile(p, append([]byte("valuations: [{name: v, file: "+value+"}]\n"), raw...), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	setKey("reporting/setup.yaml")
	if !s.reportingOn() {
		t.Fatal("reporting key did not enable reporting")
	}
	var on map[string]any
	if err := json.Unmarshal([]byte(state()), &on); err != nil {
		t.Fatal(err)
	}
	if on["reporting_on"] != true {
		t.Fatal("reporting_on absent with a valuation")
	}
	noReporting("a valuation", on)
	for _, key := range []string{"reporting_on"} {
		delete(on, key)
		delete(off, key)
	}
	if !reflect.DeepEqual(on, off) {
		t.Fatalf("unrelated state changed: on=%v off=%v", on, off)
	}
	if err := os.WriteFile(p, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	if state() != wantState || s.reportingOn() {
		t.Fatal("removing reporting did not restore exact off state")
	}
}

func buildSearchIndexForTest(t *testing.T, s *Server) []searchEntry {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.searchIndex)(rec, httptest.NewRequest("GET", "/api/search-index", nil))
	var v struct {
		Entries []searchEntry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatal(err)
	}
	return v.Entries
}
