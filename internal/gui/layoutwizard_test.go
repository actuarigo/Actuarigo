package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// The sniff's guesses on the three kinds of sample: a comma CSV with a
// header, a fixed-width extract with a title and a ruler, and a pipe
// extract with a title row and a header.
func TestLayoutSniff(t *testing.T) {
	csv := sniff(disk, sniffReq{Path: "../../testdata/modelpoints.csv"})
	if csv.Error != "" || csv.FileType != "delimited" || csv.Delimiter != "," || csv.SkipRows != 0 || !csv.Header {
		t.Errorf("modelpoints.csv: %s %q skip %d header %v %s", csv.FileType, csv.Delimiter, csv.SkipRows, csv.Header, csv.Error)
	}
	if csv.Records != 29 || len(csv.Columns) != 21 || csv.Columns[2].Name != "sex" || !csv.Columns[3].Integer || !slices.Contains(csv.Columns[4].Dates, "YYYY-MM-DD") {
		t.Errorf("modelpoints.csv: %d records, columns %+v", csv.Records, csv.Columns[:5])
	}

	fw := sniff(disk, sniffReq{Path: "../../testdata/admin_extract_example.txt"})
	if fw.Error != "" || fw.FileType != "fixed_width" || fw.SkipRows != 2 || fw.Header || len(fw.Columns) != 0 {
		t.Errorf("admin extract: %s skip %d header %v, %d columns %s", fw.FileType, fw.SkipRows, fw.Header, len(fw.Columns), fw.Error)
	}
	// Breaks placed: columns by character.
	fw = sniff(disk, sniffReq{Path: "../../testdata/admin_extract_example.txt", Type: "fixed_width", Breaks: []int{18, 23, 25, 29}, Names: []string{"POLICY_NO", "PLAN", "SX"}})
	if fw.Records != 29 || len(fw.Columns) != 5 || fw.Columns[2].Name != "SX" || fw.Columns[3].Name != "Column 4" || fw.Columns[2].Start != 24 || fw.Columns[2].Length != 2 ||
		!reflect.DeepEqual(fw.Columns[2].Values, []string{"1", "2"}) || !fw.Columns[3].Integer {
		t.Errorf("admin extract with breaks: %d records, %+v", fw.Records, fw.Columns[:4])
	}

	sun := sniff(disk, sniffReq{Path: "../../testdata/inforce/sunset_preneed.txt"})
	if sun.Error != "" || sun.FileType != "delimited" || sun.Delimiter != "|" || sun.SkipRows != 1 || !sun.Header || sun.Records != 1000 {
		t.Fatalf("sunset: %s %q skip %d header %v, %d records %s", sun.FileType, sun.Delimiter, sun.SkipRows, sun.Header, sun.Records, sun.Error)
	}
	col := map[string]sniffColumn{}
	for _, c := range sun.Columns {
		col[c.Name] = c
	}
	if c := col["INSD_SEX"]; !reflect.DeepEqual(c.Values, []string{"1", "2"}) {
		t.Errorf("INSD_SEX's values: %v", c.Values)
	}
	if c := col["ISS_DT"]; !reflect.DeepEqual(c.Dates, []string{"MM/DD/YYYY"}) {
		t.Errorf("ISS_DT parses as %v", c.Dates)
	}
	if c := col["POLICY_NO"]; !c.Many || len(c.Samples) != 8 {
		t.Errorf("POLICY_NO: many %v, %d samples", c.Many, len(c.Samples))
	}
	if c := col["GRADED_SCHED"]; c.Blank < 0.3 || c.Many || len(c.Values) != 3 {
		t.Errorf("GRADED_SCHED: blank %.2f, values %v", c.Blank, c.Values)
	}
	// An override: no header.
	one, no := 1, false
	sun = sniff(disk, sniffReq{Path: "../../testdata/inforce/sunset_preneed.txt", SkipRows: &one, Header: &no})
	if sun.Header || sun.Records != 1001 || sun.Columns[0].Name != "Column 1" || sun.Guess["header"] != true {
		t.Errorf("sunset, no header: header %v, %d records, %q", sun.Header, sun.Records, sun.Columns[0].Name)
	}
}

// The suggestions: a column whose header is a field's name or one of its
// synonyms is suggested for it.
func TestLayoutSuggestions(t *testing.T) {
	cols := []sniffColumn{{Index: 0, Name: "POLICY_NO"}, {Index: 1, Name: "Cur Face Amt"}, {Index: 2, Name: "ISS_DT"}, {Index: 3, Name: "issue_age"}, {Index: 4, Name: "INSD_SEX"}, {Index: 5, Name: "NOTES"}}
	got := suggestColumns(projection.InforceCatalog(), cols)
	want := map[string]int{"id": 0, "face": 1, "issue_date": 2, "issue_age": 3, "sex": 4}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("suggestions %v, want %v", got, want)
	}
	for _, c := range projection.InforceCatalog().Fields {
		for _, s := range c.Aliases {
			if s != normHeader(s) {
				t.Errorf("%s: alias %q is not normalized", c.Name, s)
			}
		}
	}
}

// sunsetState is the Sunset extract's layout as the wizard's walk-through
// builds it.
func sunsetState() *layoutState {
	str := func(s string) *string { return &s }
	f := func(scale float64) *float64 { return &scale }
	yes := true
	col := func(c string) *specState { return &specState{Column: str(c)} }
	sex := col("INSD_SEX")
	sex.Values = map[string]string{"1": "M", "2": "F"}
	mode := col("PREM_MODE")
	mode.Values = map[string]string{"00": "single", "01": "annual", "02": "semiannual", "04": "quarterly", "12": "monthly"}
	date := col("ISS_DT")
	date.DateFormat = str("MM/DD/YYYY")
	growth := col("GROWTH_PCT")
	growth.Scale = f(0.01)
	// The return of premium switch and the graded schedule are attributes:
	// preneed's death benefit limit is in its inputs (SPEC_L2).
	return &layoutState{Name: "Sunset preneed extract", File: fileState{Type: "delimited", Delimiter: "|", Header: &yes, SkipRows: 1},
		Fields: map[string]*specState{"id": col("POLICY_NO"), "plan_code": col("PLAN_CD"), "sex": sex, "issue_age": col("ISS_AGE"), "issue_date": date,
			"face": col("CUR_FACE_AMT"), "face_growth": growth, "policy_count": col("POL_CNT"), "premium_mode": mode, "pay_years": col("PAY_YRS"),
			"modal_premium": col("MODAL_PREM")},
		Attributes: map[string]*specState{"rop_flag": col("ROP_IND"), "graded_schedule": col("GRADED_SCHED"), "state": col("STATE"), "channel": col("CHANNEL"), "assign": col("ASSIGN")}}
}

// readAll reads a file's records through a layout.
func readAll(t *testing.T, l *projection.InforceLayout, path, product string) []projection.ModelPoint {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	mps, err := projection.ReadInforce(f, l, product)
	if err != nil {
		t.Fatal(err)
	}
	return mps
}

// A new layout rendered from the Sunset walk-through's state loads to the
// hand-written layout's mappings and reads the same model points.
func TestLayoutRenderSunset(t *testing.T) {
	const sample = "../../testdata/inforce/sunset_preneed.txt"
	raw := renderLayout(sunsetState(), sample, []string{"AGENT_NO"}, time.Date(2026, 10, 17, 0, 0, 0, 0, time.UTC))
	if !strings.HasPrefix(string(raw), "# In-force layout for sunset_preneed.txt, set up in the GUI on 2026-10-17.\n") || !strings.Contains(string(raw), "  # not used: AGENT_NO\n") ||
		!strings.Contains(string(raw), `  sex:           {column: INSD_SEX, values: {"1": M, "2": F}}`) {
		t.Errorf("rendered:\n%s", raw)
	}
	built, err := projection.ParseInforceLayout(raw, "built")
	if err != nil {
		t.Fatalf("%v\n%s", err, raw)
	}
	hand, err := projection.LoadInforceLayout("../../testdata/inforce/sunset_preneed.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(built.Mappings(), hand.Mappings()) || !reflect.DeepEqual(built.Attributes(), hand.Attributes()) {
		t.Errorf("mappings differ:\n%+v\n%+v", built.Mappings(), hand.Mappings())
	}
	a, b := readAll(t, built, sample, projection.ProductPreneed), readAll(t, hand, sample, projection.ProductPreneed)
	if len(a) != 1000 || !reflect.DeepEqual(a, b) {
		t.Errorf("built reads %d records, hand-written %d, or they differ", len(a), len(b))
	}
	// The wizard opens the hand-written layout to the same state.
	handRaw, _ := os.ReadFile("../../testdata/inforce/sunset_preneed.yaml")
	st, err := fromYAML(handRaw, "hand")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(st, sunsetState()) {
		t.Errorf("opened state differs from the walk-through's")
	}
}

// Every shipped layout opens in the wizard, and saved unchanged is the
// same bytes; a change rewrites its key's line only.
func TestLayoutEditUnchanged(t *testing.T) {
	paths, _ := filepath.Glob("../../testdata/inforce/*.yaml")
	paths = append(paths, "../../testdata/inforce_attributes_layout.yaml", "../../testdata/examples_legacy/fia/inforce_layout.yaml", "../../testdata/examples_legacy/iul/inforce_layout.yaml")
	for _, p := range paths {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		st, err := fromYAML(raw, p)
		if err != nil {
			t.Errorf("%s does not open in the wizard: %v", p, err)
			continue
		}
		out, err := patchLayout(raw, p, jsonState(t, st))
		if err != nil {
			t.Errorf("%s: %v", p, err)
			continue
		}
		if string(out) != string(raw) {
			t.Errorf("%s saved unchanged differs:\n%q", p, lineDiff(raw, out))
		}
	}
	p := "../../testdata/inforce/admin_fixed_width_example.yaml"
	raw, _ := os.ReadFile(p)
	st, _ := fromYAML(raw, p)
	st.Fields["sex"].Values["3"] = "F"
	delete(st.Fields, "cohort")
	st.Attributes["home"] = &specState{Start: ptr(110), Length: ptr(12)}
	out, err := patchLayout(raw, p, st)
	if err != nil {
		t.Fatal(err)
	}
	if d := lineDiff(raw, out); !reflect.DeepEqual(d, []string{
		`+  sex:           {start: 24, length: 2, values: {"1": M, "2": F, "3": F}}`, "+attributes:", "+  home: {start: 110, length: 12}",
		`-  sex:           {start: 24, length: 2, values: {"1": M, "2": F}}`, "-  cohort:        {value: test}"}) {
		t.Errorf("changing sex, dropping cohort and adding an attribute changed:\n%s", strings.Join(d, "\n"))
	}
	if _, err := projection.ParseInforceLayout(out, p); err != nil {
		t.Error(err)
	}
}

// jsonState is a state as the page sends it back: through JSON.
func jsonState(t *testing.T, st *layoutState) *layoutState {
	t.Helper()
	b, err := json.Marshal(st)
	if err != nil {
		t.Fatal(err)
	}
	var out layoutState
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return &out
}

// lineDiff lists the lines b has that a has not (+), then the other way (-).
func lineDiff(a, b []byte) []string {
	as, bs := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	var out []string
	for _, l := range bs {
		if !slices.Contains(as, l) {
			out = append(out, "+"+l)
		}
	}
	for _, l := range as {
		if !slices.Contains(bs, l) {
			out = append(out, "-"+l)
		}
	}
	return out
}

// The preview reads the sample through the layout being built: a code the
// table lacks is a rejection naming its row and column; a loader error is
// placed at its step and field.
func TestLayoutPreview(t *testing.T) {
	const sample = "../../testdata/inforce/sunset_preneed.txt"
	st := sunsetState()
	ok := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductPreneed, st)
	if len(ok.Errors) != 0 || ok.Read != 1000 || ok.Accepted != 1000 || ok.Rejected != 0 || len(ok.Rows) != 20 || ok.Totals["policies"] != 1000 {
		t.Fatalf("sunset preview: %+v read %d accepted %d rejected %d rows %d totals %v", ok.Errors, ok.Read, ok.Accepted, ok.Rejected, len(ok.Rows), ok.Totals)
	}
	if r := ok.Rows[0]; r["id"] != "SML100000" || r["sex"] != "F" || r["premium_mode"] != "quarterly" || r["issue_date"] != "2021-03-22" || r["face_growth"] != "0.02" || r["state"] != "NM" {
		t.Errorf("first record as read: %v", r)
	}
	delete(st.Fields["sex"].Values, "2")
	bad := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductPreneed, st)
	if bad.Rejected == 0 || bad.Rejected != bad.ByField["sex"] || len(bad.Rejects) != 20 {
		t.Fatalf("unknown code: %d rejected, by field %v", bad.Rejected, bad.ByField)
	}
	if r := bad.Rejects[0]; r.Line != 3 || !reflect.DeepEqual(r.Fields, []string{"sex"}) || r.Columns["sex"] != "INSD_SEX" || r.Values["sex"] != "2" ||
		!strings.Contains(r.Reason, `"2" is not in its values table`) {
		t.Errorf("first rejection: %+v", r)
	}
	if bad.ByValue["sex"]["2"] != bad.Rejected {
		t.Errorf("unknown code: by value %v", bad.ByValue)
	}
	// A cross-field check names both its fields, and the code that set
	// them: graded's 0.50 mapped to N leaves its graded_pcts. On term, which
	// takes grading from the record (preneed's is in its inputs: SPEC_L2).
	st = sunsetState()
	ten := "10"
	graded := &specState{Column: ptr("GRADED_SCHED"), Values: map[string]string{"0.10/0.30": "Y", "0.25/0.50/0.75": "Y", "0.50": "N"}, Blank: ptr("N")}
	st.Fields["graded"], st.Fields["graded_pcts"] = graded, &specState{Column: ptr("GRADED_SCHED"), Separator: ptr("/")}
	st.Fields["coverage_years"] = &specState{Value: &ten}
	delete(st.Attributes, "graded_schedule")
	cross := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductTerm, st)
	if want := map[string]int{"graded": 154, "graded_pcts": 154}; cross.Rejected != 154 || !reflect.DeepEqual(cross.ByField, want) {
		t.Errorf("graded 0.50 as N: %d rejected, by field %v, want %v", cross.Rejected, cross.ByField, want)
	}
	if cross.ByValue["graded"]["0.50"] != 154 || cross.ValueReasons["graded"]["0.50"] != "graded is off, so graded_pcts must be blank" {
		t.Errorf("graded 0.50 as N: by value %v, reasons %v", cross.ByValue, cross.ValueReasons)
	}
	if r := cross.Rejects[0]; !reflect.DeepEqual(r.Columns, map[string]string{"graded": "GRADED_SCHED", "graded_pcts": "GRADED_SCHED"}) {
		t.Errorf("graded 0.50 as N, first rejection: %+v", r)
	}
	// A wrong date format: its rejections are the date field's.
	st = sunsetState()
	st.Fields["issue_date"].DateFormat = ptr("DD/MM/YYYY")
	dates := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductPreneed, st)
	if dates.ByField["issue_date"] == 0 {
		t.Errorf("a wrong date format: rejections by field %v", dates.ByField)
	}
	// Loader errors, placed.
	st = sunsetState()
	st.Fields["face_growth"].DateFormat = ptr("MM/DD/YYYY")
	delete(st.Fields, "policy_count")
	st.Attributes["face"] = &specState{Column: ptr("STATE")}
	errs := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductPreneed, st).Errors
	want := map[string]int{"face_growth": 4, "policy_count": 3, "face": 5}
	for _, e := range errs {
		if want[e.Field] != e.Step {
			t.Errorf("error %+v: want step %d", e, want[e.Field])
		}
		delete(want, e.Field)
	}
	if len(want) > 0 {
		t.Errorf("errors %+v miss %v", errs, want)
	}
	// A column the header lacks: not an error (the run reads the format,
	// the input blank); the preview says what it reads.
	st = sunsetState()
	st.Fields["face"].Column = ptr("FACE_AMT")
	p := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), sample, projection.ProductPreneed, st)
	if len(p.Errors) != 0 || len(p.Absent) != 1 || p.Absent[0] != (wizardAbsent{Name: "face", Heading: "FACE_AMT"}) {
		t.Errorf("a missing column: errors %+v, absent %+v", p.Errors, p.Absent)
	}
}

// Saving: a new layout is written whole and reads as the preview did; an
// existing file is not overwritten by a new one.
func TestLayoutSave(t *testing.T) {
	dir := t.TempDir()
	sample, _ := filepath.Abs("../../testdata/inforce/sunset_preneed.txt")
	req := saveLayoutReq{Path: filepath.Join(dir, "inforce", "sunset.yaml"), Sample: sample, Product: projection.ProductPreneed, Columns: sampleColumns(t, sample), Layout: sunsetState()}
	raw, err := layoutBytes(disk, req, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(string(raw), "  # not used: ROP_YRS, ROP_INT_PCT, AGENT_NO\n") { // the return of premium's term and rate: preneed's limit is in its inputs (SPEC_L2)
		t.Errorf("no closing comment:\n%s", raw)
	}
	if err := disk.Write(req.Path, raw); err != nil {
		t.Fatal(err)
	}
	if _, err := layoutBytes(disk, req, time.Now()); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a new layout over an existing file: %v", err)
	}
	req.Edit = true
	again, err := layoutBytes(disk, req, time.Now())
	if err != nil || string(again) != string(raw) {
		t.Errorf("editing it unchanged: %v\n%q", err, lineDiff(raw, again))
	}
	a := previewLayout(disk, projection.InforceCatalog(), raw, sample, req.Product, req.Layout)
	b := previewLayout(disk, projection.InforceCatalog(), renderLayout(req.Layout, sample, nil, time.Now()), sample, req.Product, req.Layout)
	if d := sameRead(a, b); d != "" {
		t.Error(d)
	}
}

// The wizard handles every key of the loader's layout file, or names it
// as Edit as text only: a new loader key fails this until someone decides.
func TestLayoutWizardCoversLoader(t *testing.T) {
	shape := reflect.TypeOf(projection.LayoutFileShape())
	keys := func(t reflect.Type) []string {
		for t.Kind() == reflect.Pointer || t.Kind() == reflect.Map {
			t = t.Elem()
		}
		var out []string
		for i := range t.NumField() {
			if k, _, _ := strings.Cut(t.Field(i).Tag.Get("yaml"), ","); k != "" && k != "-" { // "-": not a key (a field's rule list is its whole spec)
				out = append(out, k)
			}
		}
		return out
	}
	field := func(name string) reflect.Type {
		f, ok := shape.FieldByName(name)
		if !ok {
			t.Fatalf("layoutFile has no %s", name)
		}
		return f.Type
	}
	blocks := map[string][]string{"": keys(shape), "file": keys(field("File")), "field": keys(field("Fields")), "attribute": keys(field("Attributes"))}
	for block, ks := range blocks {
		for _, k := range ks {
			if !slices.Contains(wizardKeys[block], k) {
				t.Errorf("the loader's %s key %q is not in wizardKeys", block, k)
			}
		}
		for _, k := range wizardKeys[block] {
			if !slices.Contains(ks, k) {
				t.Errorf("wizardKeys' %s key %q is not the loader's", block, k)
			}
		}
	}
	// The state holds each wizard key (its JSON names are the YAML keys).
	state := map[string]reflect.Type{"": reflect.TypeOf(layoutState{}), "file": reflect.TypeOf(fileState{}), "field": reflect.TypeOf(specState{}), "attribute": reflect.TypeOf(specState{})}
	for block, ks := range wizardKeys {
		var have []string
		st := state[block]
		for i := range st.NumField() {
			k, _, _ := strings.Cut(st.Field(i).Tag.Get("json"), ",")
			have = append(have, k)
		}
		for _, k := range ks {
			if !slices.Contains(have, k) {
				t.Errorf("the wizard's state has no %s key %q", block, k)
			}
		}
	}
}

// The closing "not used" comment lists exactly the sample's columns no
// field, code table or attribute reads, worked out from the file written:
// a new layout, and an existing one whose comment an edit makes stale
// (an earlier Sunset layout listed BEN_GROWTH_PCT and PREM_PAY_YRS, mapped
// to face_growth, with a scale, and pay_years, after an edit).
func TestLayoutUnusedColumns(t *testing.T) {
	dir := t.TempDir()
	raw, err := os.ReadFile("../../testdata/inforce/sunset_preneed.txt")
	if err != nil {
		t.Fatal(err)
	}
	sample := filepath.Join(dir, "sunset_owner.txt")
	text := strings.Replace(strings.Replace(string(raw), "|GROWTH_PCT|", "|BEN_GROWTH_PCT|", 1), "|PAY_YRS|", "|PREM_PAY_YRS|", 1)
	os.WriteFile(sample, []byte(text), 0o644)
	cols := sampleColumns(t, sample)
	owner := func() *layoutState {
		st := sunsetState()
		ben, prem := "BEN_GROWTH_PCT", "PREM_PAY_YRS"
		st.Fields["face_growth"].Column = &ben
		st.Fields["pay_years"].Column = &prem
		return st
	}
	notUsed := func(raw []byte) string {
		for _, l := range strings.Split(string(raw), "\n") {
			if _, after, ok := strings.Cut(l, "# not used: "); ok {
				return after
			}
		}
		return ""
	}

	req := saveLayoutReq{Path: filepath.Join(dir, "inforce", "sunset.yaml"), Sample: sample, Product: projection.ProductPreneed, Columns: cols, Layout: owner()}
	out, err := layoutBytes(disk, req, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	// ROP_YRS and ROP_INT_PCT: preneed's death benefit limit is in its
	// inputs (SPEC_L2).
	if got := notUsed(out); got != "ROP_YRS, ROP_INT_PCT, AGENT_NO" {
		t.Errorf("new layout: not used %q, want ROP_YRS, ROP_INT_PCT, AGENT_NO\n%s", got, out)
	}
	delete(req.Layout.Attributes, "assign")
	if out, _ := layoutBytes(disk, req, time.Now()); notUsed(out) != "ROP_YRS, ROP_INT_PCT, ASSIGN, AGENT_NO" {
		t.Errorf("without assign: not used %q", notUsed(out))
	}

	// The first save before the two were mapped, then an edit mapping them.
	first := owner()
	delete(first.Fields, "face_growth")
	delete(first.Fields, "pay_years")
	disk.Write(req.Path, renderLayout(first, sample, []string{"BEN_GROWTH_PCT", "PREM_PAY_YRS", "AGENT_NO"}, time.Now()))
	edit := saveLayoutReq{Path: req.Path, Edit: true, Sample: sample, Product: projection.ProductPreneed, Columns: cols, Layout: owner()}
	out, err = layoutBytes(disk, edit, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if got := notUsed(out); got != "ROP_YRS, ROP_INT_PCT, AGENT_NO" {
		t.Errorf("edited layout: not used %q, want ROP_YRS, ROP_INT_PCT, AGENT_NO\n%s", got, out)
	}
	// Every column read: the comment goes.
	edit.Layout.Attributes["agent"] = &specState{Column: ptr("agent_no")}
	edit.Layout.Attributes["rop_term"], edit.Layout.Attributes["rop_rate"] = &specState{Column: ptr("ROP_YRS")}, &specState{Column: ptr("ROP_INT_PCT")}
	if out, _ := layoutBytes(disk, edit, time.Now()); strings.Contains(string(out), "not used") {
		t.Errorf("every column read, still a comment:\n%s", out)
	}

	// By position, and fixed width by characters.
	byPos := &layoutState{Fields: map[string]*specState{"id": {Position: ptr(1)}, "face": {Position: ptr(3)}}, Attributes: map[string]*specState{}}
	if got := unusedColumns(byPos, []layoutColumn{{Name: "Column 1"}, {Name: "Column 2"}, {Name: "Column 3"}}); !slices.Equal(got, []string{"Column 2"}) {
		t.Errorf("by position: %v", got)
	}
	fixed := &layoutState{Fields: map[string]*specState{"id": {Start: ptr(1), Length: ptr(10)}, "face": {Start: ptr(16), Length: ptr(8)}}, Attributes: map[string]*specState{"state": {Value: ptr("NM")}}}
	got := unusedColumns(fixed, []layoutColumn{{Name: "Column 1", Start: 1, Length: 10}, {Name: "PLAN", Start: 11, Length: 5}, {Name: "Column 3", Start: 16, Length: 8}})
	if !slices.Equal(got, []string{"characters 11-15 (PLAN)"}) {
		t.Errorf("fixed width: %v", got)
	}
}

func ptr[T any](v T) *T { return &v }

// sampleColumns are a sample's columns as the page sends them on a save.
func sampleColumns(t *testing.T, path string) []layoutColumn {
	t.Helper()
	sn := sniff(disk, sniffReq{Path: path})
	if sn.Error != "" {
		t.Fatal(sn.Error)
	}
	var cols []layoutColumn
	for _, c := range sn.Columns {
		cols = append(cols, layoutColumn{Name: c.Name, Start: c.Start, Length: c.Length})
	}
	return cols
}

// The wizard asks each product's layout only for fields the product reads
// from the file: every field it lists as needed is one TakesLayoutField
// accepts, and FDA (whose face is a constant) is not asked for face. Each
// product's needed fields are logged (go test -v).
func TestWizardNeededFields(t *testing.T) {
	fields := wizardFields(projection.InforceCatalog())
	for _, p := range projection.ProductTypes {
		var needed []string
		for _, f := range fields {
			if !slices.Contains(f.Needed, p) {
				continue
			}
			needed = append(needed, f.Name)
			if !projection.TakesLayoutField(p, f.Name) {
				t.Errorf("%s: the wizard asks for %s, which the product does not take", p, f.Name)
			}
		}
		// None at all is fine: every field a product needs has a blank
		// meaning (decided 2026-11-05).
		t.Logf("%s needs %s", p, strings.Join(needed, ", "))
	}
	for _, f := range fields {
		if f.Name == "face" && slices.Contains(f.Needed, "fda") {
			t.Error("fda: face is needed")
		}
		if f.Name == "id" && len(f.Needed) != 0 {
			t.Errorf("id is needed by %v: it is optional (unmapped, each policy is named R and its row number)", f.Needed)
		}
	}
}

// The fields step 3 lists under "Other fields": the characteristics the
// assumptions may vary by that no product needs or owns, and nothing else.
func TestWizardOtherFields(t *testing.T) {
	var other []string
	for _, f := range wizardFields(projection.InforceCatalog()) {
		if f.Other {
			other = append(other, f.Name)
		}
	}
	if want := []string{"plan_code", "uw_class", "smoker", "cohort"}; !slices.Equal(other, want) {
		t.Errorf("other fields %v, want %v", other, want)
	}
}

// The wizard asks a product's layout for the fields the product needs
// (projection.NeedsField) and offers the rest it reads: an FDA's Needed
// list is what an annuity extract holds, its count and mode optional with
// the product's default in words, pay_years not offered; preneed's lists
// are as they were before needs were declared per product (frozen from
// c80c896).
func TestWizardFieldsByProduct(t *testing.T) {
	lists := func(product string) (needed, offered []string, by map[string]wizardField) {
		by = map[string]wizardField{}
		for _, f := range wizardFields(projection.InforceCatalog()) {
			by[f.Name] = f
			if slices.Contains(f.Needed, product) {
				needed = append(needed, f.Name)
			}
			if slices.Contains(f.Products, product) {
				offered = append(offered, f.Name)
			}
		}
		return
	}
	needed, offered, by := lists(projection.ProductPreneed)
	// A needed field with a blank meaning runs at it (UI02_2a): not asked;
	// sex, issue age and issue date too (male, 0, 2000-01-01).
	if len(needed) != 0 {
		t.Errorf("preneed needed %v, want none", needed)
	}
	// No return of premium or grading fields: preneed's death benefit limit
	// is in its inputs (SPEC_L2).
	if want := []string{"id", "plan_code", "sex", "issue_age", "issue_date", "face", "face_growth", "policy_count", "premium_mode", "pay_years", "modal_premium",
		"coverage_years", "coverage_to_age", "uw_class", "smoker", "cohort", "treaty",
		"dividend_option", "pua_face", "dividend_accumulations", "premium_credit", "riders", "rider_amounts", "rider_life_sex", "rider_life_issue_age",
		"modal_premium_by_policy_year", "loan_balance", "loan_rate", "commission_paid", "premiums_paid", "face_change_policy_year", "face_before_change", "block",
		"eti_amount", "eti_expiry_month", "eti_endowment", "premium_credit_held", "premium_face"}; !slices.Equal(offered, want) {
		t.Errorf("preneed offered %v, want %v", offered, want)
	}
	for _, p := range []string{projection.ProductFDA, projection.ProductFIA} {
		needed, offered, _ := lists(p)
		// A blank account value is 0, blank strategies a fixed bucket.
		if len(needed) != 0 {
			t.Errorf("%s needed %v, want none", p, needed)
		}
		if slices.Contains(offered, "pay_years") || slices.Contains(offered, "face") || !slices.Contains(offered, "policy_count") || !slices.Contains(offered, "modal_premium") {
			t.Errorf("%s offered %v", p, offered)
		}
		if !slices.Contains(by["pay_years"].Hidden, p) {
			t.Errorf("%s: pay_years hidden for %v", p, by["pay_years"].Hidden)
		}
	}
	// Every product's blank policies per record is 1 (UI02_2a).
	if d := by["policy_count"].Defaults; d[projection.ProductFDA] != "1 policy per record" || d[projection.ProductPreneed] != "1 policy per record" {
		t.Errorf("policy_count defaults %v", d)
	}
	if d := by["premium_mode"].Defaults; d[projection.ProductFIA] != "single premium" {
		t.Errorf("premium_mode defaults %v", d)
	}
}

// The preview of a layout that leaves out a field the product needs reads
// every row at the field's blank meaning (an FDA's account value: 0;
// UI02_2a): no error.
func TestLayoutPreviewNeeds(t *testing.T) {
	td, _ := filepath.Abs("../../testdata")
	raw, err := os.ReadFile(filepath.Join(td, "inforce", "actuarigo_fda.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	stripped := strings.Replace(string(raw), "  account_value:      {column: account_value}\n", "", 1)
	out := previewLayout(disk, projection.InforceCatalog(), []byte(stripped), filepath.Join(td, "inforce", "fda_e2e.csv"), projection.ProductFDA, nil)
	if len(out.Errors) != 0 || out.Read == 0 {
		t.Errorf("errors %+v, %d read", out.Errors, out.Read)
	}
	full := previewLayout(disk, projection.InforceCatalog(), raw, filepath.Join(td, "inforce", "fda_e2e.csv"), projection.ProductFDA, nil)
	if len(full.Errors) != 0 || full.Accepted == 0 || full.Rejected != 0 {
		t.Errorf("full layout: errors %+v, %d accepted, %d rejected", full.Errors, full.Accepted, full.Rejected)
	}
}

// A term layout mapping neither coverage_years nor coverage_to_age is not
// told anything: a term record with no cover end runs to age 121 (its
// blank, UI02_2a).
func TestWizardTermNeedsCoverEnd(t *testing.T) {
	const sample = "../../testdata/inforce/sunset_preneed.txt"
	st := sunsetState()
	delete(st.Fields, "coverage_years")
	delete(st.Fields, "coverage_to_age")
	errs := previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), "", projection.ProductTerm, st).Errors
	for _, e := range errs {
		if strings.Contains(e.Message, "cover end") || strings.Contains(e.Message, "whole life") {
			t.Errorf("cover end error %+v", e)
		}
	}
	st.Fields["coverage_to_age"] = &specState{Value: ptr("65")}
	for _, e := range previewLayout(disk, projection.InforceCatalog(), renderLayout(st, sample, nil, time.Now()), "", projection.ProductTerm, st).Errors {
		if strings.Contains(e.Message, "run as whole life") {
			t.Errorf("coverage_to_age mapped: %+v", e)
		}
	}
}

// A layout reading a list from several columns, a constant list and
// leave_out opens in the wizard and keeps them: saved unchanged it is the
// same bytes, and a change to another field leaves them as they were; a
// field so read, rewritten, reads the same.
func TestLayoutEditKeepsColumns(t *testing.T) {
	const p = "pairs.yaml"
	raw := []byte(`name: pairs
file: {type: delimited, header: true}
fields:
  id: {column: id}
  plan_code: {value: FIA7}
  sex: {column: sex}
  issue_age: {value: 60}
  issue_date: {value: 2024-03-15}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 100000}
  face: {value: 0}
  strategies:
    columns: [STRAT1_DESC, STRAT2_DESC]
    values:
      FIXED ACCOUNT: FIXED
      S&P 500 ANNUAL PTP CAP: SP500_CAP
    leave_out: [S&P 500 2YR PTP PAR]
  strategy_values: {columns: [STRAT1_AMT, STRAT2_AMT]}
  strategy_current_rates: {value: ["", ""]}
`)
	st, err := fromYAML(raw, p)
	if err != nil {
		t.Fatal(err)
	}
	out, err := patchLayout(raw, p, jsonState(t, st))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(raw) {
		t.Errorf("saved unchanged differs:\n%q", lineDiff(raw, out))
	}
	st = jsonState(t, st)
	st.Fields["sex"].Values = map[string]string{"1": "M", "2": "F"}
	out, err = patchLayout(raw, p, st)
	if err != nil {
		t.Fatal(err)
	}
	if d := lineDiff(raw, out); len(d) != 2 || !strings.HasPrefix(d[0], "+  sex:") {
		t.Errorf("changing sex changed:\n%s", strings.Join(d, "\n"))
	}
	want, err := projection.ParseInforceLayout(raw, p)
	if err != nil {
		t.Fatal(err)
	}
	// Rendered whole, the layout reads the lists as the file has them.
	got, err := projection.ParseInforceLayout(renderLayout(st, "", nil, time.Now()), p)
	if err != nil {
		t.Fatal(err)
	}
	mappings := func(l *projection.InforceLayout) map[string]projection.FieldMapping {
		out := map[string]projection.FieldMapping{}
		for _, m := range l.Mappings() {
			out[m.Field] = m
		}
		return out
	}
	gm, wm := mappings(got), mappings(want)
	for _, name := range []string{"strategies", "strategy_values", "strategy_current_rates"} {
		if !reflect.DeepEqual(gm[name], wm[name]) {
			t.Errorf("%s rendered: %+v, want %+v", name, gm[name], wm[name])
		}
	}
	if s := mappingSource(wm["strategies"]); s != `columns "STRAT1_DESC", "STRAT2_DESC"` {
		t.Errorf("strategies' source: %s", s)
	}
	if !wm["strategies"].Multi() || strings.Join(wm["strategies"].LeaveOut, ",") != "S&P 500 2YR PTP PAR" {
		t.Errorf("strategies: %+v", wm["strategies"])
	}
	// The columns a list reads are used.
	var cols []layoutColumn
	for _, n := range []string{"id", "sex", "STRAT1_DESC", "strat2_desc", "STRAT1_AMT", "STRAT2_AMT", "STRAT3_DESC"} {
		cols = append(cols, layoutColumn{Name: n})
	}
	if got := unusedColumns(st, cols); !reflect.DeepEqual(got, []string{"STRAT3_DESC"}) {
		t.Errorf("unused columns %v, want STRAT3_DESC", got)
	}
}

// A layout's defaults_confirmed and an attribute's kind open in the wizard,
// save unchanged as the same bytes, and are written (a new layout, a
// changed one) as the loader reads them.
func TestLayoutDefaultsConfirmedAndKind(t *testing.T) {
	p := "../../testdata/inforce_attributes_layout.yaml"
	base, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	raw := []byte(strings.Replace(string(base), "  mort_adj:   {column: MortAdj}", "  mort_adj:   {column: MortAdj, kind: number}", 1) + "\ndefaults_confirmed: [rop, graded]\n")
	st, err := fromYAML(raw, p)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(st.DefaultsConfirmed, []string{"rop", "graded"}) || st.Attributes["mort_adj"].Kind == nil || *st.Attributes["mort_adj"].Kind != "number" {
		t.Fatalf("state %+v", st)
	}
	out, err := patchLayout(raw, p, jsonState(t, st))
	if err != nil {
		t.Fatal(err)
	}
	if string(out) != string(raw) {
		t.Errorf("saved unchanged differs:\n%q", lineDiff(raw, out))
	}
	st.DefaultsConfirmed = append(st.DefaultsConfirmed, "cohort")
	if out, err = patchLayout(raw, p, st); err != nil {
		t.Fatal(err)
	}
	if d := lineDiff(raw, out); !reflect.DeepEqual(d, []string{"+defaults_confirmed: [rop, graded, cohort]", "-defaults_confirmed: [rop, graded]"}) {
		t.Errorf("adding a confirmed default changed:\n%s", strings.Join(d, "\n"))
	}
	for _, b := range [][]byte{out, renderLayout(st, "", nil, time.Now())} {
		l, err := projection.ParseInforceLayout(b, p)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(l.DefaultsConfirmed(), []string{"rop", "graded", "cohort"}) || !slices.Equal(l.NumberAttributes(), []string{"mort_adj"}) {
			t.Errorf("read back: %v, %v\n%s", l.DefaultsConfirmed(), l.NumberAttributes(), b)
		}
	}
}
