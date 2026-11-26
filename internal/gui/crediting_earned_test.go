package gui

import "testing"

// A crediting source on the earned rate writes earned_rate (the word, or
// the pool map's portfolio and income) with its scalar and spread; a held
// stub drops the renewal rate.
func TestEmitCreditingEarned(t *testing.T) {
	got, err := emitCrediting(map[string]any{"guarantee_months": 12,
		"stub":    map[string]any{"rate": 0.04},
		"issue":   map[string]any{"earned_rate": map[string]any{"portfolio": "ALL", "income": "gross"}, "spread": -0.01},
		"renewal": map[string]any{"earned_rate": "portfolio", "scalar": 0.9, "spread": -0.015}, "floor": 0.01})
	if err != nil {
		t.Fatal(err)
	}
	if want := "{guarantee_months: 12, stub: {rate: 0.04}, issue: {earned_rate: {portfolio: ALL, income: gross}, spread: -0.01}, renewal: {earned_rate: portfolio, scalar: 0.9, spread: -0.015}, floor: 0.01}"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	got, err = emitCrediting(map[string]any{"guarantee_months": 12, "stub": map[string]any{"rate": 0.04}, "hold_stub": true, "floor": 0.01})
	if want := "{guarantee_months: 12, stub: {rate: 0.04}, floor: 0.01, hold_stub: true}"; err != nil || got != want {
		t.Errorf("held: got %s (%v), want %s", got, err, want)
	}
}
