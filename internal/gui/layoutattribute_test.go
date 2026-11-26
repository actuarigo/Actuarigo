package gui

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// termStandardLayout is the standard layout as a term line reads it: its
// return of premium and grading columns as the fields, not the attributes
// preneed and whole life read them as (SPEC_L2).
func termStandardLayout(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	s := string(raw)
	i, j := strings.Index(s, "\n# The columns that held"), strings.Index(s, "\nfields:")
	if i < 0 || j < i {
		t.Fatal("the standard layout's attributes block not found")
	}
	return []byte(s[:i] + s[j:] + "  rop:           {column: rop}\n  rop_years:     {column: rop_years}\n  rop_interest:  {column: rop_interest}\n" +
		"  graded:        {column: graded}\n  graded_pcts:   {column: graded_pcts, separator: \"|\"}\n")
}

// countsModel is a model of two term lines reading one file through the
// standard layout: three rows of the term fixture with a STATE column no
// layout reads, the last rejected (sex X) and the oldest.
func countsModel(t *testing.T) (s *Server, layout, inforce string) {
	t.Helper()
	dir := t.TempDir()
	raw := termStandardLayout(t)
	layout = filepath.Join(dir, "standard.yaml")
	if err := os.WriteFile(layout, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	inforce = filepath.Join(dir, "inforce.csv")
	rows := "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort,STATE\n" +
		"T10_M30_A,T10,M,30,2018-03-01,250000,0.00,200,annual,10,210.00,N,,,N,,10,,standard,nonsmoker,test,CA\n" +
		"T10_F45_M,T10,F,45,2021-07-01,500000,0.00,80,monthly,10,48.00,N,,,N,,10,,standard,nonsmoker,test,NY\n" +
		"T10_X70_M,T10,X,70,2021-07-01,100000,0.00,1,monthly,10,48.00,N,,,N,,10,,standard,nonsmoker,test,CA\n"
	if err := os.WriteFile(inforce, []byte(rows), 0o644); err != nil {
		t.Fatal(err)
	}
	proj := "valuation_date: 2026-01-31\nlines_of_business:\n" +
		"  - {name: a, product: term, inforce: inforce.csv, inforce_layout: standard.yaml, assumptions: x.yaml}\n" +
		"  - {name: b, product: term, inforce: inforce.csv, inforce_layout: standard.yaml, assumptions: x.yaml}\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, layout, inforce
}

// The counts are over every row, the rejected one too. Min and Max are a
// number field's; Unused names the column nothing reads.
func TestSummaryCountsEveryRow(t *testing.T) {
	s, _, _ := countsModel(t)
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if sum.Records != 2 || sum.Rejected != 1 {
		t.Fatalf("%d records, %d rejected", sum.Records, sum.Rejected)
	}
	sex := sum.Fields["sex"]
	if sex.Counts["X"] != 1 || sex.Counts["M"] != 1 || sex.Counts["F"] != 1 || sex.Min != nil {
		t.Errorf("sex: %+v", sex)
	}
	if age := sum.Fields["issue_age"]; age.Min == nil || *age.Min != 30 || *age.Max != 70 {
		t.Errorf("issue age: %+v", age)
	}
	if cta := sum.Fields["coverage_to_age"]; cta.Counts[""] != 3 || cta.Min != nil {
		t.Errorf("coverage_to_age (blank): %+v", cta)
	}
	if !slices.Equal(sum.Unused, []string{"STATE"}) {
		t.Errorf("unused %v", sum.Unused)
	}
	if !slices.Equal(sum.UsedBy, []string{"a", "b"}) {
		t.Errorf("used by %v", sum.UsedBy)
	}
}

// POST /api/layouts/attribute adds the attribute to the layout, the file
// changing by that entry only, and answers the line's summary with it.
func TestDeclareAttribute(t *testing.T) {
	s, layout, _ := countsModel(t)
	before, _ := os.ReadFile(layout)
	post := func(req declareAttrReq) (map[string]json.RawMessage, string) {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.declareAttribute)(rec, httptest.NewRequest("POST", "/api/layouts/attribute", bytes.NewReader(body)))
		var out map[string]json.RawMessage
		json.Unmarshal(rec.Body.Bytes(), &out)
		if rec.Code != 200 {
			return nil, rec.Body.String()
		}
		return out, ""
	}
	for _, c := range []struct {
		req  declareAttrReq
		want string
	}{
		{declareAttrReq{Layout: layout, Column: "NOPE", Name: "nope", Line: "a"}, "no column"},
		{declareAttrReq{Layout: layout, Column: "sex", Name: "gender", Line: "a"}, "already read by field sex"},
		{declareAttrReq{Layout: layout, Column: "STATE", Name: "State", Line: "a"}, "lower snake case"},
		{declareAttrReq{Layout: layout, Column: "STATE", Name: "face", Line: "a"}, "in-force field"},
		{declareAttrReq{Layout: layout, Column: "STATE", Name: "state", Line: "zz"}, "no line"},
	} {
		if _, msg := post(c.req); !strings.Contains(msg, c.want) {
			t.Errorf("%+v: %q, want %q", c.req, msg, c.want)
		}
	}
	if after, _ := os.ReadFile(layout); !bytes.Equal(after, before) {
		t.Fatal("a refused request changed the layout")
	}
	out, msg := post(declareAttrReq{Layout: layout, Column: "state", Name: "state", Line: "a"})
	if msg != "" {
		t.Fatal(msg)
	}
	var sum inforceSummary
	if err := json.Unmarshal(out["summary"], &sum); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(sum.AttrNames, []string{"state"}) || len(sum.Unused) != 0 {
		t.Errorf("attrs %v, unused %v", sum.AttrNames, sum.Unused)
	}
	if d := sum.Dims["state"]; d == nil || d.Counts["CA"] != 2 || d.Counts["NY"] != 1 {
		t.Errorf("state %+v", d)
	}
	after, _ := os.ReadFile(layout)
	if !strings.HasPrefix(string(after), string(before)) {
		t.Errorf("the layout changed beyond the attribute:\n%s", lineDiff(before, after))
	}
	if added := strings.TrimSpace(strings.TrimPrefix(string(after), string(before))); !strings.Contains(added, "state:") || !strings.Contains(added, "column: STATE") {
		t.Errorf("added %q", added)
	}
	if _, msg := post(declareAttrReq{Layout: layout, Column: "STATE", Name: "state", Line: "a"}); !strings.Contains(msg, "already declares") {
		t.Errorf("declared twice: %q", msg)
	}
}

// Blank cells are counted past the cap on distinct values: a column of
// rates, each its own, still says how many cells are blank.
func TestSummaryCountsBlanksPastCap(t *testing.T) {
	c := newValueCounts(true)
	for i := 0; i < summaryCap+10; i++ {
		c.add(strconv.Itoa(i))
	}
	c.add("")
	c.add(" ")
	var fs fieldSummary
	c.into(&fs)
	if !fs.CountsMany || fs.Counts[""] != 1 || fs.Counts[" "] != 1 {
		t.Errorf("counts past the cap: many %v, blank %d, space %d", fs.CountsMany, fs.Counts[""], fs.Counts[" "])
	}
	if fs.Min == nil || *fs.Min != 0 || *fs.Max != summaryCap+9 {
		t.Errorf("min %v max %v", fs.Min, fs.Max)
	}
}

// UI01_6c: with no name the attribute is named after its header (_col
// added over a field's name, a reserved rule key or one declared), and
// with alongside a column a field reads is declared too, both reading the
// same cell; a column an attribute reads is still refused.
func TestDeclareAttributeAlongside(t *testing.T) {
	s, layout, _ := countsModel(t)
	post := func(req declareAttrReq) (string, string) {
		body, _ := json.Marshal(req)
		rec := httptest.NewRecorder()
		handle(s.declareAttribute)(rec, httptest.NewRequest("POST", "/api/layouts/attribute", bytes.NewReader(body)))
		if rec.Code != 200 {
			return "", rec.Body.String()
		}
		var out struct {
			Name string `json:"name"`
		}
		json.Unmarshal(rec.Body.Bytes(), &out)
		return out.Name, ""
	}
	if _, msg := post(declareAttrReq{Layout: layout, Column: "face", Line: "a", Kind: "number"}); !strings.Contains(msg, "already read by field face") {
		t.Errorf("without alongside: %q", msg)
	}
	for _, c := range []struct{ column, want string }{
		{"face", "face_col"},           // a field's name
		{"issue_age", "issue_age_col"}, // a field's name and a reserved rule key
		{"STATE", "state"},             // the header in snake case
	} {
		name, msg := post(declareAttrReq{Layout: layout, Column: c.column, Line: "a", Kind: "number", Alongside: true})
		if msg != "" || name != c.want {
			t.Errorf("%s: name %q (%s), want %q", c.column, name, msg, c.want)
		}
	}
	if _, msg := post(declareAttrReq{Layout: layout, Column: "face", Line: "a", Kind: "number", Alongside: true}); !strings.Contains(msg, "already read by attribute face_col") {
		t.Errorf("a column an attribute reads: %q", msg)
	}
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if sum.AttrColumns["face_col"] != "face" || sum.Mapped["face"] == nil || sum.Fields["face"].Counts["250000"] != 1 {
		t.Errorf("face_col reads %q; face mapped %v, read %+v", sum.AttrColumns["face_col"], sum.Mapped["face"], sum.Fields["face"])
	}
	if d := sum.Dims["face_col"]; d == nil || d.Counts["250000"] != 1 || d.Counts["500000"] != 1 {
		t.Errorf("face_col's cells: %+v", d)
	}
	if got := attrNameForTest(t, layout, "state"); got != "state_col" {
		t.Errorf("a name declared: %q", got)
	}
}

func attrNameForTest(t *testing.T, layout, column string) string {
	t.Helper()
	n, err := attrNameFor(layout, column)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The summary's column facts: every column, its filled and blank cells,
// the cells that are not numbers, and for a column a field reads through
// a scale its first number as written and as read.
func TestSummaryColumnFacts(t *testing.T) {
	s, layout, inforce := countsModel(t)
	raw, _ := os.ReadFile(layout)
	scaled := strings.Replace(string(raw), "  face_growth:", "  face_growth: {column: face_growth, scale: 0.01}\n  x_face_growth:", 1)
	if scaled == string(raw) {
		t.Fatal("test setup: no face_growth line")
	}
	scaled = regexpLine(t, scaled, "  x_face_growth:")
	os.WriteFile(layout, []byte(scaled), 0o644)
	rows, _ := os.ReadFile(inforce)
	os.WriteFile(inforce, []byte(strings.Replace(string(rows), ",0.00,200,", ",4.5,200,", 1)), 0o644)
	sum, err := s.summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if len(sum.ColumnFacts) != len(sum.Columns) {
		t.Fatalf("facts for %d of %d columns", len(sum.ColumnFacts), len(sum.Columns))
	}
	if f := sum.ColumnFacts["sex"]; f.Filled != 3 || f.NotNumbers != 3 || !slices.Equal(f.NotNumberValues, []string{"M", "F", "X"}) || f.Field != "sex" {
		t.Errorf("sex: %+v", f)
	}
	if f := sum.ColumnFacts["coverage_to_age"]; f.Filled != 0 || f.Blanks != 3 {
		t.Errorf("coverage_to_age: %+v", f)
	}
	if f := sum.ColumnFacts["face"]; f.NotNumbers != 0 || f.Converted {
		t.Errorf("face: %+v", f)
	}
	if f := sum.ColumnFacts["face_growth"]; !f.Converted || f.Example != "4.5" || f.ReadAs != "0.045" || f.Field != "face_growth" {
		t.Errorf("face_growth: %+v", f)
	}
	if f := sum.ColumnFacts["STATE"]; f.Field != "" || f.NotNumbers != 3 {
		t.Errorf("STATE: %+v", f)
	}
}

// regexpLine drops the line starting with prefix.
func regexpLine(t *testing.T, s, prefix string) string {
	t.Helper()
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if !strings.HasPrefix(l, prefix) {
			out = append(out, l)
		}
	}
	return strings.Join(out, "\n")
}
