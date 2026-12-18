package runner

// What a linked new-sales line's cells take from its parent (UI02_2c): a
// sales plan stores only what it overrides. A field a cell does not give
// (its column absent, or its cell blank) comes, in order:
//
//  1. from the parent's recent sales: the policies its in-force file issued
//     in the RecentSalesMonths before the valuation date (by effective
//     issue date), the mix the GUI's Copy… copies;
//  2. from the parent's own policies: its whole in-force file;
//  3. else its declared blank meaning (the in-force reader's, as for any
//     blank field).
//
// A coded or whole-number field takes its most common value by policies (the
// first seen on a tie); face, the scheduled premium and issue age take the
// policy-weighted average (the premium over the policies paying on the mode
// inherited), as Copy… does for each of its groups. A cell whose scheduled
// premium is blank sells nothing (its weight is 0) where the cells set the
// premium; a blank plan code takes the parent's most common plan; the
// run log says each once. This applies to the cells the GUI writes: a mix,
// or a cells file in the built-in standard layout. A cells file in the
// line's own in-force layout is read as written.

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"io"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// RecentSalesMonths is the window of a parent's recent sales, counted back
// from the valuation date: what a linked line's cells inherit first, and
// what makes a parent "have recent issues" in the GUI.
const RecentSalesMonths = 24

// Inherit is a linked new-sales line's parent, as its plan's cells inherit
// from it.
type Inherit struct {
	Parent    string // the parent line's name, for the run log
	Inforce   string // its in-force file
	Layout    *projection.InforceLayout
	Valuation time.Time
}

// inheritOf is the parent a linked new-sales line's cells inherit from:
// nil for a line that is not linked, or whose parent has no in-force file.
func (sh shared) inheritOf(line projection.Line) *Inherit {
	if line.NewSalesOf == "" {
		return nil
	}
	i := slices.IndexFunc(sh.settings.Lines, func(l projection.Line) bool { return l.Name == line.NewSalesOf })
	if i < 0 || sh.settings.Lines[i].Inforce == "" {
		return nil
	}
	return &Inherit{Parent: line.NewSalesOf, Inforce: sh.settings.Lines[i].Inforce, Valuation: sh.settings.ValuationDate}
}

// inheritCap is the most distinct values a field's tally keeps: a field
// with more (an ID-like column) still counts the values it has seen.
const inheritCap = 1000

// averaged are the fields inherited as a policy-weighted average rather than
// as their most common value.
var averaged = []string{"face", "modal_premium", "issue_age"}

// inheritable reports whether a cell inherits in-force field f: not one the
// plan sets (id, issue date, count, cohort), not a policy's state at the
// valuation date, not structure, not a list or a date.
func inheritable(f string, kinds map[string]string) bool {
	switch f {
	case "id", "issue_date", "policy_count", "cohort", "block":
		return false
	}
	if slices.Contains(projection.CellStateFields, f) {
		return false
	}
	k := kinds[f]
	return k != "" && k != "list" && k != "date"
}

// inheritFields are the fields a linked line's cells inherit: those the
// parent's layout maps that a cell can hold, less those the basis gives
// (a rate_per_1000 premium's, premium.mode's), in catalog order.
func inheritFields(l *projection.InforceLayout, basis *assumptions.Basis) []string {
	kinds := map[string]string{}
	for _, c := range projection.Catalog() {
		kinds[c.Name] = c.Kind
	}
	var out []string
	for _, f := range projection.FieldNames() {
		if !inheritable(f, kinds) || !l.Maps(f) {
			continue
		}
		if f == "modal_premium" && !premiumFromCells(basis) || f == "premium_mode" && basis != nil && basis.Premium != nil && basis.Premium.GivesMode() {
			continue
		}
		out = append(out, f)
	}
	return out
}

// premiumFromCells reports whether a plan's cells set each policy's
// premium (modal_premium): not on a basis whose premium is a rate per 1000.
func premiumFromCells(basis *assumptions.Basis) bool {
	return basis == nil || basis.Premium == nil || basis.Premium.Type != assumptions.RatePer1000
}

// fieldTally counts one field's values by policies, in the order first
// seen, and for an averaged field its policy-weighted sum (the premium's
// by premium mode).
type fieldTally struct {
	by    map[string]float64
	order []string
	sum   map[string]float64 // by premium mode ("" for a field not the premium)
	w     map[string]float64
}

func newFieldTally() *fieldTally {
	return &fieldTally{by: map[string]float64{}, sum: map[string]float64{}, w: map[string]float64{}}
}

func (t *fieldTally) add(v string, n float64) {
	if v == "" {
		return
	}
	if _, ok := t.by[v]; !ok {
		if len(t.order) >= inheritCap {
			return
		}
		t.order = append(t.order, v)
	}
	t.by[v] += n
}

func (t *fieldTally) addNumber(v, mode string, n float64) {
	x, err := yamlx.ParseFinite(v)
	if v == "" || err != nil {
		return
	}
	t.sum[mode] += x * n
	t.w[mode] += n
}

// commonest is the value with the most policies, the first seen on a tie.
func (t *fieldTally) commonest() (string, bool) {
	best, n := "", 0.0
	for _, v := range t.order {
		if t.by[v] > n {
			best, n = v, t.by[v]
		}
	}
	return best, n > 0
}

// average is the policy-weighted average over the policies on mode.
func (t *fieldTally) average(mode string) (float64, bool) {
	if t.w[mode] <= 0 {
		return 0, false
	}
	return t.sum[mode] / t.w[mode], true
}

// inheritTally reads a parent's records into its recent sales' tallies and
// its whole file's.
type inheritTally struct {
	fields      []string
	val, from   time.Time
	recent, all []*fieldTally
	mode, prem  int // the fields' indexes of premium_mode and modal_premium (-1: not inherited)
}

func newInheritTally(fields []string, val time.Time) *inheritTally {
	valMonth := time.Date(val.Year(), val.Month(), 1, 0, 0, 0, 0, time.UTC)
	t := &inheritTally{fields: fields, val: val, from: valMonth.AddDate(0, -(RecentSalesMonths - 1), 0),
		mode: slices.Index(fields, "premium_mode"), prem: slices.Index(fields, "modal_premium")}
	for range fields {
		t.recent, t.all = append(t.recent, newFieldTally()), append(t.all, newFieldTally())
	}
	return t
}

// add counts a record: its issue date, its policies and its values of the
// fields (in the engine's text form).
func (t *inheritTally) add(issue time.Time, count float64, vals []string) {
	if count <= 0 {
		return
	}
	recent := false
	if !issue.IsZero() && !issue.After(t.val) {
		eff := projection.EffectiveIssueDate(issue, t.val)
		recent = !eff.Before(t.from) && !eff.After(t.val)
	}
	mode := ""
	if t.mode >= 0 {
		mode = vals[t.mode]
	}
	for i, f := range t.fields {
		v := vals[i]
		tallies := []*fieldTally{t.all[i]}
		if recent {
			tallies = append(tallies, t.recent[i])
		}
		for _, ft := range tallies {
			switch {
			case i == t.prem:
				ft.addNumber(v, mode, count)
			case slices.Contains(averaged, f):
				ft.addNumber(v, "", count)
			default:
				ft.add(v, count)
			}
		}
	}
}

// values are the fields' inherited values, each from the recent sales when
// they give it, else from the whole file; a field neither gives is left
// out (it takes its blank meaning).
func (t *inheritTally) values() map[string]string {
	out := map[string]string{}
	// The coded fields first: the premium is averaged on the mode inherited.
	for _, tier := range [][]*fieldTally{t.recent, t.all} {
		for i, f := range t.fields {
			if _, done := out[f]; done || slices.Contains(averaged, f) {
				continue
			}
			if v, ok := tier[i].commonest(); ok {
				out[f] = v
			}
		}
	}
	for _, tier := range [][]*fieldTally{t.recent, t.all} {
		for i, f := range t.fields {
			if _, done := out[f]; done || !slices.Contains(averaged, f) {
				continue
			}
			mode := ""
			if i == t.prem && t.mode >= 0 {
				mode = out["premium_mode"]
			}
			x, ok := tier[i].average(mode)
			if !ok {
				continue
			}
			if f == "issue_age" {
				out[f] = strconv.Itoa(int(math.Round(x)))
			} else {
				out[f] = strconv.FormatFloat(math.Round(x*100)/100, 'f', -1, 64)
			}
		}
	}
	return out
}

// values reads the parent's in-force file for the fields' inherited values
// (inheritTally), and the columns its format names that it lacks
// (projection.InforceReader.Absent), read as the parent's line reads them.
// A row the layout cannot read is passed over: the parent's own line
// reports it.
func (in *Inherit) values(fields []string) (map[string]string, []projection.AbsentColumn, error) {
	f, err := yamlx.Open(in.Inforce)
	if err != nil {
		return nil, nil, fmt.Errorf("%s's in-force file, which its new sales take what they do not give from: %w", in.Parent, err)
	}
	defer f.Close()
	ir, err := projection.NewInforceReader(f, in.Layout)
	if err != nil {
		return nil, nil, fmt.Errorf("%s's in-force file: %w", in.Parent, err)
	}
	ir.Reject = func(projection.Rejection) {}
	absent := ir.Absent() // the parent's own read takes the same columns (and records them)
	pending := make([]string, len(fields))
	ir.OnRecord(func(get func(string) string) {
		for i, name := range fields {
			pending[i] = strings.TrimSpace(get(name))
		}
	})
	t := newInheritTally(fields, in.Valuation)
	for {
		mp, err := ir.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s's in-force file: %w", in.Parent, err)
		}
		t.add(mp.IssueDate, mp.PolicyCount, pending)
	}
	return t.values(), absent, nil
}

// cellFill is how a plan's cells are completed (fillCells): the values
// they inherit (none for a new-sales-only line), the parent's name, and
// whether the cells set the premium.
type cellFill struct {
	values   map[string]string
	fields   []string // the inherited fields, in catalog order
	parent   string
	premiums bool
}

// fillCells completes a cells file's text in the built-in standard layout:
// a column the cells do not have, and a blank cell, take the inherited
// value; a blank scheduled premium sells nothing (weight 0) where the
// cells set the premium. The notes say once what blank cells did.
func (c cellFill) fillCells(data []byte) ([]byte, []string, error) {
	cr := yamlx.NewCSVReader(bytes.NewReader(data))
	cr.FieldsPerRecord = -1
	recs, err := cr.ReadAll()
	if err != nil || len(recs) == 0 {
		return data, nil, nil // ReadCells reports it
	}
	header := recs[0]
	col := map[string]int{}
	for i, h := range header {
		col[strings.ToLower(strings.TrimSpace(h))] = i
	}
	wc, hasWeight := col["weight"]
	pc, hasPrem := col["modal_premium"]
	changed := false
	var added []string
	for _, f := range c.fields {
		if _, ok := col[f]; !ok {
			if _, ok := c.values[f]; ok {
				added = append(added, f)
			}
		}
	}
	if len(added) > 0 {
		changed = true
		recs[0] = append(slices.Clone(header), added...)
	}
	noPremium, blankPlan := 0, 0
	for r := 1; r < len(recs); r++ {
		row := recs[r]
		if slices.IndexFunc(row, func(s string) bool { return strings.TrimSpace(s) != "" }) < 0 {
			continue // a blank line
		}
		for len(row) < len(header) {
			row = append(row, "")
		}
		blank := func(i int) bool { return strings.TrimSpace(row[i]) == "" }
		if c.premiums && hasPrem && hasWeight && blank(pc) {
			row[wc] = "0"
			noPremium++
			changed = true
		}
		for _, f := range c.fields {
			i, ok := col[f]
			if !ok || !blank(i) || f == "modal_premium" && c.premiums {
				continue
			}
			v, ok := c.values[f]
			if !ok {
				continue
			}
			row[i] = v
			changed = true
			if f == "plan_code" {
				blankPlan++
			}
		}
		for _, f := range added {
			row = append(row, c.values[f])
		}
		recs[r] = row
	}
	kinds := func(n int, one, many string) string {
		if n == 1 {
			return "1 kind of policy " + one
		}
		return fmt.Sprintf("%d kinds of policy %s", n, many)
	}
	var notes []string
	if noPremium > 0 {
		notes = append(notes, kinds(noPremium, "with a blank scheduled premium sells nothing", "with a blank scheduled premium sell nothing"))
	}
	if blankPlan > 0 {
		take := fmt.Sprintf("%s's most common plan, %s", c.parent, c.values["plan_code"])
		notes = append(notes, kinds(blankPlan, "with a blank plan code takes "+take, "with a blank plan code take "+take))
	}
	if !changed {
		return data, notes, nil
	}
	var b bytes.Buffer
	w := csv.NewWriter(&b)
	if err := w.WriteAll(recs); err != nil {
		return nil, nil, err
	}
	return b.Bytes(), notes, nil
}
