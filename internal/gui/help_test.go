package gui

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"
	"testing/fstest"
)

func getHelpJSON(t *testing.T, s *Server, query string, v any) int {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.getHelp)(rec, httptest.NewRequest("GET", "/api/help"+query, nil))
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), v); err != nil {
			t.Fatalf("%s: %v: %s", query, err, rec.Body)
		}
	}
	return rec.Code
}

// /api/help lists the embedded documents, the index first, with the FDA
// document for fda; ?doc= serves one file's text, set=app the app's own
// help; a name outside the set is not found.
func TestHelpAPI(t *testing.T) {
	s := &Server{docs: fstest.MapFS{
		"products/fixed_deferred_annuity.md": {Data: []byte("*Generated.*\n\n# Fixed deferred annuity (FDA)\n\nText.\n")},
		"README.md":                          {Data: []byte("# Actuarigo actuarial documentation\n")},
		"limitations.md":                     {Data: []byte("# Limitations\n")},
		"tables.md":                          {Data: []byte("# Tables\n")},
		"validation.md":                      {Data: []byte("# Validation\n")},
		"notes.md":                           {Data: []byte("# Notes\n")},
	}}
	var list []helpDoc
	if code := getHelpJSON(t, s, "", &list); code != 200 {
		t.Fatalf("list: %d", code)
	}
	want := []helpDoc{{Name: "README.md", Title: "Actuarigo actuarial documentation"},
		{Name: "limitations.md", Title: "Limitations"},
		{Name: "products/fixed_deferred_annuity.md", Title: "Fixed deferred annuity (FDA)", Product: "fda"}}
	if len(list) != len(want) || list[0] != want[0] || list[1] != want[1] || list[2] != want[2] {
		t.Errorf("list: %+v\nwant %+v", list, want)
	}
	var doc struct{ Name, Text string }
	if code := getHelpJSON(t, s, "?doc=products/fixed_deferred_annuity.md", &doc); code != 200 || !strings.Contains(doc.Text, "# Fixed deferred annuity") {
		t.Errorf("doc: %d %+v", code, doc)
	}
	if code := getHelpJSON(t, s, "?doc=operators.md&set=app", &doc); code != 200 || !strings.Contains(doc.Text, "# ") {
		t.Errorf("the app's own help: %d %+v", code, doc)
	}
	for _, bad := range []string{"../help.go", "quickstart.md", "products/missing.md", "/README.md", "tables.md", "validation.md", "notes.md"} {
		if code := getHelpJSON(t, s, "?doc="+bad, &doc); code != 404 {
			t.Errorf("%s: %d, want 404", bad, code)
		}
	}
	if code := getHelpJSON(t, &Server{}, "", &list); code != 200 || len(list) != 0 {
		t.Errorf("no documentation: %d %+v", code, list)
	}
}

// Every product document the binary embeds (docs/actuarial/products/*.md)
// says which product it is for, and every entry names a document.
func TestHelpProductsHaveEntries(t *testing.T) {
	entries, err := os.ReadDir("../../docs/actuarial/products")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]bool{}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".md") {
			files[e.Name()] = true
			if helpProducts[e.Name()] == "" {
				t.Errorf("products/%s has no entry in helpProducts (help.go): which product's page opens it?", e.Name())
			}
		}
	}
	if !files["fixed_deferred_annuity.md"] {
		t.Errorf("no FDA document found")
	}
	for name := range helpProducts {
		if !files[name] {
			t.Errorf("helpProducts names products/%s, which does not exist", name)
		}
	}
}

// Every document the Help menu shows from the repository's documentation
// (docs/actuarial, as the binary embeds it) is linked from a row of the
// index's "## Documents" table, which the Product documentation page lists
// (help.js, listPage): a document written without its row would not be
// listed. A row for a document not written yet has no link.
func TestHelpIndexListsShownDocuments(t *testing.T) {
	docs := os.DirFS("../../docs/actuarial")
	raw, err := fs.ReadFile(docs, "README.md")
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(string(raw), "\n")
	at := -1
	for i, l := range lines {
		if strings.TrimSpace(l) == "## Documents" {
			at = i
		}
	}
	if at < 0 {
		t.Fatal(`the index has no "## Documents" heading`)
	}
	linked := map[string]bool{}
	i := at + 1
	for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "|") {
		i++
	}
	link := regexp.MustCompile(`^\|\s*\[[^\]]*\]\(([^)#]+)`)
	for i += 2; i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), "|"); i++ {
		if m := link.FindStringSubmatch(strings.TrimSpace(lines[i])); m != nil {
			linked[m[1]] = true
		}
	}
	list := helpList(docs)
	if len(list) < 12 || list[0].Name != "README.md" {
		t.Fatalf("the Help menu shows %d documents: %+v", len(list), list)
	}
	for _, d := range list[1:] {
		if !linked[d.Name] {
			t.Errorf("%s is shown in Help, but no row of the index's Documents table links it (its first cell: [Title](%s))", d.Name, d.Name)
		}
	}
	for name := range linked {
		if !helpShown(name) && name != "tables.md" {
			t.Errorf("the index links %s, which the Help menu does not show (helpPages, help.go)", name)
		}
	}
}

// Every "<Menu> › <Item>" in the documentation's quick start whose menu is
// one of the bar's names an item the bar shows under that menu, with that
// item's label, so the text cannot drift from the bar. The quick start
// writes menus in words, not links (its links work on the public
// repository too).
func TestQuickStartNamesShownItems(t *testing.T) {
	raw, err := os.ReadFile("../../docs/actuarial/quick_start.md")
	if err != nil {
		t.Fatal(err)
	}
	text := regexp.MustCompile(`(?s)<!--.*?-->`).ReplaceAllString(string(raw), "")
	shown := map[string]bool{} // "Menu › Item"
	menuNames := map[string]bool{}
	for _, m := range shownMenus() {
		menuNames[m.Label] = true
		for _, it := range m.Items {
			shown[m.Label+" › "+it.Label] = true
		}
	}
	found := 0
	for _, m := range regexp.MustCompile(`(\p{Lu}[\p{L} ]*?) › ([\p{Lu}][\p{L}\- ]*\p{L})`).FindAllStringSubmatch(text, -1) {
		menu := m[1][strings.LastIndex(" "+m[1], " "):]
		if !menuNames[menu] {
			continue
		}
		found++
		item := m[2]
		ok := false
		for name := range shown {
			if strings.HasPrefix(menu+" › "+item, name) {
				ok = true
			}
		}
		if !ok {
			t.Errorf("the quick start names %q: no such item on the bar", menu+" › "+item)
		}
	}
	if found < 3 {
		t.Errorf("only %d menu items named", found)
	}
}

// /help/img/<file> serves a picture under the documentation's img/, and
// nothing else.
func TestHelpImage(t *testing.T) {
	s := &Server{docs: fstest.MapFS{
		"img/home.png":   {Data: []byte("\x89PNG")},
		"README.md":      {Data: []byte("# Index\n")},
		"img/secret.txt": {Data: []byte("no")},
	}}
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("GET /help/img/{file}", s.getHelpImage)
	get := func(path string) (int, string) {
		rec := httptest.NewRecorder()
		s.mux.ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Code, rec.Header().Get("Content-Type")
	}
	if code, typ := get("/help/img/home.png"); code != 200 || typ != "image/png" {
		t.Errorf("the picture: %d %s", code, typ)
	}
	for _, bad := range []string{"/help/img/missing.png", "/help/img/secret.txt", "/help/img/..%2FREADME.md", "/help/img/README.md"} {
		if code, _ := get(bad); code != 404 {
			t.Errorf("%s: %d, want 404", bad, code)
		}
	}
}

// "Asset class" is called Sector on every page: no document schema's
// names or help, no help page and no asset format field's help says
// "asset class" (the YAML key asset_class stays).
func TestNoAssetClassWording(t *testing.T) {
	bad := regexp.MustCompile(`(?i)asset[ _-]?class(es)?\b`)
	say := func(where, text string) {
		if m := bad.FindString(text); m != "" && !strings.Contains(m, "_") {
			t.Errorf("%s says %q: %.120s", where, m, text)
		}
	}
	for kind, s := range documentSchemas {
		raw, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		// The keys (asset_class) are not words on the page.
		say(string(kind)+" schema", regexp.MustCompile(`"key":"[^"]*"`).ReplaceAllString(string(raw), ""))
	}
	pages, _ := fs.Glob(webFS, "web/help/*.md")
	for _, p := range pages {
		raw, _ := fs.ReadFile(webFS, p)
		say(p, string(raw))
	}
	for _, c := range layoutCatalogs {
		for _, f := range wizardFields(c.cat) {
			say(c.Record+"."+f.Name, f.Help+" "+f.Default)
		}
	}
}

// About's license lines match the repository's files: the copyright line is
// NOTICE's, the license LICENSE's, and every file the notices line names is
// at the root (and so in the package, tools/package_beta.sh).
func TestAboutLicense(t *testing.T) {
	notice, err := os.ReadFile("../../NOTICE")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(notice), Copyright+"\n") {
		t.Errorf("NOTICE does not hold the copyright line About shows, %q", Copyright)
	}
	license, err := os.ReadFile("../../LICENSE")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(license), "Apache License\n                           Version 2.0, January 2004") || !strings.Contains(License, "Apache License, Version 2.0") {
		t.Errorf("About says %q; LICENSE is not the Apache License 2.0", License)
	}
	for _, name := range []string{"LICENSE", "NOTICE", "THIRD_PARTY_NOTICES.md"} {
		if !strings.Contains(Notices, name) {
			t.Errorf("About's notices line does not name %s: %q", name, Notices)
		}
		if _, err := os.Stat("../../" + name); err != nil {
			t.Errorf("About names %s: %v", name, err)
		}
	}
	a := (&Server{version: "1.0"}).about()
	if a["license"] != License || a["copyright"] != Copyright || a["notices"] != Notices {
		t.Errorf("about: %v", a)
	}
}
