package assumptions

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"

	"github.com/actuarigo/actuarigo/scenarios"
)

// IndexedUniversalLife holds the contract terms of an indexed universal life
// (IUL) policy: universal life whose account value is spread over index
// strategies. Only product iul takes it. It joins the two blocks it is made
// of, reusing their types and loaders rather than copying them: the UL half
// is every key of universal_life but crediting, with the same meaning; the
// FIA half is fixed_indexed_annuity's strategies and scenario files. In YAML:
//
//	indexed_universal_life:
//	  # --- UL half: every key of universal_life except crediting ---
//	  coi: {table: ../tables/coi.csv, scalar: 1.0}
//	  nar_discount_rate: 0.0
//	  charges: {premium_load_by_policy_year: [0.06], policy_fee_monthly: 10,
//	            per_1000_face_monthly_by_policy_year: [0.08], pct_of_av_annual: 0.0}
//	  surrender_charge_per_1000: {table: ../tables/ul_sc.csv}
//	  partial_withdrawal_by_policy_year: []
//	  premium_persistency_by_policy_year: [1.0]
//	  premium_stop_age: 100
//	  corridor: gpt
//	  maturity_age: 121
//	  commissions_on_premium: {up_to_target_by_policy_year: [0.90, 0.05], excess_by_policy_year: [0.03]}
//	  secondary_guarantees: [...]                   # optional; universal_life's list
//	  # --- FIA half ---
//	  index_scenarios: index_scenarios.yaml         # optional
//	  interest_scenarios: interest_scenarios.yaml   # optional (fixed strategy rate source, dynamic lapse)
//	  scenario: 1                                   # one number for both files
//	  strategies: [...]                             # fixed_indexed_annuity's strategy list, same schema
//	  # --- IUL's own ---
//	  default_premium_allocation: {FIXED: 0.25, SP500_CAP: 0.75}   # optional
//	  charge_source: pro_rata                       # pro_rata (default) | fixed_first
//
// The keys of either block that IUL does not take (universal_life's
// crediting, timing and secondary_guarantee; fixed_indexed_annuity's
// premium_type, surrender_charge_by_policy_year, market_value_adjustment,
// free_withdrawal, minimum_cash_value, annuitization_rate, policy_fee and
// rider_fee_pct_of_av) are unknown keys. minimum_cumulative_credit (an
// alternate minimum credit over several years) is a hook, and policy loans
// are the top-level policy_loans block: a block that sets either key is an
// error saying so.
type IndexedUniversalLife struct {
	// UL is the UL half, loaded by the universal_life loader. Its Crediting
	// is empty: every account is a strategy.
	UL *UniversalLife
	// Indexed is the FIA half: the strategies, the index scenario file and,
	// shared with UL, the interest rate scenario file and the scenario
	// number. Its other contract terms are unused and left empty.
	Indexed *FixedIndexedAnnuity
	// DefaultPremiumAllocation is the premium allocation of a record that
	// holds no strategies yet, or lists strategies whose values are all 0
	// and gives no allocation (as an FIA's), in basis strategy order; empty
	// means none (a record with no strategies is then an error, one with
	// zero values takes equal shares).
	DefaultPremiumAllocation []StrategyShare
	// AllocationPerPolicy is its shares when one is given per policy
	// (UI03; FixedIndexedAnnuity's); nil when every share is one number.
	AllocationPerPolicy []ShareRule
	// ChargeSource is which strategies the monthly deductions and partial
	// withdrawals come from.
	ChargeSource ChargeSource
}

// StrategyShare is one strategy's share of each premium.
type StrategyShare struct {
	Name  string
	Share float64
}

// ChargeSource is where an IUL's monthly deductions (COI, fees, charge per
// 1,000, the M&E charge) and partial withdrawals are taken from.
type ChargeSource string

const (
	// ChargeProRata takes them from every strategy in proportion to its
	// value (the account value module's rule).
	ChargeProRata ChargeSource = "pro_rata"
	// ChargeFixedFirst takes the deductions and partial withdrawals from
	// the fixed strategies until they are exhausted, then from every
	// strategy in proportion to its value.
	ChargeFixedFirst ChargeSource = "fixed_first"
)

// PolicyIUL is the IUL basis resolved for one policy: the UL half's and the
// FIA half's, and the IUL's own keys (on IndexedUniversalLife).
type PolicyIUL struct {
	*IndexedUniversalLife
	PolicyUL  *PolicyUniversalLife
	PolicyFIA *PolicyFIA
	// DefaultPremiumAllocation is the policy's (it shadows the basis').
	DefaultPremiumAllocation []StrategyShare
}

// For resolves the varying terms for a policy.
func (u *IndexedUniversalLife) For(p Policy) (*PolicyIUL, error) {
	ul, err1 := u.UL.For(p)
	fia, err2 := u.Indexed.For(p)
	alloc, err3 := allocationFor(iulKey, u.DefaultPremiumAllocation, u.AllocationPerPolicy, p)
	if err := errors.Join(err1, err2, err3); err != nil {
		return nil, err
	}
	return &PolicyIUL{IndexedUniversalLife: u, PolicyUL: ul, PolicyFIA: fia, DefaultPremiumAllocation: alloc}, nil
}

// HasFixed reports whether the basis has a fixed strategy.
func (u *IndexedUniversalLife) HasFixed() bool { return u.Indexed.HasFixed() }

const iulKey = "indexed_universal_life"

// iulNotYetSupported lists indexed_universal_life keys for features that
// are hooks only, with the error a file that sets one gets.
var iulNotYetSupported = map[string]string{
	"policy_loans":              "policy loans are the policy_loans block at the top level of the file (standard or participating loans), not an indexed_universal_life key",
	"minimum_cumulative_credit": "an alternate minimum credit over several years (a cumulative minimum guarantee) is not yet supported for product iul",
}

// iulFile is the block as the file gives it: universal_life's keys (its
// file struct, inline, so a key added to universal_life reaches IUL too),
// the strategies and index scenarios of fixed_indexed_annuity, and the IUL's
// own keys. universal_life's crediting and its deprecated timing and
// secondary_guarantee are rejected (iulRejected) before decoding.
type iulFile struct {
	UL ulFileKeys `yaml:",inline"`

	IndexScenarios *string        `yaml:"index_scenarios"` // optional
	Strategies     []strategyFile `yaml:"strategies"`

	DefaultPremiumAllocation map[string]Varying[float64] `yaml:"default_premium_allocation" blank:"strategy values shares, then equal shares" blankclass:"split"` // optional; default none
	ChargeSource             *string                     `yaml:"charge_source"`                                                                                   // optional; default pro_rata
	Hedge                    *hedgeFile                  `yaml:"hedge"`                                                                                           // optional; default none (hedge.go)
}

// ulFileKeys is universalLifeFile without its methods, so it decodes inline
// in iulFile rather than taking over the whole block.
type ulFileKeys universalLifeFile

// iulRejected are universal_life's keys an IUL does not take: an IUL has no
// fixed account of its own, and takes no deprecated key.
var iulRejected = map[string]string{
	"crediting":           "an IUL credits each account by its strategy; give strategies, not crediting",
	"timing":              "every flow is at the run's cash_flow_timing (projection.yaml)",
	"secondary_guarantee": "give secondary_guarantees (a list)",
}

// iulFileKeys is iulFile, so UnmarshalYAML can decode into it strictly.
type iulFileKeys iulFile

// UnmarshalYAML rejects the keys of features that are hooks only and the
// universal_life keys an IUL does not take, with a clear error, then decodes
// the block strictly.
func (f *iulFile) UnmarshalYAML(unmarshal func(any) error) error {
	var keys map[string]any
	if err := unmarshal(&keys); err == nil {
		var errs []error
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			if msg, ok := iulNotYetSupported[k]; ok {
				errs = append(errs, fmt.Errorf("%s.%s: %s", iulKey, k, msg))
			}
			if msg, ok := iulRejected[k]; ok {
				errs = append(errs, fmt.Errorf("%s.%s is not a key of product iul: %s", iulKey, k, msg))
			}
		}
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	return unmarshal((*iulFileKeys)(f))
}

// ulBlockKey matches the block key the universal_life and
// fixed_indexed_annuity loaders write in their errors and rule names, so an
// IUL's say indexed_universal_life.
var ulBlockKey = regexp.MustCompile(`\b(universal_life|fixed_indexed_annuity)\b`)

// rekey rewrites an error of the UL or FIA loader to name the IUL block.
func rekey(err error) error {
	if err == nil {
		return nil
	}
	return errors.New(ulBlockKey.ReplaceAllString(err.Error(), iulKey))
}

// renamer is a Varying of any value type (rename).
type renamer interface{ rename(func(string) string) }

// rekeyAll names every rule list in the struct x points to after the IUL
// block in its errors: its fields, nested structs, lists of structs and
// pointers to this package's structs, walked by type, so a Varying added to
// either half is covered without being listed.
func rekeyAll(x any) {
	f := func(s string) string { return ulBlockKey.ReplaceAllString(s, iulKey) }
	pkg := reflect.TypeFor[IndexedUniversalLife]().PkgPath()
	seen := map[uintptr]bool{}
	var walk func(v reflect.Value)
	walk = func(v reflect.Value) {
		if v.CanAddr() && v.Addr().CanInterface() {
			if r, ok := v.Addr().Interface().(renamer); ok {
				r.rename(f)
				return
			}
		}
		switch v.Kind() {
		case reflect.Pointer:
			if v.IsNil() || v.Elem().Kind() != reflect.Struct || v.Elem().Type().PkgPath() != pkg || seen[v.Pointer()] {
				return
			}
			seen[v.Pointer()] = true
			walk(v.Elem())
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					walk(v.Field(i))
				}
			}
		case reflect.Slice:
			for i := range v.Len() {
				walk(v.Index(i))
			}
		}
	}
	walk(reflect.ValueOf(x))
}

// ulHalf is the UL half as a universal_life block, with a placeholder
// crediting the IUL drops (a strategy credits each account).
func (f *iulFile) ulHalf() *universalLifeFile {
	months, zero := 12, 0.0
	none := &creditingSourceFile{Source: rateSourceFile{Rate: &zero}}
	crediting := Flat(creditingFile{GuaranteeMonths: &months, Stub: none, Issue: none, Renewal: none, Floor: &zero})
	u := universalLifeFile(f.UL)
	u.Crediting = &crediting
	return &u
}

// fiaHalf is the FIA half as a fixed_indexed_annuity block: the strategies
// and the scenario files, with placeholder contract terms the IUL does not
// use (UL's are its own).
func (f *iulFile) fiaHalf() *fiaFile {
	flexible, none := string(FlexiblePremium), Flat([]float64{})
	return &fiaFile{PremiumType: &flexible, InterestScenarios: f.UL.InterestScenarios, IndexScenarios: f.IndexScenarios, Scenario: f.UL.Scenario,
		Strategies: f.Strategies, Contract: &fiaContractFile{Terms: contractFile{SurrenderCharge: &none}}, Hedge: f.Hedge}
}

// build checks the block; table and scenario file paths are relative to the
// YAML file at base.
func (f *iulFile) build(src *scenarioSource, base string) (*IndexedUniversalLife, error) {
	const key = iulKey
	if src == nil {
		src = &scenarioSource{}
	}
	// The halves' warnings name universal_life and fixed_indexed_annuity:
	// rewrite them to name the IUL block, once each.
	warned := len(src.warnings)
	defer func() {
		ws := src.warnings[warned:]
		src.warnings = src.warnings[:warned]
		for _, w := range ws {
			src.warn("%s", ulBlockKey.ReplaceAllString(w, iulKey))
		}
	}()
	ul, err := f.ulHalf().build(src, base)
	if err != nil {
		return nil, rekey(err)
	}
	ul.Crediting = Varying[AVCrediting]{}
	rekeyAll(ul)

	// The FIA half: fixed_indexed_annuity's loader, on the same scenario
	// files (the UL half's interest rate scenarios, shared).
	ia, err := f.fiaHalf().build(src, base)
	if err != nil {
		return nil, rekey(err)
	}
	rekeyAll(ia)
	ia.InterestRates = ul.InterestRates
	b := &block{key: key}
	u := &IndexedUniversalLife{UL: ul, Indexed: ia, ChargeSource: choice(b, f.ChargeSource, "charge_source", ChargeProRata, ChargeProRata, ChargeFixedFirst)}
	var aerrs []error
	u.DefaultPremiumAllocation, u.AllocationPerPolicy, aerrs = buildAllocation(key, f.DefaultPremiumAllocation, ia.Strategies, base)
	b.add(aerrs...)
	return u, errors.Join(append(b.errs, u.validate())...)
}

func (u *IndexedUniversalLife) validate() error {
	const key = iulKey
	ia := u.Indexed
	var errs []error
	if u.AllocationPerPolicy == nil { // per policy: checked for each (allocationFor)
		errs = checkAllocation(key, u.DefaultPremiumAllocation)
	}
	if u.ChargeSource == ChargeFixedFirst && !ia.HasFixed() {
		errs = append(errs, fmt.Errorf("%s.charge_source fixed_first takes the deductions from the fixed strategy first, and strategies has no strategy with method fixed: add one, or use pro_rata", key))
	}
	return errors.Join(errs...)
}

// readsInterestScenario reports whether a fixed strategy's declared rate or
// a shadow account's credited rate reads the interest rate scenario.
func (u *IndexedUniversalLife) readsInterestScenario() bool {
	for _, g := range u.UL.SecondaryGuarantees {
		for _, r := range g.CreditedRate.Values() {
			if r.Source != nil && r.Source.ReadsScenario() {
				return true
			}
		}
	}
	return u.Indexed.readsInterestScenario()
}

// iulIndexScenarios is IndexScenarios for an IUL's strategies: the index
// scenario file they read and the block's scenario number; nil and 0 when
// none reads one (or the basis has no indexed_universal_life block).
func (b *Basis) iulIndexScenarios() (*scenarios.IndexLevels, int) {
	if u := b.IndexedUniversalLife; u != nil && u.Indexed.IndexLevels != nil && u.Indexed.ReadsIndexScenarios() {
		return u.Indexed.IndexLevels, u.Indexed.Scenario
	}
	return nil, 0
}
