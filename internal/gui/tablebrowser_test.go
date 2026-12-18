package gui

import (
	"bytes"
	"encoding/json"
	"io"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/fstest"

	"github.com/actuarigo/actuarigo/internal/modeltables"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// packagedStarter is a server on a copy of the starter model as the package
// ships it (examples/starter/model/, the repository's tables in its own
// tables/ folder, its links into them rewritten as tools/package_beta.sh
// rewrites them), opened as the model.
func packagedStarter(t *testing.T) (*Server, string) {
	t.Helper()
	root := t.TempDir()
	model := filepath.Join(root, "model")
	for src, dst := range map[string]string{"../../examples/starter/model": model, "../../tables": filepath.Join(model, "tables")} {
		if err := os.CopyFS(dst, os.DirFS(src)); err != nil {
			t.Fatal(err)
		}
	}
	deep := regexp.MustCompile(`((?:\.\./){4,})tables/`)
	filepath.WalkDir(filepath.Join(model, "config"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isYAML(p) {
			return err
		}
		raw, _ := os.ReadFile(p)
		out := deep.ReplaceAllStringFunc(string(raw), func(m string) string { return m[9:] })
		if out != string(raw) {
			os.WriteFile(p, []byte(out), 0o644)
		}
		return nil
	})
	s := &Server{configDir: filepath.Join(root, "prefs"), homeDir: root}
	s.OpenModel(filepath.Join(model, "config", "projection.yaml"))
	if s.libraryRoot() != model {
		t.Fatalf("the model's folder %q, want %s", s.libraryRoot(), model)
	}
	return s, model
}

// browse is GET /api/tables with q.
func browse(t *testing.T, s *Server, q url.Values) browserResp {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.tablesBrowse)(rec, httptest.NewRequest("GET", "/api/tables?"+q.Encode(), nil))
	var out browserResp
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != 200 {
		t.Fatalf("%v (%d): %s", err, rec.Code, rec.Body.String())
	}
	return out
}

// browserPlaceOf is the browser's place id.
func browserPlaceOf(t *testing.T, r browserResp, id string) browserPlace {
	t.Helper()
	for _, p := range r.Places {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("no place %s among %+v", id, r.Places)
	return browserPlace{}
}

// browserTableIn is the place's table at path.
func browserTableIn(t *testing.T, p browserPlace, path string) browserTable {
	t.Helper()
	for _, x := range p.Tables {
		if x.Path == path {
			return x
		}
	}
	t.Fatalf("%s lists no %s", p.Label, path)
	return browserTable{}
}

// CL4b items 1, 4 and 6: This model on the starter lists each table once,
// by tag (XL1b, D14: each kind, under it what its tables are for, Other
// last), the folder in the details and the search, with every place that
// uses it (the Used-by walk, the same places the table page's Used by
// lists, each with its words and links); a table used in several places
// says so before it is changed; a named file not on the disk is "File not
// found"; a file in tables/ that nothing names is "Not used".
func TestTablesBrowserModel(t *testing.T) {
	s, model := packagedStarter(t)
	gone := filepath.Join(model, "config", "assumptions", "universal_life_surrender_charges.csv")
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	r := browse(t, s, url.Values{"view": {"1"}})
	if len(r.Places) != 2 || r.Places[0].ID != placeModel || r.Places[1].ID != placeLibrary || r.Open.Place != placeModel {
		t.Fatalf("the Tables view's places %+v, opening on %+v", r.Places, r.Open)
	}
	m := browserPlaceOf(t, r, placeModel)
	seen := map[string]bool{}
	for _, x := range m.Tables {
		if seen[x.Path] {
			t.Errorf("%s listed twice", x.Path)
		}
		seen[x.Path] = true
		if !strings.HasPrefix(x.Group, "kind:"+x.Kind) || !slices.ContainsFunc(m.Groups, func(g browserGroup) bool { return g.ID == x.Group && !g.Heading }) {
			t.Errorf("%s in group %q (kind %s)", x.Path, x.Group, x.Kind)
		}
		if x.Folder != "" && !strings.Contains(x.Search, strings.ToLower(x.Folder)) {
			t.Errorf("%s: the search %q does not hold its folder", x.Path, x.Search)
		}
	}
	// The groups: each kind once, in CL4a's order, Other last; under a
	// kind, what its tables are for, its Other last.
	var heads []string
	for i, g := range m.Groups {
		if !g.Sub {
			heads = append(heads, g.Label)
		}
		if g.Sub && g.Label == "Other" && i+1 < len(m.Groups) && m.Groups[i+1].Sub {
			t.Errorf("a kind's Other is not last: %+v", m.Groups)
		}
	}
	if len(heads) < 2 || heads[0] != "Mortality" || heads[len(heads)-1] != "Other" {
		t.Errorf("This model's kinds %q", heads)
	}
	if want := strings.Join([]string{strconv.Itoa(len(m.Tables)), plural(len(m.Tables), "table", "tables"), "in this model,", strconv.Itoa(len(library())), "in the library"}, " "); r.Counts != want {
		t.Errorf("counts %q, want %q", r.Counts, want)
	}

	vbt := filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	v := browserTableIn(t, m, vbt)
	uses := s.tableUsersOf(vbt)
	if v.Group != "kind:mortality/for:life" || v.Found != "This model › Mortality › Life" || v.Folder != "tables/USA_Mortality" || v.Name != "2015 VBT, age nearest birthday" || v.Mono || v.Small != "Mortality" || v.Tagged != "Mortality, life" || v.Uses != len(uses) || len(uses) < 2 {
		t.Errorf("the 2015 VBT: %+v (%d uses)", v, len(uses))
	}
	if v.Shared != sharedWords(len(uses)) || !strings.HasPrefix(v.Shared, "A change here applies to all ") {
		t.Errorf("shared: %q", v.Shared)
	}
	for _, u := range uses {
		if u.Words == "" || u.Path != vbt {
			t.Errorf("a use: %+v", u)
		}
		if u.Key == "mortality.table" && u.Line != "" && (!strings.HasPrefix(u.Href, "#/product/") || !strings.HasSuffix(u.TableHref, "/mortality/table:mortality.table") || !strings.HasSuffix(u.Words, " › Mortality table")) {
			t.Errorf("a product's mortality table: %+v", u)
		}
	}

	g := browserTableIn(t, m, gone)
	if g.Small != smallNotFound || !g.Missing || !strings.HasPrefix(g.Group, "kind:other") || g.For != "" || g.Name != "universal_life_surrender_charges.csv" || !g.Mono {
		t.Errorf("a missing file: %+v", g)
	}
	cso := browserTableIn(t, m, filepath.Join(model, "tables", "USA_Mortality", "1980_cso_alb.csv"))
	if cso.Small != smallNotUsed || cso.Uses != 0 || cso.Shared != "" {
		t.Errorf("a file nothing names: %+v", cso)
	}
	// A spread table two strategies and the EBS asset rules share: all
	// four places.
	spreads := browserTableIn(t, m, filepath.Join(model, "config", "assets", "spreads.csv"))
	su := s.tableUsersOf(spreads.Path)
	if spreads.Uses != 4 || len(su) != 4 || spreads.Shared != "A change here applies to all four places that use this table." || !strings.HasPrefix(su[0].TableHref, "#/strategy/") {
		t.Errorf("the shared spreads: %+v, %+v", spreads, su)
	}

	// Review 1: every row's count is the places Used by lists, and a row
	// with places is never "Not used".
	for _, x := range m.Tables {
		us := s.tableUsersOf(x.Path)
		if x.Uses != len(us) || (x.Small == smallNotUsed) != (len(us) == 0 && !x.Missing) {
			t.Errorf("%s: the row says %d places (%q), Used by lists %d", x.Path, x.Uses, x.Small, len(us))
		}
		for _, u := range us {
			if u.Words == "" {
				t.Errorf("%s: a place with no words: %+v", x.Path, u)
			}
		}
	}
	// The valuations' and the reserve basis's tables, listed in their
	// folders with their places.
	for rel, want := range map[string]string{
		"config/reserves/table_a_valuation_rates.csv":     "us_preneed › Legacy US statutory settings",
		"config/reserves/table_a_nonforfeiture_rates.csv": "us_preneed › Legacy US statutory settings",
		"config/reserves/payout_valuation_rates.csv":      "us_preneed › Legacy US statutory settings",
		"config/us/naic/current_spreads.csv":              "US statutory › ",
		"config/us/naic/long_term_spreads.csv":            "US statutory › ",
		"config/us/naic/default_costs.csv":                "US statutory › ",
		"config/us/npr_reference_rates.csv":               "US statutory › ",
		"tables/USA_Mortality/2017_cso_loaded_anb.csv":    "us_preneed › Legacy US statutory settings",
	} {
		p := filepath.Join(model, filepath.FromSlash(rel))
		x := browserTableIn(t, m, p)
		us := s.tableUsersOf(p)
		if x.Where != rel && x.Folder != filepath.ToSlash(filepath.Dir(rel)) || x.Small == smallNotUsed || len(us) == 0 || !slices.ContainsFunc(us, func(u tableUse) bool { return strings.HasPrefix(u.Words, want) }) {
			t.Errorf("%s: %+v, places %+v", rel, x, us)
		}
	}
	// A legacy settings file's tables are a place of each product naming
	// it, in the model's order, leading to that product's Settings file row
	// (Valuation settings, PJ2b); never a reserve basis's keys.
	var legacy []string
	for _, u := range s.tableUsersOf(filepath.Join(model, "config", "reserves", "table_a_valuation_rates.csv")) {
		if line, ok := strings.CutSuffix(u.Words, " › Legacy US statutory settings"); ok {
			legacy = append(legacy, u.Words)
			if u.Href != "#/product/"+line+"/valuation?s=statutory-basis" {
				t.Errorf("%s leads to %q", u.Words, u.Href)
			}
		} else if strings.Contains(u.Words, "Legacy US statutory") {
			t.Errorf("a legacy settings file's place in other words: %q", u.Words)
		}
	}
	if want := []string{"us_preneed › Legacy US statutory settings", "us_wl › Legacy US statutory settings", "us_fda › Legacy US statutory settings"}; !slices.Equal(legacy, want) {
		t.Errorf("a legacy settings file's places %v, want %v", legacy, want)
	}
	// The NAIC current spreads: named twice in the asset rules, one place
	// (the spreads block's key is written with the Reinvestment row),
	// opening its table page on the asset rules.
	cs := s.tableUsersOf(filepath.Join(model, "config", "us", "naic", "current_spreads.csv"))
	if len(cs) != 1 || cs[0].Href != "#/valuation/us_stat/reinvestment?field=close_table%3Areplace.defaults.current_spread_table" || !strings.HasSuffix(cs[0].TableHref, "/table:replace.defaults.current_spread_table") || cs[0].Words != "US statutory › Current spreads, NAIC Tables F and G" {
		t.Errorf("the NAIC current spreads' places %+v", cs)
	}
	// A market's scenario files are no table of This model.
	for _, x := range m.Tables {
		if strings.Contains(x.Path, "goes") {
			t.Errorf("a scenario file listed: %s", x.Path)
		}
	}
	// A treaty's table: its place opens the treaty's table page.
	yrt := s.tableUsersOf(filepath.Join(model, "config", "reinsurance", "yrt_rates.csv"))
	if len(yrt) != 1 || !strings.HasPrefix(yrt[0].TableHref, "#/product/us_term/reinsurance/") || !strings.HasSuffix(yrt[0].TableHref, "/table:rates") {
		t.Errorf("the treaty's table: %+v", yrt)
	}
}

// XL1b item 2 (D14, D15): a table in a kind's folder with no kind in its
// header is under that kind (and a second folder what it is for); one in
// another folder is under Other, for that folder; a header's tag wins; the
// search finds a table by its folder's path.
func TestTablesBrowserFolderTags(t *testing.T) {
	s, model := packagedStarter(t)
	plain := "issue_age,rate\n40,0.01\n"
	for rel, data := range map[string]string{
		"tables/lapse/plain.csv":          plain,
		"tables/lapse/vm20/deep.csv":      plain,
		"tables/reinvestment/spreads.csv": plain,
		"tables/lapse/tagged.csv":         "# actuarigo table: 1\n# name: Tagged\n# kind: mortality\n# source: mine\nissue_age,rate\n40,0.01\n",
	} {
		writeTestFile(t, filepath.Join(model, filepath.FromSlash(rel)), data)
	}
	m := browserPlaceOf(t, browse(t, s, url.Values{"view": {"1"}}), placeModel)
	at := func(rel string) browserTable {
		return browserTableIn(t, m, filepath.Join(model, filepath.FromSlash(rel)))
	}
	if x := at("tables/lapse/plain.csv"); x.Kind != "lapse" || x.Group != "kind:lapse/for:" || x.Tagged != "Lapse" || x.Small != smallNotUsed || x.Where != "tables/lapse/plain.csv" {
		t.Errorf("a table in tables/lapse/: %+v", x)
	}
	if x := at("tables/lapse/vm20/deep.csv"); x.Kind != "lapse" || x.For != "vm20" || x.Group != "kind:lapse/for:vm20" || x.Found != "This model › Lapse › Vm20" || x.Tagged != "Lapse, vm20" {
		t.Errorf("a table in tables/lapse/vm20/: %+v", x)
	}
	if x := at("tables/reinvestment/spreads.csv"); x.Kind != "other" || x.For != "reinvestment" || x.Group != "kind:other/for:reinvestment" {
		t.Errorf("a table in tables/reinvestment/: %+v", x)
	}
	if x := at("tables/lapse/tagged.csv"); x.Kind != "mortality" || x.Group != "kind:mortality/for:" || x.Where != "mine" || x.Folder != "tables/lapse" {
		t.Errorf("a header's kind over its folder's: %+v", x)
	}
	if !slices.ContainsFunc(m.Groups, func(g browserGroup) bool { return g.ID == "head:lapse" && g.Heading }) {
		t.Errorf("no Lapse heading: %+v", m.Groups)
	}
	// The search matches a folder's path.
	var hits []string
	for _, x := range m.Tables {
		if strings.Contains(x.Search, "tables/lapse/vm20") {
			hits = append(hits, filepath.Base(x.Path))
		}
	}
	if !slices.Equal(hits, []string{"deep.csv"}) {
		t.Errorf("searching the folder tables/lapse/vm20 finds %q", hits)
	}
	// The table page says which tag came from the folder.
	g := tableGridGet(t, s, filepath.Join(model, "tables", "lapse", "vm20", "deep.csv"))
	if g.FolderTags == nil || g.FolderTags.Kind != "lapse" || g.FolderTags.For != "vm20" || g.FolderTags.FromFolder != "from its folder" {
		t.Errorf("the table page's folder tags %+v", g.FolderTags)
	}
	if g := tableGridGet(t, s, filepath.Join(model, "tables", "lapse", "tagged.csv")); g.FolderTags != nil {
		t.Errorf("a tagged table's folder tags %+v", g.FolderTags)
	}
}

// tableGridGet is GET /api/table/grid?path=.
func tableGridGet(t *testing.T, s *Server, path string) tableGrid {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.tableGridAt)(rec, httptest.NewRequest("GET", "/api/table/grid?"+url.Values{"path": {path}}.Encode(), nil))
	var g tableGrid
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil || rec.Code != 200 {
		t.Fatalf("%v (%d): %s", err, rec.Code, rec.Body.String())
	}
	return g
}

// XL1b item 4: POST /api/tables/add copies CSV files into the open model's
// tables/ folder (modeltables.AddCSVs), the server's line as given; a taken
// name gets _2; then This model lists them.
func TestTablesAdd(t *testing.T) {
	s, _ := emptyModelServer(t)
	model := s.libraryRoot()
	src := t.TempDir()
	a, b := filepath.Join(src, "a.csv"), filepath.Join(src, "budget.csv")
	writeTestFile(t, a, "issue_age,rate\n40,0.01\n")
	writeTestFile(t, b, "issue_age,rate\n40,0.02\n")
	writeTestFile(t, filepath.Join(model, "tables", "budget.csv"), "x,y\n1,2\n")
	call := func(req tablesAddReq) *httptest.ResponseRecorder {
		raw, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.tablesAdd)(rec, httptest.NewRequest("POST", "/api/tables/add", bytes.NewReader(raw)))
		return rec
	}
	writeTestFile(t, filepath.Join(src, "notes.txt"), "a,b\n")
	r := call(tablesAddReq{Files: []string{a, b, filepath.Join(src, "notes.txt")}})
	var rep modeltables.AddReport
	decodeBody(t, r.Body.Bytes(), &rep)
	if r.Code != 200 || len(rep.Files) != 3 || rep.Refused != 1 ||
		rep.Words != "Added a.csv to this model's tables folder. budget.csv was added as budget_2.csv: the model already has a different budget.csv. notes.txt was not added: it is not a CSV file." {
		t.Fatalf("add: %d %+v", r.Code, rep)
	}
	m := browserPlaceOf(t, browse(t, s, url.Values{"view": {"1"}}), placeModel)
	for _, rel := range []string{"a.csv", "budget.csv", "budget_2.csv"} {
		if x := browserTableIn(t, m, filepath.Join(model, "tables", rel)); x.Group != "kind:other" || x.Mono != true {
			t.Errorf("%s: %+v", rel, x)
		}
	}
	if r := call(tablesAddReq{}); r.Code == 200 {
		t.Errorf("no files: %s", r.Body)
	}
}

// CL4b item 6: a model with no tables says so in the Table column.
func TestTablesBrowserNoTables(t *testing.T) {
	s, _ := emptyModelServer(t)
	r := browse(t, s, url.Values{"view": {"1"}})
	m := browserPlaceOf(t, r, placeModel)
	if len(m.Tables) != 0 || m.Empty != "This model has no tables yet." || !strings.HasPrefix(r.Counts, "0 tables in this model, ") {
		t.Errorf("no tables: %+v, %q", m, r.Counts)
	}
}

// CL4b item 1: the Library by tag, against CL4a's list: each kind in its
// order, a kind whose tables say what they are for a heading over each and
// its Other last; a table with no kind under Other, one with a kind and no
// "for" under its kind's Other; every table once.
func TestTablesBrowserLibraryGroups(t *testing.T) {
	head := "# actuarigo table: 1\n# name: %s\n%s# source: s\nage,rate\n0,0.1\n"
	file := func(name, tags string) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(strings.Replace(strings.Replace(head, "%s", name, 1), "%s", tags, 1))}
	}
	lib := readLibrary(fstest.MapFS{
		"a/life.csv":    file("Life one", "# kind: mortality\n# for: life\n"),
		"a/annuity.csv": file("Annuity one", "# kind: mortality\n# for: annuity\n"),
		"a/none.csv":    file("No for", "# kind: mortality\n"),
		"b/lapse.csv":   file("A lapse", "# kind: lapse\n"),
		"c/plain.csv":   file("Untagged", ""),
	})
	pl := libraryPlace(lib, "", "", "", disk)
	var got []string
	for _, g := range pl.Groups {
		w := g.Label
		if g.Heading {
			w = "[" + w + "]"
		} else if g.Sub {
			w = "  " + w
		}
		got = append(got, w)
	}
	if want := []string{"[Mortality]", "  Annuity", "  Life", "  Other", "Lapse", "Other"}; !slices.Equal(got, want) {
		t.Errorf("the groups %q, want %q", got, want)
	}
	in := func(path string) browserTable { return browserTableIn(t, pl, path) }
	if x := in("c/plain.csv"); x.Group != "kind:other" || x.Found != "Library › Other" || x.Tagged != "Other" {
		t.Errorf("an untagged table: %+v", x)
	}
	if x := in("a/none.csv"); x.Group != "kind:mortality/for:" || x.Found != "Library › Mortality › Other" {
		t.Errorf("a kind with no for: %+v", x)
	}
	// The shipped library: every table once, the groups in CL4a's kinds'
	// order, Other last.
	real := libraryPlace(library(), "", "", "", disk)
	if len(real.Tables) != len(library()) {
		t.Errorf("%d tables, the library has %d", len(real.Tables), len(library()))
	}
	var kinds []string
	for _, g := range real.Groups {
		if !g.Sub {
			kinds = append(kinds, g.Label)
		}
	}
	if want := []string{"Mortality", "Mortality improvement", "Lapse", "Asset", "Margin"}; !slices.Equal(kinds, want) {
		t.Errorf("the library's kinds %q, want %q", kinds, want)
	}
	if real.Groups[1].Label != "Life" || !real.Groups[1].Sub {
		t.Errorf("mortality's first group %+v", real.Groups[1])
	}
}

// CL4b items 2 and 3: an input with a declared kind opens the Library on
// that kind (no table in its folder or the model) and still lists every
// other kind; its search finds a table in all three places by name, file
// name, tag and source; a library table the model has a copy of says "In
// this model", the one the input names "In use here".
func TestTablesBrowserFromInput(t *testing.T) {
	s, cfg := emptyModelServer(t)
	r := browse(t, s, url.Values{"folder": {cfg}, "key": {"lapse.rates_table"}})
	if r.Kind != yamlx.TableKindLapse || r.Open.Place != placeLibrary || !strings.HasPrefix(r.Open.Group, "kind:lapse") {
		t.Errorf("a lapse input opens on %+v (kind %q)", r.Open, r.Kind)
	}
	lib := browserPlaceOf(t, r, placeLibrary)
	if lib.Groups[0].Label != "Lapse" || !slices.ContainsFunc(lib.Groups, func(g browserGroup) bool { return g.Label == "Mortality" }) || len(lib.Tables) != len(library()) {
		t.Errorf("the library's groups for a lapse input: %+v", lib.Groups)
	}
	if r.Places[0].ID != placeFolder || r.Places[0].Empty != "No tables in this folder." {
		t.Errorf("This folder: %+v", r.Places[0])
	}

	// A copy of the 2015 VBT in the model, named by a product; another in
	// the input's folder.
	model := s.libraryRoot()
	use := libraryUseCall(t, s, libraryUseReq{Path: "USA_Mortality/2015_vbt_anb.csv", From: filepath.Join(cfg, "projection.yaml")})
	raw, _ := os.ReadFile(use.File)
	os.WriteFile(filepath.Join(cfg, "vbt_local.csv"), raw, 0o644)
	r = browse(t, s, url.Values{"folder": {cfg}, "key": {"mortality.table"}, "cur": {use.File}})
	if r.Open.Place != placeModel || r.Open.Path != use.File {
		t.Errorf("opens on %+v, want the table it names in This model", r.Open)
	}
	if x := browserTableIn(t, browserPlaceOf(t, r, placeLibrary), "USA_Mortality/2015_vbt_anb.csv"); x.Small != smallNow || !x.InModel || x.File != use.File {
		t.Errorf("the library's 2015 VBT: %+v", x)
	}
	if x := browserTableIn(t, browserPlaceOf(t, r, placeLibrary), "USA_Mortality/2017_cso_loaded_anb.csv"); x.Small != "" || x.InModel {
		t.Errorf("a library table not in the model: %+v", x)
	}
	r = browse(t, s, url.Values{"folder": {cfg}, "key": {"mortality.table"}})
	if x := browserTableIn(t, browserPlaceOf(t, r, placeLibrary), "USA_Mortality/2015_vbt_anb.csv"); x.Small != smallInModel {
		t.Errorf("the library's 2015 VBT, not named here: %+v", x)
	}
	if x := browserTableIn(t, browserPlaceOf(t, r, placeModel), use.File); x.Group != "kind:mortality/for:life" || x.Folder != "tables/USA_Mortality" || x.Small != smallNotUsed {
		t.Errorf("the model's copy, nothing naming it: %+v", x)
	}
	_ = model
	// The search: every place, by name, file name, tag and source.
	match := func(word string) map[string]int {
		out := map[string]int{}
		for _, p := range r.Places {
			for _, x := range p.Tables {
				if strings.Contains(x.Search, strings.ToLower(word)) {
					out[p.ID]++
				}
			}
		}
		return out
	}
	if m := match("2015 VBT"); m[placeFolder] != 1 || m[placeModel] != 1 || m[placeLibrary] != 1 {
		t.Errorf("searching by name: %v", m)
	}
	if m := match("vbt_local"); m[placeFolder] != 1 || m[placeLibrary] != 0 {
		t.Errorf("searching by file name: %v", m)
	}
	if m := match("preneed"); m[placeLibrary] < 1 {
		t.Errorf("searching by tag: %v", m)
	}
	if m := match("society of actuaries"); m[placeLibrary] < 2 {
		t.Errorf("searching by source: %v", m)
	}
}

// CL4b: a library table's details are its embedded bytes, read only; Used
// by is the model's copy's.
func TestTablesBrowserLibraryGrid(t *testing.T) {
	s, _ := emptyModelServer(t)
	rec := httptest.NewRecorder()
	handle(s.tableGridAt)(rec, httptest.NewRequest("GET", "/api/table/grid?library=1&path="+url.QueryEscape("USA_Mortality/2015_vbt_anb.csv"), nil))
	var g tableGrid
	if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
		t.Fatal(err, rec.Body.String())
	}
	if g.Error != "" || len(g.Rows) == 0 || g.Shape == "" || len(g.UsedBy) != 0 || g.Metadata.Name != "2015 VBT, age nearest birthday" {
		t.Errorf("the library's 2015 VBT: %+v rows, shape %q, used by %v, error %q", len(g.Rows), g.Shape, g.UsedBy, g.Error)
	}
}

// CL4b item 4: Tables is an item of the Liabilities menu and of the Assets
// menu (one page, two ways in), and the global search finds it.
func TestTablesViewMenusAndSearch(t *testing.T) {
	s, _ := emptyModelServer(t)
	var items []string
	for _, e := range s.buildSearchIndex() {
		if e.Kind == "item" && e.Title == "Tables" {
			items = append(items, e.Menu+" "+e.Item+" "+e.Route)
		}
	}
	if want := []string{"liabilities liabilities/tables #/liabilities/tables", "assets assets/tables #/assets/tables"}; !slices.Equal(items, want) {
		t.Errorf("the search's Tables %q, want %q", items, want)
	}
}

// logFiles is Files that records every path it is asked about.
type logFiles struct {
	Files
	mu   sync.Mutex
	seen []string
}

func (l *logFiles) note(p string) {
	l.mu.Lock()
	l.seen = append(l.seen, filepath.Clean(p))
	l.mu.Unlock()
}
func (l *logFiles) Read(p string) ([]byte, error)           { l.note(p); return l.Files.Read(p) }
func (l *logFiles) Open(p string) (io.ReadCloser, error)    { l.note(p); return l.Files.Open(p) }
func (l *logFiles) Stat(p string) (fs.FileInfo, error)      { l.note(p); return l.Files.Stat(p) }
func (l *logFiles) ReadDir(p string) ([]fs.DirEntry, error) { l.note(p); return l.Files.ReadDir(p) }
func (l *logFiles) Exists(p string) bool                    { l.note(p); return l.Files.Exists(p) }

// CL4b review 2: closes stay inside valuations. Neither GET /api/tables
// nor the describe call opens, lists or asks about anything inside a
// valuation's closes folder or a run's output folder, however tempting
// the files planted there (a period.yaml, a YAML naming a table).
func TestTablesWalkSkipsClosesAndRuns(t *testing.T) {
	s, model := packagedStarter(t)
	closes := filepath.Join(model, "config", "us", "closes")
	out := filepath.Join(model, "output") // all_blocks.yaml's out
	plant := map[string]string{
		filepath.Join(closes, "2025-12-31", "period.yaml"): "valuation_date: 2025-12-31\n",
		filepath.Join(closes, "2025-12-31", "extra.yaml"):  "mortality: {table: ../../../../tables/USA_Mortality/1980_cet_alb.csv}\n",
		filepath.Join(out, "run1", "inputs.yaml"):          "mortality: {table: ../../tables/USA_Mortality/1980_cet_alb.csv}\n",
		filepath.Join(out, "run1", "run_inputs.csv"):       "file,sha256\n",
	}
	for p, body := range plant {
		os.MkdirAll(filepath.Dir(p), 0o755)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	lf := &logFiles{Files: localFiles{}}
	s.fs = lf
	was := disk
	disk = lf
	t.Cleanup(func() { disk = was })
	browse(t, s, url.Values{"view": {"1"}})
	for _, rel := range []string{"tables/USA_Mortality/1980_cet_alb.csv", "tables/USA_Mortality/2015_vbt_anb.csv", "config/reserves/table_a_valuation_rates.csv"} {
		rec := httptest.NewRecorder()
		handle(s.tableGridAt)(rec, httptest.NewRequest("GET", "/api/table/grid?path="+url.QueryEscape(filepath.Join(model, filepath.FromSlash(rel))), nil))
		if rec.Code != 200 {
			t.Fatalf("%s: %s", rel, rec.Body.String())
		}
	}
	if len(lf.seen) == 0 {
		t.Fatal("the logging Files saw nothing")
	}
	for _, p := range lf.seen {
		for _, d := range []string{closes, out} {
			if p == d || strings.HasPrefix(p, d+string(filepath.Separator)) {
				t.Errorf("the table walks touched %s", p)
			}
		}
	}
	// The planted table is no place of a close or a run.
	if us := s.tableUsersOf(filepath.Join(model, "tables", "USA_Mortality", "1980_cet_alb.csv")); len(us) != 0 {
		t.Errorf("a close's or a run's file read as a place: %+v", us)
	}
}

func TestTableGridMatchesReferenceUsingModelPaths(t *testing.T) {
	s, _ := emptyModelServer(t)
	dir := t.TempDir()
	path := filepath.Join(dir, "rates.csv")
	if err := os.WriteFile(path, []byte("policy_year,rate\n1,0.001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		ref  string
		same bool
	}{
		{".//rates.csv", true},
		{"sub/../rates.csv", true},
		{path, true},
		{"../rates.csv", false},
		{"", false},
	} {
		query := url.Values{"path": {path}, "reference": {tc.ref}, "reference_dir": {dir}}
		rec := httptest.NewRecorder()
		handle(s.tableGridAt)(rec, httptest.NewRequest("GET", "/api/table/grid?"+query.Encode(), nil))
		var got tableGrid
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != 200 {
			t.Fatalf("%v (%d): %s", err, rec.Code, rec.Body.String())
		}
		if got.Error != "" {
			t.Fatal(got.Error)
		}
		if got.SameReference != tc.same {
			t.Errorf("reference %q matches %t, want %t", tc.ref, got.SameReference, tc.same)
		}
	}
}

// A table a nonforfeiture basis names: its place, "Nonforfeiture basis
// <file> › …", opens Liabilities' Nonforfeiture basis row on the
// projection page; a legacy US statutory settings file's place opens the
// Settings file row of the product naming it (PJ2b).
func TestTablePlaceNonforfeitureBasis(t *testing.T) {
	s, model := packagedStarter(t)
	run := filepath.Join(model, "config", "projections", "all_blocks.yaml")
	raw, err := os.ReadFile(run)
	if err != nil || !strings.Contains(string(raw), "\nnonforfeiture: none\n") {
		t.Fatalf("the starter's run file: %v\n%s", err, raw)
	}
	writeTestFile(t, run, strings.Replace(string(raw), "\nnonforfeiture: none\n", "\nnonforfeiture: ../reserves/legacy_basis.yaml\n", 1))
	us := s.tableUsersOf(filepath.Join(model, "config", "reserves", "table_a_nonforfeiture_rates.csv"))
	var nf, res bool
	for _, u := range us {
		if strings.HasPrefix(u.Words, "Nonforfeiture basis legacy_basis.yaml › ") {
			nf = true
			if u.Href != "#/projection?s=field-nonforfeiture" {
				t.Errorf("a nonforfeiture basis's place opens %q", u.Href)
			}
		}
		if strings.HasSuffix(u.Words, " › Legacy US statutory settings") {
			res = true
			if !strings.HasPrefix(u.Href, "#/product/") || !strings.HasSuffix(u.Href, "/valuation?s=statutory-basis") {
				t.Errorf("a legacy settings file's place opens %q", u.Href)
			}
		}
	}
	if !nf || !res {
		t.Errorf("the table's places (nonforfeiture %v, legacy settings %v): %+v", nf, res, us)
	}
}
