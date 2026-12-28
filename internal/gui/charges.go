package gui

// The UL and IUL charges table (SPEC_V4): one block under Company set
// rates, a row per charge with its current value and its guaranteed
// maximum side by side, drawn by web/charges.js. The rows' items are the
// charges' own fields (each placed once, as any field), each with the row
// and the cell it sits in; the table's status per row compares current
// with maximum in the browser, but for the cost of insurance, two tables,
// compared here (POST /api/charges/coi-check) by the projection's own
// comparison (projection.COIAgainstMaximum). The block ends in its
// read-back (describeCharges, under the block's key in describers).

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// The COI and charges page's widgets (UI01_3c; web/charges.js): a
// paired input (current and guaranteed maximum side by side: two source
// fields for a scalar, one inline grid with a column each for a schedule),
// and the guaranteed COI table's row with the over-maximum tag under it.
const (
	widgetPaired = "paired"
	widgetCOIMax = "coi_max"
)

// chargeRow is one charge with a guaranteed maximum: its id, its words in
// the read-back, and the keys (after the block prefix) of its current
// charge and its maximum. ByYear: both are by policy year.
type chargeRow struct {
	ID, Words, Current, Max string
	ByYear                  bool
}

// word is how the read-back writes the row's numbers: a rate (a premium
// load, the charge on the account value) as a percentage through
// shareWord, the one formatter (UI02_3f); a money charge as typed.
func (r chargeRow) word() func(float64) string {
	switch r.ID {
	case rowPremiumLoad, rowUpToTarget, rowExcess, rowPctOfAV:
		return shareWord
	}
	return fmtNum
}

// The row ids that the code reads.
const (
	rowCOI         = "coi"
	rowPremiumLoad = "premium_load"
	rowUpToTarget  = "load_up_to_target"
	rowExcess      = "load_excess"
	rowPctOfAV     = "pct_of_av"
)

// chargeRows are the charges with a maximum, in page order.
var chargeRows = []chargeRow{
	{rowCOI, "the cost of insurance", "coi.table", "coi.guaranteed_table", false},
	{rowPremiumLoad, "the premium load", "charges.premium_load_by_policy_year", "charges.guaranteed.premium_load_by_policy_year", true},
	{rowUpToTarget, "the premium load up to target", "charges.premium_load_up_to_target_by_policy_year", "charges.guaranteed.premium_load_up_to_target_by_policy_year", true},
	{rowExcess, "the premium load above target", "charges.premium_load_excess_by_policy_year", "charges.guaranteed.premium_load_excess_by_policy_year", true},
	{"per_premium", "the charge per premium paid", "charges.per_premium_charge", "charges.guaranteed.per_premium_charge", false},
	{"policy_fee", "the policy fee", "charges.policy_fee_monthly", "charges.guaranteed.policy_fee_monthly", false},
	{"per_1000", "the charge per 1,000 of face", "charges.per_1000_face_monthly_by_policy_year", "charges.guaranteed.per_1000_face_monthly_by_policy_year", true},
	{rowPctOfAV, "the charge on the account value", "charges.pct_of_av_annual", "charges.guaranteed.pct_of_av_annual", false},
}

// chargeOf is a charge by id.
func chargeOf(id string) chargeRow {
	return chargeRows[slices.IndexFunc(chargeRows, func(r chargeRow) bool { return r.ID == id })]
}

// paired draws a field and its guaranteed maximum (max) as one paired
// input (widgetPaired): its rows are the widget's.
func paired(it layoutItem, max string) layoutItem {
	it = it.rows(widgetPaired, max)
	it.Max = max
	return it
}

// pairedItems are a paired input and its maximum's own item (drawn by the
// pair; on its own while searching), under the same condition.
func pairedItems(it layoutItem, max string) []layoutItem {
	return []layoutItem{paired(it, max), field(max).when(it.ShownWhen)}
}

// The COI tables' pages, sub-pages of COI and charges (the full-width
// table page, web/tablepage.js).
const (
	subCOITable           = "coi_table"
	subGuaranteedCOITable = "guaranteed_coi_table"
)

// chargesKeys are the keys a prefix's COI and charges read-back reads.
func chargesKeys(p string) []string {
	var out []string
	for _, r := range chargeRows {
		out = append(out, p+r.Current, p+r.Max)
	}
	return append(out, p+"coi.scalar", p+"coi.additive", p+"coi.rating", p+"coi.flat_extra", p+"coi.rate_basis", p+"coi.guaranteed_rate_basis")
}

// ulChargesSection is UL's and IUL's COI and charges page (UI01_3c,
// mockup ul_coi_charges_page): the cost of insurance (the two tables, each
// a table source field with its table's page, the over-maximum tag, the
// scale, addition, rating and flat extra), the premium load (one schedule,
// or up to and above target under the switch), the monthly charges (each
// current with its guaranteed maximum, the per 1,000 charge's and the
// account value charge's base under them), IUL's charge source, the
// read-back (describeCharges); then the two tables' pages, each with its
// rate basis (moved here from Modeling).
func ulChargesSection(p string) []layoutBlock {
	charge := func(id string) (string, string) { r := chargeOf(id); return p + r.Current, p + r.Max }
	load, loadMax := charge(rowPremiumLoad)
	up, upMax := charge(rowUpToTarget)
	ex, exMax := charge(rowExcess)
	perPrem, perPremMax := charge("per_premium")
	fee, feeMax := charge("policy_fee")
	per1000, per1000Max := charge("per_1000")
	pct, pctMax := charge("pct_of_av")
	var monthly []layoutItem
	monthly = append(monthly, pairedItems(blankStart(fee).label("Policy fee").unitAs("$ / mo"), feeMax)...)
	monthly = append(monthly, pairedItems(blankStart(per1000).label("Charge per 1,000 of face, by policy year"), per1000Max)...)
	monthly = append(monthly, field(p+"charges.per_1000_on").label("Per 1,000 charge taken on").dropdown().indented().quiet())
	monthly = append(monthly, pairedItems(blankStart(pct).label("Charge on account value").unitAs("rate / yr"), pctMax)...)
	monthly = append(monthly, field(p+"pct_of_av_on").label("Taken on the account value").dropdown().indented().quiet())
	if p == iulPrefix {
		monthly = append(monthly, field(p+"charge_source").label("Charges are taken from").quiet())
	}
	// The parts' maximums are not the switch's keys: placed beside it,
	// drawn by the parts' pairs.
	// Each part stands in place of the single load, each part's maximum
	// in place of the single maximum (the loader takes one or the other).
	split := pageSwitch("premium_load_at_target",
		paired(blankStart(up).label("Up to target, by policy year"), upMax).replaces(load),
		paired(blankStart(ex).label("Above target, by policy year"), exMax).replaces(load)).label("Load up to target and above target separately").quiet()
	loads := []layoutItem{split, field(upMax).when(switchOn("premium_load_at_target")).replaces(loadMax), field(exMax).when(switchOn("premium_load_at_target")).replaces(loadMax)}
	loads = append(loads, pairedItems(blankStart(load).label("Premium load, by policy year").when(switchOff("premium_load_at_target")), loadMax)...)
	loads = append(loads, pairedItems(field(perPrem).label("Charge per premium paid").unitAs("$"), perPremMax)...)
	return []layoutBlock{
		{Heading: "Cost of insurance", Items: []layoutItem{
			blankStart(p + "coi.table").label("Current COI rates").tablePage(subCOITable).unitAs("per 1,000"),
			field(p + "coi.guaranteed_table").label("Guaranteed maximum COI rates").tablePage(subGuaranteedCOITable).rows(widgetCOIMax),
			field(p + "coi.scalar").label("COI scalar").unitAs("× table").varied(),
			coiAdditiveItem(p + "coi.additive"),
			field(p + "coi.rating").label("Table rating").unitAs("× table").varied(),
			field(p + "coi.flat_extra").label("Flat extra").unitAs("per 1,000 / yr").varied(),
		}},
		{Heading: "Premium load", Items: loads},
		{Heading: "Monthly charges", Items: monthly},
		{Heading: "Read-back", Items: []layoutItem{blockReadBack(p+"coi.guaranteed_table", chargesKeys(p)...)}},
		{Heading: "Current COI rates", Sub: subCOITable, TableOf: p + "coi.table", Items: []layoutItem{
			field(p + "coi.rate_basis").label("Rates are").quiet()}},
		{Heading: "Guaranteed maximum COI rates", Sub: subGuaranteedCOITable, TableOf: p + "coi.guaranteed_table", Items: []layoutItem{
			field(p + "coi.guaranteed_rate_basis").label("Rates are").quiet()}},
	}
}

// coiAdditiveItem is a COI table's Addition to the rate (UL, IUL, ISWL):
// an annual decimal rate per 1 of net amount at risk, as the loaders read
// it (projection.COITable.Rate takes it × 1,000 onto the table's rate per
// 1,000). Unlike the flat extra, it is not typed per 1,000.
func coiAdditiveItem(key string) layoutItem {
	return field(key).label("Addition to the rate").unitAs("annual decimal rate").help("Annual decimal rate per 1 of net amount at risk: 0.5 per 1,000 per year is entered as 0.0005. Added after the table and scalar; the total rate is never below zero.").varied()
}

// ---- Values as the page holds them ----

// pageOne is a field's single value as the page holds it (a Varying
// field's one rule for every policy, or a plain value): ok false when it
// varies by policy or is read from the in-force file.
func pageOne(v any) (any, bool) {
	l, isList := v.([]any)
	switch {
	case v == nil:
		return nil, true
	case !isList || len(l) > 0 && !pageRules(l):
		return v, true // a plain value (a vector given as it is)
	case len(l) == 0:
		return nil, true
	}
	rules, err := decodeRules(v)
	if err != nil || len(rules) != 1 || len(rules[0].When) != 0 || rules[0].Raw != nil {
		return nil, false
	}
	return rules[0].Value, true
}

// pageRules reports whether a page's list is a Varying value's rules
// (each with its when).
func pageRules(l []any) bool {
	m, ok := l[0].(map[string]any)
	if !ok {
		return false
	}
	_, ok = m["when"]
	return ok
}

// pageNumber reads a single number the way the file holds it: through
// the emitter and the strict YAML decoder (finite numbers only). nil and
// "" are not given.
func pageNumber(v any) (x float64, given bool, err error) {
	if v == nil || v == "" {
		return 0, false, nil
	}
	text, err := emitValue(kindVNumber, v, "")
	if err != nil {
		return 0, false, err
	}
	if err := yamlx.Decode([]byte(text), &x); err != nil {
		return 0, false, err
	}
	return x, true, nil
}

// pageVector reads a list by policy year the same way: nil is not given
// (an empty list on the page is not given either for a maximum, which the
// file leaves out: OmitEmpty).
func pageVector(v any) (assumptions.RepeatingVector, bool, error) {
	if v == nil {
		return nil, false, nil
	}
	text, err := emitValue(kindVVector, v, "")
	if err != nil {
		return nil, false, err
	}
	var x []float64
	if err := yamlx.Decode([]byte(text), &x); err != nil {
		return nil, false, err
	}
	return assumptions.RepeatingVector(x), true, nil
}

// ---- The COI check ----

// coiCheckRequest is a COI check: the document's path (its tables are
// relative to its folder) and the page's values of the COI keys, by key.
type coiCheckRequest struct {
	Path    string         `json:"path" path:"file"`
	Product string         `json:"product"`
	Value   map[string]any `json:"value"`
	// Content, when set, is the current COI table's text as the table page
	// holds it (unsaved edits), read in place of its file.
	Content string `json:"content,omitempty"`
}

// coiCheck is the COI row's status: Status "above", "at", "below", "none"
// (no guaranteed table), "unchecked" (compared only when the projection
// runs), or "" (no current table yet); Text the row's words ("Above at
// ages 81–92"); Ages the attained ages, as ranges, where the current COI
// is above the maximum; Cells the first (issue age, policy year) cells
// above, and Count all of them. Grid are the current table's own cells
// (its data row and rate column, from 0, as the file holds them) whose
// rate is above the maximum where it is read: a select column at its
// issue age and duration, the ultimate column at its issue age in the
// first year after the select period (UI01_3c's over-maximum tag counts
// them, and the table page tints them).
type coiCheck struct {
	Status string    `json:"status"`
	Text   string    `json:"text"`
	Ages   [][2]int  `json:"ages,omitempty"`
	Cells  []coiCell `json:"cells,omitempty"`
	Count  int       `json:"count"`
	Grid   [][2]int  `json:"grid,omitempty"`
}

// coiCell is one issue age and policy year where the current COI is above
// its maximum, and the attained age there.
type coiCell struct {
	IssueAge    int `json:"issue_age"`
	PolicyYear  int `json:"policy_year"`
	AttainedAge int `json:"attained_age"`
}

// maxCOICells is how many cells a COI check lists.
const maxCOICells = 50

// chargesCOICheck answers POST /api/charges/coi-check.
func (s *Server) chargesCOICheck(r *http.Request) (any, error) {
	req, err := decode[coiCheckRequest](r)
	if err != nil {
		return nil, err
	}
	return checkCOIWith(filepath.Dir(req.Path), blockPrefix(req.Product), req.Value, req.Content), nil
}

// blockPrefix is a UL or IUL product's block prefix.
func blockPrefix(product string) string {
	if product == projection.ProductIUL {
		return iulPrefix
	}
	return ulPrefix
}

// checkCOI compares the current COI rates (the table, its scale and
// addition, the policy's rating and flat extra, on its rate basis) with
// the guaranteed maximum table's (rated alike, on its own basis) at every
// issue age of the current table and every policy year to its last age,
// by the projection's comparison. values are the page's, by full key;
// tables are relative to dir.
func checkCOI(dir, p string, values map[string]any) coiCheck { return checkCOIWith(dir, p, values, "") }

// checkCOIWith is checkCOI with the current table read from content when
// it is given (the table page's unsaved edits).
func checkCOIWith(dir, p string, values map[string]any, content string) coiCheck {
	one := func(k string) (any, bool) { return pageOne(values[p+k]) }
	cur, ok1 := one("coi.table")
	max, ok2 := one("coi.guaranteed_table")
	switch {
	case !ok2:
		return coiCheck{Status: "unchecked", Text: "Varies by policy: compared when the projection runs"}
	case strings.TrimSpace(fmt.Sprint(nz(max))) == "":
		return coiCheck{Status: "none", Text: "No maximum"}
	case !ok1:
		return coiCheck{Status: "unchecked", Text: "Varies by policy: compared when the projection runs"}
	case strings.TrimSpace(fmt.Sprint(nz(cur))) == "":
		return coiCheck{}
	}
	curRef, err := pageCOITable(cur)
	if err != nil {
		return coiCheck{Status: "unchecked", Text: "Not compared: " + uiErr(err)}
	}
	maxRef, err := pageCOITable(max)
	if err != nil {
		return coiCheck{Status: "unchecked", Text: "Not compared: " + uiErr(err)}
	}
	ul := &assumptions.PolicyUniversalLife{UniversalLife: &assumptions.UniversalLife{}, COIScalar: 1, COIRating: 1}
	for _, n := range []struct {
		key string
		to  *float64
	}{{"coi.scalar", &ul.COIScalar}, {"coi.additive", &ul.COIAdditive}, {"coi.rating", &ul.COIRating}, {"coi.flat_extra", &ul.COIFlatExtra}} {
		v, ok := one(n.key)
		if !ok {
			return coiCheck{Status: "unchecked", Text: "Varies by policy: compared when the projection runs"}
		}
		x, given, err := pageNumber(v)
		if err != nil {
			return coiCheck{Status: "unchecked", Text: "Not compared: " + uiErr(err)}
		}
		if given {
			*n.to = x
		}
	}
	basis := func(k string, def assumptions.COIRateBasis) assumptions.COIRateBasis {
		if v, ok := values[p+k].(string); ok && v != "" {
			return assumptions.COIRateBasis(v)
		}
		return def
	}
	ul.COIRateBasis = basis("coi.rate_basis", assumptions.COIAnnualDividedBy12)
	ul.GuaranteedCOIRateBasis = basis("coi.guaranteed_rate_basis", ul.COIRateBasis)
	base := filepath.Join(dir, "assumptions.yaml")
	if content != "" {
		ul.COITable, err = assumptions.ReadCOITableCSV(curRef, strings.NewReader(content))
	} else {
		ul.COITable, err = assumptions.LoadCOITableCSV(assumptions.TablePath(base, curRef))
	}
	if err != nil {
		return coiCheck{Status: "unchecked", Text: "Not compared: " + uiErr(err)}
	}
	if ul.GuaranteedCOITable, err = assumptions.LoadCOITableCSV(assumptions.TablePath(base, maxRef)); err != nil {
		return coiCheck{Status: "unchecked", Text: "Not compared: " + uiErr(err)}
	}
	if ul.COITable.Keyed() || ul.GuaranteedCOITable.Keyed() {
		return coiCheck{Status: "unchecked", Text: "Compared when the projection runs: a table with key columns (sex, smoker, class) is read per policy"}
	}
	if ul.COITable.UsesPolicyClock() || ul.GuaranteedCOITable.UsesPolicyClock() {
		return coiCheck{Status: "unchecked", Text: "Compared when the projection runs: rates by calendar or projection year depend on each policy's dates"}
	}
	return compareCOI(ul)
}

func pageCOITable(v any) (string, error) {
	if _, ok := v.(map[string]any); !ok {
		return strings.TrimSpace(fmt.Sprint(v)), nil
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	var ref assumptions.TableRef
	err = yamlx.Decode(raw, &ref)
	return string(ref), err
}

// nz is v, or "" for nil.
func nz(v any) any {
	if v == nil {
		return ""
	}
	return v
}

// compareCOI compares a policy basis' COI tables at every issue age of the
// current table and every policy year to its last attained age.
func compareCOI(ul *assumptions.PolicyUniversalLife) coiCheck {
	t := ul.COITable
	last := t.LastAge()
	out := coiCheck{}
	above := map[int]bool{}
	every := true // at the maximum everywhere
	for ia := t.MinIssueAge; ia <= last; ia++ {
		if _, err := t.QxStrict(ia, 1); err != nil {
			break // past a select table's last issue age
		}
		for y := 1; ia+y-1 <= last; y++ {
			up, at := projection.COIAgainstMaximum(ul, ia, y)
			every = every && at
			if !up {
				continue
			}
			out.Count++
			above[ia+y-1] = true
			if len(out.Cells) < maxCOICells {
				out.Cells = append(out.Cells, coiCell{IssueAge: ia, PolicyYear: y, AttainedAge: ia + y - 1})
			}
		}
	}
	out.Grid = coiGrid(ul)
	if out.Count == 0 {
		if every {
			out.Status, out.Text = "at", "At the maximum at every age"
		} else {
			out.Status, out.Text = "below", "Below at every age"
		}
		return out
	}
	ages := make([]int, 0, len(above))
	for a := range above {
		ages = append(ages, a)
	}
	slices.Sort(ages)
	out.Ages = runs(ages)
	out.Status, out.Text = "above", "Above at "+agesText(out.Ages)
	return out
}

// coiGrid are the current table's cells above the maximum, by data row
// and rate column (coiCheck.Grid): a select table's row is an issue age,
// its columns the select years then the ultimate rate (read in the year
// after the select period); an ultimate table's row is an age, read in
// the first policy year at that age.
func coiGrid(ul *assumptions.PolicyUniversalLife) [][2]int {
	s := ul.COITable.Shape()
	out := [][2]int{}
	for row, ia := 0, s.FirstAge; ia <= s.MaxAge; row, ia = row+1, ia+1 {
		for col := 0; col <= s.SelectPeriod; col++ {
			if up, _ := projection.COIAgainstMaximum(ul, ia, col+1); up {
				out = append(out, [2]int{row, col})
			}
		}
	}
	return out
}

// runs groups sorted whole numbers into ranges of consecutive ones.
func runs(xs []int) [][2]int {
	var out [][2]int
	for _, x := range xs {
		if n := len(out); n > 0 && out[n-1][1] == x-1 {
			out[n-1][1] = x
			continue
		}
		out = append(out, [2]int{x, x})
	}
	return out
}

// agesText is attained age ranges in words: "ages 81–92", "age 40 and
// ages 81–92".
func agesText(rs [][2]int) string {
	parts := make([]string, len(rs))
	for i, r := range rs {
		if r[0] == r[1] {
			parts[i] = "age " + strconv.Itoa(r[0])
		} else {
			parts[i] = fmt.Sprintf("ages %d–%d", r[0], r[1])
		}
	}
	return joinAnd(parts)
}

// joinAnd joins words with commas and a last "and".
func joinAnd(parts []string) string {
	switch len(parts) {
	case 0:
		return ""
	case 1:
		return parts[0]
	}
	return strings.Join(parts[:len(parts)-1], ", ") + " and " + parts[len(parts)-1]
}

// ---- The read-back ----

// describeCharges is the charges table's read-back: which current charges
// are above their maximums, where, and what is charged there (the lower
// of the two, the engine's RepeatingVector.Min and math.Min); the charges
// with no maximum; those that vary by policy. req.Value holds the page's
// values by full key, req.Path the document (its COI tables).
func describeCharges(req describeRequest) described {
	out := described{Errors: []describeError{}}
	values, _ := req.Value.(map[string]any)
	p := strings.TrimSuffix(req.Key, "coi.guaranteed_table")
	split := false
	if v, ok := pageOne(values[p+chargeRows[2].Current]); ok && v != nil {
		split = true
	}
	var above, none, varies []string
	anyMax := false
	for _, r := range chargeRows {
		switch {
		case r.ID == rowPremiumLoad && split:
			continue // the parts' rows say it
		case (r.ID == rowUpToTarget || r.ID == rowExcess) && !split:
			continue
		}
		if r.ID == rowCOI {
			c := checkCOI(filepath.Dir(req.Path), p, values)
			switch c.Status {
			case "above":
				anyMax = true
				above = append(above, r.Words+" at "+agesText(c.Ages)+": the maximum table's rate is charged there")
			case "at", "below":
				anyMax = true
			case "none":
				none = append(none, r.Words)
			case "unchecked":
				anyMax = true
				varies = append(varies, r.Words)
			}
			continue
		}
		cv, ok1 := pageOne(values[p+r.Current])
		mv, ok2 := pageOne(values[p+r.Max])
		if (r.ID == rowUpToTarget || r.ID == rowExcess) && ok2 && mv == nil {
			// A part with no maximum of its own is capped by the whole
			// load's.
			mv, ok2 = pageOne(values[p+chargeRows[1].Max])
		}
		if !ok1 || !ok2 {
			anyMax = true
			varies = append(varies, r.Words)
			continue
		}
		var words string
		var given bool
		var err error
		if r.ByYear {
			words, given, err = vectorAbove(r.Words, cv, mv, r.word())
		} else {
			words, given, err = numberAbove(r.Words, cv, mv, r.word())
		}
		if err != nil {
			out.Errors = append(out.Errors, describeError{Key: r.Current, Message: upperFirst(r.Words) + ": " + uiErr(err)})
			continue
		}
		if !given {
			none = append(none, r.Words)
			continue
		}
		anyMax = true
		if words != "" {
			above = append(above, words)
		}
	}
	var text []string
	switch {
	case !anyMax:
		text = append(text, "No guaranteed maximums are set: every charge is taken at its current rate.")
	case len(above) == 0:
		text = append(text, "Current charges are at or below their guaranteed maximums.")
	default:
		text = append(text, "Current charges are at or below their guaranteed maximums, except "+strings.Join(above, "; and ")+".")
	}
	if anyMax && len(none) > 0 {
		text = append(text, upperFirst("no maximum is set for "+joinAnd(none))+".")
	}
	if len(varies) > 0 {
		verb := "varies"
		if len(varies) > 1 {
			verb = "vary"
		}
		text = append(text, upperFirst(joinAnd(varies))+" "+verb+" by policy or with the table and "+map[bool]string{true: "is", false: "are"}[len(varies) == 1]+" compared with the maximum when the projection runs.")
	}
	out.Text = strings.Join(text, " ")
	return out
}

// describeChargesIn is the COI and charges page's read-back (UI01_3c),
// under the guaranteed COI table's key (never still needed): value is the page's values of the
// block's keys (chargesKeys), path the document.
func describeChargesIn(_ assumptionField, product string, value any, key, path string) described {
	return describeCharges(describeRequest{Product: product, Key: key, Value: value, Path: path})
}

// numberAbove is a single charge against its maximum: given false with no
// maximum; words "" when at or below it.
func numberAbove(name string, cv, mv any, word func(float64) string) (string, bool, error) {
	m, given, err := pageNumber(mv)
	if err != nil || !given {
		return "", false, err
	}
	c, _, err := pageNumber(cv)
	if err != nil {
		return "", true, err
	}
	if c <= m {
		return "", true, nil
	}
	charged := math.Min(c, m)
	return fmt.Sprintf("%s: %s is above the %s maximum, so %s is charged", name, word(c), word(m), word(charged)), true, nil
}

// vectorAbove is a charge by policy year against its maximum: the years
// above it, each run of them with its values when they hold over the run.
// An empty maximum is none (the file leaves it out).
func vectorAbove(name string, cv, mv any, word func(float64) string) (string, bool, error) {
	m, given, err := pageVector(mv)
	if err != nil || !given || len(m) == 0 {
		return "", false, err
	}
	c, _, err := pageVector(cv)
	if err != nil {
		return "", true, err
	}
	charged := c.Min(m)
	n := max(len(c), len(m))
	var years []int
	for y := 1; y <= n; y++ {
		if c.At(y) > m.At(y) {
			years = append(years, y)
		}
	}
	if len(years) == 0 {
		return "", true, nil
	}
	var parts []string
	for _, r := range runs(years) {
		open := r[1] == n // the last year repeats
		span := yearRunWords(r[0], r[1], open)
		if same := func(v assumptions.RepeatingVector) bool {
			for y := r[0]; y <= r[1]; y++ {
				if v.At(y) != v.At(r[0]) {
					return false
				}
			}
			return true
		}; same(c) && same(m) {
			parts = append(parts, fmt.Sprintf("%s in %s: %s is above the %s maximum, so %s is charged", name, span,
				word(c.At(r[0])), word(m.At(r[0])), word(charged.At(r[0]))))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s in %s is above its maximum, so the maximum is charged", name, span))
	}
	return strings.Join(parts, "; and "), true, nil
}

// yearRunWords is a run of policy years: "year 3", "years 1–10", "years 11
// on" (open: the last value repeats), "every policy year".
func yearRunWords(a, b int, open bool) string {
	switch {
	case open && a == 1:
		return "every policy year"
	case open:
		return fmt.Sprintf("years %d on", a)
	case a == b:
		return "year " + strconv.Itoa(a)
	}
	return fmt.Sprintf("years %d–%d", a, b)
}
