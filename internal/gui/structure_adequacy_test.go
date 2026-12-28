package gui

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// A US statutory valuation's asset adequacy choices, and each close's files
// for it, are by entity: a rename or removal follows into both. With the old
// name there the valuation no longer loaded.
func TestEntityEditsFollowAssetAdequacy(t *testing.T) {
	const head = "format_version: 1\nbasis: us_stat\ncloses: periods\nentities: [A, B]\n"
	const flowMaps = head + "us_stat:\n  asset_adequacy: {A: {enabled: true, sets: [ny7]}, B: {enabled: true, sets: [seta]}} # by entity\nat_close:\n  2026-01-31:\n    asset_adequacy: {A: {ledger: a.csv}, B: {ledger: b.csv}}\n"
	const blocks = head + "us_stat:\n  asset_adequacy:\n    A: # A's\n      enabled: true\n      sets: [ny7]\n    B:\n      enabled: true\n      sets: [seta]\nat_close:\n  2026-01-31:\n    asset_adequacy:\n      A: {ledger: a.csv}\n      B: {ledger: b.csv}\n"
	const only = head + "us_stat:\n  asset_adequacy: {A: {enabled: true, sets: [ny7]}}\nat_close:\n  2026-01-31:\n    asset_adequacy: {A: {ledger: a.csv}}\n"
	swap := []entityChange{{Op: "rename_entity", Name: "A", To: "T"}, {Op: "rename_entity", Name: "B", To: "A"}, {Op: "rename_entity", Name: "T", To: "B"}}
	for name, c := range map[string]struct {
		text    string
		changes []entityChange
		want    map[string]string // the entity's set, by its name after
	}{
		"rename, flow":    {flowMaps, []entityChange{{Op: "rename_entity", Name: "A", To: "Ark"}}, map[string]string{"Ark": "ny7", "B": "seta"}},
		"rename, block":   {blocks, []entityChange{{Op: "rename_entity", Name: "A", To: "Ark"}}, map[string]string{"Ark": "ny7", "B": "seta"}},
		"two swapped":     {blocks, swap, map[string]string{"A": "seta", "B": "ny7"}},
		"remove, flow":    {flowMaps, []entityChange{{Op: "remove_entity", Name: "A"}}, map[string]string{"B": "seta"}},
		"remove, block":   {blocks, []entityChange{{Op: "remove_entity", Name: "A"}}, map[string]string{"B": "seta"}},
		"remove the only": {only, []entityChange{{Op: "remove_entity", Name: "A"}}, map[string]string{}},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			setup := filepath.Join(dir, "reporting.yaml")
			if err := os.WriteFile(setup, []byte(c.text), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := reporting.LoadSetup(setup, "v"); err != nil {
				t.Fatalf("before: %v", err)
			}
			if _, err := saveEntities(t, s, c.changes...); err != nil {
				t.Fatal(err)
			}
			text := fileText(t, dir, "reporting.yaml")
			after, err := reporting.LoadSetup(setup, "v")
			if err != nil {
				t.Fatalf("%v\n%s", err, text)
			}
			ledger := map[string]string{"ny7": "a.csv", "seta": "b.csv"}
			files := after.AdequacyFiles["2026-01-31"]
			if len(after.USStat.AssetAdequacy) != len(c.want) || len(files) != len(c.want) {
				t.Errorf("choices %v, files %v, want %v\n%s", after.USStat.AssetAdequacy, files, c.want, text)
			}
			for e, set := range c.want {
				if got := after.USStat.AssetAdequacy[e].Sets; !slices.Equal(got, []string{set}) || filepath.Base(files[e]["ledger"]) != ledger[set] {
					t.Errorf("%s: sets %v, ledger %s, want %s and %s\n%s", e, got, files[e]["ledger"], set, ledger[set], text)
				}
			}
			if name != "remove the only" && name != "two swapped" && c.text == flowMaps {
				mustHave(t, "the comment", text, []string{"# by entity"}, nil)
			}
		})
	}
}

// Two entities swapped keep each its own value of a setting by entity, and
// so in a close's entry.
func TestSwappedEntitiesKeepTheirSettings(t *testing.T) {
	s, dir := entitiesModel(t) // rate: A 0.02, B 0.03; cap at the close: A 5, B 6
	if _, err := saveEntities(t, s, entityChange{Op: "rename_entity", Name: "A", To: "T"}, entityChange{Op: "rename_entity", Name: "B", To: "A"}, entityChange{Op: "rename_entity", Name: "T", To: "B"}); err != nil {
		t.Fatal(err)
	}
	text := fileText(t, dir, "reporting.yaml")
	at := func(path ...string) any {
		var v any = parsedDoc([]byte(text))
		for _, k := range path {
			m, _ := v.(map[string]any)
			v = m[k]
		}
		return v
	}
	for _, c := range []struct {
		path []string
		want string
	}{
		{[]string{"settings", "rate", "entities", "A"}, "0.03"},
		{[]string{"settings", "rate", "entities", "B"}, "0.02"},
		{[]string{"at_close", "2026-01-31", "cap", "entities", "A"}, "6"},
		{[]string{"at_close", "2026-01-31", "cap", "entities", "B"}, "5"},
	} {
		if got := fmt.Sprint(at(c.path...)); got != c.want {
			t.Errorf("%v: %s, want %s\n%s", c.path, got, c.want, text)
		}
	}
}

// A valuation file of Windows line endings keeps them on every line: a
// rename, two names swapped, a removal.
func TestEntityEditsKeepWindowsLines(t *testing.T) {
	for name, changes := range map[string][]entityChange{
		"rename": {{Op: "rename_entity", Name: "A", To: "Ark"}},
		"swap":   {{Op: "rename_entity", Name: "A", To: "T"}, {Op: "rename_entity", Name: "B", To: "A"}, {Op: "rename_entity", Name: "T", To: "B"}},
		"remove": {{Op: "remove_entity", Name: "B"}},
	} {
		t.Run(name, func(t *testing.T) {
			s, dir := entitiesModel(t)
			setup := filepath.Join(dir, "reporting.yaml")
			before := strings.ReplaceAll(fileText(t, dir, "reporting.yaml"), "\n", "\r\n")
			if err := os.WriteFile(setup, []byte(before), 0o644); err != nil {
				t.Fatal(err)
			}
			if _, err := saveEntities(t, s, changes...); err != nil {
				t.Fatal(err)
			}
			after := fileText(t, dir, "reporting.yaml")
			if after == before {
				t.Error("nothing was written")
			}
			if n := strings.Count(after, "\n") - strings.Count(after, "\r\n"); n != 0 || strings.Contains(after, "\r\r") {
				t.Errorf("%d lines with plain endings:\n%q", n, after)
			}
		})
	}
}
