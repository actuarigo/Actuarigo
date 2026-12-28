package gui

import (
	"io/fs"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Every setting of a block written part by part has the label of its row, and
// each label is the pages' own text (web/*.js).
func TestPartLabels(t *testing.T) {
	var pages strings.Builder
	if err := fs.WalkDir(webFS, "web", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !strings.HasSuffix(path, ".js") {
			return err
		}
		raw, err := fs.ReadFile(webFS, path)
		pages.Write(raw)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range assumptionFields {
		if !partKinds[f.Kind] {
			continue
		}
		for _, part := range assumptions.SettingsOf(f.Key) {
			seen++
			label := partLabel(f.Key, part)
			if label == "" {
				t.Errorf("%s.%s has no label", f.Key, part)
			} else if own := f.Kind == kindVRate && (part == "rate" || part == "floor"); !own && !strings.Contains(pages.String(), `"`+label+`"`) {
				t.Errorf("%s.%s: no page says %q", f.Key, part, label)
			}
		}
	}
	if seen < 40 {
		t.Errorf("%d settings read", seen)
	}
}

// A group with no label of its own is named by its page, the same every time.
func TestGroupLabelIsOne(t *testing.T) {
	for key, want := range map[string]string{"expenses": "Expenses inputs", "commissions": "Commissions inputs", "dividends": "Dividends inputs",
		"premium": "Premiums inputs", "account_value.contract": "Product features inputs"} {
		for range 200 {
			if got := keyLabel(key); got != want {
				t.Fatalf("%s is named %q, want %q", key, got, want)
			}
		}
	}
}
