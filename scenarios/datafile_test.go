package scenarios

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A scenario CSV given as its layout is refused in plain words, by its
// name or by its first line, with none of the file in the message; a
// broken layout's decoder error is one line, without the source excerpt.
func TestLoadersRefuseDataFile(t *testing.T) {
	dir := t.TempDir()
	csv := "scenario,time,3m,1y,5y,10y,30y\n1,0,0.0400,0.0420,0.0450,0.0480,0.0500\n"
	write := func(name, text string) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	byName := write("rates.csv", csv)
	byText := write("rates.dat", csv)
	for _, p := range []string{byName, byText} {
		_, err := LoadInterestRates(p)
		if err == nil || !strings.HasPrefix(err.Error(), filepath.Base(p)+" is a scenario data file, not its description.") || strings.Contains(err.Error(), "0.0400") || strings.Contains(err.Error(), "\n") {
			t.Errorf("interest, %s: %v", filepath.Base(p), err)
		}
		_, err = LoadIndexLevels(p)
		if err == nil || !strings.Contains(err.Error(), "is a scenario data file") || !strings.HasSuffix(err.Error(), "points at it.") || strings.Contains(err.Error(), "0.0400") {
			t.Errorf("index, %s: %v", filepath.Base(p), err)
		}
	}
	broken := write("broken.yaml", "name: x\nfile: [\n  path: rates.csv\ntenors: {\n")
	unknown := write("unknown.yaml", "file:\n  path: rates.csv\n  bad: 2\nscenario: {column: scenario}\ntime: {column: time}\ntenors:\n  - {tenor: 3m, column: 3m}\n")
	for _, p := range []string{broken, unknown} {
		for _, load := range []func(string) error{
			func(p string) error { _, err := LoadInterestRates(p); return err },
			func(p string) error { _, err := LoadIndexLevels(p); return err },
		} {
			err := load(p)
			if err == nil || strings.Contains(err.Error(), "\n") || strings.Contains(err.Error(), " | ") {
				t.Errorf("%s: want one line, got %q", filepath.Base(p), err)
			}
		}
	}
	if _, err := LoadInterestRates(unknown); err == nil || !strings.Contains(err.Error(), `line 3: unknown field "bad"`) {
		t.Errorf("unknown key's reason: %v", err)
	}
	// A layout still loads.
	if _, err := LoadInterestRates("../testdata/interest_scenarios.yaml"); err != nil {
		t.Error(err)
	}
}

func TestLooksLikeData(t *testing.T) {
	for text, want := range map[string]bool{
		"scenario,time,3m\n1,0,0.04\n": true,
		"\uFEFFa;b;c\n":                true,
		"a\tb\tc\n":                    true,
		"# comment\nname: x, y, z\n":   false,
		"[1, 2, 3]\n":                  false,
		"- a,b,c\n":                    false,
		"file:\n  path: x.csv\n":       false,
		"scenario,time\n":              false,
		"":                             false,
	} {
		if got := LooksLikeData([]byte(text)); got != want {
			t.Errorf("LooksLikeData(%q) = %v", text, got)
		}
	}
}
