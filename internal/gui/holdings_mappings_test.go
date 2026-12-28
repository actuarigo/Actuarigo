package gui

// Walk finding 97: a holdings mapping given by a Table or by Varies by
// rules (the class's file format, from_table or a rule list in place of a
// column) reaches every holding, as the same values in a column do. The
// grid sets each field the finding names, on each class it names, to each
// source the mapping offers through the page's own save (POST
// /api/layouts/save, after GET /api/layouts/open as formatwrite.js does),
// reopens it (GET /api/layouts/open, GET /api/asset-classes/summary),
// reads the portfolio as a run does (assets.LoadPool through
// loadPortfolioAlone) and compares every holding with the portfolio read
// with the same values given by a column. go test -v prints the grid.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// hmClass is one class of the holdings mappings fixture
// (testdata/holdings_mappings): its name, format, holdings file, and each
// group's rating (the holdings field the rating rules vary by).
type hmClass struct {
	name, format, file string
	ratings            [5]string
}

var hmClasses = map[string]hmClass{
	"Bonds":                     {"Bonds", "formats/bonds.yaml", "bonds.csv", [5]string{"AAA", "AA", "A", "BBB", "BB"}},
	"ABS":                       {"ABS", "formats/abs.yaml", "abs.csv", [5]string{"AAA", "AA", "A", "BBB", "BB"}},
	"Commercial mortgage loans": {"Commercial mortgage loans", "formats/mortgages.yaml", "mortgages.csv", [5]string{"CM1", "CM2", "CM3", "CM4", "CM5"}},
	"External cash flows":       {"External", "formats/external.yaml", "external.csv", [5]string{"AAA", "AA", "A", "BBB", "BB"}},
}

// hmField is one holdings mapping of the finding: its class, its label on
// the page, its catalog field, a value for each group (G1 to G5) and one
// value every holding accepts (Value, and the rules' Everyone else).
type hmField struct {
	class, label, field string
	groups              [5]string
	any                 string
}

// hmFields are the finding's fields: Bonds 12, ABS 17, Commercial mortgage
// loans 9, External cash flows 2; and the bonds' and ABS's dates (ACT-170).
var hmFields = []hmField{
	{"Bonds", "Par amount", "par", [5]string{"1050000", "1080000", "1110000", "1140000", "1170000"}, "1000000"},
	{"Bonds", "Rating", "rating", [5]string{"AA", "A", "BBB", "BB", "AAA"}, "A"},
	{"Bonds", "Sector", "asset_class", [5]string{"corporate", "private", "municipal", "agency", "treasury"}, "corporate"},
	{"Bonds", "Segment", "segment", [5]string{"s1", "s2", "s3", "s4", "s5"}, "core"},
	{"Bonds", "Principal › Amount is", "sink_basis", [5]string{"original_par_share", "original_par_share", "original_par_share", "original_par_share", "amount"}, "original_par_share"},
	{"Bonds", "Calls › Call price", "call_price", [5]string{"1", "1.01", "1.02", "1.03", "1.04"}, "1.02"},
	{"Bonds", "Coupons a year", "frequency", [5]string{"1", "2", "4", "12", "2"}, "4"},
	{"Bonds", "Sink amount", "sink_amount", [5]string{"0.04", "0.045", "0.055", "0.06", "0.07"}, "0.05"},
	{"Bonds", "Original par", "original_par", [5]string{"1100000", "1200000", "1300000", "1400000", "1500000"}, "1250000"},
	{"Bonds", "Rate cap", "cap", [5]string{"0.07", "0.075", "0.08", "0.085", "0.09"}, "0.08"},
	{"Bonds", "Sinks a year", "sink_frequency", [5]string{"1", "2", "4", "1", "2"}, "1"},
	{"Bonds", "Rate floor", "floor", [5]string{"0.005", "0.01", "0.015", "0.02", "0.025"}, "0.01"},
	{"Bonds", "Calls › Call date", "call_date", [5]string{"2028-06-30", "2029-06-30", "2031-06-30", "2032-06-30", "2033-06-30"}, "2030-12-31"},
	{"Bonds", "Maturity date", "maturity_date", [5]string{"2033-06-30", "2034-06-30", "2035-06-30", "2037-06-30", "2038-06-30"}, "2036-12-31"},
	{"Bonds", "Sinking fund start date", "sink_start_date", [5]string{"2027-06-30", "2029-06-30", "2030-06-30", "2031-06-30", "2032-06-30"}, "2028-12-31"},

	{"ABS", "Book value", "book_value", [5]string{"480000", "485000", "490000", "495000", "500000"}, "490000"},
	{"ABS", "Current face", "par", [5]string{"510000", "520000", "530000", "540000", "550000"}, "500000"},
	{"ABS", "Market value", "market_value", [5]string{"490000", "495000", "500000", "505000", "510000"}, "495000"},
	{"ABS", "Accrued interest", "accrued_interest", [5]string{"500", "1000", "1500", "2000", "2500"}, "1200"},
	{"ABS", "Collateral", "collateral", [5]string{"student", "auto", "card", "other", "equipment"}, "student"},
	{"ABS", "Coupon cap", "cap", [5]string{"0.07", "0.075", "0.08", "0.083", "0.09"}, "0.083"},
	{"ABS", "Own default rate", "default_rate", [5]string{"0.001", "0.002", "0.003", "0.004", "0.005"}, "0.0025"},
	{"ABS", "Coupon floor", "floor", [5]string{"0.001", "0.002", "0.003", "0.004", "0.005"}, "0.0015"},
	{"ABS", "Coupon rate", "coupon_rate", [5]string{"0.04", "0.045", "0.05", "0.055", "0.06"}, "0.042"},
	{"ABS", "Rating", "rating", [5]string{"AA", "A", "BBB", "BB", "AAA"}, "A"},
	{"ABS", "Segment", "segment", [5]string{"s1", "s2", "s3", "s4", "s5"}, "core"},
	{"ABS", "Index tenor", "index", [5]string{"3m", "1y", "5y", "3m", "1y"}, "3m"},
	{"ABS", "Payments a year", "frequency", [5]string{"1", "2", "4", "12", "4"}, "12"},
	{"ABS", "Sector", "asset_class", [5]string{"abs", "corporate", "private", "other", "clo"}, "abs"},
	{"ABS", "Statement schedule", "statement_schedule", [5]string{"D", "BA", "D", "BA", "D"}, "D"},
	{"ABS", "Rate type", "coupon_type", [5]string{"float", "float", "float", "float", "fixed"}, "float"},
	{"ABS", "Window start date", "window_start_date", [5]string{"2026-07-31", "2027-04-30", "2027-07-31", "2027-10-31", "2028-01-31"}, "2026-12-31"},
	{"ABS", "Window end date", "window_end_date", [5]string{"2028-01-31", "2028-07-31", "2029-07-31", "2030-01-31", "2030-07-31"}, "2029-12-31"},
	{"ABS", "Legal final date", "legal_final_date", [5]string{"2033-01-31", "2034-01-31", "2035-01-31", "2036-01-31", "2037-01-31"}, "2032-12-31"},
	{"ABS", "Spread", "spread", [5]string{"0.01", "0.011", "0.013", "0.014", "0.015"}, "0.012"},

	{"Commercial mortgage loans", "Outstanding balance", "par", [5]string{"2100000", "2200000", "2300000", "2400000", "2500000"}, "2000000"},
	{"Commercial mortgage loans", "Penalty", "penalty_type", [5]string{"yield_maintenance", "none", "defeasance", "yield_maintenance", "none"}, "yield_maintenance"},
	{"Commercial mortgage loans", "Amortization months", "amortization_months", [5]string{"240", "300", "360", "180", "120"}, "360"},
	{"Commercial mortgage loans", "Interest-only months", "io_months", [5]string{"6", "12", "24", "36", "0"}, "12"},
	{"Commercial mortgage loans", "Payments a year", "payment_frequency", [5]string{"12", "4", "2", "1", "12"}, "12"},
	{"Commercial mortgage loans", "Debt service coverage", "dscr", [5]string{"1.2", "1.3", "1.4", "1.6", "1.7"}, "1.25"},
	{"Commercial mortgage loans", "Loan to value", "ltv", [5]string{"0.5", "0.55", "0.65", "0.7", "0.75"}, "0.62"},
	{"Commercial mortgage loans", "Property type", "property_type", [5]string{"multifamily", "retail", "industrial", "hotel", "mixed_use"}, "retail"},
	{"Commercial mortgage loans", "Note rate", "coupon_rate", [5]string{"0.05", "0.055", "0.06", "0.065", "0.07"}, "0.052"},

	{"External cash flows", "Vendor duration", "vendor_duration", [5]string{"3", "4", "5", "6", "7"}, "4.5"},
	{"External cash flows", "Apply defaults", "apply_defaults", [5]string{"Y", "N", "Y", "N", "Y"}, "N"},
}

// The sources a holdings mapping offers: its column, one value, a table
// keyed by the group, three rules (two groups and Everyone else), five
// rules (four groups and Everyone else, which G5's holdings take), and
// five rules by the holdings field rating with Everyone else.
const (
	hmColumn  = "column"
	hmValue   = "value"
	hmTable   = "table"
	hmRules3  = "rules (3)"
	hmRules5  = "rules (4) + everyone else"
	hmRatings = "rules by rating"
)

var hmSources = []string{hmColumn, hmValue, hmTable, hmRules3, hmRules5, hmRatings}

// number reports whether the field's values are numbers (written as
// numbers in rules, as the page writes them), not words or dates.
func (f hmField) number() bool {
	return !slices.Contains([]string{"rating", "asset_class", "segment", "sink_basis", "collateral", "index", "statement_schedule", "coupon_type", "penalty_type", "property_type", "apply_defaults"}, f.field) && !strings.HasSuffix(f.field, "_date")
}

func (f hmField) ruleValue(s string) any {
	if f.number() {
		var x float64
		fmt.Sscan(s, &x)
		return x
	}
	return s
}

// value is the value source s gives a holding of group g (0 to 4); ok
// false for the column, whose values are the file's.
func (f hmField) value(s string, g int) (string, bool) {
	switch s {
	case hmColumn:
		return "", false
	case hmValue:
		return f.any, true
	case hmRules3:
		if g < 2 {
			return f.groups[g], true
		}
		return f.any, true
	case hmRules5:
		if g < 4 {
			return f.groups[g], true
		}
		return f.any, true // G5 has no rule: Everyone else
	}
	return f.groups[g], true
}

// spec is the source's mapping as the page saves it; table is the table's
// path relative to the format.
func (f hmField) spec(s string, c hmClass, table string) *specState {
	switch s {
	case hmColumn:
		col := f.field
		return &specState{Column: &col}
	case hmValue:
		v := f.any
		return &specState{Value: &v}
	case hmTable:
		return &specState{FromTable: &table}
	}
	var rules []any
	n := 5
	if s == hmRules5 {
		n = 4 // G5 left to Everyone else
	}
	if s == hmRules3 {
		n = 2
	}
	for g := range n {
		key, at := "grp", fmt.Sprintf("G%d", g+1)
		if s == hmRatings {
			key, at = "rating", c.ratings[g]
		}
		rules = append(rules, map[string]any{key: at, "value": f.ruleValue(f.groups[g])})
	}
	return &specState{Rules: append(rules, map[string]any{"value": f.ruleValue(f.any)})}
}

// hmFolder is the folder hmModel copies the fixture to, under a temporary
// one (eachFolder sets it).
var hmFolder = "holdings_mappings"

// eachFolder runs f with the model in a folder whose path has no space,
// and in one whose path has spaces ("My Models/holdings mappings").
func eachFolder(t *testing.T, f func(t *testing.T)) {
	for _, d := range []string{"holdings_mappings", "My Models/holdings mappings"} {
		t.Run(d, func(t *testing.T) {
			hmFolder = d
			defer func() { hmFolder = "holdings_mappings" }()
			f(t)
		})
	}
}

// hmModel is a server open on a copy of testdata/holdings_mappings, and
// the copy's folder.
func hmModel(t *testing.T) (*Server, string) {
	t.Helper()
	dir := filepath.Join(t.TempDir(), hmFolder)
	if err := os.CopyFS(dir, os.DirFS("../../testdata/holdings_mappings")); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(dir, "run.yaml")
	if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out"}); err != nil {
		t.Fatal(err)
	}
	s, err := New("", Options{})
	if err != nil {
		t.Fatal(err)
	}
	s.prefs.RunFile = run
	return s, dir
}

// hmAPI sends one request through the server's routes and decodes its
// answer into out; a status other than 200 fails the test.
func hmAPI(t *testing.T, s *Server, method, path string, body, out any) {
	t.Helper()
	rec := s.call(method, path, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
	if out != nil {
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s %s: %v", method, path, err)
		}
	}
}

// hmSave sets field to spec in the format at path through the page's save
// (open, edit, save), the holdings file the sample.
func hmSave(t *testing.T, s *Server, path, sample, field string, spec *specState) {
	t.Helper()
	var opened struct {
		Layout *layoutState `json:"layout"`
	}
	hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(path), nil, &opened)
	opened.Layout.Fields[field] = spec
	hmAPI(t, s, http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: path, Edit: true, Sample: sample, Layout: opened.Layout, RestoreColumns: true}, nil)
}

// hmReopen reads field's mapping back as the page does, and says how it
// differs from want ("" when it reads back as saved): the format's spec,
// and the class summary's source.
// first, when not "", is the value the class's pages must show for the
// file's first holding (the summary's first record).
func hmReopen(t *testing.T, s *Server, path, class, field string, want *specState, first string, number bool) string {
	t.Helper()
	var opened struct {
		Layout *layoutState `json:"layout"`
	}
	hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(path), nil, &opened)
	if got := opened.Layout.Fields[field]; got == nil || renderSpec(got) != renderSpec(want) {
		return fmt.Sprintf("reopened as %v, saved %s", got, renderSpec(want))
	}
	var sum struct {
		Mapped map[string]map[string]any `json:"mapped"`
		First  map[string][]string       `json:"first"`
	}
	hmAPI(t, s, http.MethodGet, "/api/asset-classes/summary?name="+url.QueryEscape(class), nil, &sum)
	mp := sum.Mapped[field]
	key := map[bool]string{true: "rules", false: ""}[want.Rules != nil]
	switch {
	case want.FromTable != nil:
		key = "table"
	case want.Value != nil:
		key = "value"
	case want.Column != nil:
		key = "columns"
	}
	if mp == nil || mp[key] == nil {
		return fmt.Sprintf("the class summary reads it as %v, want its %s", mp, key)
	}
	if first != "" {
		got := ""
		if v := sum.First[field]; len(v) > 0 {
			got = v[0]
		}
		same := got == first
		if number {
			var a, b float64
			_, e1 := fmt.Sscan(got, &a)
			_, e2 := fmt.Sscan(first, &b)
			same = e1 == nil && e2 == nil && a == b
		}
		if !same {
			return fmt.Sprintf("the class's pages show %q for the first holding, want %q", got, first)
		}
	}
	return ""
}

// hmHoldings reads the model's portfolio as a run does (the Holdings
// page's read, assets.LoadPool undated): its holdings, or why it did not
// load.
func hmHoldings(t *testing.T, s *Server) ([]assets.Bond, string) {
	t.Helper()
	read, err := s.readHoldings("mapped")
	if err != nil {
		t.Fatal(err)
	}
	if read.Problem != "" {
		return nil, read.Problem
	}
	return read.Config.Bonds, ""
}

// hmGroup is each holding's group (0 to 4) in the class's file, by row.
func hmGroups(t *testing.T, body []byte) []int {
	t.Helper()
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	head := strings.Split(lines[0], ",")
	at := slices.Index(head, "grp")
	var out []int
	for _, l := range lines[1:] {
		g := strings.Split(l, ",")[at]
		out = append(out, int(g[1]-'1'))
	}
	return out
}

// withColumn is the holdings file body with a column EXPECTED holding
// each row's value.
func withColumn(body []byte, vals []string) []byte {
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	var b strings.Builder
	b.WriteString(lines[0] + ",EXPECTED\n")
	for i, l := range lines[1:] {
		b.WriteString(l + "," + vals[i] + "\n")
	}
	return []byte(b.String())
}

// hmReference reads the portfolio with field's values given by a column:
// a second copy of the model whose class file has them in EXPECTED,
// mapped by the format; vals nil reads the model's own files.
func hmReference(t *testing.T, ref *Server, refDir string, c hmClass, field string, vals []string) ([]assets.Bond, string) {
	t.Helper()
	file, format := filepath.Join(refDir, c.file), filepath.Join(refDir, c.format)
	body, _ := os.ReadFile(file)
	layoutRaw, _ := os.ReadFile(format)
	defer func() {
		os.WriteFile(file, body, 0o644)
		os.WriteFile(format, layoutRaw, 0o644)
	}()
	if vals != nil {
		os.WriteFile(file, withColumn(body, vals), 0o644)
		col := "EXPECTED"
		hmSave(t, ref, format, file, field, &specState{Column: &col})
	}
	return hmHoldings(t, ref)
}

// hmDiff says how two portfolio reads differ, holding by holding ("" when
// they are the same).
func hmDiff(got, want []assets.Bond, gotErr, wantErr string) string {
	switch {
	case gotErr != "" || wantErr != "":
		if gotErr == wantErr {
			return ""
		}
		return fmt.Sprintf("load: %q, by a column: %q", gotErr, wantErr)
	case len(got) != len(want):
		return fmt.Sprintf("%d holdings, by a column %d", len(got), len(want))
	}
	for i := range got {
		if !reflect.DeepEqual(got[i], want[i]) {
			return fmt.Sprintf("holding %s differs from the one read by a column", got[i].ID)
		}
	}
	return ""
}

// TestHoldingsMappingsGrid is the grid: every field the finding names, on
// every class it names, from every source the mapping offers. go test -v
// prints its rows (class, field, source, holdings read, pass).
func TestHoldingsMappingsGrid(t *testing.T) {
	s, dir := hmModel(t)
	ref, refDir := hmModel(t)
	originals := map[string][]byte{}
	walkModel(t, dir, func(rel string, body []byte) { originals[rel] = body })
	failed := 0
	for _, f := range hmFields {
		c := hmClasses[f.class]
		format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
		body, _ := os.ReadFile(file)
		groups := hmGroups(t, body)
		for _, src := range hmSources {
			if src == hmRatings && f.field == "rating" {
				continue // a rating's rules cannot read the rating
			}
			var vals []string
			if _, ok := f.value(src, 0); ok {
				for _, g := range groups {
					v, _ := f.value(src, g)
					vals = append(vals, v)
				}
			}
			table := "tables/" + f.field + ".csv"
			if src == hmTable {
				var b strings.Builder
				b.WriteString("grp,value\n")
				for g, v := range f.groups {
					fmt.Fprintf(&b, "G%d,%s\n", g+1, v)
				}
				os.MkdirAll(filepath.Join(filepath.Dir(format), "tables"), 0o755)
				os.WriteFile(filepath.Join(filepath.Dir(format), table), []byte(b.String()), 0o644)
			}
			spec := f.spec(src, c, table)
			hmSave(t, s, format, file, f.field, spec)
			first, _ := f.value(src, groups[0])
			reopened := hmReopen(t, s, format, c.name, f.field, spec, first, f.number())
			got, gotErr := hmHoldings(t, s)
			want, wantErr := hmReference(t, ref, refDir, c, f.field, vals)
			why := hmDiff(got, want, gotErr, wantErr)
			if why == "" {
				why = reopened
			}
			if why == "" && len(want) == 0 {
				why = "no holding read: " + wantErr
			}
			pass := "pass"
			if why != "" {
				pass, failed = "FAIL: "+why, failed+1
				t.Errorf("%s › %s from %s: %s", f.class, f.label, src, why)
			}
			t.Logf("| %s | %s (%s) | %s | %d | %s |", f.class, f.label, f.field, src, len(got), pass)
			// Back to the original column: the model's files as they were.
			hmSave(t, s, format, file, f.field, f.spec(hmColumn, c, ""))
			os.RemoveAll(filepath.Join(filepath.Dir(format), "tables"))
			if now, _ := os.ReadFile(format); !bytes.Equal(now, originals[c.format]) {
				t.Errorf("%s › %s from %s: back to its column, %s is not as it was:\n%s", f.class, f.label, src, c.format, now)
				os.WriteFile(format, originals[c.format], 0o644)
			}
		}
	}
	walkModel(t, dir, func(rel string, body []byte) {
		if !bytes.Equal(originals[rel], body) {
			t.Errorf("%s is not as it was after every mapping went back to its column", rel)
		}
		delete(originals, rel)
	})
	for rel := range originals {
		t.Errorf("%s is gone", rel)
	}
	if failed > 0 {
		t.Logf("%d of the grid's cells failed", failed)
	}
}

// walkModel calls fn with each file of the model folder dir (its path
// relative to dir, its bytes), the run file and the GUI's own files aside.
func walkModel(t *testing.T, dir string, fn func(rel string, body []byte)) {
	t.Helper()
	files := map[string][]byte{}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if rel == "run.yaml" || strings.HasPrefix(rel, ".") {
			return nil
		}
		files[rel], _ = os.ReadFile(p)
		return nil
	})
	for _, rel := range slices.Sorted(maps.Keys(files)) {
		fn(rel, files[rel])
	}
}

// A mapping set to a table, then to rules, then back to its column leaves
// the format and every other file of the model as they were (walk finding
// 97, Done means e): one field of each class.
//
// Mappings with options of their own come back with them: the bonds'
// Rating read through a code table, Par amount with a scale, Coupons a
// year with a blank; and so after the app is opened again (a fresh server
// on the same preferences) between the rules and the column.
func TestHoldingsMappingsRestore(t *testing.T) {
	s, dir := hmModel(t)
	bonds := filepath.Join(dir, hmClasses["Bonds"].format)
	raw, _ := os.ReadFile(bonds)
	text := strings.Replace(string(raw), "  rating: {column: rating}", "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB, Aaa: AAA}}", 1)
	text = strings.Replace(text, "  par: {column: par}", "  par: {column: par, scale: 1.0}", 1)
	text = strings.Replace(text, "  frequency: {column: frequency}", "  frequency: {column: frequency, blank: 2}", 1)
	os.WriteFile(bonds, []byte(text), 0o644)
	originals := map[string][]byte{}
	walkModel(t, dir, func(rel string, body []byte) { originals[rel] = body })
	fields := []hmField{hmFields[0], hmFields[1], hmFields[6], hmFields[16], hmFields[30], hmFields[39]}
	for i, f := range fields {
		if i == 1 { // Rating: opened again between its rules and its column
			c := hmClasses[f.class]
			format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
			hmSave(t, s, format, file, f.field, f.spec(hmRules5, c, ""))
			again, err := New("", Options{})
			if err != nil {
				t.Fatal(err)
			}
			again.prefs.RunFile = s.prefs.RunFile
			hmSave(t, again, format, file, f.field, f.spec(hmColumn, c, ""))
			continue
		}
		c := hmClasses[f.class]
		format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
		tables := filepath.Join(filepath.Dir(format), "tables")
		os.MkdirAll(tables, 0o755)
		os.WriteFile(filepath.Join(tables, f.field+".csv"), []byte("grp,value\nG1,"+f.groups[0]+"\nG2,"+f.groups[1]+"\n"), 0o644)
		hmSave(t, s, format, file, f.field, f.spec(hmTable, c, "tables/"+f.field+".csv"))
		hmSave(t, s, format, file, f.field, f.spec(hmRules5, c, ""))
		hmSave(t, s, format, file, f.field, f.spec(hmColumn, c, ""))
		os.RemoveAll(tables)
	}
	walkModel(t, dir, func(rel string, body []byte) {
		if !bytes.Equal(originals[rel], body) {
			t.Errorf("%s is not as it was:\n%s", rel, body)
		}
		delete(originals, rel)
	})
	for rel := range originals {
		t.Errorf("%s is gone", rel)
	}
}

// The Holdings files card counts a rule-mapped file's holdings as the
// portfolio holds them (walk finding 97, Done means d): with Call price
// from rules, every bond is accepted and held; with rules that price only
// the first group, the bonds whose call date has no price are rejected by
// the portfolio's checks, and the card says so too.
func TestHoldingsMappingsCardCount(t *testing.T) {
	s, dir := hmModel(t)
	f := hmFields[5] // Bonds › Call price
	if f.field != "call_price" {
		t.Fatalf("hmFields[5] is %s", f.field)
	}
	c := hmClasses[f.class]
	format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
	card := func() assetFileRow {
		t.Helper()
		var out portfoliosResp
		hmAPI(t, s, http.MethodGet, "/api/portfolios", nil, &out)
		for _, p := range out.Portfolios {
			for _, fr := range p.Files {
				if fr.File == file {
					return fr
				}
			}
		}
		t.Fatalf("no card for %s", file)
		return assetFileRow{}
	}
	held := func() int {
		t.Helper()
		bonds, problem := hmHoldings(t, s)
		if problem != "" {
			t.Fatalf("the portfolio does not load: %s", problem)
		}
		n := 0
		for _, b := range bonds {
			if strings.HasPrefix(b.ID, "B") {
				n++
			}
		}
		return n
	}
	hmSave(t, s, format, file, f.field, f.spec(hmRules5, c, ""))
	if got, n := card(), held(); got.Accepted != n || n != 15 || got.Rejected != 0 {
		t.Errorf("rules for every group: the card says %d accepted, %d rejected; the portfolio holds %d of 15", got.Accepted, got.Rejected, n)
	}
	hmSave(t, s, format, file, f.field, &specState{Rules: []any{map[string]any{"grp": "G1", "value": 1.01}}})
	got, n := card(), held()
	if got.Accepted != n || n != 3 || got.Rejected != 12 || got.Rows != 15 {
		t.Errorf("rules for G1 only: the card says %d rows, %d accepted, %d rejected; the portfolio holds %d", got.Rows, got.Accepted, got.Rejected, n)
	}
	if len(got.Rejects) == 0 || !strings.Contains(got.Rejects[0], "call") {
		t.Errorf("the card's reasons: %v", got.Rejects)
	}
}

// hmReferenceOf is hmReference for several fields at once: each field's
// values given by its own column (EXPECTED_<field>).
func hmReferenceOf(t *testing.T, ref *Server, refDir string, c hmClass, vals map[string][]string) ([]assets.Bond, string) {
	t.Helper()
	file, format := filepath.Join(refDir, c.file), filepath.Join(refDir, c.format)
	body, _ := os.ReadFile(file)
	layoutRaw, _ := os.ReadFile(format)
	defer func() {
		os.WriteFile(file, body, 0o644)
		os.WriteFile(format, layoutRaw, 0o644)
	}()
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	fields := slices.Sorted(maps.Keys(vals))
	for _, f := range fields {
		lines[0] += ",EXPECTED_" + f
		for i := range lines[1:] {
			lines[i+1] += "," + vals[f][i]
		}
	}
	os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	for _, f := range fields {
		col := "EXPECTED_" + f
		hmSave(t, ref, format, file, f, &specState{Column: &col})
	}
	return hmHoldings(t, ref)
}

// A rule or a table keyed on a field that is itself given by rules or a
// table reads the value filled, the one the page shows (walk finding 97,
// decisions 1 and 4): ABS Rating by group rules, then Spread by rules on
// rating, or from a table keyed by rating, equal the same values given by
// columns. Rules that come back to their own field are refused in words.
func TestHoldingsMappingsDerivedKey(t *testing.T) {
	eachFolder(t, func(t *testing.T) {
		c := hmClasses["ABS"]
		// Rating: G1 BBB, everyone else BB; Spread: BBB 0.03, everyone else 0.05.
		rating := &specState{Rules: []any{map[string]any{"grp": "G1", "value": "BBB"}, map[string]any{"value": "BB"}}}
		spreadRules := &specState{Rules: []any{map[string]any{"rating": "BBB", "value": 0.03}, map[string]any{"value": 0.05}}}
		table := "tables/spread.csv"
		spreadTable := &specState{FromTable: &table}
		for _, tc := range []struct {
			name   string
			spread *specState
		}{{"rules on a derived rating", spreadRules}, {"a table keyed by a derived rating", spreadTable}} {
			t.Run(tc.name, func(t *testing.T) {
				s, dir := hmModel(t)
				ref, refDir := hmModel(t)
				format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
				os.MkdirAll(filepath.Join(dir, "formats", "tables"), 0o755)
				os.WriteFile(filepath.Join(dir, "formats", table), []byte("rating,value\nBBB,0.03\nBB,0.05\n"), 0o644)
				hmSave(t, s, format, file, "rating", rating)
				hmSave(t, s, format, file, "spread", tc.spread)
				body, _ := os.ReadFile(file)
				var ratings, spreads []string
				for _, g := range hmGroups(t, body) {
					r, sp := "BB", "0.05"
					if g == 0 {
						r, sp = "BBB", "0.03"
					}
					ratings, spreads = append(ratings, r), append(spreads, sp)
				}
				got, gotErr := hmHoldings(t, s)
				want, wantErr := hmReferenceOf(t, ref, refDir, c, map[string][]string{"rating": ratings, "spread": spreads})
				if why := hmDiff(got, want, gotErr, wantErr); why != "" || len(want) != 60 {
					t.Fatalf("%s (%d holdings by columns)", why, len(want))
				}
				for _, b := range got {
					if b.ID == "A01" && (b.Rating != "BBB" || b.Spread != 0.03) {
						t.Errorf("A01: rating %s, spread %v; want BBB, 0.03", b.Rating, b.Spread)
					}
				}
				// The page's Varies by choices show the values filled.
				var sum struct {
					Dims map[string]struct {
						Values []string `json:"values"`
					} `json:"dims"`
				}
				hmAPI(t, s, http.MethodGet, "/api/asset-classes/summary?name="+url.QueryEscape(c.name), nil, &sum)
				if v := sum.Dims["rating"].Values; !slices.Contains(v, "BBB") || !slices.Contains(v, "BB") || len(v) != 2 {
					t.Errorf("the rating choices the page shows: %v, want BB and BBB", v)
				}
			})
		}
		// A rule that cannot be read is refused at Save, in the class pages'
		// labels, never the keys (rating, asset_class, fields.x).
		for _, tc := range []struct {
			name, field, want string
			rules             []any
			first             map[string]any
		}{
			{"rules that come back to their own field", "rating",
				"the layout does not load: abs.yaml: Rating: its rules read sector, which is given by rules or a table that read rating back (Rating → Sector → Rating): give one of them from a column or a value",
				[]any{map[string]any{"sector": "abs", "value": "AA"}, map[string]any{"value": "A"}},
				map[string]any{"asset_class": []any{map[string]any{"rating": "AAA", "value": "abs"}, map[string]any{"value": "other"}}}},
			{"rules that read their own field", "asset_class",
				"the layout does not load: abs.yaml: Sector: its rules read sector itself",
				[]any{map[string]any{"sector": "abs", "value": "clo"}, map[string]any{"value": "abs"}}, nil},
			{"rules on the portfolio", "rating",
				"the layout does not load: abs.yaml: Rating: its rules read portfolio, which is not a holding's rating, sector, statement schedule or an attribute the format declares",
				[]any{map[string]any{"portfolio": "mapped", "value": "AA"}, map[string]any{"value": "A"}}, nil},
			{"rules on a column the format does not declare", "rating",
				"the layout does not load: abs.yaml: Rating: its rules read issuer_group, which is not a holding's rating, sector, statement schedule or an attribute the format declares",
				[]any{map[string]any{"issuer_group": "x", "value": "AA"}, map[string]any{"value": "A"}}, nil},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, dir := hmModel(t)
				format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
				for f, r := range tc.first {
					hmSave(t, s, format, file, f, &specState{Rules: r.([]any)})
				}
				var opened struct {
					Layout *layoutState `json:"layout"`
				}
				hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(format), nil, &opened)
				opened.Layout.Fields[tc.field] = &specState{Rules: tc.rules}
				rec := s.call(http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: format, Edit: true, Sample: file, Layout: opened.Layout})
				var got struct {
					Error string `json:"error"`
				}
				json.Unmarshal(rec.Body.Bytes(), &got)
				if rec.Code == http.StatusOK || got.Error != tc.want {
					t.Errorf("saved: %d\n got  %q\n want %q", rec.Code, got.Error, tc.want)
				}
			})
		}
		// The same reason where a portfolio's load says it (the Holdings page,
		// the Holdings files card): a format written on disk with the loop.
		t.Run("the Holdings page", func(t *testing.T) {
			s, dir := hmModel(t)
			format := filepath.Join(dir, c.format)
			raw, _ := os.ReadFile(format)
			text := strings.Replace(string(raw), "  rating: {column: rating}", "  rating: [{sector: abs, value: AA}, {value: A}]", 1)
			text = strings.Replace(text, "  asset_class: {column: asset_class}", "  asset_class: [{rating: AAA, value: abs}, {value: other}]", 1)
			os.WriteFile(format, []byte(text), 0o644)
			_, problem := hmHoldings(t, s)
			want := "Rating: its rules read sector, which is given by rules or a table that read rating back (Rating → Sector → Rating): give one of them from a column or a value"
			if !strings.Contains(problem, "abs.yaml: "+want) || strings.Contains(problem, "fields.") || strings.Contains(problem, "asset_class") {
				t.Errorf("the Holdings page says %q, want it to say %q", problem, want)
			}
			var out portfoliosResp
			hmAPI(t, s, http.MethodGet, "/api/portfolios", nil, &out)
			found := false
			for _, p := range out.Portfolios {
				for _, f := range p.Files {
					if f.File == filepath.Join(dir, c.file) {
						found = true
						if !strings.Contains(f.Error, "abs.yaml: "+want) {
							t.Errorf("the Holdings files card says %q, want %q", f.Error, want)
						}
					}
				}
			}
			if !found {
				t.Error("no card for the ABS file")
			}
		})
	})
}

// The Holdings files card follows a table a format's field reads (walk
// finding 97, Done means d): edited, the card and the portfolio agree
// again, for Call price (a count) and Par (a total).
func TestHoldingsMappingsCardFollowsTable(t *testing.T) {
	s, dir := hmModel(t)
	c := hmClasses["Bonds"]
	format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
	tables := filepath.Join(dir, "formats", "tables")
	os.MkdirAll(tables, 0o755)
	write := func(name, body string, bump int) {
		p := filepath.Join(tables, name)
		os.WriteFile(p, []byte(body), 0o644)
		at := time.Now().Add(time.Duration(bump) * time.Hour)
		os.Chtimes(p, at, at)
	}
	card := func() assetFileRow {
		t.Helper()
		var out portfoliosResp
		hmAPI(t, s, http.MethodGet, "/api/portfolios", nil, &out)
		for _, p := range out.Portfolios {
			for _, fr := range p.Files {
				if fr.File == file {
					return fr
				}
			}
		}
		t.Fatalf("no card for %s", file)
		return assetFileRow{}
	}
	held := func() (n int, par float64) {
		t.Helper()
		bonds, problem := hmHoldings(t, s)
		if problem != "" {
			t.Fatalf("the portfolio does not load: %s", problem)
		}
		for _, b := range bonds {
			if strings.HasPrefix(b.ID, "B") {
				n, par = n+1, par+b.Par
			}
		}
		return n, par
	}
	tc := "tables/call_price.csv"
	write("call_price.csv", "grp,value\nG1,1.01\n", 1)
	hmSave(t, s, format, file, "call_price", &specState{FromTable: &tc})
	if got, n := card(), heldCount(held); got.Accepted != n || n != 3 || got.Rejected != 12 {
		t.Errorf("G1 only: the card says %d accepted, %d rejected; the portfolio holds %d", got.Accepted, got.Rejected, n)
	}
	write("call_price.csv", "grp,value\nG1,1.01\nG2,1.02\nG3,1.03\nG4,1.04\nG5,1.05\n", 2)
	if got, n := card(), heldCount(held); got.Accepted != n || n != 15 || got.Rejected != 0 {
		t.Errorf("every group: the card says %d accepted, %d rejected; the portfolio holds %d", got.Accepted, got.Rejected, n)
	}
	tp := "tables/par.csv"
	write("par.csv", "grp,value\nG1,1000000\nG2,1000000\nG3,1000000\nG4,1000000\nG5,1000000\n", 3)
	hmSave(t, s, format, file, "par", &specState{FromTable: &tp})
	if _, par := held(); card().Par != par || par != 15e6 {
		t.Errorf("par 1,000,000 each: the card's par %v, the portfolio's %v", card().Par, par)
	}
	write("par.csv", "grp,value\nG1,1100000\nG2,1100000\nG3,1100000\nG4,1100000\nG5,1100000\n", 4)
	if _, par := held(); card().Par != par || par != 16.5e6 {
		t.Errorf("par 1,100,000 each: the card's par %v, the portfolio's %v", card().Par, par)
	}
}

// heldCount is the number of holdings held reports.
func heldCount(held func() (int, float64)) int {
	n, _ := held()
	return n
}

// A column mapping typed by hand comes back byte for byte: on one line, on
// one line with a note after it (its padding too), and as a block with its
// own lines and notes (walk finding 97, Done means e). Assets › File
// formats' save, which does not ask for it, writes the column alone.
func TestHoldingsMappingsRestoreForms(t *testing.T) {
	forms := map[string]string{
		"one line":       "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}}",
		"with a note":    "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}}     # my codes",
		"a block":        "  rating:\n    column: rating   # the agency's\n    # the codes the file writes\n    values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}",
		"a block, keyed": "  rating:\n    column: rating\n    values:\n      AAA: AAA\n      AA: AA   # double A\n      A: A\n      BBB: BBB\n      BB: BB",
	}
	c := hmClasses["Bonds"]
	rules := hmFields[1].spec(hmRules5, c, "")
	col := "rating"
	for name, entry := range forms {
		t.Run(name, func(t *testing.T) {
			s, dir := hmModel(t)
			format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
			raw, _ := os.ReadFile(format)
			text := strings.Replace(string(raw), "  rating: {column: rating}", entry, 1)
			os.WriteFile(format, []byte(text), 0o644)
			hmSave(t, s, format, file, "rating", rules)
			hmSave(t, s, format, file, "rating", &specState{Column: &col})
			if now, _ := os.ReadFile(format); string(now) != text {
				t.Errorf("back to its column, the format is not as it was:\n%s\nwant\n%s", now, text)
			}
		})
	}
	t.Run("Assets › File formats", func(t *testing.T) {
		s, dir := hmModel(t)
		format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
		raw, _ := os.ReadFile(format)
		os.WriteFile(format, []byte(strings.Replace(string(raw), "  rating: {column: rating}", forms["one line"], 1)), 0o644)
		hmSave(t, s, format, file, "rating", rules)
		var opened struct {
			Layout *layoutState `json:"layout"`
		}
		hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(format), nil, &opened)
		opened.Layout.Fields["rating"] = &specState{Column: &col}
		hmAPI(t, s, http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: format, Edit: true, Sample: file, Layout: opened.Layout}, nil)
		// As on main: the column alone, lined up as the wizard lines a
		// value up (the kept lines are a comment it leaves as it is).
		if now, _ := os.ReadFile(format); !regexp.MustCompile(`\n  rating: +\{column: rating\}\n`).Match(now) {
			t.Errorf("the wizard's column took the old code table back:\n%s", now)
		}
	})
}

// A holdings mapping's table or rules that do not read are said in the
// class pages' labels on every surface: the format's save, the Holdings
// page, the Holdings files card and the portfolio's errors (walk finding
// 97). A file that cannot be found keeps its path (the page shows it in
// red); no message names a key (fields., asset_class). A table of text
// with an index column is refused, not a panic, and every broken field is
// told at once. <m> is the model's folder.
func TestHoldingsMappingsTableWords(t *testing.T) {
	eachFolder(t, func(t *testing.T) {
		const loop = "Rating: its rules read sector, which is given by rules or a table that read rating back (Rating → Sector → Rating): give one of them from a column or a value"
		for _, tc := range []struct {
			name, field, spec, table, body string
			loop                           bool
			save, holdings, card           string
			errors                         []string
		}{
			{name: "a table that cannot be found", field: "par", spec: "{from_table: tables/nope.csv}",
				save:     "the layout does not load: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found",
				holdings: "as a run reads it, it does not load: portfolio mapped: <m>/bonds.csv: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found",
				card:     "<m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found",
				errors:   []string{"portfolio mapped: <m>/bonds.csv: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found"}},
			{name: "a number's table holding text", field: "par", spec: "{from_table: tables/par.csv}", table: "par.csv", body: "grp,value\nG1,abc\n",
				save:     `the layout does not load: bonds.yaml: Par amount: par.csv line 2 (grp G1): value "abc" is not a number`,
				holdings: `as a run reads it, it does not load: portfolio mapped: bonds.csv: bonds.yaml: Par amount: par.csv line 2 (grp G1): value "abc" is not a number`,
				card:     `bonds.yaml: Par amount: par.csv line 2 (grp G1): value "abc" is not a number`,
				errors:   []string{`portfolio mapped: bonds.csv: bonds.yaml: Par amount: par.csv line 2 (grp G1): value "abc" is not a number`}},
			{name: "a table of text along two indexes", field: "rating", spec: "{from_table: tables/r.csv}", table: "r.csv", body: "years_to_maturity,loan_age,value\n1,0,AA\n20,0,A\n",
				save:     "the layout does not load: bonds.yaml: Rating: r.csv: a table of text steps along one index: remove its loan age column",
				holdings: "as a run reads it, it does not load: portfolio mapped: bonds.csv: bonds.yaml: Rating: r.csv: a table of text steps along one index: remove its loan age column",
				card:     "bonds.yaml: Rating: r.csv: a table of text steps along one index: remove its loan age column",
				errors:   []string{"portfolio mapped: bonds.csv: bonds.yaml: Rating: r.csv: a table of text steps along one index: remove its loan age column"}},
			{name: "a text in a number's rules", field: "par", spec: "[{grp: G1, value: abc}, {value: 1000000}]",
				save:     `the layout does not load: bonds.yaml: Par amount: a rule's value takes a number, not "abc"`,
				holdings: `as a run reads it, it does not load: portfolio mapped: bonds.csv: bonds.yaml: Par amount: a rule's value takes a number, not "abc"`,
				card:     `bonds.yaml: Par amount: a rule's value takes a number, not "abc"`,
				errors:   []string{`portfolio mapped: bonds.csv: bonds.yaml: Par amount: a rule's value takes a number, not "abc"`}},
			{name: "a number's table along the WAL at valuation", field: "call_price", spec: "{from_table: tables/t.csv}", table: "t.csv", body: "wal_at_valuation,value\n1,1.01\n20,1.02\n",
				save:     "the layout does not load: bonds.yaml: Call price: t.csv: column wal_at_valuation: this input does not read a table by wal at valuation; it reads loan age, years to maturity, time held, projection year, calendar year or tenor",
				holdings: "as a run reads it, it does not load: portfolio mapped: bonds.csv: bonds.yaml: Call price: t.csv: column wal_at_valuation: this input does not read a table by wal at valuation; it reads loan age, years to maturity, time held, projection year, calendar year or tenor",
				card:     "bonds.yaml: Call price: t.csv: column wal_at_valuation: this input does not read a table by wal at valuation; it reads loan age, years to maturity, time held, projection year, calendar year or tenor",
				errors:   []string{"portfolio mapped: bonds.csv: bonds.yaml: Call price: t.csv: column wal_at_valuation: this input does not read a table by wal at valuation; it reads loan age, years to maturity, time held, projection year, calendar year or tenor"}},
			{name: "two broken fields", field: "par", spec: "{from_table: tables/nope.csv}", loop: true,
				save:     "the layout does not load: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found; bonds.yaml: " + loop,
				holdings: "as a run reads it, it does not load: portfolio mapped: <m>/bonds.csv: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found; bonds.yaml: " + loop,
				card:     "<m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found; bonds.yaml: " + loop,
				errors:   []string{"portfolio mapped: <m>/bonds.csv: <m>/formats/bonds.yaml: Par amount: the file <m>/formats/tables/nope.csv cannot be found", "bonds.yaml: " + loop}},
		} {
			t.Run(tc.name, func(t *testing.T) {
				s, dir := hmModel(t)
				c := hmClasses["Bonds"]
				format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
				words := func(s string) string { return strings.ReplaceAll(s, dir, "<m>") }
				if tc.table != "" {
					os.MkdirAll(filepath.Join(dir, "formats", "tables"), 0o755)
					os.WriteFile(filepath.Join(dir, "formats", "tables", tc.table), []byte(tc.body), 0o644)
				}
				raw, _ := os.ReadFile(format)
				text := strings.Replace(string(raw), "  "+tc.field+": {column: "+tc.field+"}", "  "+tc.field+": "+tc.spec, 1)
				if tc.loop {
					text = strings.Replace(text, "  rating: {column: rating}", "  rating: [{sector: abs, value: AA}, {value: A}]", 1)
					text = strings.Replace(text, "  asset_class: {column: asset_class}", "  asset_class: [{rating: AAA, value: abs}, {value: other}]", 1)
				}
				// The save: the page's state as the file would have it, saved
				// over the file as it is.
				os.WriteFile(format, []byte(text), 0o644)
				var opened struct {
					Layout *layoutState `json:"layout"`
				}
				hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(format), nil, &opened)
				os.WriteFile(format, raw, 0o644)
				rec := s.call(http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: format, Edit: true, Sample: file, Layout: opened.Layout, RestoreColumns: true})
				var got struct {
					Error string `json:"error"`
				}
				json.Unmarshal(rec.Body.Bytes(), &got)
				if rec.Code == http.StatusOK || words(got.Error) != tc.save {
					t.Errorf("the save: %d\n got  %q\n want %q", rec.Code, words(got.Error), tc.save)
				}
				if now, _ := os.ReadFile(format); !bytes.Equal(now, raw) {
					t.Error("the refused save changed the format")
				}
				// The format written on disk: the portfolio's surfaces.
				os.WriteFile(format, []byte(text), 0o644)
				if _, problem := hmHoldings(t, s); words(problem) != tc.holdings {
					t.Errorf("the Holdings page:\n got  %q\n want %q", words(problem), tc.holdings)
				}
				var out portfoliosResp
				hmAPI(t, s, http.MethodGet, "/api/portfolios", nil, &out)
				for _, p := range out.Portfolios {
					var errs []string
					for _, e := range p.Errors {
						errs = append(errs, words(e))
					}
					if !slices.Equal(errs, tc.errors) {
						t.Errorf("the portfolio's errors:\n got  %q\n want %q", errs, tc.errors)
					}
					for _, f := range p.Files {
						if f.File == file && words(f.Error) != tc.card {
							t.Errorf("the Holdings files card:\n got  %q\n want %q", words(f.Error), tc.card)
						}
					}
				}
			})
		}
	})
}

// The message shortener keeps a path with spaces whole, and only such a
// path: two paths a space apart stay two (main's words).
func TestMessagePathsWithSpaces(t *testing.T) {
	for msg, want := range map[string]string{
		"config/a.yaml and/or config/b.yaml: x": "a.yaml or b.yaml: x",
		"read dir/a.csv dir/b.csv failed":       "read a.csv b.csv failed",
	} {
		if got := uiText(msg).Text; got != want {
			t.Errorf("%q reads %q, want %q", msg, got, want)
		}
	}
}

// The kept column mapping is in the format itself (walk finding 97, Done
// means e): it is put back after a restart, in the copy Save model as
// makes and in a folder copied outside the app; a model whose own file
// keeps nothing (its contents replaced, or made again where another was)
// gets the column alone; a user who deletes the kept lines gets the column
// alone too.
func TestHoldingsMappingsRestoreCopies(t *testing.T) {
	c := hmClasses["Bonds"]
	coded := "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}}"
	col := "rating"
	// setUp is model A with Rating read through a code table, saved as
	// five rules on a class page: its server, folder and original format.
	setUp := func(t *testing.T) (*Server, string, string) {
		s, dir := hmModel(t)
		format := filepath.Join(dir, c.format)
		raw, _ := os.ReadFile(format)
		text := strings.Replace(string(raw), "  rating: {column: rating}", coded, 1)
		os.WriteFile(format, []byte(text), 0o644)
		hmSave(t, s, format, filepath.Join(dir, c.file), "rating", hmFields[1].spec(hmRules5, c, ""))
		return s, dir, text
	}
	// serverOn is a fresh server open on the model in dir.
	serverOn := func(t *testing.T, dir string) *Server {
		run := filepath.Join(dir, "run.yaml")
		if _, err := os.Stat(run); err != nil {
			if err := runner.SaveRunFile(run, runner.RunFile{Projection: "projection.yaml", Out: "out"}); err != nil {
				t.Fatal(err)
			}
		}
		s, err := New("", Options{})
		if err != nil {
			t.Fatal(err)
		}
		s.prefs.RunFile = run
		return s
	}
	backToColumn := func(t *testing.T, s *Server, dir string) string {
		format := filepath.Join(dir, c.format)
		hmSave(t, s, format, filepath.Join(dir, c.file), "rating", &specState{Column: &col})
		now, _ := os.ReadFile(format)
		return string(now)
	}
	// alone reports whether a format reads Rating from its column alone: no
	// code table, nothing kept (lined up as the page lines a value up).
	alone := func(text string) bool {
		return regexp.MustCompile(`\n  rating: +\{column: rating\}\n`).MatchString(text) && !strings.Contains(text, "values:") && !strings.Contains(text, markerWord)
	}
	t.Run("after a restart", func(t *testing.T) {
		_, dir, text := setUp(t)
		if got := backToColumn(t, serverOn(t, dir), dir); got != text {
			t.Errorf("the format:\n%s\nwant\n%s", got, text)
		}
	})
	t.Run("after Save model as", func(t *testing.T) {
		s, _, text := setUp(t)
		var resp makeModelResp
		hmAPI(t, s, http.MethodPost, "/api/models/copy", map[string]any{"name": "A copy", "where": t.TempDir()}, &resp)
		b := filepath.Dir(resp.Projection)
		if got := backToColumn(t, serverOn(t, b), b); got != text {
			t.Errorf("the copy's format:\n%s\nwant\n%s", got, text)
		}
	})
	t.Run("in a folder copied outside the app", func(t *testing.T) {
		_, dir, text := setUp(t)
		b := filepath.Join(t.TempDir(), "B")
		if err := os.CopyFS(b, os.DirFS(dir)); err != nil {
			t.Fatal(err)
		}
		if got := backToColumn(t, serverOn(t, b), b); got != text {
			t.Errorf("the copy's format:\n%s\nwant\n%s", got, text)
		}
	})
	// B, an unrelated model whose Rating is the value A written by hand.
	modelB := func(t *testing.T) (string, string) {
		_, dirB := hmModel(t)
		formatB := filepath.Join(dirB, c.format)
		raw, _ := os.ReadFile(formatB)
		os.WriteFile(formatB, []byte(strings.Replace(string(raw), "  rating: {column: rating}", "  rating: {value: A}", 1)), 0o644)
		return dirB, string(raw)
	}
	t.Run("a folder's contents replaced outside the app", func(t *testing.T) {
		// rm -rf M/*; cp -r B/. M/
		_, dir, _ := setUp(t)
		dirB, _ := modelB(t)
		ents, _ := os.ReadDir(dir)
		for _, e := range ents {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
		if err := os.CopyFS(dir, os.DirFS(dirB)); err != nil {
			t.Fatal(err)
		}
		if got := backToColumn(t, serverOn(t, dir), dir); !alone(got) {
			t.Errorf("the format:\n%s\nwant the column alone", got)
		}
	})
	t.Run("a folder made again outside the app", func(t *testing.T) {
		// rm -rf M; cp -r B M
		_, dir, _ := setUp(t)
		dirB, _ := modelB(t)
		os.RemoveAll(dir)
		if err := os.CopyFS(dir, os.DirFS(dirB)); err != nil {
			t.Fatal(err)
		}
		if got := backToColumn(t, serverOn(t, dir), dir); !alone(got) {
			t.Errorf("the format:\n%s\nwant the column alone", got)
		}
	})
	t.Run("the kept lines deleted", func(t *testing.T) {
		s, dir, _ := setUp(t)
		format := filepath.Join(dir, c.format)
		raw, _ := os.ReadFile(format)
		if !strings.Contains(string(raw), "\n  # before: rating: {column: rating, values:") {
			t.Fatalf("the format keeps no original mapping:\n%s", raw)
		}
		var keep []string
		for _, l := range strings.Split(string(raw), "\n") {
			if !strings.HasPrefix(l, "  # before:") {
				keep = append(keep, l)
			}
		}
		os.WriteFile(format, []byte(strings.Join(keep, "\n")), 0o644)
		if got := backToColumn(t, s, dir); !alone(got) {
			t.Errorf("the format:\n%s\nwant the column alone", got)
		}
	})
}

// The kept lines under a field: a hand edit that names a second field
// gives the column alone (the format still loads); Assets › File formats
// deleting the field just below keeps them with their field.
func TestHoldingsMappingsKeptLines(t *testing.T) {
	c := hmClasses["Bonds"]
	coded := "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}}"
	col := "rating"
	setUp := func(t *testing.T) (*Server, string, string, string) {
		s, dir := hmModel(t)
		format := filepath.Join(dir, c.format)
		raw, _ := os.ReadFile(format)
		text := strings.Replace(string(raw), "  rating: {column: rating}", coded, 1)
		os.WriteFile(format, []byte(text), 0o644)
		hmSave(t, s, format, filepath.Join(dir, c.file), "rating", hmFields[1].spec(hmRules5, c, ""))
		return s, dir, format, text
	}
	t.Run("a hand edit naming a second field", func(t *testing.T) {
		s, dir, format, _ := setUp(t)
		raw, _ := os.ReadFile(format)
		edited := strings.Replace(string(raw), "BB: BB}}\n", "BB: BB}}\n  # before: segment: {column: segment}\n", 1)
		if edited == string(raw) {
			t.Fatalf("no kept lines to edit:\n%s", raw)
		}
		os.WriteFile(format, []byte(edited), 0o644)
		hmSave(t, s, format, filepath.Join(dir, c.file), "rating", &specState{Column: &col})
		now, _ := os.ReadFile(format)
		// The lines no longer read as the app's: Rating is the column alone,
		// and the lines are left as the user wrote them.
		if !regexp.MustCompile(`\n  rating: +\{column: rating\}\n  # before: rating: \{column: rating, values: .*\}\n  # before: segment: \{column: segment\}\n`).Match(now) {
			t.Errorf("want Rating's column alone, the edited lines kept as written:\n%s", now)
		}
		if _, err := assets.ParseLayout(now, format); err != nil {
			t.Errorf("the format does not load: %v", err)
		}
	})
	t.Run("Assets › File formats deletes the field below", func(t *testing.T) {
		s, dir, format, text := setUp(t)
		var opened struct {
			Layout *layoutState `json:"layout"`
		}
		hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(format), nil, &opened)
		delete(opened.Layout.Fields, "asset_class") // the field just below Rating
		hmAPI(t, s, http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: format, Edit: true, Sample: filepath.Join(dir, c.file), Layout: opened.Layout}, nil)
		if now, _ := os.ReadFile(format); !strings.Contains(string(now), "\n  # before: rating: {column: rating, values:") {
			t.Fatalf("the kept lines went with the field below:\n%s", now)
		}
		hmSave(t, s, format, filepath.Join(dir, c.file), "rating", &specState{Column: &col})
		want := strings.Replace(text, "  asset_class: {column: asset_class}\n", "", 1)
		if now, _ := os.ReadFile(format); string(now) != want {
			t.Errorf("the format:\n%s\nwant\n%s", now, want)
		}
	})
}

// A user's own "# before:" comments are left byte for byte by an unchanged
// save, in an asset format (under a column, inside a block entry; on File
// formats and on a class page) and in an in-force format; a kept line the
// app cannot read (a tab after the marker) gives the column alone, with no
// raw message (walk finding 97).
func TestHoldingsMappingsUserComments(t *testing.T) {
	c := hmClasses["Bonds"]
	unchanged := func(t *testing.T, s *Server, format, sample string, restore bool) []byte {
		var opened struct {
			Layout *layoutState `json:"layout"`
		}
		hmAPI(t, s, http.MethodGet, "/api/layouts/open?path="+url.QueryEscape(format), nil, &opened)
		hmAPI(t, s, http.MethodPost, "/api/layouts/save", saveLayoutReq{Path: format, Edit: true, Sample: sample, Layout: opened.Layout, RestoreColumns: restore}, nil)
		now, _ := os.ReadFile(format)
		return now
	}
	for name, entry := range map[string]string{
		"under a column":       "  rating: {column: rating}\n  # before: we read the agency column",
		"inside a block entry": "  rating:\n    column: rating\n    # before: we read the agency column\n    values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}",
	} {
		for _, restore := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, restore_columns %v", name, restore), func(t *testing.T) {
				s, dir := hmModel(t)
				format := filepath.Join(dir, c.format)
				raw, _ := os.ReadFile(format)
				text := strings.Replace(string(raw), "  rating: {column: rating}", entry, 1)
				os.WriteFile(format, []byte(text), 0o644)
				if now := unchanged(t, s, format, filepath.Join(dir, c.file), restore); string(now) != text {
					t.Errorf("the unchanged save:\n%s\nwant\n%s", now, text)
				}
			})
		}
	}
	t.Run("an in-force format", func(t *testing.T) {
		s, _ := hmModel(t)
		raw, err := os.ReadFile(filepath.Join(guardDir, "inforce_layout.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		text := strings.Replace(string(raw), "  face:          {column: face}\n", "  face:          {column: face}\n  # before: 2026 the face came from FACE_AMT\n", 1)
		format := filepath.Join(t.TempDir(), "inforce_layout.yaml")
		os.WriteFile(format, []byte(text), 0o644)
		if now := unchanged(t, s, format, "", false); string(now) != text {
			t.Errorf("the unchanged save:\n%s\nwant\n%s", now, text)
		}
	})
	t.Run("a kept mapping that would not load", func(t *testing.T) {
		s, dir := hmModel(t)
		format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
		hmSave(t, s, format, file, "rating", hmFields[1].spec(hmRules5, c, ""))
		now, _ := os.ReadFile(format)
		broken := strings.Replace(string(now), "  # before: rating: {column: rating}", "  # before: rating: {column: rating, scale: 2}", 1)
		if broken == string(now) {
			t.Fatalf("no kept line:\n%s", now)
		}
		if _, err := assets.ParseLayout([]byte(strings.Replace(broken, "  # before: rating: {column: rating, scale: 2}", "", 1)), format); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(format, []byte(broken), 0o644)
		col := "rating"
		hmSave(t, s, format, file, "rating", &specState{Column: &col}) // fails the test on a refusal
		got, _ := os.ReadFile(format)
		if !regexp.MustCompile(`\n  rating: +\{column: rating\}\n  asset_class:`).Match(got) {
			t.Errorf("want Rating's column alone:\n%s", got)
		}
	})
	t.Run("a kept line with a tab", func(t *testing.T) {
		s, dir := hmModel(t)
		format, file := filepath.Join(dir, c.format), filepath.Join(dir, c.file)
		raw, _ := os.ReadFile(format)
		os.WriteFile(format, []byte(strings.Replace(string(raw), "  rating: {column: rating}", "  rating: {column: rating, values: {AAA: AAA, AA: AA, A: A, BBB: BBB, BB: BB}}", 1)), 0o644)
		hmSave(t, s, format, file, "rating", hmFields[1].spec(hmRules5, c, ""))
		now, _ := os.ReadFile(format)
		tabbed := strings.Replace(string(now), "  # before: rating:", "  # before:\trating:", 1)
		if tabbed == string(now) {
			t.Fatalf("no kept line:\n%s", now)
		}
		os.WriteFile(format, []byte(tabbed), 0o644)
		col := "rating"
		hmSave(t, s, format, file, "rating", &specState{Column: &col}) // fails the test on a refusal
		got, _ := os.ReadFile(format)
		if !regexp.MustCompile(`\n  rating: +\{column: rating\}\n  # before:\trating: `).Match(got) {
			t.Errorf("want Rating's column alone, the line left as written:\n%s", got)
		}
	})
}

// The asset pages read holdings at the run's valuation date (walk finding
// 97, decision 1): Rating from a table along years to maturity shows on the
// Holdings page, in the class summary and on the Holdings files card each
// bond's rating as a run reads it, bond by bond.
func TestHoldingsMappingsPagesReadAsARun(t *testing.T) {
	s, dir := hmModel(t)
	c := hmClasses["Bonds"]
	file, format := filepath.Join(dir, c.file), filepath.Join(dir, c.format)
	raw, _ := os.ReadFile(file)
	lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
	for i := range lines[1:] { // bond i matures in 2031 + i
		lines[i+1] = strings.Replace(lines[i+1], "2036-06-30", fmt.Sprintf("%d-06-30", 2031+i), 1)
	}
	os.WriteFile(file, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	os.MkdirAll(filepath.Join(dir, "formats", "tables"), 0o755)
	os.WriteFile(filepath.Join(dir, "formats", "tables", "r.csv"), []byte("years_to_maturity,value\n0,AA\n8,A\n12,BBB\n"), 0o644)
	table := "tables/r.csv"
	hmSave(t, s, format, file, "rating", &specState{FromTable: &table})

	// A run's read: the pool on the projection's date and scenarios.
	set := s.runSettings()
	ps, _, err := modelAssets(s.files(), s.modelPath())
	if err != nil {
		t.Fatal(err)
	}
	spec := assets.PoolSpec{Source: "run", ValuationDate: set.ValuationDate, RejectRows: true, Portfolios: []assets.PortfolioSpec{portfolioSpec(dir, ps[0], resolve(dir, ps[0].Assumptions))}}
	run, err := assets.LoadPool(spec, assets.LoadOptions{InterestRates: set.InterestRates})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{}
	counts := map[string]int{}
	for _, b := range run.Bonds {
		if strings.HasPrefix(b.ID, "B") {
			want[b.ID] = b.Rating
			counts[b.Rating]++
		}
	}
	if len(counts) < 3 {
		t.Fatalf("a run's ratings hardly vary: %v", want)
	}
	page, problem := hmHoldings(t, s)
	if problem != "" {
		t.Fatal(problem)
	}
	for _, b := range page {
		if w, ok := want[b.ID]; ok && b.Rating != w {
			t.Errorf("the Holdings page: %s rated %s, a run %s", b.ID, b.Rating, w)
		}
	}
	var sum struct {
		Fields map[string]struct {
			Counts map[string]int `json:"counts"`
		} `json:"fields"`
	}
	hmAPI(t, s, http.MethodGet, "/api/asset-classes/summary?name="+url.QueryEscape(c.name), nil, &sum)
	if got := sum.Fields["rating"].Counts; !maps.Equal(got, counts) {
		t.Errorf("the class summary's ratings %v, a run's %v", got, counts)
	}
}
