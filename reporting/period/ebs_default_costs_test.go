package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/projection"
)

// ebsSBARun runs a close of the EBS fixture after edit has changed its copied
// files, and returns the SBA block's nine required values, the solve's key
// (with its two lapse stress solves' keys after it) and the close's
// information.
func ebsSBARun(t *testing.T, edit func(dir string)) ([]float64, string, string) {
	t.Helper()
	model, _, dir := ebsFixture(t)
	edit(dir)
	set, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(set, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("run %+v %v", run, err)
	}
	id := "ebs/bel_sba/block=deal_7"
	table, err := rungraph.ReadScenarios(filepath.Join(p.Dir, ResultsFolder), id)
	if err != nil || table == nil || len(table.Rows) != 9 {
		t.Fatalf("scenario table %+v %v", table, err)
	}
	var values []float64
	for _, row := range table.Rows {
		values = append(values, row.Values[0])
	}
	var keys []string
	for _, n := range []string{id, "ebs/lapse/stress=lapse_up/block=deal_7", "ebs/lapse/stress=lapse_down/block=deal_7"} {
		node, ok := run.Report.Node(n)
		if !ok || node.Key == "" {
			t.Fatalf("no keyed solve node %s", n)
		}
		keys = append(keys, string(node.Key))
	}
	return values, strings.Join(keys, " "), readText(t, filepath.Join(p.Dir, RequirementsFile))
}

// The fixture's rules file without its own defaults (EB2b §1.6): the SBA
// applies the BMA's Sr. Unsecured tables by method 1.B to every holding,
// exactly as a rules file stating those tables and that method itself
// (EB1b's keys); a block's downgrade phase-in of 0.6 lowers or keeps every
// scenario's required value and gives the solve another key.
func TestEBSShippedDefaultCosts(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const own = "  defaults: {method: par_decrement, rate: 0.001, by_rating: {AA: 0.0005, A: 0.001}}\n"
	rules := func(dir string) string { return filepath.Join(dir, "reporting/sba_asset_rules.yaml") }
	// Holding a carries its own default rate: the tables set it aside, and
	// the close says so (replaces_holding_rates).
	ownRate := func(dir string) {
		holdings := filepath.Join(dir, "assets/holdings.csv")
		raw := readText(t, holdings)
		if !strings.Contains(raw, ",,,AA,,acceptable") {
			t.Fatal("the fixture's holding a has changed")
		}
		write(t, holdings, strings.Replace(raw, ",,,AA,,acceptable", ",,,AA,0.002,acceptable", 1))
	}
	withoutDefaults := func(dir string) {
		ownRate(dir)
		raw := readText(t, rules(dir))
		if !strings.Contains(raw, own) {
			t.Fatal("the fixture's rules file has changed its defaults")
		}
		write(t, rules(dir), strings.Replace(raw, own, "", 1))
	}
	shipped, shippedKey, info := ebsSBARun(t, withoutDefaults)
	if !strings.Contains(info, "ebs · Default and downgrade costs: the BMA's Sr. Unsecured tables, method 1.B; phase-in 100% for deal_7") {
		t.Fatalf("the shipped tables are not said:\n%s", info)
	}
	// The copied program's tables, named from the rules file's folder: a
	// close holds them although they are outside the setup's folder.
	tables := "../../../../regimes/ebs/tables"
	if !strings.Contains(info, "ebs · SBA asset rules for deal_7: 1 holding carries its own default rate; the default cost tables are used instead") {
		t.Fatalf("the holding rate set aside is not said:\n%s", info)
	}
	direct, directKey, _ := ebsSBARun(t, func(dir string) {
		ownRate(dir)
		raw := readText(t, rules(dir))
		write(t, rules(dir), strings.Replace(raw, own, "  defaults:\n    method: nominal_by_year\n"+
			"    expected_loss_table: "+tables+"/dd_sr_unsecured_expected_loss.csv"+"\n"+
			"    downgrade_table: "+tables+"/dd_sr_unsecured_downgrade.csv"+"\n"+
			"    rating_columns: "+tables+"/dd_rating_columns.csv"+"\n"+
			"    replaces_holding_rates: true\n", 1))
	})
	for k := range shipped {
		if shipped[k] != direct[k] {
			t.Fatalf("scenario %d: shipped tables %.17g, stated directly %.17g", k+1, shipped[k], direct[k])
		}
	}
	if strings.Fields(shippedKey)[0] == strings.Fields(directKey)[0] {
		t.Fatal("two different rules files share a solve key")
	}
	phased, phasedKey, info := ebsSBARun(t, func(dir string) {
		withoutDefaults(dir)
		setup := filepath.Join(dir, "reporting/setup.yaml")
		write(t, setup, strings.Replace(readText(t, setup), "  coc_rate: 0.06\n", "  coc_rate: 0.06\n  dd_downgrade_share: {blocks: {deal_7: 0.6}}\n", 1))
	})
	// Each of the block's solves (base and both lapse stresses) takes it.
	for i, k := range strings.Fields(phasedKey) {
		if k == strings.Fields(shippedKey)[i] {
			t.Fatalf("the phase-in is not in solve %d's key", i)
		}
	}
	lower := false
	for k := range shipped {
		if phased[k] > shipped[k] {
			t.Fatalf("scenario %d: phase-in 0.6 %.17g above the full downgrade cost %.17g", k+1, phased[k], shipped[k])
		}
		lower = lower || phased[k] < shipped[k]
	}
	if !lower {
		t.Fatal("a phase-in of 0.6 moved no scenario")
	}
	if !strings.Contains(info, "phase-in 60% for deal_7") {
		t.Fatalf("the phase-in is not said:\n%s", info)
	}
	t.Logf("shipped tables %v; phase-in 0.6 %v", shipped, phased)
}

// A rules file whose own defaults are not tables keeps them (today's flat
// write-down), and a phase-in then has nothing to scale: said once.
func TestEBSPhaseInWithFlatDefaults(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	_, _, info := ebsSBARun(t, func(dir string) {
		setup := filepath.Join(dir, "reporting/setup.yaml")
		write(t, setup, strings.Replace(readText(t, setup), "  coc_rate: 0.06\n", "  coc_rate: 0.06\n  dd_downgrade_share: {blocks: {deal_7: 0.6}}\n", 1))
	})
	const want = "the downgrade cost phase-in has nothing to scale"
	if strings.Count(info, want) != 1 || strings.Contains(info, "Sr. Unsecured") {
		t.Fatalf("information:\n%s", info)
	}
}
