package drift

import (
	"fmt"
	"path/filepath"
	"slices"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// The share of the planned premium paid left blank (PP_1): on the first
// golden UL line without secondary guarantees (a ULSG record paying the
// guarantee's minimum premium pays it whatever the share; ulsg's records
// do) and the first golden IUL line (main's iul: none of its records pays
// the minimum), the basis with
// premium_persistency_by_policy_year left out, empty ([]) and [1] project
// the same outputs, bit for bit: a blank share is every scheduled premium
// paid. At [0] the line's premiums are 0 in every month.
func TestPremiumPersistencyBlankIsEveryPremiumPaid(t *testing.T) {
	t.Parallel()
	done := map[string]bool{}
	for _, r := range goldenRuns {
		probe := newVariant(t)
		for _, l := range goldenLines(t, probe.dir, r) {
			doc, _, _, err := yamlx.LoadMergedWith(l.Assumptions, assumptions.Options(nil))
			if err != nil {
				t.Fatal(err)
			}
			var block string
			for _, b := range []string{"universal_life", "indexed_universal_life"} {
				if at(doc, b) != nil && (b != "universal_life" || at(doc, b+".secondary_guarantees") == nil) {
					block = b
				}
			}
			if block == "" || done[block] {
				continue
			}
			done[block] = true
			t.Run(r.name+"/"+l.Name, func(t *testing.T) {
				t.Parallel()
				persistencyBlankRuns(t, r, l.Name, l.Assumptions, block, probe.dir)
			})
		}
	}
	for _, b := range []string{"universal_life", "indexed_universal_life"} {
		if !done[b] {
			t.Errorf("no golden line has a %s block", b)
		}
	}
}

// persistencyBlankRuns runs one line with the share paid left out, empty,
// [1] and [0], each a file over the line's assumptions (path, under dir).
func persistencyBlankRuns(t *testing.T, r goldenRun, line, path, block, dir string) {
	base, _ := filepath.Rel(dir, path)
	child := line + "_persistency.yaml"
	key := block + ".premium_persistency_by_policy_year"
	outs := map[string]string{}
	for _, c := range []struct{ name, value string }{{"left out", "null"}, {"empty", "[]"}, {"one", "[1]"}, {"zero", "[0]"}} {
		v := newVariant(t)
		v.write(t, child, fmt.Sprintf("format_version: 2\nextends: %s\n%s:\n  premium_persistency_by_policy_year: %s\n", base, block, c.value))
		v.setLineKey(t, r.projection, line, "assumptions", child)
		outs[c.name] = v.run(t, r, func(o *runner.Options) { o.Lines, o.Financials, o.Sensitivities = line, "none", "" })
	}
	for _, name := range []string{"empty", "one"} {
		diff, err := treeDiff(outs["left out"], outs[name], comparison{tol: tolerance(), ignore: provenance, paths: true})
		if err != nil {
			t.Fatal(err)
		}
		check(t, "persistency blank/"+name+"/"+r.name+"/"+line, diff)
	}
	for name, want := range map[string]bool{"left out": true, "zero": false} {
		rows := readCSVFile(t, filepath.Join(outs[name], line, "aggregate_cashflows.csv"))
		col := slices.Index(rows[0], "premiums")
		if col < 0 {
			t.Fatalf("%s: no premiums column", key)
		}
		paid := false
		for _, row := range rows[1:] {
			if x, err := yamlx.ParseFinite(row[col]); err == nil && x != 0 {
				paid = true
			}
		}
		if paid != want {
			t.Errorf("%s %s: premiums paid %v, want %v", key, name, paid, want)
		}
	}
}
