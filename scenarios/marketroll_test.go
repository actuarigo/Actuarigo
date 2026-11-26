package scenarios

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// The rolled snapshot (VB01_12b) reads back as a snapshot whose curves are
// RollForward of the prior's, to the bit, at every month term; a
// Smith-Wilson curve rolls through its convergence point; the parameters
// and shocks are kept.
func TestRolledSnapshot(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "snap.yaml")
	body := `format_version: 1
valuation_date: 2026-01-31
curves:
  - {name: up, source: test, values: {1y: 0.02, 5y: 0.03, 10y: 0.04}}
  - name: sw
    values: {1y: 0.02, 5y: 0.03, 10y: 0.035, 20y: 0.04}
    extrapolation: {method: smith_wilson, last_liquid_point: 10y, ultimate_forward_rate: 0.036, convergence_point: 40y, convergence_tolerance: 0.0001}
parameters:
  - {name: spread, value: 0.0025, unit: rate}
shocks:
  - {name: up100, base: up, kind: parallel, shift: 0.01}
`
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSnapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	date := time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)
	out, err := RolledSnapshot(s, 3, date)
	if err != nil {
		t.Fatal(err)
	}
	again, err := RolledSnapshot(s, 3, date)
	if err != nil || string(again) != string(out) {
		t.Fatalf("not deterministic: %v", err)
	}
	dst := filepath.Join(dir, "rolled.yaml")
	if err := os.WriteFile(dst, out, 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := LoadSnapshot(dst)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !r.ValuationDate.Equal(date) {
		t.Errorf("valuation_date %v", r.ValuationDate)
	}
	for i, name := range []string{"up", "sw"} {
		want, err := RolledSpots(&s.Curves[i], 3)
		if err != nil {
			t.Fatal(err)
		}
		c, err := r.Curve(name)
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.Spots()
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != len(want) {
			t.Fatalf("%s: %d terms, want %d", name, len(got), len(want))
		}
		for m := range want {
			if got[m] != want[m] {
				t.Errorf("%s month %d: %v, want %v", name, m, got[m], want[m])
			}
		}
	}
	if sw, _ := r.Curve("sw"); len(sw.Tenors) != 480 {
		t.Errorf("the Smith-Wilson curve rolls to %d months, want its convergence point 480", len(sw.Tenors))
	}
	// RolledSpots is RollForward of the curve's spots.
	spots, _ := s.Curves[0].Spots()
	rf := RollForward(spots, 3)
	if rs, _ := RolledSpots(&s.Curves[0], 3); rs[60] != rf[60] {
		t.Errorf("rolled 5y %v, RollForward %v", rs[60], rf[60])
	}
	if len(r.Parameters) != 1 || r.Parameters[0].Value != 0.0025 || len(r.Shocks) != 1 || r.Shocks[0].Base != "up" {
		t.Errorf("parameters %+v shocks %+v", r.Parameters, r.Shocks)
	}
	if _, err := RolledSnapshot(s, 3, time.Date(2026, 4, 15, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("a date not at a month end is accepted")
	}
}

// ReadSetHeader reads what WriteScenarioSet wrote, and nothing else.
func TestReadSetHeader(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "snap.yaml")
	if err := os.WriteFile(src, []byte("format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: up, values: {1y: 0.02, 10y: 0.04}}\nshocks:\n  - {name: up100, base: up, kind: parallel, shift: 0.01}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSnapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	for _, roll := range []string{"", RollForwardMode} {
		set, err := WriteScenarioSet(s, []string{"up", "up100"}, 12, dir, SetOptions{Name: "set" + roll, Roll: roll})
		if err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(set.Layout)
		if err != nil {
			t.Fatal(err)
		}
		h, ok := ReadSetHeader(b)
		if !ok || h.Date != "2026-01-31" || len(h.Names) != 2 || h.Names[1] != "up100" || h.Roll != roll {
			t.Errorf("roll %q: %+v %v", roll, h, ok)
		}
	}
	if _, ok := ReadSetHeader([]byte("name: x\nfile: {path: x.csv}\n")); ok {
		t.Error("a user's scenario file reads as a set")
	}
}

func TestRolledSnapshotKeepsShockSets(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "market.yaml")
	body := `format_version: 1
valuation_date: 2026-01-31
curves:
  - {name: rf, values: {1y: 0.02, 5y: 0.035, 10y: 0.04}}
shocks:
  - {name: up, base: rf, kind: parallel, shift: 0.01}
  - {name: down, base: rf, kind: parallel, shift: -0.01}
shock_sets:
  static: {curve: rf, shocks: [down, up], base: true}
  sba: {curve: rf, deterministic: bma_sba}
  specified: {curve: rf, deterministic: ny7, definition: defs/custom.yaml}
  custom: {curve: rf, deterministic: defs/custom.yaml}
  vm20_exclusion: {goes: {file: goes/exclusion.csv, set: exclusion_test}}
  dated: {goes: {file: goes/stochastic.csv, start_date: 2026-10-31}}
  vm20_stochastic: {}
  given: {file: scn/given.yaml}
`
	if err := os.WriteFile(src, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	s, err := LoadSnapshot(src)
	if err != nil {
		t.Fatal(err)
	}
	rolled, err := RolledSnapshot(s, 3, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(t.TempDir(), "rolled.yaml")
	if err := os.WriteFile(dst, rolled, 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := LoadSnapshot(dst)
	if err != nil {
		t.Fatalf("%v\n%s", err, rolled)
	}
	if !reflect.DeepEqual(got.ShockSets, s.ShockSets) {
		t.Fatalf("declarations changed: got %+v want %+v", got.ShockSets, s.ShockSets)
	}
	for _, set := range got.ShockSets {
		if set.GOES || set.File != "" { // a GOES set or a scenario file starts on its own curve, never rolled
			continue
		}
		if set.Curve != "rf" {
			t.Fatal("starting curve changed")
		}
	}
	want, err := RolledSpots(&s.Curves[0], 3)
	if err != nil {
		t.Fatal(err)
	}
	spots, err := got.Curves[0].Spots()
	if err != nil || !reflect.DeepEqual(spots, want) {
		t.Fatal("shock-set source is not the actual forward-rolled curve")
	}
}

func TestRolledSnapshotWithoutSetsBytes(t *testing.T) {
	src := filepath.Join(t.TempDir(), "market.yaml")
	if e := os.WriteFile(src, []byte("format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: zero, values: {1y: 0}}\n"), 0o644); e != nil {
		t.Fatal(e)
	}
	s, e := LoadSnapshot(src)
	if e != nil {
		t.Fatal(e)
	}
	body, e := RolledSnapshot(s, 3, time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC))
	if e != nil {
		t.Fatal(e)
	}
	const old = "" +
		"# A market data snapshot rolled forward 3 months from 2026-01-31 (VB01_12b), written by actuarigo: do not edit.\n" +
		"format_version: 1\nvaluation_date: 2026-04-30\ncurves:\n  - name: \"zero\"\n    rates: {type: spot, compounding: annual}\n    values: {1m: 0, 2m: 0, 3m: 0, 4m: 0, 5m: 0, 6m: 0, 7m: 0, 8m: 0, 9m: 0, 10m: 0, 11m: 0, 12m: 0}\n"
	if string(body) != old {
		t.Fatalf("no-set bytes changed:\n%s", body)
	}
}
