package gui

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A universal life sensitivity's deficit interest rate applies only with
// charges at zero account value run as a deficit (the loader refuses it
// beside Waive charges). The schema has the page take it out of the file
// when the choice moves away, and a save that would still leave it there
// is refused, the runnable file kept byte for byte (ACT-165, K67).

const ulsgBase = "liability_assumptions_ulsg.yaml"

// ulsgSensServer is a server whose run's sensitivities file names each of
// overrides as the ulsg line's.
func ulsgSensServer(t *testing.T, td string, overrides ...string) *Server {
	t.Helper()
	body := "format_version: 2\n\nsensitivities:\n"
	for i, p := range overrides {
		body += fmt.Sprintf("  - name: k67_%d\n    lines:\n      ulsg: %s\n", i, p)
	}
	if err := os.WriteFile(filepath.Join(td, "k67_sensitivities.yaml"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	run := filepath.Join(td, "k67_run.yaml")
	if err := os.WriteFile(run, []byte("projection: projection.yaml\nsensitivities: k67_sensitivities.yaml\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return &Server{prefs: prefs{RunFile: run}}
}

func writeFile(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestDeficitRateDropsWithItsChoice(t *testing.T) {
	var f *assumptionField
	for i := range assumptionFields {
		if assumptionFields[i].Key == "universal_life.deficit_interest_rate" {
			f = &assumptionFields[i]
		}
	}
	if f == nil || f.DependsOn == nil {
		t.Fatal("universal_life.deficit_interest_rate has no dependency")
	}
	if d := f.DependsOn; d.Key != "universal_life.zero_av_charges" || len(d.Values) != 1 || d.Values[0] != "deficit" || !d.Drop || d.Keep {
		t.Fatalf("deficit rate's dependency %+v, want dropped off zero_av_charges: deficit", *d)
	}
}

func TestSensDeficitRateSaves(t *testing.T) {
	td := copyTree(t)
	child := filepath.Join(td, "sens", "k67_ulsg.yaml")
	stub := "format_version: 2\nextends: ../" + ulsgBase + "\n"
	writeFile(t, child, stub)
	baseBytes := readBytesT(t, filepath.Join(td, ulsgBase))
	s := ulsgSensServer(t, td, child)
	one := func(v any) []any { return []any{map[string]any{"when": map[string]any{}, "value": v}} }
	save := func(values map[string]any, overrides, blanked []string) map[string]any {
		t.Helper()
		d := apiGetDoc(t, s, docLiability, child, "ul")
		req := reqFrom(d, "ul")
		for k, v := range values {
			req.Values[k] = v
		}
		req.Overrides = overrides
		req.Blanked = blanked
		return apiSaveDoc(t, s, req)
	}
	loads := func(stage string) *assumptions.Basis {
		t.Helper()
		b, err := assumptions.LoadBasisWith(child, s.runLiabilityOptions())
		if err != nil {
			t.Fatalf("%s: the saved file does not load: %v", stage, err)
		}
		return b
	}
	const (
		freq    = "universal_life.test_frequency"
		zero    = "universal_life.zero_av_charges"
		deficit = "universal_life.deficit_interest_rate"
	)

	// Annually, Run a deficit, 3%: saved, loads, the three keys written.
	out := save(map[string]any{freq: "annual", zero: "deficit", deficit: one(0.03)}, []string{freq, zero, deficit}, nil)
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("annual deficit not saved: %v", out)
	}
	b := loads("annual deficit")
	if u := b.UniversalLife; u.SGTestFrequency != assumptions.SGTestAnnual || u.ZeroAVCharges != assumptions.SGDeficit || rateOf(u.DeficitInterestRate) != 0.03 {
		t.Fatalf("annual deficit loads as %v %v %v", u.SGTestFrequency, u.ZeroAVCharges, rateOf(u.DeficitInterestRate))
	}
	runnable := readBytesT(t, child)
	for _, want := range []string{"test_frequency: annual", "zero_av_charges: deficit", "deficit_interest_rate: 0.03"} {
		if !strings.Contains(string(runnable), want) {
			t.Fatalf("missing %q in\n%s", want, runnable)
		}
	}

	// The historical submission: Monthly and Waive, the hidden 3% still
	// sent. Refused, the runnable file kept byte for byte, the field named
	// in the page's words.
	out = save(map[string]any{freq: "monthly", zero: "waive", deficit: one(0.03)}, []string{freq, zero, deficit}, nil)
	if out["saved"] != false || out["ok"] != false {
		t.Fatalf("the unloadable save was not refused: %v", out)
	}
	msg := fmt.Sprint(out["errors"])
	if !strings.Contains(msg, "Deficit interest rate") || strings.Contains(msg, "deficit_interest_rate") {
		t.Fatalf("refusal does not name the field in the page's words: %s", msg)
	}
	if got := readBytesT(t, child); !bytes.Equal(got, runnable) {
		t.Fatalf("a refused save changed the file:\n%s", got)
	}

	// What the page now sends: the rate taken out with its choice. Every
	// key equals the base's, so the file is the stub again.
	out = save(map[string]any{freq: "monthly", zero: "waive", deficit: nil}, []string{freq, zero}, nil)
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("monthly waive not saved: %v", out)
	}
	if got := string(readBytesT(t, child)); got != stub {
		t.Fatalf("monthly waive wrote\n%s\nwant the stub", got)
	}
	if u := loads("monthly waive").UniversalLife; u.ZeroAVCharges != assumptions.SGWaive || u.SGTestFrequency != assumptions.SGTestMonthly {
		t.Fatalf("monthly waive loads as %v %v", u.SGTestFrequency, u.ZeroAVCharges)
	}

	// Back to Run a deficit: written again, loads.
	out = save(map[string]any{zero: "deficit", deficit: one(0.03)}, []string{zero, deficit}, nil)
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("back to deficit not saved: %v", out)
	}
	if u := loads("back to deficit").UniversalLife; u.ZeroAVCharges != assumptions.SGDeficit || rateOf(u.DeficitInterestRate) != 0.03 {
		t.Fatalf("back to deficit loads as %v %v", u.ZeroAVCharges, rateOf(u.DeficitInterestRate))
	}

	// An inherited rate: a base that runs a deficit at 2%. Waive in the
	// sensitivity alone would inherit the rate and not load: refused.
	defBase := filepath.Join(td, "k67_deficit_base.yaml")
	text := strings.Replace(string(baseBytes), "\nuniversal_life:\n", "\nuniversal_life:\n  zero_av_charges: deficit\n  deficit_interest_rate: 0.02\n", 1)
	writeFile(t, defBase, text)
	child2 := filepath.Join(td, "sens", "k67_ulsg_inherited.yaml")
	stub2 := "format_version: 2\nextends: ../k67_deficit_base.yaml\n"
	writeFile(t, child2, stub2)
	s = ulsgSensServer(t, td, child, child2)
	child = child2
	out = save(map[string]any{zero: "waive"}, []string{zero}, nil)
	if out["saved"] != false {
		t.Fatalf("waive over an inherited rate was not refused: %v", out)
	}
	if got := string(readBytesT(t, child)); got != stub2 {
		t.Fatalf("a refused save changed the file:\n%s", got)
	}
	// The page's submission: the inherited rate written as none.
	out = save(map[string]any{zero: "waive", deficit: nil}, []string{zero, deficit}, []string{deficit})
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("waive with the inherited rate removed not saved: %v", out)
	}
	got := string(readBytesT(t, child))
	if !strings.Contains(got, "zero_av_charges: waive") || !strings.Contains(got, "deficit_interest_rate: ~") {
		t.Fatalf("inherited removal wrote\n%s", got)
	}
	if u := loads("inherited waive").UniversalLife; u.ZeroAVCharges != assumptions.SGWaive || u.DeficitInterestRate.IsSet() {
		t.Fatalf("inherited waive loads as %v %v", u.ZeroAVCharges, rateOf(u.DeficitInterestRate))
	}
	// Reset to Base: the file back to the stub, the base's 2% deficit.
	out = save(map[string]any{zero: "deficit", deficit: one(0.02)}, []string{}, nil)
	if out["saved"] != true || out["ok"] != true {
		t.Fatalf("reset to base not saved: %v", out)
	}
	if got := string(readBytesT(t, child)); got != stub2 {
		t.Fatalf("reset to base wrote\n%s", got)
	}

	// The bases were never written.
	if !bytes.Equal(readBytesT(t, filepath.Join(td, ulsgBase)), baseBytes) {
		t.Fatal("a sensitivity save changed the ulsg base")
	}
	if string(readBytesT(t, defBase)) != text {
		t.Fatal("a sensitivity save changed the deficit base")
	}
}

// rateOf is a rate's one value for every policy (0 when not set).
func rateOf(v assumptions.Varying[float64]) float64 {
	if xs := v.Values(); len(xs) > 0 {
		return xs[0]
	}
	return 0
}

func readBytesT(t *testing.T, p string) []byte {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
