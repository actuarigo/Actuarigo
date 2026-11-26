package generate

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

func bmaConfig(t *testing.T) *Config {
	t.Helper()
	c, err := configText(t, "generator: bma_sba\nmonths: 180\nvaluation_date: 2026-01-31\nstarting_curve:\n  values: {3m: 0.02, 1y: 0.025, 5y: 0.03, 10y: 0.035, 30y: 0.04, 40y: 0.045}\noutput: {interest: bma.yaml}\n")
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// The shifts below independently restate Schedule XXVI para 28(7)(a)-(i).
// The non-flat synthetic starting curve is not a prescribed assumption.
func TestBMASBADefinition(t *testing.T) {
	c := bmaConfig(t)
	g, p := detBuf(t, c)
	d := g.(*deterministicGen).def
	if p.Scenarios != 9 || d.Base != "forward" || !d.Annual || d.FloorAbs != nil || d.FloorShare != nil || d.CapAbs != nil {
		t.Fatalf("definition: %+v", d)
	}
	for _, s := range []string{"2026 consolidation", "transcribed 2026-11-05", "28(7)-(8)", yamlx.UnvettedNote} {
		if !strings.Contains(p.Note, s) {
			t.Errorf("header missing %q: %s", s, p.Note)
		}
	}
	base := newBuf(p)
	if err := g.Generate(1, base); err != nil {
		t.Fatal(err)
	}
	// Terminal adjustments at 3m,1y,5y,10y,30y,40y. The 5y interpolates
	// four ninths of the way from the 1y to 10y named adjustment.
	a, b := -.015+4.0/9*.005, -.005-4.0/9*.005
	shifts := [][]float64{{0, 0, 0, 0, 0, 0}, {-.015, -.015, -.015, -.015, -.015, -.015}, {.015, .015, .015, .015, .015, .015}, {0, 0, 0, 0, 0, 0}, {0, 0, 0, 0, 0, 0}, {-.015, -.015, a, -.010, -.005, -.005}, {-.005, -.005, b, -.010, -.015, -.015}, {.005, .005, -b, .010, .015, .015}, {.015, .015, -a, .010, .005, .005}}
	for k, want := range shifts {
		if d.Scenarios[k].Number != k+1 || !strings.HasPrefix(d.Scenarios[k].Name, fmt.Sprintf("(%c)", 'a'+k)) {
			t.Errorf("scenario order: %+v", d.Scenarios[k])
		}
		buf := newBuf(p)
		if err := g.Generate(k+1, buf); err != nil {
			t.Fatal(err)
		}
		for j, w := range want {
			near(t, fmt.Sprintf("scenario%d month0", k+1), buf.Rates[0][j], c.Curve.Values[j], 0)
			for _, m := range []int{120, 180} {
				near(t, fmt.Sprintf("scenario%d month%d tenor%d", k+1, m, j), buf.Rates[m][j]-base.Rates[m][j], w, 1e-12)
			}
			half := w / 2
			if k == 3 {
				half = -.015
			}
			if k == 4 {
				half = .015
			}
			near(t, fmt.Sprintf("scenario%d year5", k+1), buf.Rates[60][j]-base.Rates[60][j], half, 1e-12)
			near(t, fmt.Sprintf("scenario%d before anniversary", k+1), buf.Rates[11][j]-base.Rates[11][j], 0, 1e-12)
		}
	}
}

func TestForwardBase(t *testing.T) {
	c := bmaConfig(t)
	g, p := detBuf(t, c)
	buf := newBuf(p)
	if err := g.Generate(1, buf); err != nil {
		t.Fatal(err)
	}
	disc, err := discounts(c.Curve, c.Months+longestTerm(c.Curve.Tenors))
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []int{1, 11, 12, 60, 120, 180} {
		for j, tn := range c.Curve.Tenors {
			near(t, fmt.Sprintf("shared roll month%d %s", m, tn.Label), buf.Rates[m][j], scenarios.Quote(c.Curve.Rates, tn.Months, scenarios.ForwardCurve(disc, m)), 0)
		}
	}
	// Captured on unchanged main 2b11f294: old monthly/annual arithmetic,
	// immediate shifts, floor and tenor values remain byte-identical.
	want, err := os.ReadFile(td + "deterministic_held_main.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"", "held"} {
		t.Run("base="+base, func(t *testing.T) {
			c := load(t, "ny7_shape.config.yaml")
			raw, err := os.ReadFile(td + "ny7_shape.yaml")
			if err != nil {
				t.Fatal(err)
			}
			if base != "" {
				raw = append(raw, []byte("\nbase: "+base+"\n")...)
			}
			def := filepath.Join(t.TempDir(), "def.yaml")
			if err := os.WriteFile(def, raw, 0644); err != nil {
				t.Fatal(err)
			}
			c.Deterministic.Definition = def
			run(t, c, Options{Workers: 1})
			got, err := os.ReadFile(csvBeside(c.Output.Interest))
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got, want) {
				t.Fatal("held output differs from pre-change main")
			}
		})
	}
}

func TestDeterministicBaseValidationAndBounds(t *testing.T) {
	c := bmaConfig(t)
	for _, base := range []string{"invalid", "forward"} {
		raw := "name: synthetic\nbase: " + base + "\ngrading: monthly\nfloor: {absolute: 0.09}\ncap: {absolute: 0.10}\nscenarios: [{number: 1, steps: [{shift_immediate: 0.50}]}]\n"
		file := filepath.Join(t.TempDir(), "definition.yaml")
		if err := os.WriteFile(file, []byte(raw), 0644); err != nil {
			t.Fatal(err)
		}
		c.Generator = "deterministic"
		c.Deterministic.Definition = file
		g, p, err := Describe(c, Options{})
		if base == "invalid" {
			if err == nil || !strings.Contains(err.Error(), "base") {
				t.Fatalf("invalid base: %v", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		buf := newBuf(p)
		if err := g.Generate(1, buf); err != nil {
			t.Fatal(err)
		}
		near(t, "unbounded month0", buf.Rates[0][0], c.Curve.Values[0], 0)
		near(t, "bound after forward and shift", buf.Rates[1][0], .10, 0)
	}
}

func TestBMASBASpotOnlyAndOverride(t *testing.T) {
	c := bmaConfig(t)
	c.Curve.Rates.Type = scenarios.RatePar
	if _, _, err := Describe(c, Options{}); err == nil || !strings.Contains(err.Error(), "starting_curve must quote spot rates") {
		t.Fatalf("par error: %v", err)
	}
	c = bmaConfig(t)
	file := filepath.Join(t.TempDir(), "user.yaml")
	if err := os.WriteFile(file, []byte("name: user's definition\ngrading: annual\nscenarios: [{number: 1, steps: []}]\n"), 0644); err != nil {
		t.Fatal(err)
	}
	c.Deterministic.Definition = file
	_, p := detBuf(t, c)
	if p.Scenarios != 1 {
		t.Fatalf("custom definition ignored: %+v", p)
	}
	// Exercise files and carry the unvetted notice through the generated header.
	c = bmaConfig(t)
	if _, err := Run(context.Background(), c, Options{Workers: 1}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(c.Output.Interest)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(raw, []byte(yamlx.UnvettedNote)) {
		t.Fatal("unvetted header absent")
	}
}
