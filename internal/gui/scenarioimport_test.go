package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// importCSV is a fixture of testdata/scenarios/import, absolute.
func importCSV(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("../../testdata/scenarios/import", name))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func columnsOf(cs []scenarioColumn) (cols, labels []string) {
	for _, c := range cs {
		cols = append(cols, c.Column)
		labels = append(labels, c.Tenor+c.Index)
	}
	return cols, labels
}

// The sniff proposes a scenario CSV's description from its header: the
// scenario and month columns, the tenors (canonical labels, in order of
// term), percents, an index's name by the loader's rule; a file with no
// header or with the tenor in a column is refused in plain words.
func TestScenarioSniff(t *testing.T) {
	s, _ := scenarioSetsModel(t)
	starter, _ := filepath.Abs("../../testdata/examples_legacy/alm/assets/interest_scenarios.csv")

	// (a) the starter, (b) the user's shape.
	for _, c := range []struct {
		csv     string
		summary scenarioSummary
	}{
		{starter, scenarioSummary{Scenarios: 1, FirstMonth: 0, LastMonth: 60, Labels: []string{"3m", "1y", "5y", "10y", "30y"}}},
		{importCSV(t, "user_rates.csv"), scenarioSummary{Scenarios: 3, FirstMonth: 0, LastMonth: 12, Labels: []string{"3m", "1y", "5y", "10y", "30y"}}},
	} {
		r := s.scenarioSniff(scenarioSniffReq{Path: c.csv, Kind: "interest"})
		if r.Error != "" || r.Problem != "" {
			t.Fatalf("%s: %s %s", c.csv, r.Error, r.Problem)
		}
		cols, labels := columnsOf(r.Columns)
		if r.Scenario != "scenario" || r.Time != "time" || r.Percent || r.Name != "interest_scenarios" && r.Name != "user_rates" ||
			!reflect.DeepEqual(labels, []string{"3m", "1y", "5y", "10y", "30y"}) || !reflect.DeepEqual(cols, labels) || len(r.NotRead) != 0 {
			t.Errorf("%s: %+v", filepath.Base(c.csv), r)
		}
		if r.Summary == nil || !reflect.DeepEqual(*r.Summary, c.summary) {
			t.Errorf("%s: summary %+v", filepath.Base(c.csv), r.Summary)
		}
		if !r.Detected["scenario"] || !r.Detected["time"] || !r.Detected["columns"] {
			t.Errorf("%s: detected %v", filepath.Base(c.csv), r.Detected)
		}
	}

	// (c) Scenario, Month, 10YR, 3 Month: tenors 3m then 10y; Notes not read.
	r := s.scenarioSniff(scenarioSniffReq{Path: importCSV(t, "named_tenors.csv"), Kind: "interest"})
	cols, labels := columnsOf(r.Columns)
	if r.Scenario != "Scenario" || r.Time != "Month" || !reflect.DeepEqual(cols, []string{"3 Month", "10YR"}) || !reflect.DeepEqual(labels, []string{"3m", "10y"}) ||
		!reflect.DeepEqual(r.NotRead, []string{"Notes"}) || r.Summary == nil || r.Summary.Scenarios != 2 {
		t.Errorf("named tenors: %+v %+v", r, r.Summary)
	}

	// (d) percents, semicolons.
	r = s.scenarioSniff(scenarioSniffReq{Path: importCSV(t, "percent_rates.csv"), Kind: "interest"})
	if !r.Percent || r.Delimiter != ";" || !strings.Contains(r.Note, "percents (4.0 = 4%)") || r.Summary == nil {
		t.Errorf("percents: %+v", r)
	}
	raw, _ := renderDescription(&r.scenarioDescription, s.describePath(&r.scenarioDescription))
	if !strings.Contains(string(raw), "scale: 0.01") || !strings.Contains(string(raw), `delimiter: ";"`) {
		t.Errorf("percents' description:\n%s", raw)
	}

	// (e) an index headed S&P 500.
	r = s.scenarioSniff(scenarioSniffReq{Path: importCSV(t, "index_levels.csv"), Kind: "index"})
	if len(r.Columns) != 1 || r.Columns[0].Index != "S_P_500" || r.Columns[0].Column != "S&P 500" || r.Time != "month" || r.Summary == nil || r.Summary.Scenarios != 2 {
		t.Errorf("index: %+v %+v", r, r.Summary)
	}

	// (f) no header; a long file.
	if r = s.scenarioSniff(scenarioSniffReq{Path: importCSV(t, "no_header.csv"), Kind: "interest"}); r.Error != "This file has no header row. Add one naming the scenario, month and tenor columns." {
		t.Errorf("no header: %q", r.Error)
	}
	if r = s.scenarioSniff(scenarioSniffReq{Path: importCSV(t, "long_rates.csv"), Kind: "interest"}); !strings.HasPrefix(r.Error, "One column per tenor is needed") {
		t.Errorf("long file: %q", r.Error)
	}

	// A description's kind, without reopening it.
	if r = s.scenarioSniff(scenarioSniffReq{Path: "../../testdata/index_scenarios.yaml", Kind: "interest"}); r.LayoutKind != "index" {
		t.Errorf("an index layout's kind: %+v", r)
	}
}

func TestCanonicalTenor(t *testing.T) {
	for in, want := range map[string]string{
		"3m": "3m", "1y": "1y", "10y": "10y", "1Y": "1y", "10yr": "10y", "10 yr": "10y", "10 year": "10y", "10 years": "10y",
		"6 month": "6m", "6 months": "6m", "y10": "10y", "m3": "3m", "10YR": "10y", "3 Month": "3m", "0y": "", "scenario": "", "10": "", "10_y": "10y",
	} {
		if got := canonicalTenor(in); got != want {
			t.Errorf("canonicalTenor(%q) = %q, want %q", in, got, want)
		}
	}
}

// Save writes the description to the model's scenarios/ folder, pointing
// at the CSV where it is; it loads, and its rates are the CSV's. A second
// pick of the CSV finds it; the description reopens on the sheet; a
// description that does not load is not written.
func TestScenarioSaveRoundTrip(t *testing.T) {
	s, model := scenarioSetsModel(t)
	csv := importCSV(t, "user_rates.csv")
	r := s.scenarioSniff(scenarioSniffReq{Path: csv, Kind: "interest"})
	d := r.scenarioDescription
	d.Name = "5b test"
	resp := s.saveDescription(t, d)
	want := filepath.Join(model, "scenarios", "5b_test.yaml")
	if resp.Error != "" || resp.Path != want || resp.Summary == nil || resp.Summary.Scenarios != 3 {
		t.Fatalf("save: %+v", resp)
	}
	raw, _ := os.ReadFile(want)
	if !strings.HasPrefix(string(raw), describedMark+"user_rates.csv.") || strings.Contains(string(raw), "rates:") {
		t.Errorf("the description:\n%s", raw)
	}
	rates, err := scenarios.LoadInterestRates(want)
	if err != nil {
		t.Fatal(err)
	}
	// The CSV's values at three points: (scenario, month, tenor) → the
	// fixture's formula base + 0.001 s + 0.0001 t + 0.0002 k, to 4 places.
	for _, p := range []struct {
		sc, month, tenor int
		want             float64
	}{{1, 0, 0, 0.0310}, {2, 7, 2, 0.0431}, {3, 12, 4, 0.0550}} {
		if got := rates.Rate(p.sc, p.month, p.tenor); got != p.want {
			t.Errorf("scenario %d month %d tenor %d: %v, want %v", p.sc, p.month, p.tenor, got, p.want)
		}
	}

	// Listed, marked described; a second pick of the CSV reuses it.
	var found bool
	for _, set := range s.scenarioSets().Sets {
		if set.Path == want {
			found = set.Described && set.Count == 3
		}
		if set.Path == filepath.Join(model, "scenarios", "base.yaml") && set.Described {
			t.Error("a hand-written layout is marked described")
		}
	}
	if !found {
		t.Error("the new set is not listed as described")
	}
	if r := s.scenarioSniff(scenarioSniffReq{Path: csv, Kind: "interest"}); r.Existing != want {
		t.Errorf("a second pick: existing %q", r.Existing)
	}
	// The same name again is refused.
	if again := s.saveDescription(t, d); !strings.Contains(again.Error, "already in this model") {
		t.Errorf("the same name again: %+v", again)
	}

	// Edit: the sheet's state read back; a change saved over the file.
	e := s.scenarioSniff(scenarioSniffReq{Path: want, Kind: "interest", Edit: true})
	if e.Error != "" || e.Edit != want || e.Name != "5b test" || e.CSV != csv || len(e.Columns) != 5 || e.Summary == nil {
		t.Fatalf("edit: %+v", e)
	}
	ed := e.scenarioDescription
	ed.RateType, ed.Compounding = scenarios.RatePar, scenarios.CompoundSemiannual
	if resp := s.saveDescription(t, ed); resp.Error != "" || resp.Path != want {
		t.Fatalf("edit save: %+v", resp)
	}
	raw, _ = os.ReadFile(want)
	if !strings.Contains(string(raw), "rates: {type: par, compounding: semiannual}") {
		t.Errorf("edited:\n%s", raw)
	}
	if r := s.scenarioSniff(scenarioSniffReq{Path: filepath.Join(model, "scenarios", "base.yaml"), Kind: "interest", Edit: true}); r.Error == "" {
		t.Error("a hand-written layout reopened on the sheet")
	}

	// A description that does not load: nothing written, the loader's
	// reason in the file's name.
	bad := d
	bad.Name, bad.Time = "bad", "3m"
	resp = s.saveDescription(t, bad)
	if resp.Error == "" || strings.Contains(resp.Error, model) || !strings.Contains(resp.Error, "user_rates.csv") {
		t.Errorf("a bad description: %+v", resp)
	}
	if _, err := os.Stat(filepath.Join(model, "scenarios", "bad.yaml")); !os.IsNotExist(err) {
		t.Errorf("a bad description was written: %v", err)
	}
}

func (s *Server) saveDescription(t *testing.T, d scenarioDescription) scenarioSaveResp {
	t.Helper()
	v, err := s.postScenarioSave(jsonRequest(t, d))
	if err != nil {
		t.Fatal(err)
	}
	return v.(scenarioSaveResp)
}

func jsonRequest(t *testing.T, v any) *http.Request {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequest("POST", "/api/scenario-save", bytes.NewReader(raw))
}
