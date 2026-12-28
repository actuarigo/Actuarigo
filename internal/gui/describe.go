package gui

// The read-back service (SPEC_V0b): every block of the product page ends in
// one or two sentences in plain words, built from the page's values through
// the field's loader, so the words describe what the engine will do. The
// page posts a field's key and its current value (for a list item, the
// item and its index) to POST /api/describe, debounced after each change,
// and puts the words under the block and each loader error on its row.
//
// Describers are registered by field key in describers, an explicit map
// (no init-time registry); each lives with the code of its block
// (describeIndexStrategy in indexstrategies.go) and reads the value through the
// block's loader, never from the raw page value.

import (
	"fmt"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
)

// described is a value's words.
type described struct {
	// Text is the read-back: one or two sentences under the block or at the
	// bottom of a list item's open row ("" while the value does not load).
	Text string `json:"text"`
	// Summary is a list item's one line in its collapsed row (the strategy
	// page's credit: "100% of the return, capped at 9.00% · renewal: cap
	// solved").
	Summary string `json:"summary,omitempty"`
	// Sub is the line under an item's name (the strategy page's "Index at
	// 6.00% a year · 1-year point to point").
	Sub string `json:"sub,omitempty"`
	// Tag is a list item's tag beside its row (a commission's Heaped,
	// Renewal or Year 1 heaped).
	Tag string `json:"tag,omitempty"`
	// Parts are words for the block's inner keys, by inner key.
	Parts map[string]string `json:"parts,omitempty"`
	// Names are the user's own names the words hold (an in-force column's
	// header), drawn as such (.colname), never read as engine keys.
	Names []string `json:"names,omitempty"`
	// Errors are the loader's, each with the inner key it is about ("" for
	// the block as a whole), so the page shows each on its row.
	Errors []describeError `json:"errors"`
	// Items, for a whole list described at once, are its items' words in
	// order.
	Items []described `json:"items,omitempty"`
	// Words are Text in runs, some bold (an asset class page's words,
	// describe_class.go); the page draws them in place of Text.
	Words []wordPart `json:"words,omitempty"`
}

// describeError is one loader error and the inner key it names.
type describeError struct {
	Key     string `json:"key"`
	Message string `json:"message"`
}

// describer puts one field's value in words. Item describes one item of a
// list field (an index strategy); Value a field's whole value (a block);
// Values a field's whole value with the page's other values (values, by
// key: the inputs its words also read, such as extended term's amount).
// Each is given the field's schema (its item schema for a list) and the
// key to name in errors; Item the document's path too (the tables a
// secondary guarantee reads).
//
// Block describes a block of several fields drawn as one (the UL charges
// table, the commissions schedule, the expenses table): its key is the
// block's (blockTable.Key), not a field's, and the request's value the
// page's values of the block's fields, by key.
type describer struct {
	Item   func(f assumptionField, product string, item map[string]any, key, path string) described
	Value  func(f assumptionField, product string, value any, key string) described
	Values func(f assumptionField, product string, value any, values map[string]any, key string) described
	// ValueIn is Value given the document's path too (the files the
	// value names, relative to it: a rates table).
	ValueIn func(f assumptionField, product string, value any, key, path string) described
	Block   func(req describeRequest) described
}

// describers are the read-backs, by field key.
var describers = map[string]describer{
	fiaKeys + ".strategies":    {Item: describeIndexStrategy},
	iulKeys + ".strategies":    {Item: describeIndexStrategy},
	"death_benefit":            {Value: describeDeathBenefit},
	"cash_values":              {Value: describeCashValues},
	limitedKey:                 {Value: describeLimitedDeathBenefit},
	lapseRatesKey:              {ValueIn: describeLapseIn},
	ulPrefix + persistencyKey:  {Value: describeULPremiums},
	iulPrefix + persistencyKey: {Value: describeULPremiums},
	lapseSkewKey:               {ValueIn: describeLapseIn},
	// UL's and IUL's Premium paid block (premiumpaid.go): each factor's
	// value under the formula.
	premiumPaidKey: {Block: describePremiumPaid},
	// The Lapse section (lapse.go): the shock grid's headings and the
	// dynamic lapse row's small line.
	lapseSCYearsKey:                    {Block: lapseSCYears},
	dynamicLapseSummaryKey:             {Block: dynamicLapseSummary},
	lapseDynamicKey:                    {Value: describeLapse},
	premiumTypeKey:                     {Value: describePremium},
	premiumOfKey:                       {Value: describePremium},
	ulPrefix + "coi.guaranteed_table":  {ValueIn: describeChargesIn},
	iulPrefix + "coi.guaranteed_table": {ValueIn: describeChargesIn},
	"eti_election":                     {Values: describeStops},
	"riders":                           {Item: describeRider},
	// What a surrender pays (surrender.go): the block's read-back, and the
	// minimum cash value's sentence.
	fdaContract + "surrender_charge_by_policy_year": {Value: describeSurrender},
	fiaContract + "surrender_charge_by_policy_year": {Value: describeSurrender},
	fdaContract + "minimum_cash_value.premium_pct":  {Value: describeSurrender},
	fiaContract + "minimum_cash_value.premium_pct":  {Value: describeSurrender},
	commissionsKey: {Block: describeCommissions},
	expensesKey:    {Block: describeExpenses},
	// An expense or commission item's row and sub-page (commissions.go).
	expenseItemsKey:    {Item: describeCostItem},
	commissionItemsKey: {Item: describeCostItem},
	// Annuitization (layout_fda.go): the page's read-back.
	annuitizationKey: {Block: describeAnnuitization},
	// The endowment's Benefits block (endowment.go): the block's read-back
	// on its maturity benefit, and a survival benefit's words.
	endowmentMaturityKey: {Value: describeEndowment},
	endowmentSurvivalKey: {Item: describeSurvivalBenefit},
	// Secondary guarantees (guarantees.go): each guarantee and the list.
	sgListKey(ulPrefix):   {Item: describeGuarantee},
	sgListKey(iulPrefix):  {Item: describeGuarantee},
	sgBlockKey(ulPrefix):  {Block: describeGuarantees},
	sgBlockKey(iulPrefix): {Block: describeGuarantees},
	// The Dividends block (dividends.go).
	dividendsBlockKey: {Block: describeDividends},
	// Policy loans (loans.go): the block's read-back on its loan rate.
	loanChargedKey: {Value: describePolicyLoans},
	// Mortality (mortality.go): the section's read-back, over its keys.
	"mortality": {Block: func(req describeRequest) described {
		m, _ := req.Value.(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		return describeMortality(req.Product, m, filepath.Dir(req.Path))
	}},
	// Prudent-estimate mortality (layout_sensitivity.go): the group's
	// read-back on a sensitivity's Mortality.
	towardReadBack: {Block: describeToward},
	// Crediting (crediting.go): the block's read-back on the rules.
	"account_value.crediting":                         {Value: describeCrediting},
	ulPrefix + "crediting":                            {Value: describeCrediting},
	"interest_sensitive_whole_life.accumulation_rate": {Value: describeCrediting},
	// Lifetime income riders (incomeriders.go): each design, or the one
	// block.
	fdaContract + "glwb": {Item: describeIncomeRider},
	fiaContract + "glwb": {Item: describeIncomeRider},
	// Partial withdrawals (ratetable.go): typed, or from a table.
	fdaContract + "partial_withdrawal_by_policy_year": {ValueIn: describeWithdrawals},
	fiaContract + "partial_withdrawal_by_policy_year": {ValueIn: describeWithdrawals},
	ulPrefix + "partial_withdrawal_by_policy_year":    {ValueIn: describeWithdrawals},
	iulPrefix + "partial_withdrawal_by_policy_year":   {ValueIn: describeWithdrawals},
}

// hasDescriber reports whether a field's value has a read-back.
func hasDescriber(key string) bool { _, ok := describers[key]; return ok }

// describeRequest is a describe request: a field's key and the page's
// value for it, as the page holds it; for a list item, its index and the
// item; and the page's values of the other fields (Values, by key), which
// a block's words may read.
type describeRequest struct {
	Product string         `json:"product"`
	Key     string         `json:"key"`
	Index   *int           `json:"index"`
	Value   any            `json:"value"`
	Values  map[string]any `json:"values"`
	// Path is the document's, for a block that reads files relative to it
	// (the charges table's COI tables).
	Path string `json:"path" path:"file"`
	// Line is the product's line, for a rate table's words on the line's
	// in-force records (coverageWords).
	Line string `json:"line"`
	// Class is an asset class's name: its page's read-backs and formula
	// lines (classDescribers, describe_class.go).
	Class string `json:"class"`
}

// describe answers POST /api/describe.
func (s *Server) describe(r *http.Request) (any, error) {
	req, err := decode[describeRequest](r)
	if err != nil {
		return nil, err
	}
	if fn, ok := classDescribers[req.Key]; ok && req.Class != "" {
		return s.describeClass(fn, req)
	}
	d, err := describeValue(req)
	if err == nil && req.Line != "" && (req.Key == sgBlockKey(ulPrefix) || req.Key == sgBlockKey(iulPrefix)) {
		d = s.describeGuaranteesOnLine(req) // the policies the guarantees' ends read per policy give none
	}
	if err == nil && (req.Key == premiumTypeKey || req.Key == premiumOfKey) {
		d.Text = s.premiumColumnWords(req, d.Text)
	}
	if err == nil && d.Text != "" {
		if c := s.coverageWords(req); c != "" {
			d.Text += " " + c
		}
	}
	// A loader's message under a read-back names labels, not keys (UI02_4);
	// its Key still places it under its field.
	for i := range d.Errors {
		d.Errors[i].Message = plainMessage(d.Errors[i].Message)
	}
	return d, err
}

// describeValue is a request's words: an item's, a whole list's (each
// item's in Items), or a block's.
func describeValue(req describeRequest) (described, error) {
	d, ok := describers[req.Key]
	if !ok {
		return described{}, fmt.Errorf("%s has no read-back", req.Key)
	}
	if d.Block != nil {
		return d.Block(req), nil
	}
	var f *assumptionField
	for _, g := range liabilitySchema().Fields {
		if g.Key == req.Key {
			f = &g
			break
		}
	}
	if f == nil {
		return described{}, fmt.Errorf("%s is not an assumption", req.Key)
	}
	whole := func() described { // the field's whole value in words
		if d.Values != nil {
			return d.Values(*f, req.Product, req.Value, req.Values, req.Key)
		}
		if d.ValueIn != nil {
			return d.ValueIn(*f, req.Product, req.Value, req.Key, req.Path)
		}
		return d.Value(*f, req.Product, req.Value, req.Key)
	}
	if d.Item == nil {
		if req.Index != nil {
			return described{}, fmt.Errorf("%s is not a list", req.Key)
		}
		return whole(), nil
	}
	item := func(i int, v any) described {
		m, _ := v.(map[string]any)
		if m == nil {
			m = map[string]any{}
		}
		return d.Item(*f, req.Product, m, fmt.Sprintf("%s[%d]", req.Key, i), req.Path)
	}
	if req.Index != nil {
		return item(*req.Index, req.Value), nil
	}
	if d.Value != nil || d.Values != nil || d.ValueIn != nil {
		return whole(), nil
	}
	list, _ := req.Value.([]any)
	out := described{Errors: []describeError{}, Items: make([]described, len(list))}
	for i, v := range list {
		out.Items[i] = item(i, v)
	}
	return out, nil
}

// sourced is a loaded value that says where each policy's comes from.
type sourced interface{ Source() assumptions.ReadSource }

// isGiven reports whether an assumption is given: also one read from a
// table, which a read-back's loader leaves unread (the run reads it), so it
// holds no rules yet (Varying.IsSet).
func isGiven[T any](v assumptions.Varying[T]) bool { return v.IsSet() || v.Source().Table != "" }

// oneSource is the in-force column or the table every policy's value comes
// from; ok false for one value or rules of the page's own.
func oneSource(v sourced) (s assumptions.ReadSource, ok bool) {
	s = v.Source()
	return s, s.Column != "" || s.Table != ""
}

// variesWords is a value that is not one for every policy, in words: what
// with its source ("a rate read per policy from the table caps.csv",
// readWords), or for rules "a rate that varies by policy". word puts a
// blank cell's value in words.
func variesWords(v sourced, what string, word func(float64) string) string {
	if s, ok := oneSource(v); ok {
		return what + " " + readWords(s, word)
	}
	return what + " that varies by policy"
}

// variesShort is variesWords for a summary: "a rate from table caps.csv".
func variesShort(v sourced, what string) string {
	if s, ok := oneSource(v); ok {
		return what + " " + readShort(s)
	}
	return what + " that varies by policy"
}

// errorsAt are loader errors, each with the inner key it names after key
// (the item's or block's key, and an item's " (NAME)").
func errorsAt(key string, msgs []string) []describeError {
	out := make([]describeError, len(msgs))
	for i, m := range msgs {
		out[i] = describeError{Key: innerKey(key, m), Message: m}
	}
	return out
}

var (
	itemNameErr   = regexp.MustCompile(`^ \([^)]*\)`)
	missingKeyErr = regexp.MustCompile(`^missing required key "([^"]+)"`)
	leadingKeyErr = regexp.MustCompile(`^([A-Za-z0-9_]+)[.:\[]`)
)

// innerKey is the first key a loader error names after key: in
// "fixed_indexed_annuity.strategies[0] (CAP).cap_by_policy_year: ...",
// cap_by_policy_year; in "...strategies[0] (CAP): missing required key
// "method"", method; "" when it names none.
func innerKey(key, msg string) string {
	at := strings.Index(msg, key)
	if at < 0 {
		return ""
	}
	rest := msg[at+len(key):]
	rest = itemNameErr.ReplaceAllString(rest, "")
	rest = strings.TrimLeft(strings.TrimPrefix(rest, "."), ": ")
	if m := missingKeyErr.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	if m := leadingKeyErr.FindStringSubmatch(rest); m != nil {
		return m[1]
	}
	return ""
}
