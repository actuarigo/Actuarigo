package period

import (
	"context"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// A close on a portfolio whose asset class reads its holdings through the
// built-in layout (as the Asset class page saves it: layout:
// builtin:legacy_holdings) looks for no file of that name: it runs with
// nothing open and gives the balances the same holdings give through a
// layout file of the built-in layout's own definition (ACT-360).
func TestCloseBuiltinHoldingsLayout(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	const explicit = "own_layout.yaml"
	files, err := assets.BuiltinLayoutFiles()
	if err != nil {
		t.Fatal(err)
	}
	own := string(files["legacy_bond_holdings.yaml"]) // the built-in layout's own definition for bonds
	if own == "" {
		t.Fatal("no built-in bond layout")
	}
	for _, c := range []struct {
		name, holdings, layout string // the class's files, relative to the model's folder
		fixture                func(*testing.T) Model
	}{
		{"ebs", "assets/holdings.csv", "assets/layout.yaml", func(t *testing.T) Model {
			model, _, _ := ebsFixture(t)
			return model
		}},
		{"us_stat", "holdings_u.csv", "../ebs/assets/layout.yaml", func(t *testing.T) Model {
			model, _ := vm20Fixture(t, `format_version: 1
basis: us_stat
horizon_years: 15
closes: closes
us_stat:
  vm20:
    npr_rates: {series: ../../us_stat/moodys_june30.csv, seed: {year: 2020, le10: 0.035, 10to20: 0.035, gt20: 0.0325}}
    prudent_estimate: pe.yaml
    asset_rules: vm20_rules.yaml
`)
			return model
		}},
	} {
		balances := func(t *testing.T, layout string) string {
			model := c.fixture(t)
			dir := filepath.Dir(model.Projection)
			// The built-in layout has no sba_category column.
			lines := strings.Split(strings.TrimSpace(readText(t, filepath.Join(dir, c.holdings))), "\n")
			for i, l := range lines {
				lines[i] = l[:strings.LastIndex(l, ",")]
			}
			write(t, filepath.Join(dir, c.holdings), strings.Join(lines, "\n")+"\n")
			write(t, filepath.Join(dir, explicit), own)
			was := "file: " + c.holdings + ", layout: " + c.layout
			raw := readText(t, model.Projection)
			if strings.Count(raw, was) != 1 {
				t.Fatalf("the fixture's class is not written %q", was)
			}
			write(t, model.Projection, strings.Replace(raw, was, "file: "+c.holdings+", layout: "+layout, 1))
			settings, err := projection.LoadSettings(model.Projection)
			if err != nil {
				t.Fatal(err)
			}
			setup, err := LoadValuation(settings, "")
			if err != nil {
				t.Fatal(err)
			}
			p, err := open(t, setup, model).New(model, "2026-01-31", "")
			if err != nil {
				t.Fatal(err)
			}
			run, err := p.Run(context.Background())
			if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
				t.Fatalf("layout %s: open %v failed %v %v\n%s", layout, run.Open, run.Failed, err, readText(t, filepath.Join(p.Dir, "requirements.yaml")))
			}
			return readText(t, filepath.Join(p.Dir, "balances.run.csv"))
		}
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var file, builtin string
			t.Run("models", func(t *testing.T) {
				t.Run("file", func(t *testing.T) { t.Parallel(); file = balances(t, explicit) })
				t.Run("builtin", func(t *testing.T) { t.Parallel(); builtin = balances(t, assets.BuiltinLegacyHoldings) })
			})
			if file == "" || builtin == "" {
				t.Fatalf("no balances: through the layout file %d bytes, through the built-in layout %d", len(file), len(builtin))
			}
			if file != builtin {
				t.Errorf("balances through the built-in layout:\n%s\nthrough the layout file:\n%s", builtin, file)
			}
		})
	}
}

// A close on a portfolio with an external class whose holdings and cash
// flows are both in the built-in columns (builtin:legacy_holdings,
// builtin:legacy_external_cashflows) runs with nothing open. The holdings
// snapshot does not list a class's cash flow files, so neither layout is
// looked for; the close still records the cash flow file among its inputs
// (ACT-360).
func TestCloseBuiltinCashflowsLayout(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	t.Parallel()
	model, _, _ := ebsFixture(t)
	dir := filepath.Dir(model.Projection)
	const row = "RMBS1,external,,900000,880000,870000,,,,,,AAA,,1500,,,4.8"
	rows := strings.Split(readText(t, "../../testdata/assets/asset_inforce_external.csv"), "\n")
	write(t, filepath.Join(dir, "assets/external.csv"), rows[0]+"\n"+row+"\n")
	var flows []string
	for i, l := range strings.Split(readText(t, "../../testdata/assets/external_cashflows.csv"), "\n") {
		// One set of cash flows for every scenario: scenario 1's, its last column dropped.
		if i == 0 || strings.HasPrefix(l, "RMBS1,") && strings.HasSuffix(l, ",1") {
			flows = append(flows, l[:strings.LastIndex(l, ",")])
		}
	}
	write(t, filepath.Join(dir, "assets/external_flows.csv"), strings.Join(flows, "\n")+"\n")
	class := "      - {name: fw_7, file: assets/holdings.csv, layout: assets/layout.yaml, assumptions: assets/class_assumptions.yaml}\n"
	raw := readText(t, model.Projection)
	if strings.Count(raw, class) != 1 {
		t.Fatal("the fixture's class is not written as expected")
	}
	write(t, model.Projection, strings.Replace(raw, class, class+"      - {name: rmbs, type: external, file: assets/external.csv, layout: builtin:legacy_holdings, assumptions: assets/class_assumptions.yaml, cashflows: [{file: assets/external_flows.csv, layout: builtin:legacy_external_cashflows}]}\n", 1))
	settings, err := projection.LoadSettings(model.Projection)
	if err != nil {
		t.Fatal(err)
	}
	setup, err := LoadValuation(settings, "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := open(t, setup, model).New(model, "2026-01-31", "")
	if err != nil {
		t.Fatal(err)
	}
	run, err := p.Run(context.Background())
	if err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("open %v failed %v %v\n%s", run.Open, run.Failed, err, readText(t, filepath.Join(p.Dir, "requirements.yaml")))
	}
	inputs := readText(t, filepath.Join(p.Dir, "inputs.csv"))
	if !strings.Contains(inputs, "external_flows.csv") || strings.Contains(inputs, "builtin:") {
		t.Errorf("the close's inputs:\n%s", inputs)
	}
	was := scalar(t, p.Dir, "ebs/bel/block=deal_7")
	// Changed cash flows: taken up, not answered from the earlier run.
	for i := range flows {
		if i > 0 && flows[i] != "" {
			f := strings.Split(flows[i], ",")
			v, err := strconv.ParseFloat(f[3], 64)
			if err != nil {
				t.Fatal(err)
			}
			f[3] = strconv.FormatFloat(v/2, 'f', 2, 64)
			flows[i] = strings.Join(f, ",")
		}
	}
	write(t, filepath.Join(dir, "assets/external_flows.csv"), strings.Join(flows, "\n")+"\n")
	if ch, err := p.InputsChanged(); err != nil || len(ch) != 1 {
		t.Errorf("changed inputs %+v %v", ch, err)
	}
	if err := p.RefreshFromModel(""); err != nil {
		t.Fatal(err)
	}
	if run, err = p.Run(context.Background()); err != nil || len(run.Open) > 0 || len(run.Failed) > 0 {
		t.Fatalf("again: open %v failed %v %v", run.Open, run.Failed, err)
	}
	if now := scalar(t, p.Dir, "ebs/bel/block=deal_7"); now == was {
		t.Errorf("the reserve %v is the same at half the class's interest", now)
	}
}
