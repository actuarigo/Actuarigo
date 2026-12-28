package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/goccy/go-yaml"
)

// The walk of ACT-458: every number inside a block or a list's item (the
// loader's own list, assumptions.BlockNumbers), given in every form the
// loader takes there, is kept when another number of its block is edited on
// the page and saved. The whole file is compared: every byte but the edited
// number's own; or, where a sensitivity's save links what it does not
// change to the product and so writes it anew (ACT-461), every value it has
// over the product but the edited one, and no key of its own the file did
// not hold (block_sibling_compare_test.go). On a product and on a
// sensitivity that sets the block itself, for every policy and by the
// block's rules, in a list's first item and its second. The files are
// testdata's own products, the first that holds the block and loads with
// the number so given.

// siblingForms are the forms of a number; numberTables the tables they name.
var siblingForms = []struct{ name, text string }{
	{"a column", "{from_inforce: my_col}"},
	{"a column with a default", "{from_inforce: my_col, default: %[1]s}"},
	{"a column with an operator", "{from_inforce: my_col, default: %[1]s, apply: [{times: 1.1}]}"},
	{"a table", "{from_table: walk_one.csv}"},
	{"a table, columns named", "{from_table: walk_named.csv, columns: {gender: sex}}"},
	{"a table between its rows", "{from_table: walk_ages.csv, between: interpolate}"},
	{"a table with every key", "{from_table: walk_named_ages.csv, columns: {gender: sex}, between: interpolate, apply: [{times: 1.1}]}"},
	{"a table held past its last row", "{from_table: walk_ages.csv, past_last_row: hold}"},
	{"a table by policy year", "{from_table: walk_years.csv}"},
	{"a table by policy year, columns named", "{from_table: walk_named_years.csv, columns: {gender: sex}}"},
	{"a table held past its last column", "{from_table: walk_ages.csv, past_last_column: hold}"},
	{"a column's codes", "{from_inforce: my_col, codes: {A: %[1]s, B: %[1]s}}"},
	// Written otherwise than a save writes them: kept as the file has them
	// (yamlx.KeepSource, ACT-460).
	{"a table, its keys in another order", "{columns: {gender: sex}, from_table: walk_named.csv}"},
	{"a table by policy year, its keys in another order", "{columns: {gender: sex}, from_table: walk_named_years.csv}"},
	{"a table, its name in quotes", `{from_table: "walk_one.csv"}`},
	{"a table by policy year, its name in quotes", `{from_table: "walk_years.csv"}`},
	{"a column, its default with a zero more", "{from_inforce: my_col, default: %[2]s}"},
	{"rules naming a table", "[{sex: female, from_table: walk_one.csv}, {value: %[1]s}]"},
	{"rules naming a column", "[{sex: female, from_inforce: my_col, default: %[1]s}, {value: %[1]s}]"},
}

var numberTables = map[string]string{
	"walk_one.csv":         "sex,value\nfemale,1\nmale,2\n",
	"walk_named.csv":       "gender,value\nfemale,1\nmale,2\n",
	"walk_ages.csv":        "issue_age,value\n0,1\n100,2\n",
	"walk_named_ages.csv":  "gender,issue_age,value\nfemale,0,1\nfemale,100,2\nmale,0,1\nmale,100,2\n",
	"walk_years.csv":       "policy_year,rate\n1,0.1\n2,0.2\n",
	"walk_named_years.csv": "gender,policy_year,rate\nfemale,1,0.1\nfemale,2,0.2\nmale,1,0.1\nmale,2,0.3\n",
}

// siblingsAlone are the numbers no typed number stands beside in their
// block, each with why: nothing to edit there.
var siblingsAlone = map[string]string{
	"death_benefit.face_by_policy_year":      "given in place of a growth rate",
	"cash_values.pct_of_face.by_policy_year": "a percent of face's one number",
	"policy_loans.charged_rate.rate":         "a rate that takes no floor",
}

// siblingsUnsaved are the lists by policy year of a block that the page
// refuses to write as a read in any form (siblingsRefused).
var siblingsUnsaved = map[string]string{
	"post_level_term.art_premium_per_1000.rates":            "only a list of numbers is written",
	"post_level_term.guaranteed_art_premium_per_1000.rates": "only a list of numbers is written",
}

// siblingsNotTaken are the numbers the loader takes in no form.
var siblingsNotTaken = map[string]string{
	"policy_loans.charged_rate.floor": "this rate takes no floor",
}

// walkItem reports whether a field holds a list's items, or a design held
// as one.
func walkItem(field string) bool {
	f, _ := fieldByKey(field)
	return f.Kind == kindVItemList
}

// siblingsRefused reports whether the page refuses to write a number of a
// block in this form, saying so and leaving the file as it was: nothing is
// lost, and a form it learns to write leaves this list.
func siblingsRefused(n assumptions.BlockNumber, form string) bool {
	if field, _, _ := strings.Cut(n.Block, "[]"); walkItem(field) {
		return false // an item is written as the page holds it
	}
	if n.Block == "death_benefit" {
		return false // written through emitLeaf
	}
	return n.Vector || strings.HasPrefix(form, "rules")
}

// walkNumber is a block number with the numbers it shares its block with.
type walkNumber struct {
	assumptions.BlockNumber
	field, inner string // the page's field, and the number's path inside its block or item
	siblings     []walkNumber
	at           int // its place in the walk
}

func (n walkNumber) name() string { return n.Block + "." + n.Key }

// insteadOf reports whether a number stands in place of the others of its
// field, never beside them.
func insteadOf(n walkNumber) bool { return n.name() == "death_benefit.face_by_policy_year" }

func walkNumbers() []walkNumber {
	groups := map[string][]walkNumber{}
	var out []walkNumber
	for _, b := range assumptions.BlockNumbers() {
		field, inner, _ := strings.Cut(b.Block, "[]")
		inner = strings.TrimPrefix(strings.TrimPrefix(inner, ".")+"."+b.Key, ".")
		n := walkNumber{BlockNumber: b, field: field, inner: inner}
		groups[field] = append(groups[field], n)
		out = append(out, n)
	}
	for i := range out {
		out[i].at = i / 2
		for _, s := range groups[out[i].field] {
			if s.inner != out[i].inner && !insteadOf(s) && !insteadOf(out[i]) {
				out[i].siblings = append(out[i].siblings, s)
			}
		}
		// The numbers nearest it first: those of its own part.
		part := out[i].inner[:strings.LastIndex(out[i].inner, ".")+1]
		slices.SortStableFunc(out[i].siblings, func(a, b walkNumber) int {
			near := func(n walkNumber) int {
				switch {
				case n.Vector:
					return 2
				case strings.HasPrefix(n.inner, part):
					return 0
				}
				return 1
			}
			return near(a) - near(b)
		})
	}
	return out
}

// copied is a copy of a decoded value, its long lists of numbers cut to
// their first years, so a file is quick to load.
func copied(v any) any {
	switch x := v.(type) {
	case map[string]any:
		m := map[string]any{}
		for k, e := range x {
			m[k] = copied(e)
		}
		return m
	case []any:
		if len(x) > 3 {
			if _, err := num(x[0]); err == nil {
				x = x[:3]
			}
		}
		l := make([]any, len(x))
		for i, e := range x {
			l[i] = copied(e)
		}
		return l
	}
	return v
}

// setInner sets the number at a path of a block, making the maps it is in;
// a rate source's rate goes without a tenor, its scalar and spread with one.
func setInner(block map[string]any, field, path string, v any, rates map[string]bool) {
	parts := strings.Split(path, ".")
	cur := block
	for _, p := range parts[:len(parts)-1] {
		next, ok := cur[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			cur[p] = next
		}
		cur = next
	}
	leaf := parts[len(parts)-1]
	// One of a number and its list by policy year.
	if one, ok := strings.CutSuffix(leaf, "_by_policy_year"); ok {
		delete(cur, one)
	} else {
		delete(cur, leaf+"_by_policy_year")
	}
	if rates[field+" "+strings.TrimSuffix(path, leaf)] {
		delete(cur, "earned_rate")
		switch leaf {
		case "rate":
			delete(cur, "tenor")
			delete(cur, "scalar")
			delete(cur, "spread")
		case "scalar", "spread":
			delete(cur, "rate")
			cur["tenor"] = "5y"
		}
	}
	cur[leaf] = v
}

func innerAt(block any, path string) any {
	v, _ := lookup(map[string]any{"b": block}, "b."+path)
	return v
}

// blocksIn are the blocks (or the items) of a field in a decoded file.
func blocksIn(doc map[string]any, field string) []map[string]any {
	v, _ := lookup(doc, field)
	var out []map[string]any
	switch x := v.(type) {
	case map[string]any:
		if x["from_table"] == nil && x["from_inforce"] == nil {
			out = append(out, x)
		}
	case []any:
		for _, e := range x {
			m, _ := e.(map[string]any)
			if value, ok := m["value"].(map[string]any); ok {
				m = value
			}
			if m != nil {
				out = append(out, m)
			}
		}
	}
	return out
}

// siblingBlocks are blocks for the fields testdata's products hold in no
// shape that takes every number of theirs: the file, and the blocks tried
// after the file's own.
var siblingBlocks = map[string]struct {
	file   string
	blocks []string
}{
	"lapse.dynamic":                                          {"liability_assumptions_fia.yaml", []string{"{market_rate: {tenor: 5y}, sensitivity: 10, floor: 0.5, cap: 3}"}},
	"mortality.improvement":                                  {"liability_assumptions_wl.yaml", []string{"{rate: 0.01, type: generational, base_year: 2020}"}},
	"expenses.items":                                         {"liability_assumptions_wl.yaml", []string{"{name: a, charged_on: premium, rate_by_policy_year: [0.01], from_policy_year: 1, to_policy_year: 9}"}},
	"commissions.items":                                      {"liability_assumptions_wl.yaml", []string{"{name: a, charged_on: premium, rate_by_policy_year: [0.01], from_policy_year: 1, to_policy_year: 9}"}},
	"premium.modal_factors":                                  {"liability_assumptions_term_rates.yaml", []string{"{annual: 1, semiannual: 0.51, quarterly: 0.26, monthly: 0.0875}"}},
	"death_benefit":                                          {"liability_assumptions_wl.yaml", []string{"{face_growth: {basis: simple, to_policy_year: 10, max_multiple: 2}}", "{face_by_policy_year: [1, 0.9]}"}},
	"account_value.contract.glwb":                            {"fda_glwb.yaml", walkGLWBs},
	"dividends.accumulation_rate":                            {"liability_assumptions_wl_par.yaml", walkRates},
	"policy_loans.charged_rate":                              {"wl_loans_variable.yaml", walkRates},
	"fixed_indexed_annuity.contract.glwb":                    {"fia_glwb.yaml", walkGLWBs},
	"account_value.contract.market_value_adjustment":         {"liability_assumptions_fda.yaml", walkMVAs},
	"fixed_indexed_annuity.contract.market_value_adjustment": {"liability_assumptions_fia.yaml", walkMVAs},
	"interest_sensitive_whole_life.accumulation_rate":        {"iswl_credited_to_fund.yaml", []string{"{guarantee_months: 12, stub: {rate: 0.04}, renewal: {tenor: 5y, scalar: 1, spread: 0.01}, floor: 0.01, ceiling: 0.2}"}},
	"interest_sensitive_whole_life.market_value_adjustment":  {"iswl_mva.yaml", walkMVAs},
	"dividends.interest_adjustment.dividend_rate":            {"liability_assumptions_wl_par.yaml", walkRates},
	"post_level_term.guaranteed_art_premium_per_1000":        {"liability_assumptions_term_plt.yaml", []string{"{start_age: 30, rates: [1, 2]}"}},
	"riders": {"liability_assumptions_term.yaml", []string{
		"{name: ADB, kind: accidental_death, claim_rate: {table: riders/adb_q.csv, scalar: 1}, premium_per_1000: {table: riders/adb_prem_per_1000.csv, scalar: 1}, to_age: 70, premium_years: 20, expense_pct_of_premium: 0.01, commission_pct_of_premium: 0.01}",
		"{name: CI, kind: accelerated_ci, incidence: {table: riders/ci_incidence.csv, scalar: 1}, premium_per_1000: {table: riders/ci_prem_per_1000.csv, scalar: 1}, to_age: 75}",
		"{name: SP, kind: term, life: secondary, mortality: {table: riders/adb_q.csv, scalar: 1}, premium_per_1000: {table: riders/term_prem_per_1000.csv, scalar: 1}, term_years: 20}",
		"{name: WP, kind: claim_cost, claim_cost_per_1000: {table: riders/wp_cost_per_1000.csv, scalar: 1}, benefit_basis: annual_premium, premium_pct_of_base_premium: 0.06, to_age: 65}"}},
	"post_level_term.art_premium_per_1000":        {"liability_assumptions_term_plt.yaml", []string{"{start_age: 30, rates: [1, 2]}"}},
	"post_level_term.art_modal_factors":           {"liability_assumptions_term_plt.yaml", []string{"{annual: 1, semiannual: 0.51, quarterly: 0.26, monthly: 0.0875}"}},
	"universal_life.secondary_guarantees":         {"liability_assumptions_ulsg.yaml", walkGuarantees},
	"fixed_indexed_annuity.strategies":            {"liability_assumptions_fia.yaml", walkStrategies},
	"indexed_universal_life.strategies":           {"liability_assumptions_iul.yaml", walkStrategies},
	"indexed_universal_life.secondary_guarantees": {"liability_assumptions_iul.yaml", walkGuarantees},
}

var (
	walkRates = []string{"{tenor: 5y, scalar: 1, spread: 0.01, floor: 0.01}", "{rate: 0.04, floor: 0.01}"}
	walkMVAs  = []string{"{period_months: 12, market_rate: {tenor: 5y, scalar: 1, spread: 0.01}, floor: -0.1, cap: 0.1}"}
	walkGLWBs = []string{"{roll_up: {rate: 0.05, type: compound, years: 5}, ratchet: annual, withdrawal_pct_by_age: [{age: 50, value: 0.035}], utilization_by_policy_year: [0.05], efficiency: 0.9, excess_treatment: dollar_for_dollar, fee_pct: 0.01}",
		"{roll_up: {type: credited_interest_multiple, multiplier: 1.5, years: 5}, ratchet: annual, withdrawal_pct_by_age: [{age: 50, value: 0.035}], utilization_by_policy_year: [0.05], efficiency: 0.9, excess_treatment: dollar_for_dollar, fee_pct: 0.01}"}
	walkGuarantees = []string{
		"{name: nlg, kind: shadow_account, to_age: 90, coi: {table: ulsg_coi.csv, scalar: 1}, credited_rate_by_policy_year: {tenor: 5y, scalar: 1, spread: 0.01}, interest_bonus: 0.005, interest_bonus_from_year: 11, policy_fee_monthly: 5}",
		"{name: nlg, kind: shadow_account, to_policy_year: 20, coi_by_attained_age: {start_age: 30, rates: [0.001, 0.002]}, credited_rate_by_policy_year: {rate: 0.04}, policy_fee_monthly: 5}",
		"{name: nlg, kind: shadow_account, to_age: 90, coi: {table: ulsg_coi.csv}, credited_rate_by_policy_year: {rate: 0.04}, premium_load_up_to_target_by_policy_year: [0.05], premium_load_excess_by_policy_year: [0.02], policy_fee_monthly: 5}",
		"{name: nlg, kind: cumulative_premium, to_age: 85, minimum_premium_annual: 400, interest_rate: 0.04, premiums_paid: 100, minimum_due: 90}",
		"{name: nlg, kind: specified_premium, to_age: 85, specified_premium_annual: 400, premiums_paid: 100, minimum_due: 90}"}
	walkStrategies = []string{
		"{name: S, method: cap, term_months: 12, index: {scenario: SP500}, cap_by_policy_year: [0.09], spread: 0.01, participation: 1, floor: 0.001, option_budget_pct_by_policy_year: [0.04]}",
		"{name: S, method: cap, term_months: 12, index: {fixed_growth: 0.05}, cap_by_policy_year: [0.09], floor: 0.001}",
		"{name: S, method: cap, term_months: 12, index: {specified_by_policy_year: [0.07]}, cap_by_policy_year: [0.09], floor: 0.001}",
		"{name: S, method: specified, term_months: 12, credit_by_policy_year: [0.05], option_budget_pct_by_policy_year: [0.04]}",
		"{name: S, method: monthly_sum, term_months: 12, index: {scenario: SP500}, monthly_cap_by_policy_year: [0.02], floor: 0.001}",
		"{name: S, method: cap, term_months: 12, index: {scenario: SP500}, cap_by_policy_year: [0.09], floor: 0.001, renewal: {solve: cap, guaranteed: 0.01, limit: 0.25, budget: {earned_rate: {tenor: 5y}, target_spread: 0.01}, pricing: {risk_free: {tenor: 3m}, volatility: 0.2, dividend_yield: 0.015}}}"}
)

// siblingsNotOnPage are the blocks no page draws: a save never writes them.
var siblingsNotOnPage = map[string]string{
	"indexed_universal_life.crediting": "an IUL credits each account by its strategy",
}

type walkHost struct {
	path string
	doc  map[string]any
}

// product is the host's product, by the block only its files have.
func (h walkHost) product() string {
	for _, p := range [][2]string{{"account_value", "fda"}, {"universal_life", "ul"}, {"fixed_indexed_annuity", "fia"}, {"indexed_universal_life", "iul"},
		{"interest_sensitive_whole_life", "iswl"}, {"post_level_term", "term"}} {
		if h.doc[p[0]] != nil {
			return p[1]
		}
	}
	return "whole_life"
}

// siblingWalk is one goroutine's tree of files and server.
type siblingWalk struct {
	t     *testing.T
	td    string
	rates map[string]bool // the parts that are rate sources, by field and path
	hosts []walkHost
	last  error              // the loader's last refusal
	runs  map[string]*Server // by host and the sensitivity over it
}

// server is the server a host's files are opened on: a model with scenarios
// that, for a sensitivity at sens, names it.
func (w *siblingWalk) server(h walkHost, sens string) *Server {
	key := h.path + sens
	if w.runs[key] == nil {
		w.runs[key] = w.newServer(h, sens)
	}
	return w.runs[key]
}

const walkMark = "WALKED_NUMBER"

// The notes each file holds: at its top, and on the walked number's line.
const walkNote, walkFiled = "# the walk's note\n", "   # as filed"

// fileText is a document's text, its marked numbers written as form.
func (w *siblingWalk) fileText(doc map[string]any, form string) string {
	b, err := yaml.MarshalWithOptions(doc, yaml.IndentSequence(true))
	if err != nil {
		w.t.Fatal(err)
	}
	return walkNote + strings.ReplaceAll(string(b), walkMark, form+walkFiled)
}

// field is the field's value: the block for every policy or by two rules,
// or the items.
func shapedBlock(block map[string]any, shape string) any {
	other := func() map[string]any {
		o := copied(block).(map[string]any)
		if o["name"] != nil {
			o["name"] = "walk_other"
		}
		return o
	}
	switch shape {
	case "by two rules":
		return []any{map[string]any{"sex": "male", "value": copied(block)}, map[string]any{"value": copied(block)}}
	case "the first item":
		return []any{copied(block), other()}
	case "the second item":
		return []any{other(), copied(block)}
	}
	return copied(block)
}

// edits reports the block of the page's value the shape edits.
func pageBlock(v any, shape string) map[string]any {
	item := func(l any, i int) map[string]any {
		list, _ := l.([]any)
		if i >= len(list) {
			return nil
		}
		m, _ := list[i].(map[string]any)
		return m
	}
	of := func(r map[string]any) map[string]any { m, _ := r["value"].(map[string]any); return m }
	n := 0
	if shape == "the second item" {
		n = 1
	}
	m := item(v, n)
	if m != nil && m["when"] != nil {
		if strings.HasSuffix(shape, "item") {
			return item(item(v, 0)["value"], n)
		}
		return of(m)
	}
	if one, ok := v.(map[string]any); ok {
		return one
	}
	return m
}

// setPageNumber types x in the number at path of a page's block, whose
// parts the page may hold as one dotted key (coi.additive) or as rules.
func setPageNumber(block map[string]any, path string, x any) bool {
	oneRule := func(v any) map[string]any {
		if l, _ := v.([]any); len(l) == 1 {
			r, _ := l[0].(map[string]any)
			return r
		}
		return nil
	}
	if v, ok := block[path]; ok {
		if r := oneRule(v); r != nil && r["value"] != nil {
			r["value"] = x
			return true
		}
		_, number := v.(float64)
		if _, list := v.([]any); number || list {
			block[path] = x
		}
		return sameValue(block[path], x)
	}
	for i := strings.LastIndex(path, "."); i > 0; i = strings.LastIndex(path[:i], ".") {
		part := block[path[:i]]
		if r := oneRule(part); r != nil {
			part = r["value"]
		}
		if m, ok := part.(map[string]any); ok && setPageNumber(m, path[i+1:], x) {
			return true
		}
	}
	return false
}

// typedNumbers are tried in turn where a number must be one its key takes.
var typedNumbers = []float64{0.05, 1, 12, 2, 60, 2030, 0.5, 10, 100}

type walkCase struct {
	n       walkNumber
	host    walkHost
	block   map[string]any // with the number marked
	sibling walkNumber
	now     any    // what the sibling is edited to
	def     string // a number the walked key takes
}

// loads reports whether a file at path loads as the page's save checks it.
func (w *siblingWalk) loads(s *Server, path, text string) bool {
	writeTestFile(w.t, path, text)
	err := s.saveCheck(docReq{Kind: docLiability, Path: path})
	if err != nil {
		w.last = err
	}
	return err == nil
}

// typedAs is x as a number of the block is typed: a list by policy year's
// one year.
func typedAs(n walkNumber, x float64) any {
	if n.Vector {
		return []any{x}
	}
	return x
}

// walkRead is a read the number takes: a list by policy year's is a table.
func walkRead(n walkNumber, def string) string {
	if n.Vector {
		return "{from_table: walk_years.csv}"
	}
	return "{from_inforce: my_col, default: " + def + "}"
}

// find is the first file, block and sibling the number can be walked in.
func (w *siblingWalk) find(n walkNumber, path string) (walkCase, bool) {
	for _, h := range w.hosts {
		blocks := blocksIn(h.doc, n.field)
		own := siblingBlocks[n.field]
		if own.file == "" && h.doc["extends"] != nil {
			continue // a number of its base's could stand beside this one
		}
		if own.file != "" {
			if filepath.Base(h.path) != own.file {
				continue
			}
			for _, text := range own.blocks {
				var b map[string]any
				if err := yamlx.Unmarshal([]byte(text), &b); err != nil {
					w.t.Fatal(err)
				}
				blocks = append(blocks, b)
			}
		}
		for _, b := range blocks {
			doc := copied(h.doc).(map[string]any)
			s := w.server(h, "")
			loads := func(block map[string]any, form string) bool {
				setRaw(doc, n.field, shapedAs(h.doc, n.field, block))
				return w.loads(s, path, w.fileText(doc, form))
			}
			marked := copied(b).(map[string]any)
			setInner(marked, n.field, n.inner, walkMark, w.rates)
			def := ""
			for _, x := range typedNumbers {
				form := walkRead(n, fmtNum(x))
				if (!n.Integer || x == float64(int(x))) && loads(marked, form) {
					def = fmtNum(x)
					break
				}
			}
			if def == "" {
				continue
			}
			read := walkRead(n, def)
			for _, sib := range n.siblings {
				var takes []float64
				for _, x := range append([]float64{0.04, 0.03}, typedNumbers...) {
					if sib.Integer && x != float64(int(x)) {
						continue
					}
					try := copied(marked).(map[string]any)
					setInner(try, n.field, sib.inner, typedAs(sib, x), w.rates)
					if innerAt(try, n.inner) != walkMark || !loads(try, read) {
						continue
					}
					if takes = append(takes, x); len(takes) == 2 {
						break
					}
				}
				if len(takes) == 2 {
					setInner(marked, n.field, sib.inner, typedAs(sib, takes[0]), w.rates)
					return walkCase{n: n, host: h, block: marked, sibling: sib, now: typedAs(sib, takes[1]), def: def}, true
				}
			}
		}
	}
	return walkCase{}, false
}

// shapedAs is a block in the form the file holds its field in: an item in a
// list, or itself.
func shapedAs(doc map[string]any, field string, block map[string]any) any {
	v, _ := lookup(doc, field)
	if walkItem(field) && !strings.HasSuffix(field, "glwb") {
		return []any{copied(block)}
	}
	if l, ok := v.([]any); ok {
		if m, _ := l[0].(map[string]any); m["value"] == nil {
			return []any{copied(block)}
		}
	}
	return copied(block)
}

func TestSiblingEditKeepsEveryRead(t *testing.T) {
	numbers := walkNumbers()
	rates := map[string]bool{}
	for _, n := range numbers {
		if p, ok := strings.CutSuffix(n.inner, "scalar"); ok && slices.ContainsFunc(numbers, func(x walkNumber) bool { return x.field == n.field && x.inner == p+"rate" }) {
			rates[n.field+" "+p] = true
		}
	}
	var mu sync.Mutex
	saved, refused, forms, kept := map[string]int{}, map[string]int{}, map[string]int{}, map[string]bool{}
	const workers = 4
	t.Run("walk", func(t *testing.T) {
		for k := range workers {
			t.Run(fmt.Sprint(k), func(t *testing.T) {
				t.Parallel()
				w := &siblingWalk{t: t, td: copyTree(t), rates: rates, runs: map[string]*Server{}}
				for name, text := range numberTables {
					writeTestFile(t, filepath.Join(w.td, name), text)
				}
				paths, _ := filepath.Glob(filepath.Join(w.td, "*.yaml"))
				named := map[string]bool{}
				for _, b := range siblingBlocks {
					named[b.file] = true
				}
				kindOf := func(p string) docKind { k, _ := upgrade.KindOfFile(p); return docKindOf(k) }
				for _, p := range paths {
					raw, _ := os.ReadFile(p)
					var doc map[string]any
					if kindOf(p) != docLiability || yamlx.HasExtends(raw) && !named[filepath.Base(p)] || yamlx.Unmarshal(raw, &doc) != nil {
						continue
					}
					for _, k := range []string{"fixed_indexed_annuity", "indexed_universal_life"} {
						if m, ok := doc[k].(map[string]any); ok {
							delete(m, "default_premium_allocation") // names strategies the walk leaves out
						}
					}
					for _, k := range []string{"expenses.items", "commissions.items"} { // none of the walk's: a shorter file
						if v, _ := lookup(doc, k); v != nil {
							setRaw(doc, k, []any{})
						}
					}
					w.hosts = append(w.hosts, walkHost{path: p, doc: doc})
				}
				for i, n := range numbers {
					if i%workers != k {
						continue
					}
					if _, drawn := fieldByKey(n.field); drawn == (siblingsNotOnPage[n.field] != "") {
						t.Errorf("%s: on a page: %v, listed as on none: %q", n.name(), drawn, siblingsNotOnPage[n.field])
					}
					if siblingsNotOnPage[n.field] != "" {
						continue
					}
					if why := siblingsNotTaken[n.name()]; why != "" {
						if _, ok := w.find(n, filepath.Join(w.td, "act458_find.yaml")); ok || w.last == nil || !strings.Contains(w.last.Error(), why) {
							t.Errorf("%s: listed as not taken (%s): %v", n.name(), why, w.last)
						}
						continue
					}
					c, ok := w.find(n, filepath.Join(w.td, "act458_find.yaml"))
					if why := siblingsAlone[n.name()]; ok == (why != "") {
						t.Errorf("%s: a sibling to edit found: %v, listed as alone: %q (%v)", n.name(), ok, why, w.last)
					}
					if !ok {
						continue
					}
					w.walk(c, func(how, form string, wrote bool) {
						mu.Lock()
						defer mu.Unlock()
						if wrote {
							saved[how]++
							forms[form]++
							kept[n.name()] = true
						} else {
							refused[how]++
						}
					})
				}
			})
		}
	})
	for _, n := range numbers {
		listed := siblingsAlone[n.name()] + siblingsUnsaved[n.name()] + siblingsNotTaken[n.name()] + siblingsNotOnPage[n.field]
		if kept[n.name()] == (listed != "") {
			t.Errorf("%s: kept by a save: %v, listed as not: %q", n.name(), kept[n.name()], listed)
		}
	}
	for _, form := range siblingForms {
		if forms[form.name] == 0 {
			t.Errorf("%s: no number saved in this form: the walk shows nothing of it", form.name)
		}
	}
	total := 0
	for _, c := range saved {
		total += c
	}
	t.Logf("%d numbers of %d kept over %d saves: %v; refused and left as they were: %v", len(kept), len(numbers), total, saved, refused)
	if len(numbers) < 242 || len(kept) < minWalkedNumbers || total < minWalkedSaves {
		t.Errorf("the walk shrank: %d numbers, %d kept, %d saves; at least 242, %d, %d", len(numbers), len(kept), total, minWalkedNumbers, minWalkedSaves)
	}
}

const minWalkedNumbers, minWalkedSaves = 224, 4300

// saysOver is what the file at path says over its product, or alone.
func (w *siblingWalk) saysOver(path string) map[string]any {
	var doc map[string]any
	node, _, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
	if err == nil {
		err = node.Decode(&doc)
	}
	if err != nil {
		w.t.Fatalf("%s: %v", path, err)
	}
	return doc
}

// walk saves the case's sibling edit in every form, shape and kind of file.
func (w *siblingWalk) walk(c walkCase, count func(how, form string, wrote bool)) {
	t, n := w.t, c.n
	shapes := []string{"for every policy", "by two rules"}
	if l, ok := shapedAs(c.host.doc, n.field, c.block).([]any); ok && l != nil {
		shapes = []string{"the first item", "the second item"}
	}
	accepted := 0
	for i, form := range siblingForms {
		if n.Vector != strings.Contains(form.name, "policy year") && strings.HasPrefix(form.name, "a table") {
			continue // a list by policy year reads its table by policy year, a number not
		}
		text := form.text
		if strings.Contains(text, "%") {
			def, more := c.def, c.def+"0"
			if !strings.Contains(def, ".") {
				more = def + ".0"
			}
			if n.Vector { // a list by policy year's one year
				def, more = "["+def+"]", "["+more+"]"
			}
			text = strings.NewReplacer("%[1]s", def, "%[2]s", more).Replace(text)
		}
		// Each form on both kinds of file, the shapes taken in turn.
		for j, on := range []string{"product", "sensitivity"} {
			shape := shapes[(i/2+j+n.at)%len(shapes)]
			path := filepath.Join(w.td, "act458_"+on+".yaml")
			doc := copied(c.host.doc).(map[string]any)
			s := w.server(c.host, "")
			if on == "sensitivity" { // over the product with the number typed
				base := "act458_base_" + filepath.Base(c.host.path)
				path = filepath.Join(w.td, "act458_over_"+filepath.Base(c.host.path))
				setRaw(doc, n.field, shapedBlock(c.block, shape))
				typed := c.def
				if n.Vector {
					typed = "[" + c.def + "]"
				}
				writeTestFile(t, filepath.Join(w.td, base), w.fileText(doc, typed))
				doc = map[string]any{"extends": base, "format_version": 2, "basis_name": "walk"}
				s = w.server(c.host, path)
			}
			setRaw(doc, n.field, shapedBlock(c.block, shape))
			before := w.fileText(doc, text)
			writeTestFile(t, path, before)
			d := apiGetDoc(t, s, docLiability, path, "")
			if len(d.Errors) > 0 {
				continue // a form the loader does not take here
			}
			if on == "sensitivity" && !s.sensitivityOverride(path) {
				t.Fatalf("%s: not opened as a sensitivity", path)
			}
			accepted++
			what := fmt.Sprintf("%s, %s, %s, on a %s (%s)", n.name(), form.name, shape, on, filepath.Base(c.host.path))
			if !setPageNumber(pageBlock(d.Values[n.field], shape), c.sibling.inner, c.now) {
				t.Errorf("%s: no %s to edit on the page: %v", what, c.sibling.inner, d.Values[n.field])
				continue
			}
			merged := w.saysOver(path)
			out := apiSaveDoc(t, s, reqFrom(d, ""))
			after := string(readFile(t, path))
			if out["saved"] != true {
				if after != before || !siblingsRefused(n.BlockNumber, form.name) {
					t.Errorf("%s: %s edited: not saved: %v", what, c.sibling.inner, out["errors"])
				}
				count(on, form.name, false)
				continue
			}
			if siblingsRefused(n.BlockNumber, form.name) {
				t.Errorf("%s: %s edited: saved, but listed as refused (siblingsRefused)", what, c.sibling.inner)
			}
			var got map[string]any
			if err := yamlx.Unmarshal([]byte(after), &got); err != nil {
				t.Fatal(err)
			}
			// A sensitivity's whole list is saved by its items' names (ACT-461:
			// change_by_name), those it does not change left to the product, and
			// a rule that says what the product does is a link to it.
			list, _ := lookup(got, n.field)
			byName, _ := list.(map[string]any)
			// (An income rider with no name: its changed keys alone.)
			moved := on == "sensitivity" && byName != nil && walkItem(n.field) || byName[yamlx.ChangeByName] != nil || byName[yamlx.ReplaceByName] != nil || strings.Contains(after, yamlx.FromBaseKey+": true")
			i := 0
			if shape == "the second item" {
				i = 1
			}
			was := innerAt(c.block, c.sibling.inner)
			if moved {
				at := blocksIn(merged, n.field)
				if i >= len(at) || !putInner(at[i], c.sibling.inner, c.now) {
					t.Fatalf("%s: no %s in the file as it was", what, c.sibling.inner)
				}
				if diff := valueDiff("", jsonRound(merged), jsonRound(w.saysOver(path))); diff != "" {
					t.Errorf("%s: %s edited: over its product the file says otherwise than before: %s:\n%s", what, c.sibling.inner, diff, after)
				}
				if diff := ownDiff(before, after, n.field); diff != "" {
					t.Errorf("%s: %s edited: %s:\n%s", what, c.sibling.inner, diff, after)
				}
			} else if diff := editDiff(before, after, c.sibling.inner, was, c.now); diff != "" {
				t.Errorf("%s: %s edited: %s:\n%s", what, c.sibling.inner, diff, after)
			}
			if out["ok"] != true {
				t.Errorf("%s: the saved file does not load: %v", what, out["errors"])
			}
			if moved {
				on = "sensitivity, linked to its product"
			}
			count(on, form.name, true)
		}
	}
	if accepted == 0 {
		t.Errorf("%s: no form of it loads in %s", n.name(), c.host.path)
	}
}

func (w *siblingWalk) newServer(h walkHost, sens string) *Server {
	base := filepath.Base(h.path)
	stem := "act458_" + strings.TrimSuffix(base, ".yaml")
	if sens != "" {
		stem += "_sens"
	}
	writeTestFile(w.t, filepath.Join(w.td, stem+"_projection.yaml"), "valuation_date: 2026-01-31\nhorizon_years: 10\ntime_step: monthly\n"+
		"scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml}\nlines_of_business:\n"+
		"  - {name: walked, product: "+h.product()+", inforce: none.csv, inforce_layout: none.yaml, assumptions: act458_base_"+base+"}\n")
	run := "projection: " + stem + "_projection.yaml\n"
	if sens != "" {
		writeTestFile(w.t, filepath.Join(w.td, stem+"_list.yaml"), "format_version: 2\nsensitivities:\n  - {name: walked, lines: {walked: "+sens+"}}\n")
		run += "sensitivities: " + stem + "_list.yaml\n"
	}
	path := filepath.Join(w.td, stem+"_run.yaml")
	writeTestFile(w.t, path, run)
	return &Server{prefs: prefs{RunFile: path}}
}
