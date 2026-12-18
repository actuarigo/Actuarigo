package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/reinsurance"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// A list item's missing keys are said in the page's labels: the item by
// its name, each key and its alternatives by their labels, every line of
// the loader's joined error (a blank YRT treaty, as Something else saves
// it).
func TestListItemMissingKeyWords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "reinsurance_us_wl.yaml")
	if err := os.WriteFile(path, []byte("format_version: 2\n\ntreaties:\n  - name: yrt_1\n    form: yrt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := reinsurance.Load(path)
	if err == nil {
		t.Fatal("a blank YRT treaty loads")
	}
	got := uiTexts(err)
	want := []string{"treaty yrt_1 has no share ceded (or band from (retention), or band up to (layer limit))", "treaty yrt_1 has no YRT rates"}
	if !slices.Equal(got, want) {
		t.Errorf("%q:\n got %q\nwant %q", err, got, want)
	}
}

// Each generator's description starts with a capital.
func TestGeneratorAboutCapital(t *testing.T) {
	for _, n := range generate.Names() {
		r, _ := utf8.DecodeRuneInString(generatorAbout(n))
		if !unicode.IsUpper(r) {
			t.Errorf("%s: %.40q", n, generatorAbout(n))
		}
	}
}

// A run that stops at rejected rows is said once, in words.
func TestRowsStopNote(t *testing.T) {
	if got := rowsStopNote([]assetFileRow{{File: "/m/a.csv"}}); got != "" {
		t.Errorf("no rejected rows: %q", got)
	}
	got := rowsStopNote([]assetFileRow{{File: "/m/a.csv", Rejected: 2}, {File: "/m/b.csv", Rejected: 1, Rejects: []string{`Line 4: asset X: coupon rate "abc" is not a number`}}})
	want := "A run stops at rejected rows: 2 rows of a.csv, 1 row of b.csv. Correct them, or turn on Skip bad records under Advanced on the projection's page." +
		` b.csv, line 4: asset X: coupon rate "abc" is not a number.`
	if got != want {
		t.Errorf("got %q\nwant %q", got, want)
	}
}
