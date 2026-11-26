package assumptions

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTableMetadataRoundTrip(t *testing.T) {
	want := TableMetadata{
		Name: "Example", Source: "Publication, revision 1", Units: "per 1,000",
		Between: "step", PastLastRow: "hold", PastLastColumn: PastColumnContinueByAge,
	}
	var b bytes.Buffer
	b.WriteString("\ufeff# Publication, revision 1\n")
	if _, err := want.WriteTo(&b); err != nil {
		t.Fatal(err)
	}
	b.WriteString("issue_age,policy_year,rate\n40,1,0.01\n")
	got, err := ReadTableMetadata(&b)
	if err != nil || got != want {
		t.Fatalf("metadata = %+v, %v, want %+v", got, err, want)
	}
}

func TestUnmarkedTableCommentsDoNotDeclareRules(t *testing.T) {
	headers := "# units: arbitrary legacy note\n# between rows: an unrecognized legacy note\n"
	got, err := ReadTableMetadata(strings.NewReader(headers + "attained_age,rate\n0,0.001\n"))
	if err != nil || got != (TableMetadata{}) {
		t.Fatalf("legacy comments gave metadata %+v, %v", got, err)
	}
	if _, err := ReadSelectUltimateCSV("legacy comments", strings.NewReader(headers+"attained_age,rate\n0,0.001\n")); err != nil {
		t.Fatal(err)
	}
}

func TestMisspelledTableRule(t *testing.T) {
	for _, rule := range []string{"past last colum: continue_by_attained_age", "past last column: continue_by_attained_ag"} {
		text := "# actuarigo table: 1\n# " + rule + "\nissue_age,policy_year,rate\n40,1,0.01\n"
		if _, err := ReadSelectUltimateCSV("rates.csv", strings.NewReader(text)); err == nil || !strings.Contains(err.Error(), "rates.csv: line 2") {
			t.Errorf("rule %q: expected an error naming the file and line, got %v", rule, err)
		}
	}
}

func TestTableMetadataUnitsMatchReader(t *testing.T) {
	const rows = "attained_age,rate\n40,0.0002\n"
	const plain = "# actuarigo table: 1\n# units: rate\n"
	const perThousand = "# actuarigo table: 1\n# units: per 1,000\n"
	for _, test := range []struct {
		name, body string
		read       func(string, io.Reader) (*SelectUltimateTable, error)
		wantError  bool
	}{
		{"mortality decimal", plain, ReadSelectUltimateCSV, false},
		{"mortality per thousand", perThousand, ReadSelectUltimateCSV, true},
		{"COI decimal", plain, ReadCOITableCSV, true},
		{"COI per thousand", perThousand, ReadCOITableCSV, false},
		{"mortality without metadata", "", ReadSelectUltimateCSV, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			table, err := test.read("rates.csv", strings.NewReader(test.body+rows))
			if test.wantError {
				if err == nil || !strings.Contains(err.Error(), "this input expects") {
					t.Fatalf("expected a units mismatch, got %v", err)
				}
				return
			}
			if err != nil || table.Qx(40, 1) != 0.0002 {
				t.Fatalf("the matching rate should be read as written, got %v, %v", table, err)
			}
		})
	}
	p := filepath.Join(t.TempDir(), "lapse.csv")
	if err := os.WriteFile(p, []byte(perThousand+"policy_year,rate\n1,0.001\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRateTable("", p, "lapse.rates_table", nil); err == nil || !strings.Contains(err.Error(), "expects \"rate\"") {
		t.Fatalf("expected a lapse-rate units mismatch, got %v", err)
	}
	if _, err := LoadFromTable("", p, "lapse.rates_by_policy_year", FromTableList, nil, nil, ""); err == nil || !strings.Contains(err.Error(), "expects \"rate\"") {
		t.Fatalf("expected a generic lapse-rate units mismatch, got %v", err)
	}
	basis := writeBasis(t, strings.Replace(validYAML, "lapse_by_policy_year: []", "lapse:\n  rates_by_policy_year: {from_table: "+p+"}", 1))
	if _, err := LoadBasis(basis); err == nil || !strings.Contains(err.Error(), "expects \"rate\"") {
		t.Fatalf("expected the same units mismatch when loading the basis, got %v", err)
	}
}

func TestMortalityTableMetadataAndPick(t *testing.T) {
	p := writeBasis(t, validYAML)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(filepath.Dir(p), name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	rows := "issue_age,policy_year,rate\n40,1,0.01\n40,2,0.02\n42,1,0.05\n42,2,0.06\n"
	write("select.csv", "# actuarigo table: 1\n# between rows: interpolate\n# past last row: hold\n# past last column: continue_by_attained_age\n"+rows)
	write("plain.csv", rows)
	write("old.csv", "issue_age,dur1,ultimate\n40,0.01,0.02\n")
	for _, tc := range []struct {
		pick string
		want float64
	}{
		{"select.csv", 0.04},
		{"plain.csv", 0.02},
		{"{file: select.csv, past_last_column: hold}", 0.02},
		{"{file: select.csv, between: step}", 0.02},
		{"{file: plain.csv, past_last_column: continue_by_attained_age}", 0.02},
	} {
		t.Run(tc.pick, func(t *testing.T) {
			m := strings.Replace(validYAML, "table: TABLE", "table: "+tc.pick, 1)
			write("basis.yaml", m)
			b, err := LoadBasis(p)
			if err != nil {
				t.Fatal(err)
			}
			pb, err := b.For(Policy{IssueAge: 40})
			if err != nil {
				t.Fatal(err)
			}
			if got := pb.Mortality.Table.Qx(40, 3); got < tc.want-1e-15 || got > tc.want+1e-15 {
				t.Errorf("q(40, 3) = %g, want %g", got, tc.want)
			}
		})
	}
	write("basis.yaml", strings.Replace(validYAML, "table: TABLE", "table: old.csv", 1))
	if _, err := LoadBasis(p); err == nil || !strings.Contains(err.Error(), "tools/convert_select_ultimate") {
		t.Fatalf("obsolete layout should name the conversion tool, got %v", err)
	}
}

func TestDecrementTableReadsPolicyClockAtAnniversaries(t *testing.T) {
	p := writeBasis(t, strings.Replace(validYAML, "table: TABLE", "table: clock.csv", 1))
	table := "calendar_year,projection_year,rate\n2024,1,0.01\n2024,2,0.02\n2026,1,0.03\n2026,2,0.04\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(p), "clock.csv"), []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := LoadBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	policy := Policy{IssueAge: 40, Clock: PolicyClock{Start: 2026*12 + 1, Duration: 18}}
	pb, err := b.For(policy)
	if err != nil {
		t.Fatal(err)
	}
	for year, want := range []float64{0.01, 0.01, 0.03, 0.04} {
		if got := pb.Mortality.Table.Qx(40, year+1); got != want {
			t.Errorf("year %d = %g, want %g", year+1, got, want)
		}
	}
	if _, err := b.MortalityFor(Policy{IssueAge: 40}); err == nil || !strings.Contains(err.Error(), "needs the policy's calendar and projection dates") {
		t.Fatalf("missing projection clock: %v", err)
	}
}

func TestGenericListContinuesByAttainedAge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rates.csv")
	table := "# actuarigo table: 1\n# past last column: continue_by_attained_age\n" +
		"policy_year,issue_age,rate\n1,40,0.01\n2,40,0.02\n1,41,0.03\n2,41,0.04\n1,42,0.05\n2,42,0.06\n"
	if err := os.WriteFile(p, []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	policy := Policy{IssueAge: 40}
	for _, monthly := range []bool{false, true} {
		for _, tc := range []struct {
			pick string
			want float64
		}{{"", 0.04}, {"hold", 0.02}} {
			v, err := loadRateTableReading("", &rateTableFile{File: p, PastColumn: tc.pick}, "lapse.rates_table", PolicyTableIndexes(), monthly)
			if err != nil {
				t.Fatal(err)
			}
			r, err := v.For(policy)
			if err != nil {
				t.Fatal(err)
			}
			ix := ListIndexFor(v, policy)
			if got := RepeatingVector(r).AtMonth(ix, 24); got != tc.want {
				t.Errorf("monthly %t, pick %q: year 3 = %g, want %g", monthly, tc.pick, got, tc.want)
			}
		}
	}
}

func TestStandardPremiumContinuesByAttainedAge(t *testing.T) {
	p := filepath.Join(t.TempDir(), "rates.csv")
	table := "# actuarigo table: 1\n# past last column: continue_by_attained_age\n" +
		"issue_age,policy_year,rate\n40,1,1\n40,2,2\n41,1,3\n41,2,4\n"
	if err := os.WriteFile(p, []byte(table), 0o644); err != nil {
		t.Fatal(err)
	}
	pr, err := LoadPremiumRateCSV(p)
	if err != nil {
		t.Fatal(err)
	}
	rates, err := pr.Rates("rate_table", Policy{IssueAge: 40})
	if err != nil {
		t.Fatal(err)
	}
	for year, want := range []float64{1, 2, 4, 4} {
		if got := rates.At(year + 1); got != want {
			t.Errorf("year %d = %g, want %g", year+1, got, want)
		}
	}
}
