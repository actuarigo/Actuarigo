package compile

import (
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// An exclusion test group named as the program names another block's own
// group stops the groups' step in plain words: it was tested as one with
// that block's business, or its result files written over that block's. A
// name that only looks like one, or names its own block's group, is free.
func TestGroupNamedAsABlocksOwn(t *testing.T) {
	body := strings.Replace(`format_version: 1
regime: s
steps:
  - {id: inforce, kind: snapshot, source: inforce}
  - {id: categories, kind: derived, fn: group, of: [inforce], args: {rules: CATEGORIES}}
  - {id: groups, kind: derived, fn: exclusion_groups, of: [categories], args: {chapter: vm20}}
`, "CATEGORIES", vm20Categories, 1)
	asRun := false
	run := func(name string) (units []string, failed string) {
		setup := reporting.Setup{AsRun: asRun, USStat: reporting.USStat{Chapters: map[string]reporting.ChapterChoices{"vm20": {ExclusionGroups: []reporting.BlockGroup{{Name: name, Blocks: []string{"tb"}}}}}}}
		m := excModel(t, false)
		_, _, rep := excRun(t, setup, body, m, excInputs(t))
		if n, ok := rep.Node("s/groups"); ok && n.Error != "" {
			return nil, n.Error
		}
		for u := range excResult(t, rep, "s/groups").Units {
			units = append(units, u)
		}
		slices.Sort(units)
		return units, ""
	}
	units, failed := run("life")
	if failed != "" {
		t.Fatal(failed)
	}
	i := slices.IndexFunc(units, func(u string) bool { return strings.HasPrefix(u, "mix/") })
	if i < 0 {
		t.Fatalf("no own group of block mix: %v", units)
	}
	for name, taken := range map[string]bool{
		units[i]:                                true,
		strings.ReplaceAll(units[i], "/", "__"): true,
		strings.ReplaceAll(units[i], "/", "-"):  false,
		"mix":                                   false,
		"tb/term":                               false, // its own block's
	} {
		_, failed := run(name)
		if want := `Exclusion test groups: group "` + name + `" has the name the program gives mix's own group (` + units[i] + `).`; taken != strings.Contains(failed, want) || !taken && failed != "" {
			t.Errorf("%s: %q", name, failed)
		}
	}
	// A past close's own copy is read as its run read it: the next close's
	// analysis of change is not refused for a signed file.
	asRun = true
	if _, failed := run(units[i]); failed != "" {
		t.Errorf("a past close's copy: %q", failed)
	}
}
