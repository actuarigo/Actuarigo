package gui

import (
	"encoding/json"
	"io/fs"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

// Item ids are unique; every item has a label and a one-line description;
// a planned item says why it waits.
func TestMenuRegistry(t *testing.T) {
	ids := map[string]bool{}
	for _, m := range menus {
		if m.ID == "" || m.Label == "" {
			t.Errorf("a menu without an id or label: %+v", m)
		}
		if ids[m.ID] {
			t.Errorf("menu id %q twice", m.ID)
		}
		ids[m.ID] = true
		for _, it := range m.Items {
			if ids[it.ID] {
				t.Errorf("item id %q twice", it.ID)
			}
			ids[it.ID] = true
			if !m.Unlisted && !strings.HasPrefix(it.ID, m.ID+"/") {
				t.Errorf("%s: the id does not start with its menu's (%s/)", it.ID, m.ID)
			}
			if it.Label == "" {
				t.Errorf("%s: no label", it.ID)
			}
			if d := it.Description; d == "" || len(d) >= 80 || strings.Contains(d, "\n") {
				t.Errorf("%s: the description is not one line under 80 characters: %q", it.ID, d)
			}
			for _, a := range it.Also {
				if !strings.HasSuffix(a, "/") {
					t.Errorf("%s: the route prefix %q does not end in /", it.ID, a)
				}
			}
		}
	}
}

// The page gets the shown menus in /api/state: planned items left out.
func TestStateMenus(t *testing.T) {
	rec := httptest.NewRecorder()
	handle((&Server{}).getState)(rec, httptest.NewRequest("GET", "/api/state", nil))
	var st struct {
		Menus []struct {
			ID    string `json:"id"`
			Items []struct {
				ID string `json:"id"`
			} `json:"items"`
		} `json:"menus"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("%v: %s", err, rec.Body)
	}
	var got []string
	for _, m := range st.Menus {
		for _, it := range m.Items {
			got = append(got, it.ID)
		}
	}
	want := "liabilities/products liabilities/inforce liabilities/formats liabilities/deals assets/classes assets/portfolios assets/holdings assets/formats assets/strategies structure/mapping structure/entities economics/sets economics/generators sensitivities/all sensitivities/new outputs/runs projection outputs/latest"
	if strings.Join(got, " ") != want {
		t.Errorf("shown items:\n%s\nwant\n%s", strings.Join(got, " "), want)
	}
}

// The bar draws Home (index.html), then Liabilities, Assets, Structure
// (always, ST2a), Economics, Sensitivities and Outputs, Assets left out in
// the beta; the unlisted
// menus are in /api/state but never on the bar (menus.js draw).
func TestBarMenus(t *testing.T) {
	bar := func() string {
		var ids []string
		for _, m := range shownMenus() {
			if !m.Unlisted {
				ids = append(ids, m.ID)
			}
		}
		return strings.Join(ids, " ")
	}
	if got := bar(); got != "liabilities assets structure economics sensitivities outputs" {
		t.Errorf("bar: %s", got)
	}
	t.Cleanup(func() { Scope = "" })
	Scope = scopeBeta
	if got := bar(); got != "liabilities structure economics sensitivities outputs" {
		t.Errorf("beta bar: %s", got)
	}
}

// devPages are pages no menu holds, and why.
var devPages = map[string]string{
	"schema-preview": "a document read-only through the form, for development",
	// The period page (VP3c, P1): not imported by app.js and its route
	// redirected to Home, kept for the series that rebuilds sign-off and
	// the analysis of change on a valuation's page.
	"period": "the old period page, unreachable, kept for sign-off's return",
}

// redirectItems are items whose route the router redirects to another
// page (shell.js REDIRECTS), so no page registers them, and why.
var redirectItems = map[string]string{}

// barPages are pages the bar links to outside the menus (index.html): Home
// owns no document fields, so it is no registry menu.
var barPages = map[string]string{
	"home": "the wordmark and the bar's Home link",
	// A valuation's page (VP1) is reached by its name, from its links (Home's
	// row, VP2a), never from a menu or the magnifier's index: a model with
	// no valuation shows nothing of it.
	"valuation": "a valuation's page, #/valuation/<name>, reached by its links",
}

// Every shown item names a page (its id is a pages.register name), and
// every page is an item, the page of an item's route prefix (product,
// doc, outputs/run), a page the bar links to outside the menus or a
// development page.
func TestMenuItemsArePages(t *testing.T) {
	registered := map[string]string{}
	re := regexp.MustCompile(`pages\.register\("([^"]+)"`)
	fs.WalkDir(webFS, "web/pages", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for _, m := range re.FindAllStringSubmatch(string(raw), -1) {
			registered[m[1]] = p
		}
		return nil
	})
	if len(registered) < 5 {
		t.Fatalf("only %d pages found", len(registered))
	}
	items := map[string]bool{}
	var prefixes []string
	for _, m := range menus {
		for _, it := range m.Items {
			items[it.ID] = true
			prefixes = append(prefixes, it.Also...)
			if registered[it.ID] == "" && redirectItems[it.ID] == "" {
				t.Errorf("%s: no page registers it", it.ID)
			}
		}
	}
	for name, file := range registered {
		if items[name] || devPages[name] != "" || barPages[name] != "" {
			continue
		}
		owned := false
		for _, a := range prefixes {
			owned = owned || strings.HasPrefix(a, name+"/")
		}
		if !owned {
			t.Errorf("%s: page %q is no menu item, no item's route prefix and no development page", file, name)
		}
	}
}

// The Structure menu (ST2a): its two items in order (no Treaties),
// Reporting › Structure gone, and the old routes redirected to Mapping
// (shell.js REDIRECTS).
func TestStructureMenu(t *testing.T) {
	var got []string
	for _, m := range shownMenus() {
		if m.ID == "structure" {
			for _, it := range m.Items {
				got = append(got, it.ID+" "+it.Label)
			}
		}
		for _, it := range m.Items {
			if it.ID == "reporting/structure" {
				t.Error("Reporting › Structure is still an item")
			}
		}
	}
	if strings.Join(got, ", ") != "structure/mapping Mapping, structure/entities Entities" {
		t.Errorf("Structure's items: %v", got)
	}
	raw, err := fs.ReadFile(webFS, "web/shell.js")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{`[/^reporting\/structure$/, "structure/mapping"]`, `[/^structure$/, "structure/mapping"]`} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("shell.js has no redirect %s", want)
		}
	}
	rec := httptest.NewRecorder()
	handle((&Server{}).getState)(rec, httptest.NewRequest("GET", "/api/state", nil))
	var st struct {
		Hidden []string `json:"hidden_routes"`
	}
	json.Unmarshal(rec.Body.Bytes(), &st)
	for _, h := range st.Hidden {
		if strings.HasPrefix(h, "structure") {
			t.Errorf("reporting off hides %s", h)
		}
	}
}

// Links inside the pages use the menus' routes, never the old ones (the
// redirects are for bookmarks).
func TestNoOldRoutes(t *testing.T) {
	old := regexp.MustCompile("[\"'`]#/(?:(?:assumptions|run|results|projections/run)[\"'`/?]|(?:assets|scenarios|sensitivities)[\"'`?])")
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if old.MatchString(line) {
				t.Errorf("%s:%d links to an old route: %s", p, i+1, strings.TrimSpace(line))
			}
		}
		return nil
	})
}

// The Reporting menu is gone (VP3c, D1): no menu, item or route prefix of
// the bar is Reporting's or a period's, and every old #/reporting/… and
// #/period/… route goes to Home (shell.js REDIRECTS, P12), after the one
// that sends Reporting › Structure to Structure › Mapping.
func TestNoReportingMenu(t *testing.T) {
	for _, m := range menus {
		if m.ID == "reporting" || strings.Contains(m.Label, "Reporting") {
			t.Errorf("a Reporting menu: %+v", m)
		}
		for _, it := range m.Items {
			if strings.HasPrefix(it.ID, "reporting/") || strings.HasPrefix(it.ID, "period") || strings.Contains(it.Label+" "+it.Description, "eporting") {
				t.Errorf("%s: an item of the old Reporting menu", it.ID)
			}
			for _, a := range it.Also {
				if strings.HasPrefix(a, "reporting/") || strings.HasPrefix(a, "period/") {
					t.Errorf("%s owns the old route %s", it.ID, a)
				}
			}
		}
	}
	raw, err := fs.ReadFile(webFS, "web/shell.js")
	if err != nil {
		t.Fatal(err)
	}
	js := string(raw)
	structure := strings.Index(js, `[/^reporting\/structure$/, "structure/mapping"]`)
	reporting := strings.Index(js, `[/^reporting(\/.*)?$/, "home"]`)
	period := strings.Index(js, `[/^period(\/.*)?$/, "home"]`)
	if reporting < 0 || period < 0 {
		t.Fatalf("shell.js redirects the old routes to Home: reporting %d, period %d", reporting, period)
	}
	if structure < 0 || structure > reporting {
		t.Errorf("Reporting › Structure's redirect must come before the rest of Reporting's (first match wins)")
	}
	// The same patterns as Go regexps (the browser test follows the real
	// router): the old routes go to home, nothing else is caught.
	for _, re := range []*regexp.Regexp{regexp.MustCompile(`^reporting(\/.*)?$`), regexp.MustCompile(`^period(\/.*)?$`)} {
		for _, path := range []string{"periods", "reportingx", "valuation/reporting", "structure/mapping", "home"} {
			if re.MatchString(path) {
				t.Errorf("%s is caught by %s", path, re)
			}
		}
	}
	for _, path := range []string{"reporting", "reporting/setup", "reporting/periods", "period/2026-01-31", "period/2026-01-31/results"} {
		re := regexp.MustCompile(`^period(\/.*)?$`)
		if strings.HasPrefix(path, "reporting") {
			re = regexp.MustCompile(`^reporting(\/.*)?$`)
		}
		if got := re.ReplaceAllString(path, "home"); got != "home" {
			t.Errorf("%s goes to %s", path, got)
		}
	}
	app, _ := fs.ReadFile(webFS, "web/app.js")
	for _, gone := range []string{"reporting_setup.js", "reporting_home.js", "pages/period.js"} {
		if strings.Contains(string(app), gone) {
			t.Errorf("app.js still imports %s", gone)
		}
	}
	for _, gone := range []string{"web/pages/reporting_setup.js", "web/pages/reporting_home.js"} {
		if _, err := fs.Stat(webFS, gone); err == nil {
			t.Errorf("%s is still in the tree", gone)
		}
	}
}
