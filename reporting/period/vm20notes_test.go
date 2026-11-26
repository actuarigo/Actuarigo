package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// TestVM20AssetRulesNotes (US2a): an asset rules file on VM-20's default
// costs carries its notes out of the solve into the close's information:
// the unvetted notice once for the basis, and the block's maximum net
// spread adjustment with the assets left out of it (no OAS in the fixture's
// holdings). Made-up tables, not the NAIC's.
func TestVM20AssetRulesNotes(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, dir := ebsFixture(t)
	rep := filepath.Join(dir, "reporting")
	rows := func(col string) string {
		s := "rating,wal_at_valuation," + col + "\n"
		for _, r := range []string{"PBR3", "PBR6", "PBR9", "PBR12"} {
			s += r + ",5,0.002\n"
		}
		return s
	}
	write(t, filepath.Join(rep, "table_a.csv"), rows("rate"))
	write(t, filepath.Join(rep, "table_fg.csv"), rows("spread"))
	write(t, filepath.Join(rep, "table_hi.csv"), rows("spread"))
	file := filepath.Join(rep, "sba_asset_rules.yaml")
	raw := readText(t, file)
	raw = strings.Replace(raw, "  defaults: {method: par_decrement, rate: 0.001, by_rating: {AA: 0.0005, A: 0.001}}\n",
		"  defaults: {method: vm20, baseline_table: table_a.csv, current_spread_table: table_fg.csv, long_term_spread_table: table_hi.csv}\n", 1)
	if !strings.Contains(raw, "method: vm20") {
		t.Fatal("the fixture's asset rules changed")
	}
	write(t, file, raw)
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Failed) > 0 {
		t.Fatalf("run %+v", run)
	}
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	for _, want := range []string{
		"asset rules: VM-20 asset assumptions: " + yamlx.UnvettedNote,
		"deal_7 · asset rules: VM-20 maximum net spread adjustment: 0.0000% in year one, from 0 starting assets; 3 assets have no option adjusted spread and are left out",
	} {
		if n := strings.Count(req, want); n != 1 {
			t.Errorf("%q said %d times:\n%s", want, n, req)
		}
	}
}

// OT2c item 2 (US2a question 2): an asset rules file on VM-20's default
// costs that leaves a NAIC table blank runs with that component zero, and
// the close's information says so once for the block, naming the table by
// its label, never by its key.
func TestVM20BlankTableOnTheClose(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	model, setup, dir := ebsFixture(t)
	rep := filepath.Join(dir, "reporting")
	s := "rating,wal_at_valuation,spread\n"
	for _, r := range []string{"PBR3", "PBR6", "PBR9", "PBR12"} {
		s += r + ",5,0.002\n"
	}
	write(t, filepath.Join(rep, "table_fg.csv"), s)
	file := filepath.Join(rep, "sba_asset_rules.yaml")
	raw := readText(t, file)
	raw = strings.Replace(raw, "  defaults: {method: par_decrement, rate: 0.001, by_rating: {AA: 0.0005, A: 0.001}}\n",
		"  defaults: {method: vm20, current_spread_table: table_fg.csv}\n", 1)
	if !strings.Contains(raw, "method: vm20") {
		t.Fatal("the fixture's asset rules changed")
	}
	write(t, file, raw)
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(run.Failed) > 0 {
		t.Fatalf("run %+v", run)
	}
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	for _, want := range []string{
		"deal_7 · asset rules: VM-20 default costs: no file is given for NAIC Table A, the baseline annual default costs, so the baseline default cost is none",
		"deal_7 · asset rules: VM-20 default costs: no file is given for NAIC Tables H and I, the long-term benchmark spreads, so the long-term benchmark spreads are none",
	} {
		if n := strings.Count(req, want); n != 1 {
			t.Errorf("%q said %d times:\n%s", want, n, req)
		}
	}
	for _, key := range []string{"baseline_table", "long_term_spread_table", "current_spread_table"} {
		if strings.Contains(req, key) {
			t.Errorf("the close's information names %s:\n%s", key, req)
		}
	}
	if strings.Contains(req, "NAIC Tables F and G, the current market benchmark spreads, so") {
		t.Errorf("a table given is said blank:\n%s", req)
	}
}
