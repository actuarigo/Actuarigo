package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// Smoker and class on life products (SPEC_I4).

// underwritingModel is a term line on the standard layout less its smoker
// field (or with it, mapSmoker), whose mortality table is keyed by sex and
// smoker, with a composite block for each sex or (composite false) none;
// the file's smoker column holds smoker, with N on one row.
func underwritingModel(t *testing.T, composite, mapSmoker bool) *Server {
	t.Helper()
	dir := t.TempDir()
	var tb strings.Builder
	tb.WriteString("sex,smoker,attained_age,rate\n")
	for _, sx := range []string{"M", "F"} {
		for _, sm := range []string{"", "NS", "SM"} {
			if sm == "" && !composite {
				continue
			}
			for a := 0; a <= 120; a++ {
				fmt.Fprintf(&tb, "%s,%s,%d,%g\n", sx, sm, a, 0.001+float64(a)/200)
			}
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("vbt.csv", tb.String())
	basis, err := os.ReadFile("../../testdata/liability_assumptions_term.yaml")
	if err != nil {
		t.Fatal(err)
	}
	b := strings.Replace(string(basis), "table: ../tables/USA_Mortality/2015_preneed_basic_alb.csv", "table: vbt.csv", 1)
	if b == string(basis) {
		t.Fatal("the term basis' mortality table moved")
	}
	write("basis.yaml", b)
	lay, err := os.ReadFile("../../testdata/inforce/actuarigo_standard.yaml")
	if err != nil {
		t.Fatal(err)
	}
	l := string(lay)
	if !mapSmoker {
		l = strings.Replace(l, "  smoker:          {column: smoker}\n", "", 1)
	}
	write("standard.yaml", l)
	write("inforce.csv", "id,plan_code,sex,issue_age,issue_date,face,face_growth,policy_count,premium_mode,pay_years,modal_premium,rop,rop_years,rop_interest,graded,graded_pcts,coverage_years,coverage_to_age,uw_class,smoker,cohort\n"+
		"T10_M30_A,T10,M,30,2018-03-01,250000,0.00,200,annual,10,210.00,N,,,N,,10,,standard,smoker,test\n"+
		"T10_F45_M,T10,F,45,2021-07-01,500000,0.00,80,monthly,10,48.00,N,,,N,,10,,standard,N,test\n")
	write("projection.yaml", "valuation_date: 2026-01-31\nlines_of_business:\n"+
		"  - {name: a, product: term, inforce: inforce.csv, inforce_layout: standard.yaml, assumptions: basis.yaml}\n")
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}
}

// The summary's Varies includes the key columns of the keyed tables the
// basis loads, though no rule names them, and Tables says which have a
// composite block. A table with no composite for a field the format does
// not read is the class note's: the run would stop.
func TestSummaryVariesByKeyedTables(t *testing.T) {
	sum, err := underwritingModel(t, true, false).summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if !slices.Contains(sum.Varies, "smoker") || !slices.Contains(sum.Varies, "sex") || slices.Contains(sum.Varies, "uw_class") {
		t.Errorf("varies %v, want sex and smoker (the table's key columns)", sum.Varies)
	}
	if len(sum.Tables) != 1 || filepath.Base(sum.Tables[0].Name) != "vbt.csv" || !slices.Equal(sum.Tables[0].Keys, []string{"sex", "smoker"}) || !slices.Equal(sum.Tables[0].Composite, []string{"smoker"}) {
		t.Errorf("tables %+v", sum.Tables)
	}
	if slices.Contains(sum.NeedsMissing, "smoker") {
		t.Errorf("needs missing %v: the composite block reads", sum.NeedsMissing)
	}

	sum, err = underwritingModel(t, false, false).summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if len(sum.Tables) != 1 || len(sum.Tables[0].Composite) != 0 {
		t.Errorf("tables %+v, want no composite", sum.Tables)
	}
	// Every policy reads a blank smoker, which the table has no rates
	// for: the class note says so, by smoker (EM_2b).
	if n := sum.ClassNote; n == nil || n.Field != "smoker" || n.Policies != 2 || !strings.Contains(n.Text(), "male, no smoker status (1), female, no smoker status (1)") {
		t.Errorf("class note %+v, want each sex with no smoker status: the table has no composite rates", n)
	}
	if slices.Contains(sum.NeedsMissing, "smoker") {
		t.Errorf("needs missing %v: the class note says it", sum.NeedsMissing)
	}

	// Read from the file, smoker is not missing, whatever the table.
	sum, err = underwritingModel(t, false, true).summaryFor("", "", "a")
	if err != nil || sum.Error != "" {
		t.Fatal(err, sum.Error)
	}
	if slices.Contains(sum.NeedsMissing, "smoker") || sum.ClassNote != nil {
		t.Errorf("needs missing %v, class note %+v, with smoker read", sum.NeedsMissing, sum.ClassNote)
	}
	// ... and a code the reader does not take is named, not guessed: the
	// coded field's codes (SPEC_V0c's code table).
	if cf := sum.Codes["smoker"]; cf == nil || cf.Unmatched != 1 || cf.UnmatchedPolicies != 1 || !slices.ContainsFunc(cf.Codes, func(c codeRow) bool { return c.Code == "N" && c.Unmatched }) {
		t.Errorf("smoker codes %+v", cf)
	}
}

// The feature table's underwritten products, and the catalogue's asked:
// smoker and class are listed on those, under Other fields on the rest.
func TestUnderwrittenProducts(t *testing.T) {
	var got []string
	for _, p := range projection.ProductTypes {
		if projection.Underwritten(p) {
			got = append(got, p)
		}
	}
	want := []string{projection.ProductPreneed, projection.ProductWholeLife, projection.ProductTerm, projection.ProductUL, projection.ProductEndowment, projection.ProductISWL, projection.ProductIUL}
	if !slices.Equal(got, want) {
		t.Errorf("underwritten %v, want %v", got, want)
	}
	for _, f := range wizardFields(projection.InforceCatalogue()) {
		switch f.Name {
		case "smoker", "uw_class":
			if !f.Other || !slices.Equal(f.Asked, want) {
				t.Errorf("%s: other %v, asked %v", f.Name, f.Other, f.Asked)
			}
		default:
			if len(f.Asked) > 0 {
				t.Errorf("%s asked on %v", f.Name, f.Asked)
			}
		}
	}
}
