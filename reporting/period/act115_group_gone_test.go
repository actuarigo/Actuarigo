package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

// An amount or a certification given for an exclusion test group no VM-20
// business is in (a block renamed in the file by hand; a group whose
// business is all on legacy reserves) is named once in the close's
// information; those of a group with business are not. Named right, the next
// run of the close no longer names it.
func TestVM20GroupNotFormedSaid(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	m, dir := twoEntities(t)
	shortened(t, dir)
	path := filepath.Join(dir, "a", "valuation.yaml")
	raw := readText(t, path)
	with := func(pimrOf string) {
		write(t, path, strings.Replace(raw, "    subgroups:\n", "    exclusion_groups:\n      - {name: legacy_only, blocks: [a_term]}\n    elections: {set_certified: [legacy_only], det_certified: [a_wl/all_other, old/term]}\n    amounts:\n      - {group: "+pimrOf+", pimr: 100000, additional_amount: 2500}\n      - {group: old/all_other, pimr: 0}\n    subgroups:\n", 1))
	}
	// The term block's business all on legacy reserves.
	inforce := filepath.Join(dir, "inforce", "a_term.csv")
	var kept []string
	for _, line := range strings.SplitAfter(readText(t, inforce), "\n") {
		if !strings.Contains(line, ",vm20,") {
			kept = append(kept, line)
		}
	}
	write(t, inforce, strings.Join(kept, ""))
	with("old/ulsg")
	_, p, _ := firstClose(t, m, "a_stat")
	// said checks the close's one line: the groups it names, in order.
	said := func(step string, want ...string) {
		t.Helper()
		text := readText(t, filepath.Join(p.Dir, "requirements.yaml"))
		_, info, _ := strings.Cut(text, "\ninformation:")
		info, _, _ = strings.Cut(info, "\nentries:")
		line := "Left out, because no VM-20 business is in these exclusion test groups at this date: " + strings.Join(want, "; ") + "."
		if strings.Count(info, line) != 1 || strings.Count(info, "Left out, because") != 1 {
			t.Errorf("%s: want this line once: %s\n%s", step, line, info)
		}
	}
	const legacy = "group legacy_only (certified for the stochastic exclusion test)"
	const term = "block old, Term (certified for the deterministic exclusion test)"
	said("a name gone", legacy, term, "block old, ULSG (allocated PIMR 100,000, additional amount for the stochastic reserve 2,500)")
	with("a_ulsg/ulsg")
	if err := p.Refresh(nil); err != nil {
		t.Fatal(err)
	}
	if _, err := p.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	said("named right", legacy, term)
}
