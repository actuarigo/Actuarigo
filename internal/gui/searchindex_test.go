package gui

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Every field of every document kind with a schema is shown by exactly one
// item's Shows (menus.go), or is a liability or treaty field (shown per
// line, on the product page and its treaty editor); the scenario generator
// is not available, so no item shows it. A Shows entry names only the
// kind's own sections and keys.
func TestShowsCoverEveryField(t *testing.T) {
	// docMarket has no page until VB02: the generic editor only.
	perLine := []docKind{docLiability, docReinsurance, docPlan, docMarket}
	for kind, sch := range documentSchemas {
		if sch.NotAvailable || slices.Contains(perLine, kind) {
			continue
		}
		for _, f := range sch.Fields {
			var by []string
			for _, m := range menus {
				for _, it := range m.Items {
					for _, sh := range it.Shows {
						if sh.Kind == kind && sh.holds(f) {
							by = append(by, it.ID)
						}
					}
				}
			}
			if len(by) != 1 {
				t.Errorf("%s field %s is shown by %d items %v, want exactly one", kind, f.Key, len(by), by)
			}
		}
	}
	for _, m := range menus {
		for _, it := range m.Items {
			for _, sh := range it.Shows {
				sch, err := schemaFor(sh.Kind)
				if err != nil || slices.Contains(perLine, sh.Kind) {
					t.Errorf("%s shows %s: not a kind an item shows", it.ID, sh.Kind)
					continue
				}
				if len(sh.Sections) > 0 && len(sh.Keys) > 0 {
					t.Errorf("%s shows %s by sections and keys at once", it.ID, sh.Kind)
				}
				for _, sec := range sh.Sections {
					if !slices.Contains(sectionsOr(sch.Sections), sec) {
						t.Errorf("%s shows %s section %q, not one of the kind's", it.ID, sh.Kind, sec)
					}
				}
				for _, k := range sh.Keys {
					if !slices.ContainsFunc(sch.Fields, func(f assumptionField) bool { return f.Key == k }) {
						t.Errorf("%s shows %s key %q, not a field of the kind", it.ID, sh.Kind, k)
					}
				}
			}
		}
	}
}

// searchProjection is the e2e tests' projection (internal/gui/e2e): a line
// of each product, and a reinsured preneed line.
const searchProjection = `valuation_date: 2026-01-31
horizon_years: 50
time_step: monthly
lines_of_business:
  - {name: preneed, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml}
  - {name: term, product: term, inforce: modelpoints_term.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_term.yaml}
  - {name: spia, product: spia, inforce: modelpoints_spia.csv, inforce_layout: inforce/actuarigo_spia.yaml, assumptions: liability_assumptions_spia.yaml}
  - {name: fda, product: fda, inforce: modelpoints_fda.csv, inforce_layout: inforce/actuarigo_fda.yaml, assumptions: liability_assumptions_fda.yaml, reserve_method: pv_cash_flows}
  - {name: ul, product: ul, inforce: modelpoints_ul.csv, inforce_layout: inforce/actuarigo_ul.yaml, assumptions: liability_assumptions_ul.yaml}
  - {name: ulsg, product: ul, inforce: modelpoints_ulsg.csv, inforce_layout: inforce/actuarigo_ulsg.yaml, assumptions: liability_assumptions_ulsg.yaml}
  - {name: fia, product: fia, inforce: modelpoints_fia.csv, inforce_layout: inforce/actuarigo_fia.yaml, assumptions: liability_assumptions_fia.yaml}
  - {name: iul, product: iul, inforce: modelpoints_iul.csv, inforce_layout: inforce/actuarigo_iul.yaml, assumptions: liability_assumptions_iul.yaml}
  - {name: iswl, product: iswl, inforce: modelpoints_iswl.csv, inforce_layout: inforce/actuarigo_iswl.yaml, assumptions: liability_assumptions_iswl.yaml}
  - {name: endowment, product: endowment, inforce: modelpoints_endowment.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions_endowment.yaml}
  - {name: preneed_re, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reinsurance: reinsurance_preneed.yaml}
`

// searchServer is a server on a copy of testdata/ with the e2e projection
// and run file.
func searchServer(t *testing.T) (*Server, string) {
	t.Helper()
	td := copyTree(t)
	os.WriteFile(filepath.Join(td, "e2e_projection.yaml"), []byte(searchProjection), 0o644)
	run := filepath.Join(td, "e2e_run.yaml")
	os.WriteFile(run, []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: out\nsensitivities: sensitivities.yaml\n"), 0o644)
	s := &Server{}
	s.prefs.RunFile = run
	return s, td
}

// On the e2e projection: "lapse" has a field entry in the Lapse section on
// every line whose product takes lapse and none on SPIA (whose commission
// chargebacks on lapse are found, in Expenses and commissions); a sensitivity's entry names the
// fields its overrides set; a treaty field lands on the line's treaty
// editor; the response is under 1 MB.
func TestSearchIndex(t *testing.T) {
	s, _ := searchServer(t)
	rec := httptest.NewRecorder()
	handle(s.searchIndex)(rec, httptest.NewRequest("GET", "/api/search-index", nil))
	size := rec.Body.Len()
	t.Logf("the index for the e2e projection (11 lines): %d bytes", size)
	if size >= 1<<20 {
		t.Errorf("the index is %d bytes, over 1 MB", size)
	}
	var resp struct {
		Entries []searchEntry `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	hay := map[string]string{}
	for i, e := range resp.Entries {
		if e.Group != "" && e.Haystack != "" {
			hay[e.Group] = e.Haystack
		}
		if e.Group != "" && e.Haystack == "" {
			resp.Entries[i].Haystack = hay[e.Group]
		}
	}
	matches := func(e searchEntry, q string) bool {
		for _, w := range strings.Fields(strings.ToLower(q)) {
			if !strings.Contains(e.Haystack, w) {
				return false
			}
		}
		return true
	}

	takesLapse := projection.ProductsTaking(fieldBlock("lapse.rates_by_policy_year"))
	if slices.Contains(takesLapse, projection.ProductSPIA) {
		t.Fatalf("SPIA takes lapse: %v", takesLapse)
	}
	lapseLines := map[string]bool{}
	for _, e := range resp.Entries {
		if strings.HasPrefix(e.Group, "field:") && (e.Detail == "Lapse" || e.Detail == "Surrenders") && matches(e, "lapse") {
			lapseLines[e.Line] = true
			if want := "#/product/" + e.Line + "?s=field-"; !strings.HasPrefix(e.Route, want) {
				t.Errorf("%s on %s routes to %s", e.Title, e.Line, e.Route)
			}
		}
	}
	lines, _ := projectionLines(s.modelPath())
	for _, l := range lines {
		if takenBy(assumptionField{Products: takesLapse}, l.Product) != lapseLines[l.Name] {
			t.Errorf("line %s (%s): a lapse field entry is %v, the product takes lapse: %v", l.Name, l.Product, lapseLines[l.Name], slices.Contains(takesLapse, l.Product))
		}
	}
	if lapseLines["spia"] {
		t.Error("a lapse field entry on spia")
	}

	sens := map[string]searchEntry{}
	for _, e := range resp.Entries {
		if e.Menu == "sensitivities" && e.Item == "sensitivities/all" && e.Route == "#/sensitivity/"+e.Title { // its page (SN3b §4)
			sens[e.Title] = e
		}
	}
	for name, want := range map[string]string{"mort_up_10": "Mortality scale", "lapse_down_20": "Lapse scale", "nier_down_100bp": "Net investment earned rate"} {
		e, ok := sens[name]
		if !ok {
			t.Errorf("no entry for sensitivity %s", name)
			continue
		}
		if !strings.Contains(e.Detail, want) || !matches(e, want) {
			t.Errorf("sensitivity %s: detail %q, want it to name %q", name, e.Detail, want)
		}
	}
	if e := sens["lapse_down_20"]; !matches(e, "lapse") {
		t.Errorf("lapse_down_20 is not found by lapse: %q", e.Haystack)
	}

	var treaty, inforce, nier bool
	units := 0
	for _, e := range resp.Entries {
		// The statement settings are on the projection page: "units" finds them there.
		if e.Kind == "field" && matches(e, "units") && e.Title == "Statement units" {
			units++
			if e.Route != "#/projection?s=field-statement_units" {
				t.Errorf("statement units at %s, want the projection page", e.Route)
			}
		}
		treaty = treaty || e.Line == "preneed_re" && e.Group == "treaty:coins_mp5_50:allowance_pct_of_premium_by_policy_year" &&
			e.Route == "#/product/preneed_re/reinsurance?treaty=coins_mp5_50&field=allowance_pct_of_premium_by_policy_year"
		inforce = inforce || e.Item == "liabilities/inforce" && e.Title == "modelpoints_term.csv" && e.Route == "#/liabilities/inforce?s=inforce-modelpoints_term.csv"
		nier = nier || e.Title == "Net investment earned rate" && e.Route == "#/projection?s=field-nier"
	}
	if units != 1 {
		t.Errorf("%d entries for Statement units, want 1", units)
	}
	for _, key := range []string{"company_name", "policy_loans", "initial_surplus"} {
		if !slices.ContainsFunc(resp.Entries, func(e searchEntry) bool { return e.Route == "#/projection?s=field-"+key }) {
			t.Errorf("no entry for %s on Settings", key)
		}
	}
	// A treaty's fields are the ones its form takes: a YRT treaty has no
	// allowance.
	if slices.ContainsFunc(resp.Entries, func(e searchEntry) bool {
		return e.Group == "treaty:yrt_xs_600:allowance_pct_of_premium_by_policy_year"
	}) {
		t.Error("the YRT treaty yrt_xs_600 has an allowance entry")
	}
	if !treaty || !inforce || !nier {
		t.Errorf("treaty field in its drawer %v, in-force file on its card %v, investment income on Settings %v", treaty, inforce, nier)
	}
	// A line's own files (projection-file keys, SPEC_E2c) land on the
	// projection page's Statements section, the nonforfeiture basis
	// on Liabilities' Nonforfeiture basis row, the reserve method not (PJ2b:
	// on Valuation settings); no product page has a Valuation and run section.
	var reserveOnCard, basisField bool
	for _, e := range resp.Entries {
		reserveOnCard = reserveOnCard || e.Line == "fda" && strings.Contains(e.Title, "eserve") && e.Route == "#/projection?s=basis-card"
		basisField = basisField || e.Line == "term" && e.Kind == "field" && e.Title == "Nonforfeiture basis" && e.Route == "#/projection?s=field-nonforfeiture" && e.Detail == "Liabilities › Cash values"
		if e.Line == "fda" && e.Title == "Nonforfeiture basis" {
			t.Errorf("a nonforfeiture basis entry for a line that is not traditional life: %+v", e)
		}
		if strings.Contains(e.Route, "Valuation") || e.Title == "Valuation and run" {
			t.Errorf("an entry for Valuation and run: %+v", e)
		}
	}
	if slices.Contains(Sections, "Valuation and run") || layoutFor("term").sectionOf("valuation") != "" || slices.ContainsFunc(layoutFor("term").Sections, func(s layoutSection) bool { return s.Title == "Valuation and run" }) {
		t.Error("Valuation and run is still a product page section")
	}
	// The reserve method is a row of each product's Valuation settings.
	if !slices.ContainsFunc(resp.Entries, func(e searchEntry) bool {
		return e.Line == "fda" && e.Kind == "field" && e.Title == "Reserve method" && e.Route == "#/product/fda/valuation?s=reserve-method"
	}) {
		t.Error("fda's reserve method has no entry on its Valuation settings")
	}
	if reserveOnCard || !basisField {
		t.Errorf("fda's reserve on the Basis card %v, term's nonforfeiture basis field there %v", reserveOnCard, basisField)
	}
	// Every menu item is an entry, routed to itself (a conditional one,
	// Deals, once the model has a deal: TestDealsInIndex).
	for _, m := range shownMenus() {
		for _, it := range m.Items {
			if it.Conditional {
				continue
			}
			if !slices.ContainsFunc(resp.Entries, func(e searchEntry) bool { return e.Item == it.ID && e.Route == "#/"+it.ID && e.Title == it.Label }) {
				t.Errorf("menu item %s is not in the index", it.ID)
			}
		}
	}
}

// Every key of a line's entry in the model has a home: its product page
// (the header, Reinsurance, the In-force file section), In-force files, or
// the projection page's Statements section (its own bases and
// ledger); an element a page lands on is one it draws.
func TestLineKeysHaveHomes(t *testing.T) {
	sch, _ := schemaFor(docProjection)
	var item []assumptionField
	for _, f := range sch.Fields {
		if f.Key == "lines_of_business" {
			item = f.Item
		}
	}
	if len(item) == 0 {
		t.Fatal("no lines_of_business item")
	}
	page, _ := fs.ReadFile(webFS, "web/pages/product.js")
	// Policies' pages are drawn for the product page by policies.js.
	policies, _ := fs.ReadFile(webFS, "web/pages/policies.js")
	page = append(page, policies...)
	// So are Valuation settings' reserve rows, by reserverows.js.
	reserve, _ := fs.ReadFile(webFS, "web/pages/reserverows.js")
	page = append(page, reserve...)
	// The projection page draws its sections from projection_<section>.js.
	proj, _ := fs.ReadFile(webFS, "web/pages/projection.js")
	sections, _ := fs.Glob(webFS, "web/pages/projection_*.js")
	for _, p := range sections {
		b, _ := fs.ReadFile(webFS, p)
		proj = append(proj, b...)
	}
	for _, f := range item {
		home, ok := lineKeyHomes[f.Key]
		if !ok {
			t.Errorf("line key %s has no home (lineKeyHomes)", f.Key)
			continue
		}
		if home.id != "" && home.route == "" && !strings.Contains(string(page), `"`+home.id+`"`) && !strings.HasPrefix(home.id, "section-") {
			t.Errorf("line key %s is homed on %s, which product.js, policies.js and reserverows.js do not draw", f.Key, home.id)
		}
		if _, on := projectionHomes[home]; on && !strings.Contains(string(proj), `"`+home.id+`"`) {
			t.Errorf("line key %s is homed on %s, which the projection page does not draw", f.Key, home.id)
		}
	}
	for k := range lineKeyHomes {
		if !slices.ContainsFunc(item, func(f assumptionField) bool { return f.Key == k }) {
			t.Errorf("lineKeyHomes names %s, not a key of a line", k)
		}
	}
}

// A named expense or commission item has a search entry landing on its
// sub-page.
func TestCostItemSearchEntries(t *testing.T) {
	s, _ := searchServer(t)
	rec := httptest.NewRecorder()
	handle(s.searchIndex)(rec, httptest.NewRequest("GET", "/api/search-index", nil))
	var resp struct{ Entries []searchEntry }
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	for _, want := range []searchEntry{
		{Line: "fia", Title: "Maintenance per policy", Detail: "Expenses", Route: "#/product/fia/expenses/2"},
		{Line: "fia", Title: "First-year commission", Detail: "Commissions", Route: "#/product/fia/commissions/0"},
	} {
		if !slices.ContainsFunc(resp.Entries, func(e searchEntry) bool {
			return e.Kind == "list_item" && e.Line == want.Line && e.Title == want.Title && e.Detail == want.Detail && e.Route == want.Route
		}) {
			t.Errorf("no entry for %s's %s at %s", want.Line, want.Title, want.Route)
		}
	}
}
