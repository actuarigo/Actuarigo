package compile

// The actuals of a close (IF1c): a per-close file of the period's actual
// cash flows, in the model's terms, one row per amount (line, cohort, item,
// amount), given through the snapshot source actuals and read by its
// snapshot step: one scalar per item given, by line and by cohort (a
// reporting unit; the column cohort, IP1 §4.8).

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
)

// ActualsRole is the snapshot source and the Inputs.Files role of a close's
// actuals file.
const ActualsRole = "actuals"

// ActualsItems are the items an actuals row gives, in the order a step's
// scalars list them. claims include any investment component;
// investment_components are the part of claims that is one, which IFRS 17
// takes as what became payable in the period (B96(c)): there is no item for
// one payable and not yet paid (csmInputs.investmentExperience); acquisition
// are the acquisition cash flows paid; outstanding_claims are the incurred
// claims not yet paid at the close's date (a balance, not a flow).
var ActualsItems = []string{"premiums", "claims", "investment_components", "expenses", "acquisition", "outstanding_claims"}

// ActualsHeader are an actuals file's columns as a close keeps them
// (actuals.csv); a file given may leave out cohort and list them in any order.
var ActualsHeader = []string{"line", "cohort", "item", "amount"}

// ActualsRow is one row of an actuals file: Row is its line in the file
// as a text editor counts it (the header, '#' lines and blank lines
// counted; a header on the first line is line 1).
type ActualsRow struct {
	Line, Group, Item string
	Amount            float64
	Row               int
}

// ReadActuals reads an actuals file (name for messages): '#' lines and
// fully blank rows are skipped; a blank amount is not given, so its item
// stays absent; each amount given a finite number; every line one of lines (nil:
// any); no line, cohort and item twice; and no item given both for a line as
// a whole and for one of its cohorts. A row with an amount but a blank line
// or a blank item is left out (ReadActualsSkipped names those rows).
func ReadActuals(r io.Reader, name string, lines []string) ([]ActualsRow, error) {
	rows, _, err := ReadActualsSkipped(r, name, lines)
	return rows, err
}

// ReadActualsSkipped is ReadActuals with the line numbers of the rows left
// out for an amount with a blank line or a blank item, in file order.
func ReadActualsSkipped(r io.Reader, name string, lines []string) (out []ActualsRow, skipped []int, err error) {
	return ReadActualsCohorts(r, name, lines, nil)
}

// ReadActualsCohorts is ReadActualsSkipped with each row's cohort read by
// cohortOf (ActualsCohorts: line and cohort as written → the cohort it
// names) before rows are checked for repeats, so two rows naming one
// cohort of a product differently (one by the program's name for it, one
// by its label in words) are a repeat too; nil reads each as written.
func ReadActualsCohorts(r io.Reader, name string, lines []string, cohortOf func(line, cohort string) string) (out []ActualsRow, skipped []int, err error) {
	cr := yamlx.NewCSVReader(r)
	cr.Comment = '#'
	cr.FieldsPerRecord = -1
	cr.TrimLeadingSpace = true
	// Each record with its line in the file as a text editor counts it
	// (the header, '#' lines and blank lines counted): what every message
	// names.
	var rows [][]string
	var lineOf []int
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", name, err)
		}
		line, _ := cr.FieldPos(0)
		rows, lineOf = append(rows, rec), append(lineOf, line)
	}
	if len(rows) == 0 {
		return nil, nil, fmt.Errorf("%s: no header: the columns are %s (cohort may be left out)", name, strings.Join(ActualsHeader, ", "))
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		h = strings.TrimSpace(h)
		if !slices.Contains(ActualsHeader, h) {
			return nil, nil, fmt.Errorf("%s: column %q is not one of %s", name, h, strings.Join(ActualsHeader, ", "))
		}
		if _, dup := col[h]; dup {
			return nil, nil, fmt.Errorf("%s: column %s is given twice", name, h)
		}
		col[h] = i
	}
	for _, h := range []string{"line", "item", "amount"} {
		if _, ok := col[h]; !ok {
			return nil, nil, fmt.Errorf("%s: no %s column: the columns are %s (cohort may be left out)", name, h, strings.Join(ActualsHeader, ", "))
		}
	}
	cell := func(r []string, h string) string {
		if i, ok := col[h]; ok {
			return strings.TrimSpace(r[i])
		}
		return ""
	}
	seen := map[string]int{}
	written := map[string]string{} // the cohort as the first row giving it writes it
	whole := map[string]int{}      // line, item → the row giving it for the line as a whole
	groups := map[string]int{}     // line, item → a row giving it for a group
	for i, r := range rows[1:] {
		n := lineOf[i+1]
		at := fmt.Sprintf("%s line %d", name, n)
		if !slices.ContainsFunc(r, func(v string) bool { return strings.TrimSpace(v) != "" }) {
			continue // a fully blank row says nothing
		}
		if len(r) != len(rows[0]) {
			return nil, nil, fmt.Errorf("%s: %d columns, the header has %d", at, len(r), len(rows[0]))
		}
		a := ActualsRow{Line: cell(r, "line"), Group: cell(r, "cohort"), Item: cell(r, "item"), Row: n}
		amount := cell(r, "amount")
		switch {
		case a.Line != "" && lines != nil && !slices.Contains(lines, a.Line):
			return nil, nil, fmt.Errorf("%s: product %s is not a product of the model", at, a.Line)
		case a.Item != "" && !slices.Contains(ActualsItems, a.Item):
			return nil, nil, fmt.Errorf("%s: item %q is not one of %s", at, a.Item, strings.Join(ActualsItems, ", "))
		}
		if amount == "" {
			continue // a blank amount is not given: the item stays absent
		}
		if a.Line == "" || a.Item == "" {
			skipped = append(skipped, n) // an amount for no line or no item: left out, said once
			continue
		}
		if a.Amount, err = yamlx.ParseFinite(amount); err != nil {
			return nil, nil, fmt.Errorf("%s: amount %q is not a %s", at, amount, yamlx.Number(err))
		}
		cohort := a.Group
		if cohortOf != nil && cohort != "" {
			cohort = cohortOf(a.Line, cohort)
		}
		k := a.Line + "\x00" + cohort + "\x00" + a.Item
		if j, dup := seen[k]; dup {
			if written[k] != a.Group {
				return nil, nil, fmt.Errorf("%s", ActualsRepeatedCohortText(name, j, n, a.Item, a.Line, cohort))
			}
			return nil, nil, fmt.Errorf("%s: %s is line %d's too", at, describeActual(a), j)
		}
		seen[k], written[k] = n, a.Group
		li := a.Line + "\x00" + a.Item
		if a.Group == "" {
			whole[li] = n
		} else if _, ok := groups[li]; !ok {
			groups[li] = n
		}
		if w, ok := whole[li]; ok {
			if g, ok := groups[li]; ok {
				return nil, nil, fmt.Errorf("%s: the rows on lines %d and %d both give %s for product %s, one for the product as a whole and one for a cohort: give the product's or its cohorts', not both", name, min(w, g), max(w, g), a.Item, a.Line)
			}
		}
		out = append(out, a)
	}
	return out, skipped, nil
}

// ActualsCohorts reads an actuals row's cohort as the close resolves it
// (actualsNames): an IFRS 17 cohort named by the program's full name for
// it (with its entity), of the row's product's block and entity
// (IFRS17CohortPlace on the model's structure st), is the cohort its
// label in words names; a label shown not onerous ("… · Not onerous") is
// its onerous cohort's; any other text is itself (the close takes a name
// with no entity part for no cohort).
func ActualsCohorts(st *projection.Structure) func(line, cohort string) string {
	return func(line, cohort string) string {
		co, ok := ParseIFRS17Cohort(cohort)
		if !ok || co.Held {
			return IFRS17SortingWords(cohort) // a cohort shown not onerous names its onerous cohort
		}
		block, entity, _ := IFRS17CohortPlace(st, line)
		if co.Block != block || co.Entity != entity {
			return cohort
		}
		return IFRS17CohortWords(cohort)
	}
}

// actualsItemWords are the actuals items in words.
var actualsItemWords = map[string]string{
	"premiums":              "premiums",
	"claims":                "claims",
	"investment_components": "investment components",
	"expenses":              "expenses",
	"acquisition":           "acquisition cash flows",
	"outstanding_claims":    "outstanding claims",
}

// ActualsRepeatedCohortText is the refusal of an actuals file (name) two
// of whose rows give one item for the same cohort of a product, naming
// the cohort differently (ReadActualsCohorts): plain words, the cohort
// by its label (cohort, as ActualsCohorts reads it).
func ActualsRepeatedCohortText(name string, first, second int, item, line, cohort string) string {
	w := actualsItemWords[item]
	if w == "" {
		w = NameWords(item)
	}
	return fmt.Sprintf("%s: the rows on lines %d and %d both give %s for product %s, cohort %s: give each amount once", name, first, second, w, line, cohort)
}

// SkippedActualsText is skippedActualsText, for a page that counts the
// rows a close leaves out as the close says it.
func SkippedActualsText(rows []int) string { return skippedActualsText(rows) }

// skippedActualsText is the information line for the actuals file's rows
// left out, by their lines in the file: "Actuals: the rows on lines 3 and
// 7 of the actuals file have an amount but no product or no item, so they
// are left out."
func skippedActualsText(rows []int) string {
	names := make([]string, len(rows))
	for i, r := range rows {
		names[i] = strconv.Itoa(r)
	}
	if len(rows) == 1 {
		return fmt.Sprintf("Actuals: the row on line %s of the actuals file has an amount but no product or no item, so it is left out.", names[0])
	}
	list := strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
	return fmt.Sprintf("Actuals: the rows on lines %s of the actuals file have an amount but no product or no item, so they are left out.", list)
}

// describeActual names a row: "product term, cohort g1, item premiums".
func describeActual(a ActualsRow) string {
	if a.Group == "" {
		return fmt.Sprintf("product %s, item %s", a.Line, a.Item)
	}
	return fmt.Sprintf("product %s, cohort %s, item %s", a.Line, a.Group, a.Item)
}

// ActualsBytes is actuals.csv's text, as a close keeps its actuals file:
// the header and the rows in the file's order, each amount in the shortest
// plain decimal form (no exponent) that reads back to the same float.
func ActualsBytes(rows []ActualsRow) []byte {
	var b bytes.Buffer
	b.WriteString(strings.Join(ActualsHeader, ",") + "\n")
	for _, r := range rows {
		fields := []string{r.Line, r.Group, r.Item, strconv.FormatFloat(r.Amount, 'f', -1, 64)}
		for i, f := range fields {
			if strings.ContainsAny(f, ",\"\n\r") {
				fields[i] = strconv.Quote(f)
			}
		}
		b.WriteString(strings.Join(fields, ",") + "\n")
	}
	return b.Bytes()
}

// NoActualsKey is the key of an actuals step's node in a close (or on a
// rung) with no actuals file: it holds no value, so a read of it on a rung
// of the analysis of change, or at the opening, is absent (rungRead).
var NoActualsKey = hashText("snapshot actuals", "none")

// actualsNode is a member's node of a snapshot step of source actuals: no
// file, an empty result (an item not given is absent: the reader says
// what a blank means for it); with one, per line of the member one scalar
// per item given (<step>.<item>, level line, owner the line) and per group
// row a unit's scalar (owner the unit, MemberOwner's unit rule). The units
// of the close are the carried table's and those the grouping steps the
// step reads (of:) form at this close; a row of a group that is neither is
// kept against its line, said once. A grouping step that is not computed
// changes only that split: the lines' scalars are written. Its key is the
// file's content hash, with what else the output reads (the step, the
// member's lines, the carried table, the grouping nodes' keys), so a close
// with unchanged actuals finds every reader's node again.
func (c *compiler) actualsNode(fs *fstep, m string, u *unitCtx, emit emitter) (string, error) {
	id := nodeID(fs, m)
	files := c.in.Files[ActualsRole]
	var lines []string
	for _, l := range c.runLines(fs, m, u) {
		if e, ok := strings.CutPrefix(m, "entity="); ok && !c.lineOfEntity(l.Name, e) {
			continue
		}
		lines = append(lines, l.Name)
	}
	deps := c.deps(fs, m, unitName(u))
	if len(files) == 0 {
		return emit(rungraph.Node{ID: id, Key: NoActualsKey, Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			return &Result{}, nil
		}})
	}
	if len(files) > 1 {
		c.requireInput(fs, fmt.Sprintf("a close reads one actuals file, not %d", len(files)))
		c.affects(fs, []string{id})
		return emit(missingNode(id, fs.missing))
	}
	file := files[0]
	h, err := fileHash(file)
	var rows []ActualsRow
	var skipped []int
	if err == nil {
		var fh io.ReadCloser
		if fh, err = yamlx.Open(file); err == nil {
			var all []string
			for _, l := range c.model.Lines() {
				all = append(all, l.Name)
			}
			rows, skipped, err = ReadActualsCohorts(fh, "actuals file "+file, all, ActualsCohorts(c.model.Structure()))
			fh.Close()
		}
	}
	if err != nil {
		c.requireInputRef(fs, "file", file, "", fmt.Sprintf("actuals file %s cannot be read: %v", file, err))
		return emit(missingNode(id, fs.missing))
	}
	names := c.actualsNames()
	var mine []ActualsRow
	for _, r := range rows {
		if slices.Contains(lines, r.Line) && (u == nil || names(r, u.name)) {
			if u != nil {
				r.Group = u.name
			}
			mine = append(mine, r)
		}
	}
	carried := map[string]bool{}
	for _, r := range c.carried.Rows() {
		carried[r.Unit] = true
	}
	name := fs.s.ID
	keyParts := []string{"snapshot actuals", h, "step " + name, "lines " + strings.Join(lines, ","), "carried " + c.carriedHash}
	if u != nil {
		// A unit's own rows: the unit exists, it is this one.
		keyParts = append(keyParts, "unit "+u.name)
		return emit(rungraph.Node{ID: id, Key: gated(fs, hashText(keyParts...)), Deps: deps, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			return actualsResult(name, h, mine, skipped, func(r ActualsRow) string { return r.Group }), nil
		}})
	}
	// The grouping steps it reads (of:), built before it in plan order.
	keys := map[string]store.Hash{}
	for _, n := range c.g.Nodes() {
		keys[n.ID] = n.Key
	}
	aliases := c.g.Aliases()
	var groups []string
	keyed := true
	for _, ref := range fs.s.Of {
		ids, _ := c.depsOne(fs, m, ref, unitName(u))
		for _, g := range ids {
			groups = append(groups, g)
			k := g
			if to, ok := aliases[g]; ok {
				k = to
			}
			keyParts = append(keyParts, "reads "+ref+" "+string(keys[k]))
			keyed = keyed && keys[k] != ""
		}
	}
	n := rungraph.Node{ID: id, Deps: deps, Run: func(_ context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		formed := map[string]bool{}
		for _, d := range resolveIDs(in, groups) {
			if r, why := result(in[d]); why == "" && r != nil {
				for unit := range r.Units {
					formed[unit] = true
				}
			}
		}
		known := slices.Sorted(maps.Keys(carried))
		for unit := range formed {
			if !carried[unit] {
				known = append(known, unit)
			}
		}
		slices.Sort(known)
		return actualsResult(name, h, mine, skipped, func(r ActualsRow) string {
			if carried[r.Group] || formed[r.Group] {
				return r.Group
			}
			for _, unit := range known {
				if names(r, unit) {
					return unit
				}
			}
			return ""
		}), nil
	}}
	if keyed {
		n.Key = gated(fs, hashText(keyParts...))
	}
	return emit(n)
}

// actualsNames reports whether an actuals row's cohort names a unit: the
// unit itself, or an IFRS 17 cohort by its label in words
// (IFRS17CohortWords: "Whole life 2025 · Other"; a cohort sorted onerous
// also by its words shown not onerous, ifrs17NamesCohort) within the
// row's line's block and entity (cohortPlace), which settle whose cohort
// it is.
func (c *compiler) actualsNames() func(r ActualsRow, unit string) bool {
	type place struct{ block, entity string }
	places := map[string]place{}
	for _, l := range c.model.Lines() {
		b, e, _ := c.cohortPlace(l.Name)
		places[l.Name] = place{b, e}
	}
	known := c.ifrs17Known()
	return func(r ActualsRow, unit string) bool {
		if r.Group == unit {
			return true
		}
		co, ok := known.Parse(unit)
		if !ok || co.Held || r.Group == "" {
			return false
		}
		p := places[r.Line]
		return co.Block == p.block && (co.Entity == "" || co.Entity == p.entity) && ifrs17NamesCohort(r.Group, unit)
	}
}

// lineOfEntity reports whether a line is in one of the entity's blocks.
func (c *compiler) lineOfEntity(line, entity string) bool {
	st := c.model.Structure()
	if st == nil {
		return true
	}
	for _, b := range st.Blocks {
		if b.Entity == entity && slices.Contains(b.Lines, line) {
			return true
		}
	}
	return false
}

// misnamedComponents is the part of a line's investment components whose
// rows name a group that is not one of the close's: no actuals item, but why
// IFRS 17 does not read the line's claims left blank as zero.
const misnamedComponents = "investment_components_misnamed"

// actualsResult is an actuals node's output over its rows: the lines' and
// the units' scalars, one information line per group that is not a unit
// of the close, and one naming the file's rows left out for an amount with
// no line or no item (skipped; every node of the close says the same line,
// said once in the close's information). A line with investment components
// of such a group has misnamedComponents beside its scalars.
func actualsResult(step, key string, rows []ActualsRow, skipped []int, unitOf func(ActualsRow) string) *Result {
	type owner struct {
		unit bool
		name string
	}
	sums := map[owner]map[string]float64{}
	add := func(o owner, item string, v float64) {
		if sums[o] == nil {
			sums[o] = map[string]float64{}
		}
		sums[o][item] += v
	}
	out := &Result{Snapshot: store.Hash(key)}
	if len(skipped) > 0 {
		out.Information = append(out.Information, skippedActualsText(skipped))
	}
	said := map[string]bool{}
	misnamed := map[string]float64{}
	for _, r := range rows {
		switch {
		case r.Group == "":
			add(owner{name: r.Line}, r.Item, r.Amount)
		case unitOf(r) != "":
			add(owner{unit: true, name: unitOf(r)}, r.Item, r.Amount)
		default:
			add(owner{name: r.Line}, r.Item, r.Amount)
			if r.Item == "investment_components" {
				misnamed[r.Line] += r.Amount
			}
			if k := r.Group + "\x00" + r.Line; !said[k] {
				said[k] = true
				out.Information = append(out.Information, fmt.Sprintf("Actuals: cohort %s of product %s (line %d) is not a cohort of this close; its amounts are kept against product %s as a whole.", r.Group, r.Line, r.Row, r.Line))
			}
		}
	}
	owners := make([]owner, 0, len(sums))
	for o := range sums {
		owners = append(owners, o)
	}
	sort.Slice(owners, func(i, j int) bool {
		if owners[i].unit != owners[j].unit {
			return !owners[i].unit
		}
		return owners[i].name < owners[j].name
	})
	for _, o := range owners {
		level := runner.LevelLine
		if o.unit {
			level, _ = MemberOwner("unit=" + o.name)
		}
		for _, item := range ActualsItems {
			if v, ok := sums[o][item]; ok {
				out.Scalars = append(out.Scalars, runner.Scalar{Name: step + "." + item, Level: level, Owner: o.name, Value: v})
			}
		}
		if v, ok := misnamed[o.name]; ok && !o.unit {
			out.Scalars = append(out.Scalars, runner.Scalar{Name: step + "." + misnamedComponents, Level: level, Owner: o.name, Value: v})
		}
	}
	return out
}
