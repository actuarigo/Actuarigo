package reinsurance

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// overrideOf is the allowance override text gives the treaty name, as a
// projection file decodes it.
func overrideOf(t *testing.T, name, text string) map[string]assumptions.Varying[[]float64] {
	t.Helper()
	var out map[string]assumptions.Varying[[]float64]
	if err := yamlx.Unmarshal([]byte(name+": "+text+"\n"), &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// An allowance override from a table is the same values typed, for every
// form of it (ACT-482: it was read as no allowance), and its tables are the
// line's, read next to the file that gives the override.
func TestJoinOverrideFromTable(t *testing.T) {
	deal, own := mustLoad(t, dealBody), mustLoad(t, ownBody)
	dir := t.TempDir()
	for name, body := range map[string]string{
		"all.csv":    "policy_year,rate\n1,0.6\n2,0.1\n",
		"by_sex.csv": "sex,policy_year,rate\nM,1,0.6\nM,2,0.1\nF,1,0.3\nF,2,0.05\n",
		"minus.csv":  "policy_year,rate\n1,-0.6\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	file := filepath.Join(dir, "projection.yaml")
	const bySex = "[{sex: male, value: [0.6, 0.1]}, {value: [0.3, 0.05]}]"
	for _, c := range []struct{ table, typed, tables string }{
		{"{from_table: all.csv}", "[0.6, 0.1]", "all.csv"},
		{"{from_table: by_sex.csv}", bySex, "by_sex.csv"},
		{"[{sex: male, from_table: all.csv}, {value: [0.3, 0.05]}]", bySex, "all.csv"},
		{"[{sex: male, from_table: all.csv}, {from_table: by_sex.csv}]", bySex, "all.csv by_sex.csv"},
	} {
		for _, links := range [][]Link{{{Treaties: deal}}, {{Treaties: own}, {Treaties: deal}}} {
			at := &links[len(links)-1]
			join := func(text string) *Treaties {
				at.AllowanceOverrides, at.OverridesFile = overrideOf(t, "fw", text), file
				ts, err := Join(links)
				if err != nil {
					t.Fatalf("%s: %v", text, err)
				}
				again, err := Join(links) // the line's own is not used up by a join
				if err != nil || !slices.Equal(again.OverrideTables, ts.OverrideTables) {
					t.Fatalf("%s joined again: %v, %v", text, again, err)
				}
				return ts
			}
			got, want := join(c.table), join(c.typed)
			for _, sex := range []assumptions.Sex{assumptions.Male, assumptions.Female} {
				p := assumptions.Policy{Sex: sex, IssueAge: 40}
				g, err := got.Treaties[len(got.Treaties)-1].Allowance.For(p)
				w, werr := want.Treaties[len(want.Treaties)-1].Allowance.For(p)
				if err != nil || werr != nil || len(w) != 2 || !reflect.DeepEqual(g, w) {
					t.Errorf("%s, %v: %v (%v), typed %v (%v)", c.table, sex, g, err, w, werr)
				}
			}
			var tables []string
			for _, f := range strings.Fields(c.tables) {
				tables = append(tables, filepath.Join(dir, f))
			}
			if !slices.Equal(got.OverrideTables, tables) || want.OverrideTables != nil || deal.OverrideTables != nil {
				t.Errorf("%s: tables %v, typed %v, the file's %v", c.table, got.OverrideTables, want.OverrideTables, deal.OverrideTables)
			}
		}
	}
	for text, want := range map[string]string{
		"{from_table: gone.csv}":                           "the file " + filepath.Join(dir, "gone.csv") + " cannot be found",
		"[{sex: male, from_table: gone.csv}, {value: []}]": "the file " + filepath.Join(dir, "gone.csv") + " cannot be found",
		"{from_table: minus.csv}":                          "must not be negative",
	} {
		_, err := Join([]Link{{Treaties: deal, AllowanceOverrides: overrideOf(t, "fw", text), OverridesFile: file}})
		if err == nil || !strings.Contains(err.Error(), "allowance_overrides: treaty fw") || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", text, err, want)
		}
	}
}
