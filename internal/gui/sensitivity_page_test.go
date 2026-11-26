package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
)

// sn3bGet is GET /api/sensitivities/changes, decoded into out.
func sn3bGet(t *testing.T, s *Server, sp, name string, out any) {
	t.Helper()
	rec := httptest.NewRecorder()
	q := url.Values{"path": {sp}}
	if name != "" {
		q.Set("name", name)
	}
	handle(s.sensitivityChanges)(rec, httptest.NewRequest("GET", "/api/sensitivities/changes?"+q.Encode(), nil))
	if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil || rec.Code != 200 {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
}

// sn3bPost posts body to a handler.
func sn3bPost(t *testing.T, fn func(*Server) func(*http.Request) (any, error), s *Server, body any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	handle(fn(s))(rec, httptest.NewRequest("POST", "/", bytes.NewReader(raw)))
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("%v: %s", err, rec.Body.String())
	}
	return out
}

type sn3bPage struct {
	Rows []struct {
		changeRow
		Effects []string `json:"effects"`
	} `json:"rows"`
	Summary  string        `json:"summary"`
	Kind     string        `json:"kind"`
	Kinds    []string      `json:"kinds"`
	Note     string        `json:"note"`
	Pages    []sensPageRow `json:"pages"`
}

// The list's rows and the sensitivity's page (SN3b §1, §2): each
// sensitivity's summary and kind in the server's words; the page's rows
// to the files it has and can have; the one note on both kinds.
func TestSensitivityPageAndList(t *testing.T) {
	s, sp, _ := sn1bChangesModel(t)
	var list struct {
		Sensitivities []sensListRow `json:"sensitivities"`
	}
	sn3bGet(t, s, sp, "", &list)
	got := map[string]sensListRow{}
	var order []string
	for _, r := range list.Sensitivities {
		got[r.Name] = r
		order = append(order, r.Name)
	}
	for name, want := range map[string][2]string{
		"every":   {"Net default rate × 1.5 on every portfolio", "Asset"},
		"up":      {"3 inputs on starter", "Asset"},
		"variant": {"Strategy: a variant", "Asset"},
		"fin":     {"Initial surplus 500000 → 300000 on the financials", "Asset"},
		"hold":    {"Strategy: none", "Asset"},
	} {
		if r := got[name]; r.Summary != want[0] || r.Kind != want[1] {
			t.Errorf("%s: %+v, want %q %q", name, r, want[0], want[1])
		}
	}
	if strings.Join(order, ",") != "every,up,variant,fin,hold" {
		t.Errorf("the file's order: %v", order)
	}

	var p sn3bPage
	sn3bGet(t, s, sp, "hold", &p)
	ids := []string{}
	for _, r := range p.Pages {
		ids = append(ids, r.ID+"="+r.Text)
	}
	if strings.Join(ids, " ") != "products=Not changed product:preneed=Not changed portfolios=Not changed portfolio:starter=Not changed strategy=" {
		t.Errorf("pages: %v", ids)
	}
	if p.Note != "" {
		t.Errorf("note: %q", p.Note)
	}

	// Add: a product's file (as New sensitivity makes it), then both kinds.
	out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensitivityTarget }, s, targetReq{Path: sp, Name: "hold", Target: "line", Line: "preneed"})
	if out["ok"] != true || out["href"] != "#/sensitivity/hold/product/preneed" {
		t.Fatalf("add a product: %v", out)
	}
	over := filepath.Join(filepath.Dir(sp), "sens", "preneed_hold.yaml")
	raw, _ := os.ReadFile(over)
	os.WriteFile(over, append(raw, []byte("mortality: {scalar: {times: 1.2}}\n")...), 0o644)
	p = sn3bPage{}
	sn3bGet(t, s, sp, "hold", &p)
	if p.Note != "Changes both liabilities and assets." || p.Kind != "Liability and asset" || p.Summary != "1 input on preneed, Strategy: none" {
		t.Errorf("both: %q %q %q", p.Note, p.Kind, p.Summary)
	}
	for _, r := range p.Pages {
		if r.ID == "product:preneed" && (r.Text != "Changes 1 input" || r.Href != "#/sensitivity/hold/product/preneed" || r.Add != nil) {
			t.Errorf("preneed's row: %+v", r)
		}
	}
	// The strategy back to Base, then a variant.
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s, sensStrategyReq{Path: sp, Name: "hold"}); out["ok"] != true {
		t.Fatal(out)
	}
	l, err := runner.LoadSensitivities(sp)
	if err != nil || l[4].Strategy != "" || l[4].LineOrder[0] != "preneed" {
		t.Errorf("Base: %+v %v", l[4], err)
	}
	out = sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s, sensStrategyReq{Path: sp, Name: "hold", Variant: true})
	if out["ok"] != true {
		t.Fatal(out)
	}
	l, _ = runner.LoadSensitivities(sp)
	if l[4].Strategy != "sens/strategy_hold.yaml" {
		t.Errorf("variant: %+v", l[4])
	}
	// Base again: the strategy key goes (the variant's file stays on disk).
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s, sensStrategyReq{Path: sp, Name: "hold"}); out["ok"] != true {
		t.Fatal(out)
	}
	l, err = runner.LoadSensitivities(sp)
	if err != nil || l[4].Strategy != "" {
		t.Errorf("Base after a variant: %+v %v", l[4], err)
	}
	// A strategy-only sensitivity back on Base still loads: it keeps an
	// every-product file holding nothing.
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: sp, Name: "only", Strategy: "none"}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s, sensStrategyReq{Path: sp, Name: "only"}); out["ok"] != true {
		t.Fatal(out)
	}
	if l, err := runner.LoadSensitivities(sp); err != nil || l[5].AllLines == "" || l[5].Strategy != "" {
		t.Errorf("only, on Base: %+v %v", l, err)
	}
}

// Rename (SN3b §1.5): the name in the file, its files with it when asked
// (the basis name too), a projection running it by name following; the
// run file's link to the file untouched.
func TestSensitivityRename(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "mort_up", Lines: []string{"preneed"}}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "other", AllLines: true}); out["ok"] != true {
		t.Fatal(out)
	}
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.SensitivitiesRun = []string{"mort_up"}
	runner.SaveRunFile(s.prefs.RunFile, rf)
	sp := filepath.Join(dir, "sensitivities.yaml")
	rename := func(req renameReq) map[string]any {
		return sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensitivityRename }, s, req)
	}
	if out := rename(renameReq{Path: sp, From: "mort_up", To: "other"}); out["ok"] != false {
		t.Errorf("a taken name: %v", out)
	}
	if out := rename(renameReq{Path: sp, From: "mort_up", To: "mort_down"}); out["ok"] != true {
		t.Fatal(out)
	}
	l, err := runner.LoadSensitivities(sp)
	if err != nil || l[0].Name != "mort_down" || filepath.Base(l[0].Lines["preneed"]) != "preneed_mort_up.yaml" {
		t.Fatalf("renamed, files kept: %+v %v", l, err)
	}
	// Back to mort_up, which its files are named after.
	if out := rename(renameReq{Path: sp, From: "mort_down", To: "mort_up", Files: true}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := rename(renameReq{Path: sp, From: "mort_up", To: "lapse", Files: true}); out["ok"] != true {
		t.Fatal(out)
	}
	l, _ = runner.LoadSensitivities(sp)
	text, _ := os.ReadFile(l[0].Lines["preneed"])
	if filepath.Base(l[0].Lines["preneed"]) != "preneed_lapse.yaml" || !strings.Contains(string(text), "basis_name: preneed lapse\n") {
		t.Errorf("files and basis name: %s\n%s", l[0].Lines["preneed"], text)
	}
	if _, err := os.Stat(filepath.Join(dir, "sens", "preneed_mort_up.yaml")); err == nil {
		t.Error("the old file is still there")
	}
	rf, _ = runner.LoadRunFile(s.prefs.RunFile)
	if strings.Join(rf.SensitivitiesRun, ",") != "lapse" || rf.Sensitivities != "sensitivities.yaml" {
		t.Errorf("run file: %+v", rf)
	}
}

// A new sensitivity whose file name a removed one left on disk is made,
// its file the next free name (SN3b §3.2: Create never refuses).
func TestNewSensitivityOverLeftFiles(t *testing.T) {
	s, dir := newModel(t)
	os.MkdirAll(filepath.Join(dir, "sens"), 0o755)
	left := filepath.Join(dir, "sens", "all_lapse.yaml")
	os.WriteFile(left, []byte("format_version: 2\nlapse: {scalar: 2}\n"), 0o644)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "lapse", AllLines: true}); out["ok"] != true {
		t.Fatal(out)
	}
	l, err := runner.LoadSensitivities(filepath.Join(dir, "sensitivities.yaml"))
	if err != nil || filepath.Base(l[0].AllLines) != "all_lapse_2.yaml" {
		t.Fatalf("%+v %v", l, err)
	}
	if raw, _ := os.ReadFile(left); !strings.Contains(string(raw), "scalar: 2") {
		t.Error("the file left on disk was written over")
	}
}

// No effect sentence names a key (SN3b QA): a block a product does not
// take, or a key with no label, reads by its page's words, for every
// product type and every block and key the file can set.
func TestEffectSentencesNoKey(t *testing.T) {
	keys := map[string]bool{}
	for _, f := range assumptionFields {
		keys[f.Key] = true
		for k := f.Key; strings.Contains(k, "."); {
			k = k[:strings.LastIndex(k, ".")]
			keys[k] = true
		}
	}
	keyLike := regexp.MustCompile(`[a-z0-9]+(?:[._][a-z0-9]+)+`)
	for _, product := range projection.ProductTypes {
		for k := range keys {
			e := runner.AllLinesEffect{Line: "myline", Product: product, NotApplied: []string{k},
				Replaced: []runner.ReplacedValue{{Key: k, Was: "1", Sets: "2"}, {Key: k, Was: "1", Op: "× 1.1", Result: "1.1"}, {Key: k, Was: "its default", Op: "× 1.1", Result: "1.1"}}}
			for _, text := range effectSentences(e).Text {
				if strings.HasSuffix(text, "does not take "+k) || strings.Contains(text, " "+k+" ") || strings.Contains(text, " "+k+":") || strings.Contains(text, " "+product+")") {
					t.Errorf("%s, %s: %q names a key", product, k, text)
				}
				for _, m := range keyLike.FindAllString(text, -1) {
					if keys[m] {
						t.Errorf("%s, %s: %q names %s", product, k, text, m)
					}
				}
			}
		}
	}
	if got := effectSentences(runner.AllLinesEffect{Line: "spia", Product: "spia", NotApplied: []string{"lapse"}}).Text[0]; got != "spia (Payout annuity (SPIA / DIA)) does not take Lapse inputs" {
		t.Errorf("lapse on spia: %q", got)
	}
}

// A sensitivities file that does not read is said, not read as no
// sensitivities; a file a sensitivity names that cannot be found is said on
// its row, its page's row and the page's one note (SN3b QA).
func TestSensitivityFileProblems(t *testing.T) {
	s, sp, _ := sn1bChangesModel(t)
	dir := filepath.Dir(sp)
	raw, _ := os.ReadFile(sp)
	// A product's file named but gone.
	os.WriteFile(sp, []byte(strings.Replace(string(raw), "  - name: hold\n", "  - name: gone\n    lines:\n      preneed: sens/preneed_gone.yaml\n  - name: hold\n", 1)), 0o644)
	var list struct {
		Sensitivities []sensListRow `json:"sensitivities"`
		FileError     string        `json:"file_error"`
	}
	sn3bGet(t, s, sp, "", &list)
	found := false
	for _, r := range list.Sensitivities {
		if r.Name == "gone" {
			found = true
			if !r.Missing || r.Summary != "File can't be found: preneed_gone.yaml" {
				t.Errorf("gone's row: %+v", r)
			}
		}
	}
	if !found {
		t.Fatalf("no row for gone: %+v", list)
	}
	var p struct {
		sn3bPage
		Stop string `json:"stop"`
	}
	sn3bGet(t, s, sp, "gone", &p)
	if !strings.HasPrefix(p.Stop, "File can't be found: preneed_gone.yaml. The run stops on it") {
		t.Errorf("stop: %q", p.Stop)
	}
	for _, r := range p.Pages {
		if r.ID == "product:preneed" && (!r.Missing || r.Text != "File can't be found: preneed_gone.yaml" || r.Href != "") {
			t.Errorf("preneed's row: %+v", r)
		}
	}
	// The file does not read.
	os.WriteFile(sp, append(raw, []byte("bogus_key: 1\n")...), 0o644)
	list.Sensitivities, list.FileError = nil, ""
	sn3bGet(t, s, sp, "", &list)
	if list.FileError == "" || len(list.Sensitivities) != 0 {
		t.Errorf("unread list: %+v", list)
	}
	var one struct {
		FileError string `json:"file_error"`
	}
	sn3bGet(t, s, sp, "hold", &one)
	if one.FileError == "" || strings.Contains(one.FileError, "no sensitivity") {
		t.Errorf("unread page: %+v", one)
	}
	_ = dir
}

// The projection's own strategy is the base's (SN3b QA 2): created or
// picked, it writes no strategy key.
func TestSensitivityOwnStrategy(t *testing.T) {
	s, sp, _ := sn1bChangesModel(t)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Path: sp, Name: "same", Strategy: "starter_fixed"}); out["ok"] != true {
		t.Fatal(out)
	}
	find := func(name string) runner.Sensitivity {
		l, err := runner.LoadSensitivities(sp)
		if err != nil {
			t.Fatal(err)
		}
		for _, x := range l {
			if x.Name == name {
				return x
			}
		}
		t.Fatalf("no %s", name)
		return runner.Sensitivity{}
	}
	if x := find("same"); x.Strategy != "" {
		t.Errorf("created with the projection's own: %+v", x)
	}
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s, sensStrategyReq{Path: sp, Name: "hold", Strategy: "starter_fixed"}); out["ok"] != true {
		t.Fatal(out)
	}
	if x := find("hold"); x.Strategy != "" {
		t.Errorf("picked the projection's own: %+v", x)
	}
	if raw, _ := os.ReadFile(sp); strings.Contains(string(raw), "strategy: starter_fixed") {
		t.Errorf("a strategy key for the projection's own:\n%s", raw)
	}
}

// A file another sensitivity names is never taken from it (SN3b QA 2):
// Rename with its files leaves a shared file where it is (both keep
// naming it); a new variant does not reuse a strategy file another
// sensitivity names, but takes the next free name.
func TestSensitivitySharedFiles(t *testing.T) {
	s, dir := newModel(t)
	td, _ := filepath.Abs("../../testdata")
	raw, _ := os.ReadFile(filepath.Join(td, "liability_assumptions.yaml"))
	os.WriteFile(filepath.Join(dir, "liability_assumptions.yaml"), bytes.ReplaceAll(raw, []byte("../tables/"), []byte(filepath.Join(td, "../tables")+"/")), 0o644)
	if out := call(t, s, "POST", "/api/sensitivities/create", createSensReq{Name: "lapse_up", Lines: []string{"preneed"}}); out["ok"] != true {
		t.Fatal(out)
	}
	sp := filepath.Join(dir, "sensitivities.yaml")
	text, _ := os.ReadFile(sp)
	os.WriteFile(sp, append(text, []byte("  - name: other\n    lines:\n      preneed: sens/preneed_lapse_up.yaml\n")...), 0o644)
	shared := filepath.Join(dir, "sens", "preneed_lapse_up.yaml")
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensitivityRename }, s, renameReq{Path: sp, From: "lapse_up", To: "lapse_more", Files: true}); out["ok"] != true {
		t.Fatal(out)
	}
	if _, err := os.Stat(shared); err != nil {
		t.Fatalf("the shared file went: %v", err)
	}
	l, err := runner.LoadSensitivities(sp)
	if err != nil || l[0].Name != "lapse_more" || l[0].Lines["preneed"] != shared || l[1].Lines["preneed"] != shared {
		t.Fatalf("after rename: %+v %v", l, err)
	}

	// A variant's file another sensitivity names.
	s2, sp2, _ := sn1bChangesModel(t)
	post := func(r sensStrategyReq) map[string]any {
		return sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensStrategy }, s2, r)
	}
	if out := post(sensStrategyReq{Path: sp2, Name: "hold", Variant: true}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := sn3bPost(t, func(s *Server) func(*http.Request) (any, error) { return s.sensitivityRename }, s2, renameReq{Path: sp2, From: "hold", To: "hold2"}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := call(t, s2, "POST", "/api/sensitivities/create", createSensReq{Path: sp2, Name: "hold", Strategy: "none"}); out["ok"] != true {
		t.Fatal(out)
	}
	if out := post(sensStrategyReq{Path: sp2, Name: "hold", Variant: true}); out["ok"] != true {
		t.Fatal(out)
	}
	l, err = runner.LoadSensitivities(sp2)
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for _, x := range l {
		files[x.Name] = x.StrategyFile
	}
	if files["hold2"] == "" || files["hold"] == "" || files["hold"] == files["hold2"] || filepath.Base(files["hold"]) != "strategy_hold_2.yaml" {
		t.Errorf("variants: %v", files)
	}
}
