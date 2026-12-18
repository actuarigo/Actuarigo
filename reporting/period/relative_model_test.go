package period

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// A close with a prior runs when the model is named relative to the
// working folder (period new -model projection.yaml, from the model's
// folder): the prior close's carried groups.csv is an input beside the
// model's own, and the two must share a folder.
func TestCarriedGroupsRelativeModel(t *testing.T) {
	m, _, dir := chain(t)
	t.Chdir(dir)
	m.Projection = "projection.yaml"
	m.Files = map[string][]string{"market": {filepath.Join("market", "snapshot.yaml")}}
	set, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	f := open(t, setup, m)
	if filepath.IsAbs(f.Dir) {
		t.Fatalf("the fixture needs a relative closes folder, got %s", f.Dir)
	}
	d1, d2 := "2025-12-31", "2026-03-31"
	run(t, newPeriod(t, f, m, d1, ""))
	sign(t, f, d1)
	run(t, newPeriod(t, f, m, d2, d1))
	sign(t, f, d2)
}
