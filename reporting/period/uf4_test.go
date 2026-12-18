package period

import (
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/goccy/go-yaml"
)

func uf4Markets(t *testing.T, dir string) string {
	t.Helper()
	proj := filepath.Join(dir, "projection.yaml")
	write(t, proj, strings.Replace(readText(t, proj), "run: 1}", "index: uf4/index.yaml, run: 1}", 1))
	var market struct {
		IndexFunds    map[string]string `yaml:"index_funds"`
		OptionPricing struct {
			RiskFree float64                       `yaml:"risk_free"`
			Indices  map[string]map[string]float64 `yaml:"indices"`
		} `yaml:"option_pricing"`
	}
	if err := yaml.Unmarshal([]byte(readText(t, filepath.Join(dir, "uf4/market.yaml"))), &market); err != nil {
		t.Fatal(err)
	}
	flow := func(x any) string {
		t.Helper()
		raw, err := yaml.MarshalWithOptions(x, yaml.Flow(true))
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(raw))
	}
	val := filepath.Join(dir, "valuation.yaml")
	raw := strings.Replace(readText(t, val), "  vm20:\n", "  vm20:\n    index_funds: "+flow(market.IndexFunds)+"\n", 1)
	write(t, val, raw+"    us_stat:\n      vm20:\n        option_pricing: "+flow(market.OptionPricing)+"\n")
	return ", ag35_pricing: " + flow(map[string]any{"risk_free": market.OptionPricing.RiskFree, "by_index": market.OptionPricing.Indices})
}

func TestUF4ValuesAllProductsTogether(t *testing.T) {
	if testing.Short() {
		t.Skip("-short")
	}
	var additions []refusedAddition
	var optionMarket string
	combined, m, dir := allProductsRun(t, func(t *testing.T, dir string) {
		optionMarket = uf4Markets(t, dir)
		additions = readAllProductsAdditions(t, dir, "uf4").Lines
		addAllProductsLines(t, dir, additions)
	})
	if len(combined.res.Failed) > 0 {
		t.Fatalf("failed: %v", combined.res.Failed)
	}
	settings, err := projection.LoadSettings(m.Projection)
	if err != nil {
		t.Fatal(err)
	}
	expected, valued := 0, 0
	for _, line := range settings.Lines {
		expected += len(lineRecords(t, m.Projection, line.Name, nil))
	}
	for _, counts := range combined.req.Records {
		valued += counts.Valued
		if len(counts.NotValued) > 0 {
			t.Errorf("%s %s: %+v", counts.Block, counts.Method, counts.NotValued)
		}
	}
	if valued == 0 || valued != expected {
		t.Errorf("valued %d of %d records", valued, expected)
	}
	t.Logf("first close valued %d of %d records", valued, expected)
	for _, ln := range combined.info {
		if strings.Contains(ln, "not valued") {
			t.Errorf("the information says %q", ln)
		}
	}
	if len(additions) != 13 {
		t.Fatalf("got %d lines of valued additions, want 13", len(additions))
	}
	rows := map[string]map[string]string{}
	for _, row := range combined.rows {
		rows[row["policy"]] = row
	}
	writeChapterBasis(t, dir, optionMarket)
	raw := readText(t, m.Projection)
	head, _, _ := strings.Cut(raw, "valuations:\n")
	head += "scenarios: {interest: ../ebs/assets/interest_scenarios.yaml, index: uf4/index.yaml, run: 1}\n"
	for _, addition := range additions {
		line := addition.Line["name"]
		product := addition.Line["product"]
		t.Run(addition.Case, func(t *testing.T) {
			standalone := func(npr bool) string {
				t.Helper()
				fields := make(map[string]string, len(addition.Line))
				for key, value := range addition.Line {
					fields[key] = value
				}
				if npr {
					fields["reserve_method"], fields["statutory_basis"] = "us_stat", "npr_basis/basis.yaml"
				}
				body, err := yaml.MarshalWithOptions(fields, yaml.Flow(true))
				if err != nil {
					t.Fatal(err)
				}
				filename := fmt.Sprintf("uf4_%s_%t.yaml", line, npr)
				return write(t, filepath.Join(dir, filename), head+"lines_of_business:\n  - "+string(body))
			}
			legacy := lineRecords(t, m.Projection, line, legacyRecord(product))
			var modern []string
			if vm20Line(product) {
				modern = lineRecords(t, m.Projection, line, vm20Record)
			}
			expected := 1
			if addition.Case == "iul_sg" {
				expected = 2
			}
			if len(legacy)+len(modern) != expected {
				t.Fatalf("got %d legacy and %d VM-20 records, want %d in total", len(legacy), len(modern), expected)
			}
			if len(legacy) > 0 {
				got := lineReserves(t, combined.p.Dir, "us_stat/legacy.reserve_pre/block="+addition.Block)[line]
				want := todaysTotal(t, standalone(false), line, legacyRecord(product)).OpeningReserve
				if !near(got, want) || !(want > 0) {
					t.Errorf("legacy reserve = %g, isolated record = %g", got, want)
				}
				if addition.Case == "fia_mva" && math.Abs(got-uf2bFIAMVAOpening) > 1e-6 {
					t.Errorf("original UF2b FIA with market value adjustment = %.6f, want %.6f", got, uf2bFIAMVAOpening)
				}
				t.Logf("%v: legacy reserve %.10f", legacy, got)
			}
			for _, id := range modern {
				row, ok := rows[id]
				if !ok {
					t.Fatalf("missing VM-20 reserve for %s", id)
				}
				want := todaysTotal(t, standalone(true), line, func(mp *projection.ModelPoint) bool { return mp.ID == id })
				gross, net := number(t, row["npr_pre_reinsurance"]), number(t, row["minimum_npr"])
				wantNet := want.OpeningReserve
				if want.NPR != nil {
					wantNet -= want.NPR.OpeningCredit
				}
				if !near(gross, want.OpeningReserve) || !near(net, wantNet) || !(net > 0) {
					t.Errorf("%s: gross/net NPR %g/%g, isolated %g/%g", id, gross, net, want.OpeningReserve, wantNet)
				}
				t.Logf("%s: gross/net VM-20 NPR %.6f/%.6f", id, gross, net)
			}
		})
	}
}
