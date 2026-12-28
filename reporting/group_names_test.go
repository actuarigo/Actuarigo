package reporting

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// twoGroupsFile is the two-entity fixture's a_stat valuation file (its
// paths made absolute) with extra under us_stat: vm20:.
func twoGroupsFile(t *testing.T, extra string) string {
	t.Helper()
	fixture, err := filepath.Abs("../testdata/reporting/us_stat_two_entities/a/valuation.yaml")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	const at = "    subgroups:\n      - {name: ulsg_and_wl, blocks: [a_ulsg, a_wl]}\n"
	if !strings.Contains(string(raw), at) {
		t.Fatal("the fixture no longer gives its subgroup as this test reads it")
	}
	path := filepath.Join(t.TempDir(), "valuation.yaml")
	if err := os.WriteFile(path, []byte(strings.Replace(string(raw), at, extra, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// ACT-441: two exclusion test groups or two subgroups of one name in a
// valuation file are refused, naming the list and the name. Loaded, they
// closed as one group: a_ulsg's reserve 1,910,610 for 1,750,600.
func TestTwoGroupsOfOneName(t *testing.T) {
	for list, called := range map[string]string{"subgroups": "Stochastic reserve aggregation: ", "exclusion_groups": "Exclusion test groups: "} {
		for name, c := range map[string]struct{ groups, want string }{
			"one name twice":     {"[{name: b1, blocks: [a_wl]}, {name: b1, blocks: [a_ulsg]}]", `group name "b1" is used twice`},
			"one name, spaces":   {"[{name: b1, blocks: [a_wl]}, {name: ' b1 ', blocks: [a_ulsg]}]", `group name "b1" is used twice`},
			"one name, no block": {"[{name: b1, blocks: [a_wl]}, {name: b1}]", `group name "b1" is used twice`},
			"slash and dash":     {"[{name: b/1, blocks: [a_wl]}, {name: b-1, blocks: [a_ulsg]}]", ""},
			"slash, underscores": {"[{name: b/1, blocks: [a_wl]}, {name: b__1, blocks: [a_ulsg]}]", `group names "b/1" and "b__1" would share result files`},
			"equals and dash":    {"[{name: b=1, blocks: [a_wl]}, {name: b-1, blocks: [a_ulsg]}]", `group names "b=1" and "b-1" would share result files`},
			"two names":          {"[{name: b1, blocks: [a_wl]}, {name: b2, blocks: [a_ulsg]}]", ""},
			"two cases":          {"[{name: b1, blocks: [a_wl]}, {name: B1, blocks: [a_ulsg]}]", ""},
			"blank names":        {"[{name: ~, blocks: [a_wl]}, {blocks: [a_ulsg]}]", ""},
			"none":               {"~", ""},
		} {
			_, err := LoadSetup(twoGroupsFile(t, "    "+list+": "+c.groups+"\n"), "a_stat")
			switch {
			case c.want == "" && err != nil:
				t.Errorf("%s, %s: %v", list, name, err)
			case c.want != "" && (err == nil || !strings.Contains(err.Error(), called+c.want)):
				t.Errorf("%s, %s: loaded with %v, want %q", list, name, err, c.want)
			}
		}
	}
}

// A group given twice under Amounts by group is refused: the second's
// amounts were dropped without a word. A name there may be a blank group's
// ("<block>/<category>"), so its "/" is not folded.
func TestAmountsOfOneGroupTwice(t *testing.T) {
	for amounts, want := range map[string]string{
		"[{group: tb/term, additional_amount: 12.5}, {group: ' tb/term', pimr: 9}]": `Amounts by group: group "tb/term" is given twice`,
		"[{group: tb/term, pimr: 1}, {group: tb-term, pimr: 9}]":                    "",
		"[{group: ~, pimr: 1}, {pimr: 9}]":                                          "",
	} {
		_, err := LoadSetup(twoGroupsFile(t, "    amounts: "+amounts+"\n"), "a_stat")
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Errorf("%s: loaded with %v, want %q", amounts, err, want)
		}
	}
}

// A block listed twice in one subgroup is refused: the close failed on it
// in words of the program's own. In an exclusion test group it is read
// once, and a block in two groups stays with the first (GroupsOf says so):
// neither stops a file loading.
func TestBlockTwiceInASubgroup(t *testing.T) {
	for groups, want := range map[string]string{
		"subgroups: [{name: p, blocks: [a_ulsg, a_wl, a_ulsg, a_ulsg]}]":            `Stochastic reserve aggregation: group "p" lists block a_ulsg twice`,
		"exclusion_groups: [{name: b1, blocks: [a_wl, a_wl]}]":                      "",
		"subgroups: [{name: p, blocks: [a_ulsg, a_wl]}, {name: q, blocks: [a_wl]}]": "",
		"exclusion_groups: [{name: p, blocks: [a_wl]}, {name: q, blocks: [a_wl]}]":  "",
	} {
		_, err := LoadSetup(twoGroupsFile(t, "    "+groups+"\n"), "a_stat")
		if want == "" && err != nil || want != "" && (err == nil || strings.Count(err.Error(), want) != 1) {
			t.Errorf("%s: loaded with %v, want %q", groups, err, want)
		}
	}
}
