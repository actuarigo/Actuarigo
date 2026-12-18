package rungraph

import (
	"math"
	"os"
	"path/filepath"
	"testing"
)

// Rows 9 and 14 (IV_source_minus_one.md): a close's node whose scalar or
// scenario value is not a finite number is refused naming the node in
// words, its scenario and the scalar or column, and the notes it holds that
// name a curve or a rate; nothing is written.
func TestWriteOutputNamesNonFinite(t *testing.T) {
	for _, c := range []struct {
		name, id string
		out      NodeOutput
		want     string
	}{
		{"row 9: an EBS BEL", "ebs/bel_sa/block=bm_fia", NodeOutput{Scalars: []Scalar{{Name: "bel_sa", Level: "block", Owner: "bm_fia", Value: math.NaN()}}},
			"ebs › bel_sa › bm_fia (node ebs/bel_sa/block=bm_fia): scalar bel_sa of bm_fia = NaN is not a finite number"},
		{"row 14: a VM-20 NPR", "us_stat/vm20.npr/unit=us_term/term", NodeOutput{Scalars: []Scalar{{Name: "vm20.npr", Level: "line", Owner: "us_term", Value: math.Inf(1), Scenario: 3}},
			Notes: []string{"Solve: on · 7 iterations", "discount curve rf, 5-year rate 0.04"}},
			"us_stat › vm20.npr › us_term › term (node us_stat/vm20.npr/unit=us_term/term): scalar vm20.npr of us_term, scenario 3 = +Inf is not a finite number; it read discount curve rf, 5-year rate 0.04"},
		{"a scenario's column", "ebs/sba/block=b1", NodeOutput{SuccessfulNoScalar: true, Scenarios: &ScenarioTable{Columns: []string{"bel", "assets"},
			Rows: []ScenarioRow{{Scenario: 1, Values: []float64{1, 2}}, {Scenario: 2, Name: "down", Values: []float64{1, math.NaN()}}}}},
			"ebs › sba › b1 (node ebs/sba/block=b1): scenario 2 (down), column assets = NaN is not a finite number"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			err := WriteOutput(dir, c.id, &c.out)
			if err == nil || err.Error() != c.want {
				t.Errorf("error %v\nwant %s", err, c.want)
			}
			if ents, _ := os.ReadDir(dir); len(ents) != 0 {
				t.Errorf("written: %v", ents)
			}
			if _, err := os.Stat(filepath.Join(dir, FileName(c.id)+scalarsSuffix)); err == nil {
				t.Error("the scalars file is written")
			}
		})
	}
}
