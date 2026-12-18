package generate

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOccupiedGeneratorOutputs(t *testing.T) {
	for i, name := range []string{"interest layout", "interest data", "index layout", "index data", "statistics"} {
		t.Run(name, func(t *testing.T) {
			c := load(t, "airg.yaml")
			c.Months, c.Scenarios = 12, 1
			paths := []string{c.Output.Interest, csvBeside(c.Output.Interest), c.Output.Index, csvBeside(c.Output.Index), c.Output.Stats}
			occupied := paths[i]
			preserved := "a source owned by another generator"
			putGeneratorFile(t, occupied, preserved)
			_, err := Run(context.Background(), c, Options{CreateOnly: true, Progress: func(_, _ int) {
				t.Error("started generation with an occupied destination")
			}})
			assertGeneratorRefused(t, err, occupied)
			assertGeneratorFile(t, occupied, preserved)
			assertGeneratorOnlyFiles(t, filepath.Dir(occupied), occupied)
		})
	}
}

func TestGeneratorRollbackOnLateCollision(t *testing.T) {
	c := load(t, "airg.yaml")
	c.Months, c.Scenarios = 12, 1
	occupied := c.Output.Stats
	oldTempName := csvBeside(c.Output.Interest) + ".tmp"
	putGeneratorFile(t, oldTempName, "another generator's source")
	_, err := Run(context.Background(), c, Options{CreateOnly: true, Progress: func(_, _ int) {
		putGeneratorFile(t, occupied, "created while generation ran")
	}})
	assertGeneratorRefused(t, err, occupied)
	assertGeneratorFile(t, occupied, "created while generation ran")
	assertGeneratorFile(t, oldTempName, "another generator's source")
	assertGeneratorOnlyFiles(t, filepath.Dir(occupied), occupied, oldTempName)
}

func TestGeneratorRefusesOverlappingOutputNames(t *testing.T) {
	c := load(t, "airg.yaml")
	c.Months, c.Scenarios = 12, 1
	c.Output.Stats = csvBeside(c.Output.Index)
	_, err := Run(context.Background(), c, Options{CreateOnly: true})
	assertGeneratorRefused(t, err, c.Output.Stats)
	assertGeneratorOnlyFiles(t, filepath.Dir(c.Output.Stats))
}

func TestGeneratorRefusesOutputUsedAsOutputFolder(t *testing.T) {
	c := load(t, "airg.yaml")
	c.Months, c.Scenarios = 12, 1
	c.Output.Stats = filepath.Join(c.Output.Interest, "stats.csv")
	_, err := Run(context.Background(), c, Options{CreateOnly: true})
	assertGeneratorRefused(t, err, c.Output.Interest)
	assertGeneratorOnlyFiles(t, filepath.Dir(c.Output.Interest))
}

func TestGeneratorReservesItsLoadedCurvePath(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "curve.csv")
	putGeneratorFile(t, source, "tenor,rate\n1y,0.04\n")
	base := filepath.Join(dir, "settings.yaml")
	putGeneratorFile(t, base, "generator: forward\nmonths: 12\nvaluation_date: 2026-01-31\nstarting_curve: {file: curve.csv}\noutput: {interest: curve.yaml}\n")
	config := filepath.Join(dir, "generator.yaml")
	putGeneratorFile(t, config, "extends: settings.yaml\n")
	c, err := Load(config)
	if err != nil {
		t.Fatal(err)
	}
	// The generator has already read the curve. The name is still a
	// declared input, even if it disappears before a run publishes files.
	if err := os.Remove(source); err != nil {
		t.Fatal(err)
	}
	_, err = Run(context.Background(), c, Options{})
	assertGeneratorRefused(t, err, source)
	assertGeneratorOnlyFiles(t, dir, base, config)
}

func TestGeneratorCanRematerializeInternalWork(t *testing.T) {
	c := load(t, "forward.yaml")
	c.Months = 12
	opt := Options{Header: "# Stable work file.\n"}
	run(t, c, opt)
	want, err := os.ReadFile(c.Output.Interest)
	if err != nil {
		t.Fatal(err)
	}
	// Internal reporting callers may compile the same set into the
	// same keyed work folder again.
	run(t, c, opt)
	assertGeneratorFile(t, c.Output.Interest, string(want))
}

func putGeneratorFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func assertGeneratorRefused(t *testing.T, err error, path string) {
	t.Helper()
	if !errors.Is(err, fs.ErrExist) || !strings.Contains(err.Error(), filepath.Base(path)+" is already in use") {
		t.Errorf("generate: got %v, want a refusal naming %s", err, path)
	}
}

func assertGeneratorFile(t *testing.T, path, want string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != want {
		t.Errorf("%s changed: %.100s, %v", path, got, err)
	}
}

func assertGeneratorOnlyFiles(t *testing.T, dir string, paths ...string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	allowed := map[string]bool{}
	for _, path := range paths {
		allowed[filepath.Base(path)] = true
	}
	for _, e := range entries {
		if !allowed[e.Name()] {
			t.Errorf("refused generation left %s", e.Name())
		}
	}
}
