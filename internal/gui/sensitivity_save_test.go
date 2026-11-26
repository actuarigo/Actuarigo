package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// SN1a §1 (SN1a_what_a_sensitivity_writes, P6):
// nothing is written until something is typed.

// sensOver writes an override of testdata's liability_assumptions.yaml in
// a copy of testdata, with body as its own keys, and returns its path.
func sensOver(t *testing.T, td, body string) string {
	t.Helper()
	p := filepath.Join(td, "sens", "sn1a_over.yaml")
	text := "format_version: 2\n\nextends: ../liability_assumptions.yaml\nbasis_name: \"preneed sn1a\"\n" + body
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// sensServer is a server whose run's sensitivities file (in td, beside a
// run file of its own) names each of overrides as a preneed line's.
func sensServer(t *testing.T, td string, overrides ...string) *Server {
	t.Helper()
	body := "format_version: 2\n\nsensitivities:\n"
	for i, p := range overrides {
		body += fmt.Sprintf("  - name: sn1a_%d\n    lines:\n      preneed: %s\n", i, p)
	}
	os.WriteFile(filepath.Join(td, "sn1a_sensitivities.yaml"), []byte(body), 0o644)
	run := filepath.Join(td, "sn1a_run.yaml")
	os.WriteFile(run, []byte("projection: projection.yaml\nsensitivities: sn1a_sensitivities.yaml\n"), 0o644)
	return &Server{prefs: prefs{RunFile: run}}
}

// ownOf is the file's own keys after a save.
func ownOf(t *testing.T, p string) map[string]any {
	t.Helper()
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	own, err := ownMap(raw)
	if err != nil {
		t.Fatal(err)
	}
	return own
}

func TestSensitivitySaveLeavesOutTheBase(t *testing.T) {
	td := copyTree(t)
	p := sensOver(t, td, "mortality:\n  scalar: 1.10\n")
	s := sensServer(t, td, p)
	d := apiGetDoc(t, s, docLiability, p, "preneed")
	// Value picked on Discount rate, nothing typed: the base's value.
	req := reqFrom(d, "preneed")
	req.Overrides = append(req.Overrides, "discount_rate", "lapse.scalar", "lapse.additive")
	req.Operators = map[string]fieldOp{"lapse.scalar": {Op: "times", Operand: 1}, "lapse.additive": {Op: "plus", Operand: 0}}
	out := apiSaveDoc(t, s, req)
	if out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	own := ownOf(t, p)
	for _, k := range []string{"discount_rate", "lapse"} {
		if _, ok := own[k]; ok {
			t.Errorf("%s written: %v", k, own[k])
		}
	}
	if m, _ := own["mortality"].(map[string]any); m == nil || m["scalar"] == nil {
		t.Errorf("the file's own mortality scale lost: %v", own)
	}
	var labels []string
	for _, x := range out["dropped"].([]any) {
		m := x.(map[string]any)
		labels = append(labels, m["label"].(string))
		if strings.Contains(m["label"].(string), ".") {
			t.Errorf("dropped label is a key: %v", m)
		}
	}
	sort.Strings(labels)
	if len(labels) != 3 {
		t.Errorf("dropped %v, want discount rate, lapse scale and addition", labels)
	}

	// A typed value equal to the base's writes no key; a value the base
	// does not have does.
	d = apiGetDoc(t, s, docLiability, p, "preneed")
	req = reqFrom(d, "preneed")
	req.Values["discount_rate"] = 0.05
	req.Values["expenses.per_policy_annual"] = []any{map[string]any{"when": map[string]any{}, "value": 12.5}}
	req.Overrides = append(req.Overrides, "discount_rate", "expenses.per_policy_annual")
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	own = ownOf(t, p)
	if _, ok := own["discount_rate"]; ok {
		t.Errorf("discount_rate equal to the base's written")
	}
	// A product's own file over a base (not a sensitivity's) is saved as
	// before: its key equal to the base's kept.
	plain := &Server{}
	d = apiGetDoc(t, plain, docLiability, p, "preneed")
	req = reqFrom(d, "preneed")
	req.Overrides = append(req.Overrides, "discount_rate")
	if out := apiSaveDoc(t, plain, req); out["saved"] != true || out["dropped"] != nil {
		t.Fatalf("saved %v, dropped %v", out["saved"], out["dropped"])
	}
	if _, ok := ownOf(t, p)["discount_rate"]; !ok {
		t.Errorf("a product's own file lost a key equal to its base's")
	}
	d = apiGetDoc(t, s, docLiability, p, "preneed")
	req = reqFrom(d, "preneed")
	req.Values["mortality.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.2}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if _, ok := ownOf(t, p)["discount_rate"]; ok {
		t.Errorf("a save that changes something kept a key equal to the base's")
	}
	if e, _ := own["expenses"].(map[string]any); e == nil || e["per_policy_annual"] == nil {
		t.Errorf("a typed value not written: %v", own)
	}

	// Default: blanked on purpose, written as none, never dropped.
	d = apiGetDoc(t, s, docLiability, p, "preneed")
	req = reqFrom(d, "preneed")
	req.Blanked = []string{"discount_rate"}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "\ndiscount_rate: ~\n") {
		t.Errorf("Default not written as none:\n%s", raw)
	}
}

func TestSensitivitySaveNewOverride(t *testing.T) {
	td := copyTree(t)
	p := filepath.Join(td, "sens", "sn1a_new.yaml")
	s := sensServer(t, td, p)
	base := filepath.Join(td, "liability_assumptions.yaml")
	d := apiGetDoc(t, s, docLiability, base, "preneed")
	// Set clicked on Discount rate and the lapse scale, nothing typed.
	req := docReq{Kind: docLiability, Path: p, Product: "preneed", Values: d.Values, Extends: base,
		Overrides: []string{"basis_name", "discount_rate", "lapse.scalar"}, Operators: map[string]fieldOp{"lapse.scalar": {Op: "times", Operand: 1}}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	own := ownOf(t, p)
	for _, k := range []string{"discount_rate", "lapse"} {
		if _, ok := own[k]; ok {
			t.Errorf("%s written on a new file: %v", k, own[k])
		}
	}
}

func TestSensitivitySaveEveryProduct(t *testing.T) {
	td := copyTree(t)
	s := &Server{}
	p := filepath.Join(td, "sens", "sn1a_all.yaml")
	if err := os.WriteFile(p, []byte("format_version: 2\n\nmortality:\n  scalar: {times: 1.1}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	d := apiGetAllLines(t, s, p)
	// Value picked on a field and nothing typed: the page sends nothing
	// for it (SN2a); an identity operator is not written; Default writes
	// none.
	req := docReq{Kind: docLiability, Path: p, AllLines: true, Values: d.Values, Overrides: append(d.Overrides, "lapse.scalar"),
		Operators: map[string]fieldOp{"mortality.scalar": {Op: "times", Operand: 1.1}, "lapse.scalar": {Op: "times", Operand: 1}}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if own := ownOf(t, p); own["lapse"] != nil {
		t.Errorf("{times: 1} written: %v", own)
	}
	req.Blanked = []string{"discount_rate"}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	raw, _ := os.ReadFile(p)
	if !strings.Contains(string(raw), "\ndiscount_rate: ~\n") || !strings.Contains(string(raw), "scalar: {times: 1.1}") {
		t.Errorf("every product's file:\n%s", raw)
	}
}

func apiGetAllLines(t *testing.T, s *Server, path string) docResp {
	t.Helper()
	rec := httptest.NewRecorder()
	q := url.Values{"kind": {"liability"}, "path": {path}, "all_lines": {"1"}}
	handle(s.getDoc)(rec, httptest.NewRequest("GET", "/api/doc?"+q.Encode(), nil))
	var out docResp
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("GET %s: %s", path, rec.Body.String())
	}
	return out
}

// TestSensitivityFixturesUntouchedSave: every sensitivity file under
// testdata/ and examples/ (each line's override and each every-product
// file a sensitivities file names), opened and saved with no edit as its
// page does, is the same bytes.
func TestSensitivityFixturesUntouchedSave(t *testing.T) {
	dir := t.TempDir()
	for _, d := range []string{"testdata", "examples", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	// Each file is saved by a server whose run names its sensitivities
	// file, as the page's is.
	servers := map[string]*Server{}
	serverFor := func(sens string) *Server {
		run := filepath.Join(t.TempDir(), "run.yaml")
		os.WriteFile(run, []byte("projection: projection.yaml\nsensitivities: "+sens+"\n"), 0o644)
		return &Server{prefs: prefs{RunFile: run}}
	}
	overrides, allLines := map[string]bool{}, map[string]bool{}
	for _, top := range []string{"testdata", "examples"} {
		filepath.WalkDir(filepath.Join(dir, top), func(p string, e fs.DirEntry, err error) error {
			if err != nil || e.IsDir() || filepath.Ext(p) != ".yaml" {
				return err
			}
			if k, _ := upgrade.KindOfFile(p); k != upgrade.KindSensitivities {
				return nil
			}
			sens, err := runner.LoadSensitivities(p)
			if err != nil {
				return nil
			}
			for _, x := range sens {
				if x.AllLines != "" && servers[x.AllLines] == nil {
					servers[x.AllLines] = serverFor(p)
				}
				for _, f := range x.Lines {
					if servers[f] == nil {
						servers[f] = serverFor(p)
					}
					overrides[f] = true
				}
				if x.AllLines != "" {
					allLines[x.AllLines] = true
				}
			}
			return nil
		})
	}
	if len(overrides) < 10 || len(allLines) < 2 {
		t.Fatalf("too few sensitivity files: %d overrides, %d every-product files", len(overrides), len(allLines))
	}
	saved := 0
	check := func(p string, req docReq) {
		before, _ := os.ReadFile(p)
		out := apiSaveDoc(t, servers[p], req)
		if out["saved"] != true {
			t.Logf("%s: not saved (as at the base: %v)", rel(dir, p), out["errors"])
			return
		}
		saved++
		after, _ := os.ReadFile(p)
		if v, _ := yamlx.Version(before); v < yamlx.FormatVersion {
			before, _, _ = upgrade.Text(before, string(docLiability))
		}
		if !bytes.Equal(before, after) {
			t.Errorf("%s: open and save changed the file: %s", rel(dir, p), firstDiff(before, after))
		}
	}
	for p := range overrides {
		if _, err := os.Stat(p); err != nil {
			t.Logf("%s: no such file (a fixture's missing-file case)", rel(dir, p))
			continue
		}
		d, ok := tb4GetDoc(servers[p], docLiability, p)
		if !ok {
			t.Logf("%s: does not open (as at the base): %s", rel(dir, p), d.Path)
			continue
		}
		req := reqFrom(d, "")
		req.Operators = d.Operators
		check(p, req)
	}
	for p := range allLines {
		if _, err := os.Stat(p); err != nil {
			continue
		}
		d := apiGetAllLines(t, servers[p], p)
		check(p, docReq{Kind: docLiability, Path: p, AllLines: true, Values: d.Values, Overrides: d.Overrides, Operators: d.Operators})
	}
	t.Logf("%d of %d overrides and %d every-product files saved untouched", saved, len(overrides), len(allLines))
	if saved < len(overrides)/2 {
		t.Errorf("too few files saved: %d", saved)
	}
}

// SN2a QA: a key the file already blanks (key: ~) is sent as blanked on
// every save; a save that changes nothing else writes the same bytes, on
// an every-product file and on a product's override.
func TestSensitivityUntouchedSaveKeepsBlanked(t *testing.T) {
	td := copyTree(t)
	all := filepath.Join(td, "sens", "sn2a_all_blank.yaml")
	os.WriteFile(all, []byte("format_version: 2\nlapse:\n  scalar: {times: 1.1}\n  additive: ~\n"), 0o644)
	before, _ := os.ReadFile(all)
	s := &Server{}
	d := apiGetAllLines(t, s, all)
	req := docReq{Kind: docLiability, Path: all, AllLines: true, Values: d.Values, Overrides: d.Overrides, Operators: d.Operators, Blanked: []string{"lapse.additive"}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if after, _ := os.ReadFile(all); !bytes.Equal(before, after) {
		t.Errorf("an untouched every-product save with a blanked key changed the file:\n%s", after)
	}
	// An edit elsewhere keeps the blank.
	req.Operators = map[string]fieldOp{"lapse.scalar": {Op: "times", Operand: 1.2}}
	if out := apiSaveDoc(t, s, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if after, _ := os.ReadFile(all); !strings.Contains(string(after), "additive: ~") || !strings.Contains(string(after), "{times: 1.2}") {
		t.Errorf("an edit lost the blank:\n%s", after)
	}

	p := sensOver(t, td, "lapse:\n  additive: ~\n")
	one := sensServer(t, td, p)
	before, _ = os.ReadFile(p)
	d = apiGetDoc(t, one, docLiability, p, "preneed")
	req = reqFrom(d, "preneed")
	req.Operators = d.Operators
	req.Blanked = []string{"lapse.additive"}
	if out := apiSaveDoc(t, one, req); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
		t.Errorf("an untouched override save with a blanked key changed the file: %s", firstDiff(before, after))
	}
}
