package aoc

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// Definitions survive destruction of the first materialisation. The rolled
// snapshot returns to its original relative location with the unchanged file
// blob, never a path into the discarded prior/roll work folders.
func TestRolledMarketDefinitionRematerializes(t *testing.T) {
	source := t.TempDir()
	market := "reporting/market.yaml"
	definition := "reporting/defs/custom.yaml"
	defBody := "name: synthetic\nbase: forward\ngrading: monthly\nscenarios:\n  - {number: 1, name: level, steps: []}\n"
	write(t, filepath.Join(source, definition), defBody)
	write(t, filepath.Join(source, market), `format_version: 1
valuation_date: 2026-01-31
curves:
  - {name: rf, values: {1y: 0.03, 10y: 0.04}}
shock_sets:
  named: {curve: rf, deterministic: ny7, definition: defs/custom.yaml}
  custom: {curve: rf, deterministic: defs/custom.yaml}
`)
	st, e := store.Open(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	inputs := InputSet{files: map[string]entry{}}
	for _, file := range []string{market, definition} {
		body, e := os.ReadFile(filepath.Join(source, file))
		if e != nil {
			t.Fatal(e)
		}
		h, e := put(st, body)
		if e != nil {
			t.Fatal(e)
		}
		role := period.RoleNamed
		if file == market {
			role = period.RoleInput + "market"
		}
		inputs.files[file] = entry{roles: []string{role}, hash: h}
	}
	rolledFiles := map[string]entry{}
	add := func(path string, body []byte, roles ...string) error {
		h, e := put(st, body)
		if e == nil {
			rolledFiles[path] = entry{roles: slices.Clone(roles), hash: h}
		}
		return e
	}
	output := t.TempDir()
	r := &rolled{}
	_, e = r.rollMarket(rollIn{dir: source, set: inputs, t: 3, date: time.Date(2026, 4, 30, 0, 0, 0, 0, time.UTC)}, output, add, func(string, ...any) {})
	if e != nil {
		t.Fatal(e)
	}
	if e := os.RemoveAll(source); e != nil {
		t.Fatal(e)
	}
	if e := os.RemoveAll(output); e != nil {
		t.Fatal(e)
	}
	next := t.TempDir()
	if e := inputs.over(rolledFiles).materialise(st, next); e != nil {
		t.Fatal(e)
	}
	body := ebsRead(t, filepath.Join(next, market))
	if strings.Contains(body, source) || strings.Contains(body, output) {
		t.Fatal("temporary path persisted")
	}
	snap, e := scenarios.LoadSnapshot(filepath.Join(next, market))
	if e != nil {
		t.Fatal(e)
	}
	if len(snap.ShockSets) != 2 {
		t.Fatal("lost named sets")
	}
	for _, set := range snap.ShockSets {
		path := set.Definition
		if path == "" {
			path = set.Deterministic
		}
		if got := ebsRead(t, path); got != defBody {
			t.Fatalf("definition changed: %q", got)
		}
		if path != filepath.Join(next, definition) {
			t.Fatalf("unstable definition path %s", path)
		}
	}
}
