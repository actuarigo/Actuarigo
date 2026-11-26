package period

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// A restated prior whose close carries both groups.csv (VB01_7a) and
// balances.csv (VB01_7b): the successor's sign-off and Verify refuse the
// stale opening, its re-run takes the restated units and balances, only the
// nodes keyed on the prior's close run again, and the re-signed successor
// verifies with both files compared.
func TestRestatedPriorGroupsAndBalances(t *testing.T) {
	was := runner.StoreAnyBuild(true)
	t.Cleanup(func() { runner.StoreAnyBuild(was) })
	plan := balancesPlan +
		"  - {id: inforce, kind: snapshot, source: inforce}\n" +
		"  - {id: cats, kind: derived, fn: group, of: [inforce], args: {rules: rules.yaml}}\n"
	m, f, _ := chainFixture(t, plan)
	// One block, one line: the rule set's record ids are per line.
	dir := filepath.Dir(m.Projection)
	write(t, filepath.Join(dir, "blocks.yaml"), "format_version: 1\nblocks:\n  - {name: a, entity: re_bm, fungibility: pooled, lines: [term]}\n")
	at := func(date string) {
		write(t, m.Projection, "valuation_date: "+date+"\nhorizon_years: 10\ntime_step: monthly\n"+
			"valuations: [{name: v, file: reporting.yaml}]\nstructure: {entities: entities.yaml, blocks: blocks.yaml}\nlines_of_business:\n"+
			"  - name: term\n    product: term\n    inforce: inforce/term.csv\n    inforce_layout: inforce/layout.yaml\n    assumptions: term.yaml\n")
	}
	at("2026-01-31")
	rules := filepath.Join(dir, "regimes", "t", "rules.yaml")
	write(t, rules, chainRules)
	d1, d2 := "2026-01-31", "2026-02-28"
	p1, err := f.New(m, d1, "")
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	h1, _ := p1.Signed()
	close1 := value(t, filepath.Join(f.Dir, d1), "t/tp/block=a")
	at(d2)
	p2, err := f.New(m, d2, d1)
	if err != nil {
		t.Fatal(err)
	}
	runSign(t, p2)
	if p2.Meta.PriorSigned != h1 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h1)
	}
	for _, name := range []string{GroupsFile, BalancesFile} {
		if _, err := os.Stat(filepath.Join(f.Dir, d2, name)); err != nil {
			t.Errorf("%s in the signed successor: %v", name, err)
		}
	}
	if v := value(t, filepath.Join(f.Dir, d2), "t/opening/block=a"); v != close1 {
		t.Errorf("opening %v, want the prior's close %v", v, close1)
	}
	if _, err := f.Verify(context.Background(), d2); err != nil {
		t.Fatal(err)
	}

	// Restate the prior: re-open it, change its units, re-run, re-sign.
	at(d1)
	p1, err = f.Reopen(d1, "units corrected")
	if err != nil {
		t.Fatal(err)
	}
	write(t, rules, strings.Replace(chainRules, "T20: twenty", "T20: twenty_restated", 1))
	files, err := p1.Files()
	if err != nil {
		t.Fatal(err)
	}
	if err := p1.Refresh(files); err != nil {
		t.Fatal(err)
	}
	runSign(t, p1)
	h2, _ := p1.Signed()
	if h2 == h1 {
		t.Fatal("the restated prior has the same SIGNED")
	}
	if _, err := f.Verify(context.Background(), d2); err == nil || !strings.Contains(err.Error(), "re-opened or restated") {
		t.Errorf("verify of the successor on the stale close: %v", err)
	}

	// The successor re-run on the restated close.
	at(d2)
	p2, err = f.Reopen(d2, "prior restated")
	if err != nil {
		t.Fatal(err)
	}
	res, err := p2.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Open) != 0 || len(res.Failed) != 0 {
		t.Fatalf("re-run: open %v failed %v", res.Open, res.Failed)
	}
	if p2.Meta.PriorSigned != h2 {
		t.Errorf("prior_signed %q after the re-run, want %q", p2.Meta.PriorSigned, h2)
	}
	var rerun []string
	for _, n := range res.Report.Nodes {
		if n.Key != "" && n.State == rungraph.Done {
			rerun = append(rerun, n.ID)
		}
	}
	slices.Sort(rerun)
	if want := []string{"t/cats", "t/opening/block=a"}; !slices.Equal(rerun, want) {
		t.Errorf("re-run computed %v, want only the nodes keyed on the prior's close %v", rerun, want)
	}
	groups, err := readGroups(filepath.Join(p2.Dir, GroupsFile))
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := groups.Get("plans", "term", "T20_M35_M"); !ok || r.Unit != "twenty_restated" {
		t.Errorf("the successor's units are not the restated close's: %+v", r)
	}
	if v := value(t, p2.Dir, "t/opening/block=a"); v != close1 {
		t.Errorf("opening %v after the restatement, want %v", v, close1)
	}

	// Restated again under the run: sign-off refuses the stale opening.
	at(d1)
	p1, err = f.Reopen(d1, "again")
	if err != nil {
		t.Fatal(err)
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "the prior period "+d1+" is not signed") {
		t.Errorf("sign with the prior re-opened: %v", err)
	}
	// The run proceeds on the prior's last signed close (VB01_11e): the
	// close Reopen recorded, the same opening and units; sign-off waits.
	ran := p2.Meta.PriorSigned
	if _, err := p2.Run(context.Background()); err != nil {
		t.Fatalf("run with the prior re-opened: %v", err)
	}
	if p2.Meta.PriorSigned != ran {
		t.Errorf("prior_signed %q on the last signed close, want %q", p2.Meta.PriorSigned, ran)
	}
	if v := value(t, p2.Dir, "t/opening/block=a"); v != close1 {
		t.Errorf("opening %v on the last signed close, want %v", v, close1)
	}
	if err := p2.Sign("A. Actuary"); err == nil || !strings.Contains(err.Error(), "is not signed") {
		t.Errorf("sign on the last signed close: %v", err)
	}
	runSign(t, p1)
	h3, _ := p1.Signed()
	at(d2)
	runSign(t, p2)
	if p2.Meta.PriorSigned != h3 {
		t.Errorf("prior_signed %q, want %q", p2.Meta.PriorSigned, h3)
	}
	v, err := f.Verify(context.Background(), d2)
	if err != nil {
		t.Fatal(err)
	}
	if len(v.Differ) != 0 {
		t.Errorf("differ %v", v.Differ)
	}
}
