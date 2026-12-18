package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

// notOpenedByGUITests are model files under testdata/ that another file
// extends and that set a date, which no GUI test opens, with why.
var notOpenedByGUITests = map[string]string{
	// The runner's scenario tests run it named directly (its own leaf,
	// its dates read) and through projection_three_scenarios.yaml, which
	// sets its own dates.
	"testdata/run_scenarios/projection.yaml": "the runner's scenario tests; named directly, its own leaf",
}

// TestModelFilesHoldNoDates: a projection's dates are its own (PJ1a). No
// model's file (the file holding lines_of_business that another file
// extends) under testdata/ or examples/ sets a date (projection.DateKeys),
// but those notOpenedByGUITests names.
func TestModelFilesHoldNoDates(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	top := func(p string) map[string]any {
		raw, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		var m map[string]any
		if yaml.Unmarshal(raw, &m) != nil {
			return nil
		}
		return m
	}
	seen := map[string]bool{}
	for _, dir := range []string{"testdata", "examples"} {
		filepath.WalkDir(filepath.Join(root, dir), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
				return nil
			}
			ext, _ := top(p)["extends"].(string)
			// Every file of its chain past itself.
			for from, hops := p, 0; strings.TrimSpace(ext) != "" && hops < 8; hops++ {
				base := filepath.Clean(filepath.Join(filepath.Dir(from), strings.TrimSpace(ext)))
				m := top(base)
				if m == nil {
					break
				}
				rel, _ := filepath.Rel(root, base)
				rel = filepath.ToSlash(rel)
				if _, isModel := m["lines_of_business"]; isModel && !seen[rel] {
					seen[rel] = true
					var set []string
					for _, k := range projection.DateKeys {
						if _, ok := m[k]; ok {
							set = append(set, k)
						}
					}
					if _, ok := notOpenedByGUITests[rel]; len(set) > 0 && !ok {
						r, _ := filepath.Rel(root, p)
						t.Errorf("%s, the model %s extends, sets %s: a projection's dates are its own, in its own file", rel, filepath.ToSlash(r), strings.Join(set, ", "))
					}
				}
				from, ext = base, ""
				ext, _ = m["extends"].(string)
			}
			return nil
		})
	}
	for rel := range notOpenedByGUITests {
		if !seen[rel] {
			t.Errorf("notOpenedByGUITests names %s, which no file under testdata/ or examples/ extends: take it off", rel)
		}
	}
}
