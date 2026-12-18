package period

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/compile"
)

// TestIFRS17CohortsByCleared: a block whose cohorts were by whole block at
// the first close and whose choice is cleared at the second (its blank, by
// product type) gives the same once-per-block line as a choice changed
// explicitly: the contracts already in a cohort keep it, the change
// applies to contracts recognized from this close (audit 2026-12-10, 20).
func TestIFRS17CohortsByCleared(t *testing.T) {
	model, _, dir := ifrs17Fixture(t, "")
	setIFRS17(t, dir, "  blocks:\n    deal_t: {cohorts_by: whole_block}\n", nil)
	f, p1, run1 := ifrs17Close(t, model)
	if len(run1.Open) > 0 || len(run1.Failed) > 0 {
		t.Fatalf("open %v failed %v", run1.Open, run1.Failed)
	}
	g1, info1 := ifrs17GroupsOf(t, p1), ifrs17Requirements(t, p1).Information
	vpath := filepath.Join(dir, "valuations", "ifrs17.yaml")
	vtext := readText(t, vpath)
	choice := "  blocks:\n    deal_t: {cohorts_by: whole_block}\n"
	if !strings.Contains(vtext, choice) {
		t.Fatal("the block's choice is not in the valuation file")
	}
	write(t, vpath, strings.Replace(vtext, choice, "", 1))
	p2, _ := ifrs17Second(t, f, model)
	want := compile.IFRS17CohortsByChangedText("deal_t", "product_type")
	said := 0
	for _, l := range ifrs17Requirements(t, p2).Information {
		if strings.Contains(l, "deal_t's cohorts are now by") {
			said++
			if l != want {
				t.Errorf("the block's line %q, want %q", l, want)
			}
		}
	}
	if said != 1 {
		t.Errorf("the block's cleared choice said %d times, want once", said)
	}
	// Assignment stays as it is: the first close's whole-block cohorts are
	// kept, contracts first seen at the second close go by product type.
	g2 := ifrs17GroupsOf(t, p2)
	kept := 0
	for rec, u := range g1 {
		if strings.HasPrefix(u, "deal_t/whole_block/") {
			kept++
			if g2[rec] != u {
				t.Errorf("%s: the first close's cohort %s is now %s", rec, u, g2[rec])
			}
		}
	}
	if kept == 0 {
		t.Fatalf("no whole-block cohort at the first close: %v", g1)
	}
	for rec, u := range g2 {
		if _, old := g1[rec]; !old && strings.HasPrefix(u, "deal_t/whole_block/") {
			t.Errorf("%s: a contract first recognized at the second close is in the whole-block cohort %s", rec, u)
		}
	}
	// The first close (no earlier cohorts) says nothing of a change.
	for _, l := range info1 {
		if strings.Contains(l, "cohorts are now by") {
			t.Errorf("the first close says %q", l)
		}
	}
}
