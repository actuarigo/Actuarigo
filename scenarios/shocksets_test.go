package scenarios

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

// The fixture's shock sets load: the static ones in their declared order,
// base first unless base: false; the deterministic ones as an alias or a
// definition file relative to the snapshot (VB01_12f).
func TestShockSetsLoad(t *testing.T) {
	path, _ := filepath.Abs("../testdata/reporting/market/shock_sets.yaml")
	s, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.ShockSetNames(); !slices.Equal(got, []string{"graded", "ny7", "three", "three_no_base"}) {
		t.Fatalf("sets %v", got)
	}
	three, _ := s.ShockSet("three")
	if !slices.Equal(three.Scenarios(), []string{"rf", "s3", "s1", "s5"}) {
		t.Errorf("three: %v", three.Scenarios())
	}
	nb, _ := s.ShockSet("three_no_base")
	if !slices.Equal(nb.Scenarios(), []string{"s3", "s1", "s5"}) {
		t.Errorf("three_no_base: %v", nb.Scenarios())
	}
	g, _ := s.ShockSet("graded")
	if want := filepath.Join(filepath.Dir(path), "graded_definition.yaml"); g.Deterministic != want || !slices.Contains(s.Files, want) {
		t.Errorf("graded: %+v (files %v)", g, s.Files)
	}
	if n, _ := s.ShockSet("ny7"); n.Deterministic != "ny7" || n.Definition != "" {
		t.Errorf("ny7: %+v", n)
	}
	if _, ok := s.ShockSet("nope"); ok {
		t.Error("an unknown set is found")
	}
}

// The loader's checks: every shock and curve named exists, exactly one of
// shocks and deterministic, no set named as a curve or a shock is.
func TestShockSetsErrors(t *testing.T) {
	head := "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.03, 10y: 0.04}}\n  - {name: other, values: {1y: 0.03, 10y: 0.04}}\n" +
		"shocks:\n  - {name: up, base: rf, kind: parallel, shift: 0.01}\n  - {name: o_up, base: other, kind: parallel, shift: 0.01}\nshock_sets:\n"
	for _, tc := range []struct{ name, sets, want string }{
		{"unknown shock", "  a: {curve: rf, shocks: [up, sideways]}\n", `shock_sets.a: shocks: no shock "sideways"`},
		{"unknown curve", "  a: {curve: flat, shocks: [up]}\n", `shock_sets.a: curve: no curve "flat"`},
		{"shock on another curve", "  a: {curve: rf, shocks: [o_up]}\n", "o_up shocks curve other, not the set's curve rf"},
		{"both forms", "  a: {curve: rf, shocks: [up], deterministic: ny7}\n", "shock_sets.a: give either shocks or deterministic, not both"},
		{"neither form", "  a: {curve: rf}\n", `shock_sets.a: missing required key "shocks"`},
		{"collides with a curve", "  rf: {curve: rf, shocks: [up]}\n", `shock_sets.rf: the name "rf" is also a curve's`},
		{"collides with a shock", "  up: {curve: rf, shocks: [up]}\n", `shock_sets.up: the name "up" is also a shock's`},
		{"reserved name", "  shocks: {curve: rf, shocks: [up]}\n", `shock_sets.shocks: "shocks" is reserved`},
		{"listed twice", "  a: {curve: rf, shocks: [up, up]}\n", "shock_sets.a: shocks: up is listed twice"},
		{"base on a deterministic set", "  a: {curve: rf, deterministic: ny7, base: true}\n", "shock_sets.a: base is for a set of shocks"},
		{"definition on a file", "  a: {curve: rf, deterministic: mine.yaml, definition: other.yaml}\n", "shock_sets.a: definition is for deterministic: ny7 or bma_sba"},
		{"unknown key", "  a: {curve: rf, shocks: [up], weight: 1}\n", "weight"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "market.yaml")
			if err := os.WriteFile(p, []byte(head+tc.sets), 0o644); err != nil {
				t.Fatal(err)
			}
			_, err := LoadSnapshot(p)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("got %v, want %q", err, tc.want)
			}
		})
	}
}

// GOES sets (US1a §4): a published file relative to the snapshot, its kind;
// the US series' reserved names each a GOES set of its kind.
func TestGOESShockSets(t *testing.T) {
	path, _ := filepath.Abs("../testdata/reporting/market/goes_sets.yaml")
	s, err := LoadSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	dr, _ := s.ShockSet("vm20_deterministic")
	want, _ := filepath.Abs("../testdata/generate/goes_exclusion_test_20261130.csv")
	if dr.GOESFile != want || dr.GOESSet != "scenario_12" || dr.Curve != "" || !slices.Contains(s.Files, want) {
		t.Errorf("vm20_deterministic: %+v (files %v)", dr, s.Files)
	}
	head := "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.03, 10y: 0.04}}\nshock_sets:\n"
	for _, tc := range []struct{ name, sets, want string }{
		{"reserved for GOES", "  vm20_exclusion: {curve: rf, deterministic: ny7}\n", `"vm20_exclusion" is kept for the GOES exclusion_test set`},
		{"reserved kind", "  vm20_deterministic: {goes: {file: a.csv, set: exclusion_test}}\n", `"vm20_deterministic" is kept for the GOES scenario_12 set`},
		{"a curve", "  a: {curve: rf, goes: {file: a.csv, set: stochastic}}\n", "curve is not for a GOES set"},
		{"with shocks", "  a: {goes: {file: a.csv, set: stochastic}, deterministic: ny7}\n", "give goes alone"},
		{"unknown set", "  a: {goes: {file: a.csv, set: random}}\n", "set"},
		{"a start date that is no date", "  a: {goes: {file: a.csv, start_date: 31/10/2026}}\n", `goes: start_date "31/10/2026" must be a date YYYY-MM-DD`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "m.yaml")
			os.WriteFile(p, []byte(head+tc.sets), 0o644)
			if _, err := LoadSnapshot(p); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// Blanks: a reserved name alone, or goes: without a set, takes the name's
// kind (else stochastic); a blank file is a set with no file behind it.
func TestGOESShockSetBlanks(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.yaml")
	os.WriteFile(p, []byte("format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.03}}\nshock_sets:\n"+
		"  vm20_exclusion: {}\n  vm20_deterministic: {goes: {file: ex.csv}}\n  mine: {goes: {}}\n  dated: {goes: {start_date: 2026-10-31}}\n  undated: {goes: {start_date: }}\n"), 0o644)
	s, err := LoadSnapshot(p)
	if err != nil {
		t.Fatalf("blanks are refused: %v", err)
	}
	for name, want := range map[string]ShockSet{
		"vm20_exclusion":     {Name: "vm20_exclusion", GOES: true, GOESSet: "exclusion_test"},
		"vm20_deterministic": {Name: "vm20_deterministic", GOES: true, GOESSet: "scenario_12", GOESFile: filepath.Join(filepath.Dir(p), "ex.csv")},
		"mine":               {Name: "mine", GOES: true, GOESSet: "stochastic"},
		// A typed start date (OT1e); blank: the date in the file's name.
		"dated":   {Name: "dated", GOES: true, GOESSet: "stochastic", GOESStart: time.Date(2026, 10, 31, 0, 0, 0, 0, time.UTC)},
		"undated": {Name: "undated", GOES: true, GOESSet: "stochastic"},
	} {
		if got, _ := s.ShockSet(name); got == nil || !reflect.DeepEqual(*got, want) {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
}

// A scenario file set (EF1c): the description file relative to the
// snapshot, alone; the description and the data file it names are the
// snapshot's files, and a description that is not there is not the
// snapshot's error. A blank file is no set.
func TestFileShockSets(t *testing.T) {
	dir := t.TempDir()
	head := "format_version: 1\nvaluation_date: 2026-01-31\ncurves:\n  - {name: rf, values: {1y: 0.03, 10y: 0.04}}\nshock_sets:\n"
	os.MkdirAll(filepath.Join(dir, "scn"), 0o755)
	os.WriteFile(filepath.Join(dir, "scn/given.yaml"), []byte("file: {path: data/given.csv}\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 1y, column: 1y}\n"), 0o644)
	p := filepath.Join(dir, "m.yaml")
	os.WriteFile(p, []byte(head+"  nine: {file: scn/given.yaml}\n  later: {file: scn/not_there.yaml}\n  none: {file: \"\"}\n"), 0o644)
	s, err := LoadSnapshot(p)
	if err != nil {
		t.Fatal(err)
	}
	layout, data := filepath.Join(dir, "scn/given.yaml"), filepath.Join(dir, "scn/data/given.csv")
	if got, _ := s.ShockSet("nine"); got == nil || !reflect.DeepEqual(*got, ShockSet{Name: "nine", File: layout}) {
		t.Errorf("nine: %+v", got)
	}
	for _, f := range []string{layout, data, filepath.Join(dir, "scn/not_there.yaml")} {
		if !slices.Contains(s.Files, f) {
			t.Errorf("the snapshot's files %v lack %s", s.Files, f)
		}
	}
	if _, ok := s.ShockSet("none"); ok || len(s.ShockSets) != 2 {
		t.Errorf("a blank file is a set: %+v", s.ShockSets)
	}
	for _, tc := range []struct{ name, sets, want string }{
		{"a curve", "  a: {curve: rf, file: a.yaml}\n", "give file alone"},
		{"with shocks", "  a: {file: a.yaml, deterministic: bma_sba}\n", "give file alone"},
		{"with goes", "  a: {file: a.yaml, goes: {file: a.csv}}\n", "give file alone"},
		{"reserved for GOES", "  vm20_stochastic: {file: a.yaml}\n", `"vm20_stochastic" is kept for the GOES stochastic set`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := filepath.Join(t.TempDir(), "m.yaml")
			os.WriteFile(p, []byte(head+tc.sets), 0o644)
			if _, err := LoadSnapshot(p); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want %q", err, tc.want)
			}
		})
	}
}

// Two shock sets whose names would share a close's result files are
// refused: shock_sets is a map, so no name is there twice, but two may
// become one file name.
func TestShockSetNamesShareFiles(t *testing.T) {
	path := ""
	load := func(a, b string) error {
		path = filepath.Join(t.TempDir(), "market.yaml")
		body := "format_version: 1\nvaluation_date: 2026-01-31\ncurves: [{name: rf, source: test, values: {1y: 0.04, 10y: 0.04}}]\nshock_sets:\n" +
			"  \"" + a + "\": {curve: rf, deterministic: ny7}\n  \"" + b + "\": {curve: rf, deterministic: ny7}\n"
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := LoadSnapshot(path)
		return err
	}
	for _, p := range [][2]string{{"s1", "s2"}, {"up", "UP"}} { // names are case sensitive
		if err := load(p[0], p[1]); err != nil {
			t.Error(err)
		}
	}
	for _, p := range [][2]string{{"a/1", "a__1"}, {"a=1", "a-1"}} {
		if err := load(p[0], p[1]); err == nil || !strings.Contains(err.Error(), "would share result files") {
			t.Errorf("%v: %v", p, err)
		}
		// A signed close's copy is read as that close read it.
		if s, err := LoadSnapshotAsRun(path); err != nil || len(s.ShockSets) != 2 {
			t.Errorf("%v, a past close's copy: %v", p, err)
		}
	}
}
