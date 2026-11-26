package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Varying by any column of the in-force file (SPEC_I3b).

// columnsModel is countsModel with three more columns no layout reads:
// QNQ (numbers, one blank), ONE (one value) and EMPTY (always blank).
func columnsModel(t *testing.T) (s *Server, layout, inforce string) {
	t.Helper()
	s, layout, inforce = countsModel(t)
	raw, err := os.ReadFile(inforce)
	if err != nil {
		t.Fatal(err)
	}
	extra := []string{",QNQ,ONE,EMPTY", ",3,A,", ",8.0,A, ", ",,A,"}
	var rows []string
	for i, l := range strings.Split(strings.TrimRight(string(raw), "\n"), "\n") {
		rows = append(rows, l+extra[i])
	}
	if err := os.WriteFile(inforce, []byte(strings.Join(rows, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return s, layout, inforce
}

// The summary says what each column no field reads holds, over every row
// (the rejected one too): distinct values, blanks, and a range when every
// filled cell is a number.
func TestSummaryUnusedDims(t *testing.T) {
	s, _, _ := columnsModel(t)
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if !slices.Equal(sum.Unused, []string{"STATE", "QNQ", "ONE", "EMPTY"}) {
		t.Fatalf("unused %v", sum.Unused)
	}
	q := sum.UnusedDims["QNQ"]
	if q == nil || q.Count != 2 || q.Blanks != 1 || q.Min == nil || *q.Min != 3 || *q.Max != 8 {
		t.Errorf("QNQ %+v", q)
	}
	if st := sum.UnusedDims["STATE"]; st == nil || st.Count != 2 || st.Min != nil || !slices.Equal(st.Values, []string{"CA", "NY"}) {
		t.Errorf("STATE %+v", st)
	}
	if one := sum.UnusedDims["ONE"]; one == nil || one.Count != 1 || one.Values[0] != "A" {
		t.Errorf("ONE %+v", one)
	}
	if e := sum.UnusedDims["EMPTY"]; e == nil || e.Count != 0 || e.Blanks != 3 || e.Min != nil {
		t.Errorf("EMPTY %+v", e)
	}
	if len(sum.AttrNumbers) != 0 || len(sum.AttrColumns) != 0 {
		t.Errorf("attributes %v %v", sum.AttrNumbers, sum.AttrColumns)
	}
}

// A column declared kind: number is written so and the summary lists it
// with its column; a kind that is neither is refused.
func TestDeclareNumberAttribute(t *testing.T) {
	s, layout, _ := columnsModel(t)
	if _, err := addAttribute(s.files(), declareAttrReq{Layout: layout, Column: "QNQ", Name: "qnq", Kind: "date"}, ""); err == nil || !strings.Contains(err.Error(), "text or number") {
		t.Errorf("kind date: %v", err)
	}
	if _, err := s.declareAttribute(postJSON(t, declareAttrReq{Layout: layout, Column: "QNQ", Name: "qnq", Line: "a", Kind: "number"})); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(layout)
	if !strings.Contains(string(raw), "qnq: {column: QNQ, kind: number}") {
		t.Errorf("layout:\n%s", raw)
	}
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if !slices.Equal(sum.AttrNumbers, []string{"qnq"}) || sum.AttrColumns["qnq"] != "QNQ" || slices.Contains(sum.Unused, "QNQ") {
		t.Errorf("numbers %v, columns %v, unused %v", sum.AttrNumbers, sum.AttrColumns, sum.Unused)
	}
}

// With copy, the layout another line reads is copied for the line alone
// and the line reads the copy; the original is unchanged. A refused name
// copies nothing.
func TestDeclareAttributeCopy(t *testing.T) {
	s, layout, _ := columnsModel(t)
	dir := filepath.Dir(layout)
	before, _ := os.ReadFile(layout)
	if _, err := s.declareAttribute(postJSON(t, declareAttrReq{Layout: layout, Column: "QNQ", Name: "Bad", Line: "a", Copy: true})); err == nil {
		t.Fatal("a bad name was declared")
	}
	if _, err := os.Stat(filepath.Join(dir, "inforce", "a_format.yaml")); err == nil {
		t.Fatal("a refused name copied the layout")
	}
	out, err := s.declareAttribute(postJSON(t, declareAttrReq{Layout: layout, Column: "QNQ", Name: "qnq", Line: "a", Kind: "number", Copy: true}))
	if err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(dir, "inforce", "a_format.yaml")
	if got := out.(map[string]any)["layout"]; got != copied {
		t.Errorf("layout %v, want %s", got, copied)
	}
	if after, _ := os.ReadFile(layout); string(after) != string(before) {
		t.Error("the shared layout changed")
	}
	raw, _ := os.ReadFile(copied)
	if !strings.Contains(string(raw), "qnq: {column: QNQ, kind: number}") {
		t.Errorf("copy:\n%s", raw)
	}
	proj, _ := os.ReadFile(filepath.Join(dir, "projection.yaml"))
	lines, err := projectionLines(filepath.Join(dir, "projection.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	for _, l := range lines {
		want := "standard.yaml"
		if l.Name == "a" {
			want = "inforce/a_format.yaml"
		}
		if l.InforceLayout != want {
			t.Errorf("line %s reads %s, want %s:\n%s", l.Name, l.InforceLayout, want, proj)
		}
	}
}

// A rule's range on a number attribute reads as it is and is written back
// as the file gives it.
func TestRangeRulesRoundTrip(t *testing.T) {
	var node any
	if err := json.Unmarshal([]byte(`[{"qnq": {"between": [3, 7]}, "value": 0.9}, {"qnq": {"at_least": 8}, "value": 0.8},
		{"qnq": {"at_most": 2}, "value": 0.7}, {"qnq": [1, 2], "value": 0.6}, {"value": 1}]`), &node); err != nil {
		t.Fatal(err)
	}
	rules, err := toRules(node)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rules {
		w, err := emitWhen(r.When)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, w)
	}
	want := []string{"qnq: {between: [3, 7]}, ", "qnq: {at_least: 8}, ", "qnq: {at_most: 2}, ", `qnq: ["1", "2"], `, ""}
	if !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
	if _, err := emitWhen(map[string]any{"qnq": map[string]any{"between": []any{3.0}}}); err == nil {
		t.Error("between of one number written")
	}
}

// postJSON is a POST request carrying v as JSON.
func postJSON(t *testing.T, v any) *http.Request {
	t.Helper()
	body, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return httptest.NewRequest("POST", "/", bytes.NewReader(body))
}
