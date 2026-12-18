package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// flatCSV writes the CSV a flat rate stands for, built here on its own:
// header, then ages 0 to 120 with cols rates each.
func flatCSV(t *testing.T, head string, rate string, cols int) string {
	t.Helper()
	var b strings.Builder
	b.WriteString(head)
	for j := 1; j <= cols && cols > 1; j++ {
		fmt.Fprintf(&b, ",%d", j)
	}
	if cols == 1 {
		b.WriteString(",rate")
	}
	b.WriteString("\n")
	for age := 0; age <= 120; age++ {
		fmt.Fprintf(&b, "%d%s\n", age, strings.Repeat(","+rate, cols))
	}
	p := filepath.Join(t.TempDir(), "flat.csv")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// stdFlatCSV writes the standard table a flat rate stands for (TB5): ages
// 0 to 120 by index (and policy years 1 to years, when above 0), rate.
func stdFlatCSV(t *testing.T, index, rate string, years int) string {
	t.Helper()
	var b strings.Builder
	if years > 0 {
		fmt.Fprintf(&b, "%s,policy_year,rate\n", index)
	} else {
		fmt.Fprintf(&b, "%s,rate\n", index)
	}
	for age := 0; age <= 120; age++ {
		if years == 0 {
			fmt.Fprintf(&b, "%d,%s\n", age, rate)
		}
		for y := 1; y <= years; y++ {
			fmt.Fprintf(&b, "%d,%d,%s\n", age, y, rate)
		}
	}
	p := filepath.Join(t.TempDir(), "flat.csv")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// A flat rate in place of a table file loads as the table holding that
// rate everywhere, for every table a table key may name (UI03): the same
// table as the CSV file of that rate at every age (and every policy year
// for a table by year), whatever its name.
func TestFlatRateIsTheConstantTable(t *testing.T) {
	same := func(what string, flat, file any, name func(any)) {
		t.Helper()
		name(flat)
		name(file)
		if !reflect.DeepEqual(flat, file) {
			t.Errorf("%s: the flat rate's table differs from its CSV's", what)
		}
	}
	suName := func(x any) { x.(*SelectUltimateTable).Name = "" }
	{
		flat, err := LoadSelectUltimateCSV("0.002")
		if err != nil {
			t.Fatal(err)
		}
		file, err := LoadSelectUltimateCSV(flatCSV(t, "attained_age", "0.002", 1))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range [][2]int{{0, 1}, {35, 1}, {35, 40}, {80, 3}, {120, 1}} {
			if q := flat.Qx(c[0], c[1]); q != 0.002 {
				t.Errorf("mortality q(%d, year %d) = %v, want 0.002", c[0], c[1], q)
			}
		}
		same("mortality", flat, file, suName)
	}
	{
		flat, err := LoadCOITableCSV(" 1.25 ")
		if err != nil {
			t.Fatal(err)
		}
		file, err := LoadCOITableCSV(flatCSV(t, "attained_age", "1.25", 1))
		if err != nil {
			t.Fatal(err)
		}
		if q := flat.Qx(45, 10); q != 1.25 {
			t.Errorf("COI per 1,000 = %v, want 1.25", q)
		}
		same("COI", flat, file, suName)
	}
	{
		flat, err := LoadDividendScaleCSV("3.5")
		if err != nil {
			t.Fatal(err)
		}
		file, err := LoadDividendScaleCSV(stdFlatCSV(t, "issue_age", "3.5", 121))
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range [][2]int{{0, 1}, {35, 1}, {35, 86}, {120, 1}, {0, 121}} {
			if x, err := flat.Per1000(c[0], c[1]); err != nil || x != 3.5 {
				t.Errorf("dividend scale (%d, year %d) = %v %v, want 3.5", c[0], c[1], x, err)
			}
		}
		same("dividend scale", flat, file, func(x any) { x.(*DividendScale).Name, x.(*DividendScale).grid.name = "", "" })
	}
	{
		flat, err := LoadSurrenderChargeCSV("40")
		if err != nil {
			t.Fatal(err)
		}
		file, err := LoadSurrenderChargeCSV(stdFlatCSV(t, "issue_age", "40", 121))
		if err != nil {
			t.Fatal(err)
		}
		if x, ok := flat.Per1000(50, 30); !ok || x != 40 {
			t.Errorf("surrender charge = %v %v, want 40", x, ok)
		}
		same("surrender charge", flat, file, func(x any) { x.(*SurrenderChargeTable).Name, x.(*SurrenderChargeTable).grid.name = "", "" })
	}
	for _, c := range []struct {
		what     string
		positive bool
		hi       float64
		rate     string
	}{{"purchase rates", true, 1, "0.45"}, {"cash values", false, 1, "0.3"}} {
		flat, err := LoadAgeRatesCSV(c.rate, c.what, c.positive, c.hi)
		if err != nil {
			t.Fatal(err)
		}
		file, err := LoadAgeRatesCSV(stdFlatCSV(t, "attained_age", c.rate, 0), c.what, c.positive, c.hi)
		if err != nil {
			t.Fatal(err)
		}
		if x, err := flat.Rate(77); err != nil || fmt.Sprint(x) != c.rate {
			t.Errorf("%s at 77 = %v %v, want %s", c.what, x, err, c.rate)
		}
		same(c.what, flat, file, func(x any) { x.(*AgeRates).Name, x.(*AgeRates).std.grid.name = "", "" })
	}
}

// A flat rate is checked as the table's cells are: a mortality rate above
// 1, a COI rate above 1,000 or a purchase rate of 0 is an error.
func TestFlatRateBounds(t *testing.T) {
	if _, err := LoadSelectUltimateCSV("1.5"); err == nil || !strings.Contains(err.Error(), "bad rate") {
		t.Errorf("mortality 1.5: %v", err)
	}
	if _, err := LoadCOITableCSV("1500"); err == nil || !strings.Contains(err.Error(), "bad rate") {
		t.Errorf("COI 1500: %v", err)
	}
	if _, err := LoadAgeRatesCSV("0", "purchase rates", true, 1); err == nil {
		t.Error("purchase rate 0: no error")
	}
}

// In a basis: mortality.table a number is every policy's flat rate, and
// an in-force code may name a flat rate or a file (from_inforce, codes);
// the dividend scale and the PUA rates take a number too.
func TestFlatRateInBasis(t *testing.T) {
	b, err := LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: 0.004\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{Sex: Female, IssueAge: 60})
	if err != nil {
		t.Fatal(err)
	}
	if q := pb.Mortality.Table.Qx(60, 5); q != 0.004 || b.NoMortalityTable {
		t.Errorf("flat mortality q = %v", q)
	}
	male, _ := filepath.Abs("../testdata/tables/2015_preneed_basic_male_alb.csv")
	b, err = LoadBasis(writeBasis(t, strings.Replace(validYAML, "  table: TABLE\n", "  table: {from_inforce: mort_table, codes: {GI: 0.01, SI: "+male+"}}\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	gi, err := b.For(withAttrs(Male, 40, "A", map[string]string{"mort_table": "GI"}))
	if err != nil || gi.Mortality.Table.Qx(40, 2) != 0.01 {
		t.Errorf("code GI: %v", err)
	}
	si, err := b.For(withAttrs(Male, 40, "A", map[string]string{"mort_table": "SI"}))
	if err != nil || si.Mortality.Table.Qx(40, 2) == 0.01 {
		t.Errorf("code SI: %v", err)
	}
	d, err := LoadBasis(writeParBasis(t, "dividends:\n  scale:\n    table: 2.5\n  pua_purchase_rate: {table: 0.4}\n  pua_cash_value_rate: {table: 0.35}\n  accumulation_rate: 0.03\n"))
	if err != nil {
		t.Fatal(err)
	}
	pd, err := d.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if x, err := pd.Dividends.Scale.Per1000(35, 7); err != nil || x != 2.5 {
		t.Errorf("flat dividend scale = %v %v", x, err)
	}
	if x, _ := pd.Dividends.PUAPurchaseRate.Rate(50); x != 0.4 {
		t.Errorf("flat purchase rate = %v", x)
	}
	if x, _ := pd.Dividends.PUACashValueRate.Rate(50); x != 0.35 {
		t.Errorf("flat cash value = %v", x)
	}
}

// UL's COI rates and surrender charge per 1,000 take a flat rate too.
func TestFlatRateUniversalLife(t *testing.T) {
	ul := strings.Replace(strings.Replace(universalLifeYAML, "    table: coi.csv\n", "    table: 1.8\n", 1), "    table: sc.csv\n", "    table: 25\n", 1)
	b, err := LoadBasis(writeULBasis(t, ul))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(Policy{IssueAge: 45})
	if err != nil {
		t.Fatal(err)
	}
	u := pb.UniversalLife
	if q := u.COITable.Qx(45, 12); q != 1.8 {
		t.Errorf("flat COI = %v", q)
	}
	if x, ok := u.SurrenderCharge.Per1000(45, 9); !ok || x != 25 {
		t.Errorf("flat surrender charge = %v %v", x, ok)
	}
}

// The annuity purchase basis' mortality (annuitization_purchase and the
// maturity income) takes a flat rate, and varies by policy: by in-force
// codes, each code a file or a flat rate.
func TestFlatRateAnnuityPurchaseMortality(t *testing.T) {
	iam, _ := filepath.Abs("../tables/USA_Mortality/2012_iam_period_anb.csv")
	b, err := loadFixture(t, fdaWithMinimum(t, "    annuitization_purchase: {mortality: 0.01, rate: 0.015}\n"))
	if err != nil {
		t.Fatal(err)
	}
	pp, err := b.AccountValue.AnnuitizationPurchase.For(Policy{})
	if err != nil || pp.Mortality.Qx(70, 1) != 0.01 || pp.MortalityPath != "0.01" {
		t.Fatalf("flat purchase mortality: %v %+v", err, pp)
	}
	b, err = loadFixture(t, fdaWithMinimum(t, "    annuitization_purchase: {mortality: {from_inforce: ap_table, codes: {F: 0.02, I: "+iam+"}}, rate: 0.015}\n"))
	if err != nil {
		t.Fatal(err)
	}
	ap := b.AccountValue.AnnuitizationPurchase
	f, errF := ap.For(withAttrs(Male, 60, "A", map[string]string{"ap_table": "F"}))
	i, errI := ap.For(withAttrs(Male, 60, "A", map[string]string{"ap_table": "I"}))
	if errF != nil || errI != nil || f.Mortality.Qx(70, 1) != 0.02 || i.Mortality == nil || i.Mortality.Name != iam {
		t.Fatalf("codes: %v %v", errF, errI)
	}
	if _, err := ap.For(withAttrs(Male, 60, "A", map[string]string{"ap_table": "X"})); err == nil {
		t.Error("a code not in codes: no error")
	}
	if !slices.Contains(b.Attributes(), "ap_table") {
		t.Errorf("the attribute is not named: %v", b.Attributes())
	}
}

// The PUA scale takes a flat rate, and varies by policy.
func TestFlatRatePUAScale(t *testing.T) {
	d, err := LoadBasis(writeParBasis(t, "dividends:\n  scale:\n    table: scale.csv\n  pua_scale: {table: 4.5}\n  pua_purchase_rate: {table: purchase.csv}\n  accumulation_rate: 0.03\n"))
	if err != nil {
		t.Fatal(err)
	}
	pd, err := d.For(Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	if x, err := pd.Dividends.PUAScale.Per1000(35, 2); err != nil || x != 4.5 {
		t.Errorf("flat PUA scale = %v %v", x, err)
	}
	d, err = LoadBasis(writeParBasis(t, "dividends:\n  scale:\n    table: scale.csv\n  pua_scale:\n    table:\n      - {plan: P2, value: 1.5}\n      - {value: pua.csv}\n  pua_purchase_rate: {table: purchase.csv}\n  accumulation_rate: 0.03\n"))
	if err != nil {
		t.Fatal(err)
	}
	p2, err2 := d.For(Policy{IssueAge: 35, PlanCode: "P2"})
	p1, err1 := d.For(Policy{IssueAge: 35, PlanCode: "P1"})
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if x, _ := p2.Dividends.PUAScale.Per1000(35, 3); x != 1.5 {
		t.Errorf("P2's PUA scale = %v, want 1.5", x)
	}
	if x, _ := p1.Dividends.PUAScale.Per1000(35, 3); x != 5.0 {
		t.Errorf("P1's PUA scale = %v, want pua.csv's 5.0", x)
	}
}

// A flat rate at a table key is not a file the basis read, written as a
// number or as quoted text, in the file or in a base it extends: every
// product's COI table (UL, IUL, ISWL) and the mortality table are read as
// the flat rate, and Basis.InputFiles (run_inputs.csv's tables) lists no
// number.
func TestFlatRateIsNotAnInputFile(t *testing.T) {
	td, _ := filepath.Abs("../testdata")
	for _, c := range []struct{ fixture, block string }{
		{"liability_assumptions_ul.yaml", "universal_life"},
		{"liability_assumptions_iul.yaml", "indexed_universal_life"},
		{"liability_assumptions_iswl.yaml", "interest_sensitive_whole_life"},
	} {
		for _, rate := range []string{"6.00", `"6.00"`} {
			dir := t.TempDir()
			over := "  coi:\n    table: " + rate + "\nmortality:\n  table: " + strings.ReplaceAll(rate, "6.00", "0.004") + "\n"
			base := filepath.Join(dir, "base.yaml")
			// The fixture's own paths resolved where it lives: the base in
			// another folder than the file extending it, so extends rewrites.
			if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
				t.Fatal(err)
			}
			text := "extends: " + filepath.Join(td, c.fixture) + "\n" + c.block + ":\n" + over
			if err := os.WriteFile(base, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
			top := filepath.Join(dir, "sub", "top.yaml")
			if err := os.WriteFile(top, []byte("extends: ../base.yaml\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			b, err := loadFixture(t, top)
			if err != nil {
				t.Fatalf("%s %s: %v", c.block, rate, err)
			}
			for _, f := range b.InputFiles {
				if strings.Contains(f.Path, "6.00") || strings.Contains(f.Path, "0.004") {
					t.Errorf("%s %s: %s listed as a file (%s)", c.block, rate, f.Path, f.Key)
				}
			}
			pb, err := b.For(Policy{IssueAge: 45})
			if err != nil {
				t.Fatalf("%s %s: %v", c.block, rate, err)
			}
			if q := pb.Mortality.Table.Qx(45, 3); q != 0.004 {
				t.Errorf("%s %s: flat mortality %v", c.block, rate, q)
			}
			var coi *SelectUltimateTable
			switch {
			case pb.UniversalLife != nil:
				coi = pb.UniversalLife.COITable
			case pb.IndexedUniversalLife != nil:
				coi = pb.IndexedUniversalLife.PolicyUL.COITable
			case pb.ISWL != nil:
				coi = pb.ISWL.COITable
			}
			if coi == nil || coi.Qx(45, 3) != 6 {
				t.Errorf("%s %s: flat COI not read", c.block, rate)
			}
		}
	}
}
