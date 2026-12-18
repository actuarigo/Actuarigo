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

// fiaInputs are a single premium FIA's inputs with GLWB and the minimum
// cash value on, as its product page lists them: no premium mode or paying
// years.
var fiaInputs = []string{"id", "plan_code", "sex", "issue_age", "issue_date", "policy_count", "modal_premium", "account_value", "minimum_cash_value",
	"strategies", "strategy_values", "strategy_current_rates", "term_months_elapsed", "strategy_term_returns_to_date", "strategy_premium_allocation",
	"glwb_benefit_base", "glwb_withdrawals_started", "glwb_start_age"}

// attachModel is a model of one FIA line with the synthetic FIA + GLWB
// file (a column per strategy), no format yet.
func attachModel(t *testing.T) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile("../../testdata/inforce/fia_glwb_columns.csv")
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "inforce", "fia.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	writeProj(t, dir, "")
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, dir
}

func writeProj(t *testing.T, dir, layout string) {
	t.Helper()
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: fia\n    product: fia\n    inforce: inforce/fia.csv\n" + layout + "    assumptions: x.yaml\n"
	if err := os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644); err != nil {
		t.Fatal(err)
	}
}

func postAttach(t *testing.T, s *Server, req attachReq) (attachResp, int, string) {
	t.Helper()
	body, _ := json.Marshal(req)
	rec := httptest.NewRecorder()
	handle(s.attachInforce)(rec, httptest.NewRequest("POST", "/api/inforce/attach", bytes.NewReader(body)))
	var out attachResp
	if rec.Code == 200 {
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
	}
	return out, rec.Code, rec.Body.String()
}

// Attaching the file matches every column to the FIA's inputs by header,
// the value per strategy columns as the strategy values, and leaves the
// premium mode and paying years (not asked: single premium) unused; the
// format loads and reads every row. The summary then gives the first
// rows, the named checks and the policies the file gives as mid-term.
func TestAttachMatchesColumns(t *testing.T) {
	s, dir := attachModel(t)
	file := filepath.Join(dir, "inforce", "fia.csv")
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs, Strategies: []string{"FIXED", "SP500_CAP"}})
	if code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	if want := filepath.Join(dir, "inforce", "fia_format.yaml"); out.Layout != want {
		t.Errorf("written to %s, want %s", out.Layout, want)
	}
	if !slices.Equal(out.Unused, []string{"premium_mode", "pay_years"}) {
		t.Errorf("unused %v", out.Unused)
	}
	if got := out.Matched["strategy_values"]; !slices.Equal(got, []string{"fixed_value", "sp500_cap_value", "sp500_par_value"}) {
		t.Errorf("strategy values from %v", got)
	}
	raw, _ := os.ReadFile(out.Layout)
	if !strings.Contains(string(raw), "strategies:") || !strings.Contains(string(raw), "[FIXED, SP500_CAP, SP500_PAR]") {
		t.Errorf("the strategies are not the basis' names:\n%s", raw)
	}
	if _, err := projection.LoadInforceLayout(out.Layout); err != nil {
		t.Fatal(err)
	}
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, err := s.summaryFor("", "", "fia")
	if err != nil || sum.Error != "" {
		t.Fatalf("%v %s", err, sum.Error)
	}
	if sum.Records != 1000 || sum.Rejected != 0 {
		t.Errorf("%d records, %d rejected (%s)", sum.Records, sum.Rejected, sum.FirstReject)
	}
	if got := sum.First["account_value"]; !slices.Equal(got, []string{"60096.68", "47838.41", "26638.08"}) {
		t.Errorf("first account values %v", got)
	}
	if got := sum.Mapped["strategy_values"]; got == nil || len(got.Columns) != 3 {
		t.Errorf("strategy values mapped %+v", got)
	}
	checks := map[string]namedCheck{}
	for _, c := range sum.Checks {
		checks[c.ID] = c
	}
	if c := checks["av_strategies"]; !c.OK {
		t.Errorf("account value vs strategies: %+v", c)
	}
	if c := checks["glwb_start_age"]; !c.OK {
		t.Errorf("start age: %+v", c)
	}
	if c := checks["glwb_mcv"]; !c.OK {
		t.Errorf("minimum cash value: %+v", c)
	}
	if c := checks["glwb_base"]; !c.OK || !strings.HasPrefix(c.Text, "Above the account value on ") {
		t.Errorf("benefit base: %+v", c)
	}
	// The file gives no months into the term: where a policy is in its
	// term depends on the valuation date, which the run has, so none is
	// counted mid-term here (PJ1a §5).
	if sum.MidTerm == nil || *sum.MidTerm != 0 {
		t.Errorf("mid-term %v", sum.MidTerm)
	}
	// Again: the line's own format is rewritten, not a second file.
	if again, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs}); code != 200 || again.Layout != out.Layout {
		t.Errorf("again: %d %s %s", code, again.Layout, body)
	}
}

// A format another line reads is kept: the line goes on reading it, the
// file unchanged, and no format of the line's own is written.
func TestAttachKeepsSharedFormat(t *testing.T) {
	s, dir := attachModel(t)
	shared := filepath.Join(dir, "inforce", "fia_format.yaml")
	os.WriteFile(shared, []byte("name: shared\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n"), 0o644)
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: fia\n    product: fia\n    inforce: inforce/fia.csv\n    inforce_layout: inforce/fia_format.yaml\n    assumptions: x.yaml\n" +
		"  - name: fia_b\n    product: fia\n    inforce: inforce/fia.csv\n    inforce_layout: inforce/fia_format.yaml\n    assumptions: x.yaml\n"
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	before, _ := os.ReadFile(shared)
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: filepath.Join(dir, "inforce", "fia.csv"), Fields: fiaInputs})
	if code != 200 || !out.Kept || out.Layout != shared {
		t.Fatalf("%d %+v %s", code, out, body)
	}
	if after, _ := os.ReadFile(shared); !bytes.Equal(before, after) {
		t.Error("the shared format was written over")
	}
	if _, err := os.Stat(filepath.Join(dir, "inforce", "fia_format_2.yaml")); err == nil {
		t.Error("a format of the line's own was written")
	}
}

// Choosing another file for a line that has a format keeps the format
// byte for byte: a fixed value, a column under a heading that is no
// input's name and the comments all stay (a term product: the rule is not
// an annuity's). The file's columns the format does not read are listed as
// not used.
func TestAttachKeepsOwnFormat(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	format := "# Term model points, mapped by hand: keep this comment.\nname: term by hand\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n" +
		"  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date, date_format: YYYY-MM-DD}\n" +
		"  face: {column: face}\n  policy_count: {column: policy_count}\n  premium_mode: {value: annual}  # every policy pays yearly\n" +
		"  pay_years: {column: pay_years}\n  modal_premium: {column: modal_premium}\n  coverage_years: {column: coverage_years}\n  cohort: {column: BLOCK_TAG}\n"
	lay := filepath.Join(dir, "inforce", "term_format.yaml")
	os.WriteFile(lay, []byte(format), 0o644)
	head := "id,sex,issue_age,issue_date,face,policy_count,pay_years,modal_premium,coverage_years,BLOCK_TAG"
	os.WriteFile(filepath.Join(dir, "inforce", "term_q4.csv"), []byte(head+"\nT1,M,40,2020-01-01,100000,1,10,300,10,2020Q1\n"), 0o644)
	q1 := filepath.Join(dir, "inforce", "term_q1.csv")
	os.WriteFile(q1, []byte(head+",premium_mode,NOTES\nT1,M,40,2020-01-01,100000,1,10,300,10,2020Q1,monthly,x\n"), 0o644)
	proj := "valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n" +
		"  - name: term\n    product: term\n    inforce: inforce/term_q4.csv\n    inforce_layout: inforce/term_format.yaml\n    assumptions: x.yaml\n"
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(proj), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	out, code, body := postAttach(t, s, attachReq{Line: "term", Inforce: q1, Fields: []string{"id", "sex", "issue_age", "issue_date", "face", "premium_mode", "pay_years", "modal_premium", "cohort"}})
	if code != 200 || !out.Kept || out.Layout != lay || len(out.Matched) != 0 {
		t.Fatalf("%d %+v %s", code, out, body)
	}
	if after, _ := os.ReadFile(lay); string(after) != format {
		t.Errorf("the format changed:\n%s", after)
	}
	// The page saves the line's file; the summary reads it in the kept
	// format: the fixed premium mode and BLOCK_TAG's cohort read, the
	// file's premium_mode and NOTES not used.
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte(strings.Replace(proj, "term_q4.csv", "term_q1.csv", 1)), 0o644)
	sum, err := s.summaryFor("", "", "term")
	if err != nil || sum.Records != 1 {
		t.Fatalf("%v %+v", err, sum)
	}
	if got := sum.First["cohort"]; !slices.Equal(got, []string{"2020Q1"}) {
		t.Errorf("cohort read %v", got)
	}
	if got := sum.First["premium_mode"]; !slices.Equal(got, []string{"annual"}) {
		t.Errorf("premium mode read %v", got)
	}
	if !slices.Equal(sum.Unused, []string{"premium_mode", "NOTES"}) || len(sum.NoColumn) != 0 {
		t.Errorf("unused %v, no column %v", sum.Unused, sum.NoColumn)
	}
}

// A kept format's column the chosen file lacks: the input reads the
// column headed with its own name when nothing else takes it (and the
// summary says the input is read from it), else blank, named once in
// NoColumn.
func TestSummaryAbsentColumns(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  face: {column: face}\n  modal_premium: {column: PREM_Q4}\n  smoker: {column: SMK}\n"
	os.WriteFile(filepath.Join(dir, "inforce", "f.yaml"), []byte(format), 0o644)
	os.WriteFile(filepath.Join(dir, "inforce", "q1.csv"), []byte("id,sex,issue_age,issue_date,face,modal_premium,other\nT1,M,40,2020-01-01,1000,12,z\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte("valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: inforce/q1.csv\n    inforce_layout: inforce/f.yaml\n    assumptions: x.yaml\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	sum, err := s.summaryFor("", "", "term")
	if err != nil || sum.Error != "" || sum.Records != 1 {
		t.Fatalf("%v %+v", err, sum)
	}
	if m := sum.Mapped["modal_premium"]; m == nil || !slices.Equal(m.Columns, []string{"modal_premium"}) || !slices.Equal(sum.First["modal_premium"], []string{"12"}) {
		t.Errorf("premium mapped %+v, read %v", m, sum.First["modal_premium"])
	}
	if !slices.Equal(sum.NoColumn, []string{"smoker"}) || sum.Mapped["smoker"] != nil {
		t.Errorf("no column %v, smoker mapped %+v", sum.NoColumn, sum.Mapped["smoker"])
	}
	if !slices.Equal(sum.Unused, []string{"other"}) {
		t.Errorf("unused %v", sum.Unused)
	}
}

// A file with no header row cannot be matched: the page sets up its
// format in the wizard.
func TestAttachNeedsHeader(t *testing.T) {
	s, dir := attachModel(t)
	p := filepath.Join(dir, "inforce", "noheader.csv")
	os.WriteFile(p, []byte("1,2,3\n4,5,6\n"), 0o644)
	if _, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: p, Fields: fiaInputs}); code == 200 || !strings.Contains(body, "set up its format") {
		t.Errorf("%d %s", code, body)
	}
}

// The named checks find what they test: a strategy value off, a start age
// where withdrawals have not started, a withdrawing policy with no
// minimum cash value.
func TestNamedChecksCount(t *testing.T) {
	l, err := projection.ParseInforceLayout([]byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n"+
		"  sex: {column: s}\n  issue_age: {column: a}\n  issue_date: {column: d}\n  account_value: {column: av}\n  strategy_values: {column: sv}\n"+
		"  minimum_cash_value: {column: mcv}\n  glwb_withdrawals_started: {column: st}\n  glwb_start_age: {column: age}\n  glwb_benefit_base: {column: bb}\n"), "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	c := newFileChecks(l)
	rows := []map[string]string{
		{"account_value": "100", "strategy_values": "40|60", "glwb_withdrawals_started": "Y", "glwb_start_age": "70", "minimum_cash_value": "90", "glwb_benefit_base": "120"},
		{"account_value": "100", "strategy_values": "40|50", "glwb_withdrawals_started": "N", "glwb_start_age": "70", "minimum_cash_value": "90", "glwb_benefit_base": "80"},
		{"account_value": "100", "strategy_values": "100", "glwb_withdrawals_started": "Y", "glwb_start_age": "", "minimum_cash_value": "", "glwb_benefit_base": "100"},
	}
	for _, r := range rows {
		c.observe(func(f string) string { return r[f] })
	}
	got := map[string]namedCheck{}
	for _, k := range c.result() {
		got[k.ID] = k
	}
	if k := got["av_strategies"]; k.OK || k.Count != 1 || k.Text != "Differs from the strategy values on 1 row" {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_base"]; k.Count != 1 {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_start_age"]; k.OK || k.Count != 2 || k.Text != "Blank on 1 row where withdrawals have started; given on 1 row where they have not" {
		t.Errorf("%+v", k)
	}
	if k := got["glwb_mcv"]; k.OK || k.Text != "Missing on 1 withdrawing policy" {
		t.Errorf("%+v", k)
	}
}

// Mid-term records are counted from the months into the term the file
// gives, with no valuation date: a record with no months is not counted.
func TestMidTermFromTheFile(t *testing.T) {
	h := termHistory{}
	at := func(m int) *int { return &m }
	for _, r := range []struct {
		strategies []string
		elapsed    *int
	}{
		{[]string{"pp"}, at(5)},          // 5 of 12: mid-term
		{[]string{"pp"}, at(12)},         // a whole term: not
		{[]string{"pp", "fixed"}, at(3)}, // pp mid-term
		{[]string{"two"}, at(12)},        // 12 of 24: mid-term
		{[]string{"fixed"}, at(7)},       // a fixed strategy has no term
		{[]string{"pp"}, nil},            // no months: not counted
		{nil, at(5)},                     // no strategies
	} {
		mp := &projection.ModelPoint{}
		mp.FIA.Strategies, mp.FIA.TermMonthsElapsed = r.strategies, r.elapsed
		h.add(mp)
	}
	if got := h.midTerm(map[string]int{"pp": 12, "two": 24, "fixed": 0}); got != 3 {
		t.Errorf("mid-term records: %d, want 3", got)
	}
}

// A page's save of a format kept for a file that lacks one of its columns
// (the file chosen later): an edit that leaves that column alone saves, and
// so does one naming another column the file lacks (it reads blank).
func TestSaveKeptFormatWithAbsentColumn(t *testing.T) {
	dir := t.TempDir()
	lay := filepath.Join(dir, "f.yaml")
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  smoker: {column: SMK}\n"
	os.WriteFile(lay, []byte(format), 0o644)
	sample := filepath.Join(dir, "q1.csv")
	os.WriteFile(sample, []byte("id,sex,issue_age,issue_date,face,FACE_Q1\nT1,M,40,2020-01-01,1000,1000\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	save := func(field, column string) (int, string) {
		st, err := fromYAML([]byte(format), lay)
		if err != nil {
			t.Fatal(err)
		}
		col := column
		st.Fields[field] = &specState{Column: &col}
		body, _ := json.Marshal(saveLayoutReq{Path: lay, Edit: true, Sample: sample, Layout: st})
		rec := httptest.NewRecorder()
		handle(s.layoutSave)(rec, httptest.NewRequest("POST", "/api/layout/save", bytes.NewReader(body)))
		return rec.Code, rec.Body.String()
	}
	if code, body := save("face", "face"); code != 200 {
		t.Errorf("an edit leaving the absent SMK alone: %d %s", code, body)
	}
	if raw, _ := os.ReadFile(lay); !strings.Contains(string(raw), "face:") || !strings.Contains(string(raw), "SMK") {
		t.Errorf("as saved:\n%s", raw)
	}
	// An edit naming another column the file lacks saves too: the run reads
	// the format, the input blank.
	if code, body := save("modal_premium", "PREM_Q4"); code != 200 {
		t.Errorf("an edit naming a column the file lacks: %d %s", code, body)
	}
}

// A built-in format is a format: a line reading builtin:standard keeps it
// when another file is chosen, and no format is built from the headings.
func TestAttachKeepsBuiltinFormat(t *testing.T) {
	s, dir := attachModel(t)
	writeProj(t, dir, "    inforce_layout: builtin:standard\n")
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: filepath.Join(dir, "inforce", "fia.csv"), Fields: fiaInputs})
	if code != 200 || !out.Kept || out.Layout != "builtin:standard" || len(out.Matched) != 0 {
		t.Fatalf("%d %+v %s", code, out, body)
	}
	if _, err := os.Stat(filepath.Join(dir, "inforce", "fia_format.yaml")); err == nil {
		t.Error("a format was built from the headings")
	}
}

// The format wizard's preview: a column the sample lacks is never an
// error; it says what each such input reads (the column headed with its
// own name, or blank, its heading as the format writes it).
func TestPreviewNamesOnlyBlankInputs(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "q1.csv")
	os.WriteFile(sample, []byte("id,sex,issue_age,issue_date,face,modal_premium\nT1,M,40,2020-01-01,1000,12\n"), 0o644)
	raw := []byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  face: {column: face}\n  modal_premium: {column: single_premium}\n  smoker: {column: SMK}\n")
	st, err := fromYAML(raw, "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := previewLayout(disk, projection.InforceCatalog(), raw, sample, "", st)
	want := []wizardAbsent{{Name: "modal_premium", Heading: "single_premium", ReadFrom: "modal_premium"}, {Name: "smoker", Heading: "SMK"}}
	if len(p.Errors) != 0 || !slices.Equal(p.Absent, want) {
		t.Errorf("errors %+v, absent %+v", p.Errors, p.Absent)
	}
}

// A kept format's column the file lacks, where the format gives a value
// for a blank: every record reads that value, so the input is not named as
// reading blank; its mapping stays, said absent, with the value.
func TestSummaryAbsentColumnBlankValue(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  face: {column: face}\n  policy_count: {value: 1}\n  premium_mode: {value: annual}\n  pay_years: {value: 10}\n" +
		"  modal_premium: {column: PREM_Q4, blank: 500}\n"
	os.WriteFile(filepath.Join(dir, "inforce", "f.yaml"), []byte(format), 0o644)
	os.WriteFile(filepath.Join(dir, "inforce", "q1.csv"), []byte("id,sex,issue_age,issue_date,face\nT1,M,40,2020-01-01,1000\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte("valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: inforce/q1.csv\n    inforce_layout: inforce/f.yaml\n    assumptions: x.yaml\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	sum, err := s.summaryFor("", "", "term")
	if err != nil || sum.Error != "" || sum.Records != 1 {
		t.Fatalf("%v %+v", err, sum)
	}
	if len(sum.NoColumn) != 0 {
		t.Errorf("no column %v, want none: the premium reads the format's 500", sum.NoColumn)
	}
	m := sum.Mapped["modal_premium"]
	if m == nil || !m.Absent || m.Blank == nil || *m.Blank != "500" || !slices.Equal(m.Columns, []string{"PREM_Q4"}) {
		t.Errorf("premium mapped %+v", m)
	}
	if !slices.Equal(sum.First["modal_premium"], []string{"500"}) || sum.Totals["annual_premium"] != 500 {
		t.Errorf("premium read %v, annual premium total %v", sum.First["modal_premium"], sum.Totals["annual_premium"])
	}
}

// An attribute whose column the file lacks, with a column headed with its
// own name: read from it, so it is not named as reading blank, its column
// is not listed as not used, and the page shows the column it reads.
func TestSummaryAbsentAttributeOwnName(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nattributes:\n  region: {column: REG_Q4}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n" +
		"  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n  face: {column: face}\n"
	os.WriteFile(filepath.Join(dir, "inforce", "f.yaml"), []byte(format), 0o644)
	os.WriteFile(filepath.Join(dir, "inforce", "q1.csv"), []byte("id,sex,issue_age,issue_date,face,region\nT1,M,40,2020-01-01,1000,north\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "projection.yaml"), []byte("valuation_date: 2026-12-31\nhorizon_years: 10\ntime_step: monthly\nlines_of_business:\n"+
		"  - name: term\n    product: term\n    inforce: inforce/q1.csv\n    inforce_layout: inforce/f.yaml\n    assumptions: x.yaml\n"), 0o644)
	s := &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
	sum, err := s.summaryFor("", "", "term")
	if err != nil || sum.Error != "" || sum.Records != 1 {
		t.Fatalf("%v %+v", err, sum)
	}
	if len(sum.NoColumnAttrs) != 0 || slices.Contains(sum.Unused, "region") || sum.AttrColumns["region"] != "region" {
		t.Errorf("no column attributes %v, unused %v, the attribute's column %q", sum.NoColumnAttrs, sum.Unused, sum.AttrColumns["region"])
	}
	if d := sum.Dims["region"]; d == nil || !slices.Equal(d.Values, []string{"north"}) {
		t.Errorf("region's values %+v", d)
	}
}

// A list field's column the file lacks, where the format gives the list a
// value for a blank: the entry reads it, so the list is not named as
// reading blank; its mapping stays, said absent, naming the absent column.
func TestSummaryAbsentListEntryBlank(t *testing.T) {
	s, dir := attachModel(t)
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  strategies: {value: [FIXED, SP500_CAP]}\n  strategy_values: {columns: [fixed_value, SV_Q4], blank: 7}\n"
	os.WriteFile(filepath.Join(dir, "inforce", "fia_format.yaml"), []byte(format), 0o644)
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, err := s.summaryFor("", "", "fia")
	if err != nil || sum.Error != "" {
		t.Fatalf("%v %s", err, sum.Error)
	}
	if len(sum.NoColumn) != 0 {
		t.Errorf("no column %v, want none: the entry reads the format's 7", sum.NoColumn)
	}
	m := sum.Mapped["strategy_values"]
	if m == nil || !m.Absent || !slices.Equal(m.AbsentColumns, []string{"SV_Q4"}) || m.Blank == nil || *m.Blank != "7" {
		t.Errorf("strategy values mapped %+v", m)
	}
	if got := sum.First["strategy_values"]; len(got) == 0 || !strings.HasSuffix(got[0], "|7") {
		t.Errorf("strategy values read %v", got)
	}
}

// The in-force summary says what each input whose column the file lacks
// reads: an attribute with a default reads it (AttrBlank, its column the
// format's), one without reads blank (named in the note, no column); a
// list missing one entry's column names that entry, not the list.
func TestSummaryAbsentAttributesAndEntries(t *testing.T) {
	s, dir := attachModel(t)
	format := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nattributes:\n  region: {column: REG_Q4, default: south}\n  zone: {column: ZONE_Q4}\n" +
		"fields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n" +
		"  strategies: {value: [FIXED, SP500_CAP]}\n  strategy_values: {columns: [fixed_value, SV_Q4]}\n"
	os.WriteFile(filepath.Join(dir, "inforce", "fia_format.yaml"), []byte(format), 0o644)
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, err := s.summaryFor("", "", "fia")
	if err != nil || sum.Error != "" {
		t.Fatalf("%v %s", err, sum.Error)
	}
	if sum.AttrBlank["region"] != "south" || sum.AttrColumns["region"] != "REG_Q4" || slices.Contains(sum.NoColumnAttrs, "region") {
		t.Errorf("region: blank %q, column %q, no column %v", sum.AttrBlank["region"], sum.AttrColumns["region"], sum.NoColumnAttrs)
	}
	if !slices.Equal(sum.NoColumnAttrs, []string{"zone"}) || sum.AttrColumns["zone"] != "" {
		t.Errorf("zone: no column %v, column %q", sum.NoColumnAttrs, sum.AttrColumns["zone"])
	}
	if len(sum.NoColumn) != 0 || !slices.Equal(sum.NoColumnEntries["strategy_values"], []string{"SV_Q4"}) || sum.Mapped["strategy_values"] == nil {
		t.Errorf("the list: no column %v, entries %v, mapped %+v", sum.NoColumn, sum.NoColumnEntries, sum.Mapped["strategy_values"])
	}
}

// The format wizard names no error for an input whose missing column reads
// the format's value for a blank: it is read, and the preview says so.
func TestPreviewNoErrorForBlankValue(t *testing.T) {
	dir := t.TempDir()
	sample := filepath.Join(dir, "q1.csv")
	os.WriteFile(sample, []byte("id,sex,issue_age,issue_date,face\nT1,M,40,2020-01-01,1000\n"), 0o644)
	raw := []byte("name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  face: {column: face}\n  modal_premium: {column: PREM_Q4, blank: 500}\n")
	st, err := fromYAML(raw, "x.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := previewLayout(disk, projection.InforceCatalog(), raw, sample, "", st)
	if len(p.Errors) != 0 || !slices.Equal(p.Absent, []wizardAbsent{{Name: "modal_premium", Heading: "PREM_Q4", Blank: "500"}}) {
		t.Errorf("errors %+v, absent %+v", p.Errors, p.Absent)
	}
}
