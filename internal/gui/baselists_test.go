package gui

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// baseListModel is the coverage example with a treaty file and projections
// that extend others: child.yaml with no list, own.yaml with its own
// products.
func baseListModel(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(copyTree(t), "examples_legacy", "assets_coverage")
	for f, text := range map[string]string{
		"treaties.yaml":     "treaties:\n  - {name: first, form: coinsurance, quota_share: 0.4, allowance_pct_of_premium_by_policy_year: [0.1]}\n",
		"treaty_child.yaml": "extends: treaties.yaml\n",
		"child.yaml":        "extends: projection.yaml\nhorizon_years: 20\n",
		"own.yaml":          "extends: projection.yaml\nlines_of_business:\n  - {name: mine, product: fda, inforce: inforce.csv, inforce_layout: inforce_layout.yaml, assumptions: liability_assumptions.yaml}\n",
	} {
		os.WriteFile(filepath.Join(dir, f), []byte(text), 0o644)
	}
	return dir
}

// addItem saves a page's document with an item of the base's, renamed,
// added to a list.
func addItem(t *testing.T, s *Server, kind docKind, base, file, key string) map[string]any {
	t.Helper()
	items, _ := apiGetDoc(t, s, kind, base, "").Values[key].([]any)
	if len(items) == 0 {
		t.Fatalf("%s gives no %s", base, key)
	}
	item := maps.Clone(items[0].(map[string]any))
	item["name"] = "added"
	req := reqFrom(apiGetDoc(t, s, kind, file, ""), "")
	own, _ := req.Values[key].([]any)
	req.Values[key] = append(own, item)
	return apiSaveDoc(t, s, req)
}

// An item added to a list a file leaves to its base is refused, naming the
// list and the base, and the file is not touched: each list, through the
// page's save. The page is told where each is added.
func TestBaseListNotReplaced(t *testing.T) {
	dir := baseListModel(t)
	for _, c := range []struct {
		kind                  docKind
		base, file, key, name string
	}{
		{docProjection, "projection.yaml", "child.yaml", "lines_of_business", "Products in this model"},
		{docProjection, "projection.yaml", "child.yaml", "asset_portfolios", "Asset portfolios"},
		{docProjection, "projection.yaml", "child.yaml", "asset_strategies", "Reinvestment strategies"},
		{docProjection, "projection.yaml", "own.yaml", "asset_portfolios", "Asset portfolios"},
		{docReinsurance, "treaties.yaml", "treaty_child.yaml", "treaties", "Treaties"},
	} {
		s, base, file := &Server{}, filepath.Join(dir, c.base), filepath.Join(dir, c.file)
		if got := apiGetDoc(t, s, c.kind, file, "").BaseLists[c.key]; got != base {
			t.Errorf("%s %s: added in %q, want %s", c.file, c.key, got, base)
		}
		before, _ := os.ReadFile(file)
		out := addItem(t, s, c.kind, base, file, c.key)
		errs, _ := out["errors"].([]any)
		want := c.name + ": " + c.file + " takes these from " + c.base + ", and one added here would replace them all. Add it in " + c.base + ". For a list of its own instead, type the list in " + c.file + " with a text editor"
		if out["saved"] == true || len(errs) != 1 || errs[0] != want {
			t.Errorf("%s %s: %v, want %q", c.file, c.key, out, want)
		}
		if after, _ := os.ReadFile(file); string(after) != string(before) {
			t.Errorf("%s %s: refused, and the file changed:\n%s", c.file, c.key, after)
		}
	}
}

// A list the file has of its own, none (~) among them, takes an item as
// before; so does one no base gives, and a value of the file that is no
// list.
func TestOwnListStillSaves(t *testing.T) {
	dir := baseListModel(t)
	path := func(f string) string { return filepath.Join(dir, f) }
	s := &Server{}
	base := path("projection.yaml")
	if out := addItem(t, s, docProjection, base, path("own.yaml"), "lines_of_business"); out["saved"] != true {
		t.Errorf("a product beside the file's own: %v", out)
	}
	if l := parsedDoc(rawText(t, path("own.yaml")))["lines_of_business"].([]any); len(l) != 2 {
		t.Errorf("%d products, want its own and the one added", len(l))
	}
	os.WriteFile(path("none.yaml"), []byte("extends: projection.yaml\nasset_strategies: ~\n"), 0o644)
	if out := addItem(t, s, docProjection, base, path("none.yaml"), "asset_strategies"); out["saved"] != true {
		t.Errorf("a strategy in a file set to none: %v", out)
	}
	os.WriteFile(path("bare.yaml"), []byte("horizon_years: 10\n"), 0o644)
	os.WriteFile(path("over_bare.yaml"), []byte("extends: bare.yaml\n"), 0o644)
	if out := addItem(t, s, docProjection, base, path("over_bare.yaml"), "asset_strategies"); out["saved"] != true {
		t.Errorf("a strategy no base gives any of: %v", out)
	}
	req := reqFrom(apiGetDoc(t, s, docProjection, path("child.yaml"), ""), "")
	req.Values["horizon_years"] = 15
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Errorf("the horizon alone: %v", out)
	}
	if doc, _, _, err := yamlx.LoadMerged(path("child.yaml"), nil); err != nil || doc.Get("asset_strategies") == nil || doc.Get("lines_of_business") == nil {
		t.Errorf("the horizon saved, the base's lists: %v", err)
	}
}

// A segment added to a segments file that extends another is refused too: it
// would replace the base's, and the portfolios they split would go to one
// pool.
func TestBaseListNotReplacedSegments(t *testing.T) {
	dir := filepath.Join(copyTree(t), "structure", "group")
	base, child := filepath.Join(dir, "segments.yaml"), filepath.Join(dir, "segments_child.yaml")
	os.WriteFile(child, []byte("extends: segments.yaml\n"), 0o644)
	s := &Server{}
	if got := apiGetDoc(t, s, docSegments, child, "").BaseLists["segments"]; got != base {
		t.Errorf("segments added in %q, want %s", got, base)
	}
	out := addItem(t, s, docSegments, base, child, "segments")
	if errs, _ := out["errors"].([]any); out["saved"] == true || len(errs) != 1 || !strings.HasSuffix(errs[0].(string), "segments_child.yaml takes these from segments.yaml, and one added here would replace them all. Add it in segments.yaml. For a list of its own instead, type the list in segments_child.yaml with a text editor") {
		t.Errorf("a segment beside the base's: %v", out)
	}
	if after := string(rawText(t, child)); after != "extends: segments.yaml\n" {
		t.Errorf("refused, and the file changed:\n%s", after)
	}
	if out := addItem(t, s, docSegments, base, base, "segments"); out["saved"] != true {
		t.Errorf("a segment in the base itself: %v", out)
	}
}

func rawText(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// The Portfolios and Reinvestment strategies pages write the model's file.
// Where it extends another that gives the list, New is refused there too, and
// leaves no file behind.
func TestBaseListNotReplacedByNew(t *testing.T) {
	dir := baseListModel(t)
	path := func(f string) string { return filepath.Join(dir, f) }
	// The model is the file nearest the root that holds the products.
	text := string(rawText(t, path("projection.yaml")))
	i, j := strings.Index(text, "lines_of_business:"), strings.Index(text, "asset_portfolios:")
	os.WriteFile(path("projection.yaml"), []byte(text[:i]+text[j:]), 0o644)
	run := strings.Replace(string(rawText(t, path("run.yaml"))), "projection: projection.yaml", "projection: own.yaml", 1)
	os.WriteFile(path("run.yaml"), []byte(run), 0o644)
	s := &Server{prefs: prefs{RunFile: path("run.yaml")}}
	if got := s.modelPath(); got != path("own.yaml") {
		t.Fatalf("the model is %s", got)
	}
	before := string(rawText(t, path("own.yaml")))
	for what, do := range map[string]func() error{
		"Asset portfolios: ": func() error { return s.changePortfolios(portfoliosReq{Action: "create", Name: "second"}) },
		"Reinvestment strategies: ": func() error {
			return s.changeStrategies(portfoliosReq{Action: "create", Name: "second", Kind: "invest_new_money"})
		},
	} {
		if err := do(); err == nil || !strings.Contains(err.Error(), what) || !strings.Contains(err.Error(), "Add it in projection.yaml. ") {
			t.Errorf("%s%v", what, err)
		}
	}
	if after := string(rawText(t, path("own.yaml"))); after != before {
		t.Errorf("refused, and the model changed:\n%s", after)
	}
	for _, f := range []string{"assets/second_assumptions.yaml", "strategies/second.yaml"} {
		if _, err := os.Stat(path(f)); err == nil {
			t.Errorf("refused, and %s is left", f)
		}
	}
}

// Duplicate, on both pages, copies one of the model's own: over a list left
// to the base there is none, so it is refused and leaves no file behind.
func TestBaseListNotReplacedByDuplicate(t *testing.T) {
	dir := baseListModel(t)
	path := func(f string) string { return filepath.Join(dir, f) }
	text := string(rawText(t, path("projection.yaml")))
	i, j := strings.Index(text, "lines_of_business:"), strings.Index(text, "asset_portfolios:")
	os.WriteFile(path("projection.yaml"), []byte(text[:i]+text[j:]), 0o644)
	run := strings.Replace(string(rawText(t, path("run.yaml"))), "projection: projection.yaml", "projection: own.yaml", 1)
	os.WriteFile(path("run.yaml"), []byte(run), 0o644)
	s := &Server{prefs: prefs{RunFile: path("run.yaml")}}
	before := filesUnder(t, dir)
	for what, do := range map[string]func() error{
		"a portfolio": func() error {
			return s.changePortfolios(portfoliosReq{Action: "duplicate", Name: "second", From: "coverage", How: "copy"})
		},
		"a strategy": func() error {
			return s.changeStrategies(portfoliosReq{Action: "duplicate", Name: "second", From: "coverage_fixed", How: "copy"})
		},
	} {
		if err := do(); err == nil {
			t.Errorf("%s duplicated over the base's list", what)
		} else {
			t.Logf("%s: %v", what, err)
		}
	}
	if after := filesUnder(t, dir); !maps.Equal(after, before) {
		t.Errorf("refused, and the model's folder changed")
	}
}

// A file that extends another, opened and saved with nothing changed, keeps
// its bytes; and through two levels the page names the file that gives the
// list, not the one between.
func TestBaseListUntouchedAndDeeper(t *testing.T) {
	dir := baseListModel(t)
	path := func(f string) string { return filepath.Join(dir, f) }
	s := &Server{}
	for _, c := range []struct {
		kind            docKind
		file, text, key string
		base            string
	}{
		{docProjection, "child.yaml", "format_version: 2\nextends: projection.yaml # the model\nhorizon_years: 20\n", "asset_portfolios", "projection.yaml"},
		{docProjection, "grandchild.yaml", "format_version: 2\nextends: child.yaml\nhorizon_years: 10 # shorter\n", "asset_portfolios", "projection.yaml"},
		{docReinsurance, "treaty_child.yaml", "format_version: 2\nextends: treaties.yaml # the deal\n", "treaties", "treaties.yaml"},
		{docReinsurance, "treaty_grandchild.yaml", "format_version: 2\nextends: treaty_child.yaml\n", "treaties", "treaties.yaml"},
	} {
		os.WriteFile(path(c.file), []byte(c.text), 0o644)
		got := apiGetDoc(t, s, c.kind, path(c.file), "")
		if got.BaseLists[c.key] != path(c.base) {
			t.Errorf("%s: %s added in %q, want %s", c.file, c.key, got.BaseLists[c.key], c.base)
		}
		if out := apiSaveDoc(t, s, reqFrom(got, "")); out["saved"] != true {
			t.Errorf("%s: saved untouched: %v", c.file, out)
		}
		if after := string(rawText(t, path(c.file))); after != c.text {
			t.Errorf("%s: saved untouched, and it changed:\n%s", c.file, after)
		}
		if out := addItem(t, s, c.kind, path(c.base), path(c.file), c.key); out["saved"] == true {
			t.Errorf("%s: an item added over the base's %s was saved", c.file, c.key)
		}
	}
}

// Structure over a blocks or entities file that extends another: a save that
// would write the list is refused in the same words, and nothing is written.
func TestBaseListNotReplacedOnStructure(t *testing.T) {
	for kind, ch := range map[string]entityChange{
		"blocks":   {Op: "add_block", Name: "a3", Entity: "A"},
		"entities": {Op: "add_entity", Name: "C"},
	} {
		t.Run(kind, func(t *testing.T) {
			s, dir := entitiesModel(t)
			file, base := kind+".yaml", kind+"_base.yaml"
			if err := os.Rename(filepath.Join(dir, file), filepath.Join(dir, base)); err != nil {
				t.Fatal(err)
			}
			os.WriteFile(filepath.Join(dir, file), []byte("extends: "+base+"\n"), 0o644)
			before := filesUnder(t, dir)
			_, err := saveEntities(t, s, ch)
			if err == nil || !strings.Contains(err.Error(), file+" takes these from "+base+", and one added here would replace them all. Add it in "+base) {
				t.Errorf("%v", err)
			}
			if !maps.Equal(filesUnder(t, dir), before) {
				t.Error("refused, and the model's folder changed")
			}
		})
	}
}

// filesUnder are the texts of the files under dir, by path.
func filesUnder(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.Walk(dir, func(p string, fi os.FileInfo, err error) error {
		if err != nil || fi.IsDir() {
			return err
		}
		out[p] = string(rawText(t, p))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}
