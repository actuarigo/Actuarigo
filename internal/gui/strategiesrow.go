package gui

// The product page's Index strategies row (SPEC_I3a): how an FIA's or an
// IUL's in-force file holds each policy's strategies, one amount column
// per strategy or pairs of description and amount columns (the layout's
// strategy lists read from several columns, SPEC_I1a); what its headers
// say (detectStrategies, also what an attach writes); and, for pairs,
// which strategy each description is: the strategies field's code table
// (values:) and leave_out:, with a suggestion where the words match a
// strategy's name, method or index.
//
// The row is the strategies group's list row (listrow.go: read from the
// file's cells as written, scanList), the first user of the general row;
// the summary gives it in the strategies' words (strategiesRow,
// strategiesView), as the product page and the strategy page read it.

import (
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// maxStrategyPairs is the most pairs a list row offers.
const maxStrategyPairs = 20

// strategiesGroup is the catalogue's aligned strategies, the first list
// group (listrow.go): a description and its amount, current rate and
// return to date per pair; the strategies are the basis' (an FIA's, or an
// IUL's indexed part); the amounts add up to the account value.
var strategiesGroup = &listGroup{
	Names: "strategies",
	Values: []listValue{
		{Field: "strategy_values", Role: "amount", Label: "Amount column", None: "None: holds nothing"},
		{Field: "strategy_current_rates", Role: "rate", Label: "Current rate column", None: "None: typed rate"},
		{Field: "strategy_term_returns_to_date", Role: "return", Label: "Return to date column", None: "None: 0"},
	},
	Fields: []string{"strategies", "strategy_values", "strategy_current_rates", "strategy_term_returns_to_date", "strategy_premium_allocation"},
	Label:  "Index strategies", Item: "strategy", Items: "strategies", Total: "account_value",
	takes: projection.ProductTakesStrategies,
	defined: func(b *assumptions.Basis) ([]listItem, bool) {
		var out []listItem
		if fia := basisFIA(b); fia != nil {
			for _, s := range fia.Strategies {
				out = append(out, listItem{Name: s.Name, Method: string(s.Method), Index: s.IndexName})
			}
		}
		return out, b != nil
	},
	suggest: func(code string, b *assumptions.Basis, _ []listItem) (string, string) {
		if fia := basisFIA(b); fia != nil {
			return suggestStrategy(code, fia.Strategies)
		}
		return "", ""
	},
	detect: func(headers, names []string) *listDetection {
		d := detectStrategies(headers, names)
		out := &listDetection{Form: d.Form, Pairs: d.Pairs, Text: d.Text}
		for _, c := range d.Columns {
			out.Columns = append(out.Columns, listColumn{Item: c.Strategy, Amount: c.Amount, Rate: c.Rate, Return: c.Return})
		}
		return out
	},
}

// strategyPair is a list row's pair (listPair): a description, its amount,
// current rate and return to date.
type strategyPair = listPair

// strategyColumn is one strategy's columns, one amount column per
// strategy.
type strategyColumn struct {
	Strategy string `json:"strategy"`
	Amount   string `json:"amount,omitempty"`
	Rate     string `json:"rate,omitempty"`
	Return   string `json:"return,omitempty"`
}

// strategyDesc is one distinct description across the pairs (a list
// row's code, listCode): the pair columns and the rows holding it, their
// amounts, the strategy its code table gives (or the strategy of that
// name, with no code table), left out (leave_out), and, with neither,
// Pending, with a suggestion and why; NotInBasis: its strategy is not one
// of the basis' (SPEC_C3: it isn't a strategy yet, as Pending is).
type strategyDesc struct {
	Value      string  `json:"value"`
	Pairs      int     `json:"pairs"`
	Policies   int     `json:"policies"`
	Amount     float64 `json:"amount"`
	Strategy   string  `json:"strategy,omitempty"`
	LeftOut    bool    `json:"left_out,omitempty"`
	Pending    bool    `json:"pending,omitempty"`
	NotInBasis bool    `json:"not_in_basis,omitempty"`
	Suggest    string  `json:"suggest,omitempty"`
	Why        string  `json:"why,omitempty"`
}

// strategyHeld is one strategy the file holds (SPEC_C3): the descriptions
// mapping to it (pairs), the rows holding it and their amounts, and
// whether the basis has it (InBasis; true while the basis does not load).
type strategyHeld struct {
	Strategy     string   `json:"strategy"`
	Descriptions []string `json:"descriptions,omitempty"`
	Policies     int      `json:"policies"`
	Amount       float64  `json:"amount"`
	InBasis      bool     `json:"in_basis"`
}

// strategyDetection is what a file's headers say: pairs (headers that
// differ only by a number), one amount column per strategy (headers
// naming a strategy), both (the user chooses), or nothing; Text says it.
type strategyDetection struct {
	Form    string           `json:"form"`
	Pairs   []strategyPair   `json:"pairs,omitempty"`
	Columns []strategyColumn `json:"columns,omitempty"`
	Text    string           `json:"text"`
}

// basisStrategy is a strategy of the basis, for the picker.
type basisStrategy struct {
	Name   string `json:"name"`
	Method string `json:"method"`
	Index  string `json:"index,omitempty"`
}

// strategiesRow is the Index strategies row in its own words: the
// strategies group's list row (list) as the page and the strategy page
// read it.
type strategiesRow struct {
	// Form is how the layout reads the strategies: "pairs", "columns"
	// (one amount column per strategy), "one" (| between strategies in
	// one column) or "" (not read).
	Form         string           `json:"form"`
	Pairs        []strategyPair   `json:"pairs,omitempty"`
	PerStrategy  []strategyColumn `json:"per_strategy,omitempty"`
	Descriptions []strategyDesc   `json:"descriptions,omitempty"`
	// Rows are the rows scanned; AVRows those giving an account value,
	// AddUp those of them whose amounts add up to it.
	Rows   int `json:"rows"`
	AVRows int `json:"av_rows"`
	AddUp  int `json:"add_up"`
	// Twice are the rows holding one strategy in two pairs (added
	// together); Skipped the pairs with no description and no amount;
	// NoStrategy the rows holding an amount in a pair with no description.
	Twice      int `json:"twice"`
	Skipped    int `json:"skipped"`
	NoStrategy int `json:"no_strategy"`
	// Rejected are the reader's rejections on the strategy lists (the
	// pairing rules), by reason; LeftOut the rows leave_out rejects.
	Rejected []reasonCount      `json:"rejected"`
	LeftOut  int                `json:"left_out"`
	Detected *strategyDetection `json:"detected,omitempty"`
	Basis    []basisStrategy    `json:"basis,omitempty"`
	// Held are the strategies the file holds (SPEC_C3), the basis' first,
	// in its order, then the others by name; Amount the amounts on the
	// rows scanned, every strategy's.
	Held   []strategyHeld `json:"held,omitempty"`
	Amount float64        `json:"amount"`
	// Unmatched are the descriptions with no strategy (Pending) or one the
	// basis lacks (NotInBasis), or, one amount column per strategy, the
	// strategies the basis lacks; UnmatchedPolicies the rows holding one:
	// things to confirm, a run refused.
	Unmatched         int `json:"unmatched"`
	UnmatchedPolicies int `json:"unmatched_policies"`
	// Coded: the strategies field has a code table (a description not in
	// it is no strategy's, whatever its words).
	Coded bool `json:"coded,omitempty"`
	// list is the row in the list row's words, which the row is a view of.
	list *listRow
}

// strategiesView is a strategies group's list row in the strategies' words.
func strategiesView(lr *listRow) *strategiesRow {
	row := &strategiesRow{Form: lr.Form, Pairs: lr.Pairs, Rows: lr.Rows, AVRows: lr.TotalRows, AddUp: lr.AddUp, Twice: lr.Twice, Skipped: lr.Skipped,
		NoStrategy: lr.NoItem, Rejected: lr.Rejected, LeftOut: lr.LeftOut, Amount: lr.Amount, Unmatched: lr.Unmatched, UnmatchedPolicies: lr.UnmatchedPolicies, Coded: lr.Coded, list: lr}
	for _, c := range lr.PerItem {
		row.PerStrategy = append(row.PerStrategy, strategyColumn{Strategy: c.Item, Amount: c.Amount, Rate: c.Rate, Return: c.Return})
	}
	for _, d := range lr.Codes {
		row.Descriptions = append(row.Descriptions, strategyDesc{Value: d.Value, Pairs: d.Pairs, Policies: d.Policies, Amount: d.Amount, Strategy: d.Item,
			LeftOut: d.LeftOut, Pending: d.Pending, NotInBasis: d.NotDefined, Suggest: d.Suggest, Why: d.Why})
	}
	if d := lr.Detected; d != nil {
		row.Detected = &strategyDetection{Form: d.Form, Pairs: d.Pairs, Text: d.Text}
		for _, c := range d.Columns {
			row.Detected.Columns = append(row.Detected.Columns, strategyColumn{Strategy: c.Item, Amount: c.Amount, Rate: c.Rate, Return: c.Return})
		}
	}
	for _, it := range lr.Items {
		row.Basis = append(row.Basis, basisStrategy{Name: it.Name, Method: it.Method, Index: it.Index})
	}
	for _, h := range lr.Held {
		row.Held = append(row.Held, strategyHeld{Strategy: h.Item, Descriptions: h.Codes, Policies: h.Policies, Amount: h.Amount, InBasis: h.Defined})
	}
	return row
}

// strategiesForm is how a layout reads the strategies (strategiesRow.Form).
func strategiesForm(l *projection.InforceLayout) string { return listForm(l, strategiesGroup) }

// strategiesRowOf is the row as the layout reads the file (nil when the
// layout reads no strategies and the product takes none): the strategies
// group's list row (listRowOf), in the strategies' words.
func strategiesRowOf(files Files, inforce string, l *projection.InforceLayout, product string) *strategiesRow {
	lr := listRowOf(files, inforce, l, product, strategiesGroup)
	if lr == nil {
		return nil
	}
	return strategiesView(lr)
}

// unknown are the descriptions the code table lacks (and leave_out does
// not name).
func (row *strategiesRow) unknown() []string { return row.list.unknown }

// addRejection counts a reader's rejection on the strategy lists by its
// reason (listRow.addRejection).
func (row *strategiesRow) addRejection(r projection.Rejection) {
	row.list.addRejection(r)
	*row = *strategiesView(row.list)
}

// clone is a copy of the row to resolve: the summary's is cached.
func (row *strategiesRow) clone() *strategiesRow { return strategiesView(row.list.clone()) }

// resolve completes the row with the basis (listRow.resolve).
func (row *strategiesRow) resolve(b *assumptions.Basis, headers []string) {
	row.list.resolve(b, headers)
	*row = *strategiesView(row.list)
}

// isStrategyField reports whether a rejection's field is a strategy list.
func isStrategyField(name string) bool { return strategiesGroup.has(name) }

var reasonDigits = regexp.MustCompile(`\d+(\.\d+)?`)

// basisFIA is a basis' strategies' block: an FIA's, or an IUL's indexed
// part; nil for none.
func basisFIA(b *assumptions.Basis) *assumptions.FixedIndexedAnnuity {
	switch {
	case b == nil:
	case b.FixedIndexedAnnuity != nil:
		return b.FixedIndexedAnnuity
	case b.IndexedUniversalLife != nil:
		return b.IndexedUniversalLife.Indexed
	}
	return nil
}

// ---- suggestions -------------------------------------------------------------

// methodWords are the words naming a crediting method, upper case.
var methodWords = map[assumptions.FIAMethod][]string{
	assumptions.FIACap:           {"CAP", "CAPPED"},
	assumptions.FIAParticipation: {"PAR", "PART", "PARTICIPATION"},
	assumptions.FIASpread:        {"SPREAD", "MARGIN"},
	assumptions.FIATrigger:       {"TRIGGER", "TRIG"},
	assumptions.FIAFixed:         {"FIXED", "FIX", "DECLARED", "GUARANTEED"},
	assumptions.FIAMonthlySum:    {"MONTHLY", "SUM"},
}

var wordSplit = regexp.MustCompile(`[^A-Z0-9]+`)

// suggestStrategy is the strategy a description's words point to, and why:
// its crediting method's word and its index's name (S&P 500 reads as
// SP500), and the words of its own name (each found adds, each missing
// takes off: SP500_CAP over SP500_AVG for "S&P 500 Annual Cap"). The one
// strategy scoring highest is suggested; a tie, or no strategy matching on
// more than its name's words or its index, suggests none.
func suggestStrategy(desc string, have []assumptions.FIAStrategy) (string, string) {
	up := strings.ToUpper(desc)
	words := wordSplit.Split(up, -1)
	compact := normHeader(desc)
	best, score, tie, why := "", 0, false, ""
	for _, s := range have {
		n, reasons, strong := 0, []string{}, false
		for _, w := range wordSplit.Split(strings.ToUpper(s.Name), -1) {
			switch {
			case w == "":
			case strings.Contains(compact, w):
				n++
			default:
				n--
			}
		}
		if idx := normHeader(s.IndexName); idx != "" && strings.Contains(compact, idx) {
			n += 2
			reasons = append(reasons, s.IndexName)
		}
		for _, w := range methodWords[s.Method] {
			if slices.Contains(words, w) {
				n += 3
				reasons, strong = append(reasons, string(s.Method)), true
				break
			}
		}
		if y := s.TermMonths / 12; y > 1 && (slices.Contains(words, strconv.Itoa(y)+"Y") || strings.Contains(up, strconv.Itoa(y)+" YEAR") || strings.Contains(up, strconv.Itoa(y)+"-YEAR")) {
			n++
			reasons = append(reasons, strconv.Itoa(y)+" years")
		}
		if normHeader(s.Name) == compact {
			n, reasons, strong = n+10, []string{"its name"}, true
		}
		if !strong {
			continue
		}
		switch {
		case n > score:
			best, score, tie, why = s.Name, n, false, strings.Join(reasons, ", ")
		case n == score:
			tie = true
		}
	}
	if best == "" || tie {
		return "", ""
	}
	return best, why
}

// ---- detection ---------------------------------------------------------------

var headerNumber = regexp.MustCompile(`\d+`)

// pairRole is what a pair header's words say it holds, its number taken
// out: "description", "amount", "rate", "return", or "".
func pairRole(key string) string {
	whole := normHeader(key)
	// STRATEGY holds RATE: the words after it say the role.
	k := strings.Replace(strings.Replace(whole, "STRATEGY", "", 1), "STRAT", "", 1)
	has := func(ws ...string) bool {
		return slices.ContainsFunc(ws, func(w string) bool { return strings.Contains(k, w) })
	}
	switch {
	case k == "":
		return "description"
	case has("RATE"):
		return "rate"
	case has("RETURN", "RET", "TODATE", "ITD", "GAIN"):
		return "return"
	case has("DESC", "NAME", "CODE", "TYPE") || strings.HasSuffix(k, "CD"):
		return "description"
	case has("AMT", "AMOUNT", "VAL", "BAL", "AV"):
		return "amount"
	case slices.Contains([]string{"FUND", "INDEX", "ACCT", "ACCOUNT"}, k):
		return "description"
	}
	return ""
}

// detectPairs are a file's pairs: headers that differ only by a number
// (one run of digits), a group of description headers and one of amount
// headers holding the same numbers, at least two; numbered by that number.
// A current rate or return to date group is added when it has every pair's
// number. Nil when there are none.
func detectPairs(headers []string) []strategyPair {
	type group struct {
		role string
		by   map[int]string
	}
	groups := map[string]*group{}
	var order []string
	for _, h := range headers {
		runs := headerNumber.FindAllStringIndex(h, -1)
		if len(runs) != 1 {
			continue
		}
		n, err := strconv.Atoi(h[runs[0][0]:runs[0][1]])
		if err != nil {
			continue
		}
		key := strings.ToUpper(h[:runs[0][0]] + "#" + h[runs[0][1]:])
		g := groups[key]
		if g == nil {
			g = &group{role: pairRole(strings.Replace(key, "#", "", 1)), by: map[int]string{}}
			groups[key] = g
			order = append(order, key)
		}
		if _, dup := g.by[n]; !dup {
			g.by[n] = h
		}
	}
	first := func(role string) *group {
		for _, k := range order {
			if g := groups[k]; g.role == role && len(g.by) >= 2 {
				return g
			}
		}
		return nil
	}
	desc, amt := first("description"), first("amount")
	if desc == nil || amt == nil {
		return nil
	}
	var nums []int
	for n := range desc.by {
		if _, ok := amt.by[n]; ok {
			nums = append(nums, n)
		}
	}
	if len(nums) < 2 || len(nums) > maxStrategyPairs {
		return nil
	}
	sort.Ints(nums)
	covers := func(g *group) bool {
		return g != nil && !slices.ContainsFunc(nums, func(n int) bool { _, ok := g.by[n]; return !ok })
	}
	rate, ret := first("rate"), first("return")
	out := make([]strategyPair, len(nums))
	for i, n := range nums {
		out[i] = strategyPair{Description: desc.by[n], Amount: amt.by[n]}
		if covers(rate) {
			out[i].Rate = rate.by[n]
		}
		if covers(ret) {
			out[i].Return = ret.by[n]
		}
	}
	return out
}

// detectStrategies is what a file's headers say: pairs (detectPairs), and
// one amount column per strategy (strategyColumns: a header ending in
// "value" after a strategy's name) among the headers no pair takes. Both
// found is "both": the user chooses (SPEC_I3a: never guess between them).
func detectStrategies(headers, strategies []string) *strategyDetection {
	d := &strategyDetection{Pairs: detectPairs(headers)}
	inPair := map[string]bool{}
	for _, p := range d.Pairs {
		for _, h := range []string{p.Description, p.Amount, p.Rate, p.Return} {
			inPair[h] = true
		}
	}
	cols := make([]sniffColumn, 0, len(headers))
	for i, h := range headers {
		cols = append(cols, sniffColumn{Index: i, Name: h})
	}
	taken := map[int]bool{}
	for i, h := range headers {
		taken[i] = inPair[h]
	}
	names, amounts := strategyColumns(projection.InforceCatalogue(), cols, taken, strategies)
	for i := range names {
		d.Columns = append(d.Columns, strategyColumn{Strategy: names[i], Amount: amounts[i]})
	}
	np := len(d.Pairs)
	pairsText := ""
	if np > 0 {
		pairsText = fmt.Sprintf("%d pairs found from the headers %s … %s and %s … %s", np,
			d.Pairs[0].Description, d.Pairs[np-1].Description, d.Pairs[0].Amount, d.Pairs[np-1].Amount)
		if d.Pairs[0].Rate != "" {
			pairsText += fmt.Sprintf(", current rates from %s … %s", d.Pairs[0].Rate, d.Pairs[np-1].Rate)
		}
		if d.Pairs[0].Return != "" {
			pairsText += fmt.Sprintf(", returns to date from %s … %s", d.Pairs[0].Return, d.Pairs[np-1].Return)
		}
	}
	colsText := ""
	if len(d.Columns) > 0 {
		var each []string
		for _, c := range d.Columns {
			each = append(each, c.Amount+" ("+c.Strategy+")")
		}
		colsText = fmt.Sprintf("%d %s found from the headers: %s", len(d.Columns), plural(len(d.Columns), "amount column per strategy", "amount columns per strategy"), strings.Join(each, ", "))
	}
	switch {
	case np > 0 && len(d.Columns) > 0:
		d.Form, d.Text = "both", pairsText+"; and "+colsText+". Choose how the file holds them."
	case np > 0:
		d.Form, d.Text = "pairs", pairsText+"."
	case len(d.Columns) > 0:
		d.Form, d.Text = "columns", upperFirst(colsText)+"."
	default:
		d.Text = "No strategy columns found from the headers: choose how the file holds them."
	}
	return d
}

// pairSpecs are the strategy lists' specs for pairs (the columns of each
// list every pair gives), with the strategies field's code table and
// leave_out (listSpecs).
func pairSpecs(pairs []strategyPair, values map[string]string, leaveOut []string) map[string]*specState {
	return listSpecs(strategiesGroup, pairs, values, leaveOut, nil)
}
