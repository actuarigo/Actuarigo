package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// keepModel is a model of one FDA line on the keep_records fixture
// (testdata/inforce/keep_records.csv, its status column an attribute).
func keepModel(t *testing.T, extra string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	for _, f := range []string{"keep_records.csv", "keep_records.yaml"} {
		raw, err := os.ReadFile("../../testdata/inforce/" + f)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	proj := "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: spda_a\n    product: fda\n    inforce: keep_records.csv\n    inforce_layout: keep_records.yaml\n    assumptions: x.yaml\n" + extra
	p := filepath.Join(dir, "projection.yaml")
	if err := os.WriteFile(p, []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, p
}

func postKeepPreview(t *testing.T, s *Server, req keepPreviewReq) keepPreviewResp {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.keepPreview)(rec, httptest.NewRequest("POST", "/api/inforce/keep-preview", bytes.NewReader(body)))
	var out keepPreviewResp
	if rec.Code != 200 {
		t.Fatalf("%d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The preview counts the rows as the load report does: by rule, kept and
// undecided, and the numeric fields' totals, file vs. kept; a bad rule is
// its error.
func TestKeepPreview(t *testing.T) {
	s, _ := keepModel(t, "")
	out := postKeepPreview(t, s, keepPreviewReq{Line: "spda_a", KeepRecords: []map[string]any{
		{"field": "status", "in": []any{"ACT"}, "left_out": []any{"SUR", "DTH"}},
		{"field": "account_value", "above": 0},
	}})
	if out.Error != "" || out.Read != 7 || !slices.Equal(out.LeftOut, []int{2, 1}) || out.Kept != 2 || out.Undecided != 2 || out.Truncated {
		t.Fatalf("%+v", out)
	}
	if !slices.Equal(out.Rules, []string{"status in ACT", "account_value above 0"}) {
		t.Errorf("rules %v", out.Rules)
	}
	i := slices.IndexFunc(out.Totals, func(k keepTotal) bool { return k.Field == "account_value" })
	if i < 0 || out.Totals[i].Label == "" || out.Totals[i].File != 1100+520+210+310+2150 || out.Totals[i].Kept != 1100+2150 {
		t.Errorf("totals %+v", out.Totals)
	}
	for rules, want := range map[string]string{
		`[{"field": "channel", "in": ["x"]}]`:           "field channel is not in layout",
		`[{"field": "status", "equals": "x"}]`:          "equals",
		`[{"field": "status", "above": 0, "below": 1}]`: "give one test",
	} {
		var kr []map[string]any
		json.Unmarshal([]byte(rules), &kr)
		if out := postKeepPreview(t, s, keepPreviewReq{Line: "spda_a", KeepRecords: kr}); !strings.Contains(out.Error, want) {
			t.Errorf("%s: error %q, want %q", rules, out.Error, want)
		}
	}
}

// The projection document saves a line's keep_records as the page builds
// them, and opens them again: the file loads with the rules.
func TestKeepRecordsSaveThroughProjectionDoc(t *testing.T) {
	s, p := keepModel(t, "")
	d := apiGetDoc(t, s, docProjection, p, "")
	lines := d.Values["lines_of_business"].([]any)
	lines[0].(map[string]any)["keep_records"] = []any{
		map[string]any{"field": "status", "in": []any{"ACT"}, "left_out": []any{"PND", "SUR", "DTH", ""}},
		map[string]any{"field": "account_value", "above": 0},
	}
	if out := apiSaveDoc(t, s, docReq{Kind: docProjection, Path: p, Values: d.Values}); out["saved"] != true {
		t.Fatalf("not saved: %v", out["errors"])
	}
	raw, _ := os.ReadFile(p)
	for _, want := range []string{"keep_records:", "field: status", "account_value", "above: 0"} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("file has no %q:\n%s", want, raw)
		}
	}
	lines2, err := projectionLines(p)
	if err != nil || len(lines2[0].KeepRecords) != 2 {
		t.Fatalf("lines %+v, %v", lines2, err)
	}
	b, _ := json.Marshal(lines2[0].KeepRecords)
	rules, err := projection.ParseKeepRecords(b)
	if err != nil || projection.KeepRulesText(rules) != "status in ACT; account_value above 0" || !slices.Equal(rules[0].LeftOut, []string{"PND", "SUR", "DTH", ""}) {
		t.Fatalf("rules %+v, %v\n%s", rules, err, raw)
	}
	again := apiGetDoc(t, s, docProjection, p, "")
	if kr := again.Values["lines_of_business"].([]any)[0].(map[string]any)["keep_records"]; kr == nil {
		t.Fatalf("reopened without keep_records: %+v", again.Values)
	}
}
