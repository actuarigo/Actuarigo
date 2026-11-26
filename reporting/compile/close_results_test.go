package compile

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

func TestUF1cEntityNotValued(t *testing.T) {
	var c compiler
	const (
		basis   = "us_stat"
		product = "iul"
		reason  = "Actuarigo has no VM-20 net premium reserve for indexed universal life"
	)
	date := func(day int) time.Time { return time.Date(2025, time.January, day, 0, 0, 0, 0, time.UTC) }
	for _, x := range []struct {
		entity, block string
		day           int
	}{{"west", "block1", 1}, {"east", "block2", 4}, {"west", "block3", 2}} {
		c.addEntityLeftOut(basis, x.entity, product, reason, date(x.day))
		c.counts.notValued(basis, x.entity, x.block, "VM-20", reason, 1)
	}
	rows := []EntityNotValued{
		{Basis: basis, Entity: "west", Reason: reason, Count: 2, Text: "2 indexed universal life records issued 2025-01-01 to 2025-01-02 are not valued: " + reason + "."},
		{Basis: basis, Entity: "east", Reason: reason, Count: 1, Text: "1 indexed universal life record issued 2025-01-04 is not valued: " + reason + "."},
	}
	if got := c.entityNotValued(); !slices.Equal(got, rows) {
		t.Errorf("entities read back %+v, want %+v", got, rows)
	}
}

func TestEntityNotValuedCountsSharedRefusalAcrossProducts(t *testing.T) {
	var c compiler
	const reason = "Actuarigo values secondary guarantees on AG 38 Method I only"
	for _, product := range []struct {
		name  string
		count int
	}{{"iul", 2}, {"ul", 3}} {
		for range product.count {
			c.addEntityLeftOut("us_stat", "co", product.name, reason, time.Time{})
		}
		c.counts.notValued("us_stat", "co", product.name, "AG 38", reason, product.count)
	}
	for range 20 {
		rows := c.entityNotValued()
		if len(rows) != 1 || rows[0].Count != 5 || rows[0].Text != "5 records are not valued: "+reason+"." {
			t.Fatalf("mixed-product refusal: %+v", rows)
		}
	}
}

func TestUF1cUnreadableNPRSeries(t *testing.T) {
	for _, name := range []string{"absent", "directory"} {
		t.Run(name, func(t *testing.T) {
			series := t.TempDir()
			if name == "absent" {
				series = filepath.Join(series, "moodys.csv")
			}
			setup := vm20Setup(t, func(ch *reporting.ChapterChoices) {
				ch.NPRRates.Series = series
			})
			_, _, rep := vm20Run(t, setup, vm20Model(t))
			for _, group := range []string{"tb/term", "wb/all_other", "ub/ulsg"} {
				id := "us_stat/vm20.npr/unit=" + group
				got := vm20Out(t, rep, id)
				if got.CloseInput != (CloseInput{Reason: ReserveNoMoodysSeries, Ref: "series"}) || !strings.Contains(got.NotComputed, "cannot be read") {
					t.Errorf("%s: typed NPR input %+v, diagnostic %q", group, got.CloseInput, got.NotComputed)
				}
			}
		})
	}
}

func TestUF1cScenarioReasons(t *testing.T) {
	m := setsModel(t, "", 0)
	p := load(t, registry(t), write(t, t.TempDir(), "plan.yaml", `format_version: 1
regime: s
settings:
  - {name: chosen, kind: text, values_from: market.curves}
steps:
  - {id: market, kind: snapshot, source: market, curves: [setting.chosen], shocks: alt}
  - {id: alt, kind: run, scenarios: market.alt}
  - {id: unknown, kind: run, scenarios: market.unknown}
`))
	setup := reporting.Setup{Settings: map[string]map[string]any{"s": {"chosen": "chosen"}}}
	market := write(t, t.TempDir(), "market.yaml", `format_version: 1
valuation_date: 2026-01-31
curves:
  - {name: chosen, values: {1y: 0.03}}
  - {name: other, values: {1y: 0.03}}
shock_sets:
  alt: {curve: other, deterministic: bma_sba}
`)
	in := Inputs{Files: map[string][]string{"market": {market}}, ScenarioSets: t.TempDir()}
	_, req, err := Compile(setup, []*plan.Plan{p}, m, in)
	if err != nil || len(req.CloseInputs) != 0 {
		t.Fatalf("invalid scenario configuration classified as missing file: %+v, %v", req.CloseInputs, err)
	}
	sentences := strings.Join(req.Sentences(), "\n")
	for _, s := range []string{"snapshot step selects starting curve chosen", "unknown is neither a curve"} {
		if !strings.Contains(sentences, s) {
			t.Errorf("expected diagnostic %q in %s", s, sentences)
		}
	}
	in.Files = nil
	_, req, err = Compile(setup, []*plan.Plan{p}, m, in)
	if err != nil || len(req.CloseInputs) != 2 {
		t.Fatalf("missing market snapshot close inputs: %+v, %v", req.CloseInputs, err)
	}
	for _, c := range req.CloseInputs {
		if c.Input.Reason != ReserveNoScenarioFile || !strings.Contains(c.Diagnostic, "no market snapshot is named") {
			t.Errorf("missing market snapshot: %+v", c)
		}
	}
}
