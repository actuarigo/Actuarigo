// Package assumptions holds the liability assumptions (the "basis") used by a
// projection: mortality (table, scalar, improvement, additive), lapse, discount rate
// and expenses.
//
// The basis is loaded from a YAML file such as config/liability_assumptions.yaml.
// Loading is strict: unknown keys and missing required keys are errors, so a
// typo cannot silently turn an assumption into zero.
package assumptions

import (
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Basis is the full set of liability assumptions for a run. The policyholder
// mortality, policyholder behaviour and expense assumptions are Varying: they
// can differ by sex, issue age, plan code, underwriting class, smoker status
// and cohort. Use For to resolve them for one policy.
type Basis struct {
	Name           string
	MortalityTable Varying[*SelectUltimateTable]
	// NoMortalityTable is set when the file gives no mortality.table: the
	// table is then the built-in no-deaths table (noDeathsTable), not a
	// best-estimate one.
	NoMortalityTable bool
	// PrudentMortality is set when the mortality is weighted toward an
	// industry table with margins (mortality.toward, prudentmortality.go):
	// the projection's mortality is then a prudent estimate, which the
	// VM-20 NPR's interim 6.B.5.d measure compares with its CSO (OT2b).
	PrudentMortality bool
	MortalityScalar  Varying[float64] // multiplies every table rate; 1.00 = table as published
	// MortalityAdditive is added to the annual q after the scalar and
	// improvement (e.g. COVID excess deaths); zero when the file omits it.
	MortalityAdditive Varying[float64]
	// MortalityRatedAgeGradeOff is the experience-only age rating
	// grade-off, which can vary by policy (MortalityFor resolves it).
	MortalityRatedAgeGradeOff *RatedAgeGrading
	// MortalityMonthly is how annual q becomes monthly rates (exponential, the
	// default, or UDD).
	MortalityMonthly MonthlyMethod
	Improvement      Varying[MortalityImprovement]
	// LapseByPolicyYear holds annual lapse rates for policy years 1, 2, ...;
	// the last value applies to all later years. Empty means no lapses.
	LapseByPolicyYear Varying[[]float64]
	// PaidUpLapseByPolicyYear holds annual surrender rates for policies on
	// extended term (paid_up_lapse); empty means none.
	PaidUpLapseByPolicyYear Varying[[]float64]
	// Lapse scalars and additives, for premium-paying and extended term
	// policies: w = rate × scalar + additive. They default to 1 and 0.
	LapseScalar, LapseAdditive             Varying[float64]
	PaidUpLapseScalar, PaidUpLapseAdditive Varying[float64]
	// LapseMonthly is how annual w becomes monthly rates, for both groups
	// (exponential, the default, or UDD).
	LapseMonthly MonthlyMethod
	// LapseBeforePremium (lapse.on_due_date: before_premium) makes a premium
	// month's lapses leave before paying that month's premium; false (after_
	// premium, the default) has them pay it. Traditional products only.
	LapseBeforePremium bool
	// LapseAtHorizon (lapse_at_horizon) lapses every policy still in force
	// at the end of the projection in its last month, paying its account
	// value or cash surrender value (projection/horizon.go); false, the
	// default, leaves them in force.
	LapseAtHorizon bool
	// LapseSkew holds, for policy years 1, 2, ..., the share of the year's
	// premium-paying lapse rate that falls in its first month (see
	// LapseSchedule); empty or 0 spreads the year evenly.
	LapseSkew Varying[[]float64]
	// DynamicLapse makes premium-paying surrenders sensitive to the credited
	// rate (see DynamicLapse); the zero Varying (no dynamic_lapse block) has
	// none. Only an account value contract (FDA or UL) has a credited rate.
	DynamicLapse Varying[*DynamicLapse]
	// ETIElection is what a lapse during the premium-paying period takes:
	// 0, its cash value (the default); 1, extended term insurance (ETI).
	// After the premium period a lapse takes the cash value. Reduced
	// paid-up is not supported (NoReducedPaidUp).
	ETIElection Varying[float64]
	// ETIAmount is the face ETI covers: the face less any loan (the
	// default) or the full face.
	ETIAmount ETIAmount
	// ETIMortalityScalar multiplies the experience q of policies on ETI;
	// 1 when the file omits it.
	ETIMortalityScalar Varying[float64]
	// MaturityAge is the attained age at whose anniversary a whole life or
	// preneed policy still in force is paid its face and leaves, or an FDA
	// or FIA contract its account value (whole numbers; 0, the default,
	// runs to the end of the mortality table).
	MaturityAge        Varying[float64]
	DiscountRate       float64          // annual effective
	ExpensePerPolicyPA Varying[float64] // maintenance expense per policy per year
	ExpensePctPremium  Varying[float64] // maintenance expense as a share of each premium
	// ExpensePctAV is maintenance expense as an annual share of the account
	// value; it applies only to account value contracts. Zero when the file
	// omits it.
	ExpensePctAV Varying[float64]
	// PremiumTax is a share of each premium; zero when the file omits it.
	PremiumTax Varying[float64]
	// ExpenseInflation is the annual effective inflation of the per-policy
	// amounts; it can vary by policy (PolicyBasis.ExpenseInflation).
	ExpenseInflation Varying[float64]
	// Acquisition expenses. The per-policy and per-1000 amounts are incurred
	// in the issue month only; the % applies to each premium in policy year 1.
	AcqPerPolicy      Varying[float64]
	AcqPer1000Face    Varying[float64]
	AcqPctFirstYear   Varying[float64]
	CommissionUpfront Varying[float64] // share of each premium received in policy year 1
	// CommissionTrail holds the share of each premium received in policy
	// years 2, 3, ...; the last value applies to all later years. Empty means none.
	CommissionTrail Varying[[]float64]
	// CommissionUpfrontPctAV and CommissionTrailPctAV are commissions as an
	// annual share of the account value, in policy year 1 and by policy year
	// from year 2; they apply only to account value contracts. Zero (none)
	// when the file omits them.
	CommissionUpfrontPctAV Varying[float64]
	CommissionTrailPctAV   Varying[[]float64]
	// Chargebacks are the commission chargebacks on early death or lapse
	// (chargebacks.go); nil when the commissions block has no chargebacks.
	Chargebacks *Chargebacks
	// PostLevelTerm holds the post-level-term (ART) assumptions; nil when the
	// file has no post_level_term block, and then no policy may renew.
	PostLevelTerm *PostLevelTerm
	// CashValues is the cash value a lapse is paid; the zero Varying (no
	// cash_values block) leaves it to the nonforfeiture basis.
	CashValues Varying[*CashValueSpec]
	// DeathBenefit shapes how the face changes; the zero Varying (no
	// death_benefit block) grows it monthly, compound, at the model point's
	// face_growth.
	DeathBenefit Varying[*DeathBenefitSpec]
	// LimitedDeathBenefit is a preneed or whole life policy's death
	// benefit limit in its first policy months (limiteddeathbenefit.go);
	// the zero Varying (no limited_death_benefit block) pays the full face.
	LimitedDeathBenefit Varying[*LimitedDeathBenefit]
	// AccidentalDeathShare is the share of deaths that are accidental by
	// attained age, read for a policy whose limit pays accidental deaths
	// the full face; the zero Varying when the file has none.
	AccidentalDeathShare Varying[AccidentalDeathShare]
	// AccountValue is a fixed deferred annuity's (FDA) contract terms; nil
	// when the file has no account_value block. Only product fda takes it.
	AccountValue *AccountValue
	// UniversalLife is a universal life policy's contract terms; nil when
	// the file has no universal_life block. Only product ul takes it.
	UniversalLife *UniversalLife
	// FixedIndexedAnnuity is a fixed indexed annuity's (FIA) contract terms
	// and index strategies; nil when the file has no fixed_indexed_annuity
	// block. Only product fia takes it.
	FixedIndexedAnnuity *FixedIndexedAnnuity
	// ISWL is an interest-sensitive whole life policy's contract terms
	// (iswl.go); nil when the file has no interest_sensitive_whole_life
	// block. Only product iswl takes it.
	ISWL *InterestSensitiveWholeLife
	// IndexedUniversalLife is an indexed universal life (IUL) policy's
	// contract terms: universal life over index strategies (iul.go); nil
	// when the file has no indexed_universal_life block. Only product iul
	// takes it.
	IndexedUniversalLife *IndexedUniversalLife
	// Premium is the premium module's assumptions; nil when the file has no
	// premium block, and then every premium is the record's modal_premium.
	Premium *Premium
	// Dividends makes a whole life, preneed or endowment line
	// participating; nil when the file has no dividends block. Only those
	// products take it.
	Dividends *Dividends
	// Endowment holds an endowment line's maturity and survival benefits;
	// nil when the file has no endowment block. Only product endowment
	// takes it (and must have it).
	Endowment *Endowment
	// Riders are the riders a record can attach (riders.go), in file
	// order; none when the file has no riders list. Only the products the
	// feature table lists take them.
	Riders []*Rider
	// PolicyLoans holds the line's policy loan assumptions (loans.go); nil
	// when the file has no policy_loans block.
	PolicyLoans *PolicyLoans
	SourceFile  string // path the basis was loaded from
	// FormatVersion is the format version of the file (yamlx.FormatVersion
	// is the newest; 1 when the file names none).
	FormatVersion int
	// SourceFiles are the files the basis was read from: SourceFile, then
	// the base it extends, and so on (yamlx extends).
	SourceFiles []string
	// SourceSHA256 is the hash of the merged document (of the file itself
	// when it extends nothing), for audit trails.
	SourceSHA256 string
	// InputFiles are the other files the basis read, each once: the
	// tables and scenario files it names at PathKeys, then the data file of
	// each scenario file. A run records them (internal/runner
	// run_inputs.csv).
	InputFiles []yamlx.PathValue
	// Warnings are what the run should be told about the file, such as a
	// deprecated scenario key it still accepts (one per key).
	Warnings []string
	// Operators are what each {times: x} or {plus: x} of the chain (or a
	// sensitivity's layers) resolved to, one line each (yamlx operators.go;
	// orDefault), for the run log.
	Operators []string
	// ScenariosFromProjection is set when the blocks read the projection's
	// scenario files (LoadOptions) rather than their own.
	ScenariosFromProjection bool
	// ProjectionInterestRates are the projection's interest rate scenarios
	// the basis was loaded with (LoadOptions), whether or not a block reads
	// them: what the line's other readers take, such as a reinsurance
	// treaty's modco rate on a tenor (projection.CheckTreatyScenarios).
	// nil when the projection names none.
	ProjectionInterestRates *scenarios.InterestRates
}

// PolicyBasis is the basis resolved for one policy.
type PolicyBasis struct {
	Mortality          ExperienceMortality
	Lapse              ExperienceLapse // premium-paying policies
	PaidUpLapse        ExperienceLapse // extended term policies (paid_up_lapse)
	MaturityAge        int             // 0: none
	LapseBeforePremium bool            // lapse.on_due_date: before_premium
	ETIElection        float64
	ETIAmount          ETIAmount
	ETIMortalityScalar float64
	ExpensePerPolicyPA float64
	ExpensePctPremium  float64
	ExpensePctAV       float64 // annual
	ExpenseInflation   float64 // annual effective
	PremiumTax         float64
	AcqPerPolicy       float64
	AcqPer1000Face     float64
	AcqPctFirstYear    float64
	CommissionUpfront  float64
	CommissionTrail    RepeatingVector // policy years 2, 3, ...
	// Commissions as an annual share of the account value: policy year 1,
	// and policy years 2, 3, ...
	CommissionUpfrontPctAV float64
	CommissionTrailPctAV   RepeatingVector
	// Chargebacks is the policy's commission chargebacks; nil when the
	// basis has none.
	Chargebacks *PolicyChargebacks
	PLT         *PolicyPLT // nil when the basis has no post-level-term assumptions
	// CashValues is the policy's cash value; nil when the basis has no
	// cash_values block.
	CashValues *CashValueSpec
	// DeathBenefit is the policy's face pattern; nil when the basis has no
	// death_benefit block.
	DeathBenefit *DeathBenefitSpec
	// LimitedDeathBenefit is the policy's death benefit limit; nil when the
	// basis has no limited_death_benefit block (or its rule gives none).
	LimitedDeathBenefit *LimitedDeathBenefit
	// AccidentalDeathShare is the share of deaths that are accidental by
	// attained age; nil unless the policy's limit pays accidental deaths
	// the full face.
	AccidentalDeathShare AccidentalDeathShare
	// AccountValue is the policy's FDA contract terms; nil when the basis
	// has no account_value block.
	AccountValue *PolicyAccountValue
	// UniversalLife is the policy's UL contract terms; nil when the basis
	// has no universal_life block.
	UniversalLife *PolicyUniversalLife
	// FixedIndexedAnnuity is the policy's FIA contract terms; nil when the
	// basis has no fixed_indexed_annuity block.
	FixedIndexedAnnuity *PolicyFIA
	// ISWL is the policy's ISWL contract terms; nil when the basis has no
	// interest_sensitive_whole_life block.
	ISWL *PolicyISWL
	// IndexedUniversalLife is the policy's IUL contract terms; nil when the
	// basis has no indexed_universal_life block.
	IndexedUniversalLife *PolicyIUL
	// Premium is the policy's premium module assumptions; nil when the basis
	// has no premium block.
	Premium *PolicyPremium
	// Dividends is the policy's dividend basis; nil when the basis has no
	// dividends block.
	Dividends *PolicyDividends
	// Endowment is the policy's maturity and survival benefits; nil when the
	// basis has no endowment block.
	Endowment *PolicyEndowment
	// PolicyLoans is the policy's loan assumptions; nil when the basis has
	// no policy_loans block.
	PolicyLoans *PolicyLoanTerms
}

// MortalityFor resolves the basis' mortality for one policy: the table (and
// its key), the improvement for the policy's sex, the scalar, the additive
// and the monthly method. Its errors are joined, in that order.
func (b *Basis) MortalityFor(p Policy) (ExperienceMortality, error) {
	var m ExperienceMortality
	var errs [5]error
	m.Table, errs[0] = b.MortalityTable.For(p)
	if errs[0] == nil {
		m.Table, errs[0] = m.Table.ForPolicy(b.MortalityTable.Key(), p)
	}
	m.Improvement, errs[1] = b.Improvement.For(p)
	if errs[1] == nil {
		m.Improvement, errs[1] = m.Improvement.ForSex(p.Sex)
	}
	m.Scalar, errs[2] = b.MortalityScalar.For(p)
	m.Additive, errs[3] = b.MortalityAdditive.For(p)
	m.Monthly = b.MortalityMonthly
	m.RatedAgeGradeOff, errs[4] = b.MortalityRatedAgeGradeOff.For(p)
	return m, errors.Join(errs[:]...)
}

// IssueAgeTables appends to dst the policy's tables that are read at its
// issue age and must have a row for it: the mortality table, the UL, ISWL
// or IUL COI table and each secondary guarantee's COI table (HasCOITable),
// as For resolved them; a table the basis lacks is left out. dst lets a
// caller on the per-policy path keep the list on its stack.
func (pb *PolicyBasis) IssueAgeTables(dst []*SelectUltimateTable) []*SelectUltimateTable {
	if pb.Mortality.Table != nil {
		dst = append(dst, pb.Mortality.Table)
	}
	ul := pb.UniversalLife
	if pb.IndexedUniversalLife != nil {
		ul = pb.IndexedUniversalLife.PolicyUL
	}
	if ul != nil {
		if ul.COITable != nil {
			dst = append(dst, ul.COITable)
		}
		if ul.GuaranteedCOITable != nil {
			dst = append(dst, ul.GuaranteedCOITable)
		}
		for i := range ul.SecondaryGuarantees {
			if g := &ul.SecondaryGuarantees[i]; g.HasCOITable && g.COITable != nil {
				dst = append(dst, g.COITable)
			}
		}
	}
	if pb.ISWL != nil && pb.ISWL.COITable != nil {
		dst = append(dst, pb.ISWL.COITable)
	}
	return dst
}

// IssueAgeTablesFor appends to dst the tables IssueAgeTables lists for p,
// resolving only them, not the whole basis (For): the in-force reader's
// check of every record. A table For could not resolve is left out (the
// projection reports its error).
func (b *Basis) IssueAgeTablesFor(p Policy, dst []*SelectUltimateTable) []*SelectUltimateTable {
	dst = appendTableFor(dst, b.MortalityTable, p)
	ul := b.UniversalLife
	if b.IndexedUniversalLife != nil {
		ul = b.IndexedUniversalLife.UL
	}
	if ul != nil {
		dst = appendTableFor(dst, ul.COITable, p)
		dst = appendTableFor(dst, ul.GuaranteedCOITable, p)
		for i := range ul.SecondaryGuarantees {
			if g := &ul.SecondaryGuarantees[i]; g.HasCOITable {
				dst = appendTableFor(dst, g.COITable, p)
			}
		}
	}
	if b.ISWL != nil {
		dst = appendTableFor(dst, b.ISWL.COITable, p)
	}
	return dst
}

// appendTableFor appends v's table for p, its block for p's key, unless it
// is nil or does not resolve.
func appendTableFor(dst []*SelectUltimateTable, v Varying[*SelectUltimateTable], p Policy) []*SelectUltimateTable {
	t, err := v.For(p)
	if err == nil {
		t, err = t.ForPolicy(v.Key(), p)
	}
	if err != nil || t == nil {
		return dst
	}
	return append(dst, t)
}

// For resolves the basis for one policy.
func (b *Basis) For(p Policy) (PolicyBasis, error) {
	var pb PolicyBasis
	var errs [31]error
	pb.Mortality, errs[11] = b.MortalityFor(p)
	pb.Lapse.ByPolicyYear, errs[1] = b.LapseByPolicyYear.For(p)
	pb.Lapse.Scalar, errs[14] = scalarFor(b.LapseScalar, p)
	pb.Lapse.Additive, errs[15] = b.LapseAdditive.For(p)
	pb.Lapse.Monthly = b.LapseMonthly
	pb.LapseBeforePremium = b.LapseBeforePremium
	pb.Lapse.Skew, errs[24] = b.LapseSkew.For(p)
	pb.Lapse.Dynamic, errs[25] = b.DynamicLapse.For(p)
	pb.PaidUpLapse.ByPolicyYear, errs[2] = b.PaidUpLapseByPolicyYear.For(p)
	pb.PaidUpLapse.Scalar, errs[16] = scalarFor(b.PaidUpLapseScalar, p)
	pb.PaidUpLapse.Additive, errs[17] = b.PaidUpLapseAdditive.For(p)
	pb.PaidUpLapse.Monthly = b.LapseMonthly
	var maturity float64
	maturity, errs[26] = b.MaturityAge.For(p)
	pb.MaturityAge = int(maturity)
	pb.ETIElection, errs[27] = b.ETIElection.For(p) // 0 or 1, a rule read from the in-force file too (Validate)
	pb.ETIMortalityScalar, errs[28] = scalarFor(b.ETIMortalityScalar, p)
	pb.ETIAmount = b.ETIAmount
	pb.ExpensePerPolicyPA, errs[4] = b.ExpensePerPolicyPA.For(p)
	pb.ExpensePctPremium, errs[5] = b.ExpensePctPremium.For(p)
	pb.AcqPerPolicy, errs[6] = b.AcqPerPolicy.For(p)
	pb.AcqPer1000Face, errs[7] = b.AcqPer1000Face.For(p)
	pb.AcqPctFirstYear, errs[8] = b.AcqPctFirstYear.For(p)
	pb.CommissionUpfront, errs[9] = b.CommissionUpfront.For(p)
	pb.CommissionTrail, errs[10] = b.CommissionTrail.ForFrom(p, 12) // its list from policy year 2
	pb.ExpensePctAV, errs[20] = b.ExpensePctAV.For(p)
	pb.ExpenseInflation, errs[30] = b.ExpenseInflation.For(p)
	pb.PremiumTax, errs[21] = b.PremiumTax.For(p)
	pb.CommissionUpfrontPctAV, errs[22] = b.CommissionUpfrontPctAV.For(p)
	pb.CommissionTrailPctAV, errs[23] = b.CommissionTrailPctAV.ForFrom(p, 12)
	pb.CashValues, errs[18] = b.CashValues.For(p)
	pb.DeathBenefit, errs[19] = b.DeathBenefit.For(p)
	if err := errors.Join(errs[:]...); err != nil {
		return PolicyBasis{}, err
	}
	if len(b.LimitedDeathBenefit.Values()) > 0 {
		l, err := b.LimitedDeathBenefit.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.LimitedDeathBenefit = l
		if l != nil && l.AccidentalFullFace {
			if len(b.AccidentalDeathShare.Values()) == 0 {
				return PolicyBasis{}, errors.New("limited_death_benefit: accidental_deaths full_face needs accidental_death_share (the share of deaths that are accidental by attained age)")
			}
			if pb.AccidentalDeathShare, err = b.AccidentalDeathShare.For(p); err != nil {
				return PolicyBasis{}, err
			}
		}
	}
	if b.AccountValue != nil {
		av, err := b.AccountValue.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.AccountValue = av
	}
	if b.UniversalLife != nil {
		ul, err := b.UniversalLife.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.UniversalLife = ul
	}
	if b.FixedIndexedAnnuity != nil {
		fia, err := b.FixedIndexedAnnuity.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.FixedIndexedAnnuity = fia
	}
	if b.ISWL != nil {
		w, err := b.ISWL.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.ISWL = w
	}
	if b.IndexedUniversalLife != nil {
		iul, err := b.IndexedUniversalLife.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.IndexedUniversalLife = iul
	}
	if b.Premium != nil {
		pr, err := b.Premium.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.Premium = pr
	}
	if b.Dividends != nil {
		d, err := b.Dividends.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.Dividends = d
	}
	if b.Endowment != nil {
		en, err := b.Endowment.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.Endowment = en
	}
	if b.Chargebacks != nil {
		c, err := b.Chargebacks.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.Chargebacks = c
	}
	if b.PolicyLoans != nil {
		l, err := b.PolicyLoans.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.PolicyLoans = l
	}
	if b.PostLevelTerm != nil {
		plt, shock, err := b.PostLevelTerm.For(p)
		if err != nil {
			return PolicyBasis{}, err
		}
		pb.PLT, pb.Lapse.Shock = &plt, shock
	}
	if pb.Mortality.Table == nil {
		return PolicyBasis{}, fmt.Errorf("no mortality table for %v", p)
	}
	return pb, nil
}

// ETIAmount is the face extended term insurance covers.
type ETIAmount string

const (
	// ETIFaceLessDebt covers the face less the loan balance (Model #808,
	// NSLI): the default.
	ETIFaceLessDebt ETIAmount = "face_less_debt"
	// ETIFace covers the full face.
	ETIFace ETIAmount = "face"
)

// scalarFor resolves a scalar that defaults to 1 when it has no rules, as in
// a Basis built in code rather than loaded from a file.
func scalarFor(v Varying[float64], p Policy) (float64, error) {
	if len(v.rules) == 0 {
		return 1, nil
	}
	return v.forBlank(p, 1) // a record a table has no row for: 1, as the key left out (TB D10)
}

// matures reports whether any policy has a maturity age.
func (b *Basis) matures() bool {
	return b.MaturityAge.ReadsInforce() || slices.ContainsFunc(b.MaturityAge.Values(), func(a float64) bool { return a > 0 })
}

// glwb reports whether the basis has a GLWB rider (an FDA's or FIA's).
func (b *Basis) glwb() bool {
	return b.AccountValue != nil && b.AccountValue.HasGLWB() || b.FixedIndexedAnnuity != nil && b.FixedIndexedAnnuity.HasGLWB()
}

// HasImprovement reports whether any policy's mortality is improved.
func (b *Basis) HasImprovement() bool {
	for _, mi := range b.Improvement.Values() {
		if !mi.IsZero() {
			return true
		}
	}
	return false
}

// liabilityFile mirrors the YAML layout. Pointers distinguish a key that is
// missing from one explicitly set to zero.
type liabilityFile struct {
	BasisName    string   `yaml:"basis_name"`
	DiscountRate *float64 `yaml:"discount_rate" blank:"0" blankclass:"rate"`
	// Lapse is the premium-paying lapses (an annuity's full surrenders);
	// PaidUpLapse the extended term policies' surrenders. Format version 1
	// wrote their keys at the top level (Moves).
	Lapse       *lapseFile       `yaml:"lapse"`
	PaidUpLapse *paidUpLapseFile `yaml:"paid_up_lapse"`
	// Reduced paid-up is not supported (NoReducedPaidUp): rpu_election 0 is
	// accepted and ignored, so older files still load; anything else, and
	// rpu_basis and rpu_min_premium_years, is refused (refuseReducedPaidUp).
	RPUElection        *Varying[float64] `yaml:"rpu_election" blank:"0" blankclass:"feature"`
	RPUBasis           *Varying[string]  `yaml:"rpu_basis"`
	RPUMinPremiumYears *Varying[float64] `yaml:"rpu_min_premium_years" blank:"0" blankclass:"feature"`
	MaturityAge        *Varying[float64] `yaml:"maturity_age" blank:"mortality table end" blankclass:"feature"` // optional; whole_life, preneed, fda and fia; default 0 (none)
	// LapseAtHorizon is optional; default false: every product.
	LapseAtHorizon *yesNo `yaml:"lapse_at_horizon"`
	// Extended term insurance (ETI), optional; preneed, whole life and term.
	ETIElection        *Varying[float64]          `yaml:"eti_election" blank:"0" blankclass:"feature"`                // 0 (the default) or 1
	ETIAmount          *string                    `yaml:"eti_amount"`                                                 // face_less_debt (default) or face
	ETIMortalityScalar *Varying[float64]          `yaml:"eti_mortality_scalar" blank:"1" blankclass:"multiplicative"` // default 1
	Expenses           *expensesFile              `yaml:"expenses"`                                                   // optional; blank: none
	Commissions        *commissionsFile           `yaml:"commissions"`                                                // optional; blank: none
	Mortality          *mortalityFile             `yaml:"mortality"`                                                  // optional; left out, no deaths
	PostLevelTerm      *pltFile                   `yaml:"post_level_term"`                                            // optional
	CashValues         *Varying[cashValueFile]    `yaml:"cash_values"`                                                // optional
	DeathBenefit       *Varying[deathBenefitFile] `yaml:"death_benefit"`                                              // optional
	// LimitedDeathBenefit is optional; products preneed and whole_life
	// only (limiteddeathbenefit.go).
	LimitedDeathBenefit *Varying[limitedDeathBenefitFile] `yaml:"limited_death_benefit"`
	// AccidentalDeathShare is read only when a limited_death_benefit rule
	// sets accidental_deaths: full_face, and then required.
	AccidentalDeathShare *Varying[accidentalShareFile] `yaml:"accidental_death_share"`
	AccountValue         *accountValueFile             `yaml:"account_value"`  // optional; product fda only
	UniversalLife        *universalLifeFile            `yaml:"universal_life"` // optional; product ul only
	Premium              *premiumFile                  `yaml:"premium"`        // optional; default the record's modal_premium
	// FixedIndexedAnnuity is optional; product fia only.
	FixedIndexedAnnuity *fiaFile       `yaml:"fixed_indexed_annuity"`
	Dividends           *dividendsFile `yaml:"dividends"` // optional; products whole_life, preneed and endowment only
	Endowment           *endowmentFile `yaml:"endowment"` // optional; product endowment only (and required there)
	// ISWL is optional; product iswl only.
	ISWL *iswlFile `yaml:"interest_sensitive_whole_life"`
	// IndexedUniversalLife is optional; product iul only.
	IndexedUniversalLife *iulFile `yaml:"indexed_universal_life"`
	// Riders is optional; default none (riders.go).
	Riders []riderFile `yaml:"riders"`
	// PolicyLoans is optional; products whole_life, preneed, endowment,
	// iswl, ul and iul only.
	PolicyLoans *policyLoansFile `yaml:"policy_loans"`
}

// mortalityFile is the mortality block: the table, its scalar and addition
// to the rate, the monthly conversion and improvement.
type mortalityFile struct {
	RatedAgeGradeOff *ratedAgeGradeOffFile     `yaml:"rated_age_grade_off"`
	Table            *Varying[tableRef]        `yaml:"table"`                                        // optional; left out, no deaths
	Scalar           *Varying[float64]         `yaml:"scalar" blank:"1" blankclass:"multiplicative"` // optional; default 1
	Additive         *Varying[float64]         `yaml:"additive" blank:"0" blankclass:"additive"`     // optional; default 0
	Monthly          *string                   `yaml:"monthly_conversion"`                           // optional; default exponential
	Improvement      *Varying[improvementFile] `yaml:"improvement"`                                  // optional; default none
	// Toward weighs the table toward an industry table (prudentmortality.go);
	// optional; left out, the table as given.
	Toward *towardFile `yaml:"toward"`
}

// lapseFile is the lapse block: a decrement's rates, scale and addition to
// the rate, and what shapes them.
type lapseFile struct {
	Rates *Varying[[]float64] `yaml:"rates_by_policy_year" blank:"0" blankclass:"rate"`
	// RatesTable is the rates from a table file (ratetable.go), in place
	// of Rates.
	RatesTable *rateTableFile      `yaml:"rates_table" form:"block"`
	Scalar     *Varying[float64]   `yaml:"scalar" blank:"1" blankclass:"multiplicative"` // optional; default 1
	Additive   *Varying[float64]   `yaml:"additive" blank:"0" blankclass:"additive"`     // optional; default 0
	Monthly    *string             `yaml:"monthly_conversion"`                           // optional; default exponential
	Skew       *Varying[[]float64] `yaml:"skew_by_policy_year" tail:"zero" blank:"0" blankclass:"feature"`
	// OnDueDate is after_premium (the default) or before_premium: whether a
	// premium month's lapses pay that premium; traditional products only.
	OnDueDate *string                    `yaml:"on_due_date"`
	Dynamic   *Varying[dynamicLapseFile] `yaml:"dynamic"` // optional; account value contracts
	// The universal life secondary guarantee's lapse while a guarantee
	// holds the policy (secondaryguarantee.go); UL and IUL only.
	WhenGuaranteedZeroAV  *Varying[[]float64] `yaml:"when_guaranteed_zero_av_by_policy_year" blank:"0" blankclass:"feature"`
	ScalarWhileGuaranteed *Varying[float64]   `yaml:"scalar_while_guaranteed" blank:"1" blankclass:"multiplicative"`
}

// paidUpLapseFile is the paid_up_lapse block: the extended term policies'
// surrender rates (the key keeps the name it had when reduced paid-up
// policies read it too).
type paidUpLapseFile struct {
	Rates    *Varying[[]float64] `yaml:"rates_by_policy_year" blank:"0" blankclass:"rate"`
	Scalar   *Varying[float64]   `yaml:"scalar" blank:"1" blankclass:"multiplicative"` // optional; default 1
	Additive *Varying[float64]   `yaml:"additive" blank:"0" blankclass:"additive"`     // optional; default 0
}

// PathKeys are the dotted keys of a liability assumptions file whose values
// are files, relative to the file (yamlx extends rewrites them in a base).
// A varies-by rule list applies to each rule's value. The corridor is a
// path unless gpt or none. A standard table's key may give its file in
// the mapping form {file, between} (TB5): its .file is a path too
// (standardFileKeys).
var PathKeys = append(pathKeys, tableFileKeys(pathKeys)...)

// pathKeys are PathKeys but the standard tables' .file keys.
var pathKeys = []string{
	"mortality.table",
	"mortality.improvement.scale",
	"mortality.toward.table",
	"mortality.toward.weights:vm20",
	"account_value.interest_scenarios",
	"account_value.contract.minimum_cash_value.rate.model805.cmt.series",
	"account_value.contract.minimum_cash_value.redetermination.cmt_series",
	"account_value.contract.minimum_cash_value.maturity_income.mortality",
	"account_value.contract.annuitization_purchase.mortality",
	"fixed_indexed_annuity.contract.minimum_cash_value.rate.model805.cmt.series",
	"fixed_indexed_annuity.contract.minimum_cash_value.redetermination.cmt_series",
	"fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.mortality",
	"fixed_indexed_annuity.contract.annuitization_purchase.mortality",
	"universal_life.interest_scenarios",
	"universal_life.coi.table",
	"universal_life.coi.guaranteed_table",
	"universal_life.surrender_charge_per_1000.table",
	"premium.rate_table",
	"universal_life.corridor:gpt,none",
	"universal_life.secondary_guarantees[].coi.table",
	"universal_life.secondary_guarantees[].minimum_premium_annual.table",
	"universal_life.secondary_guarantee.coi.table",
	"universal_life.secondary_guarantee.minimum_premium_annual.table",
	"dividends.scale.table",
	"dividends.bonus.cash_value_rate.table",
	"dividends.pua_scale.table",
	"dividends.pua_purchase_rate.table",
	"dividends.pua_cash_value_rate.table",
	"dividends.interest_scenarios",
	"dividends.interest_adjustment.base.table",
	"dividends.interest_adjustment.base.net_premium.table",
	"fixed_indexed_annuity.interest_scenarios",
	"fixed_indexed_annuity.index_scenarios",
	"interest_sensitive_whole_life.interest_scenarios",
	"interest_sensitive_whole_life.coi.table",
	"interest_sensitive_whole_life.pua_purchase_rate.table",
	"interest_sensitive_whole_life.pua_cash_value_rate.table",
	"interest_sensitive_whole_life.surrender_charge_per_1000.table",
	"indexed_universal_life.interest_scenarios",
	"indexed_universal_life.index_scenarios",
	"indexed_universal_life.coi.table",
	"indexed_universal_life.coi.guaranteed_table",
	"indexed_universal_life.surrender_charge_per_1000.table",
	"indexed_universal_life.corridor:gpt,none",
	"indexed_universal_life.secondary_guarantees[].coi.table",
	"indexed_universal_life.secondary_guarantees[].minimum_premium_annual.table",
	"riders[].claim_rate.table",
	"riders[].claim_cost_per_1000.table",
	"riders[].incidence.table",
	"riders[].mortality.table",
	"riders[].premium_per_1000.table",
	"account_value.contract.glwb.withdrawal_pct_table",
	"account_value.contract.glwb[].withdrawal_pct_table",
	"fixed_indexed_annuity.contract.glwb.withdrawal_pct_table",
	"fixed_indexed_annuity.contract.glwb[].withdrawal_pct_table",
	"policy_loans.interest_scenarios",
	// The rate tables (ratetable.go): a file, or {file, columns}.
	"lapse.rates_table",
	"lapse.rates_table.file",
	"account_value.contract.partial_withdrawal_table",
	"account_value.contract.partial_withdrawal_table.file",
	"fixed_indexed_annuity.contract.partial_withdrawal_table",
	"fixed_indexed_annuity.contract.partial_withdrawal_table.file",
	"universal_life.partial_withdrawal_table",
	"universal_life.partial_withdrawal_table.file",
	"indexed_universal_life.partial_withdrawal_table",
	"indexed_universal_life.partial_withdrawal_table.file",
}

// Moves are the keys format version 2 moved, and the keys renamed since
// (yamlx.Move): a file read with an old key reads it at its new place, with
// a warning, and `actuarigo upgrade` rewrites it. The market value
// adjustment's current_rate is its market_rate (one value, or each rule's).
var Moves = []yamlx.Move{
	{From: "lapse_by_policy_year", To: "lapse.rates_by_policy_year"},
	{From: "lapse_scalar", To: "lapse.scalar"},
	{From: "lapse_additive", To: "lapse.additive"},
	{From: "lapse_monthly_conversion", To: "lapse.monthly_conversion"},
	{From: "lapse_skew_by_policy_year", To: "lapse.skew_by_policy_year"},
	{From: "dynamic_lapse", To: "lapse.dynamic"},
	{From: "universal_life.lapse_when_guaranteed_zero_av_by_policy_year", To: "lapse.when_guaranteed_zero_av_by_policy_year"},
	{From: "universal_life.lapse_scalar_while_guaranteed", To: "lapse.scalar_while_guaranteed"},
	{From: "indexed_universal_life.lapse_when_guaranteed_zero_av_by_policy_year", To: "lapse.when_guaranteed_zero_av_by_policy_year"},
	{From: "indexed_universal_life.lapse_scalar_while_guaranteed", To: "lapse.scalar_while_guaranteed"},
	{From: "paid_up_lapse_by_policy_year", To: "paid_up_lapse.rates_by_policy_year"},
	{From: "paid_up_lapse_scalar", To: "paid_up_lapse.scalar"},
	{From: "paid_up_lapse_additive", To: "paid_up_lapse.additive"},
	{From: "account_value.policy_fee", To: "account_value.contract.policy_fee"},
	{From: "account_value.free_withdrawal", To: "account_value.contract.free_withdrawal"},
	{From: "account_value.annuitization_rate", To: "account_value.contract.annuitization_rate"},
	{From: "account_value.surrender_charge_by_policy_year", To: "account_value.contract.surrender_charge_by_policy_year"},
	{From: "account_value.partial_withdrawal_by_policy_year", To: "account_value.contract.partial_withdrawal_by_policy_year"},
	{From: "account_value.minimum_cash_value", To: "account_value.contract.minimum_cash_value"},
	{From: "account_value.market_value_adjustment", To: "account_value.contract.market_value_adjustment"},
	{From: "account_value.glwb", To: "account_value.contract.glwb"},
	{From: "fixed_indexed_annuity.surrender_charge_by_policy_year", To: "fixed_indexed_annuity.contract.surrender_charge_by_policy_year"},
	{From: "fixed_indexed_annuity.market_value_adjustment", To: "fixed_indexed_annuity.contract.market_value_adjustment"},
	{From: "fixed_indexed_annuity.free_withdrawal", To: "fixed_indexed_annuity.contract.free_withdrawal"},
	{From: "fixed_indexed_annuity.minimum_cash_value", To: "fixed_indexed_annuity.contract.minimum_cash_value"},
	{From: "fixed_indexed_annuity.annuitization_rate", To: "fixed_indexed_annuity.contract.annuitization_rate"},
	{From: "fixed_indexed_annuity.partial_withdrawal_by_policy_year", To: "fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year"},
	{From: "fixed_indexed_annuity.policy_fee", To: "fixed_indexed_annuity.contract.policy_fee"},
	{From: "fixed_indexed_annuity.glwb", To: "fixed_indexed_annuity.contract.glwb"},
	{From: "account_value.contract.market_value_adjustment.current_rate", To: "account_value.contract.market_value_adjustment.market_rate"},
	{From: "account_value.contract.market_value_adjustment[].value.current_rate", To: "account_value.contract.market_value_adjustment[].value.market_rate"},
	{From: "interest_sensitive_whole_life.market_value_adjustment.current_rate", To: "interest_sensitive_whole_life.market_value_adjustment.market_rate"},
	{From: "interest_sensitive_whole_life.market_value_adjustment[].value.current_rate", To: "interest_sensitive_whole_life.market_value_adjustment[].value.market_rate"},
}

// Renames are keys renamed whose old name the loader reads itself, at the
// new place, with a warning (a deprecated field), rather than through
// Moves: the basis hash is of the document as moved, so a file keeping
// the old name hashes as it did. `actuarigo upgrade` and the GUI rename
// them as they move Moves (UpgradeMoves). A GLWB's
// fee_pct_of_benefit_base is its fee_pct (one block, or each design's).
var Renames = []yamlx.Move{
	{From: "account_value.contract.glwb.fee_pct_of_benefit_base", To: "account_value.contract.glwb.fee_pct"},
	{From: "account_value.contract.glwb[].fee_pct_of_benefit_base", To: "account_value.contract.glwb[].fee_pct"},
	{From: "fixed_indexed_annuity.contract.glwb.fee_pct_of_benefit_base", To: "fixed_indexed_annuity.contract.glwb.fee_pct"},
	{From: "fixed_indexed_annuity.contract.glwb[].fee_pct_of_benefit_base", To: "fixed_indexed_annuity.contract.glwb[].fee_pct"},
}

// UpgradeMoves are the moves `actuarigo upgrade` and the GUI make: Moves,
// then Renames.
var UpgradeMoves = append(slices.Clip(Moves), Renames...)

// PaidUpLapseKey is the extended term policies' surrender rates.
const PaidUpLapseKey = "paid_up_lapse.rates_by_policy_year"

// NoReducedPaidUp is why a reduced paid-up key is refused (SPEC_V2): a
// lapse takes its cash value or extended term, one choice per product.
const NoReducedPaidUp = "reduced paid-up is not supported; a lapse takes the cash value or extended term (eti_election 0 or 1)"

// refuseReducedPaidUp refuses the reduced paid-up keys a file sets:
// rpu_election other than 0, and rpu_basis and rpu_min_premium_years
// whatever their value. rpu_election 0 is accepted and ignored, so older
// files written with it load. paid_up_lapse is not one of them: extended
// term policies surrender at it.
func refuseReducedPaidUp(req *block, f *liabilityFile) {
	refuse := func(key string) { req.errs = append(req.errs, fmt.Errorf("%s: %s", key, NoReducedPaidUp)) }
	nonzero := func(x float64) bool { return x != 0 }
	if v := f.RPUElection; v != nil && (v.ReadsInforce() || slices.ContainsFunc(v.Values(), nonzero)) {
		refuse("rpu_election")
	}
	if f.RPUBasis != nil {
		refuse("rpu_basis")
	}
	if f.RPUMinPremiumYears != nil {
		refuse("rpu_min_premium_years")
	}
}

// ElectsETI reports whether some policy can take extended term: an
// eti_election of 1 for some policy, or read from the in-force file.
func (b *Basis) ElectsETI() bool {
	return b.ETIElection.ReadsInforce() || slices.Contains(b.ETIElection.Values(), 1)
}

// CheckETIElection checks one policy's eti_election: 0 (the cash value)
// or 1 (extended term), nothing between.
func CheckETIElection(x float64) error {
	if x != 0 && x != 1 {
		return fmt.Errorf("eti_election = %v must be 0 or 1: 0, a lapse takes the cash value; 1, a lapse during the premium period takes extended term (%s)", x, NoReducedPaidUp)
	}
	return nil
}

// Dependents are the keys that go only with secondary guarantees (the
// guarantees' own keys in their block, and lapse's): a file over a base
// that removes the guarantees (secondary_guarantees: ~), such as a
// guarantees-off sensitivity, removes them too.
var Dependents = func() []yamlx.Dependent {
	var out []yamlx.Dependent
	for _, block := range []string{"universal_life", iulKey} {
		keys := []string{block + ".test_frequency", block + ".zero_av_charges", block + ".deficit_interest_rate",
			"lapse.when_guaranteed_zero_av_by_policy_year", "lapse.scalar_while_guaranteed"}
		out = append(out, yamlx.Dependent{Key: block + ".secondary_guarantees", Keys: keys},
			yamlx.Dependent{Key: block + ".secondary_guarantee", Keys: keys})
	}
	return out
}()

// LoadOptions are what a run hands the loader beside the file: the
// projection's scenario files (projection.Settings), which every block that
// reads scenarios takes when ScenarioFromProjection is set, in place of its
// own deprecated interest_scenarios, index_scenarios and scenario keys.
// InterestRates or IndexLevels may be nil (the projection names no such
// file).
type LoadOptions struct {
	// ReplaceIndex uses a valuation scenario set in place of the line's
	// own or the model's baseline index scenario file.
	ReplaceIndex           bool
	InterestRates          *scenarios.InterestRates
	IndexLevels            *scenarios.IndexLevels
	ScenarioFromProjection bool
	// Layers are files merged over the file's chain before it is read
	// (yamlx.Layer): a sensitivity's all-lines file and a line's own
	// override (internal/runner sensitivities.go).
	Layers []yamlx.Layer
	// Check, when set, is the caller's check of the built basis (the
	// line's product, internal/runner loadBasis), run with the basis' own
	// checks so their errors are reported together.
	Check func(*Basis) error
	// Blocks are the product blocks the line's product always has
	// (projection.ProductBlocks): one the file leaves out loads as the
	// block with every key blank, each at its blank meaning.
	Blocks []string
}

// CheckKeys decodes a tree of liability assumption keys strictly, as the
// loader does, without asking for the required ones: an unknown key, or a
// value of the wrong form, is an error. For a file merged over others (a
// sensitivity's all-lines file), checked once before it merges; an
// operator ({times: x}) is checked as the number it holds (where it may go
// is checked when it merges over each line's).
func CheckKeys(doc *yamlx.Node) error {
	var f liabilityFile
	return yamlx.OperandsOnly(doc).Decode(&f)
}

// Options are the yamlx options a liability assumptions file is read with
// (its chain, and layers merged over it): its path keys, moved keys,
// dependent keys and operators ({times: x}, {plus: x}).
func Options(layers []yamlx.Layer) yamlx.Options {
	// from_table can sit inside any varying assumption. It is a file path for
	// extends, but has no single form field for the GUI's PathKeys inventory.
	keys := append(slices.Clone(PathKeys), "**.from_table")
	return yamlx.Options{PathKeys: keys, Moves: Moves, Layers: layers, Dependents: Dependents, Operators: true}
}

// LoadBasis reads liability assumptions from a YAML file, each block on
// its own scenario files (LoadBasisWith with no options). Mortality table
// and improvement scale paths in the file are resolved relative to the
// YAML file's directory.
func LoadBasis(path string) (*Basis, error) {
	return LoadBasisWith(path, LoadOptions{})
}

// LoadBasisWith reads liability assumptions as LoadBasis does, with the
// run's options: in projection mode (opts.ScenarioFromProjection) every
// block reads the projection's scenario files.
func LoadBasisWith(path string, opts LoadOptions) (*Basis, error) {
	b, err := loadBasisWith(path, opts)
	// A file the basis names that cannot be found or read is the one
	// thing that stops a run (UI02_2a): said alone, in plain words, never
	// led by the key that names it.
	if fe := (*yamlx.FileError)(nil); err != nil && errors.As(err, &fe) {
		return nil, fe
	}
	return b, err
}

func loadBasisWith(path string, opts LoadOptions) (*Basis, error) {
	src := &scenarioSource{opts: opts}
	var f liabilityFile
	ld, err := yamlx.LoadWith(path, Options(opts.Layers), &f)
	// Keys in error do not stop the layers after the decode: they are read
	// as left out, and the errors a left-out key alone causes are not
	// reported (decoded.Dropped).
	decoded := &yamlx.DecodeErrors{}
	if err != nil && !errors.As(err, &decoded) || err != nil && !decoded.Complete {
		return nil, err
	}
	yf, sources := ld.File, ld.Sources
	f.blankBlocks(opts.Blocks)

	req := &block{} // the file's top level: its keys have no block prefix
	b := &Basis{Name: f.BasisName, SourceFile: path, SourceFiles: sources, FormatVersion: ld.Version, Warnings: ld.Warnings, InputFiles: ld.Paths}
	if src.fromProjection() { // set before opts.Check, which reads it (a treaty's modco rate)
		b.ProjectionInterestRates = opts.InterestRates
	}
	b.SourceSHA256 = yf.SHA256

	b.DiscountRate = yamlx.DeclaredValue(f, "DiscountRate", f.DiscountRate) // blank: 0
	f.resolveRateTables(req, path)
	for _, err := range resolveTables(f, path) { // from_table (UI03)
		req.add(err)
	}
	if f.Lapse == nil {
		f.Lapse = &lapseFile{}
	}
	if f.PaidUpLapse == nil {
		f.PaidUpLapse = &paidUpLapseFile{}
	}
	// Left out, no lapses (as [] loads).
	b.LapseByPolicyYear = optional(req, f.Lapse.Rates, "lapse.rates_by_policy_year", []float64{})
	// Extended term's surrender rates; left out, none.
	b.PaidUpLapseByPolicyYear = Flat([]float64{}).Named(PaidUpLapseKey)
	if f.PaidUpLapse.Rates != nil {
		b.PaidUpLapseByPolicyYear = orNone(req, f.PaidUpLapse.Rates, PaidUpLapseKey, []float64{})
	}
	refuseReducedPaidUp(req, &f)
	b.MaturityAge = optional(req, f.MaturityAge, "maturity_age", 0)
	b.LapseAtHorizon = f.LapseAtHorizon != nil && bool(*f.LapseAtHorizon)
	b.ETIElection = optional(req, f.ETIElection, "eti_election", 0)
	if f.ETIMortalityScalar != nil {
		b.ETIMortalityScalar = optional(req, f.ETIMortalityScalar, "eti_mortality_scalar", 1)
	}
	b.ETIAmount = choice(req, f.ETIAmount, "eti_amount", ETIFaceLessDebt, ETIFaceLessDebt, ETIFace)
	b.LapseScalar = optional(req, f.Lapse.Scalar, "lapse.scalar", 1)
	b.LapseAdditive = optional(req, f.Lapse.Additive, "lapse.additive", 0)
	b.PaidUpLapseScalar = optional(req, f.PaidUpLapse.Scalar, "paid_up_lapse.scalar", 1)
	b.PaidUpLapseAdditive = optional(req, f.PaidUpLapse.Additive, "paid_up_lapse.additive", 0)
	b.LapseSkew = optional(req, f.Lapse.Skew, "lapse.skew_by_policy_year", []float64{})
	b.LapseBeforePremium = choice(req, f.Lapse.OnDueDate, "lapse.on_due_date", "after_premium", "after_premium", "before_premium") == "before_premium"
	b.LapseMonthly = Exponential
	if f.Lapse.Monthly != nil {
		b.LapseMonthly, err = parseMonthlyMethod("lapse.monthly_conversion", *f.Lapse.Monthly)
		req.add(err)
	}
	// Expenses and commissions left out (the blocks, or any key of them)
	// are none: 0, or [] by policy year.
	if f.Expenses == nil {
		f.Expenses = &expensesFile{}
	}
	{
		b.ExpensePerPolicyPA = orNone(req, f.Expenses.PerPolicyAnnual, "expenses.per_policy_annual", 0)
		b.ExpensePctPremium = orNone(req, f.Expenses.PctOfPremium, "expenses.pct_of_premium", 0)
		b.ExpensePctAV = optional(req, f.Expenses.PctOfAV, "expenses.pct_of_av", 0)
		b.PremiumTax = optional(req, f.Expenses.PremiumTax, "expenses.premium_tax", 0)
		b.ExpenseInflation = orNone(req, f.Expenses.Inflation, "expenses.inflation", 0)
		a := f.Expenses.Acquisition
		if a == nil {
			a = &acquisitionFile{}
		}
		b.AcqPerPolicy = orNone(req, a.PerPolicy, "expenses.acquisition.per_policy", 0)
		b.AcqPer1000Face = orNone(req, a.Per1000Face, "expenses.acquisition.per_1000_face", 0)
		b.AcqPctFirstYear = orNone(req, a.PctFirstYear, "expenses.acquisition.pct_of_first_year_premium", 0)
	}
	if f.Commissions == nil {
		f.Commissions = &commissionsFile{}
	}
	{
		b.CommissionUpfront = orNone(req, f.Commissions.Upfront, "commissions.upfront_pct_of_premium", 0)
		b.CommissionTrail = orNone(req, f.Commissions.Trail, "commissions.trail_pct_of_premium_by_policy_year", []float64{})
		b.CommissionUpfrontPctAV = optional(req, f.Commissions.UpfrontAV, "commissions.upfront_pct_of_av", 0)
		// Left out, as a file's [] loads.
		b.CommissionTrailPctAV = optional(req, f.Commissions.TrailAV, "commissions.trail_pct_of_av_by_policy_year", []float64{})
		if c := f.Commissions.Chargebacks; c != nil {
			var err error
			b.Chargebacks, err = c.build()
			req.add(err)
		}
	}
	// The mortality block, its table and its scalar are optional: a table
	// left out is no deaths (noDeathsTable), a scalar left out is 1.
	if f.Mortality == nil {
		f.Mortality = &mortalityFile{}
	}
	tablePaths := given(req, tablePaths(f.Mortality.Table), "mortality.table")
	b.MortalityScalar = optional(req, f.Mortality.Scalar, "mortality.scalar", 1)
	b.MortalityAdditive = optional(req, f.Mortality.Additive, "mortality.additive", 0)
	b.MortalityRatedAgeGradeOff, err = f.Mortality.RatedAgeGradeOff.build()
	req.add(err)
	b.MortalityMonthly = Exponential
	if f.Mortality.Monthly != nil {
		b.MortalityMonthly, err = parseMonthlyMethod("mortality.monthly_conversion", *f.Mortality.Monthly)
		req.add(err)
	}
	// Optional; default none: the off value the GUI writes (a flat rate
	// of 0, generational from 2015), so absent and off load the same.
	none, generational, base := 0.0, "generational", 2015
	improvements := Flat(improvementFile{Rate: &none, Type: &generational, BaseYear: &base})
	if f.Mortality.Improvement != nil {
		improvements = *f.Mortality.Improvement
	}
	improvements.name = "mortality.improvement"
	// The blocks build whatever keys are missing, so every error of these
	// two layers is reported at once. A block that fails is left out (and
	// named in failed), so the checks after them can still run.
	var built []error
	var failed []string
	fail := func(key string, err error) {
		built, failed = append(built, err), append(failed, key)
	}

	// Each table and scale file is read once, however many rules use it.
	// A toward block weighs each table toward its industry table as it is
	// read; a company table left out or blank is the industry table alone.
	toward, err := f.Mortality.Toward.build(path)
	if err != nil {
		fail(towardKey, err)
	}
	loadScale := cached(path, LoadImprovementScaleCSV)
	improvement, improvementErr := mapVarying(improvements, func(f improvementFile) (MortalityImprovement, error) {
		return f.build(loadScale)
	})
	loadTable := blankAs(cached(path, LoadSelectUltimateCSV), noDeathsTable)
	if toward != nil {
		// Each table is improved from its own date to the improvement's
		// base year as it is weighed (historical).
		if improvementErr == nil {
			toward.improveFrom(improvement)
		}
		loadTable = toward.over(cached(path, LoadSelectUltimateCSV))
	}
	switch {
	case f.Mortality.Table == nil && toward != nil:
		if t, err := toward.blend(nil, ""); err != nil {
			fail(towardKey, err)
		} else {
			b.MortalityTable = Flat(t).Named("mortality.table")
		}
	case f.Mortality.Table == nil:
		b.MortalityTable = Flat(noDeathsTable()).Named("mortality.table")
		b.NoMortalityTable = true
	default:
		if b.MortalityTable, err = mapVarying(tablePaths, loadTable); err != nil {
			fail("mortality.table", fmt.Errorf("mortality.table: %w", err))
		}
	}
	if toward != nil {
		b.Warnings = append(b.Warnings, toward.warnings()...)
		b.PrudentMortality = true
	}
	if b.Improvement, err = improvement, improvementErr; err != nil {
		fail("mortality.improvement", fmt.Errorf("mortality.improvement: %w", err))
	}
	if f.PostLevelTerm != nil {
		if b.PostLevelTerm, err = f.PostLevelTerm.build(); err != nil {
			b.PostLevelTerm = nil
			fail("post_level_term", err)
		}
		if err := b.PostLevelTerm.checkSelect(b.MortalityTable); err != nil {
			fail("post_level_term", err)
		}
		if f.PostLevelTerm.ShockLapsePerJumpRatio != nil {
			b.Warnings = append(b.Warnings, "post_level_term.shock_lapse_per_jump_ratio: the shock lapse is now min(shock_lapse_max, shock_lapse_per_jump_ratio × (jump ratio − 1)), 0 at a jump ratio of 1; a value fitted to the old formula (× jump ratio) needs re-fitting")
		}
	}
	if f.CashValues != nil {
		f.CashValues.name = "cash_values"
		if b.CashValues, err = mapVarying(*f.CashValues, cashValueFile.build); err != nil {
			b.CashValues = Varying[*CashValueSpec]{}
			fail("cash_values", fmt.Errorf("cash_values: %w", err))
		}
	}
	if f.DeathBenefit != nil {
		f.DeathBenefit.name = "death_benefit"
		if b.DeathBenefit, err = mapVarying(*f.DeathBenefit, deathBenefitFile.build); err != nil {
			b.DeathBenefit = Varying[*DeathBenefitSpec]{}
			fail("death_benefit", fmt.Errorf("death_benefit: %w", err))
		}
	}
	if f.LimitedDeathBenefit != nil {
		f.LimitedDeathBenefit.name = "limited_death_benefit"
		if b.LimitedDeathBenefit, err = mapVarying(*f.LimitedDeathBenefit, limitedDeathBenefitFile.build); err != nil {
			b.LimitedDeathBenefit = Varying[*LimitedDeathBenefit]{}
			fail("limited_death_benefit", fmt.Errorf("limited_death_benefit: %w", err))
		}
	}
	if f.AccidentalDeathShare != nil {
		f.AccidentalDeathShare.name = "accidental_death_share"
		if b.AccidentalDeathShare, err = mapVarying(*f.AccidentalDeathShare, accidentalShareFile.build); err != nil {
			b.AccidentalDeathShare = Varying[AccidentalDeathShare]{}
			fail("accidental_death_share", fmt.Errorf("accidental_death_share: %w", err))
		}
	}
	if slices.ContainsFunc(b.LimitedDeathBenefit.Values(), func(l *LimitedDeathBenefit) bool { return l != nil && l.AccidentalFullFace }) &&
		len(b.AccidentalDeathShare.Values()) == 0 { // blank: no death is accidental
		b.AccidentalDeathShare = Flat(AccidentalDeathShare{{ToAge: -1, Share: 0}}).Named("accidental_death_share")
	}
	if f.AccountValue != nil {
		if b.AccountValue, err = f.AccountValue.build(src, path); err != nil {
			b.AccountValue = nil
			fail("account_value", err)
		}
	}
	// The secondary guarantee's lapse keys are in the lapse block; the
	// universal life block (UL's, or IUL's) builds them with its guarantees.
	if l := f.Lapse; l.WhenGuaranteedZeroAV != nil || l.ScalarWhileGuaranteed != nil {
		switch {
		case f.UniversalLife != nil:
			f.UniversalLife.ZeroAVLapse, f.UniversalLife.LapseScalarWhileHeld = l.WhenGuaranteedZeroAV, l.ScalarWhileGuaranteed
		case f.IndexedUniversalLife != nil:
			f.IndexedUniversalLife.UL.ZeroAVLapse, f.IndexedUniversalLife.UL.LapseScalarWhileHeld = l.WhenGuaranteedZeroAV, l.ScalarWhileGuaranteed
		default:
			fail("lapse.when_guaranteed_zero_av_by_policy_year", errors.New("lapse.when_guaranteed_zero_av_by_policy_year and lapse.scalar_while_guaranteed apply to universal life secondary guarantees (a universal_life or indexed_universal_life block)"))
		}
	}
	if f.UniversalLife != nil {
		if b.UniversalLife, err = f.UniversalLife.build(src, path); err != nil {
			b.UniversalLife = nil
			fail("universal_life", err)
		}
	}
	if f.FixedIndexedAnnuity != nil {
		if b.FixedIndexedAnnuity, err = f.FixedIndexedAnnuity.build(src, path); err != nil {
			b.FixedIndexedAnnuity = nil
			fail(fiaKey, err)
		}
	}
	if f.ISWL != nil {
		if b.ISWL, err = f.ISWL.build(src, path); err != nil {
			b.ISWL = nil
			fail(iswlKey, err)
		}
	}
	if f.IndexedUniversalLife != nil {
		if b.IndexedUniversalLife, err = f.IndexedUniversalLife.build(src, path); err != nil {
			b.IndexedUniversalLife = nil
			fail(iulKey, err)
		}
	}
	if f.Premium != nil {
		if b.Premium, err = f.Premium.build(path); err != nil {
			b.Premium = nil
			fail("premium", err)
		}
	}
	if f.Dividends != nil {
		if b.Dividends, err = f.Dividends.build(src, path); err != nil {
			b.Dividends = nil
			fail("dividends", err)
		}
	}
	if f.Endowment != nil {
		if b.Endowment, err = f.Endowment.build(src); err != nil {
			b.Endowment = nil
			fail("endowment", err)
		}
	}
	if f.Riders != nil {
		if b.Riders, err = buildRiders(path, f.Riders); err != nil {
			b.Riders = nil
			fail("riders", err)
		}
	}
	if f.PolicyLoans != nil {
		if b.PolicyLoans, err = f.PolicyLoans.build(src, path); err != nil {
			b.PolicyLoans = nil
			fail(loansKey, err)
		}
		// The projection's file reaches a variable charged rate through
		// the basis' own block when it has one (validateLoans).
		if l := b.PolicyLoans; l != nil && src.fromProjection() && l.InterestRates != nil {
			l.InterestRates = nil
			if own, _ := b.InterestScenarios(); own == nil {
				l.InterestRates = opts.InterestRates
			}
		}
	}
	if f.Lapse.Dynamic != nil {
		f.Lapse.Dynamic.name = "lapse.dynamic"
		if b.DynamicLapse, err = mapVarying(*f.Lapse.Dynamic, dynamicLapseFile.build); err != nil {
			b.DynamicLapse = Varying[*DynamicLapse]{}
			fail("lapse.dynamic", fmt.Errorf("lapse.dynamic: %w", err))
		}
	}
	built = explainShortLists(built, ld.ShortLists, path)
	missing := slices.DeleteFunc(req.errs, func(err error) bool {
		var m *yamlx.MissingError
		return errors.As(err, &m) && decoded.Dropped(m.Key)
	})
	// The checks across blocks and the caller's (the line's product) both
	// read the built basis, and neither needs the other to pass. A key in
	// error, missing or in a block that failed reads as absent, so a check
	// naming one is that key's error, already reported.
	for _, err := range missing {
		var m *yamlx.MissingError
		if errors.As(err, &m) {
			failed = append(failed, m.Key)
		}
	}
	failed = append(failed, decoded.Keys...)
	// Operators over an absent base: applied to the defaults above, or an
	// error for a key with none.
	unused, defaulted := unusedOperators(&f)
	// A table still pending would load as the key left out: an error,
	// never silently ignored.
	unused = append(unused, PendingTables(&f)...)
	b.Operators = append(slices.Clone(ld.Operators), defaulted...)
	var check error
	if opts.Check != nil {
		check = opts.Check(b)
	}
	checks := slices.DeleteFunc(yamlx.Flatten(errors.Join(b.validate(), check)), func(err error) bool {
		return slices.ContainsFunc(failed, func(k string) bool { return mentionsKey(err.Error(), k) })
	})
	var basis, product []error
	for _, err := range checks {
		if check != nil && slices.Contains(yamlx.Flatten(check), err) {
			product = append(product, err)
		} else {
			basis = append(basis, err)
		}
	}
	if err := yamlx.Layered(path, yamlx.LayerErrors{Name: "keys", Errs: append(slices.Clone(decoded.Errs), unused...)}, yamlx.LayerErrors{Name: "required keys", Errs: missing},
		yamlx.LayerErrors{Name: "assumption blocks", Errs: built}, yamlx.LayerErrors{Name: "checks", Errs: basis}, yamlx.LayerErrors{Name: "product", Errs: product}); err != nil {
		return nil, err
	}
	b.Warnings = append(b.Warnings, src.warnings...)
	b.InputFiles = append(b.InputFiles, src.data...)
	b.Warnings = append(b.Warnings, b.loanCashValueWarnings()...)
	b.ScenariosFromProjection = src.fromProjection()
	return b, nil
}

// loanCashValueWarnings warns of a pct_of_face cash value table that falls
// to 0 after a non-zero year on a basis with policy loans: the balance is
// then above what can be borrowed, and the policies holding it overloan.
// One warning per table, at its first fall.
func (b *Basis) loanCashValueWarnings() []string {
	if b.PolicyLoans == nil {
		return nil
	}
	var out []string
	var walk func(cv *CashValueSpec)
	walk = func(cv *CashValueSpec) {
		if cv == nil {
			return
		}
		for _, of := range cv.Of {
			walk(of)
		}
		if cv.Kind != CVPctOfFace {
			return
		}
		for i := 1; i < len(cv.ByPolicyYear); i++ {
			if cv.ByPolicyYear[i] == 0 && cv.ByPolicyYear[i-1] != 0 {
				out = append(out, fmt.Sprintf("cash_values: a pct_of_face table falls to 0 at policy year %d after year %d: policy loans on it overloan (overloan_lapse lapses every policy with a loan that year); give the year the value after the survival benefit", i+1, i))
				return
			}
		}
	}
	for _, cv := range b.CashValues.Values() {
		walk(cv)
	}
	return out
}

func (b *Basis) validate() error {
	var errs []error
	errs = append(errs,
		yamlx.AboveMinusOne("discount_rate", b.DiscountRate))
	errs = append(errs, Check(&b.ExpenseInflation, "expenses.inflation", yamlx.AboveMinusOne)...)
	errs = append(errs, NonNegative(&b.MortalityScalar, "mortality.scalar")...)
	additive := func(v *Varying[float64], key, hint string) {
		errs = append(errs, v.Validate(func(a float64) error {
			if a <= -1 || a >= 1 || math.IsNaN(a) {
				return fmt.Errorf("%s = %v is outside (-1, 1) (%s)", key, a, hint)
			}
			return nil
		})...)
	}
	additive(&b.MortalityAdditive, "mortality.additive", "an annual q: 0.0005 = 0.5 per 1,000")
	additive(&b.LapseAdditive, "lapse_additive", "an annual rate: 0.01 = 1% a year")
	additive(&b.PaidUpLapseAdditive, "paid_up_lapse_additive", "an annual rate: 0.01 = 1% a year")
	errs = append(errs, NonNegative(&b.LapseScalar, "lapse_scalar")...)
	errs = append(errs, NonNegative(&b.PaidUpLapseScalar, "paid_up_lapse_scalar")...)
	errs = append(errs, NonNegative(&b.ExpensePerPolicyPA, "expenses.per_policy_annual")...)
	errs = append(errs, NonNegative(&b.AcqPerPolicy, "expenses.acquisition.per_policy")...)
	errs = append(errs, NonNegative(&b.AcqPer1000Face, "expenses.acquisition.per_1000_face")...)
	pctOfPremium := func(key string, x float64) error {
		return yamlx.Hint(yamlx.Within(key, x, 0, 2), "use a decimal: 0.9 = 90%")
	}
	errs = append(errs, Check(&b.ExpensePctPremium, "expenses.pct_of_premium", pctOfPremium)...)
	errs = append(errs, Check(&b.AcqPctFirstYear, "expenses.acquisition.pct_of_first_year_premium", pctOfPremium)...)
	errs = append(errs, Check(&b.CommissionUpfront, "commissions.upfront_pct_of_premium", pctOfPremium)...)
	errs = append(errs, InRange(&b.ExpensePctAV, "expenses.pct_of_av", 0, 1)...)
	errs = append(errs, InRange(&b.PremiumTax, "expenses.premium_tax", 0, 1)...)
	errs = append(errs, InRange(&b.CommissionUpfrontPctAV, "commissions.upfront_pct_of_av", 0, 1)...)
	for _, v := range []struct {
		key   string
		rates Varying[[]float64]
	}{
		{"commissions.trail_pct_of_premium_by_policy_year", b.CommissionTrail},
		{"lapse_skew_by_policy_year", b.LapseSkew},
		{"commissions.trail_pct_of_av_by_policy_year", b.CommissionTrailPctAV},
		{"lapse_by_policy_year", b.LapseByPolicyYear},
		{"paid_up_lapse_by_policy_year", b.PaidUpLapseByPolicyYear},
	} {
		errs = append(errs, Check(&v.rates, v.key, yamlx.Units)...)
	}
	errs = append(errs, b.ETIElection.Validate(CheckETIElection)...)
	errs = append(errs, NonNegative(&b.ETIMortalityScalar, "eti_mortality_scalar")...)
	for _, a := range b.MaturityAge.Values() {
		if a < 0 || a > 150 || a != math.Trunc(a) {
			errs = append(errs, fmt.Errorf("maturity_age = %v must be a whole age from 1 to 150 (or 0 for none)", a))
		}
	}
	if b.matures() && b.glwb() {
		// A GLWB pays for life once the account value is exhausted: how
		// it ends at a maturity age is not decided yet.
		errs = append(errs, errors.New("maturity_age with a glwb rider is not supported: the rider's lifetime withdrawals would end at maturity; remove maturity_age or the glwb block"))
	}
	errs = append(errs, b.validateDynamicLapse(), b.validatePremium(), b.validateLoans())
	// A secondary guarantee's loans key goes with a policy_loans block.
	if u := b.UniversalLife; u != nil {
		errs = append(errs, checkSGLoans("universal_life", u.SecondaryGuarantees, b.PolicyLoans != nil))
	}
	if u := b.IndexedUniversalLife; u != nil && u.UL != nil {
		errs = append(errs, checkSGLoans(iulKey, u.UL.SecondaryGuarantees, b.PolicyLoans != nil))
	}
	// Loans taken from the fixed strategies first need one.
	if u, l := b.IndexedUniversalLife, b.PolicyLoans; u != nil && u.Indexed != nil && l != nil && l.CollateralFrom == ChargeFixedFirst && !u.Indexed.HasFixed() {
		errs = append(errs, fmt.Errorf("%s.collateral_from fixed_first takes the loans' collateral from the fixed strategy first, and %s.strategies has no strategy with method fixed: add one, or use pro_rata", loansKey, iulKey))
	}
	return errors.Join(errs...)
}

// validateDynamicLapse checks the dynamic_lapse block: a market rate that
// reads a tenor needs the account value block's (account_value or
// universal_life) interest_scenarios with that tenor. Only an account value
// contract takes dynamic lapse (projection's product table).
// validateLoans checks the scenario file a variable loan rate reads: the
// basis' own (the block with the fixed account, or dividends), else
// policy_loans.interest_scenarios, never both.
func (b *Basis) validateLoans() error {
	l := b.PolicyLoans
	if l == nil {
		return nil
	}
	saved := l.InterestRates
	l.InterestRates = nil
	own, _ := b.InterestScenarios()
	l.InterestRates = saved
	switch {
	case own != nil && saved != nil:
		return fmt.Errorf("%s.interest_scenarios: the line already reads %s; leave it out (a variable charged_rate reads that file)", loansKey, own.LayoutFile)
	case !l.ReadsScenario():
	case own == nil && saved == nil:
		return fmt.Errorf("%s.charged_rate reads tenor %s, so give %s (or the deprecated %s.interest_scenarios)", loansKey, l.scenarioTenor(), projectionInterestKey, loansKey)
	case own != nil:
		for _, r := range l.ChargedRate.Values() {
			if !r.ReadsScenario() {
				continue
			}
			if _, err := scenarios.TenorIndex(own.Tenors, r.Tenor); err != nil {
				return fmt.Errorf("%s.charged_rate: tenor %s is not in %s", loansKey, r.Tenor, own.LayoutFile)
			}
		}
	}
	return nil
}

func (b *Basis) validateDynamicLapse() error {
	const key = "lapse.dynamic"
	var errs []error
	rates, avKey, ok := b.fixedAccountScenarios()
	if fia := b.FixedIndexedAnnuity; fia != nil && len(b.DynamicLapse.Values()) > 0 && !fia.HasFixed() {
		errs = append(errs, fmt.Errorf("%s compares the policy's fixed strategy's declared rate with the market rate, and %s has no strategy with method fixed: add one (a policy holds it with a value of 0 or more), or remove %s", key, fiaKey, key))
	}
	if iul := b.IndexedUniversalLife; iul != nil && len(b.DynamicLapse.Values()) > 0 && !iul.HasFixed() {
		errs = append(errs, fmt.Errorf("%s compares the policy's fixed strategy's declared rate with the market rate, and %s has no strategy with method fixed: add one (a policy holds it with a value of 0 or more), or remove %s", key, iulKey, key))
	}
	errs = append(errs, b.DynamicLapse.Validate(func(d *DynamicLapse) error { // also each record's (Validate)
		var errs []error
		if err := d.Validate(); err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", key, err))
		}
		switch {
		case !ok || d.Market.Tenor == "":
		case rates == nil:
			errs = append(errs, fmt.Errorf("%s.market_rate reads a tenor, so give %s (or the deprecated %s.interest_scenarios)", key, projectionInterestKey, avKey))
		default:
			if _, err := scenarios.TenorIndex(rates.Tenors, d.Market.Tenor); err != nil {
				errs = append(errs, fmt.Errorf("%s.market_rate: tenor %s is not in %s", key, d.Market.Tenor, rates.LayoutFile))
			}
		}
		return errors.Join(errs...)
	})...)
	return errors.Join(errs...)
}

// fixedAccountScenarios is the interest rate scenario file (nil when none)
// and the key of the block with the fixed account: universal_life, or else
// account_value, or else fixed_indexed_annuity, or else
// indexed_universal_life. ok is false when the basis has none of them.
func (b *Basis) fixedAccountScenarios() (rates *scenarios.InterestRates, key string, ok bool) {
	switch {
	case b.UniversalLife != nil:
		return b.UniversalLife.InterestRates, "universal_life", true
	case b.AccountValue != nil:
		return b.AccountValue.InterestRates, "account_value", true
	case b.FixedIndexedAnnuity != nil:
		return b.FixedIndexedAnnuity.InterestRates, fiaKey, true
	case b.ISWL != nil:
		return b.ISWL.InterestRates, iswlKey, true
	case b.IndexedUniversalLife != nil:
		return b.IndexedUniversalLife.UL.InterestRates, iulKey, true
	}
	return nil, "", false
}

// InterestScenarios is the interest rate scenario file of the basis' fixed
// account block (interest_sensitive_whole_life, universal_life, or else
// account_value, or else fixed_indexed_annuity, or else
// indexed_universal_life), or else of its dividends block, and the block's
// scenario number; nil and 0 when the basis names no file.
func (b *Basis) InterestScenarios() (*scenarios.InterestRates, int) {
	switch {
	case b.ISWL != nil && b.ISWL.InterestRates != nil:
		return b.ISWL.InterestRates, b.ISWL.Scenario
	case b.UniversalLife != nil && b.UniversalLife.InterestRates != nil:
		return b.UniversalLife.InterestRates, b.UniversalLife.Scenario
	case b.UniversalLife == nil && b.AccountValue != nil && b.AccountValue.InterestRates != nil:
		return b.AccountValue.InterestRates, b.AccountValue.Scenario
	case b.UniversalLife == nil && b.AccountValue == nil && b.FixedIndexedAnnuity != nil && b.FixedIndexedAnnuity.InterestRates != nil:
		return b.FixedIndexedAnnuity.InterestRates, b.FixedIndexedAnnuity.Scenario
	case b.IndexedUniversalLife != nil && b.IndexedUniversalLife.UL.InterestRates != nil:
		return b.IndexedUniversalLife.UL.InterestRates, b.IndexedUniversalLife.UL.Scenario
	case b.UniversalLife == nil && b.AccountValue == nil && b.Dividends != nil && b.Dividends.InterestRates != nil:
		return b.Dividends.InterestRates, b.Dividends.Scenario
	case b.PolicyLoans != nil && b.PolicyLoans.InterestRates != nil:
		return b.PolicyLoans.InterestRates, b.PolicyLoans.Scenario
	}
	return nil, 0
}

// CreditingRules lists every crediting rule of the basis' fixed account
// block (universal_life, or else account_value, or else an ISWL's
// accumulation_rate); none without one.
func (b *Basis) CreditingRules() []AVCrediting {
	switch {
	case b.ISWL != nil:
		return b.ISWL.AccumulationRate.Values()
	case b.UniversalLife != nil:
		return b.UniversalLife.Crediting.Values()
	case b.AccountValue != nil:
		return b.AccountValue.Crediting.Values()
	}
	return nil
}

// ReadsScenario reports whether the dividends read a rate from the
// interest rate scenario: the accumulation rate, or the interest
// adjustment's dividend rate.
func (d *Dividends) ReadsScenario() bool {
	return flooredReadsScenario(d.AccumulationRate) || d.InterestAdjustment != nil && flooredReadsScenario(d.InterestAdjustment.DividendRate)
}

// ReadsScenario reports whether the basis reads the interest rate scenario:
// a crediting rate (a UL secondary guarantee's shadow account included), an
// MVA market rate, a dynamic lapse market rate, a dividend accumulation
// rate or an interest-adjusted dividend's rate with a tenor.
func (b *Basis) ReadsScenario() bool {
	if d := b.Dividends; d != nil && d.InterestRates != nil && d.ReadsScenario() {
		return true
	}
	if l := b.PolicyLoans; l != nil && l.ReadsScenario() {
		if rates, _ := b.InterestScenarios(); rates != nil {
			return true
		}
	}
	if rates, _, _ := b.fixedAccountScenarios(); rates == nil {
		return false
	}
	var crediting []AVCrediting
	var mva []*AVMarketValueAdjustment
	switch {
	case b.UniversalLife != nil:
		crediting = b.UniversalLife.Crediting.Values()
		for _, g := range b.UniversalLife.SecondaryGuarantees {
			for _, r := range g.CreditedRate.Values() {
				if r.Source != nil && r.Source.ReadsScenario() {
					return true
				}
			}
		}
	case b.AccountValue != nil:
		crediting, mva = b.AccountValue.Crediting.Values(), b.AccountValue.MVA.Values()
	case b.ISWL != nil:
		crediting, mva = b.ISWL.AccumulationRate.Values(), b.ISWL.MVA.Values()
	case b.FixedIndexedAnnuity != nil:
		if b.FixedIndexedAnnuity.readsInterestScenario() {
			return true
		}
		mva = b.FixedIndexedAnnuity.MVA.Values()
	case b.IndexedUniversalLife != nil:
		if b.IndexedUniversalLife.readsInterestScenario() {
			return true
		}
	}
	for _, c := range crediting {
		if c.Stub.Tenor != "" || c.Issue.Tenor != "" || c.Renewal.Tenor != "" {
			return true
		}
	}
	for _, m := range mva {
		if m != nil && m.Market.Tenor != "" {
			return true
		}
	}
	for _, d := range b.DynamicLapse.Values() {
		if d.Market.Tenor != "" {
			return true
		}
	}
	return false
}

// CommissionRate returns the commission as a share of premium in a 1-based
// policy year: upfront in year 1, the trail rate after.
func (pb PolicyBasis) CommissionRate(policyYear int) float64 {
	if policyYear <= 1 {
		return pb.CommissionUpfront
	}
	// The trail starts at policy year 2 (VecStart 2): element 0 is year 2.
	return pb.CommissionTrail.At(policyYear - 1)
}

// CommissionRateAV returns the commission as an annual share of the account
// value in a 1-based policy year: upfront in year 1, the trail rate after.
func (pb PolicyBasis) CommissionRateAV(policyYear int) float64 {
	if policyYear <= 1 {
		return pb.CommissionUpfrontPctAV
	}
	// The trail starts at policy year 2 (VecStart 2): element 0 is year 2.
	return pb.CommissionTrailPctAV.At(policyYear - 1)
}

// Monthly converts an annual decrement probability to a monthly one,
// assuming a constant force of decrement over the year.
func Monthly(annual float64) float64 {
	return 1 - math.Pow(1-annual, 1.0/12)
}

func clamp(i, n int) int {
	if i < 0 {
		return 0
	}
	if i >= n {
		return n - 1
	}
	return i
}

// FileShapes are zero values of the file structs a liability assumptions
// file's lists and blocks decode into, by key, for the GUI's document
// schema (which reads their yaml tags): an FIA or IUL strategy, a
// secondary guarantee, a rider, a GLWB block and an endowment's survival
// benefit.
func FileShapes() map[string]any {
	return map[string]any{"strategies": strategyFile{}, "secondary_guarantees": sgFile{}, "riders": riderFile{},
		"glwb": glwbFile{}, "survival_benefits": survivalBenefitFile{}}
}

// FileShape is the declaration shared by the blank audit and the loader.
func FileShape() any { return liabilityFile{} }

// explainShortLists replaces the errors on strategies a default premium
// allocation names that a file over the base left out of its strategies
// list (lists replace whole under extends) with one error saying so.
func explainShortLists(built []error, lists []yamlx.ShortList, path string) []error {
	if len(lists) == 0 {
		return built
	}
	var errs []error
	for _, err := range built {
		errs = append(errs, yamlx.Flatten(err)...)
	}
	for _, l := range lists {
		block, ok := strings.CutSuffix(l.Key, ".strategies")
		if !ok {
			continue
		}
		var used []string
		errs = slices.DeleteFunc(errs, func(err error) bool {
			for _, n := range l.Left {
				if err != nil && err.Error() == fmt.Sprintf("%s.default_premium_allocation: %s is not in strategies", block, n) {
					used = append(used, n)
					return true
				}
			}
			return false
		})
		if len(used) == 0 {
			continue
		}
		file := l.File
		if r, err := filepath.Rel(filepath.Dir(path), l.File); err == nil {
			file = filepath.ToSlash(r)
		}
		errs = append(errs, fmt.Errorf("%s: the strategies list in %s replaces the base list (lists replace under extends); it leaves out %s, which %s.default_premium_allocation uses: list every strategy, or leave %s out to keep the base's",
			l.Key, file, andList(used), block, l.Key))
	}
	return errs
}

// andList writes names as "A", "A and B" or "A, B and C".
func andList(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// mentionsKey reports whether a message names a dotted key, or a key
// under it: the key as a whole word (premium, not
// upfront_pct_of_premium).
func mentionsKey(msg, key string) bool {
	word := func(c byte) bool {
		return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
	}
	for i := 0; ; {
		j := strings.Index(msg[i:], key)
		if j < 0 {
			return false
		}
		j += i
		end := j + len(key)
		if (j == 0 || !word(msg[j-1]) && msg[j-1] != '.') && (end == len(msg) || !word(msg[end])) {
			return true
		}
		i = j + 1
	}
}

// NumericKey is a key of a liability file that holds a number or a list of
// numbers: what an operator ({times: x}, {plus: x}) applies to.
type NumericKey struct {
	Key  string // dotted; a part ending in [] is a list of blocks
	List bool   // a list of numbers (a vector by policy year), element by element
}

// NumericKeys are the number keys of a liability file, from its shape
// (liabilityFile, whose lists' and blocks' shapes FileShapes gives): plain
// numbers, varies-by numbers and lists of numbers, in the file's field order.
func NumericKeys() []NumericKey {
	return NumericKeysOf(reflect.TypeFor[liabilityFile](),
		[]reflect.Type{reflect.TypeFor[float64](), reflect.TypeFor[Varying[float64]]()},
		[]reflect.Type{reflect.TypeFor[[]float64](), reflect.TypeFor[Varying[[]float64]]()})
}

// NumericKeysOf are the number keys of a file whose shape is root: the
// fields whose type is one of numbers (a number, or rules of one) or lists
// (a list of numbers, or rules of one), through blocks and lists of
// blocks, in the file's field order. NumericKeys is a liability file's;
// the asset loaders give theirs (assets.NumericKeys).
func NumericKeysOf(root reflect.Type, numbers, lists []reflect.Type) []NumericKey {
	var out []NumericKey
	var walk func(t reflect.Type, prefix string, depth int)
	walk = func(t reflect.Type, prefix string, depth int) {
		for t.Kind() == reflect.Pointer {
			t = t.Elem()
		}
		if t.Kind() != reflect.Struct || depth > 6 {
			return
		}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			name, _, _ := strings.Cut(f.Tag.Get("yaml"), ",")
			if name == "" || name == "-" || !f.IsExported() {
				continue
			}
			key := name
			if prefix != "" {
				key = prefix + "." + name
			}
			ft := f.Type
			for ft.Kind() == reflect.Pointer {
				ft = ft.Elem()
			}
			switch {
			case slices.Contains(numbers, ft):
				out = append(out, NumericKey{Key: key})
			case slices.Contains(lists, ft):
				out = append(out, NumericKey{Key: key, List: true})
			case ft.Kind() == reflect.Struct && !strings.HasPrefix(ft.Name(), "Varying["):
				walk(ft, key, depth+1)
			case ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Struct:
				walk(ft.Elem(), key+"[]", depth+1)
			}
		}
	}
	walk(root, "", 0)
	return out
}

// expensesFile is the expenses block; every key left out is none (0).
type expensesFile struct {
	PerPolicyAnnual *Varying[float64] `yaml:"per_policy_annual" blank:"0" blankclass:"feature"`
	PctOfPremium    *Varying[float64] `yaml:"pct_of_premium" blank:"0" blankclass:"feature"`
	PctOfAV         *Varying[float64] `yaml:"pct_of_av" blank:"0" blankclass:"additive"`  // optional; default 0
	PremiumTax      *Varying[float64] `yaml:"premium_tax" blank:"0" blankclass:"feature"` // optional; default 0
	Inflation       *Varying[float64] `yaml:"inflation" blank:"0" blankclass:"additive"`  // optional; blank: 0
	Acquisition     *acquisitionFile  `yaml:"acquisition"`
}

// acquisitionFile is expenses.acquisition; every key left out is none (0).
type acquisitionFile struct {
	PerPolicy    *Varying[float64] `yaml:"per_policy" blank:"0" blankclass:"feature"`
	Per1000Face  *Varying[float64] `yaml:"per_1000_face" blank:"0" blankclass:"feature"`
	PctFirstYear *Varying[float64] `yaml:"pct_of_first_year_premium" blank:"0" blankclass:"feature"`
}

// commissionsFile is the commissions block; every key left out is none.
type commissionsFile struct {
	Upfront *Varying[float64]   `yaml:"upfront_pct_of_premium" blank:"0" blankclass:"feature"`
	Trail   *Varying[[]float64] `yaml:"trail_pct_of_premium_by_policy_year" blank:"0" blankclass:"feature"`
	// Optional; default none.
	UpfrontAV *Varying[float64]   `yaml:"upfront_pct_of_av" blank:"0" blankclass:"additive"`
	TrailAV   *Varying[[]float64] `yaml:"trail_pct_of_av_by_policy_year" blank:"0" blankclass:"additive"`
	// Optional; default none (chargebacks.go).
	Chargebacks *chargebacksFile `yaml:"chargebacks"`
}

// blankBlocks gives each product block of keys (a line's
// LoadOptions.Blocks) the file leaves out as an empty block: every key of
// it blank, loaded at its blank meaning.
func (f *liabilityFile) blankBlocks(keys []string) {
	for _, k := range keys {
		switch k {
		case "account_value":
			if f.AccountValue == nil {
				f.AccountValue = &accountValueFile{}
			}
		case "universal_life":
			if f.UniversalLife == nil {
				f.UniversalLife = &universalLifeFile{}
			}
		case fiaKey:
			if f.FixedIndexedAnnuity == nil {
				f.FixedIndexedAnnuity = &fiaFile{}
			}
		case "indexed_universal_life":
			if f.IndexedUniversalLife == nil {
				f.IndexedUniversalLife = &iulFile{}
			}
		case "endowment":
			if f.Endowment == nil {
				f.Endowment = &endowmentFile{}
			}
		case iswlKey:
			if f.ISWL == nil {
				f.ISWL = &iswlFile{}
			}
		}
	}
}

// standardFileKeys are the .file keys of the keys among keys that name a
// standard table (StandardInputOf): where its {file, between} form gives
// the file.
func tableFileKeys(keys []string) []string {
	var out []string
	for _, k := range keys {
		key, _, _ := strings.Cut(k, ":")
		if TablePickHasFile(key) {
			out = append(out, key+".file")
		}
	}
	return out
}

// TablePickHasFile reports whether a path key accepts a table pick mapping.
func TablePickHasFile(key string) bool {
	if _, ok := StandardInputOf(strings.ReplaceAll(key, "[]", "[0]")); ok {
		return true
	}
	return key == "mortality.table" || key == "mortality.toward.table" ||
		strings.HasSuffix(key, ".coi.table") || strings.HasSuffix(key, ".coi.guaranteed_table") ||
		strings.HasSuffix(key, ".annuitization_purchase.mortality") || strings.HasSuffix(key, ".maturity_income.mortality") ||
		strings.HasPrefix(key, "riders[].") && strings.HasSuffix(key, ".table")
}
