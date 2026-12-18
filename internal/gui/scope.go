package gui

// The build's scope: which parts of the GUI a release shows. Set at build
// time, never by the user:
//
//	go build -ldflags "-X github.com/actuarigo/actuarigo/internal/gui.Scope=beta" ./cmd/actuarigo-gui
//
// Empty is the full GUI. beta shows only the preneed golden path
// (SPEC_20): no Assets menu and no Economics › Generators, and New product
// offers only preneed, term, whole life and the FDA (SPEC_22). A model's lines of other
// products still open and run; only the picker is narrowed. A hidden page
// is left out of the bar (shownMenus), the search index (buildSearchIndex,
// showsField) and the picker (pickerProducts); a route to one goes to the
// model's home with a banner saying it is not in this release (hidden_routes
// in /api/state, web/shell.js).

import (
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
)

// Scope is the build's scope: "" (everything) or "beta".
var Scope string

const scopeBeta = "beta"

// betaHidden are the menu items the beta leaves out: a menu id hides every
// item under it.
var betaHidden = []string{"assets", "economics/generators"}

// betaProducts are the product types New product offers in the beta.
var betaProducts = []string{projection.ProductPreneed, projection.ProductTerm, projection.ProductWholeLife, projection.ProductFDA}

// hiddenItem reports whether the scope leaves out the menu item id.
func hiddenItem(id string) bool {
	if Scope != scopeBeta {
		return false
	}
	for _, h := range betaHidden {
		if id == h || strings.HasPrefix(id, h+"/") {
			return true
		}
	}
	return false
}

// reportingOn reports whether the open model has the reporting: key set
// (projection.Settings.Reporting). Reporting's menu items, Home section and
// product-page block are shown only behind it. A model without the key
// retains its existing projection workflow.
// Validation errors retain a readable reporting key so the Structure page
// can repair an invalid assignment. A missing key is always off.
func (s *Server) reportingOn() bool {
	p := s.modelPath()
	if p == "" {
		return false
	}
	// Read as a valuation reads the model: never its own index scenarios,
	// which no valuation's page reads (valuation_model.go).
	st, err := s.parsed.settingsWithoutIndex(p)
	if err != nil {
		view, _ := projection.InspectSettingsWithoutIndex(p)
		return view.ReportingOn()
	}
	return st.ReportingOn()
}

// betaHiddenRoutes are route prefixes the beta leaves out that are no menu
// item's own: the new-sales steps (SPEC_45: + Add new sales, New product's
// In-force block question and the steps are off until it is turned
// them on; a model's existing new-sales lines still show and run).
var betaHiddenRoutes = []string{"newsales/"}

// hiddenRoutes are the route prefixes of the items the scope leaves out:
// each item's id and the prefixes it also owns, and betaHiddenRoutes.
func hiddenRoutes() []string {
	out := []string{}
	if Scope == scopeBeta {
		out = append(out, betaHiddenRoutes...)
	}
	for _, m := range menus {
		for _, it := range m.Items {
			if hiddenItem(it.ID) {
				out = append(out, it.ID)
				out = append(out, it.Also...)
			}
		}
	}
	return out
}

// pickerProducts are the product types New product offers, in its order.
func pickerProducts() []productTypeInfo {
	if Scope != scopeBeta {
		return products
	}
	var out []productTypeInfo
	for _, p := range products {
		if slices.Contains(betaProducts, p.ID) {
			out = append(out, p)
		}
	}
	return out
}
