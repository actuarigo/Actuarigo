package rungraph

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func timedPathFixture() *NodeOutput {
	monthly := make([]float64, 19)
	monthly[0], monthly[12] = -10, -4
	return &NodeOutput{Scalars: []Scalar{{Name: "bel", Value: -10}}, Path: []float64{-10, -4, 0}, PathMonths: []int{0, 12, 18}, MonthlyPath: monthly}
}
func TestTimedPathNativeRoundTrip(t *testing.T) {
	dir := t.TempDir()
	id := "fixture/value/entity=owner"
	out := timedPathFixture()
	if err := WriteOutput(dir, id, out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, FileName(id), "path.csv"))
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "month,value\n0,-10\n12,-4\n18,0\n" {
		t.Fatalf("incorrect native times: %s", raw)
	}
	evidence, err := ReadPathEvidence(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(evidence.Values, out.Path) || !reflect.DeepEqual(evidence.Months, out.PathMonths) {
		t.Fatal(evidence)
	}
	scalar, err := ReadScalars(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(scalar.MonthlyPath, out.MonthlyPath) || !reflect.DeepEqual(scalar.PathMonths, out.PathMonths) || scalar.Scalars[0].Value != -10 {
		t.Fatal(scalar)
	}
	if err := ValidatePathEvidence(evidence.Values, evidence.Months, scalar.MonthlyPath, scalar.PathNotComputed); err != nil {
		t.Fatal(err)
	}
	values, err := ReadPath(dir, id)
	if err != nil || !reflect.DeepEqual(values, out.Path) {
		t.Fatalf("values wrapper: %v %v", values, err)
	}
	// Both artifacts remain individually finite after this change; their
	// disagreement must still be rejected rather than trusted as coverage.
	if err := os.WriteFile(filepath.Join(dir, FileName(id), "path.csv"), []byte(strings.Replace(string(raw), "12,-4", "12,-5", 1)), 0644); err != nil {
		t.Fatal(err)
	}
	tampered, err := ReadPathEvidence(dir, id)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePathEvidence(tampered.Values, tampered.Months, scalar.MonthlyPath, scalar.PathNotComputed); err == nil {
		t.Fatal("accepted finite native path contradicting signed monthly evidence")
	}
	// The compatibility case writes exactly the old sparse annual part and
	// omits every new metadata field, including a genuine calculated zero.
	legacy := &NodeOutput{Path: []float64{-10, 0}, Scalars: []Scalar{{Name: "value", Value: 0}}}
	if err := WriteOutput(dir, id, legacy); err != nil {
		t.Fatal(err)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, FileName(id), "path.csv"))
	if string(raw) != "year,value\n0,-10\n1,0\n" {
		t.Fatalf("legacy bytes changed: %s", raw)
	}
	raw, _ = os.ReadFile(filepath.Join(dir, FileName(id)+".scalars.yaml"))
	for _, key := range []string{"path_months:", "monthly_path:", "path_not_computed:", "run_off_terminals:"} {
		if strings.Contains(string(raw), key) {
			t.Fatalf("legacy metadata changed: %s", raw)
		}
	}
	// Missing temporal coverage must not hide the independently computed BEL.
	unavailable := &NodeOutput{Scalars: []Scalar{{Name: "bel", Value: -10}}, PathNotComputed: "monthly coverage unavailable"}
	if err := WriteOutput(dir, id, unavailable); err != nil {
		t.Fatal(err)
	}
	scalar, err = ReadScalars(dir, id)
	if err != nil || scalar.NotComputed != "" || scalar.PathNotComputed != unavailable.PathNotComputed || scalar.Scalars[0].Value != -10 {
		t.Fatalf("scalar hidden by path status: %+v %v", scalar, err)
	}
	if _, err = ReadPath(dir, id); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("unavailable path retained stale values: %v", err)
	}
}
func TestTimedPathRejectsContradictoryCoverage(t *testing.T) {
	cases := map[string]func(*NodeOutput){
		"missing coverage":      func(o *NodeOutput) { o.MonthlyPath = nil },
		"unmatched grid":        func(o *NodeOutput) { o.PathMonths = []int{0, 12, 17} },
		"nonannual middle":      func(o *NodeOutput) { o.PathMonths = []int{0, 11, 18} },
		"different value":       func(o *NodeOutput) { o.MonthlyPath[12] = -5 },
		"nonfinite":             func(o *NodeOutput) { o.MonthlyPath[1] = math.NaN() },
		"unavailable with data": func(o *NodeOutput) { o.PathNotComputed = "unavailable" },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			o := timedPathFixture()
			mutate(o)
			if err := WriteOutput(t.TempDir(), "fixture/value", o); err == nil {
				t.Fatal("contradictory evidence accepted")
			}
		})
	}
}

func TestNativeRunOffTerminalProof(t *testing.T) {
	for _, endpoint := range []float64{-0.00003, 0.00003} {
		out := timedPathFixture()
		out.Path[2], out.MonthlyPath[18] = endpoint, endpoint
		out.RunOffTerminals = []RunOffTerminal{{Month: 18, CoveredThroughMonth: 24, Value: endpoint, Tolerance: 0.0001, Source: "actual final solve: block=deal"}}
		dir := t.TempDir()
		if err := WriteOutput(dir, "fixture/value", out); err != nil {
			t.Fatal(err)
		}
		saved, err := ReadScalars(dir, "fixture/value")
		if err != nil {
			t.Fatal(err)
		}
		path, err := ReadPathEvidence(dir, "fixture/value")
		if err != nil || path.Values[2] != endpoint || saved.MonthlyPath[18] != endpoint || !reflect.DeepEqual(saved.RunOffTerminals, out.RunOffTerminals) {
			t.Fatalf("raw endpoint/proof changed: %+v %+v %v", path, saved, err)
		}
		out.RunOffTerminals[0].Tolerance = 0.000001
		if err := WriteOutput(dir, "fixture/value", out); err == nil {
			t.Fatal("endpoint outside retained solve tolerance accepted")
		}
	}
	out := timedPathFixture()
	out.RunOffTerminals = []RunOffTerminal{{Month: 18, CoveredThroughMonth: 24, Value: 0.00003, Tolerance: 0.0001, Source: "actual final solve"}}
	if err := WriteOutput(t.TempDir(), "fixture/value", out); err == nil {
		t.Fatal("proof contradicting raw endpoint accepted")
	}
	out.RunOffTerminals[0].Value = 0
	out.RunOffTerminals = append(out.RunOffTerminals, out.RunOffTerminals[0])
	if err := WriteOutput(t.TempDir(), "fixture/value", out); err == nil {
		t.Fatal("duplicate producer proof accepted")
	}
}
