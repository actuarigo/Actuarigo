package compile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A declared change's file and words: one target writes the file as before
// (EBS's lapse stresses keep their files' names), several keys under one
// parent share its map, and mortality and expenses read in plain words
// (IF2c §1).
func TestStressChangeWords(t *testing.T) {
	lapse := &plan.StressComparisonDecl{Target: "lapse.scalar", Operator: "times", Direction: "up"}
	if got, want := string(stressOverlay(lapse, 1.4)), "format_version: 2\nlapse: {scalar: {times: 1.4}}\n"; got != want {
		t.Errorf("lapse overlay %q, want %q", got, want)
	}
	expenses := &plan.StressComparisonDecl{Target: ExpenseItemsKey, Operator: "times", Direction: "up"}
	shared := &plan.StressComparisonDecl{Targets: []string{"mortality.scalar", "mortality.additive"}, Operator: "times", Direction: "up"}
	if got, want := string(stressOverlay(shared, 1.1)), "format_version: 2\nmortality: {scalar: {times: 1.1}, additive: {times: 1.1}}\n"; got != want {
		t.Errorf("shared-parent overlay %q, want %q", got, want)
	}
	mortality := &plan.StressComparisonDecl{Target: "mortality.scalar", Operator: "times", Direction: "down"}
	for _, tc := range []struct {
		c     *plan.StressComparisonDecl
		shock float64
		text  string
		fail  string
	}{
		{lapse, 0.4, "lapse rates × 1.40", "The lapse rate increase stress"},
		{mortality, 0.2, "mortality rates × 0.80", "The mortality rate decrease stress"},
		{&plan.StressComparisonDecl{Target: "mortality.scalar", Operator: "times", Direction: "up"}, 0.15, "mortality rates × 1.15", "The mortality rate increase stress"},
		{expenses, 0.1, "expenses × 1.10", "The expense increase stress"},
	} {
		if got := StressChangeText(tc.c, tc.shock); got != tc.text {
			t.Errorf("text %q, want %q", got, tc.text)
		}
		if got := StressChangeFailure(tc.c, "entity=ifrs_co"); !strings.HasPrefix(got, tc.fail) || !strings.Contains(got, " for ifrs_co.") {
			t.Errorf("failure %q, want it to start %q and name ifrs_co", got, tc.fail)
		}
	}
}

// An expense items change writes each line's own file: the line's list as
// it loads, each maintenance item's rate resolved as an operator over it
// would be (a number, each rule's value), acquisition items as they are;
// the sensitivity file naming every line loads over the model.
func TestExpenseItemsOverlays(t *testing.T) {
	m := fixture(t)
	c := &compiler{model: m}
	dir := t.TempDir()
	change := &plan.StressComparisonDecl{Target: ExpenseItemsKey, Operator: "times", Direction: "up"}
	parts, err := c.expenseItemsOverlays(dir, change, 1.1)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range parts {
		names = append(names, p.line+": "+p.line+p.suffix)
		if err := os.WriteFile(filepath.Join(dir, p.line+p.suffix), p.data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := strings.Join(names, ", "), "preneed: preneed.preneed.yaml, whole_life: whole_life.whole_life.yaml, term: term.term.yaml"; got != want {
		t.Fatalf("files %q, want %q", got, want)
	}
	rate := func(it *yamlx.Node) string { b, _ := it.Get("rate").Canonical(); return strings.TrimSpace(string(b)) }
	for _, l := range m.Lines() {
		base, err := runner.MergedLiability(l.Assumptions, dir)
		if err != nil {
			t.Fatal(err)
		}
		over, err := runner.MergedLiability(filepath.Join(dir, l.Name+"."+l.Name+".yaml"), dir)
		if err != nil {
			t.Fatal(err)
		}
		was, now := base.At(ExpenseItemsKey).Items, over.At(ExpenseItemsKey).Items
		if len(was) != len(now) || len(was) == 0 {
			t.Fatalf("%s: %d items, want %d", l.Name, len(now), len(was))
		}
		for i := range was {
			acq := was[i].Get("counts_as") != nil && was[i].Get("counts_as").Str == "acquisition"
			x, _ := yamlx.ParseFinite(was[i].Get("rate").Raw)
			switch {
			case acq && rate(now[i]) != rate(was[i]):
				t.Errorf("%s item %d: an acquisition rate changed: %s → %s", l.Name, i, rate(was[i]), rate(now[i]))
			case !acq && was[i].Get("rate").Kind == yamlx.ScalarNode && now[i].Get("rate").Raw != yamlx.FormatNumber(x*1.1):
				t.Errorf("%s item %d: rate %s, want %s × 1.1", l.Name, i, now[i].Get("rate").Raw, was[i].Get("rate").Raw)
			case !acq && was[i].Get("rate").Kind == yamlx.SeqNode && rate(now[i]) != "-\n  plan: \"WLGD\"\n  value: 44\n-\n  value: 82.5":
				t.Errorf("%s item %d: rules %q", l.Name, i, rate(now[i]))
			}
		}
	}
	sens := filepath.Join(dir, "stress.yaml")
	body := "format_version: 2\nsensitivities:\n  - {name: expense_up, lines: {" + strings.Join(names, ", ") + "}}\n"
	if err := os.WriteFile(sens, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, l := range m.Lines() {
		if changes, err := m.Changes(sens, l.Name); err != nil || !changes {
			t.Errorf("%s: changes %v, %v", l.Name, changes, err)
		}
	}
}
