// Package reinsurance loads a line's reinsurance treaties: coinsurance,
// modified coinsurance (modco) and yearly renewable term (YRT). A line names
// one treaty file in projection.yaml (reinsurance:), or a list of them whose
// treaties it joins (Join); the projection applies the treaties to each
// model point's gross cash flows as an overlay (projection/reinsurance.go)
// and never changes them.
//
//	# Reinsurance treaties for the preneed line. Shares and rates are the user's inputs.
//	deal: Closed block 2026        # optional: the file is a deal, its name (a label)
//	intercompany:                  # optional, a deal's: the deal is ceded between two entities of the model
//	  assumed_by: [deal7_assumed_wl]   # the lines, in another entity, that model the assumed business
//	treaties:
//	  - name: coins_wl_50          # [A-Za-z0-9_-]+, unique; an output column prefix
//	    form: coinsurance          # coinsurance | modco | yrt
//	    reinsurer: Reinsurer A      # optional; a label, up to 100 characters
//	    quota_share:               # vary; with excess_of_retention or layer_limit, a share of that layer
//	      - {plan: WL, value: 0.50}
//	      - {value: 0.00}
//	    allowance_pct_of_premium_by_policy_year: [1.00, 0.10]   # vary; the last repeats
//	    recapture_after_policy_year: 20                          # optional; or recapture_date: 2030-12-31
//	    recapture_fee: 0.00        # optional, per policy; or recapture_fee_pct_of_ceded_reserve; not used without a recapture
//	    effective: valuation_date  # optional: valuation_date or a date; absent, always in force
//	    initial_ceding_commission_pct_of_ceded_reserve: 0.05     # optional, with effective; or an amount per policy
//	    applies_to: all            # optional: all (default), inforce_only or new_business_only
//	  - name: modco_spda
//	    form: modco
//	    quota_share: 0.80
//	    allowance_pct_of_premium_by_policy_year: [0.02]
//	    modco_rate: 0.045          # or {tenor: 10y, scalar: 1.0, spread: 0.0025}
//	  - name: yrt_excess
//	    form: yrt
//	    excess_of_retention: 100000   # the layer's lower edge; optional
//	    layer_limit: 5000000       # optional: the layer's upper edge, nothing ceded above it
//	    quota_share: 0.50          # optional with an edge: the share of the layer (default 1)
//	    retention_basis: constant  # optional: proportional (share of face) or constant (of the NAR); default below
//	    nar_basis: death_benefit_less_cash_value   # optional; default death_benefit; or less the account value or the reserve
//	    applies_to_retained: false # optional: true cedes a share of the NAR the coinsurance and modco leave
//	    rates:                     # vary
//	      table: ../tables/yrt_rates_example.csv   # select & ultimate, or age,male,female; same layout as mortality
//	      scalar: 1.00
//	    per_policy_annual: 0.00    # optional
//
// Actuarigo ships treaty mechanics only: shares, allowances and rates are
// the user's inputs. Experience refunds, reinsurer default (a counterparty
// haircut), treaty-level expense charges and treaties limited to policies
// issued from a date (new_business_only) are hooks: their keys are read,
// and rejected as not yet supported. applies_to scopes a treaty to the
// in-force or to new business. With a dated effective, both are judged by
// the policy's issue date against that date: in force is issued before
// it, new business on it or later, for a record of the in-force file and
// a new issue alike (CoversIssued). With no date or effective:
// valuation_date, they are judged at the valuation date: the in-force
// file's records, or the sales plan's new issues.
//
// Settlements. On a coinsurance recapture the reinsurer pays the cedant the
// ceded reserve at the end of the last ceded month (the recapture payment),
// less any recapture fee; modco and YRT recaptures move no reserve, and a
// fee on them is paid by the cedant. A treaty with effective takes effect at
// that date: before it the line is projected gross; at it the cedant pays
// the coinsurance ceded reserve (the initial premium; nothing under modco)
// and receives the initial ceding commission. Fees and commissions given as
// amounts are per policy in force at the date.
package reinsurance

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Form is a treaty's form.
type Form string

const (
	Coinsurance Form = "coinsurance"
	Modco       Form = "modco" // modified coinsurance; funds-withheld coinsurance is modeled as modco
	YRT         Form = "yrt"   // yearly renewable term: mortality only
)

// Forms lists the treaty forms.
var Forms = []Form{Coinsurance, Modco, YRT}

// NARBasis is what a YRT treaty's net amount at risk is measured from: the
// death benefit, less the cash value or the account value, floored at 0.
type NARBasis string

const (
	NARDeathBenefit     NARBasis = "death_benefit"
	NARLessCashValue    NARBasis = "death_benefit_less_cash_value"
	NARLessAccountValue NARBasis = "death_benefit_less_account_value"
	NARLessReserve      NARBasis = "death_benefit_less_reserve"
)

// NARBases lists the nar_basis values.
var NARBases = []NARBasis{NARDeathBenefit, NARLessCashValue, NARLessAccountValue, NARLessReserve}

// RetentionBasis is how an excess of retention holds the retention: a share
// of the face fixed at the projection start (proportional), or a constant
// amount of the net amount at risk (constant, YRT only).
type RetentionBasis string

const (
	RetentionProportional RetentionBasis = "proportional"
	RetentionConstant     RetentionBasis = "constant"
)

// shareTolerance is the rounding allowed on the ≤ 1 check of a policy's
// coinsurance and modco shares (the GUI's TOLERANCE.treatyShares mirrors
// it).
const shareTolerance = 1e-12

// YAML keys named in errors.
const (
	treatiesKey           = "treaties"
	dealKey               = "deal"
	reinsurerKey          = "reinsurer"
	quotaKey              = "quota_share"
	excessKey             = "excess_of_retention"
	layerLimitKey         = "layer_limit"
	allowanceKey          = "allowance_pct_of_premium_by_policy_year"
	recaptureKey          = "recapture_after_policy_year"
	modcoRateKey          = "modco_rate"
	ratesKey              = "rates"
	narBasisKey           = "nar_basis"
	perPolicyAnnualKey    = "per_policy_annual"
	retentionBasisKey     = "retention_basis"
	retainedKey           = "applies_to_retained"
	ratesNotGuaranteedKey = "rates_not_guaranteed"
	recaptureDateKey      = "recapture_date"
	recaptureFeeKey       = "recapture_fee"
	recaptureFeePctKey    = "recapture_fee_pct_of_ceded_reserve"
	effectiveKey          = "effective"
	commissionKey         = "initial_ceding_commission"
	commissionPctKey      = "initial_ceding_commission_pct_of_ceded_reserve"
)

// EffectiveValuationDate is effective's value for a treaty taking effect at
// the valuation date.
const EffectiveValuationDate = "valuation_date"

var treatyName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// MaxLabel is the longest deal or reinsurer name, in characters.
const MaxLabel = 100

// PathKeys are the keys of a reinsurance file whose values are files,
// relative to the file (yamlx extends rewrites them in a base).
var PathKeys = []string{"treaties[].rates.table", "treaties[].rates.table.file", yamlx.FromTableAnywhere}

// Treaties are a line's treaties, in file order: one file's (Load), or
// several files' joined in list order (Join).
type Treaties struct {
	// AtClose allows a valuation to carry dated treaties across their
	// inception and recapture without replaying past settlements.
	AtClose  bool
	Treaties []*Treaty
	// SourceFile is the file, or the files joined with "; " (Join).
	SourceFile   string
	SourceFiles  []string // SourceFile, then the base it extends, and so on (each file's, joined)
	SourceSHA256 string   // the file's; joined, the sha256 of the files' sha256s in list order
	// TableFiles are the tables the file read (its rate tables and each
	// number's {from_table: file}), each once, sorted (Load); nil when
	// joined (each of Joined has its own).
	TableFiles []string
	// OverrideTables are the tables a line's allowance overrides read
	// ({from_table: file} in Link.AllowanceOverrides), each once, sorted
	// (Join); nil on a file's own (Load).
	OverrideTables []string
	// Deal is the file's deal name (deal:), "" when it is not a deal or
	// when the treaties are joined (each Treaty has its own).
	Deal string
	// Assets are the deal's own assets (assets:), nil when it names none
	// or when the treaties are joined (each of Joined has its own). Only
	// the structure derivation reads it; the engine does not.
	Assets *DealAssets
	// Intercompany is the deal's intercompany link (intercompany:), nil
	// when it names none or when the treaties are joined (each Treaty has
	// its own). Only the runner's consolidation reads it; the engine does
	// not.
	Intercompany *Intercompany
	// Joined are the files joined, as loaded, in list order (Join); nil
	// for one file.
	Joined []*Treaties
	// Warnings are what the run should be told about the file (Load), such
	// as a retention basis that leaves the cedant less than its retention.
	Warnings []string
	// recordLadders are the ladders on the line's records, and unreadShares
	// the treaties whose share none gave (WithRecords); nil on the file's.
	recordLadders []TreatyLadder
	// calendar is the projection's months, for the band checks (On); nil
	// when unknown.
	calendar     *Calendar
	unreadShares []string
}

// Kinds of deal assets (assets: kind).
const (
	AssetsTrust         = "trust"
	AssetsFundsWithheld = "funds_withheld"
	assetsKey           = "assets"
)

// DealAssets names the assets a deal holds on its own: a trust account, or
// the funds withheld by the cedant (decision D8, VB01_2c). Portfolio is an
// asset_portfolios name. Read by structure, never by the projection.
type DealAssets struct {
	Kind      string
	Portfolio string
}

type dealAssetsFile struct {
	Kind      *string `yaml:"kind"`
	Portfolio *string `yaml:"portfolio"`
}

// intercompanyKey is the deal file's intercompany key.
const intercompanyKey = "intercompany"

// Intercompany links a deal ceded between two entities of the model to
// the lines that model the assumed business (decision D12, VB01_4c):
// AssumedBy are line names, each in another entity than every line ceding
// under the deal (the runner checks that against the structure).
// Consolidation removes the assumed lines and keeps the ceding lines'
// gross business; the two sides are reconciled, never adjusted.
type Intercompany struct {
	AssumedBy []string
}

type intercompanyFile struct {
	AssumedBy *[]string `yaml:"assumed_by"`
}

// Treaty is one treaty. A treaty cedes a share of a layer of each policy:
// QuotaShare of the band from ExcessOfRetention (0 without one) up to
// LayerLimit (no upper edge without one).
type Treaty struct {
	Name string
	Form Form
	// Reinsurer is the reinsurer's name (reinsurer), a label no
	// calculation reads; "" when not given.
	Reinsurer string
	// File is the treaty file it was read from, and Deal that file's deal
	// name ("" when the file is not a deal).
	File, Deal string
	// Assets are the deal file's own assets (assets:), nil for none; the
	// same for every treaty of the file. Structure reads it, the engine not.
	Assets *DealAssets
	// Intercompany is the deal file's intercompany link (intercompany:),
	// nil for none; the same for every treaty of the file. The runner's
	// consolidation reads it, the engine not.
	Intercompany *Intercompany
	// QuotaShare is the share of the layer ceded (0 = not ceded): of the
	// whole policy when the treaty has no edge (Layered false). A layered
	// treaty given none (QuotaShareSet false) cedes all of its layer.
	QuotaShare    assumptions.Varying[float64]
	QuotaShareSet bool
	// maxInforceShare is the largest share the line's records gave, on the
	// line's own copy only (WithRecords). For still resolves the original
	// QuotaShare for each policy.
	maxInforceShare *float64
	// ExcessOfRetention is the layer's lower edge, the retention R, and
	// LayerLimit its upper edge U. With the face at the projection start,
	// the share ceded per policy is the quota share × max(0, min(face, U) −
	// R) / face (RetentionBasis proportional); under constant (YRT) the
	// ceded net amount at risk is the quota share × max(0, min(NAR, U) − R)
	// each month, following the death benefit.
	ExcessOfRetention *float64
	LayerLimit        *float64
	// RetentionBasis is retention_basis, or its default. Given no
	// retention_basis (RetentionBasisSet false), a YRT treaty with an edge
	// (Layered) holds it constant when it applies to the retained NAR beside a
	// coinsurance or modco treaty (Load), and on a policy whose death
	// benefit can differ from its face at the projection start (For): a
	// share fixed at the start would leave the cedant less than the
	// retention, or keep ceding once the death benefit is below it. Every
	// other treaty's default is proportional.
	RetentionBasis    RetentionBasis
	RetentionBasisSet bool
	// RecaptureAfterPolicyYear is N when the share is 0 from policy year
	// N+1; 0 means no recapture.
	RecaptureAfterPolicyYear int
	// RecaptureDate, when not zero, ends every policy's share at once, from
	// the projection month containing it (recapture_date; one or the other
	// of RecaptureAfterPolicyYear and it).
	RecaptureDate time.Time
	// RecaptureFee is a fee per policy in force at the recapture, and
	// RecaptureFeePct one as a share of the ceded reserve, taken off the
	// recapture payment (coinsurance) or paid by the cedant (modco, YRT).
	// With no recapture they are not used.
	RecaptureFee, RecaptureFeePct float64
	// Effective is when the treaty takes effect: nil for always in force
	// (the policies are ceded from the projection start, with no
	// settlement); otherwise the projection is gross before it, and at it
	// the cedant pays the coinsurance ceded reserve (the initial premium)
	// and receives the ceding commission.
	Effective *Effective
	// InitialCedingCommission is a commission per policy in force at the
	// effective date, and InitialCedingCommissionPct one as a share of the
	// ceded reserve there, received by the cedant (coinsurance and modco,
	// with Effective).
	InitialCedingCommission, InitialCedingCommissionPct float64
	// AppliesToTreatyField restricts the treaty to the records whose
	// in-force field treaty names it.
	AppliesToTreatyField bool
	// AppliesTo is the business the treaty cedes: every policy, the
	// in-force only, or new business only; judged by issue date against a
	// dated effective, else at the valuation date (CoversIssued).
	AppliesTo Scope

	// Coinsurance and modco: the expense allowance as a share of the ceded
	// premium, by policy year (the last repeats).
	Allowance assumptions.Varying[[]float64]
	// Modco: the annual rate the modco adjustment credits on the ceded
	// reserve; a fixed rate, or one read from the line's interest rate
	// scenarios.
	ModcoRate scenarios.RateSource

	// YRT: what the net amount at risk is measured from, the premium rates
	// per 1,000 of net amount at risk, and a fee per policy per year.
	// AppliesToRetained makes the YRT share (or the constant retention) a
	// share of the net amount at risk the coinsurance and modco treaties
	// leave the cedant: (1 − their share) × NAR.
	AppliesToRetained bool
	// PerPolicy builds the treaty for a policy when the file gives any of
	// its numbers per policy (UI03, assumptions/items.go): For reads the
	// policy's. nil when it gives none; the treaty itself is then built on
	// the numbers' defaults (a number given no default is left out).
	PerPolicy *assumptions.ItemPolicy[*Treaty]
	// besideCeding: the treaty's set has a coinsurance or modco treaty
	// (retentionDefaults), for a policy's own treaty (withNumbersOf).
	besideCeding bool
	// NARBasis is nar_basis, or its default, death_benefit. NARBasisSet
	// says the file gave it: on an account value product every YRT treaty
	// must (projection.CheckTreatySet).
	NARBasis        NARBasis
	NARBasisSet     bool
	Rates           assumptions.Varying[YRTRates]
	PerPolicyAnnual float64
	// NonGuaranteedRates is rates_not_guaranteed: true, a YRT treaty whose
	// premium rates the reinsurer may change. A US statutory VM-20 close
	// then takes its modeled reserves after reinsurance as those before it
	// less the treaty's credit (VM-20 8.C.18), not from its cash flows. The
	// projection does not read it. Blank (or false): guaranteed, its cash
	// flows modeled.
	NonGuaranteedRates bool
	// ratesInput is the input naming the YRT rate table
	// (treaties[i] (name).rates.table), for a keyed table's error.
	ratesInput string
	// recaptureByPolicy and feeByPolicy: the file gives the recapture year,
	// or a recapture fee, per policy (PerPolicy), so the treaty may
	// recapture, or settle a fee, though its defaults do not.
	recaptureByPolicy, feeByPolicy bool
	// unfinished is Unfinished's error.
	unfinished error
}

// Unfinished is the error of a treaty with numbers read per policy whose
// keys do not go together whatever those numbers are (a ceding commission
// from a table with no effective date, both recapture fees): the file
// loads, and the run stops at the first policy the reads give a number.
// nil for none. It names the treaty as Load's errors do.
func (t *Treaty) Unfinished() error { return t.unfinished }

// hasFee reports whether the treaty holds a recapture fee, or may for some
// policies.
func (t *Treaty) hasFee() bool {
	return t.RecaptureFee > 0 || t.RecaptureFeePct > 0 || t.feeByPolicy
}

// FeeWarnings are the warnings for a treaty holding a recapture fee with
// no recapture: the fee is not used.
func (ts *Treaties) FeeWarnings() []string {
	var out []string
	for _, t := range ts.Treaties {
		if t.hasFee() && !t.Recaptures() {
			out = append(out, fmt.Sprintf("treaty %s: the recapture fee is not used: the treaty has no %s or %s", t.Name, recaptureKey, recaptureDateKey))
		}
	}
	return out
}

// FeeUnusedForSome reports whether some policies may have a recapture fee
// and no recapture: the recapture year is read per policy (a treaty with no
// recapture at all is FeeWarnings').
func (t *Treaty) FeeUnusedForSome() bool {
	return t.recaptureByPolicy && t.hasFee() && t.RecaptureDate.IsZero()
}

// FeeUnusedFor reports whether policy p has a recapture fee and no
// recapture, on a treaty that is FeeUnusedForSome.
func (t *Treaty) FeeUnusedFor(p assumptions.Policy) bool {
	own, err := t.PerPolicy.For(p)
	return err == nil && own.hasFee() && !own.Recaptures()
}

// Effective is when a treaty takes effect (effective): at the valuation
// date, or on a date at or after it (the projection month containing it).
type Effective struct {
	ValuationDate bool
	Date          time.Time // when not ValuationDate
}

// String is effective's value as written.
func (e Effective) String() string {
	if e.ValuationDate {
		return EffectiveValuationDate
	}
	return e.Date.Format(yamlx.DateLayout)
}

// Recaptures reports whether the treaty has a recapture (after a policy
// year, or at a date), or may for some policies (a year given per policy).
func (t *Treaty) Recaptures() bool {
	return t.RecaptureAfterPolicyYear > 0 || !t.RecaptureDate.IsZero() || t.recaptureByPolicy
}

// SettlesRecapture reports whether a recapture of the treaty moves cash: a
// coinsurance recapture (the reinsurer returns the ceded reserve), or a
// recapture fee.
func (t *Treaty) SettlesRecapture() bool {
	return t.Recaptures() && (t.Form == Coinsurance || t.hasFee())
}

// Scope is the business a treaty applies to (applies_to).
type Scope string

const (
	ScopeAll             Scope = "all"
	ScopeInforceOnly     Scope = "inforce_only"
	ScopeNewBusinessOnly Scope = "new_business_only"
)

// Covers reports whether the treaty cedes a policy, judged at the
// valuation date: a new issue (projected from a sales plan) or one in
// force at the valuation date. A treaty with a dated effective is judged
// by issue date instead (CoversIssued).
func (t *Treaty) Covers(newIssue bool) bool {
	switch t.AppliesTo {
	case ScopeInforceOnly:
		return !newIssue
	case ScopeNewBusinessOnly:
		return newIssue
	}
	return true
}

// CoversIssued reports whether the treaty's applies_to takes a policy
// issued on issued (newIssue: a new issue of the projection), the one rule
// for the projection, the band checks and the IFRS 17 held groups. With a
// dated effective it compares the issue date with that date, whatever the
// valuation date: in-force only takes a policy issued before it (in force
// at inception, even in the same month), new business only one issued on
// it or later. Nothing is backdated. With no date, or effective:
// valuation_date, the valuation date's convention (Covers).
func (t *Treaty) CoversIssued(issued time.Time, newIssue bool) bool {
	if t.ScopeReadsIssueDate() {
		return issued.Before(t.Effective.Date) == (t.AppliesTo == ScopeInforceOnly)
	}
	return t.Covers(newIssue)
}

// ScopeReadsIssueDate reports whether CoversIssued reads the issue date:
// an in-force-only or new-business-only treaty with a dated effective.
func (t *Treaty) ScopeReadsIssueDate() bool {
	e := t.Effective
	return e != nil && !e.ValuationDate && (t.AppliesTo == ScopeInforceOnly || t.AppliesTo == ScopeNewBusinessOnly)
}

// InForceAtInception reports whether a policy issued on issued is in force
// when a treaty with a dated effective takes effect: issued before the
// date. False for no date or effective: valuation_date.
func (t *Treaty) InForceAtInception(issued time.Time) bool {
	e := t.Effective
	return e != nil && !e.ValuationDate && issued.Before(e.Date)
}

// TakesTreatyField reports whether the treaty takes a record whose treaty
// field is treatyField: every record, or under applies_to_treaty_field
// those naming it.
func (t *Treaty) TakesTreatyField(treatyField string) bool {
	return !t.AppliesToTreatyField || NamesTreaty(treatyField, t.Name)
}

// YRTRates are a YRT treaty's annual premium rates per 1,000 of net amount
// at risk: a select & ultimate table by (issue age, policy year), in the
// layout of the mortality tables (key columns or age,male,female
// included), times Scalar. A treaty resolved for a policy (Treaty.For)
// holds the policy's block of a keyed table.
type YRTRates struct {
	Table  *assumptions.SelectUltimateTable
	Scalar float64
	// Flat is one rate per 1,000 in place of a table (Table nil; UI03).
	Flat float64
}

// Rate is the annual premium rate per 1,000 for a policy year, read from
// the policy's block (a keyed table is resolved by Treaty.For first). An
// issue age outside the table is an error, not the nearest rate; attained
// ages past its end take its last rate.
func (r YRTRates) Rate(issueAge, policyYear int) (float64, error) {
	if r.Table == nil { // one rate in place of the table
		return r.Flat * r.Scalar, nil
	}
	q, err := r.Table.QxStrict(issueAge, policyYear)
	if err != nil {
		return 0, fmt.Errorf("YRT rate table %s: %w", r.Table.Name, err)
	}
	return q * r.Scalar, nil
}

// Ceding reports whether the treaty cedes any part of the policies' cash
// flows (coinsurance or modco) rather than mortality only (YRT).
func (t *Treaty) Ceding() bool { return t.Form == Coinsurance || t.Form == Modco }

// Layered reports whether the treaty's layer has an edge: an
// excess_of_retention or a layer_limit. Without one it cedes its quota
// share of the whole policy.
func (t *Treaty) Layered() bool { return t.ExcessOfRetention != nil || t.LayerLimit != nil }

// Lower is the layer's lower edge: excess_of_retention, or 0.
func (t *Treaty) Lower() float64 {
	if t.ExcessOfRetention == nil {
		return 0
	}
	return *t.ExcessOfRetention
}

// Upper is the layer's upper edge: layer_limit, or math.Inf(1).
func (t *Treaty) Upper() float64 {
	if t.LayerLimit == nil {
		return math.Inf(1)
	}
	return *t.LayerLimit
}

// InLayer is the part of an amount (the face, or a net amount at risk) in
// the layer: max(0, min(amount, Upper) − Lower), the amount itself for a
// treaty without edges.
func (t *Treaty) InLayer(amount float64) float64 {
	return math.Max(0, math.Min(amount, t.Upper())-t.Lower())
}

// layerShare is the share of its layer the treaty cedes for a policy: the
// quota share, or 1 for a layered treaty given none (or a rule with no
// value for the policy). A policy a table of shares has no row for is not
// ceded, layered or not (owner, 2026-12-23; declared on the key: norow).
func (t *Treaty) layerShare(p assumptions.Policy) (float64, error) {
	if t.Layered() && (!t.QuotaShareSet || t.QuotaShare.NoValueFor(p)) {
		return 1, nil
	}
	return t.QuotaShare.For(p)
}

// PolicyTreaty is a treaty resolved for one policy.
type PolicyTreaty struct {
	*Treaty
	// RetentionBasis is the policy's: the treaty's, or constant for a YRT
	// treaty with an edge with none given on a policy whose death benefit
	// can differ from its face (it shadows Treaty.RetentionBasis).
	RetentionBasis RetentionBasis
	// Share is the ceded share of the policy before recapture: under a
	// constant retention, the share of the layer (LayerShare), applied to
	// the month's net amount at risk in the layer.
	Share float64
	// LayerShare is the share of its layer the treaty cedes for the
	// policy: the quota share, or 1 for a layered treaty given none.
	LayerShare float64
	Allowance  assumptions.RepeatingVector // coinsurance and modco
	Rates      YRTRates                    // yrt
	// Excluded reports the treaty does not cede the policy at all: its
	// record's treaty field does not name it (applies_to_treaty_field), or
	// applies_to leaves it out. Share is then 0.
	Excluded bool
}

// Layer is the part of a policy's amount a treaty cedes: Share of the band
// from Lower to Upper (math.Inf(1) for no upper edge).
type Layer struct{ Lower, Upper, Share float64 }

// Layer is the layer of the policy the treaty cedes: from its
// excess_of_retention (0 without one) up to its layer_limit (no upper edge
// without one); the share is the quota share of the layer, all of it (1)
// for a layered treaty given none, and 0 when the treaty does not cede the
// policy (Excluded). The amount the layer is
// measured on is the face per policy at the projection start for
// coinsurance, modco and a YRT retention held proportional, and the net
// amount at risk (or the retained one) for a YRT retention held constant.
func (p PolicyTreaty) Layer() Layer {
	l := Layer{Lower: p.Lower(), Upper: p.Upper(), Share: p.LayerShare}
	if p.Excluded {
		l.Share = 0
	}
	return l
}

// ShareIn is the ceded share in a 1-based policy year: Share, or 0 after
// recapture.
func (p PolicyTreaty) ShareIn(policyYear int) float64 {
	if p.RecaptureAfterPolicyYear > 0 && policyYear > p.RecaptureAfterPolicyYear {
		return 0
	}
	return p.Share
}

// For resolves the treaty for a policy with the face per policy at the
// projection start a proportional retention is a share of, whether the
// death benefit is level (it is that face as long as the policy is in
// force), and the record's treaty field (the treaty names it carries,
// ";"-separated; "" for none).
func (t *Treaty) For(p assumptions.Policy, face float64, deathBenefitLevel bool, treatyField string) (PolicyTreaty, error) {
	if t.PerPolicy != nil { // numbers per policy: the policy's own treaty
		own, err := t.PerPolicy.For(p)
		if err != nil {
			return PolicyTreaty{Treaty: t}, err
		}
		t = t.withNumbersOf(own)
	}
	pt := PolicyTreaty{Treaty: t, RetentionBasis: t.retentionBasisFor(deathBenefitLevel)}
	if !t.TakesTreatyField(treatyField) {
		pt.Excluded = true
		return pt, nil
	}
	var err error
	if pt.LayerShare, err = t.layerShare(p); err != nil {
		return pt, fmt.Errorf("treaty %s: %w", t.Name, err)
	}
	pt.Share = t.policyShare(pt.LayerShare, face, pt.RetentionBasis)
	switch t.Form {
	case Coinsurance, Modco:
		if pt.Allowance, err = t.Allowance.For(p); err != nil {
			return pt, fmt.Errorf("treaty %s: %w", t.Name, err)
		}
	case YRT:
		if pt.Rates, err = t.Rates.For(p); err != nil {
			return pt, fmt.Errorf("treaty %s: %w", t.Name, err)
		}
		if pt.Rates.Table == nil { // one rate in place of the table
			break
		}
		if pt.Rates.Table, err = pt.Rates.Table.ForPolicy(t.ratesInput, p); err != nil {
			return pt, err // the error names the treaty's rates (ratesInput)
		}
	}
	return pt, nil
}

// withNumbersOf is the treaty built again for a policy (own, from the
// file with the policy's numbers) holding what was set on t after its
// build: where it is from (File, Deal, Assets, Intercompany), a line's
// allowance override (Join) and the retention default of a set of
// treaties (retentionDefaults).
func (t *Treaty) withNumbersOf(own *Treaty) *Treaty {
	c := *own
	c.File, c.Deal, c.Assets, c.Intercompany = t.File, t.Deal, t.Assets, t.Intercompany
	c.Allowance = t.Allowance
	c.besideCeding, c.ratesInput = t.besideCeding, t.ratesInput
	if !c.RetentionBasisSet && c.Form == YRT && c.Layered() && c.AppliesToRetained && c.besideCeding {
		c.RetentionBasis = RetentionConstant // as retentionDefaults, on the policy's edges
	}
	c.PerPolicy = nil
	return &c
}

// AtLargest is the treaty resolved as For resolves it for a policy of a
// face, at its largest share of its layer (MaxShare) and with no record's
// fields: the shares and retention basis only (no allowance or rates), for
// an illustration of what a treaty set cedes (projection.CededAt).
func (t *Treaty) AtLargest(face float64, deathBenefitLevel bool) PolicyTreaty {
	pt := PolicyTreaty{Treaty: t, RetentionBasis: t.retentionBasisFor(deathBenefitLevel), LayerShare: t.MaxShare()}
	pt.Share = t.policyShare(pt.LayerShare, face, pt.RetentionBasis)
	return pt
}

// retentionBasisFor is the treaty's retention basis on a policy: its own,
// or constant for a YRT treaty with an edge given none on a policy whose
// death benefit is not level.
func (t *Treaty) retentionBasisFor(deathBenefitLevel bool) RetentionBasis {
	if t.Form == YRT && t.Layered() && !t.RetentionBasisSet && !deathBenefitLevel {
		return RetentionConstant
	}
	return t.RetentionBasis
}

// policyShare is the ceded share of a policy of a face (PolicyTreaty.Share)
// from the share of the layer: all of it for a treaty with no edge; under
// a constant retention the share of the layer (of the net amount at risk
// in the layer, month by month); else the share of the face in the layer.
func (t *Treaty) policyShare(layerShare, face float64, basis RetentionBasis) float64 {
	switch {
	case !t.Layered():
		return layerShare
	case basis == RetentionConstant:
		return layerShare // of the net amount at risk in the layer, month by month
	case face > 0:
		return layerShare * t.InLayer(face) / face
	}
	return 0
}

// NamesTreaty reports whether a record's treaty field (";"-separated
// names) names a treaty.
func NamesTreaty(field, name string) bool {
	for _, n := range strings.Split(field, ";") {
		if strings.TrimSpace(n) == name {
			return true
		}
	}
	return false
}

// For resolves every treaty for a policy, in file order. The coinsurance
// and modco shares of a policy must add up to at most 1 (YRT shares are
// independent of them), and every name in the treaty field must be a
// treaty of the file. deathBenefitLevel reports whether the policy's death
// benefit is its face as long as it is in force (Treaty.For).
func (ts *Treaties) For(p assumptions.Policy, face float64, deathBenefitLevel bool, treatyField string) ([]PolicyTreaty, error) {
	if err := ts.checkTreatyField(treatyField); err != nil {
		return nil, err
	}
	out := make([]PolicyTreaty, len(ts.Treaties))
	sum := 0.0
	for i, t := range ts.Treaties {
		pt, err := t.For(p, face, deathBenefitLevel, treatyField)
		if err != nil {
			return nil, err
		}
		if t.Ceding() {
			sum += pt.Share
		}
		out[i] = pt
	}
	if sum > 1+shareTolerance {
		return nil, fmt.Errorf("the coinsurance and modco shares add up to %v, more than 1, for %v", sum, p)
	}
	return out, nil
}

// checkTreatyField checks every name in a record's treaty field is a
// treaty of the file.
func (ts *Treaties) checkTreatyField(field string) error {
	if strings.TrimSpace(field) == "" {
		return nil
	}
	for _, n := range strings.Split(field, ";") {
		n = strings.TrimSpace(n)
		if n == "" || ts.Treaty(n) != nil {
			continue
		}
		return fmt.Errorf("treaty %q (in-force field treaty) is not in %s", n, ts.SourceFile)
	}
	return nil
}

// Treaty returns the treaty with a name, or nil.
func (ts *Treaties) Treaty(name string) *Treaty {
	for _, t := range ts.Treaties {
		if t.Name == name {
			return t
		}
	}
	return nil
}

// Names lists the treaty names, in file order.
func (ts *Treaties) Names() []string {
	out := make([]string, len(ts.Treaties))
	for i, t := range ts.Treaties {
		out[i] = t.Name
	}
	return out
}

// ReadsScenario reports whether a treaty reads the interest rate scenario
// (a modco_rate with a tenor).
func (ts *Treaties) ReadsScenario() bool {
	for _, t := range ts.Treaties {
		if t.Form == Modco && t.ModcoRate.ReadsScenario() {
			return true
		}
	}
	return false
}

type treatiesFile struct {
	Deal   *string         `yaml:"deal"`   // optional; the file is a deal
	Assets *dealAssetsFile `yaml:"assets"` // optional; a deal's own assets
	// optional; a deal ceded between two entities of the model
	Intercompany *intercompanyFile `yaml:"intercompany"`
	Treaties     []treatyFile      `yaml:"treaties"`
}

type treatyFile struct {
	Name                 *string                         `yaml:"name"`
	Form                 *string                         `yaml:"form"`
	Reinsurer            *string                         `yaml:"reinsurer"` // optional; a label
	QuotaShare           *assumptions.Varying[float64]   `yaml:"quota_share" blank:"1 for a layer; otherwise no cession share declared" blankclass:"split" norow:"not ceded"`
	ExcessOfRetention    *float64                        `yaml:"excess_of_retention" blank:"0" blankclass:"feature"`
	LayerLimit           *float64                        `yaml:"layer_limit" blank:"no upper layer edge" blankclass:"feature"`
	Allowance            *assumptions.Varying[[]float64] `yaml:"allowance_pct_of_premium_by_policy_year" blank:"0" blankclass:"feature"`
	Recapture            *int                            `yaml:"recapture_after_policy_year" blank:"0" blankclass:"rate"`
	AppliesToTreatyField *bool                           `yaml:"applies_to_treaty_field"`
	AppliesTo            *string                         `yaml:"applies_to"`
	ModcoRate            *modcoRateFile                  `yaml:"modco_rate"`
	NARBasis             *string                         `yaml:"nar_basis"`
	Rates                *assumptions.Varying[yrtRates]  `yaml:"rates"`
	PerPolicyAnnual      *float64                        `yaml:"per_policy_annual" blank:"0" blankclass:"feature"`
	RetentionBasis       *string                         `yaml:"retention_basis"`
	AppliesToRetained    *bool                           `yaml:"applies_to_retained"`
	RatesNotGuaranteed   *bool                           `yaml:"rates_not_guaranteed" blank:"guaranteed: the treaty's cash flows are modeled in the VM-20 modeled reserves" blankclass:"feature"`
	RecaptureDate        *string                         `yaml:"recapture_date"`
	RecaptureFee         *float64                        `yaml:"recapture_fee" blank:"0" blankclass:"additive"`
	RecaptureFeePct      *float64                        `yaml:"recapture_fee_pct_of_ceded_reserve" blank:"0" blankclass:"additive"`
	Effective            *string                         `yaml:"effective"`
	Commission           *float64                        `yaml:"initial_ceding_commission" blank:"0" blankclass:"additive"`
	CommissionPct        *float64                        `yaml:"initial_ceding_commission_pct_of_ceded_reserve" blank:"0" blankclass:"additive"`

	// Hooks: read so they can be rejected as not yet supported.
	ExperienceRefund    any `yaml:"experience_refund"`
	CounterpartyHaircut any `yaml:"counterparty_haircut"`
	ExpenseCharges      any `yaml:"expense_charges"`
	NewBusinessOnly     any `yaml:"new_business_only"`

	// Reads are the treaty's numbers given per policy ({from_inforce},
	// {from_table}, a rule list: assumptions/items.go), built again per
	// policy (Treaty.PerPolicy).
	Reads assumptions.ItemReads `yaml:"-"`
}

// treatyPlain is treatyFile with no decoder of its own, for DecodeItem.
type treatyPlain treatyFile

// UnmarshalYAML reads a treaty, its numbers per policy where the file
// gives them so (assumptions/items.go).
func (f *treatyFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p treatyPlain
	reads, err := assumptions.DecodeItem(unmarshal, &p)
	*f = treatyFile(p)
	f.Reads = reads
	return err
}

func (a *dealAssetsFile) build() (*DealAssets, error) {
	if a.Kind == nil {
		return nil, yamlx.Missing(assetsKey+".kind", "trust or funds_withheld")
	}
	kind, err := yamlx.Choice(assetsKey+".kind", *a.Kind, AssetsTrust, AssetsFundsWithheld)
	if err != nil {
		return nil, err
	}
	if a.Portfolio == nil || strings.TrimSpace(*a.Portfolio) == "" {
		return nil, yamlx.Missing(assetsKey+".portfolio", "an asset_portfolios name")
	}
	return &DealAssets{Kind: kind, Portfolio: strings.TrimSpace(*a.Portfolio)}, nil
}

// build reads intercompany: assumed_by, a list of one or more line names,
// each given once.
func (f *intercompanyFile) build() (*Intercompany, error) {
	key := intercompanyKey + ".assumed_by"
	if f.AssumedBy == nil || len(*f.AssumedBy) == 0 {
		return nil, yamlx.Missing(key, "the lines, in another entity, that assume the deal")
	}
	ic := &Intercompany{}
	for i, n := range *f.AssumedBy {
		n = strings.TrimSpace(n)
		switch {
		case n == "":
			return nil, fmt.Errorf("%s[%d] is blank: name a line", key, i)
		case slices.Contains(ic.AssumedBy, n):
			return nil, fmt.Errorf("%s names line %s twice", key, n)
		}
		ic.AssumedBy = append(ic.AssumedBy, n)
	}
	return ic, nil
}

type yrtRates struct {
	Table  *assumptions.TableRef `yaml:"table"`
	Scalar *float64              `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	// Rate is one rate per 1,000 in place of the whole table (UI03: rates:
	// 1.2, or {rate: 1.2}).
	Rate *float64 `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
}

// yrtRatesKeys is yrtRates with no decoder of its own.
type yrtRatesKeys yrtRates

// UnmarshalYAML reads the rates: a number (one rate per 1,000 in place of
// the table) or {table, scalar} ({rate, scalar}).
func (r *yrtRates) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*r = yrtRates{Rate: &x}
		return nil
	}
	var k yrtRatesKeys
	if err := unmarshal(&k); err != nil {
		return err
	}
	*r = yrtRates(k)
	return nil
}

// LeafStruct: the mapping's numbers (scalar, rate) can be read per policy
// (assumptions/blockleaves.go).
func (*yrtRates) LeafStruct() {}

// FromNumber is the rate read from an in-force attribute (from_inforce):
// one rate per 1,000 for the policy.
func (yrtRates) FromNumber(x float64) (yrtRates, error) { return yrtRates{Rate: &x}, nil }

// modcoRateFile is a modco rate: a number (a fixed annual rate), or
// {rate: 0.045} or {tenor: 10y, scalar: 1.0, spread: 0.0025}.
type modcoRateFile struct {
	Rate   *float64 `yaml:"rate" blank:"declared rate or scenario, then 0" blankclass:"rate"`
	Tenor  *string  `yaml:"tenor"`
	Scalar *float64 `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	Spread *float64 `yaml:"spread" blank:"0" blankclass:"additive"`
}

// UnmarshalYAML accepts a plain number or a rate source map.
func (m *modcoRateFile) UnmarshalYAML(unmarshal func(any) error) error {
	var x float64
	if err := unmarshal(&x); err == nil {
		*m = modcoRateFile{Rate: &x}
		return nil
	}
	type plain modcoRateFile
	return unmarshal((*plain)(m))
}

func (m *modcoRateFile) build() (scenarios.RateSource, error) {
	s := scenarios.RateSource{Rate: yamlx.DeclaredValue(m, "Rate", m.Rate), Scalar: yamlx.DeclaredValue(m, "Scalar", m.Scalar), Spread: yamlx.DeclaredValue(m, "Spread", m.Spread)}
	if m.Tenor != nil {
		s.Tenor = strings.TrimSpace(*m.Tenor)
	}
	if s.Tenor == "" && m.Rate == nil {
		return s, errors.New("give a rate, or a tenor of the line's interest rate scenarios")
	}
	if err := s.Validate(); err != nil { // a specified rate above -1
		return s, err
	}
	return s, nil
}

// Load reads a reinsurance file. Unknown keys, missing required keys, keys
// of another form and the hooks' keys are errors. Rate tables are read
// relative to the file.
func Load(path string) (*Treaties, error) {
	var f treatiesFile
	ld, err := yamlx.LoadWith(path, yamlx.Options{PathKeys: PathKeys}, &f)
	if err != nil {
		return nil, err
	}
	return f.treaties(path, ld.Sources, ld.SHA256, ld.Paths)
}

// Parse is Load on a file's text, as if it were the file at path (its rate
// tables are read relative to path's folder): a file being edited, before
// it is saved. A text that extends another file is an error.
func Parse(raw []byte, path string) (*Treaties, error) {
	var f treatiesFile
	yf, err := yamlx.Parse(raw, path, &f)
	if err != nil {
		return nil, err
	}
	doc, err := yamlx.ParseText(yf.Raw, path)
	if err != nil {
		return nil, err
	}
	return f.treaties(path, []string{path}, yf.SHA256, yamlx.PathsAt(doc, PathKeys, path))
}

// readStandIn is a number the loader takes at a treaty's key, whatever the
// other keys: in place of one read per policy (Unfinished).
func readStandIn(key string) float64 {
	switch key {
	case layerLimitKey: // above any retention
		return math.MaxFloat64
	case recaptureKey:
		return 1
	}
	return 0
}

// treaties builds the file's treaties (Load) from its decoded keys; named
// are the files it names at PathKeys, its tables.
func (f *treatiesFile) treaties(path string, sources []string, sha string, named []yamlx.PathValue) (*Treaties, error) {
	ts := &Treaties{SourceFile: path, SourceFiles: sources, SourceSHA256: sha, TableFiles: yamlx.Files(named)}
	var errs []error
	if f.Deal != nil {
		var err error
		if ts.Deal, err = label(dealKey, *f.Deal); err != nil {
			errs = append(errs, err)
		}
	}
	if len(f.Treaties) == 0 {
		errs = append(errs, yamlx.Missing(treatiesKey, "at least one treaty"))
	}
	if f.Assets != nil {
		if f.Deal == nil {
			errs = append(errs, errors.New("assets: is a deal's key: add deal: or remove it"))
		} else {
			a, err := f.Assets.build()
			if err != nil {
				errs = append(errs, err)
			}
			ts.Assets = a
		}
	}
	if f.Intercompany != nil {
		if f.Deal == nil {
			errs = append(errs, errors.New("intercompany: is a deal's key: add deal: or remove it"))
		} else {
			ic, err := f.Intercompany.build()
			if err != nil {
				errs = append(errs, err)
			}
			ts.Intercompany = ic
		}
	}
	tables := map[string]*assumptions.SelectUltimateTable{}
	seen := map[string]bool{}
	errs = append(errs, assumptions.ResolveTables(f, path)...) // from_table (UI03)
	for i, tf := range f.Treaties {
		t, err := tf.build(path, tables)
		if t != nil {
			t.ratesInput = fmt.Sprintf("treaties[%d] (%s).rates.table", i, t.Name)
		}
		if t != nil && tf.Reads.Any() {
			// Numbers per policy: built again for each policy, through the
			// same checks (Treaty.For); the treaty here holds their
			// defaults, and an error of its own build that a policy's
			// numbers can mend is that policy's. One they cannot mend is
			// kept (Unfinished).
			label := fmt.Sprintf("treaties[%d] (%s)", i, t.Name)
			t.PerPolicy = assumptions.NewItemPolicy(label, "", tf.Reads, func(reads assumptions.ItemReads, p assumptions.Policy) (*Treaty, error) {
				ff, err := assumptions.ReadItem(tf, reads, p)
				if err != nil {
					return nil, err
				}
				return ff.build(path, tables)
			})
			t.recaptureByPolicy = tf.Reads.Reads(recaptureKey)
			t.feeByPolicy = tf.Reads.Reads("recapture_fee") || tf.Reads.Reads("recapture_fee_pct_of_ceded_reserve")
			given := assumptions.GivenItem(tf, tf.Reads, readStandIn)
			if _, err = given.build(path, tables); err != nil {
				t.unfinished = fmt.Errorf("%s: %s: %w", path, label, err)
			}
			err = nil
		}
		if err != nil {
			label := fmt.Sprintf("treaties[%d]", i)
			if tf.Name != nil {
				label += " (" + *tf.Name + ")"
			}
			errs = append(errs, fmt.Errorf("%s: %w", label, err))
			continue
		}
		if seen[t.Name] {
			errs = append(errs, fmt.Errorf("treaties[%d]: name %q is used twice", i, t.Name))
		}
		seen[t.Name] = true
		t.File, t.Deal, t.Assets, t.Intercompany = path, ts.Deal, ts.Assets, ts.Intercompany
		ts.Treaties = append(ts.Treaties, t)
	}
	errs = append(errs, assumptions.CheckItems(ts))
	errs = append(errs, assumptions.PendingTables(f)...) // a table still pending would load as the key left out
	if ts.Assets != nil && ts.Assets.Kind == AssetsFundsWithheld {
		for _, t := range ts.Treaties {
			if t.Form != Modco {
				errs = append(errs, fmt.Errorf("assets: kind funds_withheld needs every treaty to be modco (the form that keeps the assets with the cedant): treaty %s is %s", t.Name, t.Form))
			}
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	ts.retentionDefaults()
	return ts, nil
}

// Link is one treaty file a line names (reinsurance:), loaded, with the
// allowances the line overrides on it, by treaty name
// (allowance_overrides; nil for none). OverridesFile is the file that gives
// them (the projection's): an override's {from_table: file} is relative to
// it.
type Link struct {
	Treaties           *Treaties
	AllowanceOverrides map[string]assumptions.Varying[[]float64]
	OverridesFile      string
}

// override is an allowance override as a treaty's own allowance is read: its
// tables read next to file (Treaties, for a treaty file's), each value
// checked; tables are the tables it named.
func override(a assumptions.Varying[[]float64], file string) (_ assumptions.Varying[[]float64], tables []string, _ error) {
	a = a.Named(allowanceKey) // a copy: the settings' own stays as decoded
	f := treatyFile{Allowance: &a}
	errs := assumptions.ResolveTables(&f, file)
	errs = append(errs, assumptions.PendingTables(&f)...)
	for _, v := range a.Values() {
		errs = append(errs, yamlx.NonNegatives(allowanceKey, v))
	}
	return a, a.TableFiles(file), errors.Join(errs...)
}

// Join builds a line's treaties from the files it names, in list order and
// then each file's order. One file with no overrides is that file's
// Treaties as loaded. Otherwise the result is the line's own: an overridden
// treaty, and every treaty of a join of several files, is a copy, so the
// loaded files (which other lines may name) are never changed. Treaty names
// must be unique across the files; an override names a coinsurance or
// modco treaty of its file. The retention defaults and their warnings
// (Load) are worked out again on the joined set.
func Join(links []Link) (*Treaties, error) {
	if len(links) == 0 {
		return nil, nil
	}
	var errs []error
	var tables []string // the overrides'
	own := func(l Link) []*Treaty {
		out := slices.Clone(l.Treaties.Treaties)
		names := make([]string, 0, len(l.AllowanceOverrides))
		for n := range l.AllowanceOverrides {
			names = append(names, n)
		}
		slices.Sort(names)
		for _, n := range names {
			i := slices.IndexFunc(out, func(t *Treaty) bool { return t.Name == n })
			switch {
			case i < 0:
				errs = append(errs, fmt.Errorf("%s: allowance_overrides: treaty %s is not in the file (its treaties: %s)", l.Treaties.SourceFile, n, strings.Join(l.Treaties.Names(), ", ")))
				continue
			case out[i].Form == YRT:
				errs = append(errs, fmt.Errorf("%s: allowance_overrides: treaty %s is yrt, which has no allowance", l.Treaties.SourceFile, n))
				continue
			}
			a, read, err := override(l.AllowanceOverrides[n], l.OverridesFile)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: allowance_overrides: treaty %s: %w", l.Treaties.SourceFile, n, err))
				continue
			}
			tables = append(tables, read...)
			c := *out[i]
			c.Allowance = a
			out[i] = &c
		}
		return out
	}
	if len(links) == 1 {
		l := links[0]
		if len(l.AllowanceOverrides) == 0 {
			return l.Treaties, nil
		}
		ts := *l.Treaties
		ts.Treaties = own(l)
		if err := errors.Join(errs...); err != nil {
			return nil, err
		}
		slices.Sort(tables)
		ts.OverrideTables = slices.Compact(tables)
		return &ts, nil
	}
	out := &Treaties{}
	from := map[string]string{}
	var files, shas []string
	for _, l := range links {
		out.Joined = append(out.Joined, l.Treaties)
		files = append(files, l.Treaties.SourceFile)
		shas = append(shas, l.Treaties.SourceSHA256)
		out.SourceFiles = append(out.SourceFiles, l.Treaties.SourceFiles...)
		for _, t := range own(l) {
			if f, ok := from[t.Name]; ok {
				errs = append(errs, fmt.Errorf("treaty %s is in both %s and %s: a line's treaties need names unique across its files", t.Name, f, l.Treaties.SourceFile))
				continue
			}
			from[t.Name] = l.Treaties.SourceFile
			c := *t
			out.Treaties = append(out.Treaties, &c)
		}
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	slices.Sort(tables)
	out.OverrideTables = slices.Compact(tables)
	out.SourceFile = strings.Join(files, "; ")
	sum := sha256.Sum256([]byte(strings.Join(shas, "\n")))
	out.SourceSHA256 = hex.EncodeToString(sum[:])
	out.retentionDefaults()
	return out, nil
}

// Deals lists the deal names of the line's treaties, in treaty order, each
// once.
func (ts *Treaties) Deals() []string {
	var out []string
	for _, t := range ts.Treaties {
		if t.Deal != "" && !slices.Contains(out, t.Deal) {
			out = append(out, t.Deal)
		}
	}
	return out
}

// label reads a deal or reinsurer name: plain text on one line, up to
// MaxLabel characters, not blank.
func label(key, v string) (string, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "", fmt.Errorf("%s is blank (give a name, or leave the key out)", key)
	case utf8.RuneCountInString(v) > MaxLabel:
		return "", fmt.Errorf("%s %q is longer than %d characters", key, v, MaxLabel)
	case strings.ContainsAny(v, "\r\n"):
		return "", fmt.Errorf("%s %q must be on one line", key, v)
	}
	return v, nil
}

// retentionDefaults sets the retention basis of each YRT treaty with an
// edge (Layered) that applies to the retained NAR beside a coinsurance or modco
// treaty and gives none: constant, so that the cedant keeps the retention
// (with a share fixed at the start it keeps (1 − the coinsurance share) ×
// the face × R / face, less than R). One that gives proportional keeps it,
// with a warning.
func (ts *Treaties) retentionDefaults() {
	ceding := slices.ContainsFunc(ts.Treaties, (*Treaty).Ceding)
	for _, t := range ts.Treaties {
		t.besideCeding = ceding
		if t.Form != YRT || !t.Layered() || !t.AppliesToRetained || !ceding {
			continue
		}
		switch {
		case !t.RetentionBasisSet:
			t.RetentionBasis = RetentionConstant
		case t.RetentionBasis == RetentionProportional:
			ts.Warnings = append(ts.Warnings, fmt.Sprintf("treaty %s: retention_basis proportional with applies_to_retained beside coinsurance or modco "+
				"holds the retention as a share of the face fixed at the projection start, so the cedant keeps less than the retention of %v "+
				"(constant, the default here, keeps it)", t.Name, t.Lower()))
		}
	}
}

// FaceWarnings are the warnings for a line whose death benefit can differ
// from the face (a face pattern, growth or a decreasing schedule, a graded
// benefit, a return of premium, an account value product's death benefit):
// a YRT treaty with an edge given retention_basis proportional keeps its
// share fixed at the projection start's face, so it keeps ceding once the
// death benefit is below the retention and cedes too little once it
// grows. Given no retention_basis, such a policy's is constant
// (Treaty.For).
func (ts *Treaties) FaceWarnings() []string {
	var out []string
	for _, t := range ts.Treaties {
		if t.Form == YRT && t.Layered() && t.RetentionBasisSet && t.RetentionBasis == RetentionProportional {
			out = append(out, fmt.Sprintf("treaty %s: retention_basis proportional on a line whose death benefit can differ from the face holds the retention "+
				"as a share of the face at the projection start, fixed: constant, the default here, follows the death benefit", t.Name))
		}
	}
	return out
}

func (tf *treatyFile) build(path string, tables map[string]*assumptions.SelectUltimateTable) (*Treaty, error) {
	var errs []error
	add := func(err error) { errs = append(errs, err) }
	t := &Treaty{}
	if tf.Name == nil {
		add(yamlx.Missing("name"))
	} else if t.Name = strings.TrimSpace(*tf.Name); !treatyName.MatchString(t.Name) {
		add(fmt.Errorf("name %q may use only letters, digits, _ and -", t.Name))
	}
	if tf.Reinsurer != nil {
		var err error
		if t.Reinsurer, err = label(reinsurerKey, *tf.Reinsurer); err != nil {
			add(err)
		}
	}
	for _, h := range []struct {
		key string
		set bool
	}{{"experience_refund", tf.ExperienceRefund != nil}, {"counterparty_haircut", tf.CounterpartyHaircut != nil},
		{"expense_charges", tf.ExpenseCharges != nil}, {"new_business_only", tf.NewBusinessOnly != nil}} {
		if h.set {
			add(fmt.Errorf("%s is not yet supported", h.key))
		}
	}
	t.AppliesTo = ScopeAll
	if tf.AppliesTo != nil {
		if v, err := yamlx.Choice("applies_to", *tf.AppliesTo, string(ScopeAll), string(ScopeInforceOnly), string(ScopeNewBusinessOnly)); err != nil {
			add(err)
		} else {
			t.AppliesTo = Scope(v)
		}
	}
	if tf.Form == nil {
		add(yamlx.Missing("form", "coinsurance, modco or yrt"))
		return nil, errors.Join(errs...)
	}
	form, err := yamlx.Choice("form", *tf.Form, string(Coinsurance), string(Modco), string(YRT))
	if err != nil {
		add(err)
		return nil, errors.Join(errs...)
	}
	t.Form = Form(form)
	// Keys of another form.
	notTaken := func(key string, set bool) {
		if set {
			add(fmt.Errorf("%s does not take %s", t.Form, key))
		}
	}
	notTaken(allowanceKey, t.Form == YRT && tf.Allowance != nil)
	notTaken(modcoRateKey, t.Form != Modco && tf.ModcoRate != nil)
	notTaken(ratesKey, t.Form != YRT && tf.Rates != nil)
	notTaken(narBasisKey, t.Form != YRT && tf.NARBasis != nil)
	notTaken(perPolicyAnnualKey, t.Form != YRT && tf.PerPolicyAnnual != nil)
	notTaken(retainedKey, t.Form != YRT && tf.AppliesToRetained != nil)
	notTaken(ratesNotGuaranteedKey, t.Form != YRT && tf.RatesNotGuaranteed != nil)

	// The layer: a share (quota_share) of the band from excess_of_retention
	// to layer_limit. Without an edge the quota share is required, of the
	// whole policy; with one it defaults to all of the layer.
	if tf.QuotaShare != nil {
		t.QuotaShare, t.QuotaShareSet = tf.QuotaShare.Named(quotaKey), true
		for _, err := range assumptions.Check(&t.QuotaShare, quotaKey, yamlx.Unit) {
			add(err)
		}
	}
	if tf.ExcessOfRetention != nil {
		if err := yamlx.NonNegative(excessKey, *tf.ExcessOfRetention); err != nil {
			add(err)
		}
		r := *tf.ExcessOfRetention
		t.ExcessOfRetention = &r
	}
	if tf.LayerLimit != nil {
		if u := *tf.LayerLimit; u <= t.Lower() {
			err := fmt.Errorf("%s (%s) must be greater than %s (%s): it is the top of the layer", layerLimitKey,
				strconv.FormatFloat(u, 'f', -1, 64), excessKey, strconv.FormatFloat(t.Lower(), 'f', -1, 64))
			if u <= 0 { // no top of any layer, whatever the retention
				err = yamlx.Worded(err.Error(), &yamlx.ValueError{Key: layerLimitKey, Value: u, Rule: "must be greater than 0"})
			}
			add(err)
		}
		u := *tf.LayerLimit
		t.LayerLimit = &u
	}
	if tf.QuotaShare == nil && !t.Layered() {
		add(yamlx.Missing(quotaKey, "or "+excessKey+" or "+layerLimitKey))
	}
	t.RetentionBasis = RetentionProportional
	if tf.RetentionBasis != nil {
		v, err := yamlx.Choice(retentionBasisKey, *tf.RetentionBasis, string(RetentionProportional), string(RetentionConstant))
		switch b := RetentionBasis(v); {
		case tf.ExcessOfRetention == nil && tf.LayerLimit == nil:
			add(fmt.Errorf("%s needs %s or %s", retentionBasisKey, excessKey, layerLimitKey))
		case err != nil:
			add(err)
		case b == RetentionConstant && t.Form != YRT:
			add(fmt.Errorf("%s constant is for yrt (a constant retention of the net amount at risk), not %s", retentionBasisKey, t.Form))
		default:
			t.RetentionBasis, t.RetentionBasisSet = b, true
		}
	}
	if tf.AppliesToRetained != nil {
		t.AppliesToRetained = *tf.AppliesToRetained
	}
	if tf.RatesNotGuaranteed != nil {
		t.NonGuaranteedRates = *tf.RatesNotGuaranteed
	}
	if tf.Recapture != nil {
		t.RecaptureAfterPolicyYear = *tf.Recapture
		if err := yamlx.AtLeastInt(recaptureKey, *tf.Recapture, 1); err != nil {
			add(yamlx.Hint(err, "leave it out for no recapture"))
		}
	}
	if tf.RecaptureDate != nil {
		if tf.Recapture != nil {
			add(fmt.Errorf("give %s or %s, not both", recaptureKey, recaptureDateKey))
		}
		if d, err := yamlx.ParseDate(*tf.RecaptureDate); err != nil {
			add(fmt.Errorf("%s %q must be a date YYYY-MM-DD", recaptureDateKey, *tf.RecaptureDate))
		} else {
			t.RecaptureDate = d
		}
	}
	if tf.RecaptureFee != nil {
		t.RecaptureFee = *tf.RecaptureFee
		if err := yamlx.NonNegative(recaptureFeeKey, t.RecaptureFee); err != nil {
			add(err)
		}
	}
	if tf.RecaptureFeePct != nil {
		t.RecaptureFeePct = *tf.RecaptureFeePct
		if err := yamlx.NonNegative(recaptureFeePctKey, t.RecaptureFeePct); err != nil {
			add(err)
		}
	}
	if tf.RecaptureFee != nil && tf.RecaptureFeePct != nil {
		add(fmt.Errorf("give %s or %s, not both", recaptureFeeKey, recaptureFeePctKey))
	}
	if tf.Effective != nil {
		switch v := strings.TrimSpace(*tf.Effective); v {
		case EffectiveValuationDate:
			t.Effective = &Effective{ValuationDate: true}
		default:
			if d, err := yamlx.ParseDate(v); err != nil {
				add(fmt.Errorf("%s %q must be valuation_date or a date YYYY-MM-DD", effectiveKey, *tf.Effective))
			} else {
				t.Effective = &Effective{Date: d}
			}
		}
	}
	if e := t.Effective; e != nil && !e.ValuationDate && !t.RecaptureDate.IsZero() && !t.RecaptureDate.After(e.Date) {
		add(fmt.Errorf("the recapture date %s is not after the date it takes effect, %s: the treaty would never cede", t.RecaptureDate.Format(yamlx.DateLayout), e.Date.Format(yamlx.DateLayout)))
	}
	if tf.Commission != nil {
		t.InitialCedingCommission = *tf.Commission
		if err := yamlx.NonNegative(commissionKey, t.InitialCedingCommission); err != nil {
			add(err)
		}
	}
	if tf.CommissionPct != nil {
		t.InitialCedingCommissionPct = *tf.CommissionPct
		if err := yamlx.NonNegative(commissionPctKey, t.InitialCedingCommissionPct); err != nil {
			add(err)
		}
	}
	if tf.Commission != nil && tf.CommissionPct != nil {
		add(fmt.Errorf("give %s or %s, not both", commissionKey, commissionPctKey))
	}
	if (tf.Commission != nil || tf.CommissionPct != nil) && tf.Effective == nil {
		add(fmt.Errorf("a ceding commission at inception needs %s (the date it is paid)", effectiveKey))
	}
	notTaken(commissionKey, t.Form == YRT && tf.Commission != nil)
	notTaken(commissionPctKey, t.Form == YRT && tf.CommissionPct != nil)
	if tf.AppliesToTreatyField != nil {
		t.AppliesToTreatyField = *tf.AppliesToTreatyField
	}

	switch t.Form {
	case Coinsurance, Modco:
		if tf.Allowance == nil {
			add(yamlx.Missing(allowanceKey, "use [] for none"))
		} else {
			t.Allowance = tf.Allowance.Named(allowanceKey)
			for _, a := range t.Allowance.Values() {
				if err := yamlx.NonNegatives(allowanceKey, a); err != nil {
					add(err)
				}
			}
		}
		if t.Form == Modco {
			if tf.ModcoRate == nil {
				add(yamlx.Missing(modcoRateKey, "a fixed annual rate, or {tenor, scalar, spread}"))
			} else if src, err := tf.ModcoRate.build(); err != nil {
				add(fmt.Errorf("%s: %w", modcoRateKey, err))
			} else {
				t.ModcoRate = src
			}
		}
	case YRT:
		t.NARBasis = NARDeathBenefit
		if tf.NARBasis != nil {
			allowed := make([]string, len(NARBases))
			for i, b := range NARBases {
				allowed[i] = string(b)
			}
			if b, err := yamlx.Choice(narBasisKey, *tf.NARBasis, allowed...); err != nil {
				add(err)
			} else {
				t.NARBasis, t.NARBasisSet = NARBasis(b), true
			}
		}
		if tf.PerPolicyAnnual != nil {
			t.PerPolicyAnnual = *tf.PerPolicyAnnual
			if err := yamlx.NonNegative(perPolicyAnnualKey, t.PerPolicyAnnual); err != nil {
				add(err)
			}
		}
		if tf.Rates == nil {
			add(yamlx.Missing(ratesKey, "{table, scalar}"))
		} else {
			rates, err := assumptions.MapVarying(*tf.Rates, ratesKey, func(r yrtRates) (YRTRates, error) {
				return r.build(path, tables)
			})
			if err != nil {
				add(fmt.Errorf("%s: %w", ratesKey, err))
			}
			t.Rates = rates
		}
	}
	return t, errors.Join(errs...)
}

// build reads the rate table (once, however many rules or treaties use it).
func (r yrtRates) build(path string, tables map[string]*assumptions.SelectUltimateTable) (YRTRates, error) {
	var out YRTRates
	var errs []error
	if r.Rate != nil { // one rate in place of the table
		if r.Table != nil {
			errs = append(errs, errors.New("give table or rate, not both"))
		}
		out.Flat, out.Scalar = *r.Rate, 1
		if err := yamlx.NonNegative("rate", out.Flat); err != nil {
			errs = append(errs, err)
		}
		if r.Scalar != nil {
			out.Scalar = *r.Scalar
			if err := yamlx.NonNegative("scalar", out.Scalar); err != nil {
				errs = append(errs, err)
			}
		}
		return out, errors.Join(errs...)
	}
	if r.Table == nil || strings.TrimSpace(string(*r.Table)) == "" {
		errs = append(errs, yamlx.Missing("table", "a select & ultimate CSV of rates per 1,000, relative to this file"))
	} else {
		p := assumptions.TablePath(path, string(*r.Table))
		t, ok := tables[p]
		if !ok {
			var err error
			if t, err = assumptions.LoadCOITableCSV(p); err != nil {
				errs = append(errs, err)
			}
			tables[p] = t
		}
		out.Table = t
	}
	out.Scalar = yamlx.DeclaredValue(&r, "Scalar", r.Scalar) // blank: 1, the table as given
	if err := yamlx.NonNegative("scalar", out.Scalar); err != nil {
		errs = append(errs, err)
	}
	return out, errors.Join(errs...)
}

// Fields lists the in-force fields the treaty's rules read: the policy
// attributes its varies-by rules match on, and treaty when it applies only
// to the records naming it (face, which an excess of retention reads, every
// layout maps).
func (t *Treaty) Fields() []string {
	var out []string
	add := func(fs []string) {
		for _, f := range fs {
			if !slices.Contains(out, f) {
				out = append(out, f)
			}
		}
	}
	add(t.QuotaShare.Attributes())
	add(t.Allowance.Attributes())
	add(t.Rates.Attributes())
	if t.PerPolicy != nil { // the numbers read per policy (UI03)
		add(assumptions.AttributeUsesOf(t.PerPolicy).Names())
	}
	if t.AppliesToTreatyField {
		add([]string{"treaty"})
	}
	return out
}

// FileShape is a zero value of the struct a treaties file decodes into,
// for the GUI's document schema (which reads its yaml tags).
func FileShape() any { return treatiesFile{} }
