package projection

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// checkRecord checks a record as the in-force reader does for a line of the
// given product.
func checkRecord(mp ModelPoint, product string) error {
	if err := mp.Validate(); err != nil {
		return err
	}
	if err := mp.CheckProduct(product); err != nil {
		return err
	}
	return mp.validateProduct(product)
}

// Every shipped basis suits its own product, and a basis with blocks the
// product does not take is an error naming them.
func TestCheckBasis(t *testing.T) {
	load := func(path string) *assumptions.Basis {
		t.Helper()
		b, err := loadFixture(t, path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	preneed, wl, term := load("../testdata/liability_assumptions.yaml"), load("../testdata/liability_assumptions_wl.yaml"), load("../testdata/liability_assumptions_term.yaml")
	spia, fda := load("../testdata/liability_assumptions_spia.yaml"), load("../testdata/liability_assumptions_fda.yaml")
	for _, c := range []struct {
		product string
		b       *assumptions.Basis
	}{{ProductPreneed, preneed}, {ProductWholeLife, wl}, {ProductTerm, term}, {ProductSPIA, spia}, {ProductFDA, fda},
		{ProductFDA, load("../testdata/liability_assumptions_fda_flex.yaml")}, {ProductUL, load("../testdata/liability_assumptions_ul.yaml")},
		{ProductEndowment, load("../testdata/liability_assumptions_endowment.yaml")}, {ProductEndowment, load("../testdata/endowment_par.yaml")},
		{ProductEndowment, load("../testdata/endowment_pure.yaml")}} {
		if err := CheckBasis(c.product, c.b); err != nil {
			t.Errorf("%s: %v", c.product, err)
		}
	}
	// FDA and FIA take a maturity age; term and the SPIA do not.
	for _, c := range []struct {
		product string
		b       *assumptions.Basis
	}{{ProductFDA, fda}, {ProductFIA, load("../testdata/liability_assumptions_fia.yaml")}} {
		m := *c.b
		m.MaturityAge = assumptions.Flat(100.0)
		if err := CheckBasis(c.product, &m); err != nil {
			t.Errorf("%s: %v", c.product, err)
		}
	}
	with := func(b *assumptions.Basis, set func(*assumptions.Basis)) *assumptions.Basis {
		c := *b
		set(&c)
		return &c
	}
	for _, c := range []struct {
		name, product string
		b             *assumptions.Basis
		want          []string
	}{
		{"fda on a life basis", ProductFDA, wl, []string{"an fda product does not use the paid_up_lapse block"}},
		{"life on an fda basis", ProductWholeLife, fda, []string{"a whole_life product does not use the account_value block", "a whole_life product has no account value: the expense item Maintenance share of account value cannot be charged on account value"}},
		{"fda paid-up", ProductFDA, with(fda, func(b *assumptions.Basis) { b.PaidUpLapseByPolicyYear = assumptions.Flat([]float64{0.02}) }), []string{"does not use the paid_up_lapse block"}},
		{"fda eti", ProductFDA, with(fda, func(b *assumptions.Basis) { b.ETIElection = assumptions.Flat(1.0) }), []string{"an fda product does not use the eti_election block"}},
		{"fda cash values", ProductFDA, with(fda, func(b *assumptions.Basis) {
			b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: assumptions.CVNonforfeitureMinimum})
		}), []string{"an fda product does not use the cash_values block"}},
		{"fda death benefit", ProductFDA, with(fda, func(b *assumptions.Basis) {
			b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{Simple: true})
		}), []string{"an fda product does not use the death_benefit block"}},
		{"term maturity age", ProductTerm, with(term, func(b *assumptions.Basis) { b.MaturityAge = assumptions.Flat(100.0) }), []string{"a term product does not use the maturity_age block"}},
		{"spia lapse", ProductSPIA, with(spia, func(b *assumptions.Basis) { b.LapseByPolicyYear = assumptions.Flat([]float64{0, 0.02}) }), []string{"a spia product does not use the lapse block"}},
		{"spia lapse additive", ProductSPIA, with(spia, func(b *assumptions.Basis) { b.LapseAdditive = assumptions.Flat(0.01) }), []string{"a spia product does not use the lapse block"}},
		{"spia cash values", ProductSPIA, with(spia, func(b *assumptions.Basis) {
			b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: assumptions.CVNonforfeitureMinimum})
		}), []string{"a spia product does not use the cash_values block"}},
		{"spia death benefit", ProductSPIA, with(spia, func(b *assumptions.Basis) {
			b.DeathBenefit = assumptions.Flat(&assumptions.DeathBenefitSpec{Simple: true})
		}), []string{"a spia product does not use the death_benefit block"}},
		{"life % of AV maintenance", ProductWholeLife, with(wl, func(b *assumptions.Basis) { setCost(b, maintAV, 0.001) }), []string{"a whole_life product has no account value: the expense item Maintenance share of account value cannot be charged on account value"}},
		{"spia % of AV upfront", ProductSPIA, with(spia, func(b *assumptions.Basis) { setCost(b, commFirstYearAV, 0.01) }), []string{"a spia product has no account value: the commission item First-year commission on account value cannot be charged on account value"}},
		{"term % of AV trail", ProductTerm, with(term, func(b *assumptions.Basis) { setCost(b, commRenewalAV, []float64{0, 0.0025}) }), []string{"a term product has no account value: the commission item Renewal commission on account value cannot be charged on account value"}},
		{"life dynamic lapse", ProductWholeLife, with(wl, func(b *assumptions.Basis) {
			b.DynamicLapse = assumptions.Flat(&assumptions.DynamicLapse{Sensitivity: 1, Floor: 0.5, Cap: 2})
		}), []string{"a whole_life product does not use the lapse.dynamic block"}},
		{"whole life post-level term", ProductWholeLife, with(wl, func(b *assumptions.Basis) { b.PostLevelTerm = &assumptions.PostLevelTerm{} }), []string{"a whole_life product does not use the post_level_term block"}},
		// Extended term and post-level term are not supported on an endowment.
		{"term with an endowment block", ProductTerm, load("../testdata/liability_assumptions_endowment.yaml"), []string{"a term product does not use the endowment block"}},
		{"endowment paid-up lapse", ProductEndowment, with(term, func(b *assumptions.Basis) { b.PaidUpLapseByPolicyYear = assumptions.Flat([]float64{0.02}) }), []string{"an endowment product does not use the paid_up_lapse block"}},
		{"endowment eti", ProductEndowment, with(term, func(b *assumptions.Basis) { b.ETIElection = assumptions.Flat(1.0) }), []string{"an endowment product does not use the eti_election block"}},
		{"endowment post-level term", ProductEndowment, with(term, func(b *assumptions.Basis) { b.PostLevelTerm = &assumptions.PostLevelTerm{} }), []string{"an endowment product does not use the post_level_term block"}},
		{"unknown product", "vul", wl, []string{`product "vul" must be preneed, whole_life, term, spia, fda, ul, fia, endowment, iswl or iul`}},
	} {
		err := CheckBasis(c.product, c.b)
		for _, w := range c.want {
			if err == nil || !strings.Contains(err.Error(), w) {
				t.Errorf("%s: error %v, want %q", c.name, err, w)
			}
		}
	}
}

// A record's product-specific fields must be ones its product takes.
func TestCheckProduct(t *testing.T) {
	life := ModelPoint{ID: "L", IssueAge: 40, PolicyCount: 1, Face: 1000, PremiumMode: Annual, PayYears: 10, ModalPremium: 20}
	fda := ModelPoint{ID: "F", IssueAge: 60, PolicyCount: 1, PremiumMode: Single, PayYears: 1, ModalPremium: 1000, AccountValue: AccountValueTerms{Value: 1000}}
	ann := spia(AnnuityLife, 0, 0)
	for _, c := range []struct {
		name, product string
		mp            ModelPoint
		want          string
	}{
		{"fda graded", ProductFDA, func() ModelPoint {
			m := fda
			m.Traditional.Graded, m.Traditional.GradedPcts = true, []float64{0.5}
			return m
		}(), "F: product fda does not take graded"},
		{"fda face", ProductFDA, func() ModelPoint { m := fda; m.Face = 1000; return m }(), "product fda does not take face"},
		{"fda rop", ProductFDA, func() ModelPoint { m := fda; m.Traditional.ROP, m.Traditional.ROPYears = true, 5; return m }(), "product fda does not take rop"},
		{"fda annuity", ProductFDA, func() ModelPoint { m := fda; m.Annuity.Form = AnnuityLife; return m }(), "product fda does not take annuity_form"},
		{"fda coverage", ProductFDA, func() ModelPoint { m := fda; m.Traditional.CoverageYears = 10; return m }(), "product fda does not take coverage_years"},
		{"life account value", ProductWholeLife, func() ModelPoint { m := life; m.AccountValue.Value = 10; return m }(), "product whole_life does not take account_value"},
		{"life fda fields", ProductPreneed, func() ModelPoint {
			m := life
			r := 0.03
			m.AccountValue.MinimumCashValue, m.AccountValue.CreditedRate = &r, &r
			return m
		}(), "product preneed does not take minimum_cash_value, credited_rate"},
		{"whole life plt", ProductWholeLife, func() ModelPoint { m := life; m.Traditional.CoverageYears, m.Traditional.PLTToAge = 10, 70; return m }(), "product whole_life does not take plt_to_age"},
		{"endowment plt", ProductEndowment, func() ModelPoint { m := life; m.Traditional.CoverageYears, m.Traditional.PLTToAge = 10, 70; return m }(), "product endowment does not take plt_to_age"},
		{"spia face", ProductSPIA, func() ModelPoint { m := ann; m.Face, m.FaceGrowth = 1000, 0.02; return m }(), "product spia does not take face, face_growth"},
	} {
		if err := c.mp.CheckProduct(c.product); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
	for _, c := range []struct {
		product string
		mp      ModelPoint
	}{{ProductWholeLife, life}, {ProductFDA, fda}, {ProductSPIA, ann},
		{ProductEndowment, func() ModelPoint { m := life; m.Traditional.CoverageYears, m.Participating.PUAFace = 20, 500; return m }()},
		{ProductTerm, func() ModelPoint { m := life; m.Traditional.CoverageYears, m.Traditional.PLTToAge = 10, 70; return m }()}} {
		if err := c.mp.CheckProduct(c.product); err != nil {
			t.Errorf("%s: %v", c.product, err)
		}
	}
}

// The in-force reader checks each record against the line's product.
func TestInforceReaderChecksProduct(t *testing.T) {
	f := "../testdata/modelpoints_fda.csv"
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	r := strings.NewReader("id,plan_code,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,modal_premium,account_value,minimum_cash_value,cohort\n" +
		"A,SPDA7,M,60,2023-03-15,50,single,1,100000.00,111450.00,,test\n")
	if _, err := ReadInforce(r, l, ProductWholeLife); err == nil || !strings.Contains(err.Error(), "in-force line 2: A: product whole_life does not take account_value") {
		t.Fatalf("%s read as whole life: %v", f, err)
	}
}

// A UL line takes the universal_life block, lapse, the premium block,
// dynamic lapse and the % of AV keys, but not commissions on premium (its
// own are split at the target premium) or another product's blocks.
func TestCheckBasisUL(t *testing.T) {
	b, err := loadFixture(t, "../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ul := *b
	ul.AccountValue, ul.UniversalLife = nil, &assumptions.UniversalLife{}
	setCost(&ul, commFirstYear, 0.0)
	setCost(&ul, commRenewal, []float64{})
	ul.LapseByPolicyYear = assumptions.Flat([]float64{0.05})
	setCost(&ul, maintAV, 0.001)
	setCost(&ul, commRenewalAV, []float64{0, 0.0025})
	ul.DynamicLapse = assumptions.Flat(&assumptions.DynamicLapse{Sensitivity: 1, Floor: 0.5, Cap: 2})
	ul.Premium = &assumptions.Premium{Type: assumptions.FixedAmount}
	if err := CheckBasis(ProductUL, &ul); err != nil {
		t.Fatal(err)
	}
	with := func(set func(*assumptions.Basis)) *assumptions.Basis {
		c := ul
		set(&c)
		return &c
	}
	for _, c := range []struct {
		name, product string
		b             *assumptions.Basis
		want          string
	}{
		{"upfront commission", ProductUL, with(func(b *assumptions.Basis) { setCost(b, commFirstYear, 0.9) }), "a ul product splits its commissions on premium at the target premium: charge the commission item First-year commission on premium up to target or in excess of target"},
		{"trail commission", ProductUL, with(func(b *assumptions.Basis) { setCost(b, commRenewal, []float64{0.02}) }), "a ul product splits its commissions on premium at the target premium: charge the commission item Renewal commission on premium up to target or in excess of target"},
		{"account value", ProductUL, with(func(b *assumptions.Basis) { b.AccountValue = &assumptions.AccountValue{} }), "a ul product does not use the account_value block"},
		{"eti", ProductUL, with(func(b *assumptions.Basis) { b.ETIElection = assumptions.Flat(1.0) }), "a ul product does not use the eti_election block"},
		{"cash values", ProductUL, with(func(b *assumptions.Basis) {
			b.CashValues = assumptions.Flat(&assumptions.CashValueSpec{Kind: assumptions.CVNonforfeitureMinimum})
		}), "a ul product does not use the cash_values block"},
		{"fda with ul", ProductFDA, with(func(b *assumptions.Basis) { b.AccountValue = &assumptions.AccountValue{} }), "an fda product does not use the universal_life block"},
	} {
		if err := CheckBasis(c.product, c.b); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

// A UL record takes face, account value, credited rate, db_option, target
// premium and surrender charge face; it needs db_option A or B.
func TestCheckProductUL(t *testing.T) {
	r, scFace := 0.04, 90000.0
	ul := ModelPoint{ID: "U", IssueAge: 45, PolicyCount: 1, Face: 100000, PremiumMode: Annual, PayYears: 55, ModalPremium: 1200,
		AccountValue:  AccountValueTerms{Value: 5000, CreditedRate: &r},
		UniversalLife: UniversalLifeTerms{DBOption: DBLevel, TargetPremium: 1000, SurrenderChargeFace: &scFace}}
	if err := checkRecord(ul, ProductUL); err != nil {
		t.Fatal(err)
	}
	life := ModelPoint{ID: "L", IssueAge: 40, PolicyCount: 1, Face: 1000, PremiumMode: Annual, PayYears: 10, ModalPremium: 20}
	for _, c := range []struct {
		name, product string
		mp            ModelPoint
		want          string
	}{
		{"no option", ProductUL, func() ModelPoint { m := ul; m.UniversalLife.DBOption = ""; return m }(), "U: product ul needs db_option (A or B)"},
		{"option C", ProductUL, func() ModelPoint { m := ul; m.UniversalLife.DBOption = DBReturnOfPremium; return m }(),
			"U: death benefit option C is not yet supported for product ul"},
		{"face growth", ProductUL, func() ModelPoint { m := ul; m.FaceGrowth = 0.02; return m }(), "product ul does not take face_growth"},
		{"fda fields", ProductUL, func() ModelPoint {
			m := ul
			m.AccountValue.MinimumCashValue = &r
			return m
		}(),
			"product ul does not take minimum_cash_value"},
		{"negative target", ProductUL, func() ModelPoint { m := ul; m.UniversalLife.TargetPremium = -1; return m }(), "target_premium = -1 must not be negative"},
		{"negative sc face", ProductUL, func() ModelPoint { m := ul; f := -1.0; m.UniversalLife.SurrenderChargeFace = &f; return m }(), "surrender_charge_face = -1 must not be negative"},
		{"life ul fields", ProductWholeLife, func() ModelPoint {
			m := life
			m.UniversalLife = UniversalLifeTerms{DBOption: DBIncreasing, TargetPremium: 10, SurrenderChargeFace: &scFace}
			return m
		}(), "product whole_life does not take db_option, target_premium, surrender_charge_face"},
	} {
		if err := checkRecord(c.mp, c.product); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %v, want %q", c.name, err, c.want)
		}
	}
}

// The in-force reader reads the UL fields: db_option as A, B or a name.
func TestInforceReadsULFields(t *testing.T) {
	l, err := LoadInforceLayout(writeTemp(t, "l.yaml", "name: t\nfile: {type: delimited, header: false}\n"+minimalFields+
		"  account_value: {position: 7}\n  db_option: {position: 8}\n  target_premium: {position: 9}\n  surrender_charge_face: {position: 10}\n"))
	if err != nil {
		t.Fatal(err)
	}
	mps, err := ReadInforce(strings.NewReader("U1,1,45,20200315,100,1200,5000,A,1000,90000\nU2,2,45,20200315,100,1200,5000,increasing,,\n"), l, ProductUL)
	if err != nil {
		t.Fatal(err)
	}
	if u := mps[0].UniversalLife; u.DBOption != DBLevel || u.TargetPremium != 1000 || u.SurrenderChargeFace == nil || *u.SurrenderChargeFace != 90000 ||
		mps[0].Face != 100000 || mps[0].AccountValue.Value != 5000 {
		t.Fatalf("record 1: %+v", mps[0])
	}
	if u := mps[1].UniversalLife; u.DBOption != DBIncreasing || u.TargetPremium != 0 || u.SurrenderChargeFace != nil {
		t.Fatalf("record 2: %+v", u)
	}
	for data, want := range map[string]string{
		"U1,1,45,20200315,100,1200,5000,D,,\n": `db_option: "D" must be A (level), B (increasing) or C (return of premium)`,
		"U1,1,45,20200315,100,1200,5000,C,,\n": "death benefit option C is not yet supported for product ul",
	} {
		if _, err := ReadInforce(strings.NewReader(data), l, ProductUL); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: err %v, want mention of %q", data, err, want)
		}
	}
}

func TestProductsTaking(t *testing.T) {
	for block, want := range map[string]string{
		blockLapse:          "preneed whole_life term fda ul fia endowment iswl iul",
		blockPostLevelTerm:  "term",
		blockCommOnPremium:  "preneed whole_life term spia fda fia endowment iswl",
		blockCommOnTarget:   "ul iul",
		blockExpenseOnFace:  "preneed whole_life term ul endowment iswl iul",
		blockExpenseOnAV:    "fda ul fia iswl iul",
		blockETIElection:    "preneed whole_life term",
		blockPaidUpLapse:    "preneed whole_life term",
		blockDividends:      "preneed whole_life endowment",
		blockPremiumLoad:    "fda fia",
		blockPremiumBonus:   "fda ul fia iul",
		blockUniversalLife:  "ul",
		blockISWL:           "iswl",
		blockPolicyLoans:    "preneed whole_life ul endowment iswl iul",
		blockLoanCollateral: "ul iswl iul",
		"not_a_block":       "",
	} {
		if got := strings.Join(ProductsTaking(block), " "); got != want {
			t.Errorf("ProductsTaking(%s) = %q, want %q", block, got, want)
		}
	}
	if blocks := FeatureBlocks(); len(blocks) < 10 || !slices.Contains(blocks, blockUniversalLife) {
		t.Errorf("FeatureBlocks = %v", blocks)
	}
}

// A premium load or bonus is an account value contract's: a life basis with
// one is an error, and UL takes its load from universal_life.
func TestCheckBasisPremiumCharges(t *testing.T) {
	wl, err := loadFixture(t, "../testdata/liability_assumptions_wl.yaml")
	if err != nil {
		t.Fatal(err)
	}
	ul, err := loadFixture(t, "../testdata/liability_assumptions_ul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	with := func(b *assumptions.Basis, load, bonus float64) *assumptions.Basis {
		c := *b
		c.Premium = &assumptions.Premium{Type: assumptions.FixedAmount, PctByPolicyYear: assumptions.Flat([]float64{}),
			FrontEndLoad: assumptions.Flat([]float64{load}), Bonus: assumptions.Flat([]float64{bonus})}
		return &c
	}
	for _, c := range []struct {
		product string
		b       *assumptions.Basis
		want    string
	}{
		{ProductWholeLife, with(wl, 0.02, 0), "a whole_life product does not use the premium.front_end_load_by_policy_year block"},
		{ProductWholeLife, with(wl, 0, 0.02), "a whole_life product does not use the premium.bonus_by_policy_year block"},
		{ProductUL, with(ul, 0.02, 0), "a ul product does not use the premium.front_end_load_by_policy_year block"},
		{ProductUL, with(ul, 0, 0.02), ""},
		{ProductWholeLife, with(wl, 0, 0), ""},
	} {
		err := CheckBasis(c.product, c.b)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s: got %v, want %q", c.product, err, c.want)
		}
	}
}

// A layout reading fields a product does not take is an error naming them;
// constants (face: {value: 0}) are not.
func TestLayoutCheckProduct(t *testing.T) {
	load := func(name string) *InforceLayout {
		t.Helper()
		l, err := LoadInforceLayout("../testdata/inforce/" + name)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	for _, c := range []struct {
		layout, product, want string
	}{
		{"actuarigo_standard.yaml", ProductPreneed, ""},
		{"actuarigo_standard.yaml", ProductTerm, ""},
		{"actuarigo_spia.yaml", ProductSPIA, ""},
		{"actuarigo_fda.yaml", ProductFDA, ""},
		{"actuarigo_ul.yaml", ProductUL, ""},
		{"actuarigo_standard.yaml", ProductUL, "product ul does not take face_growth, coverage_years, coverage_to_age"},
		// Preneed and whole life take their death benefit limit from the
		// inputs, not the record (SPEC_L2).
		{"actuarigo_term_plt.yaml", ProductPreneed, "layout \"Actuarigo standard model point CSV with plt_to_age\": rop is not an in-force field on preneed: the death benefit limit is set in the product's inputs (limited_death_benefit)"},
		{"actuarigo_term_plt.yaml", ProductWholeLife, "graded_pcts is not an in-force field on whole_life"},
		{"actuarigo_term_plt.yaml", ProductEndowment, "product endowment does not take plt_to_age"},
		{"actuarigo_ul.yaml", ProductFDA, "product fda does not take face, db_option, target_premium, surrender_charge_face"},
		{"actuarigo_fda.yaml", ProductWholeLife, "product whole_life does not take account_value, minimum_cash_value"},
	} {
		err := load(c.layout).CheckProduct(c.product)
		if c.want == "" && err != nil || c.want != "" && (err == nil || !strings.Contains(err.Error(), c.want)) {
			t.Errorf("%s as %s: got %v, want %q", c.layout, c.product, err, c.want)
		}
	}
}

func TestCheckReinsurance(t *testing.T) {
	for _, p := range ProductTypes {
		for _, form := range []string{"coinsurance", "modco"} {
			if err := CheckReinsurance(p, form); err != nil {
				t.Errorf("%s %s: %v", p, form, err)
			}
		}
	}
	for _, p := range []string{ProductPreneed, ProductWholeLife, ProductTerm, ProductUL, ProductEndowment} {
		if err := CheckReinsurance(p, "yrt"); err != nil {
			t.Errorf("%s yrt: %v", p, err)
		}
	}
	for _, p := range []string{ProductSPIA, ProductFDA, ProductFIA} {
		if err := CheckReinsurance(p, "yrt"); err == nil || err.Error() != "product "+p+" does not take yrt reinsurance" {
			t.Errorf("%s yrt: %v", p, err)
		}
	}
	if err := CheckReinsurance("variable_annuity", "coinsurance"); err == nil {
		t.Error("unknown product")
	}
}

// Every product takes commission chargebacks; a payout annuity deaths only.
func TestChargebacksFeatureTable(t *testing.T) {
	cb := func(lapse []float64) *assumptions.Basis {
		return &assumptions.Basis{Chargebacks: &assumptions.Chargebacks{Base: assumptions.Flat(assumptions.ChargebackUpfront),
			Death: assumptions.Flat([]float64{1}), Lapse: assumptions.Flat(lapse)}}
	}
	for _, p := range ProductTypes {
		if !slices.Contains(ProductsTaking(blockChargebacks), p) {
			t.Errorf("%s does not take %s", p, blockChargebacks)
		}
	}
	b := cb([]float64{0, 0})
	if !slices.Contains(basisBlocks(b), blockChargebacks) {
		t.Fatal("basisBlocks misses the chargebacks block")
	}
	if err := CheckBasis(ProductSPIA, b); err != nil {
		t.Errorf("spia, deaths only: %v", err)
	}
	if err := CheckBasis(ProductSPIA, cb([]float64{0, 0.5})); err == nil || !strings.Contains(err.Error(), "has no lapses") {
		t.Errorf("spia with a lapse rate: %v", err)
	}
	if err := CheckBasis(ProductTerm, cb([]float64{0, 0.5})); err != nil {
		t.Errorf("term with a lapse rate: %v", err)
	}
}

// The feature table's behavior flags, by the products that set them: a new
// product has to decide each.
func TestFeatureFlags(t *testing.T) {
	for _, c := range []struct {
		flag string
		of   func(string) bool
		want []string
	}{
		{"account value", ProductTakesAccountValue, []string{ProductFDA, ProductUL, ProductFIA, ProductISWL, ProductIUL}},
		{"specified face (universal life columns)", productTakesUniversalLife, []string{ProductUL, ProductISWL, ProductIUL}},
		{"fund conversion (ISWL and PUA columns)", productConvertsFund, []string{ProductISWL}},
		{"endowment", productTakesEndowment, []string{ProductEndowment}},
		{"duration grouping", productGroupsByDuration, []string{ProductFDA, ProductUL, ProductFIA, ProductIUL}},
		{"accelerated CI", productTakesAcceleratedCI, []string{ProductPreneed, ProductWholeLife, ProductTerm, ProductEndowment}},
		{"commissions on premium", productTakesCommissionsOnPremium,
			[]string{ProductPreneed, ProductWholeLife, ProductTerm, ProductSPIA, ProductFDA, ProductFIA, ProductEndowment, ProductISWL}},
		{"index strategies", ProductTakesStrategies, []string{ProductFIA, ProductIUL}},
	} {
		var got []string
		for _, p := range ProductTypes {
			if c.of(p) {
				got = append(got, p)
			}
		}
		if !slices.Equal(got, c.want) {
			t.Errorf("%s: set for %v, want %v", c.flag, got, c.want)
		}
	}
}

// Every key a block goes with is a block of the table, and TakesKey reads
// the table: a key under a block goes with it, a key outside every block is
// every product's.
func TestTakesKey(t *testing.T) {
	for k, b := range keyBlocks {
		if !slices.Contains(FeatureBlocks(), b) {
			t.Errorf("keyBlocks[%s] = %s, not a block of the feature table", k, b)
		}
	}
	for _, c := range []struct {
		product, key string
		want         bool
	}{
		{ProductTerm, "lapse.scalar", true},
		{ProductSPIA, "lapse.scalar", false},
		{ProductFDA, "eti_amount", false},
		{ProductWholeLife, "eti_amount", true},
		{ProductFDA, "paid_up_lapse.scalar", false},
		{ProductWholeLife, "paid_up_lapse.scalar", true},
		{ProductSPIA, "mortality.scalar", true},
		{ProductTerm, "policy_loans.type", false},
		{ProductUL, "policy_loans.type", true},
	} {
		if got := TakesKey(c.product, c.key); got != c.want {
			t.Errorf("TakesKey(%s, %s) = %v, want %v", c.product, c.key, got, c.want)
		}
	}
}

// TestPaidUpKeysNotRequired: no product asks for
// paid_up_lapse.rates_by_policy_year (extended term's surrenders, none
// when left out) or rpu_election (reduced paid-up is not supported,
// SPEC_V2): every product loads with them left out, and still with them at
// [] and 0.
func TestPaidUpKeysNotRequired(t *testing.T) {
	dir := t.TempDir()
	without := func(base string) *assumptions.Basis {
		t.Helper()
		abs, err := filepath.Abs(filepath.Join("../testdata", base))
		if err != nil {
			t.Fatal(err)
		}
		p := filepath.Join(dir, base)
		text := "extends: " + abs + "\nrpu_election: ~\npaid_up_lapse:\n  rates_by_policy_year: ~\n"
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		b, err := loadFixture(t, p)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	for product, base := range map[string]string{
		ProductUL: "liability_assumptions_ul.yaml", ProductISWL: "liability_assumptions_iswl.yaml",
		ProductEndowment: "liability_assumptions_endowment.yaml", ProductFDA: "liability_assumptions_fda.yaml",
		ProductIUL: "liability_assumptions_iul.yaml", ProductFIA: "liability_assumptions_fia.yaml",
		ProductWholeLife: "liability_assumptions_wl.yaml", ProductPreneed: "liability_assumptions.yaml", ProductTerm: "liability_assumptions_term.yaml",
	} {
		if err := CheckBasis(product, without(base)); err != nil {
			t.Errorf("%s without the paid-up keys: %v", product, err)
		}
		given, err := loadFixture(t, filepath.Join("../testdata", base))
		if err != nil {
			t.Fatal(err)
		}
		if err := CheckBasis(product, given); err != nil {
			t.Errorf("%s with them at none: %v", product, err)
		}
	}
}

// TestNonsenseBasisOneRun: an FDA basis wrong in every layer (keys,
// required keys, blocks, checks, product) reports every error in one load
// (A7 item 4).
func TestNonsenseBasisOneRun(t *testing.T) {
	abs, err := filepath.Abs("../testdata/liability_assumptions_fda.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(t.TempDir(), "fda_nonsense.yaml")
	body := "extends: " + abs + `
discount_rate: -3
eti_election: 1
typo_key: 1
expenses:
  items:
    - {charged_on: account_value, rate: [0.1]}
mortality:
  scalar: -1
account_value:
  crediting:
    floor: 0.5
    ceiling: 0.1
  contract:
    surrender_charge_by_policy_year: [2]
premium: {type: level}
cash_values: {kind: nope}
`
	if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := fixtureOptions(t, p)
	opts.Check = func(b *assumptions.Basis) error { return CheckBasis(ProductFDA, b) }
	_, err = assumptions.LoadBasisWith(p, opts)
	for _, want := range []string{"10 errors", "\n  keys:\n", "expenses.items.rate takes one value", `cash_values.kind: unknown field "kind"`, `typo_key: unknown field`,
		"\n  assumption blocks:\n", "cash_values: give one of", "ceiling = 0.1 must not be below the floor 0.5",
		"surrender_charge_by_policy_year[0] = 2", `premium.type "level"`, "\n  checks:\n", "discount_rate = -3", "mortality.scalar = -1", "\n  product:\n    an fda product does not use the eti_election block"} {
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("error = %v\nwant %q", err, want)
		}
	}
}

// A term layout must map coverage_years or coverage_to_age: one mapping
// neither fails SetProduct; mapping one is enough.
func TestTermLayoutNeedsCoverEnd(t *testing.T) {
	read := func(extra string) error {
		l, err := ParseInforceLayout([]byte("name: term cover\nfile: {type: delimited, delimiter: pipe, header: false}\n"+minimalFields+extra), "term cover")
		if err != nil {
			t.Fatal(err)
		}
		ir, err := NewInforceReader(strings.NewReader(""), l)
		if err != nil {
			t.Fatal(err)
		}
		return ir.SetProduct(ProductTerm)
	}
	// Neither mapped: no cover end, the record runs as whole life (its
	// blank meaning, UI02_2a).
	if err := read(""); err != nil {
		t.Errorf("neither mapped: %v", err)
	}
	if err := read("  coverage_to_age: {position: 7}\n"); err != nil {
		t.Errorf("coverage_to_age mapped: %v", err)
	}
	if err := read("  coverage_years: {value: 20}\n"); err != nil {
		t.Errorf("coverage_years a constant: %v", err)
	}
	if got := NeededOneOf(ProductTerm); len(got) != 1 || !slices.Equal(got[0], []string{"coverage_years", "coverage_to_age"}) || NeededOneOf(ProductWholeLife) != nil {
		t.Errorf("NeededOneOf: term %v, whole life %v", got, NeededOneOf(ProductWholeLife))
	}
}

// A retention needs an actual face, rather than merely no account value.
func TestProductFlagsReproduceLists(t *testing.T) {
	want := []string{ProductPreneed, ProductWholeLife, ProductTerm, ProductUL, ProductEndowment, ProductISWL, ProductIUL}
	for _, product := range ProductTypes {
		if got := TakesExcessOfRetention(product); got != slices.Contains(want, product) {
			t.Errorf("%s: face retention = %v", product, got)
		}
	}
}
