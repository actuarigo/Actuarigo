package reserves

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

func TestAuditModel830PostLevelGuaranteeRate(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
	mp.Traditional.PLTToAge = 92
	file := lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", "crvm", "")
	rates := "issue_year,duration_band,rate\n2000,le10,0.045\n2000,10to20,0.0425\n2000,gt20,0.035\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "rates.csv"), []byte(rates), 0600); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(mustRead(t, file), "products:", "rate_tables: {a: rates.csv}\nproducts:", 1)
	body = strings.Replace(body, "valuation_rate: {fixed: 0.045}", "valuation_rate: {table: a}", 1)
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatal(err)
	}
	// Model 830 §§4H(3), 4K(2), A-830 ¶¶11(c), 14(b), A-820 ¶8(a):
	// 92 - 40 = 52 guaranteed years, so this rate table gives 3.5%, not 4.5%.
	check(t, "maximum rate for 52 guaranteed years", pb.valuationRate, 0.035, 1e-12)
}

func TestModel830PreservesSeparateNonforfeitureBand(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
	mp.Traditional.PLTToAge = 92
	file := lifeBasisFile(t, projection.ProductTerm, cso17, "0.045", "crvm", "")
	rates := "issue_year,duration_band,rate\n2000,le10,0.0575\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "nf.csv"), []byte(rates), 0600); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(mustRead(t, file), "products:", "rate_tables: {nf: nf.csv}\nproducts:", 1)
	body = strings.Replace(body, "nonforfeiture_rate: {fixed: 0.045}", "nonforfeiture_rate: {table: nf}", 1)
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.resolve(projection.ProductTerm, &mp)
	if err != nil {
		t.Fatalf("the existing 10-year nonforfeiture rate must still resolve: %v", err)
	}
	check(t, "fixed valuation rate", pb.valuationRate, .045, 1e-12)
	check(t, "separate explicit nonforfeiture rate", pb.nonforfeitureRate, .0575, 1e-12)
}

func TestModel830GuaranteeRateIgnoresMortalityEndAge(t *testing.T) {
	mp := xxxPoint(t, []float64{0, 1, 1, 1, 1, 1, 1, 1, 1, 1, 1})
	mp.Sex, mp.IssueAge, mp.Traditional.PLTToAge = assumptions.Male, 82, 106
	file := lifeBasisFile(t, projection.ProductTerm, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", "0.045", "crvm", "")
	rates := "issue_year,duration_band,rate\n2000,le10,0.045\n2000,10to20,0.0425\n2000,gt20,0.0375\n"
	if err := os.WriteFile(filepath.Join(filepath.Dir(file), "rates.csv"), []byte(rates), 0600); err != nil {
		t.Fatal(err)
	}
	body := strings.Replace(mustRead(t, file), "products:", "rate_tables: {a: rates.csv}\nproducts:", 1)
	body = strings.Replace(body, "valuation_rate: {fixed: 0.045}", "valuation_rate: {table: a}", 1)
	if err := os.WriteFile(file, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		level, expiry, years int
		rate                 float64
	}{
		{10, 106, 24, .0375},
		{24, 0, 24, .0375},
		{0, 0, 18, .0425},
	} {
		mp.Traditional.CoverageYears, mp.Traditional.PLTToAge = tc.level, tc.expiry
		pb, err := b.resolve(projection.ProductTerm, &mp)
		if err != nil {
			t.Fatal(err)
		}
		// Age 82 to 106 is 24 guaranteed years, even though the
		// table's last usable age 99 would cap the stream at 18.
		if pb.guaranteeYears != tc.years {
			t.Errorf("guarantee years = %d, want %d", pb.guaranteeYears, tc.years)
		}
		check(t, "maximum valuation rate from contractual guarantee", pb.valuationRate, tc.rate, 1e-12)
	}
}

func TestModel830GuaranteeRatePreservesBlankMappedExpiry(t *testing.T) {
	dir := t.TempDir()
	layoutPath := filepath.Join(dir, "layout.yaml")
	layoutText := `name: mapped expiry
file: {type: delimited, delimiter: pipe, header: false}
fields:
  id: {position: 1}
  sex: {value: M}
  issue_age: {value: 94}
  issue_date: {value: "20000101", date_format: YYYYMMDD}
  face: {value: 100000}
  policy_count: {value: 1}
  premium_mode: {value: annual}
  modal_premium: {value: 20000}
  coverage_to_age: {position: 2}
`
	if err := os.WriteFile(layoutPath, []byte(layoutText), 0600); err != nil {
		t.Fatal(err)
	}
	layout, err := projection.LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	points, err := projection.ReadInforce(strings.NewReader("blank|\nexplicit|121\n"), layout, projection.ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	for _, mp := range points {
		if got := mp.CoverageMonths(); got != (121-94)*12 {
			t.Fatalf("%s projection coverage = %d months, want %d", mp.ID, got, (121-94)*12)
		}
	}
	for _, sparse := range []bool{false, true} {
		file := lifeBasisFile(t, projection.ProductTerm, "../tables/USA_Mortality/1980_cso_ultimate_alb.csv", "0.05", "crvm", "")
		rates := "issue_year,duration_band,rate\n2000,le10,0.05\n"
		if !sparse {
			rates += "2000,gt20,0.03\n"
		}
		if err := os.WriteFile(filepath.Join(filepath.Dir(file), "rates.csv"), []byte(rates), 0600); err != nil {
			t.Fatal(err)
		}
		body := strings.Replace(mustRead(t, file), "products:", "rate_tables: {a: rates.csv}\nproducts:", 1)
		body = strings.Replace(body, "valuation_rate: {fixed: 0.05}", "valuation_rate: {table: a}", 1)
		if err := os.WriteFile(file, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
		b, err := loadUSStatBasis(file)
		if err != nil {
			t.Fatal(err)
		}
		// Last mortality age 99 inclusive gives 100 - 94 = 6 years,
		// whereas a stated expiry gives 121 - 94 = 27 years.
		for i, want := range []struct {
			years int
			rate  float64
		}{{100 - 94, .05}, {121 - 94, .03}} {
			mp := &points[i]
			pb, err := b.resolve(projection.ProductTerm, mp)
			if sparse && i == 1 {
				if err == nil || !strings.Contains(err.Error(), "gt20") {
					t.Fatalf("explicit long contract should require the absent gt20 rate, got %v", err)
				}
				continue
			}
			if err != nil {
				t.Fatalf("%s expiry, sparse=%t: %v", mp.ID, sparse, err)
			}
			if pb.guaranteeYears != want.years {
				t.Errorf("%s guarantee years = %d, want %d", mp.ID, pb.guaranteeYears, want.years)
			}
			check(t, mp.ID+" maximum valuation interest", pb.valuationRate, want.rate, 1e-12)
		}
	}
}
