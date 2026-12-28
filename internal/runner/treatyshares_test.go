package runner

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

func mappedTerm(t testing.TB, dir string) (projection.Line, []string) {
	t.Helper()
	config := "../../testdata"
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(config, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	write := func(name, body string) string {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	layout := write("layout.yaml", strings.Replace(read("inforce/actuarigo_standard.yaml"), "attributes:\n", "attributes:\n  reins_share: {column: reins_share}\n", 1))
	rows := strings.Split(read("modelpoints_term.csv"), "\n")
	rows[0] += ",reins_share"
	write("yrt_rates.csv", read("yrt_rates_made_up.csv"))
	file := write("yrt.yaml", `format_version: 2
treaties:
  - {name: first, form: yrt, excess_of_retention: 200000, quota_share: {from_inforce: reins_share}, rates: {table: yrt_rates.csv, scalar: 1}}
  - {name: second, form: yrt, excess_of_retention: 200000, quota_share: 0.5, rates: {table: yrt_rates.csv, scalar: 1}}
`)
	return projection.Line{Name: "us_term", Product: "term", Inforce: filepath.Join(dir, "term.csv"), InforceLayout: layout, Reinsurance: []projection.TreatyFile{{Path: file}}}, rows
}

func TestMappedTreatyBands(t *testing.T) {
	line, rows := mappedTerm(t, t.TempDir())
	for _, tc := range []struct{ name, first, last, want string }{
		{"same", "0.40", "0.40", ""},
		{"boundary", "0.40", "0.50", ""},
		{"last over", "0.40", "0.51", "101%"},
		{"first over", "0.51", "0.40", "101%"},
		// A share that cannot be read is unknown, not 100%: the run reports
		// the record (TestMappedTreatyUnreadRecord). The others still count.
		{"missing", "0.40", "", ""},
		{"invalid", "0.40", "bad", ""},
		{"none readable", "", "", ""},
		{"missing beside over", "", "0.51", "101%"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			data := rows[0] + "\n" + rows[1] + "," + tc.first + "\n" + rows[2] + "," + tc.last + "\n"
			if err := os.WriteFile(line.Inforce, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			sets, err := lineTreaties(&projection.Settings{}, []projection.Line{line})
			if tc.want != "" {
				if err == nil || !strings.Contains(err.Error(), tc.want+" in total") {
					t.Fatalf("want %s, got %v", tc.want, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !sets[line.Name].Treaties[0].QuotaShare.ReadsInforce() {
				t.Fatal("projection lost the record's share")
			}
		})
	}
}

// twoShares is mappedTerm with both treaties' shares read from the records.
func twoShares(t testing.TB, dir string) (projection.Line, []string) {
	t.Helper()
	line, rows := mappedTerm(t, dir)
	rows[0] += ",second_share"
	for path, r := range map[string][2]string{
		line.InforceLayout:       {"attributes:\n", "attributes:\n  second_share: {column: second_share}\n"},
		line.Reinsurance[0].Path: {"quota_share: 0.5", "quota_share: {from_inforce: second_share}"},
	} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(strings.Replace(string(raw), r[0], r[1], 1)), 0600); err != nil {
			t.Fatal(err)
		}
	}
	return line, rows
}

// Two treaties whose largest shares are on different policies are not
// refused as if one policy had both; a policy with both is.
func TestMappedTreatyDisjointPeaks(t *testing.T) {
	line, rows := twoShares(t, t.TempDir())
	for last, want := range map[string]string{"0.30,0.60": "", "0.60,0.60": "120% in total (first 60%, second 60%)"} {
		if err := os.WriteFile(line.Inforce, []byte(rows[0]+"\n"+rows[1]+",0.60,0.30\n"+rows[2]+","+last+"\n"), 0600); err != nil {
			t.Fatal(err)
		}
		_, err := lineTreaties(&projection.Settings{}, []projection.Line{line})
		if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
			t.Errorf("%s: want %q, got %v", last, want, err)
		}
	}
}

// The check and the run agree on a dated treaty beside another, whether the
// shares are flat or read from the records, on the file's own issue dates and
// on the months a plan sells in: what is accepted runs.
func TestDatedTreatySharesRun(t *testing.T) {
	const inforce, sales = "inforce_only", "new_business_only"
	given := func(key, date string) string {
		if date == "" {
			return ""
		}
		return ", " + key + ": " + date
	}
	for _, tc := range []struct {
		scope, effective, issued string // issued "": sales from 2026-02 to 2026-12
		want                     string // in the message, "" when it runs
		recapture                string // first's recapture date
	}{
		{inforce, "2018-02-15", "2018-03-01", "", ""},
		{inforce, "2018-03-15", "2018-03-01", "110% in total (first 60%, second 50%) on policy record0, issued 2018-03-01", ""},
		{inforce, "2018-03-01", "2018-03-01", "", ""},
		{sales, "2018-03-01", "2018-03-01", "issued on or after 2018-03-01", ""},
		{sales, "2018-03-15", "2018-03-01", "", ""},
		{"all", "2018-03-15", "2018-03-01", "110%", ""},
		{sales, "2027-06-15", "", "", ""},
		{inforce, "2027-06-15", "", "on sales plan cell 1, issued 2026-02-01", ""},
		{sales, "2026-06-15", "", "on sales plan cell 1, issued 2026-07-01", ""},
		{inforce, "2026-02-01", "", "", ""},
		// From 15 March, one issued on the 8th is existing business and one
		// issued on the 25th is new business.
		{inforce, "2020-03-15", "2020-03-08", "issued 2020-03-08", ""},
		{inforce, "2020-03-15", "2020-03-25", "", ""},
		{sales, "2020-03-15", "2020-03-08", "", ""},
		{sales, "2020-03-15", "2020-03-25", "issued 2020-03-25", ""},
		// Months: first stops at the start of its recapture month and
		// second starts at that of its own, whichever day comes first.
		{"all", "2026-03-10", "2018-03-01", "", "2026-03-15"},
		{"all", "2026-03-15", "2018-03-01", "", "2026-03-10"},
		{"all", "2026-03-10", "2018-03-01", "(from 2026-03-10, until 2026-04-05) — 110%", "2026-04-05"},
		{"all", "2026-03-10", "", "", "2026-03-15"},
		{"all", "2026-03-10", "", "110%", "2026-04-05"},
		{"all", "2036-01-15", "", "110%", ""},       // the last month projected
		{"all", "2036-02-01", "", "", ""},           // past the horizon
		{"all", "", "2018-03-01", "", "2020-01-01"}, // recaptured before the projection starts
		{"all", "", "2018-03-01", "", "2026-02-15"}, // in its first month: never ceded
		{"all", "", "2018-03-01", "110%", "2026-03-15"},
		{"all", "", "", "", "2026-01-15"}, // the first sale is later
		{"all", "", "", "", "2026-02-15"}, // in the first sale's month: never ceded
		{"all", "", "", "on sales plan cell 1, issued 2026-02-01", "2026-03-15"},
		{sales, "2026-06-15", "", "", "2026-07-15"},
		{sales, "2026-06-15", "", "on sales plan cell 1, issued 2026-07-01", "2026-08-15"},
	} {
		for _, first := range []string{"0.6", "{from_inforce: reins_share}"} {
			o, csv := mappedScope(t, 1)
			o.Lines, o.Out = "term", t.TempDir()
			dir := filepath.Dir(csv)
			read := func(path string) string {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				return string(raw)
			}
			write := func(path, body string) {
				if err := os.WriteFile(path, []byte(body), 0600); err != nil {
					t.Fatal(err)
				}
			}
			const treaty = "form: yrt, excess_of_retention: 200000, rates: {table: yrt_rates.csv, scalar: 1}, quota_share: "
			write(filepath.Join(dir, "yrt.yaml"), "format_version: 2\ntreaties:\n  - {name: first, "+treaty+first+given("recapture_date", tc.recapture)+"}\n  - {name: second, "+treaty+"0.5, applies_to: "+tc.scope+given("effective", tc.effective)+"}\n")
			if tc.issued != "" {
				write(csv, strings.NewReplacer("2018-03-01", tc.issued, ",0.40\n", ",0.60\n").Replace(read(csv)))
			} else {
				cells := strings.Split(read("../../testdata/nb_cells_term.csv"), "\n")
				write(filepath.Join(dir, "cells.csv"), cells[0]+",reins_share\n"+cells[1]+",0.60\n")
				write(filepath.Join(dir, "plan.yaml"), "cells: cells.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 10}\n")
				write(o.Projection, strings.Replace(read(o.Projection), "    inforce: "+csv+"\n", "    new_business: "+filepath.Join(dir, "plan.yaml")+"\n", 1))
			}
			check := Check(o)
			_, run := runCapture(t, o)
			for what, err := range map[string]error{"check": check, "run": run} {
				if (err == nil) != (tc.want == "") || err != nil && (!strings.Contains(err.Error(), tc.want) || !strings.Contains(err.Error(), "the treaties cede more than all of")) {
					t.Errorf("first %s until %q, second %s from %q, issued %q, %s: want %q, got %v", first, tc.recapture, tc.scope, tc.effective, tc.issued, what, tc.want, err)
				}
			}
		}
	}
}

// A line of new sales alone has no in-force records: its shares are its
// sales plan's cells', whether it is linked, or its basis sets the premium.
func TestMappedTreatySalesOnly(t *testing.T) {
	for _, kind := range []string{"linked", "rates"} {
		dir := t.TempDir()
		line, _ := twoShares(t, dir)
		line.Inforce, line.NewSalesOf, line.NewBusiness = "", "us_term", filepath.Join(dir, "plan.yaml")
		line.Assumptions = "../../testdata/liability_assumptions_term.yaml"
		if kind == "rates" {
			line.Assumptions = "../../testdata/liability_assumptions_term_rates.yaml"
		}
		raw, err := os.ReadFile("../../testdata/nb_cells_term.csv")
		if err != nil {
			t.Fatal(err)
		}
		cells := strings.Split(string(raw), "\n")
		if kind == "rates" {
			cells[1] = strings.Replace(cells[1], "190.00", "", 1)
			cells[2] = strings.Replace(cells[2], "42.00", "", 1)
		}
		if err := os.WriteFile(line.NewBusiness, []byte("cells: cells.csv\nissues:\n  - {from: 2026-02, to: 2026-12, policies_per_month: 10}\n"), 0600); err != nil {
			t.Fatal(err)
		}
		for last, want := range map[string]string{"0.30,0.60": "", ",0.60": "", "0.60,0.50": "110% in total (first 60%, second 50%)"} {
			body := cells[0] + ",reins_share,second_share\n" + cells[1] + ",0.60,0.30\n" + cells[2] + "," + last + "\n"
			if err := os.WriteFile(filepath.Join(dir, "cells.csv"), []byte(body), 0600); err != nil {
				t.Fatal(err)
			}
			_, err := lineTreaties(&projection.Settings{}, []projection.Line{line})
			if (err == nil) != (want == "") || err != nil && !strings.Contains(err.Error(), want) {
				t.Errorf("%s, %s: want %q, got %v", kind, last, want, err)
			}
		}
	}
}

// The run names the record whose share it cannot read, or leaves it out
// with reject_rows, where the band check used to refuse the treaties.
func TestMappedTreatyUnreadRecord(t *testing.T) {
	o, csv := mappedScope(t, 2)
	o.Lines, o.Out = "term", t.TempDir()
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(csv, []byte(strings.Replace(string(raw), ",0.40\n", ",\n", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	if log, err := runCapture(t, o); err == nil || !strings.Contains(err.Error(), "record0: quota_share: in-force attribute reins_share is blank") {
		t.Fatalf("got %v\n%s", err, log)
	}
	o.RejectRows = true
	if log, err := runCapture(t, o); err != nil {
		t.Fatalf("%v\n%s", err, log)
	}
}

func mappedScope(t testing.TB, n int) (Options, string) {
	t.Helper()
	p := scopeModel(t)
	line, rows := mappedTerm(t, filepath.Dir(p))
	var csv strings.Builder
	csv.WriteString(rows[0] + "\n")
	_, fields, _ := strings.Cut(rows[1], ",")
	for i := range n {
		csv.WriteString("record" + strconv.Itoa(i) + "," + fields + ",0.40\n")
	}
	if err := os.WriteFile(line.Inforce, []byte(csv.String()), 0600); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	prefix, term, ok := strings.Cut(string(raw), "  - name: term\n")
	_, rest, found := strings.Cut(term, "    assumptions:")
	if !ok || !found {
		t.Fatal("term line missing from scope model")
	}
	text := prefix + "  - name: term\n    product: term\n    inforce: " + line.Inforce + "\n    inforce_layout: " + line.InforceLayout + "\n    reinsurance: " + line.Reinsurance[0].Path + "\n    assumptions:" + rest
	if err := os.WriteFile(p, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	return scopeOptions(t, p, ""), line.Inforce
}

func TestMappedTreatyScopeReads(t *testing.T) {
	o, csv := mappedScope(t, 1)
	opens := 0
	defer yamlx.SetOpenHook(func(path string) {
		if path == csv {
			opens++
		}
	})()
	if _, err := LoadScopeModel(o.Projection); err != nil {
		t.Fatal(err)
	}
	if opens != 0 {
		t.Errorf("scope discovery opened in-force %d times", opens)
	}
	for _, block := range []string{"wl", "trad"} {
		opens = 0
		o.Select = &StructureSelection{Blocks: block}
		names, sh := loadedLines(t, o)
		want := 0
		if block == "trad" {
			want = 1
			if !slices.Contains(names, "term") || sh.treaties["term"].Treaties[0].MaxShare() != 0.4 {
				t.Fatalf("selected lines %v, want term bounded at 40%%", names)
			}
		}
		if opens != want {
			t.Errorf("%s opened in-force %d times, want %d", block, opens, want)
		}
	}
	raw, err := os.ReadFile(csv)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(csv, []byte(strings.Replace(string(raw), ",0.40\n", ",0.51\n", 1)), 0600); err != nil {
		t.Fatal(err)
	}
	names, sh := loadedLines(t, o)
	if slices.Contains(names, "term") || !strings.Contains(strings.Join(sh.notes, " "), "101%") {
		t.Fatalf("over-full line not excluded: %v %v", names, sh.notes)
	}
}

// BenchmarkMappedTreatyLoad includes selection, validation and reserves,
// but no projection. Count opens separately from elapsed time.
func BenchmarkMappedTreatyLoad(b *testing.B) {
	o, csv := mappedScope(b, 10000)
	for _, block := range []string{"trad", "wl"} {
		b.Run(block, func(b *testing.B) {
			o.Select = &StructureSelection{Blocks: block}
			opens := 0
			defer yamlx.SetOpenHook(func(path string) {
				if path == csv {
					opens++
				}
			})()
			for b.Loop() {
				_, lines, err := load(o, nil)
				if err != nil || len(lines) == 0 {
					b.Fatalf("load %s: %v", block, err)
				}
			}
			b.ReportMetric(float64(opens)/float64(b.N), "inforce-opens/op")
		})
	}
}
