package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/financials"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A picked table's path, as a page sends it for a file outside the model's
// folder (whole, picker.js relTo), is saved as that file's: written
// relative (../config2/t.csv) or kept whole, the loader reads the file
// picked, never the one at config/2/t.csv (ACT-355; the pages themselves,
// e2e/act355_picked_table_path_test.go).
func TestPickedTablePathSaved(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "prefs"))
	dir := filepath.Join(root, "config")
	write := func(p, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(dir, "2", "t.csv"), "projection_year,value\n1,0.99\n")
	fin := filepath.Join(dir, "financials.yaml")
	s := &Server{}
	for _, picked := range []string{filepath.Join(root, "config2", "t.csv"), filepath.Join(root, "elsewhere", "t.csv"), filepath.Join(root, "t.csv"), filepath.Join(dir, "sub", "t.csv")} {
		write(picked, "projection_year,value\n1,0.05\n")
		write(fin, "format_version: 3\n\ninvestment_income: nier\nnier: 0.05\ninitial_surplus: 0\n")
		req := reqFrom(apiGetDoc(t, s, docFinancials, fin, ""), "")
		req.Values["nier"] = map[string]any{"from_table": picked}
		if r := apiSaveDoc(t, s, req); r["saved"] != true || r["ok"] != true {
			t.Fatalf("%s: %v", picked, r)
		}
		cfg, err := financials.LoadConfig(fin)
		if err != nil {
			t.Fatal(err)
		}
		if got := yamlx.Resolve(dir, cfg.NIERTable); got != picked || cfg.NIERSchedule == nil || cfg.NIERSchedule.Value(1) != 0.05 {
			t.Errorf("picked %s: the statements read %s, %+v", picked, got, cfg.NIERSchedule)
		}

		// A product's number read from a table: the path as the page sent it.
		text, err := leafNumber(map[string]any{"from_table": picked}, false)
		if err != nil {
			t.Fatal(err)
		}
		path := strings.Trim(strings.TrimSuffix(strings.TrimPrefix(text, "{from_table: "), "}"), `"'`)
		if got := yamlx.Resolve(dir, path); got != picked {
			t.Errorf("picked %s: a product's file says %s, which is %s", picked, text, got)
		}
	}
}

// A product's file naming a table in a folder reads it on every system,
// with / (the form the pages write: picker.js relTo) or with \, as 0.3.0
// wrote on Windows (ACT-386). The page writes back the text it was given.
func TestSavedTablePathSeparator(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "t.csv"), []byte("projection_year,value\n1,0.05\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fin := filepath.Join(dir, "financials.yaml")
	for _, written := range []string{`sub/t.csv`, `sub\t.csv`} {
		if err := os.WriteFile(fin, []byte("format_version: 3\n\ninvestment_income: nier\nnier: {from_table: "+written+"}\ninitial_surplus: 0\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cfg, err := financials.LoadConfig(fin)
		if err != nil || cfg.NIERSchedule == nil || cfg.NIERSchedule.Value(1) != 0.05 {
			t.Errorf("%s: not read (%v)", written, err)
		}
		text, err := leafNumber(map[string]any{"from_table": written}, false)
		if want := "{from_table: " + yamlString(written) + "}"; err != nil || text != want {
			t.Errorf("a product's number is saved as %q, want %q (%v)", text, want, err)
		}
	}
}
