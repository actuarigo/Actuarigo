package projection

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Every key of featureFields is a feature table block or under one, and
// every field listed under it is taken by a product that takes the key.
func TestFeatureFieldsAreTaken(t *testing.T) {
	for k, fs := range featureFields {
		if KeyBlock(k) == "" {
			t.Errorf("%s: not a feature table block or under one", k)
			continue
		}
		for _, f := range fs {
			if !slices.ContainsFunc(ProductTypes, func(p string) bool { return TakesKey(p, k) && ProductTakes(p, f) }) {
				t.Errorf("%s: no product taking it takes %s", k, f)
			}
		}
	}
}

// featureFieldRead is what the engine does with a record setting an
// in-force field on a line whose basis lacks every key the field is read
// under (featureFields): set sets the field on a record, and the outcome
// is "rejected" (an existing check refuses the record, with an error
// containing want) or "ignored" (the record projects as if it were blank).
// A field the engine uses with its key absent belongs under no key.
var featureFieldRead = map[string]struct {
	set           func(mp *ModelPoint)
	outcome, want string
}{
	fieldGLWBBase:    {func(mp *ModelPoint) { v := 1000.0; mp.AccountValue.GLWB.BenefitBase = &v }, "rejected", "are for a GLWB rider"},
	fieldGLWBStarted: {func(mp *ModelPoint) { mp.AccountValue.GLWB.WithdrawalsStarted = true }, "rejected", "are for a GLWB rider"},
	fieldGLWBStartAge: {func(mp *ModelPoint) { // a start age is given only once withdrawals have started
		a := mp.IssueAge
		mp.AccountValue.GLWB.StartAge, mp.AccountValue.GLWB.WithdrawalsStarted = &a, true
	}, "rejected", "are for a GLWB rider"},
	fieldGLWBRider: {func(mp *ModelPoint) { mp.AccountValue.GLWB.Rider = "INC7" }, "rejected", "are for a GLWB rider"},
	fieldGLWBAmount: {func(mp *ModelPoint) {
		v := 100.0
		mp.AccountValue.GLWB.GuaranteedAmount, mp.AccountValue.GLWB.WithdrawalsStarted = &v, true
	}, "rejected", "are for a GLWB rider"},
	fieldGLWBUtilised:    {func(mp *ModelPoint) { mp.AccountValue.GLWB.Utilised = 0.2 }, "rejected", "are for a GLWB rider"},
	fieldGLWBRollUpBase:  {func(mp *ModelPoint) { v := 1000.0; mp.AccountValue.GLWB.RollUpBase = &v }, "rejected", "are for a GLWB rider"},
	fieldGLWBRollUpYears: {func(mp *ModelPoint) { mp.AccountValue.GLWB.RollUpYears = 2 }, "rejected", "are for a GLWB rider"},
	// A carried withdrawing pool (VB01_13c): every field is read together.
	fieldGLWBWPolicies:   {setGLWBPool, "rejected", "are for a GLWB rider"},
	fieldGLWBWValues:     {setGLWBPool, "rejected", "are for a GLWB rider"},
	fieldGLWBWBase:       {setGLWBPool, "rejected", "are for a GLWB rider"},
	fieldGLWBWAmount:     {setGLWBPool, "rejected", "are for a GLWB rider"},
	fieldGLWBWRollUpBase: {func(mp *ModelPoint) { setGLWBPool(mp); v := 1000.0; mp.AccountValue.GLWB.Withdrawing.RollUpBase = &v }, "rejected", "are for a GLWB rider"},
	fieldGLWBWMinimum: {func(mp *ModelPoint) {
		setGLWBPool(mp)
		v := 500.0
		mp.AccountValue.GLWB.Withdrawing.MinimumCashValue = &v
	}, "rejected", "are for a GLWB rider"},
	fieldMinimumCV: {func(mp *ModelPoint) { v := 500.0; mp.AccountValue.MinimumCashValue = &v }, "rejected", "minimum_cash_value is given, but the basis has no"},
	fieldSGStatus:  {func(mp *ModelPoint) { mp.UniversalLife.SGStatus = SGLost }, "rejected", "secondary_guarantees; this one has none"},
	fieldShadowValues: {func(mp *ModelPoint) { v := 100.0; mp.UniversalLife.ShadowAccountValues = []*float64{&v} },
		"rejected", "secondary_guarantees; this one has none"},
	fieldSGPaid:            {func(mp *ModelPoint) { v := 100.0; mp.UniversalLife.SGPremiumsPaid = []*float64{&v} }, "rejected", "secondary_guarantees; this one has none"},
	fieldSGDue:             {func(mp *ModelPoint) { v := 100.0; mp.UniversalLife.SGMinimumDue = []*float64{&v} }, "rejected", "secondary_guarantees; this one has none"},
	fieldSGSpecified:       {func(mp *ModelPoint) { v := 100.0; mp.UniversalLife.SGSpecifiedPremium = &v }, "rejected", "secondary_guarantees; this one has none"},
	fieldSGDeficit:         {func(mp *ModelPoint) { v := 100.0; mp.UniversalLife.SGDeficit = &v }, "rejected", "secondary_guarantees; this one has none"},
	fieldSGLost:            {func(mp *ModelPoint) { mp.UniversalLife.SGLostGuarantees = []string{"nlg"} }, "rejected", "secondary_guarantees; this one has none"},
	fieldSGFailed:          {func(mp *ModelPoint) { mp.UniversalLife.SGFailedLastTest = []string{"nlg"} }, "rejected", "secondary_guarantees; this one has none"},
	fieldPremiumPattern:    {func(mp *ModelPoint) { mp.UniversalLife.PremiumPattern = PayMinimum }, "rejected", "secondary_guarantees; this one has none"},
	fieldDividendOption:    {func(mp *ModelPoint) { mp.Participating.DividendOption = DividendCash }, "rejected", "need a line with a dividends block"},
	fieldPUAFace:           {func(mp *ModelPoint) { mp.Participating.PUAFace = 100 }, "rejected", "need a line with a dividends block"},
	fieldDivAccumulations:  {func(mp *ModelPoint) { mp.Participating.DividendAccumulations = 100 }, "rejected", "need a line with a dividends block"},
	fieldPremiumCredit:     {func(mp *ModelPoint) { mp.Participating.PremiumCredit = 100 }, "rejected", "need a line with a dividends block"},
	fieldPremiumCreditHeld: {func(mp *ModelPoint) { mp.Participating.PremiumCreditHeld = 100 }, "rejected", "need a line with a dividends block"},
	fieldLoanBalance:       {func(mp *ModelPoint) { mp.Loans.Balance = 1 }, "rejected", "are for a line whose basis has a policy_loans block"},
	fieldLoanRate:          {func(mp *ModelPoint) { v := 0.05; mp.Loans.Rate = &v }, "rejected", "are for a line whose basis has a policy_loans block"},
	fieldLoanCollateral:    {func(mp *ModelPoint) { v := 1.0; mp.Loans.Collateral = &v }, "rejected", "is for a line whose basis has a policy_loans block"},
	fieldRiders: {func(mp *ModelPoint) { v := 1000.0; mp.Riders.Attached = []RiderAttachment{{Name: "ADB", Amount: &v}} },
		"rejected", "no riders list"},
	// rider_amounts is read only beside riders, whose names reject it.
	fieldRiderAmounts: {func(mp *ModelPoint) { v := 1000.0; mp.Riders.Attached = []RiderAttachment{{Name: "ADB", Amount: &v}} },
		"rejected", "no riders list"},
	fieldRiderLifeSex: {func(mp *ModelPoint) { mp.Riders.Life = &SecondaryLife{Sex: assumptions.Female, IssueAge: 30} },
		"rejected", "are for a term rider on life: secondary"},
	fieldRiderLifeAge: {func(mp *ModelPoint) { mp.Riders.Life = &SecondaryLife{Sex: assumptions.Female, IssueAge: 30} },
		"rejected", "are for a term rider on life: secondary"},
	// The post-level term line's records hold a valid plt_to_age already.
	fieldPLTToAge: {func(mp *ModelPoint) {}, "rejected", "plt_to_age is set but the basis has no post_level_term"},
}

// For each key of featureFields and each product taking it, a record
// setting each of the key's fields on a line without the key is rejected or
// ignored (featureFieldRead), never used: the confirmation that each row of
// featureFields is read only under its key.
func TestFeatureFieldsRead(t *testing.T) {
	fda := reuseLine{ProductFDA, "liability_assumptions_fda.yaml", "actuarigo_fda.yaml", "modelpoints_fda.csv", ""}
	fia := reuseLine{ProductFIA, "liability_assumptions_fia.yaml", "actuarigo_fia.yaml", "modelpoints_fia.csv", ""}
	ul := reuseLine{ProductUL, "liability_assumptions_ul.yaml", "actuarigo_ul.yaml", "modelpoints_ul.csv", ""}
	iul := reuseLine{ProductIUL, "liability_assumptions_iul.yaml", "actuarigo_iul.yaml", "modelpoints_iul.csv", ""}
	iswl := reuseLine{ProductISWL, "liability_assumptions_iswl.yaml", "actuarigo_iswl.yaml", "modelpoints_iswl.csv", ""}
	// The plain line of each product: a basis with none of featureFields'
	// keys but those the edits below remove.
	plain := map[string]reuseLine{
		ProductPreneed:   {ProductPreneed, "liability_assumptions.yaml", "actuarigo_standard.yaml", "modelpoints.csv", ""},
		ProductWholeLife: {ProductWholeLife, "liability_assumptions_wl.yaml", "actuarigo_standard.yaml", "modelpoints_wl.csv", ""},
		ProductTerm:      {ProductTerm, "liability_assumptions_term.yaml", "actuarigo_standard.yaml", "modelpoints_term.csv", ""},
		ProductEndowment: {ProductEndowment, "liability_assumptions_endowment.yaml", "actuarigo_standard.yaml", "modelpoints_endowment.csv", ""},
		ProductFDA:       fda, ProductFIA: fia, ProductUL: ul, ProductIUL: iul, ProductISWL: iswl,
	}
	// records: a line whose records suit the key's fields better than the
	// plain line's, by key.
	records := map[string]reuseLine{
		blockPostLevelTerm: {ProductTerm, "liability_assumptions_term_plt.yaml", "actuarigo_term_plt.yaml", "modelpoints_term_plt.csv", ""},
	}
	// edits take the key out of a plain line's basis that has it, by key
	// and product (a record whose GLWB withdrawals have started needs a
	// minimum_cash_value when the terms have one, so the GLWB rows take
	// the minimum cash value out too).
	noMVA := assumptions.Varying[*assumptions.AVMarketValueAdjustment]{}
	edits := map[string]func(*assumptions.Basis){
		"account_value.contract.glwb": func(b *assumptions.Basis) {
			b.AccountValue.GLWB, b.AccountValue.MinimumCashValue = nil, assumptions.MinimumCashValueTerms{}
		},
		"fixed_indexed_annuity.contract.glwb": func(b *assumptions.Basis) {
			b.FixedIndexedAnnuity.GLWB, b.FixedIndexedAnnuity.MinimumCashValue = nil, assumptions.MinimumCashValueTerms{}
		},
		"account_value.contract.market_value_adjustment":         func(b *assumptions.Basis) { b.AccountValue.MVA = noMVA },
		"fixed_indexed_annuity.contract.market_value_adjustment": func(b *assumptions.Basis) { b.FixedIndexedAnnuity.MVA = noMVA },
		"interest_sensitive_whole_life.market_value_adjustment":  func(b *assumptions.Basis) { b.ISWL.MVA = noMVA },
		"account_value.contract.minimum_cash_value": func(b *assumptions.Basis) {
			b.AccountValue.MinimumCashValue = assumptions.MinimumCashValueTerms{}
		},
		"fixed_indexed_annuity.contract.minimum_cash_value": func(b *assumptions.Basis) {
			b.FixedIndexedAnnuity.MinimumCashValue = assumptions.MinimumCashValueTerms{}
		},
		"universal_life.secondary_guarantees":         func(b *assumptions.Basis) { b.UniversalLife.SecondaryGuarantees = nil },
		"indexed_universal_life.secondary_guarantees": func(b *assumptions.Basis) { b.IndexedUniversalLife.UL.SecondaryGuarantees = nil },
		blockDividends:     func(b *assumptions.Basis) { b.Dividends = nil },
		blockPolicyLoans:   func(b *assumptions.Basis) { b.PolicyLoans = nil },
		blockRiders:        func(b *assumptions.Basis) { b.Riders = nil },
		blockPostLevelTerm: func(b *assumptions.Basis) { b.PostLevelTerm = nil },
	}
	for k, fs := range featureFields {
		for _, p := range ProductTypes {
			if !TakesKey(p, k) || !slices.ContainsFunc(fs, func(f string) bool { return ProductTakes(p, f) }) {
				continue
			}
			t.Run(k+"/"+p, func(t *testing.T) {
				e, _ := reuseEngineEdited(t, plain[p], edits[k])
				from, ok := records[k]
				if !ok {
					from = plain[p]
				}
				_, mps := reuseEngine(t, from)
				rec := mps[0]
				if !ok { // a record that projects as read, so a rejection is the field's
					i := slices.IndexFunc(mps, func(mp ModelPoint) bool { _, err := e.Project(mp); return err == nil })
					if i < 0 {
						t.Fatal("no record projects as read")
					}
					rec = mps[i]
				}
				for _, f := range fs {
					if !ProductTakes(p, f) {
						continue
					}
					r, ok := featureFieldRead[f]
					if !ok {
						t.Fatalf("%s: no row in featureFieldRead", f)
					}
					mp := rec
					r.set(&mp)
					_, err := e.Project(mp)
					switch r.outcome {
					case "rejected":
						if err == nil || !strings.Contains(err.Error(), r.want) {
							t.Errorf("%s: got %v, want an error containing %q", f, err, r.want)
						}
					case "ignored":
						if err != nil {
							t.Errorf("%s: %v", f, err)
						}
					default:
						t.Fatalf("%s: outcome %q", f, r.outcome)
					}
				}
			})
		}
	}
}

// OffersFieldWith narrows OffersField by the features on: a field read
// under keys only when one the product takes is on.
func TestOffersFieldWith(t *testing.T) {
	none := func(string) bool { return false }
	all := func(string) bool { return true }
	fiaGLWB := func(k string) bool { return k == "fixed_indexed_annuity.contract.glwb" }
	if FieldKeys(fieldAccountValue) != nil {
		t.Errorf("account_value: keys %v, want none", FieldKeys(fieldAccountValue))
	}
	for _, c := range []struct {
		product, field string
		on             func(string) bool
		want           bool
	}{
		{ProductFDA, fieldAccountValue, none, true},
		{ProductFDA, fieldGLWBBase, none, false},
		{ProductFDA, fieldGLWBBase, all, true},
		{ProductFDA, fieldGLWBBase, fiaGLWB, false}, // FIA's key, which an FDA does not take
		{ProductFIA, fieldGLWBBase, fiaGLWB, true},
		{ProductSPIA, fieldGLWBBase, all, false}, // not offered whatever is on
		{ProductFDA, fieldPayYears, all, false},  // notOffered
	} {
		if got := OffersFieldWith(c.product, c.field, c.on); got != c.want {
			t.Errorf("%s %s: got %v, want %v", c.product, c.field, got, c.want)
		}
	}
}

// setGLWBPool gives a record a carried withdrawing pool (glwb_withdrawing_*)
// on a cell part-way through its utilisation.
func setGLWBPool(mp *ModelPoint) {
	mp.AccountValue.GLWB.Utilised = 0.2
	mp.AccountValue.GLWB.Withdrawing = &GLWBPoolTerms{Policies: 1, Values: []float64{1000}, Base: 1000, Amount: 50}
}
