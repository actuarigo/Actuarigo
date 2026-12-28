package gui

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// usStatGrouped is the fixture's entity a with one exclusion test group of
// blocks and the stochastic exclusion test not run, so the group has a
// stochastic reserve; each block is its own stochastic subgroup.
func usStatGrouped(t *testing.T, blocks string) *Server {
	t.Helper()
	s, dir := usStatShort(t)
	file := filepath.Join(dir, "a", "valuation.yaml")
	raw, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n", "", 1)
	if text == string(raw) {
		t.Fatal("test setup: the fixture names no subgroup")
	}
	at := strings.Index(text, "    prudent_estimate:")
	if at < 0 {
		t.Fatal("test setup: the fixture has no prudent_estimate")
	}
	keys := "    elections: {run_set: false}\n    exclusion_groups:\n      - {name: joined, blocks: " + blocks + "}\n"
	if err := os.WriteFile(file, []byte(text[:at]+keys+text[at:]), 0o644); err != nil {
		t.Fatal(err)
	}
	if end := runValuationOf(t, s, "a_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	return s
}

// usStatPair is the VM-20 fixture's valuation (testdata/reporting/vm20, a
// 15-year horizon) run with its term and whole life blocks in one exclusion
// test group, pair, and the stochastic exclusion test not run.
func usStatPair(t *testing.T) *Server {
	t.Helper()
	s, two := usStatServer(t)
	dir := filepath.Join(filepath.Dir(two), "vm20")
	f, err := os.OpenFile(filepath.Join(dir, "valuation.yaml"), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.WriteString("    exclusion_groups: [{name: pair, blocks: [tb, wb]}]\n    elections: {run_set: false}\nat_close:\n  2026-01-31: {market: ../market/goes_sets.yaml}\n")
	if err := errors.Join(err, f.Close()); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(dir, "run.yaml")
	if err := os.WriteFile(run, []byte("projection: projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s.OpenRunFile(run)
	if end := runValuationOf(t, s, "us_stat"); end.Error != "" {
		t.Fatalf("the run: %+v", end)
	}
	return s
}

// shadedCells are the columns of a line's shaded cells.
func shadedCells(l resultsLine) []int {
	var out []int
	for i, c := range l.Cells {
		if c.Sets {
			out = append(out, i)
		}
	}
	return out
}

// severalCategories is the line's end when a group has more than one
// reserving category.
const severalCategories = " A group of more than one reserving category is tested category by category and its reserve is their sum, so it can differ from the greatest of the figures shown and none is shaded. For the other groups, the shaded one sets it."

// A group of two reserving categories: the reserve is set category by
// category (VM-20 2.A), so no figure of the group's own is shaded as
// setting it, and the line says why; a group of one still has its one.
func TestUSStatResultsGroupOfTwoCategories(t *testing.T) {
	groups := tableOf(t, resultsOf(t, usStatGrouped(t, "[a_term, a_wl]"), "a_stat"), "groups")
	joined := tableLine(t, groups, "joined")
	if on := shadedCells(joined); len(on) != 0 {
		t.Errorf("the group of two categories: columns %v are shaded", on)
	}
	for i, c := range joined.Cells {
		if c.Value == nil {
			t.Errorf("the group of two categories: column %d has no figure: %+v", i, c)
		}
	}
	if on := shadedCells(tableLine(t, groups, "a_ulsg/ulsg")); len(on) != 1 {
		t.Errorf("the group of one category: columns %v are shaded", on)
	}
	if !strings.HasSuffix(groups.Line, severalCategories) {
		t.Errorf("the line beneath the groups: %q", groups.Line)
	}
}

// The same on the VM-20 fixture: the stochastic reserve sets the term
// category's reserve and the net premium reserve the whole life's, so the
// group's reserve is none of its three figures. The figures are the
// program's own, on made-up inputs.
func TestUSStatResultsPairOfCategories(t *testing.T) {
	groups := tableOf(t, resultsOf(t, usStatPair(t), "us_stat"), "groups")
	pair := tableLine(t, groups, "pair")
	for i, want := range []string{"302,005.26", "-474,366.72", "59,233.38", "348,551.21"} {
		if pair.Cells[i].Text != want {
			t.Errorf("pair, column %d: %+v, want %s", i, pair.Cells[i], want)
		}
	}
	if on := shadedCells(pair); len(on) != 0 {
		t.Errorf("pair: columns %v are shaded", on)
	}
	for _, g := range []string{"ub/ulsg", "ub/all_other"} {
		if on := shadedCells(tableLine(t, groups, g)); len(on) != 1 {
			t.Errorf("%s: columns %v are shaded", g, on)
		}
	}
	if !strings.HasSuffix(groups.Line, severalCategories) {
		t.Errorf("the line beneath the groups: %q", groups.Line)
	}
}
