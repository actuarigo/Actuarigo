package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"maps"
	"math"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The assumption manager edits a liability assumptions YAML as a form. Every
// key in the file is described once, in assumptionFields; the page builds its
// form from that list, and the server reads and writes the YAML from it.

// Field kinds. The v_ kinds are Varying: one value for every policy, or a
// list of rules by policy characteristics.
const (
	kindText          = "text"   // a string
	kindNumber        = "number" // one number for every policy
	kindVRate         = "v_rate" // a number or a rate source with an optional floor (Floor names it), varying by policy; web/rates.js
	kindPath          = "path"   // one file for every policy, relative to the YAML; may be blank
	kindVNumber       = "v_number"
	kindVVector       = "v_vector"        // rates by policy year (the last repeats)
	kindVVectorEnding = "v_vector_ending" // rates by policy year (0 after the last)
	kindVPath         = "v_path"          // a table file, relative to the YAML
	kindVImprove      = "v_improvement"   // {rate | scale, type, base_year, last_year? | years?}
	kindVART          = "v_art"           // {start_age, rates}
	kindVCashValue    = "v_cash_value"    // {nonforfeiture_minimum | pct_of_face | greatest_of | least_of}
	kindVDeathBenefit = "v_death_benefit" // {face_growth | face_by_policy_year}
	// kindVLimitedDeathBenefit is a limited death benefit (SPEC_L2): none,
	// or {face?, accidental_deaths?, periods: [{to_month?, face_share,
	// premiums_multiple?, pays?}]}, drawn by web/limiteddb.js.
	kindVLimitedDeathBenefit = "v_limited_death_benefit"
	// kindVAgeBands is a share by attained age band, [{to_age, share}, ...,
	// {share}] (the last band open): accidental_death_share.
	kindVAgeBands     = "v_age_bands"
	kindVCrediting    = "v_crediting"     // {guarantee_months, stub, issue, renewal, floor, ceiling, hold_stub}
	kindVMVA          = "v_mva"           // {formula, limit_to_surrender_charge, period_months, renews, market_rate, reference_rate, floor, cap}
	kindVDynamicLapse = "v_dynamic_lapse" // {market_rate, sensitivity, floor, cap}
	kindVModalFactors = "v_modal_factors" // {annual, semiannual, quarterly, monthly}, each optional
	kindVJumpTable    = "v_jump_table"    // [[jump ratio, rate], ...]
	// kindVChoice is one of Options that can vary by policy (premium.mode):
	// drawn by the choice source field (web/varies.js variedInput).
	kindVChoice = "v_choice"
	// kindVItemList is a list of named items, one value for every policy
	// (each item's own parameters may vary): index strategies, riders,
	// secondary guarantees, survival benefits, bonuses, a premium
	// allocation; or a block shown as one field (a GLWB rider).
	kindVItemList = "v_item_list"
	// kindAgeSteps is a step table by age, [{age, value}, ...]: each value
	// from its age (a GLWB's withdrawal share and utilization, web/
	// incomeriders.js).
	kindAgeSteps = "age_steps"
	kindChoice   = "choice"   // one of Options, for every policy
	kindCorridor = "corridor" // gpt, none, or a CSV file relative to the YAML, for every policy
	// kindRateTable is a rate table (assumptions/ratetable.go): a CSV file
	// relative to the YAML, or {file, columns: {header: in-force name}};
	// the table is what varies, so it takes no rules.
	kindRateTable     = "rate_table"
	optionalPLTKeys   = "post_level_term"
	optionalCVKeys    = "cash_values"
	optionalDBKeys    = "death_benefit"
	optionalPremKeys  = "premium"
	fdaKeys           = "account_value"
	optionalMVAKeys   = "account_value.contract.market_value_adjustment"
	optionalDynKeys   = "lapse.dynamic"
	ulKeys            = "universal_life"
	fiaKeys           = "fixed_indexed_annuity"
	optionalFIAAlloc  = "fixed_indexed_annuity.default_premium_allocation"
	optionalDivKeys   = "dividends"
	optionalDivIAKeys = "dividends.interest_adjustment"
	optionalSGKeys    = "universal_life.secondary_guarantees"
	endowmentKeys     = "endowment"
	iswlKeys          = "interest_sensitive_whole_life"
	optionalLoanKeys  = "policy_loans"
	optionalCBKeys    = "commissions.chargebacks"
	optionalToward    = "mortality.toward"
	optionalISWLMVA   = "interest_sensitive_whole_life.market_value_adjustment"
)

// names is a loader's typed enum constants as a choice's options, so the
// GUI's list is the loader's values, not a copy of their text.
func names[T ~string](values ...T) []string {
	out := make([]string, len(values))
	for i, v := range values {
		out[i] = string(v)
	}
	return out
}

// shockFormula shows the shock lapse per jump ratio and its cap only while
// no shock lapse table is given: the loader takes one or the other.
var shockFormula = &dependsOn{Key: "post_level_term.shock_lapse_by_jump_ratio", Values: []string{""}}

type assumptionField struct {
	Key     string `json:"key"` // dotted YAML path
	Section string `json:"section"`
	Label   string `json:"label"`
	Help    string `json:"help"`
	// Terms are more words the searches find the field by (rail search,
	// magnifier), not shown.
	Terms string `json:"terms,omitempty"`
	// Example is a worked example of the value, behind the help's i
	// button: one sentence (a treaty's keys).
	Example string `json:"example,omitempty"`
	Kind    string `json:"kind"`
	// WholeScalar marks an integer that can also be read per policy.
	WholeScalar bool `json:"whole_scalar,omitempty"`
	// ExactInteger carries a signed 64-bit integer as text on the page.
	ExactInteger bool   `json:"exact_integer,omitempty"`
	Unit         string `json:"unit,omitempty"` // shown beside number inputs
	// Rate marks a rate or share, typed as a decimal with its percent
	// echo; Share a share of something (a value above 1 gets a hint).
	// Both are read from Unit (rateUnit, schema.go), never set by hand.
	Rate  bool `json:"rate,omitempty"`
	Share bool `json:"share,omitempty"`
	// Defaulted keys may be left out of the file, which means Default. The
	// form always shows them, filled with Default when the file has none.
	Defaulted bool `json:"defaulted,omitempty"`
	// BlankWrites is the value a blank (Default, a blank rule) is written
	// as while the field shows (its DependsOn holds): its declared blank
	// meaning (BlankDefault), for a key the loader needs given there, where
	// leaving it out would leave a file that does not load
	// (blankwrites.go).
	BlankWrites any    `json:"-"`
	Group       string `json:"group,omitempty"`     // optional block the key belongs to
	VecStart    int    `json:"vec_start,omitempty"` // policy year of a vector's first element
	// First is the value "+ year" adds to an empty vector: 1 for a
	// multiplier or scale (TestVectorFirstValues), else 0 (left out).
	First any `json:"first,omitempty"`
	// VecLabel names a vector's cells ("projection year 1"), from its key
	// (vecLabels).
	VecLabel string   `json:"vec_label,omitempty"`
	Options  []string `json:"options,omitempty"` // allowed values of a choice
	// Choices, when set, name and group the Options for the picker (the
	// product type); the value saved is still the option.
	Choices []productTypeInfo `json:"choices,omitempty"`
	// Inforce is the in-force field a key stands in for when given
	// (premium.mode's premium_mode): the key left out is that field, the
	// choice source field's In-force.
	Inforce string `json:"inforce,omitempty"`
	Default any    `json:"default"` // value for a new or re-enabled key
	// Placeholder is an empty input's gray text, in place of the default.
	Placeholder string `json:"placeholder,omitempty"`
	// Products are the product types (projection.ProductTypes) the
	// assumption applies to; empty means every product. Filled from the
	// feature table (productsTaking), never by hand. For other products the
	// form hides the key and writes its Default (a key in an optional block
	// is left out), so Default must suit every product it is hidden for.
	Products []string `json:"products,omitempty"`
	// Blank is the key's blank meaning, in words: what the run does when
	// the file leaves it out (the project rules, "Nothing is required"). Declared
	// once, here, as the loader honors it; the page shows it (form.js) and
	// pending note UI02_blank_values lists it. "" for a key whose blank
	// is its Default (Defaulted) or plainly none.
	Blank        string              `json:"blank,omitempty"`
	BlankDefault *yamlx.BlankDefault `json:"blank_default,omitempty"`
	// PartBlanks are, for a block drawn whole, what the run uses for each
	// choice inside it that the file leaves out, by its key: the loader's own
	// declaration (mvaPartBlanks), which the page marks. Unlike Default,
	// which is what the block starts from when switched on.
	PartBlanks map[string]any `json:"part_blanks,omitempty"`
	// Fill marks a key of a block a product always has (account_value for
	// an FDA) that its page starts at Default when the file leaves it out
	// (fillBlocks): a starting value, never a required input.
	Fill bool `json:"-"`
	// Parts marks a block whose settings an every-product file gives one by
	// one (partKinds): opened there, its page starts with nothing filled in,
	// as a setting not typed is each product's own.
	Parts bool `json:"parts,omitempty"`
	// Merges marks a block or rate an every-product file gives by its
	// settings (partKinds): there a setting not typed is each product's own.
	Merges bool `json:"merges,omitempty"`
	// Prefill: a new list item starts with this key filled (a list item's
	// key in another file kind's schema, meta.Prefill): a starting value,
	// never a required input.
	Prefill bool `json:"prefill,omitempty"`
	// PrefillWith are the options a Prefill choice starts on, the first
	// the page offers (none offered: its first option): an expense
	// item's base per policy; a commission item's premium, else premium
	// up to target (a UL or IUL, which has no commission on premium).
	PrefillWith []string `json:"prefill_with,omitempty"`
	// Legacy marks a key the form draws only while the file sets it to
	// something other than its default: an older key, a key the loader
	// refuses, or a choice with one option. The loader still reads it,
	// and the page shows one banner when a file sets one.
	Legacy bool `json:"legacy,omitempty"`
	// OmitDefault: the file leaves the key out while it holds its default.
	// With Legacy, a key the loader accepts only at its none value, so
	// older files load (reduced paid-up's, NoReducedPaidUp): the page never
	// writes it and lists it under Also set in the file (retiredKeys).
	// Without, a key drawn on its page whose blank writes nothing (the
	// guaranteed renewable term scale).
	OmitDefault bool `json:"-"`
	// AbsOutside writes a path outside the document's folder absolute (a
	// line's in-force file picked in Downloads), not as ../.. from it.
	AbsOutside bool `json:"-"`
	// ListPaths are the keys inside each item of a list field
	// (kindVItemList) whose values are files, for
	// assumptions.PathKeys.
	ListPaths []string `json:"-"`
	// Method is the dividends.method a dividends key applies to (scale or
	// reversionary_bonus); empty for every method. A file of the other
	// method neither defaults nor writes it: the loader rejects one
	// method's keys under the other.
	Method string `json:"method,omitempty"`
	// List writes a text field as a YAML list of its comma-separated words
	// (terminal_bonus.on): the form shows and edits it as text.
	List bool `json:"-"`
	// Floor names a kindVRate field's floor, drawn as a part of its own
	// (dividends.accumulation_rate's floor: the guaranteed minimum); nil
	// for a rate without one.
	Floor *fieldPart `json:"floor,omitempty"`
	// EmptyList lets a list field (kindVItemList) be saved empty, as
	// []: for a list that may have no items (an endowment's survival
	// benefits; riders and secondary guarantees switched on with none
	// yet). Without it an empty list is refused, so a save cannot quietly
	// drop a line's FIA strategies.
	EmptyList bool `json:"-"`
	// OmitEmpty leaves a vector out of the file when it is empty, for one
	// whose key, even as [], switches on what it belongs to (the UL load
	// split at target).
	OmitEmpty bool `json:"-"`
	// NoRecord marks a number assumption (kindVNumber) the loader takes as
	// one number for the whole line, never read per record from the
	// in-force file ({from_inforce: a}): the page offers no From the
	// in-force file view for it (TestNoRecordFields finds them).
	NoRecord bool `json:"no_record,omitempty"`
	// NoDefault marks a key the engine has no default for wherever the
	// page draws it (the collateral's rate on standard loans, which only
	// account value products take): its source menu offers no Default,
	// since a blank would not run (loancollateral.go refuses the save).
	NoDefault bool `json:"no_default,omitempty"`

	// The form's schema (schema.go); placeField fills them by rule when a
	// field leaves them out.
	Name    string            `json:"name"`              // plain words, as the form shows it; Label is the short label
	Names   map[string]string `json:"names,omitempty"`   // a different name for some products
	Feature string            `json:"feature,omitempty"` // the feature (features) that owns it; "" always on
	// HeldWith are the keys of a list's item that give this number its
	// meaning (assumptions.ItemKeys): a sensitivity holds them together.
	HeldWith  []string   `json:"held_with,omitempty"`
	DependsOn *dependsOn `json:"depends_on,omitempty"` // shown only while another field has a value
	Composite string     `json:"composite,omitempty"`  // the decrement it is part of
	Role      string     `json:"role,omitempty"`       // its role there: base, scale, additive or shape
	// Section, Block and Order are where the fallback layout
	// (layout_fallback.go) places the field: its section, the sub-heading
	// it sits under there (Credited rate, Surrender charges, ...; "" for
	// none), and its place: by section, then pageOrder, then here.
	Order int    `json:"order"`
	Block string `json:"block_heading,omitempty"`
	// IsBlock: the field is drawn as a block of its own, its name above
	// and its rows under it (markBlocks: a composite kind, a list or block
	// of items). A layout item with a widget says so itself.
	IsBlock bool `json:"block,omitempty"`
	// Described: the field's value has a read-back (describers): a list's
	// items show its summary in their collapsed rows and its sentence at
	// the bottom of the open row.
	Described bool `json:"described,omitempty"`
	// Pick is the checklist entry (picks) that shows the field: the
	// Expenses and commissions section asks which kinds a product has and
	// shows the ticked ones only.
	Pick string `json:"pick,omitempty"`
	// Item is the schema of each item of a list (Shape list) or of a block
	// (Shape block), keyed relative to the item (documents.go).
	Item  []assumptionField `json:"item,omitempty"`
	Shape string            `json:"shape,omitempty"`
	// Operator marks a number key (a number, a varies-by number or a list
	// of numbers: assumptions.NumericKeys) that a file over a base may
	// scale or add to ({times: x}, {plus: x}) instead of replacing.
	Operator bool `json:"operator,omitempty"`
	// OperatorBase marks one of them an operator is refused on where the
	// base gives no value (assumptions.NumericKey.NeedsBase).
	OperatorBase bool `json:"operator_base,omitempty"`
	// Rules is the subject a varies-by field's rules match: "" for
	// policies (ruleDims), holdingRules for asset holdings
	// (holdingRuleDims; assumptions.HoldingRules).
	Rules string `json:"rules,omitempty"`
	// Indexes are what an input read over time can read its table along
	// (policy_year, attained_age, ...), as its loader field declares them
	// (assumptions.FieldIndexes, OverTimeKeys): never set by hand, so the
	// page offers only what the engine reads. Empty for an input read
	// once per policy.
	Indexes []string `json:"indexes,omitempty"`
	// TableShape is the shape of the table a path key names, from its
	// row's meta.Table (tableSpread): the key is the standard source
	// field on Table on any page, and its table page reads and writes the
	// table in that shape (spreadtable.go).
	TableShape string `json:"table_shape,omitempty"`
	// IsTable: the file a path key names is a table, copied into the model
	// when it is picked outside it (tablePick), never a holdings, in-force
	// or scenario file.
	IsTable bool `json:"is_table,omitempty"`
	// NoFlatRate: the table file key's loader takes no number in place of
	// its file (assumptions.StandardInput.FlatRate false: the bonus cash
	// value table), read from the loader, never set by hand. Its source
	// menus offer no Value, in the field, a rule's row or a code's table,
	// and a save writing one is refused before the file is written
	// (flatRateRefusal, tableonly.go).
	NoFlatRate bool `json:"no_flat_rate,omitempty"`
	// NoTablePage: the field's value is a block of parts or a list of items
	// (assumptions.BlockKeys, read from the loader's types, never set by
	// hand; a document's list), so no one table stands for it: the page
	// offers neither the arrow to its table page nor New table… on it, or
	// on a part that has no page of its own (web/form.js tablePlace). A
	// block with an inline table form of its own (an ART scale) keeps its.
	NoTablePage bool `json:"no_table_page,omitempty"`
	// TableKind is the kind of table (yamlx.TableKinds) the field's table
	// input takes, where it declares one (CL4a): the table browser lists
	// that kind first. It never hides a table or refuses one, and a run
	// never reads it.
	TableKind string `json:"table_kind,omitempty"`
	// ValueOnly: a number a sensitivity sets by value, never scaled or
	// added to (the prudent-estimate mortality's credibility and policy
	// years, UP1b): its row offers Base and Value, no Scale or Add, though
	// the loader reads it as a number (Operator off).
	ValueOnly bool `json:"value_only,omitempty"`
}

// fieldOp is an operator a file over a base sets on a number field (16b):
// Op is times or plus.
type fieldOp struct {
	Op      string  `json:"op"`
	Operand float64 `json:"operand"`
}

// text is the operator as the file writes it: {times: 1.2}.
func (o fieldOp) text() string { return "{" + o.Op + ": " + fmtNum(o.Operand) + "}" }

// checkOps checks a request's operators: times or plus, on number fields.
func checkOps(ops map[string]fieldOp) error {
	var errs []error
	for k, o := range ops {
		f, ok := fieldByKey(k)
		switch {
		case !ok || !f.Operator:
			errs = append(errs, fmt.Errorf("%s: times/plus apply to numbers", k))
		case o.Op != yamlx.TimesKey && o.Op != yamlx.PlusKey:
			errs = append(errs, fmt.Errorf("%s: the operator is times or plus, not %q", k, o.Op))
		case math.IsNaN(o.Operand) || math.IsInf(o.Operand, 0):
			errs = append(errs, fmt.Errorf("%s: the operand must be a finite number", k))
		}
	}
	return errors.Join(errs...)
}

// fieldByKey is the assumption field at a key.
func fieldByKey(key string) (assumptionField, bool) {
	for _, f := range assumptionFields {
		if f.Key == key {
			return f, true
		}
	}
	return assumptionField{}, false
}

// ownOperators are the operators a file's own keys (own, as decoded) set
// on number fields.
func ownOperators(own map[string]any) map[string]fieldOp {
	out := map[string]fieldOp{}
	for _, f := range assumptionFields {
		if !f.Operator {
			continue
		}
		v, ok := lookup(own, f.Key)
		m, isMap := v.(map[string]any)
		if !ok || !isMap || len(m) != 1 {
			continue
		}
		for k, x := range m {
			n, err := num(x)
			if (k == yamlx.TimesKey || k == yamlx.PlusKey) && err == nil {
				out[f.Key] = fieldOp{Op: k, Operand: n}
			}
		}
	}
	return out
}

// Which products an assumption applies to comes from the feature table in
// projection/products.go (projection.KeyBlock, projection.ProductsTaking), so
// a product added to the engine shows the right assumptions here without a
// GUI edit.

// fieldBlock is the feature table block or key an assumption belongs to
// ("" when every product takes it).
func fieldBlock(key string) string { return projection.KeyBlock(key) }

// productsTaking lists the product types that take an assumption block or
// key of the feature table; nil (every product) for "".
func productsTaking(block string) []string {
	if block == "" {
		return nil
	}
	return projection.ProductsTaking(block)
}

func init() {
	numeric, needsBase := map[string]bool{}, map[string]bool{}
	for _, k := range assumptions.NumericKeys() {
		numeric[k.Key], needsBase[k.Key] = true, k.NeedsBase
	}
	overTime, blocks := assumptions.OverTimeKeys(), assumptions.BlockKeys()
	for i := range assumptionFields {
		f := &assumptionFields[i]
		_, form := dedicatedListOf(f.Key, f.Kind)
		f.NoTablePage = blocks[f.Key] && form == "" && f.Kind != kindRateTable && f.Kind != kindVNumber
		if b, ok := assumptions.NumericBlank(f.Key); ok {
			f.BlankDefault = &b
			if b.Class != yamlx.Multiplicative && f.Blank != "" {
				// Keep the established contextual read-back while exposing
				// the declaration on the standard source field.
				b.Value, b.Help = f.Blank, ""
			}
			if b.Class == yamlx.Multiplicative {
				f.Blank = b.Readback()
				if x, ok := b.Number(); ok {
					f.First = x
				}
			}
		}
		assumptionFields[i].Products = productsTaking(fieldBlock(assumptionFields[i].Key))
		assumptionFields[i].Operator = numeric[assumptionFields[i].Key] && !assumptionFields[i].ValueOnly
		assumptionFields[i].OperatorBase = assumptionFields[i].Operator && needsBase[assumptionFields[i].Key]
		assumptionFields[i].Indexes = overTime[assumptionFields[i].Key]
		// Every file an assumptions file names is a table.
		f.Parts, f.Merges = mapKinds[f.Kind] && partKinds[f.Kind], partKinds[f.Kind]
		assumptionFields[i].IsTable = f.Kind == kindPath || f.Kind == kindVPath
		if si, ok := assumptions.StandardInputOf(f.Key); ok && f.Kind == kindVPath {
			f.NoFlatRate = !si.FlatRate
		}
	}
}

// calendarYear is a map key that is a calendar year.
var calendarYear = regexp.MustCompile(`^[0-9]{4}$`)

// products is the GUI's one list of product types (projection.ProductTypes,
// a test keeps them in step): each one's name, its group in the picker and a
// line saying what it is, in the order the picker shows them. The engine's
// ids are what the files hold (product: fda).
var products = []productTypeInfo{
	{projection.ProductTerm, projection.ProductLabel(projection.ProductTerm), "Life insurance", "Level or decreasing cover for a fixed term, with optional post-level-term lapses and premiums."},
	{projection.ProductWholeLife, projection.ProductLabel(projection.ProductWholeLife), "Life insurance", "Permanent cover on level premiums, with cash values, extended term and dividends on participating business."},
	{projection.ProductPreneed, projection.ProductLabel(projection.ProductPreneed), "Life insurance", "Small whole life sold to fund a funeral, single or limited pay, with graded death benefits and a growing face."},
	{projection.ProductEndowment, projection.ProductLabel(projection.ProductEndowment), "Life insurance", "Cover for a term with a benefit paid on survival to maturity, money-back and pure endowments included."},
	{projection.ProductUL, projection.ProductLabel(projection.ProductUL), "Interest-sensitive life", "Flexible premium life on an account value, with monthly cost of insurance and charges, crediting, surrender charges and secondary guarantees."},
	{projection.ProductIUL, projection.ProductLabel(projection.ProductIUL), "Interest-sensitive life", "Universal life whose account value is credited through index strategies, with caps, floors and participation rates."},
	{projection.ProductISWL, projection.ProductLabel(projection.ProductISWL), "Interest-sensitive life", "Whole life on an account value credited at a declared rate, with excess interest converted to an increased sum assured."},
	{projection.ProductFDA, projection.ProductLabel(projection.ProductFDA), "Annuities", "Single or flexible premium deferred annuity crediting a declared rate, with surrender charges, market value adjustments and free withdrawals."},
	{projection.ProductFIA, projection.ProductLabel(projection.ProductFIA), "Annuities", "Deferred annuity credited through index strategies, with caps, participation rates and spreads, and an optional lifetime withdrawal benefit."},
	{projection.ProductSPIA, projection.ProductLabel(projection.ProductSPIA), "Annuities", "Immediate or deferred income annuity paying for life or a period certain, with joint lives, refunds and cost-of-living increases."},
}

type productTypeInfo struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Group       string `json:"group"`
	Description string `json:"description"`
}

// productTypeList is the product types in the picker's order.
func productTypeList() []productTypeInfo { return products }

// productIDs are the product types' ids in the picker's order.
func productIDs() []string {
	out := make([]string, len(products))
	for i, p := range products {
		out[i] = p.ID
	}
	return out
}

var monthlyMethods = []string{"exponential", "udd"}

// assumptionFields lists every key of a liability assumptions file, in the
// order they are written. On the page, sections appear in the order of
// their first field, and a section's fields in this order.
var assumptionFields = slices.Concat(baseFields,
	fdaFields[:1], accountValueCore(fdaKeys, "Fixed deferred annuity"), fdaFields[1:],
	accountValueCore(ulKeys, "Universal life"), ulFields, fiaFields, dividendFields, endowmentFields, iswlFields, iulFields, riderFields, loanFields)

// loanStandard shows the collateral's rate only for standard loans: a
// participating loan has no collateral account.
var loanStandard = &dependsOn{Key: "policy_loans.type", Values: []string{assumptions.LoanStandard}}

// loanFields are the policy_loans block's keys (whole life, preneed,
// endowment, ul, iul and iswl). charged_rate is a specified rate or a
// variable one, a tenor of the interest rate scenario ({tenor: 5y, ...}).
// The collateral's rate has no default: a file that leaves it out (whole
// life, preneed and endowment refuse it, a participating loan takes none,
// or the rate is given by policy year) is saved without it.
var loanFields = []assumptionField{
	{Key: "policy_loans.utilization_by_policy_year", Section: "Policy loans", Label: "Loan utilization by policy year", Legacy: true, OmitDefault: true, Kind: kindVVector, Group: optionalLoanKeys, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "New loans are not modeled: the loader accepts this only left out or all zeros. Only each policy's balance at the valuation date is projected."},
	{Key: "policy_loans.max_loan_pct_of_available", Section: "Policy loans", Label: "Maximum loan", Legacy: true, OmitDefault: true, Kind: kindVNumber, Group: optionalLoanKeys, Defaulted: true, Default: assumptions.DefaultMaxLoanPct, Unit: "share of available value",
		Help: "New loans are not modeled, so the loader refuses this key: remove it."},
	{Key: "policy_loans.type", Section: "Policy loans", Label: "Loan type", Kind: kindChoice, Group: optionalLoanKeys,
		Options: assumptions.LoanTypeValues, Defaulted: true, Default: assumptions.LoanTypeValues[0],
		Help: "'standard': the loaned value moves to a fixed collateral account. 'participating': it stays in the account value and keeps earning its credited rate or index credits, so the loan's net cost is the rate charged less what it earns."},
	{Key: "policy_loans.charged_rate", Blank: "each policy's own loan rate from the in-force file, 0% where it has none", Section: "Policy loans", Label: "Loan rate", Kind: kindVRate, Group: optionalLoanKeys, Default: 0.06, Unit: "annual",
		Help: "Annual effective rate charged on the loan balance and added to it, the same every year. A record's own loan rate replaces it. Blank: each policy's own loan rate from the in-force file, 0% where it has none."},
	{Key: "policy_loans.charged_rate_by_policy_year", Section: "Policy loans", Label: "Loan rate charged by policy year", Legacy: true, OmitDefault: true, Kind: kindVector, Group: optionalLoanKeys, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Loan rates are constant: the loader reads this only when every value is equal, as the one rate. Give the loan rate instead."},
	{Key: "policy_loans.credited_rate_on_collateral", Section: "Policy loans", Label: "Collateral earns", Kind: kindVNumber, Group: optionalLoanKeys, Default: 0.04, Unit: "annual",
		DependsOn: loanStandard, NoDefault: true,
		Help: "Annual effective rate credited on the loaned part of the account value (the collateral account), the same every year, for standard loans on universal life, indexed universal life and interest-sensitive whole life."},
	{Key: "policy_loans.credited_rate_on_collateral_by_policy_year", Section: "Policy loans", Label: "Rate credited on the collateral by policy year", Legacy: true, OmitDefault: true, Kind: kindVector, Group: optionalLoanKeys, VecStart: 1, Defaulted: true, Default: []any{},
		DependsOn: loanStandard,
		Help:      "Loan rates are constant: the loader reads this only when every value is equal, as the one rate. Give the rate the collateral earns instead."},
	{Key: "policy_loans.interest", Section: "Policy loans", Label: "Loan interest", Legacy: true, Kind: kindChoice, Group: optionalLoanKeys,
		Options: assumptions.LoanInterestValues, Defaulted: true, Default: assumptions.LoanInterestValues[0],
		Help: "'capitalized': interest is added to the loan balance."},
	{Key: "policy_loans.loan_basis", Section: "Policy loans", Label: "Loan basis", Kind: kindChoice, Group: optionalLoanKeys,
		Options: assumptions.LoanBasisValues, Defaulted: true, Default: assumptions.LoanBasisValues[0],
		Help: "The value loans are a share of and are capped by. 'cash value': on account value products, the account value less the surrender charge. 'account value': account value products only. Paid-up additions, accumulations and an increased sum assured add their cash value."},
	{Key: "policy_loans.collateral_from", Section: "Policy loans", Label: "Loan collateral taken from", Kind: kindChoice, Group: optionalLoanKeys,
		Options: names(assumptions.ChargeFixedFirst, assumptions.ChargeProRata), DependsOn: loanStandard,
		Help: "Indexed universal life, standard loans: which strategies each new loan and the loan interest added to the collateral come from. 'fixed first': the fixed strategies until they run out, then pro rata. 'pro rata': every strategy in proportion to its value after the month's deductions. Blank: as the charge source."},
	{Key: "policy_loans.overloan_lapse", Section: "Policy loans", Label: "Overloan lapse", Kind: kindBool, Group: optionalLoanKeys,
		Defaulted: true, Default: true,
		Help: "Yes: a policy lapses in the month its loan balance reaches the available value, settled against its cash value, any excess written off; never while a secondary guarantee holds it. On account value products the test is before surrender charges. No: it stays in force."},
	{Key: "policy_loans.repay_from_survival_benefits", Section: "Policy loans", Label: "Repay from survival benefits", Kind: kindBool, Group: optionalLoanKeys,
		Defaulted: true, Default: true,
		Help: "Yes: an endowment's survival benefit repays the loan balance, with interest, up to the benefit, and the policyholder is paid the rest. No: survival benefits are paid in full and the balance stays."},
	{Key: "policy_loans.repayment", Section: "Policy loans", Label: "Repayment", Legacy: true, Kind: kindChoice, Group: optionalLoanKeys,
		Options: assumptions.LoanRepaymentValues, Defaulted: true, Default: assumptions.LoanRepaymentValues[0],
		Help: "'none': loans are never repaid. The balance is settled against the death benefit or cash value when the policy leaves."},
	{Key: "policy_loans.automatic_premium_loan", Section: "Policy loans", Label: "Automatic premium loan", Legacy: true, Kind: kindChoice, Group: optionalLoanKeys,
		Options: []string{"false"}, Defaulted: true, Default: "false",
		Help: "Not available in Actuarigo: a premium not paid is not loaned."},
	{Key: "policy_loans.direct_recognition", Section: "Policy loans", Label: "Direct recognition", Legacy: true, Kind: kindChoice, Group: optionalLoanKeys,
		Options: assumptions.LoanDirectRecognitionValues, Defaulted: true, Default: assumptions.LoanDirectRecognitionValues[0],
		Help: "'none': loans do not change dividends."},
}

// riderFields is the riders list (preneed, whole life, term, endowment, UL,
// IUL and ISWL).
var riderFields = []assumptionField{
	{Key: "riders", Section: "Riders", Label: "Riders", Kind: kindVItemList, Group: "riders", EmptyList: true,
		Default:   []any{map[string]any{"name": "ADB", "kind": "accidental_death", "claim_rate": map[string]any{"table": ""}}},
		ListPaths: []string{"claim_rate.table", "claim_cost_per_1000.table", "incidence.table", "mortality.table", "premium_per_1000.table"},
		Help:      "The riders a policy can hold. Add each rider below: its kind, its claims and premium, and how long it covers. The in-force file's rider codes are matched to them in Policy details › Riders."},
}

var baseFields = []assumptionField{
	{Key: "basis_name", Section: "General", Label: "Basis name", Kind: kindText, Default: "",
		Help: "Name recorded in every output file, for audit."},
	{Key: "discount_rate", Blank: "0", Section: "General", Label: "Discount rate", Kind: kindNumber, Unit: "annual", Default: 0.05,
		Help: "Annual effective rate for present values (0.05 = 5%)."},
	{Key: "lapse_at_horizon", Section: "General", Label: "Lapse at the horizon", Kind: kindBool, Defaulted: true, Default: false,
		Help: "Yes: every policy still in force at the end of the projection lapses then, paid its account value before surrender charges and MVA, or its cash surrender value, net of any loan. No: they stay in force; the run warns if 1% or more does."},

	{Key: "mortality.table", TableKind: yamlx.TableKindMortality, Blank: "no deaths", Section: "Mortality", Label: "Mortality table", Kind: kindVPath, Default: "",
		Help: "A CSV of annual rates by attained age, or by issue age and policy year. A select table can continue by attained age after its last column. A table that varies by sex reads each policy's own sex."},
	{Key: "mortality.scalar", Section: "Mortality", Label: "Mortality scalar", Kind: kindVNumber, Unit: "× table", Default: 1.0,
		Help: "Multiplies every table rate (1.00 = table as published)."},
	{Key: "mortality.additive", Blank: "0", Section: "Mortality", Label: "Additive mortality", Kind: kindVNumber, Unit: "annual", Defaulted: true, Default: 0.0,
		Help: "Added to the annual mortality rate after the scale and improvement: 0.0005 is 0.5 per 1,000, for example for excess deaths."},
	{Key: "mortality.monthly_conversion", Section: "Mortality", Label: "Mortality monthly conversion", Kind: kindChoice, Options: monthlyMethods, Defaulted: true, Default: "exponential",
		Help: "Exponential: a constant rate within the year. UDD: deaths spread evenly through the year. Both give the table's annual rate exactly."},
	{Key: "mortality.rated_age_grade_off.start_age", Blank: "full rating when both ages are blank", Section: "Mortality", Label: "Rating grade-off start age", Kind: kindVNumber,
		Help: "True attained age at which the experience mortality age rating starts grading down. Set both grade-off ages, or leave both blank to retain the full rating."},
	{Key: "mortality.rated_age_grade_off.end_age", Blank: "full rating when both ages are blank", Section: "Mortality", Label: "Rating grade-off end age", Kind: kindVNumber,
		Help: "True attained age at which the experience age rating reaches zero. The effective mortality age is rounded down to a whole year, without interpolation. Valuation mortality does not grade off."},
	{Key: "mortality.improvement", TableKind: yamlx.TableKindImprovement, Blank: "none (a rate of 0)", Section: "Mortality", Label: "Mortality improvement", Kind: kindVImprove,
		Default: map[string]any{"rate": 0.0, "type": "generational", "base_year": 2015},
		Help:    "A flat annual rate, or a scale of rates by attained age and calendar year. Generational improves each calendar year; static holds the valuation-year factor. A scale with a sex column reads each policy's own sex; no sex rule is needed."},
	// Prudent-estimate mortality (US1d): set in a sensitivity only (UP1b,
	// the group on a sensitivity's Mortality, layout_sensitivity.go), by
	// value: none takes Scale or Add (ValueOnly).
	{Key: "mortality.toward.table", TableKind: yamlx.TableKindMortality, Blank: "the company rates as given, with no grading", Section: "Mortality", Label: "Industry table", Kind: kindPath, Group: optionalToward, Default: "",
		Help: "Prudent-estimate mortality: the mortality table, the company's experience, weighted toward this industry table (such as the 2015 VBT) by policy year, each rate with its margin. Built once when the assumptions load. With no mortality table, this table alone."},
	{Key: "mortality.toward.weights", Blank: "VM-20's grading", Section: "Mortality", Label: "Weights", Kind: kindText, Group: optionalToward, Default: "vm20",
		Help: "vm20: VM-20 9.C.7's grading, from the credibility, the claims duration and the years below. Or a CSV file (policy_year,rate) of the weight on the company rate by policy year, the last holding after."},
	{Key: "mortality.toward.credibility", Blank: "0", Section: "Mortality", Label: "Credibility", Kind: kindNumber, Unit: "share", Group: optionalToward, Default: 0.0, ValueOnly: true,
		Help: "The credibility of the company's experience (VM-20 9.C.5), typed: 0.96 is 96%. It is not calculated here. Under 20%, after rounding to the nearest percent, the industry table alone."},
	{Key: "mortality.toward.claims_duration", Blank: "0", Section: "Mortality", Label: "Last duration with 50 or more claims", Kind: kindNumber, Unit: "policy year", Group: optionalToward, Default: 0, ValueOnly: true,
		Help: "D: the last policy duration with 50 or more claims (VM-20 9.C.7.b.ii)."},
	{Key: "mortality.toward.company_to", Blank: "the latest VM-20 permits", Section: "Mortality", Label: "Company rates alone through", Kind: kindNumber, Unit: "policy year", Group: optionalToward, Default: 0, ValueOnly: true,
		Help: "E: the last policy year on 100% of the company rates. Capped at the most VM-20 9.C.7.b.iv permits, the run log saying so."},
	{Key: "mortality.toward.grade_to", Blank: "the latest VM-20 permits", Section: "Mortality", Label: "Grading ends at", Kind: kindNumber, Unit: "policy year", Group: optionalToward, Default: 0, ValueOnly: true,
		Help: "G: the last policy year with any weight on the company rates; the industry table alone after it. Capped at the most VM-20 9.C.7.b.iv permits, the run log saying so."},
	{Key: "mortality.toward.margins", Blank: "prescribed", Section: "Mortality", Label: "Margins", Kind: kindChoice, Options: []string{"vm20", "none"}, Group: optionalToward, Default: "vm20",
		Choices: []productTypeInfo{{ID: "vm20", Label: "VM-20 margins"}, {ID: "none", Label: "No margins"}},
		Help:    "VM-20 margins: VM-20 9.C.6's prescribed margins on both rates, by attained age (the company rate's by credibility too). Margin changes under 9.C.6.d–e are not built. No margins: the rates as they are. Blank: VM-20 margins with VM-20's weights, else no margins."},
	{Key: "mortality.toward.credibility_method", Blank: "Bühlmann", Section: "Mortality", Label: "Credibility method", Kind: kindChoice, Options: []string{"buhlmann", "limited_fluctuation"}, Group: optionalToward, Default: "buhlmann",
		Choices: []productTypeInfo{{ID: "buhlmann", Label: "Bühlmann"}, {ID: "limited_fluctuation", Label: "Limited Fluctuation"}},
		Help:    "How the credibility was found, which picks VM-20 9.C.6.b's margin table for the company rates: Bühlmann or Limited Fluctuation."},
	{Key: "mortality.toward.experience_date", Blank: "the table's own, else the improvement's base year", Section: "Mortality", Label: "Central date of the company experience", Kind: kindText, Group: optionalToward, Default: "",
		Help: "The central point of the experience behind the mortality table, YYYY-MM-DD: the company rates are improved from its calendar year, before their margin and the weighting (VM-20 9.C.2.h). Mortality improvement works in whole calendar years, so only the year is read. Blank: the date the mortality table's own header gives (its table date line), else the improvement's base year."},
	{Key: "mortality.toward.table_date", Blank: "the table's own", Section: "Mortality", Label: "Date of the industry table", Kind: kindText, Group: optionalToward, Default: "",
		Help: "The date the industry table's rates apply at, YYYY-MM-DD: the industry rates are improved from its calendar year, before their margin and the weighting (VM-20 9.C.3.g). Mortality improvement works in whole calendar years, so only the year is read. Blank: the date the industry table's own header gives (its table date line: 2015-07-01 for the shipped 2015 VBT), else the improvement's base year."},

	{Key: "lapse.rates_by_policy_year", TableKind: yamlx.TableKindLapse, Blank: "no lapses", Section: "Lapse and paid-up", Label: "Lapse rates by policy year", Kind: kindVVector, VecStart: 1, Default: []any{},
		Help: "Annual lapse rates for policy years 1, 2, …: full lapses on life products, full surrenders on annuities."},
	{Key: "lapse.rates_table", TableKind: yamlx.TableKindLapse, Section: "Lapse and paid-up", Label: "Lapse rates from a table", Kind: kindRateTable,
		Help: "A CSV in long format, in place of the rates by policy year: key columns (in-force fields or attributes), policy_year and rate, one row per combination per policy year. A key column of numbers applies from its value up to the next one; a record with no row runs as if the rates were left blank, and the run goes ahead (the run log counts it)."},
	{Key: "lapse.scalar", Blank: "1, the rates as given", Section: "Lapse and paid-up", Label: "Lapse scalar", Kind: kindVNumber, Unit: "× rates", Defaulted: true, Default: 1.0,
		Help: "Multiplies every lapse rate (1.00 = rates as given)."},
	{Key: "lapse.additive", Blank: "0", Section: "Lapse and paid-up", Label: "Lapse additive", Kind: kindVNumber, Unit: "annual", Defaulted: true, Default: 0.0,
		Help: "Added to the lapse rate after the scalar (0.01 = 1% a year)."},
	{Key: "lapse.monthly_conversion", Section: "Lapse and paid-up", Label: "Lapse monthly conversion", Kind: kindChoice, Options: monthlyMethods, Defaulted: true, Default: "exponential",
		Help: "How annual lapse and paid-up surrender rates become monthly. Exponential: a constant rate within the year. UDD: lapses spread evenly through the year. Both give the annual rate exactly; a skewed year keeps its skew."},
	{Key: "lapse.on_due_date", Section: "Lapse and paid-up", Label: "Lapses in a premium month", Kind: kindChoice, Options: []string{"after_premium", "before_premium"}, Defaulted: true, Default: "after_premium",
		Help: "'after premium': that month's lapses pay its premium. 'before premium': they do not, and are paid the cash value before it; for lapses that mean a due premium not paid, usually with lapses at the anniversary. Traditional products only."},
	{Key: "lapse.skew_by_policy_year", Section: "Lapse and paid-up", Label: "Lapse skew by policy year", Kind: kindVVectorEnding, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Share of each policy year's lapses that fall in its first month, by policy year: 1 puts them all there. The other 11 months share the rest evenly, so the year's total is unchanged. 0 spreads the year evenly."},
	{Key: "lapse.dynamic", Blank: "no dynamic effect (sensitivity 0, no floor or cap)", Section: "Dynamic lapse", Label: "Dynamic lapse", Kind: kindVDynamicLapse, Group: optionalDynKeys,
		Default: map[string]any{"market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": 0.0}, "sensitivity": 10.0, "floor": 0.5, "cap": 3.0},
		Help:    "Surrenders rise when the credited rate falls below a market rate, by the dynamic multiple of the formula below."},
	{Key: "lapse.when_guaranteed_zero_av_by_policy_year", TableKind: yamlx.TableKindLapse, Section: "Lapse", Label: "Lapse rate while guaranteed at zero account value", Kind: kindVVector, Group: "lapse.when_guaranteed_zero_av_by_policy_year", VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Universal life with secondary guarantees: the lapse rate in policy years 1, 2, … in months a policy is in force only because a guarantee passed, its account value run out. Blank: the base rate."},
	{Key: "lapse.scalar_while_guaranteed", Blank: "1, no change", Section: "Lapse", Label: "Lapse scalar while guaranteed", Kind: kindVNumber, Group: "lapse.scalar_while_guaranteed", Defaulted: true, Default: 1.0, Unit: "× base rate",
		Help: "Universal life with secondary guarantees: multiplies the base lapse rate while any guarantee passes and the account value is above 0 (1 = no change)."},
	{Key: "paid_up_lapse.rates_by_policy_year", TableKind: yamlx.TableKindLapse, Section: "Lapse and paid-up", Label: "Lapse on extended term, by policy year", Kind: kindVVector, VecStart: 1, Default: []any{},
		Help: "Annual surrender rates for policies on extended term insurance."},
	{Key: "paid_up_lapse.scalar", Blank: "1", Section: "Lapse and paid-up", Label: "Lapse on extended term scalar", Kind: kindVNumber, Unit: "× rates", Defaulted: true, Default: 1.0,
		Help: "Multiplies every extended term lapse rate (1.00 = rates as given)."},
	{Key: "paid_up_lapse.additive", Blank: "0", Section: "Lapse and paid-up", Label: "Lapse on extended term additive", Kind: kindVNumber, Unit: "annual", Defaulted: true, Default: 0.0,
		Help: "Added to the extended term lapse rate after the scalar."},
	{Key: "rpu_election", Section: "Lapse and paid-up", Label: "Reduced paid-up election", Legacy: true, OmitDefault: true, Kind: kindVNumber, Unit: "share of lapses", Defaulted: true, Default: 0.0,
		Help: "Reduced paid-up is not supported: a lapse takes the cash value or extended term (When a policy stops paying). The loader refuses an election above 0; 0 is accepted and ignored."},
	{Key: "rpu_basis", Section: "Lapse and paid-up", Label: "Reduced paid-up basis", Legacy: true, OmitDefault: true, Kind: kindChoice, Options: []string{"nonforfeiture", "premiums_paid"}, Defaulted: true, Default: "",
		Help: "Reduced paid-up is not supported: a lapse takes the cash value or extended term (When a policy stops paying). The loader refuses this key: remove it."},
	{Key: "rpu_min_premium_years", Section: "Lapse and paid-up", Label: "Premium years before reduced paid-up", Legacy: true, OmitDefault: true, Kind: kindVNumber, Unit: "policy years", Defaulted: true, Default: 0.0,
		Help: "Reduced paid-up is not supported: a lapse takes the cash value or extended term (When a policy stops paying). The loader refuses this key: remove it."},
	{Key: "eti_election", Section: "Lapse and paid-up", Label: "When a policy stops paying during the premium period", Kind: kindVNumber, Defaulted: true, Default: 0.0,
		Help: "0: a lapse takes the cash value. 1: a lapse during the premium period goes to extended term insurance, the amount for as long as its cash value buys on the nonforfeiture basis. After premiums end, a lapse takes the cash value. Nothing between: reduced paid-up and a mix of the two are not supported."},
	{Key: "eti_amount", Section: "Lapse and paid-up", Label: "Covers", Kind: kindChoice, Options: names(assumptions.ETIFaceLessDebt, assumptions.ETIFace), Defaulted: true, Default: "face_less_debt",
		Help: "What extended term insurance covers. 'face less debt': the face less any loan. 'face': the full face."},
	{Key: "eti_mortality_scalar", Blank: "1, the same as premium-paying policies", Section: "Lapse and paid-up", Label: "Mortality on extended term", Kind: kindVNumber, Unit: "× experience mortality", Defaulted: true, Default: 1.0,
		Help: "Multiplies the experience mortality of policies on extended term insurance (1.00 = the same as premium-paying policies)."},

	{Key: "expenses.items", Blank: "no expenses", Section: "Expenses", Label: "Expenses", Kind: kindVItemList, Defaulted: true, Default: []any{}, EmptyList: true,
		Help: "The expenses, each a named item with its own output column: what it counts as (acquisition or maintenance), what it is charged on and its rate (one rate, or a rate by policy year from its first year), its inflation, and for a maintenance item the policy years it is charged in. Per policy and per 1,000 of face: an amount a year, paid monthly (an acquisition item: once, at issue); premium: a share of each premium (an acquisition item: of policy year 1 premiums); premium up to or in excess of target: a share of the premium up to, or above, the target premium; premiums paid to date, account value, indexed and fixed account value: an annual share, charged monthly. Inflation grows the item's amount on any base, compounded monthly from the projection start. The expense scale multiplies every item."},
	{Key: "expenses.premium_tax", Blank: "0", Section: "Expenses", Label: "Premium tax", Kind: kindVNumber, Unit: "share of premium", Defaulted: true, Default: 0.0,
		Help: "Share of each premium, paid with the premium."},
	{Key: "expenses.scale", Blank: "1", Section: "Expenses", Label: "Expense scale", Kind: kindVNumber, Unit: "× every expense item", Defaulted: true, Default: 1.0,
		Help: "Multiplies every expense item's amount (1.00 = as given): acquisition and maintenance, on every base. Premium tax and commissions are not scaled."},

	{Key: "commissions.items", Blank: "no commissions", Section: "Commissions", Label: "Commissions", Kind: kindVItemList, Defaulted: true, Default: []any{}, EmptyList: true,
		Help: "The commissions, each a named item with its own output column: what it is charged on, its rate (one rate, or a rate by policy year from its first year), its inflation, the policy years it is paid in, whether it is heaped or renewal (blank: heaped in policy year 1, renewal after) and whether it is charged back (blank: yes). Premium: a share of each premium; premium up to or in excess of target: a share of the premium up to, or above, the target premium; per policy and per 1,000 of face: an amount a year, paid monthly; premiums paid to date, account value, indexed and fixed account value: an annual share, paid monthly."},
	{Key: "commissions.chargebacks.base", Section: "Commissions", Label: "Chargeback base", Kind: kindChoice, Group: optionalCBKeys,
		Options: assumptions.ChargebackBaseValues, Defaulted: true, Default: assumptions.ChargebackBaseValues[0],
		Help: "The commission a chargeback is a share of: upfront (every policy year 1 commission, on premium or account value) or all (every commission since issue)."},
	{Key: "commissions.chargebacks.death_by_policy_year", Blank: "none", Section: "Commissions", Label: "Chargeback on death by policy year", Kind: kindVVectorEnding, Unit: "share of the commission", Group: optionalCBKeys, VecStart: 1, Default: []any{},
		Help: "Share of the base charged back on a death, by policy year."},
	{Key: "commissions.chargebacks.lapse_by_policy_year", Blank: "none", Section: "Commissions", Label: "Chargeback on lapse by policy year", Kind: kindVVectorEnding, Unit: "share of the commission", Group: optionalCBKeys, VecStart: 1, Default: []any{},
		Help: "Share of the base charged back on a lapse or surrender, by policy year. A payout annuity has none: it has no lapses."},

	{Key: "post_level_term.art_premium_per_1000", Blank: "an ART premium of 0 at every age", Section: "Post-level term", Label: "ART premium per 1,000", Kind: kindVART, Group: optionalPLTKeys,
		Default: map[string]any{"start_age": 18, "rates": []any{}},
		Help:    "Annual renewable term premium per 1,000 face, by attained age from the start age."},
	{Key: "post_level_term.shock_lapse_per_jump_ratio", Blank: "0, no shock lapse", Section: "Post-level term", Label: "Shock lapse per jump ratio", Kind: kindVNumber, Group: optionalPLTKeys, Default: 0.03,
		DependsOn: shockFormula,
		Help:      "The shock lapse at the premium jump is this times (the jump ratio − 1), capped below. A jump ratio of 1 gives none."},
	{Key: "post_level_term.shock_lapse_max", Blank: "0, no shock lapse", Section: "Post-level term", Label: "Shock lapse cap", Kind: kindVNumber, Group: optionalPLTKeys, Default: 0.9,
		DependsOn: shockFormula,
		Help:      "Largest shock lapse; must be below 1."},
	{Key: "post_level_term.deterioration_effectiveness", Blank: "0, no deterioration", Section: "Post-level term", Label: "Deterioration effectiveness", Kind: kindVNumber, Group: optionalPLTKeys, Default: 1.0,
		Help: "Share of shock lapsers who are select lives (0 = no mortality deterioration)."},
	{Key: "post_level_term.jump_ratio_lapse", Section: "Post-level term", Label: "Which premium jumps shock-lapse", Kind: kindChoice, Group: optionalPLTKeys,
		Options: names(assumptions.FirstJump, assumptions.EveryJump, assumptions.NoJumpLapse), Defaulted: true, Default: "first_jump",
		Help: "'first jump': only the jump from the level premium to the renewable term premium. 'every jump': also each later anniversary, at this year's renewable term rate divided by last year's. 'none': no shock lapse."},
	{Key: "post_level_term.art_policy_fee_annual", Blank: "0", Section: "Post-level term", Label: "ART policy fee", Kind: kindVNumber, Group: optionalPLTKeys, Unit: "$ / year",
		Defaulted: true, Default: 0.0,
		Help: "Added to each year's renewable term premium, on top of the rate per 1,000 of face. 0: none."},
	{Key: "post_level_term.guaranteed_art_premium_per_1000", Blank: "no guaranteed scale", Section: "Post-level term", Label: "Guaranteed ART premium per 1,000", Kind: kindVART, Group: optionalPLTKeys,
		OmitDefault: true, Defaulted: true, Default: map[string]any{"start_age": 18, "rates": []any{}},
		Help: "The contract's guaranteed (maximum) renewable term premium per 1,000 face, by attained age. Read only by the US statutory reserve (Model 830), which needs it for a term line with post-level term records; the projection charges the current scale above."},
	{Key: "post_level_term.guaranteed_art_policy_fee_annual", Blank: "0", Section: "Post-level term", Label: "Guaranteed ART policy fee", Kind: kindVNumber, Group: optionalPLTKeys, Unit: "$ / year",
		OmitDefault: true, Defaulted: true, Default: 0.0,
		Help: "The guaranteed policy fee added to each year's guaranteed renewable term premium. Read only by the US statutory reserve."},
	{Key: "post_level_term.art_modal_factors", Section: "Post-level term", Label: "ART mode factors", Kind: kindVModalFactors, Group: optionalPLTKeys,
		Defaulted: true, Default: map[string]any{},
		Help: "Each renewable term payment is the annual premium times its mode's factor, for example 0.0875 monthly. Blank: the annual premium split evenly over the year's payments."},
	{Key: "post_level_term.jump_ratio_basis", Section: "Post-level term", Label: "Jump ratio definition", Kind: kindChoice, Group: optionalPLTKeys,
		Options: []string{string(assumptions.GrossAnnual), string(assumptions.PerThousandExFee)}, Defaulted: true, Default: string(assumptions.GrossAnnual),
		Choices: []productTypeInfo{{ID: string(assumptions.GrossAnnual), Label: "Gross annual premiums as paid (ART ÷ level, after mode factors, with fees)"},
			{ID: string(assumptions.PerThousandExFee), Label: "SOA study definition: per 1,000, excluding the policy fee"}},
		Help: "Use the study definition when the shock lapse rates come from the SOA post-level term studies."},
	{Key: "post_level_term.level_policy_fee_annual", Section: "Post-level term", Label: "Level premium policy fee", Kind: kindVNumber, Group: optionalPLTKeys, Unit: "$ / year",
		Defaulted: true, DependsOn: &dependsOn{Key: "post_level_term.jump_ratio_basis", Values: []string{string(assumptions.PerThousandExFee)}},
		Help: "The policy fee inside the level premium, taken out of it for the study jump ratio. Blank: the ART policy fee."},
	{Key: "post_level_term.shock_lapse_by_jump_ratio", TableKind: yamlx.TableKindLapse, Section: "Post-level term", Label: "Jump ratio → shock lapse", Kind: kindVJumpTable, Group: optionalPLTKeys,
		Defaulted: true, Default: []any{},
		Help: "Shock lapse by premium jump ratio, linear between the points and flat above the last, rising from none at a ratio of 1; a ratio of 1 or below gives none. Replaces the shock lapse per jump ratio and its cap. Blank: those apply."},
	{Key: "post_level_term.shock_lapse_basis", Section: "Post-level term", Label: "Shock lapse rates are", Kind: kindChoice, Group: optionalPLTKeys,
		Options: []string{string(assumptions.ShockTotalYear), string(assumptions.ShockExcess)}, Defaulted: true, Default: string(assumptions.ShockExcess),
		Choices: []productTypeInfo{{ID: string(assumptions.ShockTotalYear), Label: "the policy year's total lapse (as the SOA studies report)"},
			{ID: string(assumptions.ShockExcess), Label: "in addition to the base lapse"}},
		Help: "Choose 'total' when entering study rates; 'in addition' adds them to the year's base lapse."},
	{Key: "post_level_term.deterioration_method", Section: "Post-level term", Label: "Mortality deterioration method", Kind: kindChoice, Group: optionalPLTKeys,
		Options:   []string{string(assumptions.StaticDeterioration), string(assumptions.CohortDeterioration), string(assumptions.FlatMultipleDeterioration)},
		Defaulted: true, Default: string(assumptions.StaticDeterioration),
		Choices: []productTypeInfo{{ID: string(assumptions.StaticDeterioration), Label: "Dukes-MacDonald, ratio fixed at the jump (static)"},
			{ID: string(assumptions.CohortDeterioration), Label: "Dukes-MacDonald, deaths conserved each year (cohort)"},
			{ID: string(assumptions.FlatMultipleDeterioration), Label: "Flat multiple by post-level year"}},
		Help: "Static: the persisters' extra mortality is set once, at the jump, and wears off as select rates grade to ultimate. Cohort: lapsers and persisters are followed year by year, so deaths add up. Flat multiple: a multiple of the persisters' rate by post-level year."},
	{Key: "post_level_term.flat_multiple", Section: "Post-level term", Label: "Deterioration multiple by post-level year", Kind: kindVVector, Group: optionalPLTKeys, VecStart: 1, First: 1.0, Unit: "× base mortality",
		Defaulted: true, Default: []any{}, BlankWrites: []any{1.0}, DependsOn: &dependsOn{Key: "post_level_term.deterioration_method", Values: []string{string(assumptions.FlatMultipleDeterioration)}},
		Help: "The persisters' mortality is multiplied by this by post-level year; a 1 ends the deterioration."},
	{Key: "post_level_term.excess_lapse_reference", Section: "Post-level term", Label: "Excess lapse reference by post-level year", Kind: kindVVector, Group: optionalPLTKeys, VecStart: 1,
		Defaulted: true, Default: []any{}, DependsOn: &dependsOn{Key: "post_level_term.deterioration_method", Values: []string{string(assumptions.CohortDeterioration)}},
		Help: "The base lapse expected by post-level year: each year's lapse above it adds select lapsers of its own, so later excess lapses deteriorate mortality too."},

	{Key: "cash_values", Section: "Cash values", Label: "Cash value paid on lapse", Kind: kindVCashValue, Group: optionalCVKeys,
		Default: map[string]any{"nonforfeiture_minimum": map[string]any{}},
		Help:    "What a lapse is paid, and what reduced paid-up buys: the nonforfeiture minimum, a cash value table (share of face by policy year), or the greatest or least of several. Blank: the nonforfeiture minimum, or nothing when the run has no nonforfeiture basis."},

	{Key: "maturity_age", Blank: "none: a policy runs to the end of the mortality table", Section: "Death benefit", Label: "Maturity age", Kind: kindVNumber, Unit: "attained age", Defaulted: true, Default: 0.0,
		Help: "Attained age at whose policy anniversary a policy matures: a whole life or preneed policy is paid its face (100 on older tables, for example), an annuity its account value. 0: no maturity; a life policy runs to the end of the mortality table."},
	{Key: "death_benefit", Section: "Death benefit", Label: "Face amount over time", Kind: kindVDeathBenefit, Group: optionalDBKeys,
		Default: map[string]any{"face_growth": map[string]any{"basis": "compound", "step": "monthly"}},
		Help:    "How the face changes: growth at each record's face growth rate (compound or simple, monthly or at anniversaries, optionally stopped or capped), or a schedule by policy year as a multiple of the face at issue. Blank: monthly compound growth at the record's rate."},
	{Key: "limited_death_benefit", Section: "Benefits", Label: "Limited death benefit", Kind: kindVLimitedDeathBenefit, Group: "limited_death_benefit",
		Default: "none", Terms: "graded guaranteed issue return of premium accidental final expense",
		Help: "The death benefit in the first policy months, by policy month: in each period a share of the face (the current face or the face at issue), a multiple of the premiums paid to date (the month's premium included, no interest), or the greater or the lesser of the two. After the last period, the full face. Accidental deaths may be paid the full face. Blank: the full face from issue."},
	{Key: "accidental_death_share", Blank: "no death is accidental", Section: "Mortality", Label: "Share of deaths that are accidental", Kind: kindVAgeBands, Group: "accidental_death_share",
		Default: []any{map[string]any{"share": 0.0}}, Terms: "limited death benefit accidental",
		Help: "The share of deaths that are accidental, by attained age band (each band runs through the age it ends at; the last band runs on for every older age). Read only when the limited death benefit pays accidental deaths the full face."},

	{Key: "premium.type", Section: "Premium", Label: "Premium type", Kind: kindChoice, Group: optionalPremKeys,
		Options: names(assumptions.FixedAmount, assumptions.FixedPct, assumptions.RatePer1000), Default: "fixed_amount",
		Choices: []productTypeInfo{{ID: string(assumptions.FixedAmount), Label: "Each record's premium (fixed amount)"},
			{ID: string(assumptions.FixedPct), Label: "A share of the face or account value (fixed pct)"},
			{ID: string(assumptions.RatePer1000), Label: "From a rate table (per 1,000 of face)"}},
		Help: "'fixed amount': each record's premium. 'fixed pct': a share of the face or account value, by policy year. Single premium and paid-up policies take neither. 'rate table': the annual premium per 1,000 of face from a table, plus a policy fee, times the mode's factor (term, whole life, preneed and endowment); records need no premium."},
	{Key: "premium.rate_table", Blank: "a premium of 0", Section: "Premium", Label: "Premium rates per 1,000 of face", Kind: kindVPath, Group: optionalPremKeys, Default: "",
		DependsOn: &dependsOn{Key: "premium.type", Values: []string{string(assumptions.RatePer1000)}},
		Help:      "Annual premium per 1,000 of the face at issue, by issue age and policy year (the last policy year repeats; an issue age outside the table stops the run). Can vary by sex, smoker, class or plan. A face that grows later does not change the premium."},
	{Key: "premium.policy_fee_annual", Blank: "0", Section: "Premium", Label: "Annual policy fee", Kind: kindVNumber, Group: optionalPremKeys, Unit: "$ / year",
		Defaulted: true, Default: 0.0, DependsOn: &dependsOn{Key: "premium.type", Values: []string{string(assumptions.RatePer1000)}},
		Help: "Added to the annual premium from the rate table, before the mode factor. 0: none."},
	{Key: "premium.modal_factors", Section: "Premium", Label: "Mode factors", Kind: kindVModalFactors, Group: optionalPremKeys,
		Defaulted: true, Default: map[string]any{}, DependsOn: &dependsOn{Key: "premium.type", Values: []string{string(assumptions.RatePer1000)}},
		Help: "The share of the annual premium paid on each due date. Blank: the annual premium split evenly."},
	{Key: "premium.pct_of", Section: "Premium", Label: "Premium % of", Kind: kindChoice, Group: optionalPremKeys,
		Options: names(assumptions.PctOfFace, assumptions.PctOfAccountValue), DependsOn: &dependsOn{Key: "premium.type", Values: []string{string(assumptions.FixedPct)}},
		Help: "With 'fixed pct' only, and needed then: the face (life products) or the account value at the start of the month (FDA)."},
	{Key: "premium.pct_by_policy_year", Section: "Premium", Label: "Premium % by policy year", Kind: kindVVector, Group: optionalPremKeys, Unit: "share of face or account value", VecStart: 1, Defaulted: true, Default: []any{},
		Help: "With 'fixed pct' only: the annual premium as a share of the face or account value in policy years 1, 2, …, split evenly over the premium mode."},
	{Key: "premium.front_end_load_by_policy_year", Section: "Premium", Label: "Front-end load by policy year", Kind: kindVVector, Group: optionalPremKeys, Unit: "share of premium", VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Share of each premium kept by the company before it reaches the account value, by policy year. FDA only: universal life's premium load is under Universal life."},
	{Key: "premium.bonus_by_policy_year", Section: "Premium", Label: "Premium bonus by policy year", Kind: kindVVector, Group: optionalPremKeys, Unit: "share of premium", VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Share of each premium credited to the account value on top of the premium, in policy years 1, 2, …: 0.03, 0 is a first-year bonus. FDA and UL."},
	{Key: "premium.mode", Section: "Premium", Label: "Premium mode", Kind: kindVChoice, Group: optionalPremKeys,
		Options: assumptions.PremiumModeValues, Inforce: "premium_mode", Blank: "each policy's own mode",
		Help: "How often each policy pays: annual, semiannual, quarterly or monthly (single on a deferred annuity only). Can vary by policy. Blank: each record's premium_mode from the in-force file."},
	{Key: "premium.scale_by_policy_year", Section: "Premium", Label: "Premium scale by policy year", Kind: kindVVector, Group: optionalPremKeys, VecStart: 1, First: 1.0, Defaulted: true, Default: []any{}, OmitEmpty: true,
		Help: "Multiplies each record's premium, by policy year: 1, 1, 1, 1, 1, 1.6 steps it up in year 6; 0 is a premium holiday. Periodic premiums only, not with 'fixed pct' or post-level term. A record's own premiums by year replace it. Blank: level."},
}

// accountValueCoreFields are the keys an FDA's account_value block and a
// UL's universal_life block share, without the block prefix: one list,
// emitted under both by accountValueCore.
var accountValueCoreFields = []assumptionField{
	{Key: "crediting", Blank: "a rate of 0, re-declared every month, with a floor of 0", Label: "Crediting", Kind: kindVCrediting, Fill: true,
		Default: map[string]any{"guarantee_months": 12, "stub": map[string]any{"rate": 0.03}, "renewal": map[string]any{"rate": 0.03}, "floor": 0.01},
		Help:    "The credited rate, declared each guarantee period from issue. Current (stub) rate: the period in progress at the valuation date. Renewal rate: every later period. New business (issue) rate: a policy issued in the projection's first period; blank: the renewal rate. Each rate is declared, a tenor of the interest rate scenarios, or (renewal and new business) the portfolio's earned rate, scaled, plus a spread."},
}

func accountValueCore(block, section string) []assumptionField {
	out := slices.Clone(accountValueCoreFields)
	for i := range out {
		out[i].Key, out[i].Section, out[i].Group = block+"."+out[i].Key, section, block
	}
	return out
}

// fdaFields are the account_value block's keys but its core; the first,
// premium_type, is written before the core.
var fdaFields = []assumptionField{
	{Key: "account_value.premium_type", Fill: true, Section: "Fixed deferred annuity", Label: "Premium type", Kind: kindChoice, Group: fdaKeys,
		Options: names(assumptions.SinglePremium, assumptions.FlexiblePremium), Defaulted: true, Default: "single",
		Help: "'single': one premium at issue (every record single premium, paying 1 year). 'flexible': premiums by a mode over the premium-paying years. One choice for the whole product."},
	{Key: "account_value.contract.policy_fee", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Policy fee", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "$ / year",
		Help: "Per contract per year, deducted monthly from the account value."},
	{Key: "account_value.contract.free_withdrawal", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Free withdrawal", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "share of account value",
		Help: "Share of the account value that can be taken out each year without a surrender charge: a full surrender is charged only on the rest. 0 charges the whole account value."},
	{Key: "account_value.contract.free_withdrawal_on_full_surrender", Blank: "yes", Fill: true, Section: "Fixed deferred annuity", Label: "Free withdrawal also applies on full surrender", Kind: kindBool, Group: fdaKeys,
		Defaulted: true, Default: true,
		Help: "Yes: a full surrender is charged only on the account value above the free amount. No: it is charged on all of it, and the free amount is allowed only as a partial withdrawal."},
	{Key: "account_value.contract.annuitization_rate", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Annuitization rate", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "annual",
		Help: "Constant annual share of contracts that annuitize. Their account value is paid out that month as an annuitization benefit (a cash flow, in the reserves and statements); no payout annuity is projected."},
	{Key: "account_value.contract.surrender_charge_by_policy_year", Blank: "no surrender charge", Fill: true, Section: "Fixed deferred annuity", Label: "Surrender charge by policy year", Kind: kindVVectorEnding, Group: fdaKeys, VecStart: 1, Unit: "share of account value",
		Default: []any{0.07, 0.06, 0.05, 0.04, 0.03, 0.02, 0.01},
		Help:    "Share of the account value charged on full surrender, by policy year."},
	{Key: "account_value.contract.partial_withdrawal_by_policy_year", Blank: "no withdrawals", Fill: true, Section: "Fixed deferred annuity", Label: "Partial withdrawals by policy year", Kind: kindVVector, Group: fdaKeys, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Annual share of the account value withdrawn, by policy year. Withdrawals take no surrender charge."},
	{Key: "account_value.contract.partial_withdrawal_table", Section: "Fixed deferred annuity", Label: "Partial withdrawals from a table", Kind: kindRateTable, Group: fdaKeys,
		Help: "A CSV in long format, in place of the shares by policy year: key columns (in-force fields or attributes), policy_year and rate, one row per combination per policy year. A key column of numbers applies from its value up to the next one; a record with no row runs as if the rates were left blank, and the run goes ahead (the run log counts it)."},
	{Key: "account_value.contract.minimum_cash_value.premium_pct", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Minimum cash value % of premium", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "share of premiums",
		Help: "Guaranteed minimum cash value: this share of premiums, less withdrawals and the fee, accumulated at the rate below (0.875 under the standard nonforfeiture law). 0: none."},
	{Key: "account_value.contract.minimum_cash_value.rate", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Minimum cash value rate", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "annual",
		Help: "Rate the minimum cash value accumulates at (1% to 3% under the standard nonforfeiture law)."},
	{Key: "account_value.contract.minimum_cash_value.annual_fee", Blank: "0", Fill: true, Section: "Fixed deferred annuity", Label: "Minimum cash value fee", Kind: kindVNumber, Group: fdaKeys, Defaulted: true, Default: 0.0, Unit: "$ / year",
		Help: "Per contract per year, taken off the minimum cash value."},
	{Key: "account_value.contract.minimum_cash_value.fee_timing", Section: "Fixed deferred annuity", Label: "Minimum cash value fee timing", Kind: kindChoice, Group: fdaKeys,
		Options: assumptions.MinimumFeeTimingValues,
		Help:    "When the fee comes off the minimum: monthly (a twelfth each month), start_of_year or end_of_year (the whole fee once a policy year, as Model 805 reads it)."},
	{Key: "account_value.contract.minimum_cash_value.premium_tax_pct", Blank: "0", Section: "Fixed deferred annuity", Label: "Minimum cash value premium tax", Kind: kindVNumber, Group: fdaKeys, Unit: "share of premiums",
		Help: "Premium tax paid, a share of each premium, taken off the minimum with the premium and accumulated (Model 805)."},
	{Key: "account_value.contract.minimum_cash_value.redetermination.every_years", Blank: "no redetermination", Section: "Fixed deferred annuity", Label: "Minimum cash value rate redetermined every", Kind: kindVNumber, Group: fdaKeys, Unit: "years",
		Help: "With a Model 805 rate: the rate is redetermined this many policy years from issue, from the series below, and the minimum carried forward at the new rate."},
	{Key: "account_value.contract.minimum_cash_value.redetermination.cmt_series", Section: "Fixed deferred annuity", Label: "Redetermination CMT series", Kind: kindPath, Group: fdaKeys,
		Help: "A CSV year,<5-year CMT> the redetermined rates are read from. A year the series does not list keeps the rate in force."},
	{Key: "account_value.contract.minimum_cash_value.present_value_test.maturity_years", Blank: "the deemed maturity", Section: "Fixed deferred annuity", Label: "Present value test maturity", Kind: kindVNumber, Group: fdaKeys, Unit: "years",
		Help: "Model 805 Section 6, single premium only: the contract's maturity, in years from issue. The guaranteed cash value at each anniversary is checked against the present value of the guaranteed maturity value; one below is a run-log warning (a check, not a change)."},
	{Key: "account_value.contract.minimum_cash_value.present_value_test.max_rate_over_contract", Blank: "0.01", Section: "Fixed deferred annuity", Label: "Present value test margin", Kind: kindVNumber, Group: fdaKeys, Unit: "annual",
		Help: "The present value test discounts at the crediting floor plus at most this: Model 805's not more than 1% higher, so 0 to 0.01. Default 0.01."},
	{Key: "account_value.contract.minimum_cash_value.maturity_income.mortality", TableKind: yamlx.TableKindMortality, Blank: "an annuity certain (no mortality)", Section: "Fixed deferred annuity", Label: "Maturity income mortality", Kind: kindVPath, Group: fdaKeys,
		Help: "Model 805 Sections 5 and 8: the table (CSV) of the contract's annuity purchase basis. The policy summary then has maturity_paid_up_income, the minimum annual income at the deemed maturity."},
	{Key: "account_value.contract.minimum_cash_value.maturity_income.rate", Blank: "0", Section: "Fixed deferred annuity", Label: "Maturity income rate", Kind: kindVNumber, Group: fdaKeys, Unit: "annual",
		Help: "The interest rate of the contract's annuity purchase basis."},
	{Key: "account_value.contract.minimum_cash_value.maturity_income.maturity_years", Blank: "the deemed maturity", Section: "Fixed deferred annuity", Label: "Maturity income maturity", Kind: kindVNumber, Group: fdaKeys, Unit: "years",
		Help: "The contract's maturity, in years from issue. Left out: the deemed maturity, the later of the anniversary after age 70 and the 10th anniversary."},
	{Key: "account_value.contract.annuitization_purchase.mortality", TableKind: yamlx.TableKindMortality, Blank: "an annuity certain (no mortality)", Section: "Fixed deferred annuity", Label: "Annuitization purchase mortality", Kind: kindVPath, Group: fdaKeys,
		Help: "The table (CSV) of the contract's guaranteed annuity purchase basis: what the account value buys on annuitization. Read only by the US statutory reserve (CARVM), which needs it; the projection does not read it."},
	{Key: "account_value.contract.annuitization_purchase.current_rates_if_better", Blank: "no", Section: "Fixed deferred annuity", Label: "Current purchase rates if better", Kind: kindBool, Group: fdaKeys,
		Help: "Contract guarantees future current annuity purchase rates if better than the table. US statutory AG33 then holds at least 93% of the accumulation fund (or a smaller expense allowance specified in the valuation band)."},
	{Key: "account_value.contract.annuitization_purchase.rate", Blank: "0", Section: "Fixed deferred annuity", Label: "Annuitization purchase rate", Kind: kindVNumber, Group: fdaKeys, Unit: "annual",
		Help: "The interest rate of the contract's guaranteed annuity purchase basis (a whole life annuity-due). Read only by the US statutory reserve (CARVM); the projection does not read it."},
	{Key: "account_value.contract.future_premium_rate_guarantee", Section: "Fixed deferred annuity", Label: "Rates guaranteed on future premiums", Kind: kindBool, Group: fdaKeys,
		Help: "Whether the contract guarantees its interest rates on premiums paid after issue. Read only by the US statutory reserve (CARVM): a flexible premium contract needs it, as the annuity valuation rate adds 0.05 to its weight without the guarantee."},

	{Key: "account_value.contract.market_value_adjustment", Blank: "no adjustment (a blank market rate); a blank period is the guarantee period", Section: "Market value adjustment", Label: "Market value adjustment", Kind: kindVMVA, Group: optionalMVAKeys,
		PartBlanks: mvaPartBlanks(assumptions.ContractMVABlanks),
		Default:    map[string]any{"formula": "standard", "limit_to_surrender_charge": false, "period_months": 12, "renews": true, "market_rate": map[string]any{"tenor": "5y", "scalar": 1.0, "spread": 0.0}},
		Help:       "On surrender, the account value above the free withdrawal is paid times 1 plus the MVA less the surrender charge. The MVA compares the crediting rate declared for the guarantee period with the market rate today (the spread is on the market rate only), over the years left in the period; none after the period unless it renews, nor on withdrawals. Its period must be the crediting's guarantee period."},
	{Key: "account_value.contract.glwb", Blank: "no withdrawals and no use (0 at every age)", Section: "GLWB rider", Label: "Lifetime income riders", Kind: kindVItemList, Group: "account_value.contract.glwb", ListPaths: []string{"withdrawal_pct_table"},
		Default: map[string]any{"withdrawal_pct_by_age": []any{map[string]any{"age": 65, "value": 0.05}}, "utilization_by_age": []any{map[string]any{"age": 65, "value": 1.0}}},
		Help:    "Guaranteed lifetime withdrawal benefit: a benefit base that rolls up and steps up, and guaranteed withdrawals from it, paid by the company for life once the account value runs out. One rider every policy holds, or several designs, each policy holding the one its in-force glwb_rider names."},
}

var ulFields = []assumptionField{
	{Key: "universal_life.coi.table", Blank: "no cost of insurance", Fill: true, Section: "Universal life", Label: "COI rate table", Kind: kindVPath, Group: ulKeys, Default: "",
		Help: "Select and ultimate COI rate CSV, laid out as a mortality table: annual rates per 1,000 of net amount at risk."},
	{Key: "universal_life.coi.scalar", Blank: "1 × the table", Section: "Universal life", Label: "COI scalar", Kind: kindVNumber, Group: ulKeys, Fill: true, Default: 1.0, Unit: "× table",
		Help: "Multiplies every COI rate (1.00 = table as given)."},
	{Key: "universal_life.coi.additive", Blank: "0", Fill: true, Section: "Universal life", Label: "COI addition to the rate", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "annual, per 1 of NAR",
		Help: "Added to the annual COI rate after the table and scale, on every rate basis; a monthly table takes a twelfth of it. 0.0005 is 0.5 per 1,000 of net amount at risk a year. The total rate is never below 0. The scale and the addition are the current rates only: the guaranteed maximum and shadow account rates never take them."},
	{Key: "universal_life.coi.rating", Section: "Universal life", Label: "COI table rating", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 1.0, Unit: "× rate",
		Help: "A policy's table rating: multiplies the COI rate after the scale and addition (2 = 200%). It rates the current, the guaranteed maximum and the shadow account COI rates alike, so a rated policy is capped only by its rated maximum. Often read from the in-force file. Blank: 1, unrated."},
	{Key: "universal_life.coi.flat_extra", Section: "Universal life", Label: "COI flat extra", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "annual, per 1,000 of NAR",
		Help: "A policy's flat extra: added to the COI rate after the rating, per 1,000 of net amount at risk a year (a monthly table takes a twelfth of it), to the current, the guaranteed maximum and the shadow account COI rates alike. Often read from the in-force file. Blank: 0."},
	{Key: "universal_life.coi.rate_basis", Fill: true, Section: "Universal life", Label: "COI table rates are", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, assumptions.COIAnnualConstantForce), Default: "annual_divided_by_12",
		Help: "What the COI table's rates per 1,000 are. 'annual divided by 12': annual rates, a twelfth each month. 'monthly per 1000': monthly rates, as filed contracts usually state them. 'annual constant force': annual rates, converted to monthly at a constant force of mortality."},
	{Key: "universal_life.coi.guaranteed_table", Section: "Universal life", Label: "Guaranteed maximum COI table", Kind: kindVPath, Group: ulKeys, Defaulted: true,
		Help: "The contract's maximum COI rates. The COI charged each month is never above what this table charges on the same net amount at risk. Blank: no maximum."},
	{Key: "universal_life.coi.guaranteed_rate_basis", Section: "Universal life", Label: "Guaranteed COI table rates are", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.COIAnnualDividedBy12, assumptions.COIMonthlyPer1000, assumptions.COIAnnualConstantForce),
		Help:    "With a guaranteed maximum COI table: what its rates per 1,000 are, as for the COI table. Blank: the COI table's rate basis."},
	{Key: "universal_life.nar_discount_rate", Blank: "0", Section: "Universal life", Label: "Net amount at risk discount rate", Kind: kindVNumber, Group: ulKeys, Fill: true, Default: 0.0, Unit: "annual",
		Help: "Annual rate the death benefit is discounted at for one month in the net amount at risk: the death benefit, discounted one month, less the account value."},
	{Key: "universal_life.nar_on", Fill: true, Section: "Universal life", Label: "Net amount at risk taken on", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.NAROnStartOfMonth, assumptions.NAROnAfterPremium, assumptions.NAROnAfterPremiumAndCharges), Default: "start_of_month",
		Help: "The account value the net amount at risk, and the corridor in it, is taken on. 'start of month': before the month's premium. 'after premium': after it. 'after premium and charges': after the premium and charges, before COI. Check the contract's monthly deduction wording."},
	{Key: "universal_life.pct_of_av_on", Fill: true, Section: "Universal life", Label: "% of account value charge taken on", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.PctOfAVOnStartOfMonth, assumptions.PctOfAVOnAfterPremium, assumptions.PctOfAVOnAfterPremiumAndCOI), Default: "start_of_month",
		Help: "The value the % of account value charge is taken on. 'start of month': before the month's premium. 'after premium': after it. 'after premium and coi': after the premium, policy fee, charge per 1,000 and COI."},
	{Key: "universal_life.charges.premium_load_by_policy_year", Blank: "none", Fill: true, Section: "Universal life", Label: "Premium load by policy year", Kind: kindVVector, Group: ulKeys, VecStart: 1, Unit: "share of premium", Default: []any{},
		Help: "Share of each premium kept by the company before it reaches the account value, by policy year."},
	{Key: "universal_life.charges.guaranteed.premium_load_by_policy_year", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum premium load by policy year", Kind: kindVVector, Group: ulKeys, Defaulted: true, VecStart: 1, Unit: "share of premium", OmitEmpty: true,
		Help: "The contract's maximum. The charge taken is never above it; with a load split at target, it caps each part. Blank: no maximum."},
	{Key: "universal_life.charges.premium_load_up_to_target_by_policy_year", Blank: "none", Fill: true, Section: "Universal life", Label: "Premium load up to target by policy year", Kind: kindVVector, Group: ulKeys, VecStart: 1, Unit: "share of premium", Default: []any{}, OmitEmpty: true,
		Help: "In place of the single load: the share of the premiums paid in the policy year up to the record's target premium kept as the load, by policy year. Records need a target premium."},
	{Key: "universal_life.charges.guaranteed.premium_load_up_to_target_by_policy_year", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum premium load up to target by policy year", Kind: kindVVector, Group: ulKeys, Defaulted: true, VecStart: 1, Unit: "share of premium", OmitEmpty: true,
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.charges.premium_load_excess_by_policy_year", Blank: "none", Fill: true, Section: "Universal life", Label: "Premium load above target by policy year", Kind: kindVVector, Group: ulKeys, VecStart: 1, Unit: "share of premium", Default: []any{}, OmitEmpty: true,
		Help: "With the load up to target: the share of the premiums paid in the policy year above the record's target premium kept as the load, by policy year."},
	{Key: "universal_life.charges.guaranteed.premium_load_excess_by_policy_year", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum premium load above target by policy year", Kind: kindVVector, Group: ulKeys, Defaulted: true, VecStart: 1, Unit: "share of premium", OmitEmpty: true,
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.charges.per_premium_charge", Blank: "0", Fill: true, Section: "Universal life", Label: "Charge per premium paid", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "per premium",
		Help: "A flat amount kept from each premium paid, with the premium load (a collection fee); never credited to the account value."},
	{Key: "universal_life.charges.guaranteed.per_premium_charge", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum charge per premium paid", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Unit: "per premium",
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.charges.policy_fee_monthly", Blank: "0", Fill: true, Section: "Universal life", Label: "Policy fee", Kind: kindVNumber, Group: ulKeys, Default: 0.0, Unit: "per month",
		Help: "Per policy per month, deducted from the account value."},
	{Key: "universal_life.charges.guaranteed.policy_fee_monthly", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum policy fee", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Unit: "per month",
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.charges.per_1000_face_monthly_by_policy_year", Blank: "none", Fill: true, Section: "Universal life", Label: "Charge per 1,000 of face by policy year", Kind: kindVVector, Group: ulKeys, VecStart: 1, Default: []any{},
		Help: "Monthly charge per 1,000 of face, deducted from the account value, by policy year."},
	{Key: "universal_life.charges.guaranteed.per_1000_face_monthly_by_policy_year", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum charge per 1,000 of face by policy year", Kind: kindVVector, Group: ulKeys, Defaulted: true, VecStart: 1, OmitEmpty: true,
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.charges.per_1000_on", Fill: true, Section: "Universal life", Label: "Per 1,000 charge on", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.Per1000OnCurrentFace, assumptions.Per1000OnInitialFace, assumptions.Per1000OnGreaterOf), Default: "current_face",
		Help: "The face the charge per 1,000 is on. 'current face': the face now. 'initial face': the face at issue (the record's, or its face at the valuation date), not reduced by later withdrawals. 'greater of': the greater of the two."},
	{Key: "universal_life.charges.pct_of_av_annual", Blank: "0", Fill: true, Section: "Universal life", Label: "Charge % of account value", Kind: kindVNumber, Group: ulKeys, Default: 0.0, Unit: "share of account value per year",
		Help: "Annual share of the account value, deducted monthly (an asset charge such as M&E)."},
	{Key: "universal_life.charges.guaranteed.pct_of_av_annual", Blank: "none", Section: "Universal life", Label: "Guaranteed maximum charge % of account value", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Unit: "share of account value per year",
		Help: "The contract's maximum. The charge taken is never above it. Blank: no maximum."},
	{Key: "universal_life.surrender_charge_per_1000.table", Blank: "no surrender charge", Fill: true, Section: "Universal life", Label: "Surrender charge per 1,000 table", Kind: kindVPath, Group: ulKeys, Default: "",
		Help: "Surrender charge per 1,000 of the surrender charge face, by issue age and policy year. No charge after the last year; an issue age outside the table stops the run."},
	{Key: "universal_life.surrender_charge_grading", Fill: true, Section: "Universal life", Label: "Surrender charge steps", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.SCGradingAnnual, assumptions.SCGradingMonthly), Default: "annual",
		Help: "How the surrender charge moves within a policy year: once a year, the year's rate all year (annual), or monthly between year ends, linear from the year's rate to the next year's (monthly)."},
	{Key: "universal_life.partial_withdrawal_by_policy_year", Blank: "no withdrawals", Section: "Universal life", Label: "Partial withdrawals by policy year", Kind: kindVVector, Group: ulKeys, Fill: true, VecStart: 1, Default: []any{},
		Help: "Annual share of the account value withdrawn, by policy year."},
	{Key: "universal_life.partial_withdrawal_table", Section: "Universal life", Label: "Partial withdrawals from a table", Kind: kindRateTable, Group: ulKeys,
		Help: "A CSV in long format, in place of the shares by policy year: key columns (in-force fields or attributes), policy_year and rate, one row per combination per policy year. A key column of numbers applies from its value up to the next one; a record with no row runs as if the rates were left blank, and the run goes ahead (the run log counts it)."},
	{Key: "universal_life.account_value_bonus_pct_by_policy_year", Fill: true, Section: "Universal life", Label: "Account value bonus by policy year", Kind: kindVVector, Group: ulKeys, Defaulted: true, VecStart: 1, Default: []any{},
		Help: "An extra annual rate credited monthly as interest on the whole account value in policy years 1, 2, …, for example a persistency bonus from year 11."},
	{Key: "universal_life.premium_persistency_by_policy_year", Blank: "every scheduled premium paid", Fill: true, Section: "Universal life", Label: "Premium persistency by policy year", Kind: kindVVector, Group: ulKeys, VecStart: 1, Default: []any{1.0},
		Help: "Share of each planned premium paid, by policy year."},
	{Key: "universal_life.premium_stop_age", Blank: "premiums do not stop", Fill: true, Section: "Universal life", Label: "Premium stop age", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "attained age",
		Help: "Planned premiums stop at the policy anniversary at this attained age. 0: they do not stop."},
	{Key: "universal_life.corridor", Blank: "no corridor", Fill: true, Section: "Universal life", Label: "Corridor", Kind: kindCorridor, Group: ulKeys, Default: "gpt",
		Help: "Least death benefit as a multiple of the account value, by attained age. GPT: the guideline premium test corridor. None: at least the account value. Table: factors by attained age (the nearest age outside the table)."},
	{Key: "universal_life.maturity_age", Blank: "one year past the last age of the COI table", Fill: true, Section: "Universal life", Label: "Maturity age", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "attained age",
		Help: "Attained age at which the contract matures and pays its account value. 0 (the default) is one year past the last age of the COI table (121 for a table that ends at 120)."},
	{Key: "universal_life.lapse_trigger", Fill: true, Section: "Universal life", Label: "Lapse when this runs out", Kind: kindChoice, Group: ulKeys, Defaulted: true,
		Options: names(assumptions.LapseOnAccountValue, assumptions.LapseOnNetCashValue), Default: "account_value",
		Help: "What running out puts a policy in default. 'account value': the account value. 'net cash value': the account value less the surrender charge and loans. Most contracts lapse when the net cash value runs out, after a 61-day grace period (2 months)."},
	{Key: "universal_life.grace_period_months", Blank: "no grace period: a policy in default lapses at once", Fill: true, Section: "Universal life", Label: "Grace period", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 0.0, Unit: "months",
		Help: "Whole months a policy in default stays in force before it lapses: its charges accrue as arrears, a death pays the death benefit less them, and a premium covering them cures it. 0 lapses it at once. A 61-day grace period is 2."},
	{Key: "universal_life.net_cash_value_trigger_from_policy_year", Blank: "from issue (policy year 1)", Fill: true, Section: "Universal life", Label: "Net cash value trigger from policy year", Kind: kindVNumber, Group: ulKeys, Defaulted: true, Default: 1.0, Unit: "policy year",
		Help: "With lapse on 'net cash value': the first policy year tested on it; before it, only an empty account value is a default. 1 tests from issue, defaulting a new sale whose surrender charge exceeds its account value; 11, for example, gives a no-lapse period."},

	{Key: "universal_life.secondary_guarantees", Blank: "none; a guarantee with no kind or duration holds nothing", Section: "Secondary guarantees", Label: "Secondary guarantees", Kind: kindVItemList, Group: optionalSGKeys, EmptyList: true,
		Default:   []any{map[string]any{"name": "sg_specified", "kind": "specified_premium", "lifetime": true, "specified_premium_annual": 1200.0}},
		ListPaths: []string{"coi.table", "minimum_premium_annual.table"},
		Help:      "No-lapse guarantees: a policy whose account value runs out stays in force while a guarantee still in its term passes its test. Add each guarantee below: its kind, its term, catch-up and its kind's terms."},
	{Key: "universal_life.test_frequency", Section: "Secondary guarantees", Label: "Test frequency", Kind: kindChoice, Group: optionalSGKeys,
		Options: names(assumptions.SGTestMonthly, assumptions.SGTestAnnual), Defaulted: true, Default: "monthly",
		Help: "'monthly': every guarantee is tested each month. 'annual': on policy anniversaries only, the result holding for the policy year."},
	{Key: "universal_life.zero_av_charges", Section: "Secondary guarantees", Label: "Charges at zero account value", Kind: kindChoice, Group: optionalSGKeys,
		Options: names(assumptions.SGWaive, assumptions.SGDeficit), Defaulted: true, Default: "waive",
		Help: "'waive': charges an empty account value cannot cover while a guarantee holds the policy are waived (the guarantee cost). 'deficit': they are carried outside the account value, repaid from later premiums, netted from the cash value, and paid off when the last guarantee ends."},
	{Key: "universal_life.deficit_interest_rate", Section: "Secondary guarantees", Label: "Deficit interest rate", Kind: kindVNumber, Group: optionalSGKeys, Default: 0.0, Unit: "annual",
		Help: "With charges at zero account value 'deficit' only: the annual effective rate the deficit grows at. Blank: 0."},
}

// fiaFields are the fixed_indexed_annuity block's keys. The keys it shares
// with an FDA's account_value block take the same labels and help.
var fiaFields = []assumptionField{
	{Key: "fixed_indexed_annuity.contract.market_value_adjustment", Blank: "no adjustment without a market rate; the reference rate is the fixed account’s guaranteed rate, or no adjustment when there is no fixed account", Section: "Market value adjustment", Label: "Market value adjustment", Kind: kindVMVA, Group: "fixed_indexed_annuity.contract.market_value_adjustment",
		PartBlanks: mvaPartBlanks(assumptions.ContractMVABlanks),
		Help:       "The adjustment compares the reference and market rates over the time left in the period. It applies to a surrender and to the part of a withdrawal above the free amount."},

	{Key: "fixed_indexed_annuity.premium_type", Fill: true, Section: "Fixed indexed annuity", Label: "Premium type", Kind: kindChoice, Group: fiaKeys,
		Options: names(assumptions.SinglePremium, assumptions.FlexiblePremium), Defaulted: true, Default: "single",
		Help: "'single': one premium at issue (every record single premium, paying 1 year). 'flexible': premiums by a mode over the premium-paying years, split over a policy's strategies in proportion to their values. One choice for the whole product."},
	{Key: "fixed_indexed_annuity.strategies", Blank: "no strategies", Fill: true, Section: "Fixed indexed annuity", Label: "Index strategies", Kind: kindVItemList, Group: fiaKeys,
		Default: []any{map[string]any{"name": "FIXED", "method": "fixed", "declared_rate_by_policy_year": []any{0.03}}},
		Help:    "The strategies a policy's account value can be held in. Add each one below: its name (as the in-force strategies field names it), its crediting method, its term and its rates by policy year."},
	{Key: optionalFIAAlloc, Section: "Fixed indexed annuity", Label: "Default premium allocation", Kind: kindVItemList, Group: optionalFIAAlloc,
		Default: map[string]any{},
		Help:    "Share of each premium for each strategy, by strategy name, summing to 1, for a policy whose strategy values are all 0 (a new sale, or a record holding none yet). A record's own allocation comes first, then its strategy values' shares. Blank: equal shares."},
	{Key: "fixed_indexed_annuity.rider_fee_pct_of_av", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Rider fee", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "share of account value a year",
		Help: "Annual share of the account value deducted monthly for riders, beside a GLWB's fee on its benefit base."},
	{Key: "fixed_indexed_annuity.hedge.cash_flows", Blank: "off: the hedge is not in the projection", Section: "Fixed indexed annuity", Label: "Hedge cash flows", Kind: kindBool, Group: fiaKeys,
		Help: "On: each index strategy buys its term's options at the term's start, at its option budget on its account value then, and receives their payoff at the term's end, the credited rate less the floor on the same value. Both are in the net cash flow. Fixed strategies are not hedged, and the hedge is not ceded."},
	{Key: "fixed_indexed_annuity.hedge.term_in_progress_payoff", Blank: "not included", Section: "Fixed indexed annuity", Label: "Payoff of options held at the valuation date", Kind: kindBool, Group: fiaKeys,
		Help: "Included: the options bought before the valuation date for the term in progress pay off at its end, on each strategy's account value at the valuation date. Read only with the hedge's cash flows on."},
	{Key: "fixed_indexed_annuity.contract.annuitization_purchase.mortality", TableKind: yamlx.TableKindMortality, Blank: "an annuity certain (no mortality)", Section: "Fixed indexed annuity", Label: "Annuitization purchase mortality", Kind: kindVPath, Group: fiaKeys,
		Help: "The table (CSV) of the contract's guaranteed annuity purchase basis: what the account value buys on annuitization. Read only by the US statutory reserve (CARVM), which needs it; the projection does not read it."},
	{Key: "fixed_indexed_annuity.contract.annuitization_purchase.current_rates_if_better", Blank: "no", Section: "Fixed indexed annuity", Label: "Current purchase rates if better", Kind: kindBool, Group: fiaKeys,
		Help: "Contract guarantees future current annuity purchase rates if better than the table. US statutory AG33 then holds at least 93% of the accumulation fund (or a smaller expense allowance specified in the valuation band)."},
	{Key: "fixed_indexed_annuity.contract.annuitization_purchase.rate", Blank: "0", Section: "Fixed indexed annuity", Label: "Annuitization purchase rate", Kind: kindVNumber, Group: fiaKeys, Unit: "annual",
		Help: "The interest rate of the contract's guaranteed annuity purchase basis (a whole life annuity-due). Read only by the US statutory reserve (CARVM); the projection does not read it."},
	{Key: "fixed_indexed_annuity.contract.future_premium_rate_guarantee", Section: "Fixed indexed annuity", Label: "Rates guaranteed on future premiums", Kind: kindBool, Group: fiaKeys,
		Help: "Whether the contract guarantees its interest rates on premiums paid after issue. Read only by the US statutory reserve (CARVM): a flexible premium contract needs it, as the annuity valuation rate adds 0.05 to its weight without the guarantee."},
	{Key: "fixed_indexed_annuity.contract.surrender_charge_by_policy_year", Blank: "no surrender charge", Fill: true, Section: "Fixed indexed annuity", Label: "Surrender charge by policy year", Kind: kindVVectorEnding, Group: fiaKeys, VecStart: 1, Unit: "share of account value",
		Default: []any{0.09, 0.08, 0.07, 0.06, 0.05, 0.04, 0.03},
		Help:    "Share of the account value charged on full surrender, by policy year."},
	{Key: "fixed_indexed_annuity.contract.free_withdrawal", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Free withdrawal", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "share of account value",
		Help: "Share of the account value that can be taken out each year without a surrender charge: a full surrender is charged only on the rest. 0 charges the whole account value."},
	{Key: "fixed_indexed_annuity.contract.free_withdrawal_on_full_surrender", Blank: "yes", Fill: true, Section: "Fixed indexed annuity", Label: "Free withdrawal also applies on full surrender", Kind: kindBool, Group: fiaKeys,
		Defaulted: true, Default: true,
		Help: "Yes: a full surrender is charged only on the account value above the free amount. No: it is charged on all of it, and the free amount is allowed only as a partial withdrawal."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.premium_pct", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Minimum cash value % of premium", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "share of premiums",
		Help: "Guaranteed minimum cash value: this share of premiums, less withdrawals and the fee, accumulated at the rate below (0.875 under the standard nonforfeiture law). 0: none."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.rate", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Minimum cash value rate", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "annual",
		Help: "Rate the minimum cash value accumulates at (1% to 3% under the standard nonforfeiture law)."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.annual_fee", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Minimum cash value fee", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "$ / year",
		Help: "Per contract per year, taken off the minimum cash value."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.fee_timing", Section: "Fixed indexed annuity", Label: "Minimum cash value fee timing", Kind: kindChoice, Group: fiaKeys,
		Options: assumptions.MinimumFeeTimingValues,
		Help:    "When the fee comes off the minimum: monthly (a twelfth each month), start_of_year or end_of_year (the whole fee once a policy year, as Model 805 reads it)."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.premium_tax_pct", Blank: "0", Section: "Fixed indexed annuity", Label: "Minimum cash value premium tax", Kind: kindVNumber, Group: fiaKeys, Unit: "share of premiums",
		Help: "Premium tax paid, a share of each premium, taken off the minimum with the premium and accumulated (Model 805)."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.redetermination.every_years", Blank: "no redetermination", Section: "Fixed indexed annuity", Label: "Minimum cash value rate redetermined every", Kind: kindVNumber, Group: fiaKeys, Unit: "years",
		Help: "With a Model 805 rate: the rate is redetermined this many policy years from issue, from the series below, and the minimum carried forward at the new rate."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.redetermination.cmt_series", Section: "Fixed indexed annuity", Label: "Redetermination CMT series", Kind: kindPath, Group: fiaKeys,
		Help: "A CSV year,<5-year CMT> the redetermined rates are read from. A year the series does not list keeps the rate in force."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.mortality", TableKind: yamlx.TableKindMortality, Blank: "an annuity certain (no mortality)", Section: "Fixed indexed annuity", Label: "Maturity income mortality", Kind: kindVPath, Group: fiaKeys,
		Help: "Model 805 Sections 5 and 8: the table (CSV) of the contract's annuity purchase basis. The policy summary then has maturity_paid_up_income, the minimum annual income at the deemed maturity."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.rate", Blank: "0", Section: "Fixed indexed annuity", Label: "Maturity income rate", Kind: kindVNumber, Group: fiaKeys, Unit: "annual",
		Help: "The interest rate of the contract's annuity purchase basis."},
	{Key: "fixed_indexed_annuity.contract.minimum_cash_value.maturity_income.maturity_years", Blank: "the deemed maturity", Section: "Fixed indexed annuity", Label: "Maturity income maturity", Kind: kindVNumber, Group: fiaKeys, Unit: "years",
		Help: "The contract's maturity, in years from issue. Left out: the deemed maturity, the later of the anniversary after age 70 and the 10th anniversary."},
	{Key: "fixed_indexed_annuity.contract.annuitization_rate", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Annuitization rate", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "annual",
		Help: "Constant annual share of contracts that annuitize. Their account value is paid out that month as an annuitization benefit (a cash flow, in the reserves and statements); no payout annuity is projected."},
	{Key: "fixed_indexed_annuity.contract.partial_withdrawal_by_policy_year", Fill: true, Section: "Fixed indexed annuity", Label: "Partial withdrawals by policy year", Kind: kindVVector, Group: fiaKeys, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Annual share of the account value withdrawn in policy years 1, 2, …, pro rata from every strategy. Withdrawals take no surrender charge."},
	{Key: "fixed_indexed_annuity.contract.partial_withdrawal_table", Section: "Fixed indexed annuity", Label: "Partial withdrawals from a table", Kind: kindRateTable, Group: fiaKeys,
		Help: "A CSV in long format, in place of the shares by policy year: key columns (in-force fields or attributes), policy_year and rate, one row per combination per policy year. A key column of numbers applies from its value up to the next one; a record with no row runs as if the rates were left blank, and the run goes ahead (the run log counts it)."},
	{Key: "fixed_indexed_annuity.contract.policy_fee", Blank: "0", Fill: true, Section: "Fixed indexed annuity", Label: "Policy fee", Kind: kindVNumber, Group: fiaKeys, Defaulted: true, Default: 0.0, Unit: "$ / year",
		Help: "Per contract per year, deducted monthly from the account value, pro rata from every strategy."},
	{Key: "fixed_indexed_annuity.contract.glwb", Blank: "no withdrawals and no use (0 at every age)", Section: "GLWB rider", Label: "Lifetime income riders", Kind: kindVItemList, Group: "fixed_indexed_annuity.contract.glwb", ListPaths: []string{"withdrawal_pct_table"},
		Default: map[string]any{"withdrawal_pct_by_age": []any{map[string]any{"age": 65, "value": 0.05}}, "utilization_by_age": []any{map[string]any{"age": 65, "value": 1.0}}},
		Help:    "Guaranteed lifetime withdrawal benefit: a benefit base that rolls up and steps up, and guaranteed withdrawals from it, paid by the company for life once the account value runs out. One rider every policy holds, or several designs, each policy holding the one its in-force glwb_rider names."},
}

// dividendFields are the dividends block's keys: a participating whole life
// or preneed line. accumulation_rate is a specified rate here; a rate read
// from an interest rate scenario tenor ({tenor: 5y, ...}) is set in the file.
var dividendFields = []assumptionField{
	{Key: "dividends.method", Section: "Dividends", Label: "Dividend method", Kind: kindChoice, Group: optionalDivKeys,
		Options: assumptions.DividendMethods, Defaulted: true, Default: assumptions.DividendMethodScale,
		Help: "'scale': the dividend scale below, as declared by the company (an input, not calculated). 'reversionary bonus': bonuses declared as a share of the sum assured and of the bonuses attached, attached to the policy. A product takes one or the other."},
	{Key: "dividends.option", Section: "Dividends", Label: "Dividend option", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.DividendOptionValues, Defaulted: true, Default: assumptions.DividendOptionInforce,
		Help: "How policyholders take their dividends. 'inforce': each policy's dividend_option in the in-force file (blank: paid-up additions). Any other: every policy takes that option, and the in-force file's dividend_option is not read."},
	{Key: "dividends.scale.table", Blank: "no dividends (a scale of 0)", Section: "Dividends", Label: "Dividend scale", Kind: kindVPath, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Default: "",
		Help: "Dividend per 1,000 of face paid at the end of each policy year, by issue age and policy year. An issue age or policy year outside the table stops the run."},
	{Key: "dividends.pua_scale.table", Blank: "the dividend scale", Section: "Dividends", Label: "PUA dividend scale", Kind: kindVPath, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: "",
		Help: "Dividend per 1,000 of paid-up additions face: by issue age and policy year, as the dividend scale, or by attained age with PUA scale by 'attained age'. Blank: the dividend scale."},
	{Key: "dividends.pua_scale_by", Section: "Dividends", Label: "PUA scale by", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.PUAScaleByValues, Defaulted: true, Default: assumptions.PUAScaleByValues[0],
		Help: "'issue age duration': the PUA scale by the base policy's issue age and policy year. 'attained age': by the attained age in the policy year ending, from the PUA scale table, which is then needed."},
	{Key: "dividends.dividend_scale_scalar", Blank: "the scale as given (1)", Section: "Dividends", Label: "Dividend scale scalar", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: 1.0, Unit: "× scale",
		Help: "Multiplies every dividend (1.00 = scale as declared; 0.8 = a 20% cut). The sensitivity lever."},
	{Key: "dividends.first_dividend_year", Blank: "policy year 2", Section: "Dividends", Label: "First dividend year", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: 2.0,
		Help: "The first policy year at whose end a dividend is paid (1 for a product with a first-year dividend)."},
	{Key: "dividends.dividends_on_paid_up", Section: "Dividends", Label: "Dividends on reduced paid-up", Legacy: true, OmitDefault: true, Kind: kindBool, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Defaulted: true, Default: false,
		Help: "Reduced paid-up is not supported: a lapse takes the cash value or extended term (When a policy stops paying). The loader refuses true; false is accepted and ignored."},
	{Key: "dividends.pua_purchase_rate.table", Blank: "1 per 1 of paid-up addition (bought at its face)", Section: "Dividends", Label: "PUA purchase rate table", Kind: kindVPath, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Default: "",
		Help: "Single premium per 1 of paid-up additions face, by attained age. A dividend buying paid-up additions buys the dividend divided by the rate."},
	{Key: "dividends.pua_purchase_age", Section: "Dividends", Label: "PUA purchase age", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.PUAPurchaseAgeValues, Defaulted: true, Default: assumptions.PUAPurchaseAgeValues[0],
		Help: "The attained age PUAs are bought at: next, the age in the policy year starting (issue age + policy year ended; the default), or last, the age in the policy year ended."},
	{Key: "dividends.pua_cash_value_rate.table", Section: "Dividends", Label: "PUA cash value rate table", Kind: kindVPath, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: "",
		Help: "Cash value per 1 of paid-up additions face, by attained age, same layout. Blank applies the purchase rate table."},
	{Key: "dividends.accumulation_rate", Blank: "0", Section: "Dividends", Label: "Accumulation rate", Kind: kindVRate, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Default: 0.03, Unit: "annual",
		Help:  "Annual effective rate dividend accumulations earn.",
		Floor: &fieldPart{Name: "Guaranteed minimum accumulation rate", Help: "Dividends left on deposit never earn less than this, whatever the scenario."}},
	{Key: "dividends.scale_scalar_by_calendar_year", Section: "Dividends", Label: "Scale changes from a calendar year", Kind: kindMap, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Unit: "× scale",
		Help: "Scales by calendar year of declaration: 2027 with 0.90 cuts every dividend declared from 2027 by 10%, whatever the policy's duration. Each holds until the next, on top of the dividend scale scalar, terminal dividends too unless they have a scalar of their own."},
	{Key: "dividends.accumulation_withdrawal_by_policy_year", Section: "Dividends", Label: "Accumulation withdrawals by policy year", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Annual share of the accumulation balance withdrawn, by policy year, taken monthly."},
	{Key: "dividends.terminal_dividend_per_1000_by_policy_year", Section: "Dividends", Label: "Terminal dividend per 1,000 by policy year", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Terminal dividend per 1,000 of face paid on death or surrender, by policy year."},
	{Key: "dividends.terminal_dividend_from_year", Blank: "policy year 1", Section: "Dividends", Label: "Terminal dividend from policy year", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: 1.0,
		Help: "The first policy year a terminal dividend is paid in."},
	{Key: "dividends.terminal_dividend_scalar", Section: "Dividends", Label: "Terminal dividend scalar", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodScale, Default: 1.0, Unit: "× terminal scale",
		Help: "Multiplies every terminal dividend. Blank: the dividend scale scalar, so a scale cut cuts terminal dividends too."},
	{Key: "dividends.terminal_dividend_on_maturity", Section: "Dividends", Label: "Terminal dividend at maturity", Kind: kindBool, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Defaulted: true, Default: false,
		Help: "Yes: the terminal dividend is also paid when cover ends. No: only on death or surrender."},
	{Key: "dividends.premium_credit_on_exit", Section: "Dividends", Label: "Premium credit on exit", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.CreditOnExitValues, Defaulted: true, Default: assumptions.CreditOnExitValues[0],
		Help: "The premium credit of a policy that dies, lapses or elects reduced paid-up. 'refund': paid in cash then. 'next anniversary': paid in cash at the next anniversary. 'forfeit': dropped. At the end of cover every credit is paid in cash."},
	{Key: "dividends.premium_reduction_without_premiums", Section: "Dividends", Label: "Premium reduction with no premiums", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.ReductionWithoutPremiumsValues, Defaulted: true, Default: assumptions.ReductionWithoutPremiumsValues[0],
		Help: "A premium reduction dividend on a policy with no premium due in the next policy year. 'hold': a credit paid in cash at the next anniversary, without interest. 'cash': paid at the anniversary. 'pua': buys paid-up additions."},
	{Key: "dividends.anniversary_exits_get_dividend", Section: "Dividends", Label: "Anniversary exits get the dividend", Kind: kindBool, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Defaulted: true, Default: false,
		Help: "Yes: policies that lapse or elect reduced paid-up in the anniversary month get that year's dividend, a lapse in cash. No: only the survivors do."},
	{Key: "dividends.post_mortem_dividend", Section: "Dividends", Label: "Post-mortem dividend", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.PostMortemValues, Defaulted: true, Default: assumptions.PostMortemValues[0],
		Help: "Dividend paid with the death benefit on a death mid-year. 'none': no dividend. 'full': the year's dividend. 'pro rata': its share of the year gone at death."},
	{Key: "dividends.interest_adjustment.dividend_rate", Blank: "0", Section: "Dividends", Label: "Dividend interest rate", Kind: kindVRate, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale, Default: 0.05, Unit: "annual",
		Help:  "The rate dividends are declared at, read at the start of each policy year. Read from the scenarios, each scenario has its own dividends.",
		Floor: &fieldPart{Name: "Floor", Help: "The dividend interest rate never goes below it. Blank: no floor."}},
	{Key: "dividends.interest_adjustment.scale_rate", Blank: "0", Section: "Dividends", Label: "Rate the scale was built on", Kind: kindVNumber, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale, Default: 0.05, Unit: "annual",
		Help: "The dividend interest rate behind the scale: at this rate the dividends are the scale's."},
	{Key: "dividends.interest_adjustment.base.kind", Section: "Dividends", Label: "Interest base", Kind: kindChoice, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.InterestBaseKinds, Defaulted: true, Default: assumptions.InterestBaseKinds[0],
		Help: "What the rate difference is applied to. 'cash value': the cash value at the start of the year plus the year's premiums. 'reserve table': the reserve at the end of the year before plus the net premium, per 1,000 of face, from the tables below."},
	{Key: "dividends.interest_adjustment.base.table", Section: "Dividends", Label: "Reserve table", Kind: kindPath, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: "",
		DependsOn: &dependsOn{Key: "dividends.interest_adjustment.base.kind", Values: []string{"reserve_table"}},
		Help:      "Reserve per 1,000 of face at the end of each policy year, by issue age and policy year, as the dividend scale."},
	{Key: "dividends.interest_adjustment.base.net_premium.table", Section: "Dividends", Label: "Net premium table", Kind: kindPath, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale, Defaulted: true, Default: "",
		DependsOn: &dependsOn{Key: "dividends.interest_adjustment.base.kind", Values: []string{"reserve_table"}},
		Help:      "Net premium per 1,000 of face, by issue age. Blank: 0."},
	{Key: "dividends.interest_adjustment.pua_base", Section: "Dividends", Label: "Adjust PUA dividends", Kind: kindChoice, Group: optionalDivIAKeys, Method: assumptions.DividendMethodScale,
		Options: assumptions.InterestPUABases, Defaulted: true, Default: assumptions.InterestPUABases[0],
		Help: "'none': the PUA dividend is the PUA scale's. 'pua cash value': it also gets the dividend rate less the scale rate, times the PUA cash value at the start of the year."},
	{Key: "dividends.bonus.kind", Section: "Reversionary bonuses", Label: "Bonus kind", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Options: assumptions.BonusKinds, Defaulted: true, Default: "compound",
		Help: "'simple': the rate times the sum assured. 'compound': the rate times the sum assured plus the bonuses attached. 'super compound': the rate times the sum assured, plus the rate on bonuses times the bonuses attached."},
	{Key: "dividends.bonus.rate_by_policy_year", Blank: "none", Section: "Reversionary bonuses", Label: "Bonus rate by policy year", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, VecStart: 1, Default: []any{0.02},
		Help: "The bonus declared at the end of policy years 1, 2, …: 0.02 is 2%, or 20 per 1,000 of sum assured. An input: the company's declarations."},
	{Key: "dividends.bonus.rate_on_bonuses_by_policy_year", Blank: "none", Section: "Reversionary bonuses", Label: "Rate on bonuses attached by policy year", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, VecStart: 1, Default: []any{0.03},
		DependsOn: &dependsOn{Key: "dividends.bonus.kind", Values: []string{"super_compound"}},
		Help:      "With 'super compound' only, and needed there: the rate on the bonuses already attached, by policy year."},
	{Key: "dividends.bonus.rate_by_declaration", Section: "Reversionary bonuses", Label: "Bonus rates declared from a date", Kind: kindVItemList, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Defaulted: true,
		Help: "Each entry, a date with its rate (and rate on bonuses for 'super compound'), sets the rate declared at every anniversary from that date to the next entry's. Before the first, the rates by policy year apply. An interim bonus takes its year's rate."},
	{Key: "dividends.bonus.declared_at", Section: "Reversionary bonuses", Label: "Bonus declared at", Legacy: true, Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Options: assumptions.BonusDeclaredValues, Defaulted: true, Default: assumptions.BonusDeclaredValues[0],
		Help: "'anniversary': each bonus is declared and vests at the policy anniversary ending its year."},
	{Key: "dividends.bonus.first_bonus_year", Blank: "policy year 1", Section: "Reversionary bonuses", Label: "First bonus year", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Defaulted: true, Default: 1.0,
		Help: "The first policy year at whose end a bonus is declared (and in which an interim bonus is paid)."},
	{Key: "dividends.bonus.interim_bonus", Section: "Reversionary bonuses", Label: "Bonus for the year of death", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Options: assumptions.InterimBonusValues, Defaulted: true, Default: assumptions.InterimBonusValues[0],
		Help: "The bonus paid with the death benefit, once, on a death between declarations; never on surrender. 'pro rata': the year's bonus times the share of the year gone. 'full': the year's bonus, for every policy year begun from the first bonus year. 'none': no bonus."},
	{Key: "dividends.bonus.cash_value_rate.table", Blank: "attached bonuses have no cash value", Section: "Reversionary bonuses", Label: "Bonus cash value table", Kind: kindVPath, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Default: "",
		Help: "Cash value per 1 of attached bonus, by years to maturity (policies with a term) or by attained age; the table's index says which. Outside the table the nearest rate applies."},
	{Key: "dividends.bonus.bonuses_on_paid_up", Section: "Reversionary bonuses", Label: "Bonuses on reduced paid-up", Legacy: true, OmitDefault: true, Kind: kindBool, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Defaulted: true, Default: false,
		Help: "Reduced paid-up is not supported: a lapse takes the cash value or extended term (When a policy stops paying). The loader refuses true; false is accepted and ignored."},
	{Key: "dividends.terminal_bonus.pct_of_total_by_policy_year", Section: "Reversionary bonuses", Label: "Terminal bonus by policy year", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, VecStart: 1, Defaulted: true, Default: []any{},
		Help: "Terminal bonus as a share of the base below (the sum assured plus the bonuses attached, unless changed) at exit, by policy year."},
	{Key: "dividends.terminal_bonus.base", Section: "Reversionary bonuses", Label: "Terminal bonus based on", Kind: kindChoice, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Options: assumptions.TerminalBonusBases, Defaulted: true, Default: assumptions.TerminalBonusBases[0],
		Help: "What the terminal bonus share is of. 'sa plus attached': the sum assured plus the bonuses attached. 'sa': the sum assured. 'attached': the bonuses attached only. The terminal bonus per 1,000 below is always on the sum assured."},
	{Key: "dividends.terminal_bonus.per_1000_of_sa_by_policy_year", Section: "Reversionary bonuses", Label: "Terminal bonus per 1,000 of sum assured", Kind: kindVVector, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, VecStart: 1, Defaulted: true, Default: []any{}, Unit: "per 1,000",
		Help: "In place of the share above: the terminal bonus per 1,000 of sum assured, by policy year. It stays fixed when bonus rates change; a share of attached bonuses moves with them."},
	{Key: "dividends.terminal_bonus.pct_by_declaration", Section: "Reversionary bonuses", Label: "Terminal bonus declared from a date", Kind: kindVItemList, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Defaulted: true,
		Help: "Each entry, a date with its terminal bonus share, applies to every exit from that date to the next entry's, whatever the policy year; an exit is dated at the end of its month. Before the first, the terminal bonus by policy year applies."},
	{Key: "dividends.terminal_bonus.per_1000_by_declaration", Section: "Reversionary bonuses", Label: "Terminal bonus per 1,000 declared from a date", Kind: kindVItemList, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Defaulted: true,
		Help: "With the terminal bonus per 1,000 of sum assured: each entry, a date with its amount per 1,000, applies as the share's declarations above."},
	{Key: "dividends.terminal_bonus.on", Section: "Reversionary bonuses", Label: "Terminal bonus paid on", Kind: kindText, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, List: true, Defaulted: true, Default: "death, maturity",
		Help: "The exits a terminal bonus is paid on: death, maturity (or cover ending) and surrender, separated by commas (default death, maturity)."},
	{Key: "dividends.terminal_bonus.from_year", Blank: "policy year 1", Section: "Reversionary bonuses", Label: "Terminal bonus from policy year", Kind: kindVNumber, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus, Defaulted: true, Default: 1.0,
		Help: "The first policy year a terminal bonus is paid in."},
	{Key: "dividends.cash_bonus", Section: "Reversionary bonuses", Label: "Bonus paid in cash", Kind: kindBool, Group: optionalDivKeys, Method: assumptions.DividendMethodBonus,
		Defaulted: true, Default: false,
		Help: "Yes: each bonus is paid in cash when declared (a dividend paid) instead of attached. No: it is attached."},
}

// endowmentFields are the endowment block's keys (product endowment, which
// must have the block).
var endowmentFields = []assumptionField{
	{Key: "endowment.maturity_pct_of_face", Blank: "100% of the face", Fill: true, Section: "Endowment", Label: "Maturity benefit", Kind: kindVNumber, Group: endowmentKeys, Defaulted: true, Default: 1.0, Unit: "share of face",
		Help: "Paid at the end of the term, after that month's deaths and lapses, as a share of the face. With dividends, the paid-up additions and the dividend accumulations are paid with it."},
	{Key: "endowment.survival_benefits", Blank: "none", Fill: true, Section: "Endowment", Label: "Survival benefits", Kind: kindVItemList, Group: endowmentKeys, Defaulted: true, Default: []any{}, EmptyList: true,
		Help: "Money-back benefits, each paid at the end of its policy year to the policies in force then, before the end of the term. Add each below, in increasing policy years: its year and share of face. Those due before the valuation date count as paid."},
	{Key: "endowment.face_after_survival_benefit", Fill: true, Section: "Endowment", Label: "Death benefit after a survival benefit", Kind: kindChoice, Group: endowmentKeys,
		Options: assumptions.FaceAfterSurvivalValues, Defaulted: true, Default: assumptions.FaceAfterSurvivalValues[0],
		Help: "'unchanged': the death benefit stays the full face. 'reduced': it falls by the share of face paid as survival benefits, from the month after each; the survival benefits must then add up to at most 1."},
	{Key: "endowment.death_benefit", Fill: true, Section: "Endowment", Label: "Death benefit", Kind: kindChoice, Group: endowmentKeys,
		Options: assumptions.EndowmentDeathBenefitValues, Defaulted: true, Default: assumptions.EndowmentDeathBenefitValues[0],
		Help: "'face': the face, with any growth, grading or return of premium. 'none': a pure endowment, with no benefit on death; deaths still leave the projection."},
}

// iswlFields are the interest_sensitive_whole_life block's keys.
var iswlFields = []assumptionField{
	{Key: "interest_sensitive_whole_life.accumulation_rate", Blank: "a rate of 0, re-declared every month, with a floor of 0", Fill: true, Section: "Interest-sensitive whole life", Label: "Accumulation rate", Kind: kindVCrediting, Group: iswlKeys,
		Default: map[string]any{"guarantee_months": 12, "stub": map[string]any{"rate": 0.02}, "renewal": map[string]any{"rate": 0.02}, "floor": 0.015},
		Help:    "The rate the policy fund is credited at, declared each guarantee period from issue: 12 months for an annual reset, 60 or 120 for a 5- or 10-year guarantee. Held between the guaranteed minimum and the ceiling."},
	{Key: "interest_sensitive_whole_life.guaranteed_rate", Blank: "the accumulation rate's guaranteed minimum (0 when blank)", Fill: true, Section: "Interest-sensitive whole life", Label: "Guaranteed rate", Kind: kindVNumber, Group: iswlKeys, Default: 0.015, Unit: "annual",
		Help: "The guaranteed basis: the guaranteed fund is the fund rolled forward at this rate with the same charges, and the fund's excess over it is the excess interest. With paid-up additions it must equal the accumulation rate's floor."},
	{Key: "interest_sensitive_whole_life.coi.table", Blank: "no cost of insurance", Fill: true, Section: "Interest-sensitive whole life", Label: "COI rate table", Kind: kindVPath, Group: iswlKeys, Default: "",
		Help: "Select and ultimate COI rate CSV on the guaranteed basis, laid out as a mortality table: annual rates per 1,000 of net amount at risk."},
	{Key: "interest_sensitive_whole_life.coi.scalar", Blank: "1 × the table", Fill: true, Section: "Interest-sensitive whole life", Label: "COI scalar", Kind: kindVNumber, Group: iswlKeys, Defaulted: true, Default: 1.0, Unit: "× table",
		Help: "Multiplies every COI rate (1.00 = table as given)."},
	{Key: "interest_sensitive_whole_life.coi.additive", Blank: "0", Fill: true, Section: "Interest-sensitive whole life", Label: "COI addition to the rate", Kind: kindVNumber, Group: iswlKeys, Defaulted: true, Default: 0.0, Unit: "annual, per 1 of NAR",
		Help: "Added to the annual COI rate after the table and scale: 0.0005 is 0.5 per 1,000 of net amount at risk. The total rate is never below 0."},
	{Key: "interest_sensitive_whole_life.premium_load_by_policy_year", Blank: "none", Fill: true, Section: "Interest-sensitive whole life", Label: "Premium load by policy year", Kind: kindVVector, Group: iswlKeys, VecStart: 1, Default: []any{},
		Help: "Share of each premium kept by the company before it reaches the fund, by policy year. A single premium is loaded too (the initial charge)."},
	{Key: "interest_sensitive_whole_life.policy_fee_monthly", Blank: "0", Fill: true, Section: "Interest-sensitive whole life", Label: "Policy fee", Kind: kindVNumber, Group: iswlKeys, Default: 0.0, Unit: "per month",
		Help: "Per policy, deducted from the fund (and the guaranteed fund) each month."},
	{Key: "interest_sensitive_whole_life.pct_of_fund_annual", Blank: "0", Fill: true, Section: "Interest-sensitive whole life", Label: "Charge % of fund", Kind: kindVNumber, Group: iswlKeys, Default: 0.0, Unit: "share of fund a year",
		Help: "Annual share of the fund, deducted monthly."},
	{Key: "interest_sensitive_whole_life.increase", Fill: true, Section: "Interest-sensitive whole life", Label: "Excess interest", Kind: kindChoice, Group: iswlKeys,
		Options: names(assumptions.ISWLPaidUpAdditions, assumptions.ISWLCreditedToFund), Defaulted: true, Default: "paid_up_additions",
		Help: "'paid up additions': the fund's excess over the guaranteed fund buys increased sum assured. 'credited to fund': it stays in the fund, and the death benefit floor at the fund does the work (the bank-channel single premium design)."},
	{Key: "interest_sensitive_whole_life.conversion", Fill: true, Section: "Interest-sensitive whole life", Label: "Conversion", Kind: kindChoice, Group: iswlKeys,
		Options: names(assumptions.ISWLConvertAnnual, assumptions.ISWLConvertMonthly), Defaulted: true, Default: "annual",
		Help: "When excess interest is converted. 'annual': at each policy anniversary. 'monthly': every month-end."},
	{Key: "interest_sensitive_whole_life.pua_purchase_rate.table", Blank: "1 per 1 of increased sum assured (bought at its face)", Fill: true, Section: "Interest-sensitive whole life", Label: "Increased sum assured purchase rate table", Kind: kindVPath, Group: iswlKeys, Default: "",
		Help: "Single premium per 1 of increased sum assured, by attained age, the contract's own 増加保険金 factors. Read with 'paid up additions'. With 'credited to fund', it values any increased sum assured a record holds when no cash value table is given."},
	{Key: "interest_sensitive_whole_life.pua_cash_value_rate.table", Fill: true, Section: "Interest-sensitive whole life", Label: "Increased sum assured cash value table", Kind: kindVPath, Group: iswlKeys, Defaulted: true, Default: "",
		Help: "Cash value per 1 of increased sum assured, by attained age, as the purchase rate table. Kept with 'credited to fund': a record holding increased sum assured still needs its cash value. Blank: the purchase rate table."},
	{Key: "interest_sensitive_whole_life.death_benefit_fund_factor", Blank: "1", Fill: true, Section: "Interest-sensitive whole life", Label: "Death benefit floor × fund", Kind: kindVNumber, Group: iswlKeys, Defaulted: true, Default: 1.0, Unit: "× fund",
		Help: "The death benefit is at least the fund times this factor: 1.0, or 1.01 to 1.05 on some contracts."},
	{Key: "interest_sensitive_whole_life.surrender_charge_by_policy_year", Blank: "no surrender charge", Fill: true, Section: "Interest-sensitive whole life", Label: "Surrender charge by policy year", Kind: kindVVectorEnding, Group: iswlKeys, VecStart: 1, Default: []any{},
		Help: "Share of the fund charged on surrender, by policy year. Blank: no charge, or the charge per 1,000 below."},
	{Key: "interest_sensitive_whole_life.surrender_charge_per_1000.table", Fill: true, Section: "Interest-sensitive whole life", Label: "Surrender charge per 1,000 table", Kind: kindVPath, Group: iswlKeys, Defaulted: true, Default: "",
		Help: "In place of the share of the fund: a charge per 1,000 of base sum assured, by issue age and policy year. Blank: none."},
	{Key: "interest_sensitive_whole_life.surrender_value_factor_while_paying", Blank: "1", Fill: true, Section: "Interest-sensitive whole life", Label: "Surrender value factor while paying", Kind: kindVNumber, Group: iswlKeys, Defaulted: true, Default: 1.0, Unit: "× surrender value",
		Help: "Scales the fund's surrender value during the premium-paying period: 0.70 for a low-cash-value design (低解約返戻金型), 1 for none. The increased sum assured's cash value is not scaled."},
	{Key: "interest_sensitive_whole_life.rpu_on_lapse", Fill: true, Section: "Interest-sensitive whole life", Label: "Reduced paid-up on lapse", Legacy: true, Kind: kindChoice, Group: iswlKeys,
		Options: []string{"false"}, Defaulted: true, Default: "false",
		Help: "Not available in Actuarigo for interest-sensitive whole life: a lapse takes the cash value."},
	{Key: "interest_sensitive_whole_life.market_value_adjustment", Blank: "no adjustment (a blank market rate)", Section: "Interest-sensitive whole life", Label: "Market value adjustment", Kind: kindVMVA, Group: optionalISWLMVA,
		PartBlanks: mvaPartBlanks(assumptions.ISWLMVABlanks),
		Default:    map[string]any{"renews": true, "market_rate": map[string]any{"tenor": "10y", "scalar": 1.0, "spread": 0.0}},
		Help:       "Adjusts the fund's surrender value first, comparing the accumulation rate declared for the guarantee period with the market rate today, compounded over the years left. The period is the accumulation rate's guarantee period (if set here, it must be the same). Death benefits, withdrawals and increased sum assured take none. Needs a % of fund surrender charge."},
}

// ruleDims are the policy characteristics a rule can match on, in the order
// they are written: the loader's.
var ruleDims = assumptions.BuiltinRuleKeys()

// holdingRules marks a varies-by field whose rules match asset holdings
// (assumptionField.Rules); holdingRuleDims are the holding keys a rule can
// match on, in the order they are written (the loader's). A holdings attribute is any
// other condition, offered from the portfolio's holdings layouts (spec 19).
const holdingRules = "holdings"

var holdingRuleDims = assumptions.HoldingRuleKeys()

// rule is one Varying rule as the page edits it. A flat value is one rule
// with no conditions.
type rule struct {
	When  map[string]any `json:"when"`
	Value any            `json:"value"`
	// Raw, when set, is the whole assumption as the file gives it, in a
	// form the page cannot edit (a value read from the in-force file:
	// from_inforce, codes): the page shows it read-only, and it is written
	// back as it was. The assumption is then this one rule.
	Raw any `json:"raw,omitempty"`
	// NoValue, on a save, writes a rule with no value (linkBlankRows).
	NoValue bool `json:"-"`
}

// rawYAML is a value to write back as the file gave it (rule.Raw).
type rawYAML struct{ v any }

// rawRules is a Varying node as one Raw rule when the page cannot edit it:
// it reads values from the in-force file (from_inforce, codes, default).
func rawRules(node any) ([]rule, bool) {
	isValueKey := func(m map[string]any) bool {
		for _, k := range []string{"from_inforce", "from_table", "codes", "default", yamlx.FromBaseKey} {
			if _, ok := m[k]; ok {
				return true
			}
		}
		return false
	}
	switch x := node.(type) {
	case map[string]any:
		if isValueKey(x) {
			return []rule{{When: map[string]any{}, Raw: x}}, true
		}
	case []any:
		for _, item := range x {
			if m, ok := item.(map[string]any); ok && isValueKey(m) {
				return []rule{{When: map[string]any{}, Raw: x}}, true
			}
		}
	}
	return nil, false
}

// parseAssumptions reads a liability assumptions file into form values:
// field key → value (text or number) or rule list (Varying kinds). Defaulted
// keys the file leaves out are nil.
func parseAssumptions(raw []byte) (map[string]any, error) {
	var doc map[string]any
	if err := yamlx.Unmarshal(raw, &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	yamlx.MoveMap(doc, assumptions.UpgradeMoves) // a format version 1 file's keys at their new places
	out := map[string]any{}
	method := assumptions.DividendMethodScale
	if m, ok := lookup(doc, "dividends.method"); ok {
		method = strings.ToLower(strings.TrimSpace(fmt.Sprint(m)))
	}
	for _, f := range assumptionFields {
		node, ok := lookup(doc, f.Key)
		if f.Method != "" && f.Method != method {
			ok = false // the other dividend method's key: none
		}
		if !ok {
			// A defaulted key the file leaves out takes its default (inside
			// post_level_term, only when the file has that block).
			out[f.Key] = nil
			if _, blockIn := lookup(doc, f.Group); f.Defaulted && (f.Group == "" || blockIn) {
				out[f.Key] = defaultValue(f)
			}
			continue
		}
		if !strings.HasPrefix(f.Kind, "v_") {
			out[f.Key] = canonicalBool(f, canonicalChoice(f, node))
			continue
		}
		if f.Kind == kindVItemList { // one list for every policy
			out[f.Key] = []rule{{When: map[string]any{}, Value: node}}
			continue
		}
		// A Model 805 formula is not a numeric rule. Keep the complete
		// formula when saving other terms, including the CMT series.
		if m, ok := node.(map[string]any); ok && strings.HasSuffix(f.Key, ".minimum_cash_value.rate") && m["model805"] != nil {
			out[f.Key] = []rule{{When: map[string]any{}, Raw: m}}
			continue
		}
		rules, err := toRules(node)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", f.Key, err)
		}
		out[f.Key] = rules
	}
	return out, nil
}

// canonicalBool is a yes/no field's value as the form holds it, true or
// false, whether the file writes it as a boolean or as text ("true").
func canonicalBool(f assumptionField, v any) any {
	if s, ok := v.(string); ok && f.Kind == kindBool {
		if b, err := strconv.ParseBool(strings.TrimSpace(s)); err == nil {
			return b
		}
	}
	return v
}

func lookup(doc map[string]any, key string) (any, bool) {
	var cur any = doc
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return nil, false
		}
		if cur, ok = m[part]; !ok {
			return nil, false
		}
	}
	return cur, true
}

// toRules turns a Varying node into rules, normalizing the conditions (one
// plan or a list → a list; M/F → male/female).
func toRules(node any) ([]rule, error) {
	node = withoutStops(node)
	if rules, ok := rawRules(node); ok {
		return rules, nil
	}
	list, ok := node.([]any)
	if !ok || len(list) == 0 {
		return []rule{{When: map[string]any{}, Value: node}}, nil
	}
	first, isMap := list[0].(map[string]any)
	if !isMap {
		return []rule{{When: map[string]any{}, Value: node}}, nil // a plain vector
	}
	if _, isRule := first["value"]; !isRule && (first["to_age"] != nil || first["share"] != nil) {
		return []rule{{When: map[string]any{}, Value: node}}, nil // attained age bands (the loader's isRuleList)
	}
	var out []rule
	for i, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, fmt.Errorf("rule %d is not a mapping", i+1)
		}
		r := rule{When: map[string]any{}, Value: m["value"]}
		for k, v := range m {
			switch k {
			case "value":
			case "sex":
				r.When[k] = normSex(fmt.Sprint(v))
			case "smoker":
				s := fmt.Sprint(v)
				if st, err := assumptions.ParseSmokerStatus(s); err == nil {
					s = string(st)
				}
				r.When[k] = s
			case "issue_age":
				r.When[k] = v
			case "plan", "cohort", "uw_class":
				var vals []string
				if l, ok := v.([]any); ok {
					for _, x := range l {
						vals = append(vals, fmt.Sprint(x))
					}
				} else {
					vals = []string{fmt.Sprint(v)}
				}
				if k == "uw_class" {
					for j, c := range vals {
						if uc, err := assumptions.ParseUWClass(c); err == nil {
							vals[j] = string(uc)
						}
					}
				}
				r.When[k] = vals
			default:
				if !slices.Contains(holdingRuleDims, k) && assumptions.CheckAttributeName(k) != nil && assumptions.CheckHoldingAttributeName(k) != nil {
					return nil, fmt.Errorf("rule %d: unknown key %q", i+1, k)
				}
				// A range on an in-force number attribute ({between: [lo,
				// hi]}, {at_least: x}, {at_most: x}) as it is.
				if m, ok := v.(map[string]any); ok {
					r.When[k] = m
					continue
				}
				// An in-force or holdings attribute, or a holding's kind,
				// rating, sector or portfolio: one value or a list, as plan.
				var vals []string
				if l, ok := v.([]any); ok {
					for _, x := range l {
						vals = append(vals, fmt.Sprint(x))
					}
				} else {
					vals = []string{fmt.Sprint(v)}
				}
				r.When[k] = vals
			}
		}
		out = append(out, r)
	}
	return out, nil
}

func normSex(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "m", "male":
		return "male"
	case "f", "female":
		return "female"
	}
	return s
}

// emitAssumptions writes form values as a liability assumptions YAML. Table
// and scale paths chosen in the page (absolute) are written relative to dir.
func emitAssumptions(values map[string]any, dir string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`# Liability assumptions, saved by the Actuarigo GUI assumption manager.
# Rates are decimals (0.05 = 5%), annual effective. Paths are relative to this file.
#
# A Varying assumption is one value for every policy, or a list of rules
#   - {sex: male, issue_age: [0, 59], plan: [A1, A2], uw_class: preferred, smoker: nonsmoker, cohort: X, value: ...}
# The first matching rule applies; a key a rule leaves out matches every policy; a policy that
# matches no rule is an error.
`)
	fmt.Fprintf(&b, "\n%s: %d\n", yamlx.FormatVersionKey, upgrade.Current(upgrade.KindLiability))
	// The post-level-term block is written only when every required key in
	// it is set.
	pltOn, pltSet := false, 0
	nPLT := 0
	for _, f := range assumptionFields {
		if f.Group == optionalPLTKeys && !f.Defaulted && depOK(f, values) {
			nPLT++
			if values[f.Key] != nil {
				pltSet++
			}
		}
	}
	// Any key set writes the block: a key left blank loads as none (no
	// shock lapse, no ART premium), never a refusal (UI02_2a).
	pltOn = pltSet > 0 || nPLT == 0

	nw := nestWriter{b: &b}
	var errs []error
	for _, f := range assumptionFields {
		v := values[f.Key]
		if f.Group == optionalPLTKeys && !pltOn || !forMethod(f, values) {
			continue
		}
		// An optional block that is off, or a value left blank, is left
		// out; a required one left out is the loader's error, not ours.
		if v == nil || omitted(f, v, dir) || f.OmitDefault && atDefault(f, v) {
			continue
		}
		ind, leaf := nw.open(f.Key)
		fmt.Fprintf(&b, "%s# %s\n", ind, f.Help)
		text, err := emitField(f, v, dir, ind)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Key, err))
			continue
		}
		fmt.Fprintf(&b, "%s%s:%s\n", ind, leaf, text)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// textList writes a list field's value, a YAML list or the form's
// comma-separated text, as a YAML flow list.
func textList(v any) string {
	var words []string
	if xs, ok := v.([]any); ok {
		for _, x := range xs {
			words = append(words, yamlString(strings.TrimSpace(fmt.Sprint(x))))
		}
	} else {
		for _, w := range strings.FieldsFunc(fmt.Sprint(v), func(r rune) bool { return r == ',' || r == ' ' || r == '[' || r == ']' }) {
			words = append(words, yamlString(w))
		}
	}
	return "[" + strings.Join(words, ", ") + "]"
}

// forMethod reports whether a field applies to the dividend method the
// values give (scale when none): every field but the other method's keys.
func forMethod(f assumptionField, values map[string]any) bool {
	if !depOK(f, values) {
		return false
	}
	if f.Method == "" {
		return true
	}
	method := assumptions.DividendMethodScale
	if m := values["dividends.method"]; m != nil && strings.TrimSpace(fmt.Sprint(m)) != "" {
		method = strings.ToLower(strings.TrimSpace(fmt.Sprint(m)))
	}
	return f.Method == method
}

// depOK reports whether a field's DependsOn holds (always, for one the file
// keeps), as the form decides it:
// the value it depends on (or that field's default), as text, is one of
// the values. A list is "" when empty; a Varying value of one rule for
// every policy is that rule's value.
func depOK(f assumptionField, values map[string]any) bool {
	if f.DependsOn == nil || f.DependsOn.Keep {
		return true
	}
	v := values[f.DependsOn.Key]
	if v == nil {
		for _, g := range assumptionFields {
			if g.Key == f.DependsOn.Key {
				v = g.Default
			}
		}
	}
	if rules, err := decodeRules(v); err == nil && len(rules) == 1 && len(rules[0].When) == 0 {
		v = rules[0].Value
	}
	text := ""
	switch x := v.(type) {
	case nil:
	case []any:
		if len(x) > 0 {
			text = "set"
		}
	default:
		text = strings.TrimSpace(fmt.Sprint(x))
	}
	return slices.Contains(f.DependsOn.Values, text)
}

// nestWriter writes dotted keys as nested YAML maps, in the order given:
// open closes the maps that end before a key, opens the ones it needs, and
// returns the key's indent and last part.
type nestWriter struct {
	b    *bytes.Buffer
	maps []string // map keys currently open, outermost first
}

func (nw *nestWriter) open(key string) (ind, leaf string) {
	parts := strings.Split(key, ".")
	parents, leaf := parts[:len(parts)-1], parts[len(parts)-1]
	common := 0
	for common < len(nw.maps) && common < len(parents) && nw.maps[common] == parents[common] {
		common++
	}
	nw.maps = nw.maps[:common]
	if common == 0 && len(parents) > 0 || len(parents) == 0 {
		nw.b.WriteString("\n")
	}
	for _, p := range parents[common:] {
		fmt.Fprintf(nw.b, "%s%s:\n", indent(len(nw.maps)), p)
		nw.maps = append(nw.maps, p)
	}
	return indent(len(nw.maps)), leaf
}

// mapKinds are the Varying kinds whose value is a map. In a file that
// extends another they are written as rule lists, which replace the base's
// value whole (a map would be merged into it key by key).
var mapKinds = map[string]bool{kindVImprove: true, kindVART: true, kindVCashValue: true, kindVDeathBenefit: true, kindVLimitedDeathBenefit: true,
	kindVCrediting: true, kindVMVA: true, kindVDynamicLapse: true, kindVModalFactors: true}

// emitOverrides writes a file that extends base (an absolute path, written
// relative to dir) with only the keys in overrides. A key whose value is
// nil is an optional block switched off: the block is written as ~, which
// removes it from the base, where the base sets it (else left out).
func emitOverrides(values map[string]any, overrides map[string]bool, ops map[string]fieldOp, base, dir string) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`# Liability assumptions that extend another file, saved by the Actuarigo GUI assumption manager.
# Only the keys below differ from the base; every other assumption is the base's. A list or a
# varies-by rule list replaces the base's whole, a map is merged into it key by key, and ~
# removes a key or block. A number written {times: x} or {plus: x} scales or adds to the
# base's. Paths are relative to this file.
`)
	fmt.Fprintf(&b, "\n%s: %d\n%s: %s\n", yamlx.FormatVersionKey, upgrade.Current(upgrade.KindLiability), yamlx.ExtendsKey, yamlString(relTo(dir, base)))
	baseDoc, _, _, _ := yamlx.LoadMergedWith(base, assumptions.Options(nil))
	return emitOwnKeys(&b, values, overrides, ops, dir, baseDoc, nil)
}

// emitAllLines writes a sensitivity's all-lines file (internal/runner
// alllines.go) with only the keys in overrides: no extends and no
// basis_name, as it is merged over every line's assumptions. rules are the
// blocks written as rules though they have one value (rulesKept).
func emitAllLines(values map[string]any, overrides map[string]bool, ops map[string]fieldOp, dir string, rules func(key string) bool) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(`# A sensitivity's all-lines file, saved by the Actuarigo GUI: merged over every line's
# assumptions, each key below replacing the line's own (a line's product that does not take
# a key is left alone); a number written {times: x} or {plus: x} scales or adds to each
# line's own instead. A list or a varies-by rule list replaces the line's whole, a map is
# merged into it key by key. Paths are relative to this file.
`)
	fmt.Fprintf(&b, "\n%s: %d\n", yamlx.FormatVersionKey, upgrade.Current(upgrade.KindLiability))
	return emitOwnKeys(&b, values, overrides, ops, dir, nil, rules)
}

// emitOwnKeys writes the keys in overrides after a file's header, and a
// key with an operator (ops) as the operator. rules, on every product, says
// which blocks of one value are written as rules (rulesKept): the others are
// written as their parts (blockparts.go). nil elsewhere: all are rules.
func emitOwnKeys(b *bytes.Buffer, values map[string]any, overrides map[string]bool, ops map[string]fieldOp, dir string, base *yamlx.Node, rules func(key string) bool) ([]byte, error) {
	if err := checkOps(ops); err != nil {
		return nil, err
	}
	nw := nestWriter{b: b}
	var errs []error
	removed := map[string]bool{}
	// gone are the blocks written as ~: a key inside one is not written
	// again (a second block of the same key would not load).
	var gone []string
	inGone := func(key string) bool {
		return slices.ContainsFunc(gone, func(g string) bool { return strings.HasPrefix(key, g+".") })
	}
	var written []int
	for i, f := range assumptionFields {
		if overrides[f.Key] {
			written = append(written, i)
		}
	}
	for _, i := range emitOrder(written) {
		f := assumptionFields[i]
		if inGone(f.Key) {
			continue
		}
		if op, ok := ops[f.Key]; ok {
			ind, leaf := nw.open(f.Key)
			fmt.Fprintf(b, "%s%s: %s\n", ind, leaf, op.text())
			continue
		}
		v := values[f.Key]
		if _, ok := v.(blankedValue); ok {
			// Blanked on purpose (the page's Default): the key alone, as ~.
			ind, leaf := nw.open(f.Key)
			fmt.Fprintf(b, "%s%s: ~\n", ind, leaf)
			continue
		}
		// A key removed from the base is written as ~ even where the form
		// hides it (the collateral's rate under a participating loan).
		if v != nil && !forMethod(f, values) {
			continue
		}
		if v == nil {
			switch {
			case f.Group != "" && blockOff(f.Group, values, overrides, ops, base):
				// The block is off: written once, as group: ~, where the
				// base sets it (inherited); a block the base does not set
				// is left out whole. With no base (an all-lines file, a
				// template) it is written.
				if !removed[f.Group] && !inGone(f.Group) {
					removed[f.Group] = true
					gone = append(gone, f.Group)
					if inherited(base, f.Group) {
						ind, leaf := nw.open(f.Group)
						fmt.Fprintf(b, "%s%s: ~\n", ind, leaf)
					}
				}
			case f.Group != "" && nothingSet(f.Group, values, overrides, ops) && (!inherited(base, f.Group) || base == nil && optionalBlock(f.Group)):
				// Cleared alone, in a block the base does not set, or that
				// some product may not have: left out (key: ~ would give
				// the product the block).
			default:
				// Only this key is removed from the base (the rate given
				// by policy year in place of the base's one rate; the lapse
				// rates cleared for a rates table, TB1a's fixtures). Nothing
				// is required (UI02): a key removed is written as ~.
				gone = append(gone, f.Key)
				ind, leaf := nw.open(f.Key)
				fmt.Fprintf(b, "%s%s: ~\n", ind, leaf)
			}
			continue
		}
		if omitted(f, v, dir) {
			if base.At(f.Key) != nil {
				ind, leaf := nw.open(f.Key)
				fmt.Fprintf(b, "%s%s: ~\n", ind, leaf)
			}
			continue
		}
		inParts := rules != nil && !rules(f.Key)
		if inParts && f.Kind == kindVImprove && noPart(v) {
			continue // opened on every product, nothing typed
		}
		ind, leaf := nw.open(f.Key)
		var text string
		var err error
		if rs, rerr := decodeRules(v); mapKinds[f.Kind] && rerr == nil && len(rs) == 1 && len(rs[0].When) == 0 {
			var s string
			s, err = emitValue(f.Kind, rs[0].Value, dir)
			text = fmt.Sprintf("\n%s  - {value: %s}", ind, s)
			if parts, ok := partsText(f, rs[0].Value, s); err == nil && inParts && ok {
				text = " " + parts
			}
		} else {
			text, err = emitField(f, v, dir, ind)
			if _, given := v.(listChanges); err == nil && !given && liabilityMapRemoval(f) {
				text = withMapRemovals(text, base.At(f.Key))
			}
			if err == nil && base == nil {
				parts, ok := "", false
				if f.Kind == kindVRate && inParts && !strings.Contains(text, "\n") {
					parts, ok = partsText(f, v, text)
				}
				if text = wholeRate(f, text, ind); ok {
					text = " " + parts
				}
			}
		}
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", f.Key, err))
			continue
		}
		fmt.Fprintf(b, "%s%s:%s\n", ind, leaf, text)
	}
	if err := errors.Join(errs...); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// emitOrder orders the fields a file writes (indexes into
// assumptionFields, in its order): the fields under one map kept together,
// each map where its first field written is, so the nest writer opens a
// map once (a charge and its guaranteed maximum alternate in the list:
// charges.x, charges.guaranteed.x, charges.y, charges.guaranteed.y). Where
// the fields written keep their maps together already it is their order.
func emitOrder(idx []int) []int {
	first := map[string]int{} // a map path or key: its first field written
	ranks := map[int][]int{}
	for n, i := range idx {
		parts := strings.Split(assumptionFields[i].Key, ".")
		for j := 1; j <= len(parts); j++ {
			if _, ok := first[strings.Join(parts[:j], ".")]; !ok {
				first[strings.Join(parts[:j], ".")] = n
			}
		}
	}
	for _, i := range idx {
		parts := strings.Split(assumptionFields[i].Key, ".")
		r := make([]int, len(parts))
		for j := range parts {
			r[j] = first[strings.Join(parts[:j+1], ".")]
		}
		ranks[i] = r
	}
	out := slices.Clone(idx)
	slices.SortStableFunc(out, func(a, b int) int { return slices.Compare(ranks[a], ranks[b]) })
	return out
}

// groupOff reports whether an optional block is off: none of its fields
// has a value.
func groupOff(group string, values map[string]any) bool {
	for _, g := range assumptionFields {
		if g.Group == group && values[g.Key] != nil {
			return false
		}
	}
	return true
}

// blockOff reports whether a save switches a block off as one (block: ~):
// it sets the block's own key (a list: secondary guarantees) or every key of
// the block at none, with no operator, as a feature's Off does. One key
// cleared, or a feature that is only part of the block, is that key alone at
// none: the block's other keys are the base's. A key may be missing where
// not every product that takes the block takes it (the page does not hold it
// when no product of the run does) and, in a feature's block, where the base
// does not set it (Off over a base, and a dividend method changed, send the
// keys the base sets; onlyCleared tells one cleared).
func blockOff(group string, values map[string]any, set map[string]bool, ops map[string]fieldOp, base *yamlx.Node) bool {
	if !nothingSet(group, values, set, ops) {
		return false
	}
	taking := productsTaking(fieldBlock(group))
	everyTaker := func(g assumptionField) bool {
		return !slices.ContainsFunc(taking, func(p string) bool { return len(g.Products) > 0 && !slices.Contains(g.Products, p) })
	}
	feature := base != nil && featureOf(group) != ""
	return set[group] || !slices.ContainsFunc(assumptionFields, func(g assumptionField) bool {
		return g.Group == group && !set[g.Key] && everyTaker(g) && !(feature && !inherited(base, g.Key))
	})
}

// nothingSet reports whether a save gives no key of a block a value or an
// operator.
func nothingSet(group string, values map[string]any, set map[string]bool, ops map[string]fieldOp) bool {
	return groupOff(group, values) && !slices.ContainsFunc(assumptionFields, func(g assumptionField) bool {
		_, op := ops[g.Key]
		return op && set[g.Key] && g.Group == group
	})
}

// optionalBlock reports whether a product may leave a block out: a
// feature's, or one inside another block. The rest are a product's own
// (universal_life, premium), in every product that takes them.
func optionalBlock(group string) bool {
	return featureOf(group) != "" || strings.Contains(group, ".")
}

func indent(n int) string { return strings.Repeat("  ", n) }

// emitField returns the text after "key:" (a leading space for inline values,
// or a newline and indented lines for block values).
func emitField(f assumptionField, v any, dir, ind string) (string, error) {
	if c, ok := v.(listChanges); ok {
		return c.render(ind), nil
	}
	switch f.Kind {
	case kindText, kindChoice, kindBool:
		switch v.(type) {
		case []any, map[string]any:
			// A value the form cannot edit (a choice that varies by
			// policy, as the loader allows): written back as read.
			if !f.List {
				return " " + flow(v), nil
			}
		}
		if f.List {
			if s, ok := v.(string); ok && textList(s) == "[]" {
				return "", errOmit // the box emptied: the blank, not a list of none
			}
			return " " + textList(v), nil
		}
		return " " + yamlString(fmt.Sprint(v)), nil
	case kindPath:
		if x, ok := flatRateOf(v); ok {
			return " " + x, nil
		}
		if x, ok := tableRefFlow(v, dir); ok {
			return " " + x, nil
		}
		return " " + yamlString(relTo(dir, strings.TrimSpace(fmt.Sprint(v)))), nil
	case kindRateTable:
		return emitRateTable(v, dir)
	case kindCorridor:
		if x, ok := tableRefFlow(v, dir); ok {
			return " " + x, nil
		}
		c := strings.TrimSpace(fmt.Sprint(v))
		switch {
		case v == nil || c == "":
			return "", errors.New("choose gpt, none or a corridor CSV file")
		case strings.EqualFold(c, "gpt") || strings.EqualFold(c, "none"):
			return " " + strings.ToLower(c), nil
		}
		return " " + yamlString(relTo(dir, c)), nil
	case kindNumber:
		n, err := num(v)
		if err != nil {
			return "", err
		}
		return " " + fmtNum(n), nil
	case kindVector: // one list for every policy; an empty one is left out
		if list, ok := v.([]any); ok && len(list) == 0 {
			return "", errOmit
		}
		s, err := emitVector(v)
		return " " + s, err
	case kindMap:
		m, ok := v.(map[string]any)
		if !ok {
			return "", errors.New("expected name: number pairs")
		}
		keys := slices.Sorted(maps.Keys(m))
		var parts []string
		for _, k := range keys {
			n, err := num(m[k])
			if err != nil {
				return "", fmt.Errorf("%s: %w", k, err)
			}
			key := yamlString(k)
			if strings.HasSuffix(f.Key, "_by_calendar_year") && calendarYear.MatchString(k) {
				key = k // a year, written as the file writes it (2027: 0.9; TB2b)
			}
			parts = append(parts, key+": "+fmtNum(n))
		}
		return " {" + strings.Join(parts, ", ") + "}", nil
	}
	rules, err := decodeRules(v)
	if err != nil {
		return "", err
	}
	if len(rules) == 0 {
		return "", errOmit // every rule removed: blank again
	}
	if len(rules) == 1 && rules[0].Raw != nil {
		return " " + flow(rules[0].Raw), nil
	}
	if len(rules) == 1 && len(rules[0].When) == 0 && rules[0].Value == nil && (f.Defaulted || f.Kind == kindVNumber || f.Kind == kindVRate) {
		// A blank number takes the loader's declared blank meaning. Do
		// not send nil to the numeric renderer, or write a synthetic 0.
		return "", errOmit
	}
	if len(rules) == 1 && len(rules[0].When) == 0 && f.Kind == kindVART && blankART(rules[0].Value) {
		return "", errOmit // neither part given: the loader's blank meaning
	}
	if len(f.ListPaths) > 0 && len(rules) == 1 {
		rules[0].Value = relListPaths(rules[0].Value, f.ListPaths, dir)
	}
	if len(rules) == 1 && len(rules[0].When) == 0 {
		// One value for every policy. Improvement reads best as a block.
		if f.Kind == kindVImprove {
			m, err := improvementPairs(rules[0].Value, dir)
			if err != nil {
				return "", err
			}
			var b strings.Builder
			for _, kv := range m {
				fmt.Fprintf(&b, "\n%s  %s: %s", ind, kv[0], kv[1])
			}
			return b.String(), nil
		}
		if list, ok := rules[0].Value.([]any); ok && f.EmptyList && len(list) == 0 {
			return " []", nil
		}
		if list, ok := rules[0].Value.([]any); ok && f.OmitEmpty && len(list) == 0 {
			return "", errOmit
		}
		// An optional list left empty (bonus declarations) is left out.
		if list, _ := rules[0].Value.([]any); f.Kind == kindVItemList && f.Defaulted && !f.EmptyList && len(list) == 0 {
			if m, ok := rules[0].Value.(map[string]any); !ok || len(m) == 0 {
				return "", errOmit
			}
		}
		// A defaulted table left blank takes its default (the loader reads
		// "" as not given).
		if f.Kind == kindVPath && f.Defaulted && strings.TrimSpace(fmt.Sprint(rules[0].Value)) == "" {
			return ` ""`, nil
		}
		s, err := emitValue(f.Kind, rules[0].Value, dir)
		return " " + s, err
	}
	var b strings.Builder
	for i, r := range rules {
		if r.NoValue {
			cond, err := emitWhen(r.When)
			if err != nil {
				return "", fmt.Errorf("rule %d: %w", i+1, err)
			}
			if cond = strings.TrimSuffix(cond, ", "); cond == "" {
				cond = "value: ~" // every other record, blank
			}
			fmt.Fprintf(&b, "\n%s  - {%s}", ind, cond)
			continue
		}
		val := r.Value
		// A rule left blank is written as the value the key left out runs
		// at, its Default, or blank where that is not one number.
		blank := false
		if val == nil {
			val, blank = blankRuleValue(f)
		}
		if val == nil && !blank && f.Kind == kindVNumber {
			return "", fmt.Errorf(noRuleValue, i+1)
		}
		s, err := "~", error(nil)
		// (A rate left blank in a rule, its floor too, is written blank:
		// the loader reads the key's own blank for the rule's policies.)
		if !(val == nil && f.Kind == kindVNumber || f.Kind == kindVRate && (val == nil || blankSource(val))) {
			s, err = emitValue(f.Kind, val, dir)
		}
		// A rule cannot be left out: its policies would match no rule.
		if errors.Is(err, errOmit) {
			switch f.Kind {
			case kindVChoice: // written blank: its policies run at the blank's meaning
				s, err = `""`, nil
			case kindVPath:
				err = errors.New("choose a table file")
			default:
				err = errors.New("give it a value")
			}
		}
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		cond, err := emitWhen(r.When)
		if err != nil {
			return "", fmt.Errorf("rule %d: %w", i+1, err)
		}
		fmt.Fprintf(&b, "\n%s  - {%svalue: %s}", ind, cond, s)
	}
	return b.String(), nil
}

// relListPaths is a copy of a list field's items with the paths at each
// dotted key of paths (a plain value or a varies-by rule list) written
// relative to dir, as a path field's are.
func relListPaths(v any, paths []string, dir string) any {
	b, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var items []any
	if json.Unmarshal(b, &items) != nil {
		var one map[string]any // a block that is one item (one GLWB every policy holds)
		if json.Unmarshal(b, &one) != nil {
			return v
		}
		for _, p := range paths {
			relListPath(one, strings.Split(p, "."), dir)
		}
		return one
	}
	for i := range items {
		for _, p := range paths {
			items[i] = relListPath(items[i], strings.Split(p, "."), dir)
		}
	}
	return items
}

// relListPath writes the path at a dotted key's parts in n (a plain value
// or a varies-by rule list) relative to dir, and returns n.
func relListPath(n any, parts []string, dir string) any {
	switch x := n.(type) {
	case string:
		if len(parts) == 0 {
			return relTo(dir, strings.TrimSpace(x))
		}
	case []any: // a varies-by rule list
		for _, r := range x {
			if m, ok := r.(map[string]any); ok && m["value"] != nil {
				m["value"] = relListPath(m["value"], parts, dir)
			}
		}
	case map[string]any:
		if len(parts) > 0 && x[parts[0]] != nil {
			x[parts[0]] = relListPath(x[parts[0]], parts[1:], dir)
		}
	}
	return n
}

// decodeRules accepts rules as the page sends them (decoded JSON).
func decodeRules(v any) ([]rule, error) {
	list, ok := v.([]any)
	if !ok {
		if rs, ok := v.([]rule); ok {
			return rs, nil
		}
		return nil, errors.New("expected a list of rules")
	}
	var out []rule
	for _, item := range list {
		m, ok := item.(map[string]any)
		if !ok {
			return nil, errors.New("expected a rule")
		}
		when, _ := m["when"].(map[string]any)
		if when == nil {
			when = map[string]any{}
		}
		out = append(out, rule{When: when, Value: m["value"], Raw: m["raw"], NoValue: m["no_value"] == true})
	}
	return out, nil
}

func emitWhen(when map[string]any) (string, error) {
	var b strings.Builder
	// The built-in conditions, then the in-force attributes by name.
	dims := slices.Clone(ruleDims)
	var attrs []string
	for k := range when {
		if !slices.Contains(ruleDims, k) {
			attrs = append(attrs, k)
		}
	}
	sort.Strings(attrs)
	for _, d := range append(dims, attrs...) {
		v, ok := when[d]
		if !ok || v == nil {
			continue
		}
		switch d {
		case "sex", "smoker":
			s := strings.TrimSpace(fmt.Sprint(v))
			if s == "" {
				continue
			}
			fmt.Fprintf(&b, "%s: %s, ", d, yamlString(s))
		case "issue_age":
			l, ok := v.([]any)
			if !ok || len(l) != 2 {
				return "", errors.New("issue_age must be [min, max]")
			}
			lo, err1 := num(l[0])
			hi, err2 := num(l[1])
			if err1 != nil || err2 != nil {
				return "", errors.New("issue_age must be two whole numbers")
			}
			// (One that is not whole is the file's own: newPartAges.)
			fmt.Fprintf(&b, "issue_age: [%s, %s], ", fmtNum(lo), fmtNum(hi))
		default: // plan, uw_class, cohort, an attribute
			if m, ok := v.(map[string]any); ok {
				r, err := emitRange(d, m)
				if err != nil {
					return "", err
				}
				fmt.Fprintf(&b, "%s: %s, ", d, r)
				continue
			}
			var vals []string
			switch l := v.(type) {
			case string:
				if s := strings.TrimSpace(l); s != "" {
					vals = append(vals, yamlString(s))
				}
			case []any:
				for _, x := range l {
					if s := strings.TrimSpace(fmt.Sprint(x)); s != "" {
						vals = append(vals, yamlString(s))
					}
				}
			case []string:
				for _, s := range l {
					vals = append(vals, yamlString(s))
				}
			}
			switch len(vals) {
			case 0:
			case 1:
				fmt.Fprintf(&b, "%s: %s, ", d, vals[0])
			default:
				fmt.Fprintf(&b, "%s: [%s], ", d, strings.Join(vals, ", "))
			}
		}
	}
	return b.String(), nil
}

// emitRange writes a rule's range on a number attribute as the file gives
// it: {between: [lo, hi]}, {at_least: x} or {at_most: x}; the loader
// checks the rest (lowest above highest).
func emitRange(attr string, m map[string]any) (string, error) {
	if len(m) != 1 {
		return "", fmt.Errorf("%s: give one of between, at_least or at_most", attr)
	}
	for k, x := range m {
		switch k {
		case "between":
			l, ok := x.([]any)
			if !ok || len(l) != 2 {
				return "", fmt.Errorf("%s: between must be [lowest, highest]", attr)
			}
			lo, err1 := num(l[0])
			hi, err2 := num(l[1])
			if err1 != nil || err2 != nil {
				return "", fmt.Errorf("%s: between must be two numbers", attr)
			}
			return fmt.Sprintf("{between: [%s, %s]}", fmtNum(lo), fmtNum(hi)), nil
		case "at_least", "at_most":
			n, err := num(x)
			if err != nil {
				return "", fmt.Errorf("%s: %s must be a number", attr, k)
			}
			return fmt.Sprintf("{%s: %s}", k, fmtNum(n)), nil
		default:
			return "", fmt.Errorf("%s: unknown key %q in a range", attr, k)
		}
	}
	return "", nil
}

// errOmit is emitValue's answer for a value left blank: the key is left out
// of the file, as any optional blank is, and the loader's check then says
// what the file is missing. The emitter never refuses a value for being
// missing; a malformed value is still an error.
var errOmit = errors.New("left blank")

// atDefault reports whether a field's value is its default: one value for
// every policy, equal to Default ("" and nil alike).
func atDefault(f assumptionField, v any) bool {
	x := v
	if isVarying(f.Kind) {
		rules, err := decodeRules(v)
		if err != nil || len(rules) != 1 || len(rules[0].When) != 0 || rules[0].Raw != nil {
			return false
		}
		x = rules[0].Value
	}
	if x == nil {
		x = ""
	}
	d := f.Default
	if d == nil {
		d = ""
	}
	return fmt.Sprint(x) == fmt.Sprint(d)
}

// noRuleValue refuses a rule left blank on an asset holding's number.
const noRuleValue = "rule %d has no value; give it one"

// blankRuleValue is what a rule with no value is written as on a field: the
// value the key left out runs at; nil (written blank, value: ~) where that
// is not one number (the deemed maturity, a stop age of never), which the loader reads as the key
// left out for the rule's policies. ok is false on an asset holding's rules,
// where a blank can mean the portfolio's own value.
func blankRuleValue(f assumptionField) (v any, ok bool) {
	b, declared := assumptions.NumericBlank(f.Key)
	x, number := b.Number()
	switch {
	case startsBlankNumber(f.Key) && (number || !declared || f.Kind != kindVNumber):
		return f.Default, true
	case f.Rules == holdingRules:
	case f.Kind == kindVNumber:
		if number {
			return x, true
		}
		return nil, true
	case f.Kind == kindVChoice && f.Defaulted:
		if s, _ := f.Default.(string); s != "" {
			return s, true
		}
	case f.Kind == kindVChoice:
		return "", true // written blank: each policy's own (premium.mode)
	}
	return nil, false
}

// omitted reports whether a field's value is left out of the file: one value
// for every policy, left blank.
func omitted(f assumptionField, v any, dir string) bool {
	if v == nil {
		return false
	}
	_, err := emitField(f, v, dir, "")
	return errors.Is(err, errOmit)
}

func emitValue(kind string, v any, dir string) (string, error) {
	switch kind {
	case kindVChoice:
		c := strings.TrimSpace(fmt.Sprint(v))
		if v == nil || c == "" {
			return "", errOmit
		}
		return yamlString(c), nil
	case kindVNumber:
		n, err := num(v)
		if err != nil {
			return "", err
		}
		return fmtNum(n), nil
	case kindVVector, kindVVectorEnding:
		return emitVector(v)
	case kindVPath:
		s := strings.TrimSpace(fmt.Sprint(v))
		if v == nil || s == "" {
			return "", errOmit
		}
		if x, ok := flatRateOf(v); ok {
			return x, nil
		}
		if x, ok := tableRefFlow(v, dir); ok {
			return x, nil
		}
		return yamlString(relTo(dir, s)), nil
	case kindVImprove:
		pairs, err := improvementPairs(v, dir)
		if err != nil {
			return "", err
		}
		var parts []string
		for _, kv := range pairs {
			parts = append(parts, kv[0]+": "+kv[1])
		}
		return "{" + strings.Join(parts, ", ") + "}", nil
	case kindVART:
		m, ok := v.(map[string]any)
		if !ok {
			return "", errors.New("expected start_age and rates")
		}
		rates, err := emitVector(m["rates"])
		if err != nil {
			return "", err
		}
		if m["start_age"] == nil || m["start_age"] == "" {
			return fmt.Sprintf("{rates: %s}", rates), nil // blank: the loader's age 0
		}
		age, err := leafNumber(m["start_age"], true)
		if err != nil {
			return "", fmt.Errorf("start_age: %w", err)
		}
		return fmt.Sprintf("{start_age: %s, rates: %s}", age, rates), nil
	case kindVCashValue:
		return emitCashValue(v)
	case kindVDeathBenefit:
		return emitDeathBenefit(v)
	case kindVLimitedDeathBenefit:
		return emitLimitedDeathBenefit(v)
	case kindVAgeBands:
		return emitAgeBands(v)
	case kindVCrediting:
		return emitCrediting(v)
	case kindVMVA:
		return emitMVA(v)
	case kindVRate:
		return emitRate(v)
	case kindVDynamicLapse:
		return emitDynamicLapse(v)
	case kindVModalFactors:
		f, err := newFlowMap(v, "factors by premium mode")
		if err != nil {
			return "", err
		}
		for _, k := range []string{"annual", "semiannual", "quarterly", "monthly"} {
			f.number(k, false)
		}
		if f.err == nil && len(f.fields) == 0 {
			return "", errOmit // none given: the even split
		}
		return f.String(), f.err
	case kindVJumpTable:
		rows, ok := v.([]any)
		if !ok && v != nil {
			return "", errors.New("expected [jump ratio, shock lapse] points")
		}
		if len(rows) == 0 {
			return "", errOmit // none: the shock lapse per jump ratio
		}
		parts := make([]string, len(rows))
		for i, r := range rows {
			pair, ok := r.([]any)
			if !ok || len(pair) != 2 {
				return "", fmt.Errorf("point %d: expected [jump ratio, shock lapse]", i+1)
			}
			text, err := emitVector(pair)
			if err != nil {
				return "", fmt.Errorf("point %d: %w", i+1, err)
			}
			parts[i] = text
		}
		return "[" + strings.Join(parts, ", ") + "]", nil
	case kindVItemList:
		// JSON is a YAML flow sequence or mapping, so the list or block is
		// written as given; a block's none (limited_death_benefit's, no
		// limit) as it is.
		if v == "none" {
			return "none", nil
		}
		if m, ok := v.(map[string]any); ok {
			b, err := json.Marshal(m) // a block switched on with none of its keys yet: {}
			return string(b), err
		}
		list, ok := v.([]any)
		if !ok || len(list) == 0 {
			return "", errors.New("none given: add one")
		}
		b, err := json.Marshal(list)
		return string(b), err
	}
	return "", fmt.Errorf("unknown kind %q", kind)
}

// flowMap collects "key: value" pairs for a YAML flow mapping, keeping the
// first error.
type flowMap struct {
	m      map[string]any
	fields []string
	err    error
}

func (f *flowMap) has(key string) bool { return f.m[key] != nil && f.m[key] != "" }

func (f *flowMap) add(key, text string) { f.fields = append(f.fields, key+": "+text) }

// number writes a number, or its read from the in-force file
// (leafNumber); a missing optional one is left out.
func (f *flowMap) number(key string, required bool) {
	if !f.has(key) {
		if required && f.err == nil {
			f.err = fmt.Errorf("%s is required", key)
		}
		return
	}
	s, err := leafNumber(f.m[key], false)
	if err != nil && f.err == nil {
		f.err = fmt.Errorf("%s: %w", key, err)
	}
	f.add(key, s)
}

// blankART reports whether an ART scale has neither its age nor any rate
// given: a switch just turned on, left as drawn.
func blankART(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return v == nil
	}
	rates, list := m["rates"].([]any)
	return (m["start_age"] == nil || m["start_age"] == "") && (m["rates"] == nil || m["rates"] == "" || list && len(rates) == 0)
}

// wholeLeaf is leafNumber for a whole number of a block, at its key: a
// fraction typed is a value the field cannot take (yamlx.NotWhole, the key
// in words), never rounded or cut.
func wholeLeaf(key string, v any) (string, error) {
	if n, err := num(v); err == nil && n != math.Trunc(n) {
		return "", yamlx.NotWhole(strings.ReplaceAll(key, "_", " "), n, "")
	}
	s, err := leafNumber(v, true)
	if err != nil {
		return "", fmt.Errorf("%s: %w", key, err)
	}
	return s, nil
}

// leafNumber writes a number of a block: the number (a whole one when
// whole is set), or the read per policy the page gives, {from_inforce: a,
// default: d} or {from_table: f}, with every other key it holds (a table's
// columns and between, an operator's apply: assumptions/blockleaves.go).
func leafNumber(v any, whole bool) (string, error) {
	write := func(x any) (string, error) {
		n, err := num(x)
		if err != nil {
			return "", err
		}
		if whole && n != math.Trunc(n) {
			return "", fmt.Errorf("%v is not a whole number", n)
		}
		return fmtNum(n), nil
	}
	m, ok := v.(map[string]any)
	if !ok {
		return write(v)
	}
	if t, ok := m["from_table"]; ok { // read per policy from a table (UI03)
		file := strings.TrimSpace(fmt.Sprint(t))
		if t == nil || file == "" {
			return "", errors.New("choose the table to read it from")
		}
		read := maps.Clone(m)
		read["from_table"] = file
		return flow(read), nil
	}
	attr := strings.TrimSpace(fmt.Sprint(m["from_inforce"]))
	if m["from_inforce"] == nil || attr == "" {
		return "", errors.New("choose the in-force attribute to read it from")
	}
	if err := assumptions.CheckAttributeName(attr); err != nil {
		return "", err
	}
	read := maps.Clone(m)
	read["from_inforce"] = attr
	if d := m["default"]; d != nil && strings.TrimSpace(fmt.Sprint(d)) != "" {
		if _, err := write(d); err != nil {
			return "", fmt.Errorf("blank cells: %w", err)
		}
		read["default"], _ = num(d)
	} else {
		delete(read, "default")
	}
	return flow(read), nil
}

// source writes a rate source; one not given is left out (the loader says
// where one is needed: a product being finished writes what it has).
func (f *flowMap) source(key string) {
	if f.m[key] == nil || blankSource(f.m[key]) {
		return
	}
	s, err := emitRateSource(f.m[key])
	if err != nil && f.err == nil {
		f.err = fmt.Errorf("%s: %w", key, err)
	}
	f.add(key, s)
}

// blankSource reports a rate source with nothing given ({}, its one rate
// put on Default): blank, as the loader reads it (rateSourceFile.blank).
func blankSource(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	for _, x := range m {
		if x != nil && x != "" {
			return false
		}
	}
	return true
}

func (f *flowMap) String() string { return "{" + strings.Join(f.fields, ", ") + "}" }

func newFlowMap(v any, what string) (*flowMap, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("expected %s", what)
	}
	return &flowMap{m: m}, nil
}

// emitRateSource writes a rate source as {rate: 0.04}, or
// {tenor: 5y, scalar: 1, spread: -0.01}.
func emitRateSource(v any) (string, error) {
	f, err := newFlowMap(v, "a rate or a tenor")
	if err != nil {
		return "", err
	}
	if tenor := strings.TrimSpace(fmt.Sprint(f.m["tenor"])); f.has("tenor") && tenor != "" {
		f.add("tenor", yamlString(tenor))
		f.number("scalar", false)
		f.number("spread", false)
	} else {
		f.number("rate", true)
	}
	return f.String(), f.err
}

// readPerPolicy reports whether a number of a block is read per policy
// ({from_inforce: a} or {from_table: f}): a map, not a number.
func readPerPolicy(x any) bool { _, ok := x.(map[string]any); return ok }

// emitRate writes a kindVRate value: a number as it is, {rate: 0.03} with
// no floor as the number, else the rate source with its floor, such as
// {tenor: 5y, scalar: 1, spread: 0, floor: 0.015}; a number of it read per
// policy as leafNumber writes it ({rate: {from_inforce: a}, floor:
// {from_table: f}}). A floor with the rate on Default is written alone
// ({floor: 0.02}): the loader's rate of 0, never below the floor.
func emitRate(v any) (string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		n, err := num(v)
		if err != nil {
			return "", err
		}
		return fmtNum(n), nil
	}
	floor := m["floor"]
	src := map[string]any{}
	for k, x := range m {
		if k != "floor" {
			src[k] = x
		}
	}
	if floor == nil || floor == "" {
		if tenor, _ := src["tenor"].(string); strings.TrimSpace(tenor) == "" && src["rate"] != nil && !readPerPolicy(src["rate"]) {
			n, err := num(src["rate"])
			if err != nil {
				return "", fmt.Errorf("rate: %w", err)
			}
			return fmtNum(n), nil
		}
	}
	floorAlone := floor != nil && floor != "" && blankSource(src)
	s := ""
	if !floorAlone {
		var err error
		if s, err = emitRateSource(src); err != nil || floor == nil || floor == "" {
			return s, err
		}
	}
	n, err := leafNumber(floor, false)
	if err != nil {
		return "", fmt.Errorf("floor: %w", err)
	}
	if floorAlone {
		return "{floor: " + n + "}", nil
	}
	return strings.TrimSuffix(s, "}") + ", floor: " + n + "}", nil
}

// emitCrediting writes the fixed account's crediting rules, such as
// {guarantee_months: 12, stub: {rate: 0.04}, issue: {rate: 0.045}, renewal: {tenor: 5y, spread: -0.01}, floor: 0.01}.
func emitCrediting(v any) (string, error) {
	f, err := newFlowMap(v, "the crediting rules")
	if err != nil {
		return "", err
	}
	// What is not given is left out: the loader reads it at its blank
	// meaning (no input is required, UI02_2a).
	f.number("guarantee_months", false)
	f.creditingSource("stub")
	f.creditingSource("issue")
	if hold, _ := f.m["hold_stub"].(bool); !hold || f.has("renewal") { // holding the stub rate, renewal is not read
		f.creditingSource("renewal")
	}
	f.number("floor", false)
	f.number("ceiling", false)
	if hold, _ := f.m["hold_stub"].(bool); hold {
		f.add("hold_stub", "true")
	}
	return f.String(), f.err
}

// creditingSource writes a crediting rate source: a rate source
// (emitRateSource), or the asset pool's earned rate, {earned_rate:
// portfolio, scalar: 0.9, spread: -0.01}, its earned_rate the word or
// {portfolio: ALL, income: gross}.
func (f *flowMap) creditingSource(key string) {
	m, ok := f.m[key].(map[string]any)
	if !ok || m["earned_rate"] == nil {
		f.source(key)
		return
	}
	e := &flowMap{m: m}
	switch x := m["earned_rate"].(type) {
	case map[string]any:
		p := &flowMap{m: x}
		for _, k := range []string{"portfolio", "income"} { // the pool read (ALL only) and net or gross
			if p.has(k) {
				p.add(k, yamlString(strings.TrimSpace(fmt.Sprint(x[k]))))
			}
		}
		e.add("earned_rate", p.String())
	default:
		e.add("earned_rate", yamlString(strings.TrimSpace(fmt.Sprint(x))))
	}
	e.number("scalar", false)
	e.number("spread", false)
	if e.err != nil && f.err == nil {
		f.err = fmt.Errorf("%s: %w", key, e.err)
	}
	f.add(key, e.String())
}

// mvaPartBlanks is a loader's MVA blanks by their keys in the file.
func mvaPartBlanks(b assumptions.MVABlanks) map[string]any {
	return map[string]any{"formula": string(b.Formula), "limit_to_surrender_charge": b.LimitToSurrenderCharge, "renews": b.Renews}
}

// emitMVA writes a market value adjustment, such as
// {formula: linear, period_months: 60, renews: true, market_rate: {tenor: 5y}, floor: -0.1, cap: 0.1}.
func emitMVA(v any) (string, error) {
	if v == nil {
		return "{}", nil // switched on with nothing given: no adjustment
	}
	f, err := newFlowMap(v, "the market value adjustment")
	if err != nil {
		return "", err
	}
	if f.has("formula") { // an FDA's standard or linear (an ISWL's default)
		f.add("formula", yamlString(fmt.Sprint(f.m["formula"])))
	}
	if on, ok := f.m["limit_to_surrender_charge"].(bool); ok {
		f.add("limit_to_surrender_charge", strconv.FormatBool(on))
	}
	if f.has("period_months") { // an ISWL's may be left out; the loader says where one is needed
		n, err := wholeLeaf("period_months", f.m["period_months"])
		if err != nil {
			return "", err
		}
		f.add("period_months", n)
	}
	// renews is written whenever the form has it, off too: an ISWL's MVA
	// renews unless it says renews: false.
	if on, ok := f.m["renews"].(bool); ok {
		f.add("renews", strconv.FormatBool(on))
	}
	f.source("market_rate")
	f.number("reference_rate", false)
	f.number("floor", false)
	f.number("cap", false)
	return f.String(), f.err
}

// emitDynamicLapse writes a dynamic lapse, such as
// {market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}.
func emitDynamicLapse(v any) (string, error) {
	f, err := newFlowMap(v, "the dynamic lapse")
	if err != nil {
		return "", err
	}
	f.source("market_rate")
	// A blank one is left out: the loader's 0, no floor, no cap.
	f.number("sensitivity", false)
	f.number("floor", false)
	f.number("cap", false)
	return f.String(), f.err
}

// emitCashValue writes a cash value as a YAML flow mapping, such as
// {greatest_of: [{nonforfeiture_minimum: {}}, {pct_of_face: {by_policy_year: [0, 0.02], interpolate: true}}]}.
func emitCashValue(v any) (string, error) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", errors.New("a cash value is one of nonforfeiture_minimum, pct_of_face, greatest_of or least_of")
	}
	for kind, body := range m {
		var fields []string
		opts, _ := body.(map[string]any)
		label := func() {
			if l, _ := opts["label"].(string); strings.TrimSpace(l) != "" {
				fields = append(fields, "label: "+yamlString(strings.TrimSpace(l)))
			}
		}
		switch kind {
		case "nonforfeiture_minimum":
			label()
		case "pct_of_face":
			label()
			vec, err := emitLeaf(opts["by_policy_year"], emitVector)
			if err != nil {
				return "", fmt.Errorf("pct_of_face: %w", err)
			}
			fields = append(fields, "by_policy_year: "+vec)
			if on, _ := opts["interpolate"].(bool); on {
				fields = append(fields, "interpolate: true")
			}
		case "greatest_of", "least_of":
			parts, ok := body.([]any)
			if !ok || len(parts) == 0 {
				return "", fmt.Errorf("%s: give at least one cash value to combine", kind)
			}
			var out []string
			for i, p := range parts {
				s, err := emitCashValue(p)
				if err != nil {
					return "", fmt.Errorf("%s %d: %w", kind, i+1, err)
				}
				out = append(out, s)
			}
			return "{" + kind + ": [" + strings.Join(out, ", ") + "]}", nil
		default:
			return "", fmt.Errorf("unknown cash value %q", kind)
		}
		return "{" + kind + ": {" + strings.Join(fields, ", ") + "}}", nil
	}
	return "", nil
}

// emitDeathBenefit writes a face pattern as a YAML flow mapping, such as
// {face_growth: {basis: simple, step: annual, to_policy_year: 10}} or
// {face_by_policy_year: [1, 0.9, 0.8]}.
func emitDeathBenefit(v any) (string, error) {
	m, ok := v.(map[string]any)
	if !ok || len(m) != 1 {
		return "", errors.New("a death benefit is one of face_growth or face_by_policy_year")
	}
	if sched, ok := m["face_by_policy_year"]; ok {
		vec, err := emitLeaf(sched, emitVector)
		if err != nil {
			return "", fmt.Errorf("face_by_policy_year: %w", err)
		}
		return "{face_by_policy_year: " + vec + "}", nil
	}
	g, ok := m["face_growth"].(map[string]any)
	if !ok {
		return "", errors.New("a death benefit is one of face_growth or face_by_policy_year")
	}
	var fields []string
	for _, k := range []string{"basis", "step"} {
		if s, _ := g[k].(string); s != "" {
			fields = append(fields, k+": "+s)
		}
	}
	for _, k := range []string{"to_policy_year", "max_multiple"} {
		if g[k] == nil || g[k] == "" {
			continue
		}
		s, err := emitLeaf(g[k], func(v any) (string, error) { return leafNumber(v, false) })
		if err != nil {
			return "", fmt.Errorf("face_growth.%s: %w", k, err)
		}
		if s != "0" {
			fields = append(fields, k+": "+s)
		}
	}
	return "{face_growth: {" + strings.Join(fields, ", ") + "}}", nil
}

// improvementPairs orders an improvement's keys: rate or scale, type, then
// base_year, last_year and years when set.
func improvementPairs(v any, dir string) ([][2]string, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("expected rate or scale, type and base_year")
	}
	var out [][2]string
	if s, ok := m["scale"]; ok && s != nil {
		// Scale table chosen with no file yet (the page writes scale: "").
		p := strings.TrimSpace(fmt.Sprint(s))
		if p == "" {
			return nil, errors.New("choose a scale table file")
		}
		out = append(out, [2]string{"scale", yamlString(relTo(dir, p))})
	} else if r := m["rate"]; r != nil && r != "" { // blank: left out, the loader's 0
		r, err := leafNumber(r, false)
		if err != nil {
			return nil, fmt.Errorf("rate: %w", err)
		}
		out = append(out, [2]string{"rate", r})
	}
	t := strings.TrimSpace(fmt.Sprint(m["type"]))
	if m["type"] == nil || t == "" {
		t = "generational"
	}
	out = append(out, [2]string{"type", yamlString(t)})
	for _, k := range []string{"base_year", "last_year", "years"} { // blank: left out, the loader's
		if x := m[k]; x != nil && strings.TrimSpace(fmt.Sprint(x)) != "" {
			y, err := wholeLeaf(k, x)
			if err != nil {
				return nil, err
			}
			out = append(out, [2]string{k, y})
		}
	}
	return out, nil
}

// emitLeaf writes a number, or a list by policy year, of a block: typed
// through typed, a read from a column or a table through leafNumber, and
// rules, the other form the loader takes there, as the page holds them,
// whole. The loader checks it on the save.
func emitLeaf(v any, typed func(any) (string, error)) (string, error) {
	switch x := v.(type) {
	case map[string]any:
		return leafNumber(x, false)
	case []any:
		if len(x) > 0 {
			if _, rules := x[0].(map[string]any); rules {
				return flow(x), nil
			}
		}
	}
	return typed(v)
}

func emitVector(v any) (string, error) {
	var l []any
	switch x := v.(type) {
	case nil:
	case []any:
		l = x
	case float64, int:
		// One number, as the file wrote it: a list by year whose loader
		// also takes a constant (prepayment.cpr, assumptions.YearList)
		// keeps it; one that does not is the loader's error, as before.
		n, _ := num(x)
		return fmtNum(n), nil
	default:
		return "", errors.New("expected a list of numbers")
	}
	parts := make([]string, len(l))
	for i, x := range l {
		if x == nil {
			return "", fmt.Errorf("number %d in the list is blank: give a number (0 for none)", i+1)
		}
		n, err := num(x)
		if err != nil {
			return "", fmt.Errorf("element %d: %w", i+1, err)
		}
		parts[i] = fmtNum(n)
	}
	return "[" + strings.Join(parts, ", ") + "]", nil
}

func num(v any) (float64, error) {
	switch x := v.(type) {
	case float64:
		return x, nil
	case int:
		return float64(x), nil
	case int64:
		return float64(x), nil
	case uint64:
		return float64(x), nil
	case string:
		if f, err := yamlx.ParseFinite(strings.TrimSpace(x)); err == nil {
			return f, nil
		}
	}
	return 0, fmt.Errorf("%v is not a number", v)
}

func fmtNum(x float64) string { return strconv.FormatFloat(x, 'f', -1, 64) }

// flatRateOf is a table key's value written as a flat rate (UI03: one
// rate in place of the whole table, assumptions.FlatRate): a number, or
// text that reads as one, is written as a YAML number, never a quoted
// path (so extends' path rewriting and the run's input files pass it by).
func flatRateOf(v any) (string, bool) {
	switch x := v.(type) {
	case float64, int, int64, uint64:
		n, _ := num(x)
		return fmtNum(n), true
	case string:
		if n, ok := assumptions.FlatRate(x); ok {
			return fmtNum(n), true
		}
	}
	return "", false
}

// yamlString writes a string as a YAML scalar, quoting it only when needed.
func yamlString(s string) string {
	return yamlx.TextScalar(s)
}

// ---- HTTP ------------------------------------------------------------------

// appliesTo reports whether an assumption applies to a product type. With no
// product type (a file opened on its own) every assumption applies.
func (f assumptionField) appliesTo(product string) bool {
	return product == "" || len(f.Products) == 0 || slices.Contains(f.Products, product)
}

// forProduct sets the assumptions that do not apply to a product type to
// their defaults (lapse_by_policy_year: [] for a SPIA, say), or leaves them
// out when they belong to an optional block such as post_level_term.
func forProduct(values map[string]any, product string) {
	fillBlocks(values, product)
	for _, f := range assumptionFields {
		if f.appliesTo(product) {
			continue
		}
		if f.Group != "" {
			values[f.Key] = nil
		} else {
			values[f.Key] = defaultValue(f)
		}
	}
}

// fillBlocks fills the blocks a product always has (account_value for an
// FDA, universal_life for a UL: projection.ProductBlocks) from their keys'
// defaults (Fill): the whole block when the values do not have it, and any
// key of it they leave out, but for the keys that start blank (blankKeys),
// whose blank meaning is not their Default.
func fillBlocks(values map[string]any, product string) {
	if product == "" {
		return
	}
	blank := blankKeys(product)
	for _, f := range assumptionFields {
		if f.Fill && f.appliesTo(product) && values[f.Key] == nil && !slices.Contains(blank, f.Key) {
			values[f.Key] = defaultValue(f)
		}
	}
}

// isDefault reports whether a form value is a field's default.
func isDefault(f assumptionField, v any) bool {
	a, err1 := json.Marshal(v)
	b, err2 := json.Marshal(defaultValue(f))
	return err1 == nil && err2 == nil && bytes.Equal(a, b)
}

// product is a line of business and its files, from the current run file.
type product struct {
	Name        string `json:"name"`
	Type        string `json:"type"` // product type, or "" when the line has none yet
	Assumptions string `json:"assumptions"`
	Inforce     string `json:"inforce"`
	Layout      string `json:"layout"`
}

// layoutsIn lists the in-force layouts in the inforce/ folder next to the
// projection YAML (absolute paths, sorted).
func layoutsIn(projDir string) []string { return yamlFilesIn(filepath.Join(projDir, "inforce")) }

var productName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// defaultValue is a field's default as the form holds it: a single rule for
// a Varying field.
func defaultValue(f assumptionField) any {
	if strings.HasPrefix(f.Kind, "v_") {
		return []rule{{When: map[string]any{}, Value: f.Default}}
	}
	return f.Default
}

func defaultAssumptions() map[string]any {
	out := map[string]any{}
	for _, f := range assumptionFields {
		if f.Group != "" {
			out[f.Key] = nil
		} else {
			out[f.Key] = defaultValue(f)
		}
	}
	return out
}

// overrideView is a file that extends another, as the form shows it.
type overrideView struct {
	values     map[string]any     // the merged (effective) values
	baseValues map[string]any     // the base's, as seen from the file
	overrides  []string           // the fields the file itself sets (or removes)
	operators  map[string]fieldOp // the fields it scales or adds to ({times: x}), by key
	extends    string             // the base, as written
	// extendsPath is the base's absolute path, and chain every file read,
	// the file first.
	extendsPath string
	chain       []string
	// sources names, for each field a base sets, the nearest file of the
	// chain that sets it (its file name), by key.
	sources map[string]string
}

// readOverrides reads a file that extends another: its merged values, its
// base's values, and which fields it sets itself.
func readOverrides(path string, raw []byte, prod string) (*overrideView, error) {
	moved := pageOptions()
	doc, chain, _, err := yamlx.LoadMergedWith(path, moved)
	if err != nil {
		return nil, err
	}
	text, _ := doc.Canonical()
	values, err := parseAssumptions(text)
	if err != nil {
		return nil, err
	}
	child, _, err := yamlx.ParseFile(path)
	if err != nil {
		return nil, err
	}
	ext, err := yamlx.Extends(child)
	if err != nil {
		return nil, err
	}
	basePath, _ := filepath.Abs(yamlx.Rel(path, ext))
	baseValues, err := readBaseValues(basePath, filepath.Dir(path), prod)
	if err != nil {
		return nil, err
	}
	fillBlocks(values, prod)
	var own map[string]any
	if err := yamlx.Unmarshal(raw, &own); err != nil {
		return nil, err
	}
	if own == nil {
		own = map[string]any{}
	}
	yamlx.MoveMap(own, assumptions.UpgradeMoves)
	overrides := []string{}
	for _, f := range assumptionFields {
		if childSets(own, f.Key) {
			overrides = append(overrides, f.Key)
		}
		// A key the file sets to ~, or under a block set to ~
		// (switchedoff.go): none, not the default the reader fills in.
		if offAt(own, f.Key) {
			values[f.Key] = nil
		}
	}
	return &overrideView{values: values, baseValues: baseValues, overrides: overrides, operators: ownOperators(own), extends: ext, extendsPath: basePath, chain: chain,
		sources: chainSources(chain[1:])}, nil
}

// readBaseValues are a base file's values (its chain merged) as a file in
// dir that extends it sees them: its paths relative to dir, the product's
// blocks filled.
func readBaseValues(basePath, dir, prod string) (map[string]any, error) {
	bdoc, _, _, err := yamlx.LoadMergedWith(basePath, assumptions.Options(nil))
	if err != nil {
		return nil, err
	}
	// Every path the merged file rewrites (a table read by a rule or an
	// item's number, from_table, too): the base is then compared with the
	// file's own values as the file sees them.
	yamlx.RewritePaths(bdoc, assumptions.Options(nil).PathKeys, filepath.Dir(basePath), dir)
	btext, _ := bdoc.Canonical()
	baseValues, err := parseAssumptions(btext)
	if err != nil {
		return nil, err
	}
	fillBlocks(baseValues, prod)
	return baseValues, nil
}

// chainSources names, for each field one of bases sets (the chain after
// the file, nearest first), the first of them that sets it: its file name.
// A base that cannot be read names nothing (the merge said why).
func chainSources(bases []string) map[string]string {
	out := map[string]string{}
	for _, b := range bases {
		raw, err := disk.Read(b)
		if err != nil {
			continue
		}
		var m map[string]any
		if yamlx.Unmarshal(raw, &m) != nil || m == nil {
			continue
		}
		yamlx.MoveMap(m, assumptions.UpgradeMoves)
		for _, f := range assumptionFields {
			if _, ok := out[f.Key]; !ok && childSets(m, f.Key) {
				out[f.Key] = filepath.Base(b)
			}
		}
	}
	return out
}

// childSets reports whether a file sets a dotted key itself: the key, or a
// map above it set to ~ (which removes the block).
func childSets(doc map[string]any, key string) bool {
	var cur any = doc
	for _, part := range strings.Split(key, ".") {
		m, ok := cur.(map[string]any)
		if !ok {
			return false
		}
		v, ok := m[part]
		if !ok {
			return false
		}
		if v == nil {
			return true
		}
		cur = v
	}
	return true
}

// The indexed_universal_life block (product iul) and its optional parts.
const (
	iulKeys           = "indexed_universal_life"
	optionalIULSGKeys = "indexed_universal_life.secondary_guarantees"
	optionalIULAlloc  = "indexed_universal_life.default_premium_allocation"
)

// iulFields are the indexed_universal_life block's keys: the UL and FIA
// entries it shares, under the IUL block (every universal_life key but
// crediting, and fixed_indexed_annuity's scenario files, scenario and
// strategies), then the IUL's own keys.
var iulFields = func() []assumptionField {
	// The field moves under the IUL block by its group; its section is
	// placed by its key (placeField), like every other field's.
	under := func(f assumptionField, from string) assumptionField {
		f.Key = iulKeys + strings.TrimPrefix(f.Key, from)
		switch f.Group {
		case ulKeys, fiaKeys:
			f.Group = iulKeys
		case optionalSGKeys:
			f.Group = optionalIULSGKeys
		}
		return f
	}
	var out []assumptionField
	for _, f := range fiaFields {
		switch f.Key {
		case "fixed_indexed_annuity.hedge.cash_flows", "fixed_indexed_annuity.hedge.term_in_progress_payoff":
			out = append(out, under(f, fiaKeys))
		}
	}
	for _, f := range ulFields {
		out = append(out, under(f, ulKeys))
	}
	for _, f := range fiaFields {
		if f.Key == "fixed_indexed_annuity.strategies" {
			f = under(f, fiaKeys)
			f.Help = "The strategies a policy's account value can be held in, as for a fixed indexed annuity. Add each one below: its name (as the in-force strategies field names it), its crediting method, its term and its rates by policy year."
			out = append(out, f)
		}
	}
	return append(out,
		assumptionField{Key: optionalIULAlloc, Section: "Indexed universal life", Label: "Default premium allocation", Kind: kindVItemList, Group: optionalIULAlloc,
			Default: map[string]any{},
			Help:    "Share of each premium for each strategy, by strategy name, summing to 1, for a record that holds no strategies yet (new business). A record's own allocation comes first, then its strategy values' shares."},
		assumptionField{Key: iulKeys + ".charge_source", Section: "Indexed universal life", Label: "Charge source", Kind: kindChoice, Group: iulKeys, Fill: true,
			Options: names(assumptions.ChargeProRata, assumptions.ChargeFixedFirst), Defaulted: true, Default: "pro_rata",
			Help: "Which strategies the monthly deductions and partial withdrawals come from. 'pro rata': every strategy in proportion to its value. 'fixed first': the fixed strategies until they run out, then pro rata, moved back to the index strategies at each month-end."},
	)
}()

// emitRateTable writes a rate table key's value: the file, relative to the
// YAML, or {file, columns} when a header is mapped. A blank one is left out.
func emitRateTable(v any, dir string) (string, error) {
	switch x := v.(type) {
	case nil:
		return "", errOmit
	case map[string]any:
		file := strings.TrimSpace(fmt.Sprint(x["file"]))
		if x["file"] == nil || file == "" {
			return "", errors.New("choose the table's CSV file")
		}
		cols, _ := x["columns"].(map[string]any)
		rules := tableReadingRulesFlow(x)
		if len(cols) == 0 && rules == "" {
			return " " + yamlString(relTo(dir, file)), nil
		}
		out := " {file: " + yamlString(relTo(dir, file))
		if len(cols) > 0 {
			var parts []string
			for _, h := range slices.Sorted(maps.Keys(cols)) {
				parts = append(parts, yamlString(h)+": "+yamlString(strings.TrimSpace(fmt.Sprint(cols[h]))))
			}
			out += ", columns: {" + strings.Join(parts, ", ") + "}"
		}
		return out + rules + "}", nil
	}
	s := strings.TrimSpace(fmt.Sprint(v))
	if s == "" {
		return "", errOmit
	}
	return " " + yamlString(relTo(dir, s)), nil
}

// tableRefFlow writes a standard table key's mapping form (TB5: {file,
// between}, the file relative to dir) as flow YAML; ok false for any
// other value (a file name, a flat rate).
func tableRefFlow(v any, dir string) (string, bool) {
	m, ok := v.(map[string]any)
	if !ok {
		return "", false
	}
	f, ok := m["file"].(string)
	if !ok {
		return "", false
	}
	return "{file: " + yamlString(relTo(dir, strings.TrimSpace(f))) + tableReadingRulesFlow(m) + "}", true
}

func tableReadingRulesFlow(m map[string]any) string {
	var out string
	for _, key := range []string{"between", "past_last_row", "past_last_column"} {
		if value, ok := m[key].(string); ok && strings.TrimSpace(value) != "" {
			out += ", " + key + ": " + yamlString(strings.TrimSpace(value))
		}
	}
	return out
}
