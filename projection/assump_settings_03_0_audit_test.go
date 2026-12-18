package projection

import (
	"os"
	"strconv"
	"strings"
	"testing"
)

// Keep lists match code spellings, not YAML's interpretation of the scalars.
func TestAuditKeepNumericValues(t *testing.T) {
	for _, code := range []string{"007", "01", "1.50", "1e3", "0x1F", "1000000", "2026-01-31"} {
		for _, src := range []string{code, strconv.Quote(code), strconv.Quote(" " + code + " ")} {
			rules, err := ParseKeepRecords([]byte("[{field: status, not_in: [" + src + "]}]"))
			if err != nil {
				t.Fatal(err)
			}
			if got := rules[0].Values[0]; got != code {
				t.Errorf("code %s decoded as %q, want %q", src, got, code)
			}
		}
	}
	// Closed-form check: 3 rows minus the 2 excluded codes (007 and 01)
	// leaves 1 row.
	rules, err := ParseKeepRecords([]byte("[{field: status, not_in: [007, 01]}]"))
	if err != nil {
		t.Fatal(err)
	}
	l, err := LoadInforceLayout(keepLayout)
	if err != nil {
		t.Fatal(err)
	}
	csv := "id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort,status\n" +
		"K1,SPDA7,M,60,2023-03-15,1,single,1,1000,1100,,test,007\n" +
		"K2,SPDA7,F,55,2023-03-15,2,single,1,500,0,,test,01\n" +
		"K3,SPDA7,M,45,2023-03-15,1,single,1,500,520,,test,ACT\n"
	tally, _, err := KeepPreview(strings.NewReader(csv), l, "spda_a", rules, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("read %d left out %v kept %d", tally.Read, tally.LeftOut, tally.Kept)
	if tally.Kept != 1 {
		t.Fatalf("status not_in [007, 01] kept %d rows of 3, want 1 (ACT): rows 007 and 01 were not left out", tally.Kept)
	}
}

func TestAuditKeepNumericValuesLoadSettings(t *testing.T) {
	dir := t.TempDir()
	p := dir + "/projection.yaml"
	src := "valuation_date: 2026-01-31\nhorizon_years: 5\ntime_step: monthly\nlines_of_business:\n  - name: spda_a\n    product: fda\n    inforce: x.csv\n    inforce_layout: x.yaml\n    assumptions: a.yaml\n    keep_records:\n      - {field: status, not_in: [007, 01]}\n"
	if err := os.WriteFile(p, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSettings(p)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("values %q", s.Lines[0].KeepRecords[0].Values)
	if v := s.Lines[0].KeepRecords[0].Values; v[0] != "007" || v[1] != "01" {
		t.Fatalf("keep_records not_in [007, 01] read as %q", v)
	}
}

func TestKeepCodeConflictPreservesExactDecisions(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule string
		keep string
		drop string
	}{
		{"space padding", "[{field: status, in: [' A ', ' 009 '], left_out: [A]}]", " A ", "A"},
		{"YAML number", "[{field: status, in: [010, ' 009 '], left_out: ['010']}]", "8", "010"},
		{"YAML number reversed", "[{field: status, in: ['010', ' 009 '], left_out: [010]}]", "010", "8"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rules, err := ParseKeepRecords([]byte(tc.rule))
			if err != nil {
				t.Fatal(err)
			}
			// Two explicit keep decisions (the old exact code and 009
			// after removing its padding) and one explicit exclusion
			// keep 2 of these 3 rows, even when normalization collides.
			kept := 0
			for i, cell := range []string{tc.keep, "009", tc.drop} {
				match, err := rules[0].test("test", cell)
				if err != nil || match != (i < 2) {
					t.Errorf("code %q: keep = %t, err %v, want %t", cell, match, err, i < 2)
				}
				if match {
					kept++
				}
			}
			if kept != 2 {
				t.Errorf("kept %d of 3 rows, want 2", kept)
			}
		})
	}
	if _, err := ParseKeepRecords([]byte("[{field: status, in: [A], left_out: [A]}]")); err == nil {
		t.Error("the original exact conflict should still be rejected")
	}
}
