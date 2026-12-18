package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateCLIProtectsOccupiedDestinations(t *testing.T) {
	const start = "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\n"
	const values = "starting_curve: {values: {1y: 0.04}}\n"
	for _, tc := range []struct {
		name, settings, output, occupied, before, unwritten string
	}{
		{"other settings", values, "other.yaml", "other.yaml", start + values + "output: {interest: its_own_set.yaml}\n", "other.csv"},
		{"source curve", "starting_curve: {file: rates.csv}\n", "rates.yaml", "rates.csv", "tenor,rate\n1y,0.04\n", "rates.yaml"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, tc.occupied)
			if err := os.WriteFile(path, []byte(tc.before), 0o644); err != nil {
				t.Fatal(err)
			}
			config := start + tc.settings + "output: {interest: " + tc.output + "}\n"
			if err := os.WriteFile(filepath.Join(dir, "generate.yaml"), []byte(config), 0o644); err != nil {
				t.Fatal(err)
			}
			out, code := xl1bRun(t, dir, "generate", "-config", "generate.yaml")
			if code == 0 || !strings.Contains(out, tc.occupied+" is already in use") {
				t.Errorf("generate returned %d, want a refusal naming the occupied file:\n%s", code, out)
			}
			if after, err := os.ReadFile(path); err != nil || string(after) != tc.before {
				t.Errorf("generate changed the occupied file: %s, %v", after, err)
			}
			if _, err := os.Stat(filepath.Join(dir, tc.unwritten)); !os.IsNotExist(err) {
				t.Errorf("refused generation wrote %s: %v", tc.unwritten, err)
			}
		})
	}
}
