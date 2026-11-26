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
)

const dealFile = "deal: Closed block 2026\ntreaties:\n  - name: fw\n    form: modco\n    quota_share: 0.8\n    modco_rate: 0.04\n    allowance_pct_of_premium_by_policy_year: [0.02]\n"

// dealModel is keepModel's two lines naming deal.yaml (spda_a in a list
// with own.yaml and an override), with the files written, and a deal in
// the deals folder no line names.
func dealModel(t *testing.T) (*Server, string) {
	t.Helper()
	s, p := keepModel(t, listLines)
	dir := filepath.Dir(p)
	for name, text := range map[string]string{"deal.yaml": dealFile, "own.yaml": "treaties: []\n",
		"deals/spare.yaml": strings.Replace(dealFile, "Closed block 2026", "Spare", 1)} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, name)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return s, p
}

func getDeals(t *testing.T, s *Server) dealsResp {
	t.Helper()
	rec := httptest.NewRecorder()
	handle(s.getDeals)(rec, httptest.NewRequest("GET", "/api/deals", nil))
	var out dealsResp
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	return out
}

// The deals are the files with deal: the lines name, with the lines and
// their views, then those in deals/ no line names; a file without deal:
// is not one.
func TestDealsList(t *testing.T) {
	s, p := dealModel(t)
	dir := filepath.Dir(p)
	got := getDeals(t, s)
	if len(got.Deals) != 2 {
		t.Fatalf("deals %+v", got.Deals)
	}
	d := got.Deals[0]
	if d.Name != "Closed block 2026" || d.Path != filepath.Join(dir, "deal.yaml") || d.Rel != "deal.yaml" || len(d.Treaties) != 1 {
		t.Errorf("the first deal %+v", d)
	}
	if len(d.Products) != 2 || d.Products[0] != (dealProduct{"spda_a", "fda", "annuity"}) || d.Products[1].Line != "b" {
		t.Errorf("its products %+v", d.Products)
	}
	if spare := got.Deals[1]; spare.Name != "Spare" || spare.Rel != "deals/spare.yaml" || len(spare.Products) != 0 {
		t.Errorf("the spare deal %+v", spare)
	}
	if viewOf("whole_life") != "life" || viewOf("fda") != "annuity" {
		t.Errorf("views: whole_life %s, fda %s", viewOf("whole_life"), viewOf("fda"))
	}
}

// Delete deal takes its links off every line (a list keeps its other
// files, a one-file key is dropped) and deletes the file; the lines'
// other files stay.
func TestDeleteDeal(t *testing.T) {
	s, p := dealModel(t)
	dir := filepath.Dir(p)
	body, _ := json.Marshal(dealReq{Action: "delete", Path: filepath.Join(dir, "deal.yaml")})
	rec := httptest.NewRecorder()
	handle(s.postDeals)(rec, httptest.NewRequest("POST", "/api/deals", bytes.NewReader(body)))
	if rec.Code != 200 {
		t.Fatalf("%d: %s", rec.Code, rec.Body)
	}
	if _, err := os.Stat(filepath.Join(dir, "deal.yaml")); !os.IsNotExist(err) {
		t.Error("the deal's file is still there")
	}
	raw, _ := os.ReadFile(p)
	if strings.Contains(string(raw), "deal.yaml") || !strings.Contains(string(raw), "    reinsurance:\n      - file: own.yaml\n        allowance_overrides:\n          fw: [0.05]\n") {
		t.Errorf("the projection:\n%s", raw)
	}
	lines, err := projectionLines(p)
	if err != nil || !slices.Equal(treatyPaths(lines[0].Reinsurance), []string{"own.yaml"}) || lines[1].Reinsurance != nil {
		t.Errorf("lines %+v %v", lines, err)
	}
	// A file that is not a deal is refused.
	body, _ = json.Marshal(dealReq{Action: "delete", Path: filepath.Join(dir, "own.yaml")})
	rec = httptest.NewRecorder()
	handle(s.postDeals)(rec, httptest.NewRequest("POST", "/api/deals", bytes.NewReader(body)))
	if rec.Code == 200 {
		t.Error("own.yaml, not a deal, was deleted")
	}
}

// Deals is in the magnifier's index once the model has a deal.
func TestDealsInIndex(t *testing.T) {
	in := func(s *Server) bool {
		return slices.ContainsFunc(s.buildSearchIndex(), func(e searchEntry) bool { return e.Item == "liabilities/deals" && e.Kind == "item" })
	}
	s, _ := keepModel(t, "")
	if in(s) {
		t.Error("Deals is in the index of a model with no deal")
	}
	if s, _ := dealModel(t); !in(s) {
		t.Error("Deals is not in the index of a model with a deal")
	}
}

// The CSV preview's column and value keep the header and that deal's
// rows.
func TestCSVPreviewFilter(t *testing.T) {
	p := filepath.Join(t.TempDir(), "reinsurance_deals.csv")
	os.WriteFile(p, []byte("deal,treaty,month\nA,fw,1\nB,co,1\nA,fw,2\n"), 0o644)
	rec := httptest.NewRecorder()
	handle((&Server{}).csvPreview)(rec, httptest.NewRequest("GET", "/api/csv?path="+p+"&column=deal&value=A", nil))
	var out struct{ Rows [][]string }
	json.Unmarshal(rec.Body.Bytes(), &out)
	if len(out.Rows) != 3 || out.Rows[1][0] != "A" || out.Rows[2][2] != "2" {
		t.Errorf("rows %v (%s)", out.Rows, rec.Body)
	}
	rec = httptest.NewRecorder()
	handle((&Server{}).csvPreview)(rec, httptest.NewRequest("GET", "/api/csv?path="+p+"&column=nope&value=A", nil))
	if rec.Code == 200 {
		t.Error("a column the file lacks is not an error")
	}
}
