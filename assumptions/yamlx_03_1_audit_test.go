package assumptions

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A child reads inherited table paths from the file that defined them.
// This holds for both a rule list and codes, even when the child has a
// table with the same relative path.
func TestAuditCodesPathsUnderExtends(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		if err := os.MkdirAll(filepath.Join(d, "tables"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// Worked check: the base row for age 40 gives q = 0.01, even
	// though the same row in the competing child table gives 0.50.
	table := func(q string) []byte {
		var s strings.Builder
		s.WriteString("attained_age,rate\n")
		for x := 0; x <= 120; x++ {
			s.WriteString(auditCodesItoa(x) + "," + q + "\n")
		}
		return []byte(s.String())
	}
	os.WriteFile(filepath.Join(a, "tables", "gi.csv"), table("0.01"), 0o644)
	os.WriteFile(filepath.Join(b, "tables", "gi.csv"), table("0.50"), 0o644)
	p := Policy{IssueAge: 40, Attrs: map[string]string{"mort_table": "GI"}}
	for name, form := range map[string]string{
		"rule list": "  table:\n    - {mort_table: GI, value: tables/gi.csv}\n    - {value: tables/gi.csv}\n",
		"codes":     "  table: {from_inforce: mort_table, codes: {GI: tables/gi.csv}, default: GI}\n",
	} {
		base := filepath.Join(a, strings.ReplaceAll(name, " ", "_")+".yaml")
		os.WriteFile(base, []byte(strings.Replace(validYAML, "  table: TABLE\n", form, 1)), 0o644)
		child := filepath.Join(b, strings.ReplaceAll(name, " ", "_")+".yaml")
		os.WriteFile(child, []byte("extends: ../a/"+filepath.Base(base)+"\n"), 0o644)
		bs, err := LoadBasis(child)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		m, err := bs.MortalityFor(p)
		if err != nil {
			t.Fatal(err)
		}
		if q := m.Table.Qx(40, 1); q != 0.01 {
			t.Errorf("%s: the child reads q = %v at age 40 from %s, want the base's table a/tables/gi.csv (0.01)", name, q, m.Table.Name)
		}
	}
}

func auditCodesItoa(x int) string {
	if x == 0 {
		return "0"
	}
	var d []byte
	for ; x > 0; x /= 10 {
		d = append([]byte{byte('0' + x%10)}, d...)
	}
	return string(d)
}

func TestInheritedMappedCodeTableUsesDefiningFile(t *testing.T) {
	root := t.TempDir()
	base, middle, child := "base/basis.yaml", "middle/basis.yaml", "child/basis.yaml"
	put := func(rel, body string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	table := func(q float64) string {
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for age := 0; age <= 120; age++ {
			fmt.Fprintf(&b, "%d,%g\n", age, q)
		}
		return b.String()
	}
	absolute := filepath.ToSlash(filepath.Join(root, "library/global.csv"))
	form := fmt.Sprintf("  table: {from_inforce: mort_segment, codes: {mapped: {file: rates.csv, between: step}, override: rates.csv, absolute: %q}, default: {file: fallback.csv, between: step}}\n", absolute)
	put(base, strings.Replace(validYAML, "  table: TABLE\n", form, 1))
	put(middle, "extends: ../base/basis.yaml\n")
	put(child, "extends: ../middle/basis.yaml\nmortality:\n  table: {codes: {override: rates.csv}}\n")
	put("base/rates.csv", table(0.1))
	put("middle/rates.csv", table(0.2))
	put("child/rates.csv", table(0.3))
	put("base/fallback.csv", table(0.15))
	put("child/fallback.csv", table(0.35))
	put("library/global.csv", table(0.4))

	b, err := LoadBasis(filepath.Join(root, child))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		code, path string
		q          float64
	}{
		{"mapped", "base/rates.csv", 0.1},
		{"override", "child/rates.csv", 0.3},
		{"absolute", "library/global.csv", 0.4},
		{"unknown", "base/fallback.csv", 0.15},
	} {
		// Each table is flat across ages, so age 40 takes its given row
		// unchanged: 0.10 (grandparent), 0.30 (child override), 0.40
		// (absolute path), or 0.15 (grandparent fallback).
		m, err := b.MortalityFor(Policy{IssueAge: 40, Attrs: map[string]string{"mort_segment": tc.code}})
		if err != nil {
			t.Fatal(err)
		}
		wantPath := filepath.Join(root, tc.path)
		if q := m.Table.Qx(40, 1); q != tc.q {
			t.Errorf("code %q gives q(40) = %g from %s, want %g from %s", tc.code, q, m.Table.Name, tc.q, wantPath)
		}
		if !slices.ContainsFunc(b.InputFiles, func(v yamlx.PathValue) bool { return v.Path == wantPath }) {
			t.Errorf("missing selected input %s from %v", wantPath, b.InputFiles)
		}
	}

	// The child still has a valid same-named table. It must not silently
	// replace a missing, directory, or malformed defining-file input.
	baseTable := filepath.Join(root, "base/rates.csv")
	if err := os.Remove(baseTable); err != nil {
		t.Fatal(err)
	}
	checkRejected := func(t *testing.T) {
		t.Helper()
		if _, err := LoadBasis(filepath.Join(root, child)); err == nil {
			t.Fatal("load succeeded using a table other than the defining file's")
		}
	}
	t.Run("missing", checkRejected)
	if err := os.Mkdir(baseTable, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Run("directory", checkRejected)
	if err := os.Remove(baseTable); err != nil {
		t.Fatal(err)
	}
	put("base/rates.csv", "attained_age,rate\n40,not-a-rate\n")
	t.Run("malformed", checkRejected)
}
