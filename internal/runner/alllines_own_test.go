package runner

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// A line's own override beside an operator on every product, and a sibling
// that says whether the key's blank is read (the shock lapse table beside the
// shock lapse per premium jump and its maximum), given or blanked by the
// file, or by the line's own override. The line runs as its numbers typed;
// the run log, the page's words (AllLinesEffects), the field's
// (OperatorSkips) and the save's check agree with the run.
func TestAllLinesBesideOwnOverride(t *testing.T) {
	const lapse, discount = "\nlapse:\n", "\ndiscount_rate: 0.05"
	const table = "  shock_lapse_by_jump_ratio: [[1.5, 0.166], [2.5, 0.306], [3.5, 0.42], [4.5, 0.52], [6, 0.62], [8.5, 0.72], [12.5, 0.8]]\n  shock_lapse_basis: total_year\n"
	scalar := func(v string) []string { return []string{lapse, lapse + "  scalar: " + v + "\n"} }
	const perJump, blankTable = "post_level_term.shock_lapse_per_jump_ratio", "shock_lapse_by_jump_ratio: ~, shock_lapse_basis: ~, "
	for _, c := range []struct {
		name, line, key string
		every, own      string
		edits, typed    []string // the line's assumptions; and with the run's own numbers
		skipped         bool     // the operator changes nothing on the line
		then            string   // the line's own operator, said with the file's
		stops           bool
	}{
		{name: "own scale", line: "ulsg", key: "lapse.scalar", every: "lapse: {scalar: {times: 2}}", own: "lapse: {scalar: {times: 1.5}}", edits: scalar("0.8"), typed: scalar("2.4"), then: "× 1.5"},
		{name: "own scale, by rules", line: "ulsg", key: "lapse.scalar", every: "lapse: {scalar: {times: 2}}", own: "lapse: {scalar: {times: 1.5}}",
			edits: scalar("[{sex: male, value: 0.8}, {value: 0.5}]"), typed: scalar("[{sex: male, value: 2.4}, {value: 1.5}]"), then: "× 1.5"},
		{name: "own scale over a blank", line: "ulsg", key: "lapse.scalar", every: "lapse: {scalar: {times: 2}}", own: "lapse: {scalar: {times: 1.5}}", typed: scalar("3"), then: "× 1.5"},
		{name: "own value", line: "ulsg", key: "lapse.scalar", every: "lapse: {scalar: {times: 2}}", own: "lapse: {scalar: 0.9}", edits: scalar("0.8"), typed: scalar("0.9")},
		{name: "own blank over a blank", line: "ulsg", key: "lapse.scalar", every: "lapse: {scalar: {times: 2}}", own: "lapse: {scalar: ~}"},
		{name: "own value, none in the base", line: "ulsg", key: "discount_rate", every: "discount_rate: {times: 0.8}", own: "discount_rate: 0.03",
			edits: []string{discount, ""}, typed: []string{discount, "\ndiscount_rate: 0.03"}, skipped: true},
		{name: "the table in the base", line: "termplt", key: perJump, every: "post_level_term: {shock_lapse_per_jump_ratio: {plus: 0.1}}", skipped: true},
		{name: "the table blanked by the file", line: "termplt", key: perJump, every: "post_level_term: {" + blankTable + "shock_lapse_per_jump_ratio: {plus: 0.1}, shock_lapse_max: {plus: 0.5}}",
			typed: []string{table, "  shock_lapse_per_jump_ratio: 0.1\n  shock_lapse_max: 0.5\n"}},
		{name: "the table in the line's own", line: "termplt", key: perJump, every: "post_level_term: {shock_lapse_per_jump_ratio: {plus: 0.1}}", own: "post_level_term: {shock_lapse_by_jump_ratio: [[1.5, 0.2]]}",
			edits: []string{table, ""}, typed: []string{table, "  shock_lapse_by_jump_ratio: [[1.5, 0.2]]\n"}, skipped: true},
		{name: "the table in the file", line: "termplt", key: perJump, every: "post_level_term: {shock_lapse_by_jump_ratio: [[1.5, 0.2]], shock_lapse_per_jump_ratio: {plus: 0.1}}", edits: []string{table, ""}, stops: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, o := unreachedModel(t, map[string][]string{c.line: c.edits})
			every := filepath.Join(dir, "every.yaml")
			writeText(t, every, c.every+"\n")
			lines, overrides := "", map[string]string{}
			if c.own != "" {
				overrides[c.line] = filepath.Join(dir, "own.yaml")
				writeText(t, overrides[c.line], "extends: "+c.line+".yaml\n"+c.own+"\n")
				lines = ", lines: {" + c.line + ": own.yaml}"
			}
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			writeText(t, o.Sensitivities, "sensitivities:\n  - {name: every, all_lines: every.yaml"+lines+"}\n")
			var log strings.Builder
			o.Log = &log
			err := Run(context.Background(), o)
			stops, unchecked := AllLinesStops(o, every, every, nil)
			if unchecked != nil {
				t.Fatal(unchecked)
			}
			if (err != nil) != c.stops || (len(stops) > 0) != c.stops {
				t.Fatalf("the run: %v; the save's check: %v; want stopped %v", err, stops, c.stops)
			}
			if c.stops {
				return
			}
			typed := c.typed
			if typed == nil {
				typed = c.edits
			}
			_, control := unreachedModel(t, map[string][]string{c.line: typed})
			if err := Run(context.Background(), control); err != nil {
				t.Fatal(err)
			}
			read := func(out string) string {
				return mustReadFile(t, filepath.Join(out, c.line, "aggregate_cashflows.csv"))
			}
			if read(filepath.Join(o.Out, "sensitivities", "every")) != read(control.Out) {
				t.Error("the line does not run as its numbers typed")
			}
			_, _, ls, err := selectedLines(o)
			if err != nil {
				t.Fatal(err)
			}
			skips, err := OperatorSkips(every, []string{c.key}, ls, overrides)
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Contains(skips[c.key], OperatorSkip{Line: c.line}); got != c.skipped {
				t.Errorf("the field says not changed %v, want %v", skips, c.skipped)
			}
			if got := strings.Contains(log.String(), c.line+"'s "+c.key+" is not changed"); got != c.skipped {
				t.Errorf("the run log says not changed %v, want %v:\n%s", got, c.skipped, log.String())
			}
			effects, err := AllLinesEffects(every, ls, overrides)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range effects {
				if e.Line != c.line {
					continue
				}
				if (len(e.NotReached) > 0) != c.skipped {
					t.Errorf("the page says not changed %v, want %v", e.NotReached, c.skipped)
				}
				then := ""
				for _, r := range e.Replaced {
					then += r.Then
				}
				if then != c.then {
					t.Errorf("the page says the line's own change %q, want %q", then, c.then)
				}
			}
		})
	}
}
