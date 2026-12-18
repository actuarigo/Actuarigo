package gui

import (
	"fmt"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// ofWhichWords starts the label of an "of which" line: a part of the line
// above it, not added into its column.
const ofWhichWords = "Of which: "

// addsDown checks a reconciliation as a page draws it adds down
// (addsDownFaults), failing on each fault.
func addsDown(t *testing.T, where string, lines []resultsLine) {
	t.Helper()
	for _, f := range addsDownFaults(where, lines) {
		t.Error(f)
	}
}

// addsDownFaults are the faults of a reconciliation as a page draws it: in
// every amount column (the cells, Total among them), the opening plus every
// line but the "of which" lines must be the closing (its last line), within
// the cent the page's rounding note allows. A fault too where an "of which"
// line is not drawn as one (kind quiet, Sub, its words), where a line that
// adds is marked or worded as one, and where counting an "of which" line
// would still close (so it is not a part of a line above, or a real row is
// missing).
func addsDownFaults(where string, lines []resultsLine) []string {
	var faults []string
	fault := func(format string, args ...any) { faults = append(faults, fmt.Sprintf(format, args...)) }
	if len(lines) < 2 {
		return []string{fmt.Sprintf("%s: %d lines", where, len(lines))}
	}
	last := lines[len(lines)-1]
	if last.Kind != "total" || last.Name != compile.RowClosing || lines[0].Name != compile.RowOpening {
		fault("%s: from %q to %q (%s), want Opening to Closing", where, lines[0].Name, last.Name, last.Kind)
	}
	val := func(c resultsCell) float64 {
		if c.Value == nil {
			return 0
		}
		return *c.Value
	}
	const cent = 0.01
	var subs []resultsLine
	for _, l := range lines[:len(lines)-1] {
		of := strings.HasPrefix(l.Label, ofWhichWords)
		switch {
		case l.Sub && (!of || l.Kind != "quiet"):
			fault("%s: %q is marked an of-which line but is not drawn as one (%s)", where, l.Label, l.Kind)
		case !l.Sub && (of || l.Kind == "quiet"):
			fault("%s: %q (%s) reads as an of-which line but is added down", where, l.Label, l.Kind)
		case l.Kind == "total":
			fault("%s: a total %q before the closing", where, l.Label)
		}
		if len(l.Cells) != len(last.Cells) {
			return append(faults, fmt.Sprintf("%s: %q has %d cells, the closing %d", where, l.Label, len(l.Cells), len(last.Cells)))
		}
		if l.Sub {
			subs = append(subs, l)
		}
	}
	for j := range last.Cells {
		sum := 0.0
		for _, l := range lines[:len(lines)-1] {
			if !l.Sub {
				sum += val(l.Cells[j])
			}
		}
		if got := val(last.Cells[j]); math.Abs(sum-got) > cent {
			fault("%s column %d: opening plus the rows %.2f, the closing %.2f (out by %.2f)", where, j, sum, got, sum-got)
			continue
		}
		for _, s := range subs {
			if v := val(s.Cells[j]); math.Abs(v) > cent && math.Abs(sum+v-val(last.Cells[j])) <= cent {
				fault("%s column %d: counting the of-which %q (%.2f) still closes", where, j, s.Label, v)
			}
		}
	}
	return faults
}

// pageVC is a valuation context for the close files in dir alone: its
// structure (each legal entity and its blocks) read from the close's
// cohorts file, view the chooser's choice.
func pageVC(t *testing.T, dir string, view url.Values) *valuationCtx {
	t.Helper()
	st := &projection.Structure{}
	for _, r := range readFileRows(t, filepath.Join(dir, compile.IFRS17GroupsFile)) {
		e, b := r["entity"], r["block"]
		if !slices.ContainsFunc(st.Entities, func(x projection.Entity) bool { return x.Name == e }) {
			st.Entities = append(st.Entities, projection.Entity{Name: e, Label: e})
		}
		if b != compile.IFRS17NoBlock && r["held"] != "yes" && !slices.ContainsFunc(st.Blocks, func(x projection.Block) bool { return x.Name == b && x.Entity == e }) {
			st.Blocks = append(st.Blocks, projection.Block{Name: b, Entity: e})
		}
	}
	return &valuationCtx{set: projection.Settings{Structure: st}, view: view}
}

// closeAddsDown checks both reconciliations of the close in dir as the
// pages draw them add down: Results' measurement components for every
// entry of its For chooser and every cohort of each block, and
// Disclosures' remaining coverage and incurred claims at every level the
// close writes. It says how many of-which lines it met.
func closeAddsDown(t *testing.T, where, dir string) (ofWhich int) {
	t.Helper()
	s := &Server{}
	roll := func(q url.Values) *resultsRollForward {
		out := &valuationResults{}
		if err := s.rollForwardOf(out, pageVC(t, dir, q), ifrs17RollForward, dir, nil); err != nil {
			t.Fatalf("%s %v: %v", where, q, err)
		}
		return out.RollForward
	}
	check := func(what string, lines []resultsLine) {
		addsDown(t, where+" "+what, lines)
		for _, l := range lines {
			if l.Sub {
				ofWhich++
			}
		}
	}
	first := roll(url.Values{})
	views := 0
	for _, c := range first.Choices {
		if c.Heading {
			continue
		}
		q, err := url.ParseQuery(c.Value)
		if err != nil {
			t.Fatal(err)
		}
		rf := roll(q)
		if rf.Chosen != c.Value {
			t.Fatalf("%s: chose %q, shown %q", where, c.Value, rf.Chosen)
		}
		if rf.Empty == "" {
			check("Results "+c.Value, rf.Lines)
			views++
		}
		for _, co := range rf.Cohorts[min(1, len(rf.Cohorts)):] { // the first entry is All cohorts: the block
			cq, _ := url.ParseQuery(co.Value)
			if cr := roll(cq); cr.Empty == "" {
				check("Results "+co.Value, cr.Lines)
				views++
			}
		}
	}
	if views == 0 {
		t.Fatalf("%s: Results drew no roll-forward", where)
	}
	// Disclosures' reconciliation, at every level of the close's file
	// (Disclosures draws entity, block and treaty; the cohort and product
	// levels drawn by the same table).
	decl := closePagesDecls["ifrs17"]
	groups := map[string][]map[string]string{}
	var order []string
	for _, r := range readFileRows(t, filepath.Join(dir, compile.IFRS17ReconciliationFile)) {
		if r["table"] != decl.reconcile {
			continue
		}
		k := strings.Join([]string{r["level"], r["entity"], r["block"], r["product"], r["issue_year"], r["profitability"], r["coverage"]}, "|")
		if _, ok := groups[k]; !ok {
			order = append(order, k)
		}
		groups[k] = append(groups[k], r)
	}
	if len(order) == 0 {
		t.Fatalf("%s: no remaining coverage and incurred claims rows", where)
	}
	for _, k := range order {
		rows := groups[k]
		tb, ok := reconcileTable(decl, rows, rows[0]["coverage"] == decl.heldCoverage)
		if !ok {
			t.Fatalf("%s %s: no table", where, k)
		}
		check("Disclosures "+k, tb.Lines)
	}
	return ofWhich
}

// TestIFRS17ReconciliationsAddDown: both reconciliations, as Results and
// Disclosures draw them, add down from the opening to the closing in every
// column, the loss on onerous contracts recognized an "of which" line in
// none of the sums (owner's decision), at every close of the frozen close
// files: the starter's two closes and the IFRS 17 fixtures' chains (the
// mixed case, the payout case, the two-entity model;
// testdata/reporting/ifrs17_closes, its README.md).
func TestIFRS17ReconciliationsAddDown(t *testing.T) {
	root := filepath.Join("..", "..", "testdata", "reporting", "ifrs17_closes")
	cases, err := filepath.Glob(filepath.Join(root, "*", "*", compile.IFRS17ReconciliationFile))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"starter": 2, "mixed": 4, "payout": 3, "two_entities_dec": 4, "two_entities_mar": 2}
	got := map[string]int{}
	ofWhich := map[string]int{}
	for _, f := range cases {
		dir := filepath.Dir(f)
		chain, date := filepath.Base(filepath.Dir(dir)), filepath.Base(dir)
		got[chain]++
		ofWhich[chain] += closeAddsDown(t, chain+" "+date, dir)
	}
	for chain, n := range want {
		if got[chain] != n {
			t.Errorf("%s: %d closes frozen, want %d", chain, got[chain], n)
		}
	}
	// The starter's closes recognize onerous contracts at each: the
	// of-which line is met (so the test sees one to leave out).
	if ofWhich["starter"] == 0 {
		t.Errorf("the starter's closes drew no of-which line")
	}
	t.Logf("closes %v, of-which lines %v", got, ofWhich)
}

// TestIFRS17AddsDownCatches: the add-down check fails on an of-which line
// counted (drawn as a row that adds) and on a real row left out.
func TestIFRS17AddsDownCatches(t *testing.T) {
	dir := filepath.Join("..", "..", "testdata", "reporting", "ifrs17_closes", "starter", "2026-03-31")
	if _, err := os.Stat(dir); err != nil {
		t.Fatal(err)
	}
	out := &valuationResults{}
	if err := (&Server{}).rollForwardOf(out, pageVC(t, dir, url.Values{}), ifrs17RollForward, dir, nil); err != nil {
		t.Fatal(err)
	}
	lines := out.RollForward.Lines
	sub := slices.IndexFunc(lines, func(l resultsLine) bool { return l.Sub })
	if sub < 0 {
		t.Fatalf("no of-which line: %+v", lines)
	}
	counted := slices.Clone(lines)
	counted[sub].Sub, counted[sub].Kind = false, "block"
	missed := slices.Delete(slices.Clone(lines), 1, 2) // the first row after Opening
	for name, ls := range map[string][]resultsLine{"an of-which line counted": counted, "a real row missed": missed} {
		if len(addsDownFaults(name, ls)) == 0 {
			t.Errorf("%s: the check passed", name)
		}
	}
}
