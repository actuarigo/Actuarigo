package assumptions

import (
	"fmt"
	"slices"
	"sort"
	"strings"
)

// Holding is one asset holding as a varies-by rule sees it (HoldingRules,
// Varying.ForHolding). Its fields are plain text, so that assumptions stays
// free of the asset types: the asset loader fills them.
type Holding struct {
	ID   string // the holding's ID, for messages
	File string // the holdings file it is read from, for messages
	// Kind is the holdings file's kind: bonds, external, mortgages or
	// structured (HoldingKinds).
	Kind string
	// Rating is the holding's rating code in the scheme's codes, after the
	// layout's code table.
	Rating string
	// Sector is the holding's asset class label (asset_class).
	Sector string
	// Portfolio is the name of the portfolio that holds it.
	Portfolio string
	// StatementSchedule is the holding's statement_schedule label (D, B or
	// BA), "" when it has none (an external asset left blank).
	StatementSchedule string
	// Attrs are the attributes the holdings layout declares, by name, as
	// text; nil when it declares none.
	Attrs map[string]string
}

// HoldingKinds are the kinds of holdings record a rule's kind matches, in
// the order messages list them: mortgages are the mortgage_holdings
// record's (AM1c), structured the structured_holdings record's (AM2c).
var HoldingKinds = []string{"bonds", "external", "mortgages", "structured"}

// field is the holding's value for a rule key: a holding key (kind,
// rating, sector, portfolio, statement_schedule) or a holdings attribute.
func (h Holding) field(key string) string {
	switch key {
	case "kind":
		return h.Kind
	case "rating":
		return h.Rating
	case "sector":
		return h.Sector
	case "portfolio":
		return h.Portfolio
	case "statement_schedule":
		return h.StatementSchedule
	}
	return h.Attrs[key]
}

// SetKey sets the holding's value for a holding key (kind, rating, sector,
// portfolio, statement_schedule), field's other half; false for any other
// key.
func (h *Holding) SetKey(key, value string) bool {
	switch key {
	case "kind":
		h.Kind = value
	case "rating":
		h.Rating = value
	case "sector":
		h.Sector = value
	case "portfolio":
		h.Portfolio = value
	case "statement_schedule":
		h.StatementSchedule = value
	default:
		return false
	}
	return true
}

// where names the holding for messages: its ID and file.
func (h Holding) where() string {
	if h.File == "" {
		return "holding " + h.ID
	}
	return fmt.Sprintf("holding %s (%s)", h.ID, h.File)
}

func (h Holding) String() string {
	s := fmt.Sprintf("%s: kind %q, rating %q, sector %q, portfolio %q", h.where(), h.Kind, h.Rating, h.Sector, h.Portfolio)
	if h.StatementSchedule != "" {
		s += fmt.Sprintf(", statement_schedule %q", h.StatementSchedule)
	}
	names := make([]string, 0, len(h.Attrs))
	for n := range h.Attrs {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		s += fmt.Sprintf(", %s %q", n, h.Attrs[n])
	}
	return s
}

// HoldingRules is an asset assumption that varies by holding: a Varying
// decoded for holdings. In YAML, one value or a list of rules on kind
// (HoldingKinds), rating, sector, portfolio, statement_schedule (each one
// value or a list) and the holdings layout's attributes, the first matching rule
// applying; a value may be read per holding from a holdings attribute
// (from_holdings, with a default for a blank cell), and codes map an
// attribute's (or rating's, sector's ...) codes to values:
//
//	rate:
//	  - {rating: [AAA, AA], value: 0.0002}
//	  - {rating: [A, BBB], sector: corporate, value: 0.0015}
//	  - {kind: external, value: 0.0030}
//	  - {issuer_type: private, value: 0.0040}   # a holdings attribute
//	  - {value: 0.0020}
//	investment_expense: {from_holdings: inv_exp_bps, default: 0.0010}
//
// A policy key (sex, issue_age, ...) or from_inforce is an error. Which
// subject a Varying is for is fixed by its type when decoded: a loader
// declares a holdings key as HoldingRules, a policy key as Varying. Rating,
// sector and statement_schedule codes are text here; the asset loader
// checks them against the rating scales, the asset classes and D, B, BA.
// HoldingRules gives no For: its
// rules match holdings only.
type HoldingRules[T any] struct{ v Varying[T] }

// HoldingFlat returns a holding assumption with the same value for every
// holding.
func HoldingFlat[T any](x T) HoldingRules[T] {
	v := Flat(x)
	v.holdings = true
	return HoldingRules[T]{v: v}
}

// UnmarshalYAML reads one value or a rule list on holdings.
func (h *HoldingRules[T]) UnmarshalYAML(unmarshal func(any) error) error {
	h.v.holdings = true
	return h.v.UnmarshalYAML(unmarshal)
}

// ForHolding returns the value for a holding: the first rule that matches.
func (h HoldingRules[T]) ForHolding(x Holding) (T, error) { return h.v.ForHolding(x) }

// Matches reports whether some rule matches the holding (whatever its
// value resolves to): a holding no rule matches has no value, where an
// assumption is on only for the holdings its rules reach.
func (h HoldingRules[T]) Matches(x Holding) bool {
	r := h.ruleFor(x)
	return r != nil && !r.row.isStop() && !r.holdingLeftOut()
}

// LeftOut reports whether the holding is as with the key left out: a rule
// takes it that has no value (one a stress leaves to a class without the key
// among them), or whose table has no row for it.
func (h HoldingRules[T]) LeftOut(x Holding) bool {
	r := h.ruleFor(x)
	return r != nil && r.holdingLeftOut()
}

// SomeLeftOut reports whether some rule leaves its holdings as with the key
// left out (LeftOut).
func (h HoldingRules[T]) SomeLeftOut() bool {
	return slices.ContainsFunc(h.v.rules, func(r rule[T]) bool { return r.holdingLeftOut() })
}

// holdingLeftOut reports whether the holdings a rule takes are as with the
// key left out (LeftOut).
func (r *rule[T]) holdingLeftOut() bool {
	return r.row.isMiss() || r.row.isLeft() || r.blankValue && r.from == ""
}

// HoldingRuleWord is a holding rule condition's value in one spelling, as the
// asset loader reads it (a rating, a sector and a statement schedule in any
// case), for the rules a file leaves to its base (yamlx rulelinks.go).
// Any other key's value is its text, as matchesHolding compares it.
func HoldingRuleWord(key, text string) string {
	switch key {
	case "rating", "statement_schedule":
		return strings.ToUpper(strings.TrimSpace(text))
	case "sector":
		return strings.ToLower(strings.TrimSpace(text))
	}
	return text
}

// ruleFor is the first rule that matches the holding, nil for none.
func (h HoldingRules[T]) ruleFor(x Holding) *rule[T] {
	for i := range h.v.rules {
		if h.v.rules[i].when.matchesHolding(x) {
			return &h.v.rules[i]
		}
	}
	return nil
}

// Values returns every value the file gives, in rule order (Varying.Values).
func (h HoldingRules[T]) Values() []T { return h.v.Values() }

// IsSet reports whether the assumption has rules.
func (h HoldingRules[T]) IsSet() bool { return h.v.IsSet() }

// IsFlat reports whether the assumption is one value for every holding.
func (h HoldingRules[T]) IsFlat() bool { return h.v.IsFlat() }

// ReadsHoldings reports whether a rule reads its value from a holdings
// attribute (from_holdings).
func (h HoldingRules[T]) ReadsHoldings() bool { return h.v.ReadsInforce() }

// Validate runs check on every value the file gives and keeps it for each
// value read from a holdings attribute (Varying.Validate).
func (h *HoldingRules[T]) Validate(check func(T) error) []error {
	return append(h.v.Validate(check), h.validateSchedules(check)...) // a table's values along its index too
}

// Named returns the assumption with its YAML key set, for error messages.
func (h HoldingRules[T]) Named(name string) HoldingRules[T] {
	h.v.name = name
	return h
}

// Attributes lists what the rules match on or read: the holding keys
// (kind, rating, sector, portfolio) in that order, then the holdings
// attributes in sorted order, for the asset loader to check the layout
// declares them.
func (h HoldingRules[T]) Attributes() []string { return h.v.Attributes() }

// MapHoldingRules converts each rule's value with f, keeping the rules, and
// names the result (MapVarying).
func MapHoldingRules[T, U any](h HoldingRules[T], name string, f func(T) (U, error)) (HoldingRules[U], error) {
	v, err := MapVarying(h.v, name, f)
	return HoldingRules[U]{v: v}, err
}

// operatorState is the rules' pending operators, for the walk of a decoded
// file (unusedOperators).
func (h *HoldingRules[T]) operatorState() *pendingOps { return h.v.pending }

// MapCondition checks and rewrites each value a rule matches a holding key
// on (rating, sector, kind or portfolio; a code of codes on it too) with
// f, which returns the value as the asset loader keeps it (a rating code in
// its scheme's form), or an error naming why it is not one. The rules are
// changed in place; the errors are each value's, in rule order.
func (h *HoldingRules[T]) MapCondition(key string, f func(string) (string, error)) []error {
	var errs []error
	for i := range h.v.rules {
		vals := h.v.rules[i].when.attrs[key]
		for j, s := range vals {
			got, err := f(s)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s: %s %q: %w", h.v.key(), key, s, err))
				continue
			}
			vals[j] = got
		}
	}
	return errs
}

// UnusedOperators walks a decoded file (a pointer to its struct) for the
// operators over an absent base that no default took: an error for each
// (yamlx.NothingToApplyTo). A loader with no defaults for its holding rules
// (the asset loaders) calls it after decoding.
func UnusedOperators(file any) []error {
	errs, _ := unusedOperators(file)
	return errs
}
