package gui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting"
)

// The keys a valuation's page may save (valuationFileKeys, read by
// patchSetupText in reporting.go) and the keys the valuation file's loader
// reads (reporting.LoadSetup, its shape reporting.ValuationFileShape, and the
// format version and extends every file takes) are the same set: a key the
// loader gains can be saved from a page, and a key the page saves loads.
func TestValuationPageSavesTheLoadersKeys(t *testing.T) {
	loads := func(text string) error {
		path := filepath.Join(t.TempDir(), "valuation.yaml")
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := reporting.LoadSetup(path, "v")
		return err
	}
	unknown := func(err error, key string) bool {
		return err != nil && strings.Contains(err.Error(), `unknown field "`+key+`"`)
	}

	loader := []string{yamlx.FormatVersionKey, yamlx.ExtendsKey}
	shape := reflect.TypeOf(reporting.ValuationFileShape())
	for i := 0; i < shape.NumField(); i++ {
		if k := strings.Split(shape.Field(i).Tag.Get("yaml"), ",")[0]; k != "" && k != "-" {
			loader = append(loader, k)
		}
	}
	saved := valuationFileKeys()

	for _, k := range loader {
		if !saved[k] {
			t.Errorf("valuation file key %s is read by the loader (reporting.ValuationFileShape, reporting/setup.go) but a valuation's page may not save it (valuationFileKeys, internal/gui/reporting.go)", k)
		}
		if _, err := patchSetupText([]byte("format_version: 1\n"), map[string]any{k: nil}); err != nil {
			t.Errorf("valuation file key %s is read by the loader (reporting/setup.go) but patchSetupText (internal/gui/reporting.go) refuses it: %v", k, err)
		}
	}
	for k := range saved {
		if !slices.Contains(loader, k) {
			t.Errorf("a valuation's page may save key %s (valuationFileKeys, internal/gui/reporting.go), which the loader's shape does not have (reporting.ValuationFileShape, reporting/setup.go)", k)
		}
		if k == yamlx.FormatVersionKey {
			continue // the first line of every file below
		}
		if err := loads("format_version: 1\n" + k + ":\n"); unknown(err, k) {
			t.Errorf("a valuation's page may save key %s (internal/gui/reporting.go), which the loader refuses (reporting.LoadSetup, reporting/setup.go): %v", k, err)
		}
	}

	// A key the loader does not read is refused by both.
	const other = "not_a_valuation_key"
	if err := loads("format_version: 1\n" + other + ": 1\n"); !unknown(err, other) {
		t.Errorf("the loader (reporting.LoadSetup) reads %s: %v", other, err)
	}
	if _, err := patchSetupText([]byte("format_version: 1\n"), map[string]any{other: nil}); err == nil || !strings.Contains(err.Error(), "unknown valuation file key "+other) {
		t.Errorf("patchSetupText saves %s: %v", other, err)
	}
}
