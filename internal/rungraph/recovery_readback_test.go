package rungraph

import (
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestOptionalEarnedRecoveryNativeReadback(t *testing.T) {
	dir := t.TempDir()
	id := "fixture/solve"
	output := &NodeOutput{Scalars: []Scalar{{Name: "bel", Value: 125}}, SolverReadback: &SolverReadback{Iterations: 7, Passes: 9, CoupledProjections: 18}}
	if err := WriteOutput(dir, id, output); err != nil {
		t.Fatal(err)
	}
	legacy, err := os.ReadFile(filepath.Join(dir, FileName(id)+".scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(legacy), "recovery:") {
		t.Fatal("undeclared recovery changed native bytes", string(legacy))
	}
	decoded, err := ReadScalars(dir, id)
	if err != nil || decoded.SolverReadback.Recovery != nil {
		t.Fatalf("legacy recovery inferred: %+v %v", decoded, err)
	}
	for _, actual := range []*EarnedRecoveryReadback{{Declared: "engine-declared mode", Passes: 9, InitialPasses: 9, RawResidual: &EarnedResidualReadback{}}, {Declared: "engine-declared mode", Used: true, Passes: 21, InitialPasses: 20, RecoveryPasses: 1, RawResidual: &EarnedResidualReadback{MaximumAnnualRateDifference: 1e-9, Month: 17}}} {
		output.SolverReadback.Recovery = actual
		output.SolverReadback.Passes = actual.Passes
		if err := WriteOutput(dir, id, output); err != nil {
			t.Fatal(err)
		}
		decoded, err := ReadScalars(dir, id)
		if err != nil || !reflect.DeepEqual(decoded.SolverReadback, output.SolverReadback) {
			t.Fatalf("actual recovery evidence changed: %+v %+v %v", output.SolverReadback, decoded, err)
		}
		raw, err := os.ReadFile(filepath.Join(dir, FileName(id)+".scalars.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		if !actual.Used && (!strings.Contains(string(raw), "used: false") || !strings.Contains(string(raw), "recovery_passes: 0")) {
			t.Fatalf("declared-but-unused fact disappeared: %s", raw)
		}
	}
	output.SolverReadback = &SolverReadback{Iterations: 7, Passes: 9, CoupledProjections: 18}
	if err := WriteOutput(dir, id, output); err != nil {
		t.Fatal(err)
	}
	restored, _ := os.ReadFile(filepath.Join(dir, FileName(id)+".scalars.yaml"))
	if string(restored) != string(legacy) {
		t.Fatalf("nil declaration did not restore exact legacy bytes:\n%s\n%s", legacy, restored)
	}
}

func TestRawEarnedResidualFiniteAndOptional(t *testing.T) {
	dir := t.TempDir()
	id := "fixture/solve"
	actual := &EarnedRecoveryReadback{Declared: "engine-declared mode"}
	output := &NodeOutput{Scalars: []Scalar{{Name: "bel", Value: 125}}, SolverReadback: &SolverReadback{Recovery: actual}}
	if err := WriteOutput(dir, id, output); err != nil {
		t.Fatal(err)
	}
	saved, err := ReadScalars(dir, id)
	if err != nil || saved.SolverReadback.Recovery.RawResidual != nil {
		t.Fatalf("absent comparison inferred: %+v %v", saved, err)
	}
	actual.RawResidual = &EarnedResidualReadback{}
	if err := WriteOutput(dir, id, output); err != nil {
		t.Fatal(err)
	}
	saved, err = ReadScalars(dir, id)
	if err != nil || saved.SolverReadback.Recovery.RawResidual == nil || saved.SolverReadback.Recovery.RawResidual.Month != 0 || saved.SolverReadback.Recovery.RawResidual.MaximumAnnualRateDifference != 0 {
		t.Fatalf("known zero comparison lost: %+v %v", saved, err)
	}
	actual.RawResidual.MaximumAnnualRateDifference = math.NaN()
	if err := WriteOutput(dir, id, output); err == nil {
		t.Fatal("nonfinite actual comparison accepted")
	}
	raw, err := os.ReadFile(filepath.Join(dir, FileName(id)+".scalars.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	mutated := strings.Replace(string(raw), "maximum_annual_rate_difference: 0", "maximum_annual_rate_difference: -1", 1)
	if mutated == string(raw) {
		t.Fatal("test did not locate retained raw comparison")
	}
	if err := os.WriteFile(filepath.Join(dir, FileName(id)+".scalars.yaml"), []byte(mutated), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadScalars(dir, id); err == nil {
		t.Fatal("tampered negative maximum comparison accepted")
	}
}
