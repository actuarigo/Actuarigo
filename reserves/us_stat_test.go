package reserves

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

const r1Basis = "../testdata/us_stat/r1_basis.yaml"

func date(t *testing.T, s string) time.Time {
	t.Helper()
	d, err := time.Parse("2006-01-02", s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// Appendix A R1 (the US statutory spec's appendix_a_worked_examples.md,
// "### R1 "): issue-date band and guarantee-duration selection. Band B's
// table stands in for the 2001 CSO (testdata/us_stat/r1_basis.yaml).
// Tolerance: exact.
func TestUSStatR1Bands(t *testing.T) {
	b, err := loadUSStatBasis(r1Basis)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id, product, issue string
		age, term          int
		band               string
		gd                 int
		dur                durationBand
		val, nf            float64
		table              string
	}{
		{"P1", projection.ProductWholeLife, "2008-12-31", 35, 0, "A", 65, durGT20, 0.045, 0.0575, "1980_cso_ultimate_alb.csv"},
		{"P2", projection.ProductWholeLife, "2009-01-01", 35, 0, "B", 86, durGT20, 0.04, 0.05, "2017_cso_loaded_anb.csv"},
		{"P3", projection.ProductTerm, "2019-12-31", 40, 20, "B", 20, dur10To20, 0.0375, 0.0475, "2017_cso_loaded_anb.csv"},
		{"P4", projection.ProductTerm, "2020-01-01", 40, 20, "C", 20, dur10To20, 0.0375, 0.0475, "2017_cso_loaded_anb.csv"},
		{"P5", projection.ProductTerm, "2026-03-15", 45, 10, "C", 10, durLE10, 0.0425, 0.0525, "2017_cso_loaded_anb.csv"},
		{"P6", projection.ProductTerm, "2026-03-15", 45, 11, "C", 11, dur10To20, 0.0375, 0.0475, "2017_cso_loaded_anb.csv"},
		{"P7", projection.ProductTerm, "2026-03-15", 30, 30, "C", 30, durGT20, 0.035, 0.045, "2017_cso_loaded_anb.csv"},
		{"P8", projection.ProductWholeLife, "2026-03-15", 35, 0, "C", 86, durGT20, 0.035, 0.045, "2017_cso_loaded_anb.csv"},
		{"P9", projection.ProductPreneed, "2016-06-01", 70, 0, "P", 30, durGT20, 0.035, 0.045, "1980_cso_ultimate_alb.csv"},
	} {
		mp := &projection.ModelPoint{ID: c.id, Sex: assumptions.Male, IssueAge: c.age, IssueDate: date(t, c.issue)}
		mp.Traditional.CoverageYears = c.term
		pb, err := b.resolve(c.product, mp)
		if err != nil {
			t.Fatalf("%s: %v", c.id, err)
		}
		if pb.band.name != c.band || pb.guaranteeYears != c.gd || pb.durationBand != c.dur ||
			pb.valuationRate != c.val || !pb.hasNonforfeiture || pb.nonforfeitureRate != c.nf || filepath.Base(pb.band.tableFile) != c.table {
			t.Errorf("%s: band %s (%s), gd %d %s, val %v, nf %v; want %s (%s), gd %d %s, val %v, nf %v", c.id,
				pb.band.name, filepath.Base(pb.band.tableFile), pb.guaranteeYears, pb.durationBand, pb.valuationRate, pb.nonforfeitureRate,
				c.band, c.table, c.gd, c.dur, c.val, c.nf)
		}
	}
	p10 := &projection.ModelPoint{ID: "P10", Sex: assumptions.Male, IssueAge: 35, IssueDate: date(t, "1988-12-31")}
	if _, err := b.resolve(projection.ProductWholeLife, p10); err == nil || !strings.Contains(err.Error(), "no valuation band covers issue date 1988-12-31") {
		t.Errorf("P10: %v, want no valuation band covers issue date 1988-12-31", err)
	}
	// A rate table without the policy's (issue year, duration band) names both.
	p := &projection.ModelPoint{ID: "X", Sex: assumptions.Male, IssueAge: 35, IssueDate: date(t, "2027-01-01")}
	if _, err := b.resolve(projection.ProductWholeLife, p); err == nil || !strings.Contains(err.Error(), "no rate for issue year 2027, duration band gt20") {
		t.Errorf("missing cell: %v", err)
	}
	// A product the file has no bands for.
	if _, err := b.resolve(projection.ProductEndowment, p); err == nil || !strings.Contains(err.Error(), "has no bands for product endowment") {
		t.Errorf("missing product: %v", err)
	}
}

// The guarantee-duration bands' edges: 10 is ≤ 10, 11 and 20 are 10–20, 21 is over 20.
func TestUSStatDurationBands(t *testing.T) {
	for years, want := range map[int]durationBand{1: durLE10, 10: durLE10, 11: dur10To20, 20: dur10To20, 21: durGT20, 86: durGT20} {
		if got := durationBandOf(years); got != want {
			t.Errorf("%d years: %s, want %s", years, got, want)
		}
	}
}

// writeBasis writes a valuation-basis file into a folder with the R1 rate
// tables, after replacing each old with its new in R1's basis.
func writeBasis(t *testing.T, edits ...string) string {
	t.Helper()
	raw, err := os.ReadFile(r1Basis)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(raw), "../../tables/", mustAbs(t, "../tables")+"/")
	for i := 0; i+1 < len(edits); i += 2 {
		if !strings.Contains(text, edits[i]) {
			t.Fatalf("no %q in the basis", edits[i])
		}
		text = strings.Replace(text, edits[i], edits[i+1], 1)
	}
	dir := t.TempDir()
	for _, f := range []string{"ny_table_a.csv", "ny_table_a_nf.csv"} {
		b, err := os.ReadFile(filepath.Join("../testdata/us_stat", f))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, f), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p := filepath.Join(dir, "basis.yaml")
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func mustAbs(t *testing.T, p string) string {
	t.Helper()
	a, err := filepath.Abs(p)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// The valuation-basis loader refuses each mistake, naming the key.
func TestUSStatBasisErrors(t *testing.T) {
	if _, err := loadUSStatBasis(writeBasis(t)); err != nil {
		t.Fatalf("R1's basis, copied: %v", err)
	}
	for _, c := range []struct {
		name  string
		edits []string
		want  string
	}{
		{"unknown key", []string{"rate_tables:", "valuation_rates: 1\nrate_tables:"}, "valuation_rates"},
		{"unknown band key", []string{"{name: P,", "{name: P, interest_rate: 0.04,"}, "interest_rate"},
		{"overlapping bands", []string{"name: B, issued_from: 2009-01-01", "name: B, issued_from: 2008-12-31"}, "products.whole_life.bands[1] overlaps products.whole_life.bands[0]"},
		{"fixed and table", []string{"valuation_rate: {fixed: 0.045}", "valuation_rate: {fixed: 0.045, table: ny_table_a}"}, "products.whole_life.bands[0].valuation_rate: give one of fixed and table, not both"},
		{"unknown rate table", []string{"valuation_rate: {table: ny_table_a}", "valuation_rate: {table: ny_table_b}"}, `products.whole_life.bands[1].valuation_rate.table: no rate table "ny_table_b"`},
		{"unknown product", []string{"  preneed:\n", "  annuity:\n"}, `products`},
		{"no products", []string{"products:", "products: {}\nunused:"}, "unused"},
		{"options key", []string{"policy_age_basis: anb}}\n  term:", "policy_age_basis: anb, deficiency: true}}\n  term:"}, `deficiency`},
		{"duplicate name", []string{"{name: C, issued_from: 2020-01-01", "{name: B, issued_from: 2020-01-01"}, `products.whole_life.bands[2].name "B" is also the name of products.whole_life.bands[1]`},
		{"missing nonforfeiture rate", []string{"valuation_rate: {table: ny_table_a}, nonforfeiture_rate: {table: ny_table_a_nf},\n         options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}}\n  term:", "valuation_rate: {table: ny_table_a},\n         options: {method: crvm, table_age_basis: anb, policy_age_basis: anb}}\n  term:"}, `products.whole_life.bands[2].nonforfeiture_rate`},
		{"rate in percent", []string{"{fixed: 0.045}", "{fixed: 4.5}"}, "products.whole_life.bands[0].valuation_rate.fixed = 4.5 looks wrong"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadUSStatBasis(writeBasis(t, c.edits...))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("got %v, want an error containing %q", err, c.want)
			}
		})
	}
	// A product absent from the file: "no products" without the key at all.
	p := filepath.Join(t.TempDir(), "basis.yaml")
	os.WriteFile(p, []byte("label: {valuation_basis: x, regulatory_regime: y}\n"), 0o644)
	if _, err := loadUSStatBasis(p); err == nil || !strings.Contains(err.Error(), `"products"`) {
		t.Fatalf("no products: %v", err)
	}
}

// A rate table's mistakes, each naming the line or the cell.
func TestUSStatRateTableErrors(t *testing.T) {
	for _, c := range []struct{ body, want string }{
		{"issue_year,band,rate\n", "the header must be issue_year,duration_band,rate"},
		{"issue_year,duration_band,rate\n2026,over20,0.04\n", "duration_band"},
		{"issue_year,duration_band,rate\n2026,gt20,NaN\n", "is not a finite number"},
		{"issue_year,duration_band,rate\n2026,gt20,4.5\n", "looks wrong"},
		{"issue_year,duration_band,rate\n2026,gt20,0.04\n2026,gt20,0.05\n", "issue year 2026, duration band gt20 is given twice"},
		{"issue_year,duration_band,rate\nyear,gt20,0.04\n", "issue_year \"year\" is not a whole number"},
	} {
		p := filepath.Join(t.TempDir(), "rates.csv")
		os.WriteFile(p, []byte(c.body), 0o644)
		if _, err := loadRateTable("t", p); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q: %v, want %q", c.body, err, c.want)
		}
	}
}

// us_stat reads its legacy settings file (statutory_basis) and takes no
// anchor.
func TestUSStatConfig(t *testing.T) {
	b, err := NewStatutory("../testdata/us_stat/r1_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	if b.Method != "us_stat" || !strings.Contains(b.Name(), "unvetted") {
		t.Fatalf("method %q, name %q", b.Method, b.Name())
	}
	if !slices.Contains(Methods(), "us_stat") {
		t.Fatalf("Methods() = %v", Methods())
	}
	basis := mustAbs(t, "../testdata/us_stat/r1_basis.yaml")
	for _, c := range []struct {
		s    projection.ReserveSetting
		want string
	}{
		{projection.ReserveSetting{Method: "us_stat", StatutoryBasis: basis, Anchor: "ledger"}, "reserve_method us_stat takes no reserve_anchor"},
		{projection.ReserveSetting{Method: "us_stat", StatutoryBasis: basis, AnchorMissingGroups: "unscaled"}, "reserve_method us_stat takes no reserve_anchor_missing_groups"},
		{projection.ReserveSetting{Method: "us_stat", StatutoryBasis: filepath.Join(t.TempDir(), "missing.yaml")}, "statutory_basis: "},
	} {
		if _, err := New(c.s, false); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.s, err, c.want)
		}
	}
	// The other methods read no settings file: a product may name one for
	// a US statutory valuation, whatever its reserve method.
	for _, m := range []string{"pv_cash_flows", "cash_value", "account_value"} {
		if b, err := New(projection.ReserveSetting{Method: m, StatutoryBasis: basis}, false); err != nil || b.Method != m || b.SourceFile != "" {
			t.Errorf("%s with a settings file: %+v, %v", m, b, err)
		}
	}
	if b.SourceFile != "../testdata/us_stat/r1_basis.yaml" || len(b.SourceSHA256) != 64 {
		t.Errorf("us_stat's file %q, sha %q: want the settings file's", b.SourceFile, b.SourceSHA256)
	}
}

// CheckLine refuses every product until its statutory method is
// registered, naming the spec that adds it; the life products (USL01_2a)
// and spia (USL01_2c) have theirs, given bands in the basis.
func TestUSStatCheckLine(t *testing.T) {
	b, err := NewStatutory("../testdata/us_stat/r1_basis.yaml", false)
	if err != nil {
		t.Fatal(err)
	}
	for product, want := range map[string]string{
		projection.ProductSPIA:      "valuation basis ../testdata/us_stat/r1_basis.yaml has no bands for product spia",
		projection.ProductFDA:       "valuation basis ../testdata/us_stat/r1_basis.yaml has no bands for product fda",
		projection.ProductUL:        "valuation basis ../testdata/us_stat/r1_basis.yaml has no bands for product ul", // USL02_1 Phase 4
		projection.ProductIUL:       "valuation basis ../testdata/us_stat/r1_basis.yaml has no bands for product iul",
		projection.ProductFIA:       "valuation basis ../testdata/us_stat/r1_basis.yaml has no bands for product fia",
		projection.ProductEndowment: "has no bands for product endowment",
	} {
		if err := b.CheckLine(product, true); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", product, err, want)
		}
	}
	// Unbound, or bound to a product with no method, the method refuses to run.
	if _, err := b.PolicyReserves(&projection.Summary{}, &projection.CashFlows{}); err == nil {
		t.Error("us_stat reserved with no product bound")
	}
	for _, p := range []string{projection.ProductWholeLife, projection.ProductPreneed, projection.ProductTerm} {
		if err := b.CheckLine(p, false); err != nil {
			t.Errorf("%s: %v", p, err)
		}
	}
	if _, err := b.ForProduct(projection.ProductFDA).PolicyReserves(&projection.Summary{}, &projection.CashFlows{}); err == nil || !strings.Contains(err.Error(), "no bands for product fda") {
		t.Errorf("bound to fda: %v", err)
	}
	// ForProduct copies: the shared basis stays unbound.
	if b.ReserveBasis.(*USStat).product != "" {
		t.Error("ForProduct changed the shared basis")
	}
}

// A valuation-basis file may extend another: the base's table and rate
// table paths stay relative to the base.
func TestUSStatBasisExtends(t *testing.T) {
	p := filepath.Join(t.TempDir(), "child.yaml")
	body := "extends: " + mustAbs(t, r1Basis) + "\nlabel: {valuation_basis: child, regulatory_regime: \"US statutory (NAIC), unvetted\"}\n"
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	b, err := loadUSStatBasis(p)
	if err != nil {
		t.Fatal(err)
	}
	mp := &projection.ModelPoint{ID: "P9", Sex: assumptions.Male, IssueAge: 70, IssueDate: date(t, "2016-06-01")}
	pb, err := b.resolve(projection.ProductPreneed, mp)
	if err != nil || pb.band.name != "P" || pb.valuationRate != 0.035 || b.label.ValuationBasis != "child" {
		t.Fatalf("%+v, %v", pb, err)
	}
}

// A term record with plt_to_age is refused on us_stat until Model 830 is in
// A post-level term record is valued under Model 830 only (USL02_1 Phase 3
// lifts Phase 1's refusal): a band with model_830: false refuses it, and a
// record the projection set up no post-level phase for is refused naming
// the block; the guaranteed scale's refusal is TestUSStatPLTGuaranteedScale's.
func TestUSStatPostLevelTermRefusals(t *testing.T) {
	for opts, want := range map[string]string{"model_830: false": "Model 830 only", "": "post_level_term"} {
		b, err := loadUSStatBasis(lifeBasisFile(t, projection.ProductTerm, cso17, "0.0425", "crvm", opts))
		if err != nil {
			t.Fatal(err)
		}
		u := &USStat{basis: b, product: projection.ProductTerm}
		mp := term40(10)
		mp.ID, mp.IssueDate, mp.PolicyCount, mp.Face, mp.PremiumMode = "plt", date(t, l1Issue), 1, 1000, projection.Annual
		mp.Traditional.PLTToAge = 70
		cf := projection.CashFlows{Reserves: make([]float64, 12)}
		_, err = u.PolicyReserves(&projection.Summary{ModelPoint: mp}, &cf)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: plt_to_age on us_stat: %v, want %q", opts, err, want)
		}
	}
}

// account_value and cash_value on a UL or IUL line say they are not a
// statutory reserve (USL02_1 1h); on an FDA line they do not.
func TestNotStatutoryLabel(t *testing.T) {
	for _, m := range []string{"account_value", "cash_value"} {
		b, err := New(projection.ReserveSetting{Method: m}, false)
		if err != nil {
			t.Fatal(err)
		}
		for prod, want := range map[string]bool{projection.ProductUL: true, projection.ProductIUL: true, projection.ProductFDA: false} {
			got := strings.Contains(b.ForProduct(prod).Name(), "(not a statutory reserve)")
			if got != want {
				t.Errorf("%s on %s: name %q", m, prod, b.ForProduct(prod).Name())
			}
		}
	}
}
