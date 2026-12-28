package compile

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// expectedLines are the cohorts' lines for a product lacking the given
// items (in words), as the CSM and statement nodes say them.
func expectedLines(line string, kinds ...string) []string {
	var out []string
	for _, k := range kinds {
		if k == "premiums" {
			out = append(out, IFRS17ExpectedPremiumsText(line))
		} else {
			out = append(out, IFRS17ExpectedAmountsText(line, k))
		}
	}
	return out
}

var everyKind = []string{"premiums", "investment components", "claims", "expenses", "insurance acquisition cash flows"}

// runInformation runs a graph of nodes giving the results and returns
// the close's information lines.
func runInformation(t *testing.T, results ...*Result) []string {
	t.Helper()
	g := &rungraph.Graph{}
	for i, r := range results {
		r := r
		if _, err := g.Add(rungraph.Node{ID: "n" + string(rune('a'+i)), Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) { return r, nil }}); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return RunInformation(rep)
}

func countExpected(lines []string) (n int, old int) {
	for _, l := range lines {
		if IFRS17ExpectedNoteLine.MatchString(l) {
			n++
		}
		if _, _, ok := ifrs17ExpectedOf(l); ok {
			old++
		}
	}
	return n, old
}

// A close with no actuals at all says so once, in the place of the first
// cohort line, whatever the number of products and cohorts.
func TestIFRS17OneNoteNoActuals(t *testing.T) {
	var a, b []string
	a = append(append(a, "before"), expectedLines("bm_fia", everyKind...)...)
	b = append(append(b, expectedLines("bm_spia", everyKind...)...), "after")
	b = append(b, expectedLines("bm_wl", everyKind...)...)
	got := runInformation(t, &Result{Information: a}, &Result{Information: b},
		&Result{Information: expectedLines("bm_fia", everyKind...)}, &Result{Scalars: []runner.Scalar{{Name: "ifrs17_fcf.premiums", Value: 1}}})
	want := []string{"before", IFRS17NoActualsText, "after"}
	if !slices.Equal(got, want) {
		t.Errorf("information:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if IFRS17NoActualsText != "No actuals are given; expected amounts are used." {
		t.Errorf("the note reads %q", IFRS17NoActualsText)
	}
}

// Actuals for some products or items only: one note naming what is
// missing for which products.
func TestIFRS17OneNoteSomeActuals(t *testing.T) {
	given := &Result{Scalars: []runner.Scalar{{Name: "actuals.premiums", Level: runner.LevelLine, Owner: "bm_wl", Value: 10}}}
	for _, c := range []struct {
		name  string
		lines []string
		want  string
	}{
		{"some items", slices.Concat(expectedLines("bm_fia", "claims", "expenses"), expectedLines("bm_spia", "claims", "expenses")),
			"No actual claims or expenses are given for bm_fia and bm_spia; expected amounts are used."},
		{"some products", slices.Concat(expectedLines("bm_fia", everyKind...), expectedLines("bm_spia", everyKind...)),
			"No actuals are given for bm_fia and bm_spia; expected amounts are used."},
		{"both", slices.Concat(expectedLines("term_m", "investment components"), expectedLines("spia_m", "investment components"),
			expectedLines("term_m", "insurance acquisition cash flows"), expectedLines("spia_m", "insurance acquisition cash flows"), expectedLines("spia_m", "premiums"),
			expectedLines("wl", everyKind...)),
			"No actual investment components or insurance acquisition cash flows are given for term_m, no actual premiums, investment components, or insurance acquisition cash flows are given for spia_m, and no actuals are given for wl; expected amounts are used."},
	} {
		got := runInformation(t, given, &Result{Information: c.lines})
		if n, old := countExpected(got); n != 1 || old != 0 || len(got) != 1 || got[0] != c.want {
			t.Errorf("%s: information %q, want only %q", c.name, got, c.want)
		}
	}
	// Only outstanding claims given: no item of the period is, but the
	// note does not say no actuals at all.
	got := runInformation(t, &Result{Scalars: []runner.Scalar{{Name: "actuals.outstanding_claims", Owner: "bm_wl", Value: 3}}},
		&Result{Information: expectedLines("bm_wl", everyKind...)})
	want := "No actual premiums, investment components, claims, expenses, or insurance acquisition cash flows are given; expected amounts are used."
	if len(got) != 1 || got[0] != want {
		t.Errorf("outstanding claims only: %q, want %q", got, want)
	}
}

// Cohorts below zero on investment components left blank are said in the
// close's one note on expected amounts, whatever else the close says.
func TestIFRS17OneNoteBlankComponents(t *testing.T) {
	given := &Result{Scalars: []runner.Scalar{{Name: "actuals.claims", Level: runner.LevelLine, Owner: "wl", Value: 1}}}
	got := runInformation(t, given,
		&Result{Information: append([]string{"before"}, append(expectedLines("wl", "investment components"), IFRS17BlankComponentsText("cohort A, block"))...)},
		&Result{Information: append([]string{"between"}, append(expectedLines("wl", "investment components"), IFRS17BlankComponentsText("cohort B, block"))...)})
	want := []string{"before", "No actual investment components are given for wl; expected amounts are used. " + IFRS17BlankComponentsText("cohort A, block", "cohort B, block"), "between"}
	if !slices.Equal(got, want) {
		t.Errorf("information %q, want %q", got, want)
	}
	if n, _ := countExpected(got); n != 1 {
		t.Errorf("%d lines read as the note on expected amounts, want 1", n)
	}
	// Claims left blank beside investment components given, too; alone where
	// nothing is taken as expected.
	zero := &Result{Information: []string{IFRS17ZeroClaimsText("term"), IFRS17ZeroClaimsText("term")}}
	got = runInformation(t, given, &Result{Information: append(expectedLines("wl", "investment components"), IFRS17BlankComponentsText("cohort A, block"))}, zero)
	want = []string{"No actual investment components are given for wl; expected amounts are used. " + IFRS17ZeroClaimsText("term") + " " + IFRS17BlankComponentsText("cohort A, block")}
	if !slices.Equal(got, want) {
		t.Errorf("information %q, want %q", got, want)
	}
	if n, _ := countExpected(got); n != 1 {
		t.Errorf("%d lines read as the note on expected amounts, want 1", n)
	}
	if got = runInformation(t, given, zero, &Result{Information: []string{"after"}}); !slices.Equal(got, []string{IFRS17ZeroClaimsText("term"), "after"}) {
		t.Errorf("information %q, want the note on zero claims alone", got)
	}
}

// Every actual given: no cohort says an item is taken as expected, so
// there is no note.
func TestIFRS17NoNoteAllActuals(t *testing.T) {
	var sc []runner.Scalar
	for _, k := range ifrs17ActualKinds {
		sc = append(sc, runner.Scalar{Name: "actuals." + k.item, Level: runner.LevelLine, Owner: "bm_wl", Value: 1})
	}
	got := runInformation(t, &Result{Scalars: sc}, &Result{Information: []string{"other line"}})
	if !slices.Equal(got, []string{"other line"}) {
		t.Errorf("information %q, want only the other line", got)
	}
	if n, _ := countExpected(got); n != 0 {
		t.Errorf("%d notes on expected amounts with every actual given", n)
	}
}

// A page looking for the information on amounts taken as expected finds
// the one note and a close's lines from before it, nothing else.
func TestIFRS17ExpectedLine(t *testing.T) {
	for _, l := range []string{IFRS17NoActualsText, "No actual claims or expenses are given for bm_fia and bm_spia; expected amounts are used.",
		IFRS17ExpectedPremiumsText("term"), IFRS17ExpectedAmountsText("term", "claims")} {
		if !IFRS17ExpectedLine.MatchString(l) {
			t.Errorf("%q is not matched", l)
		}
	}
	for _, l := range []string{IFRS17PaidBeforeText("term"), "ifrs_co: no lapse increase shock is given, so the lapse increase stress is not run."} {
		if IFRS17ExpectedLine.MatchString(l) {
			t.Errorf("%q is matched", l)
		}
	}
}
