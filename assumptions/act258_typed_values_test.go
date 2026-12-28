package assumptions

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-258: a value a field cannot take (a fraction where a whole number is
// needed, a number where only a table file is read) is a yamlx.ValueError,
// found behind the loader's words, so a GUI save that sets it is refused at
// its field like a value outside its range. The loader's message is the one
// it gave before. What a field can take (a whole number in any numeric
// form, a table file's name even of a file not there yet, a flat
// improvement rate) loads, or fails without a ValueError, as before.

// act258Copy copies the top-level fixtures to a temporary testdata folder
// with the repository's tables beside it, and returns the copy of name,
// its text changed from old to new (each must be there once).
func act258Copy(t *testing.T, name string, edits ...string) string {
	t.Helper()
	root := t.TempDir()
	td := filepath.Join(root, "testdata")
	if err := os.MkdirAll(td, 0o755); err != nil {
		t.Fatal(err)
	}
	des, err := os.ReadDir("../testdata")
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range des {
		if de.IsDir() {
			continue
		}
		raw, err := os.ReadFile(filepath.Join("../testdata", de.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(td, de.Name()), raw, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	tables, _ := filepath.Abs("../tables")
	if err := os.Symlink(tables, filepath.Join(root, "tables")); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(td, name)
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for i := 0; i+1 < len(edits); i += 2 {
		if strings.Count(text, edits[i]) != 1 {
			t.Fatalf("%s: %q is not there once", name, edits[i])
		}
		text = strings.Replace(text, edits[i], edits[i+1], 1)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const (
	act258IULStop = "  premium_stop_age: 95\n"
	act258FDAImp  = "  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012}\n"
)

func TestTypedValueErrors(t *testing.T) {
	for _, c := range []struct {
		name, file, old, new string
		key, words           string // the ValueError's key; the loader's words, as before
	}{
		{"stop age, one value", "liability_assumptions_iul.yaml", act258IULStop, "  premium_stop_age: 0.0123\n",
			"indexed_universal_life.premium_stop_age", "indexed_universal_life.premium_stop_age = 0.0123 must be a whole number"},
		{"stop age, rules", "liability_assumptions_iul.yaml", act258IULStop,
			"  premium_stop_age: [{sex: female, issue_age: [40, 59], value: 0.0123}, {sex: male, value: 0.0456}, {value: 95}]\n",
			"indexed_universal_life.premium_stop_age", "indexed_universal_life.premium_stop_age = 0.0123 must be a whole number"},
		{"improvement scale, a number", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: {scale: 0.0123, type: generational, base_year: 2012}\n",
			"improvement scale", "improvement scale 0.0123: give a table file"},
		{"improvement scale, rules", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: [{sex: female, value: {scale: 0.0123, type: generational, base_year: 2012}}, {sex: male, value: {scale: 0.0456, type: generational, base_year: 2012}}, {value: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012}}]\n",
			"improvement scale", "improvement scale 0.0123: give a table file"},
		{"improvement years", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012, years: 2.5}\n",
			"years", "years 2.5 is not a whole number of years"},
		{"maturity age", "liability_assumptions_iul.yaml", "  maturity_age: 121\n", "  maturity_age: 120.5\n",
			"indexed_universal_life.maturity_age", "indexed_universal_life.maturity_age = 120.5 must be a whole number"},
		{"a policy's maturity age", "liability_assumptions_fda.yaml", act258FDAImp, act258FDAImp + "maturity_age: 90.5\n",
			"maturity_age", "maturity_age = 90.5 must be a whole age from 1 to 150 (or 0 for none)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadFixture(t, act258Copy(t, c.file, c.old, c.new))
			if err == nil {
				t.Fatal("loaded")
			}
			if !strings.Contains(err.Error(), c.words) {
				t.Errorf("the loader's words changed: %v", err)
			}
			var keys []string
			for _, ve := range yamlx.ValueErrors(err) {
				keys = append(keys, ve.Key)
			}
			if !strings.Contains(strings.Join(keys, "\n"), c.key) {
				t.Errorf("no ValueError at %s: %v (keys %v)", c.key, err, keys)
			}
			found := false
			for _, m := range yamlx.ValueMessages(err) {
				found = found || strings.Contains(m, c.words)
			}
			if !found {
				t.Errorf("ValueMessages %q do not hold %q", yamlx.ValueMessages(err), c.words)
			}
			var ve *yamlx.ValueError
			if !errors.As(err, &ve) {
				t.Error("errors.As finds no ValueError")
			}
		})
	}
}

// What the fields can take is unchanged: it loads, or (a table file not
// there yet) fails as before, with no ValueError.
func TestTypedValuesStillAccepted(t *testing.T) {
	for _, c := range []struct {
		name, file, old, new string
		loads                bool
	}{
		{"stop age 95.0", "liability_assumptions_iul.yaml", act258IULStop, "  premium_stop_age: 95.0\n", true},
		{"stop age 9.5e1", "liability_assumptions_iul.yaml", act258IULStop, "  premium_stop_age: 9.5e1\n", true},
		{"stop age rules, whole", "liability_assumptions_iul.yaml", act258IULStop,
			"  premium_stop_age: [{sex: female, issue_age: [40, 59], value: 85}, {sex: male, value: 90.0}, {value: 95}]\n", true},
		{"stop age blank", "liability_assumptions_iul.yaml", act258IULStop, "", true},
		{"improvement flat rate", "liability_assumptions_fda.yaml", act258FDAImp, "  improvement: {rate: 0.01, type: generational, base_year: 2012}\n", true},
		{"improvement scale rules, tables", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: [{sex: female, value: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012}}, {value: {rate: 0.01, type: generational, base_year: 2012}}]\n", true},
		{"improvement scale, a file to come", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: {scale: scale_to_come.csv, type: generational, base_year: 2012}\n", false},
		{"improvement years whole", "liability_assumptions_fda.yaml", act258FDAImp,
			"  improvement: {scale: ../tables/USA_Improvements/scale_g2_anb.csv, type: generational, base_year: 2012, years: 20.0}\n", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, err := loadFixture(t, act258Copy(t, c.file, c.old, c.new))
			if c.loads && err != nil {
				t.Fatalf("does not load: %v", err)
			}
			if !c.loads && err == nil {
				t.Fatal("loads")
			}
			if ves := yamlx.ValueErrors(err); len(ves) > 0 {
				t.Errorf("a ValueError: %v", ves[0])
			}
		})
	}
}
