package runner

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// A UL line whose surrender charge table has a block per sex charges each
// policy its own block's rate: two policies alike but for sex open with
// cash values apart by the difference of their charges.
func TestRunULKeyedSurrenderCharge(t *testing.T) {
	proj := writeULProjection(t, false)
	dir := filepath.Dir(proj)
	td, err := filepath.Abs("../../testdata")
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, body string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	write("sc.csv", "sex,issue_age,policy_year,rate\n"+
		"M,40,1,10\nM,40,10,10\n"+ // a gap steps: years 2 to 9 read year 1's row (TB5)
		"F,40,1,20\nF,40,10,20\n")
	basis, err := os.ReadFile(filepath.Join(dir, "basis.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	old := "table: " + td + "/ul_sc_per_1000.csv"
	if !strings.Contains(string(basis), old) {
		t.Fatalf("basis has no %q", old)
	}
	write("basis.yaml", strings.Replace(string(basis), old, "table: sc.csv", 1))
	mps := readCSV(t, filepath.Join(td, "modelpoints_ul.csv"))
	var b strings.Builder
	b.WriteString(strings.Join(mps[0], ",") + "\n")
	for _, sex := range []string{"M", "F"} { // UL_B_F40: issue age 40, account value 9,500, face 200,000
		r := append([]string(nil), mps[2]...)
		r[0], r[2] = "UL_"+sex, sex
		b.WriteString(strings.Join(r, ",") + "\n")
	}
	write("mps.csv", b.String())
	p, err := os.ReadFile(proj)
	if err != nil {
		t.Fatal(err)
	}
	write("projection.yaml", strings.Replace(string(p), filepath.Join(td, "modelpoints_ul.csv"), "mps.csv", 1))

	out := t.TempDir()
	o := Options{Projection: withFixtureScenarios(t, proj), Nonforfeiture: "none", Financials: "../../testdata/financials.yaml", Out: out, PolicySummary: true}
	if err := Run(context.Background(), o); err != nil {
		t.Fatal(err)
	}
	rows := readCSV(t, filepath.Join(out, "ul", "policy_summary.csv"))
	id, cv := -1, -1
	for i, h := range rows[0] {
		switch h {
		case "id":
			id = i
		case "opening_cash_value_total":
			cv = i
		}
	}
	if id < 0 || cv < 0 {
		t.Fatalf("policy summary columns %v", rows[0])
	}
	got := map[string]float64{}
	for _, r := range rows[1:] {
		got[r[id]], _ = strconv.ParseFloat(r[cv], 64)
	}
	// 9,500 less 10 (male) or 20 (female) per 1,000 of 200,000, for all
	// the 25 policies.
	if m, f := got["UL_M"], got["UL_F"]; m != 25*(9500-2000) || f != 25*(9500-4000) {
		t.Errorf("opening cash values: male %v, female %v; want %v and %v", m, f, 25*(9500-2000), 25*(9500-4000))
	}
}
