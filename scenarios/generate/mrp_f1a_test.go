package generate

import (
	"strings"
	"testing"
	"time"
)

// History through December 2024; a 2025 starting date is computed at the
// December before its year, December 2024, which the history has.
func TestAuditMRPHistoryEndingInDecember(t *testing.T) {
	h, err := readHistory(td + "ust20_history.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, date := range []string{"2025-01-31", "2025-06-30", "2025-12-31"} {
		d, _ := time.Parse("2006-01-02", date)
		got, err := naicMRP(h, d)
		if err != nil {
			t.Fatal(err)
		}
		// 0.2 median(600) + 0.3 mean(120) + 0.5 mean(36) to 2024-12 = 0.040555 -> 0.04
		if got != 0.04 {
			t.Errorf("MRP at %s = %v, want 0.04 (the blend at 2024-12, the December before 2025)", date, got)
		}
	}
}

// The blend at December 2024 on the history file, 600 months back to
// 1975-01 (python on testdata/generate/ust20_history.csv):
//
//	0.2 × median(600) 0.0593 + 0.3 × mean(120) 0.02817 + 0.5 × mean(36) 0.040488889
//	= 0.01186 + 0.008451 + 0.020244444 = 0.0405554444
//
// rounded to the nearest quarter point, 0.04. December 2023's blend is
// 0.0362502778, 0.0375: the year-early figure the engine read before.
func TestMRPClosedFormDecember2024(t *testing.T) {
	h, err := readHistory(td + "ust20_history.csv")
	if err != nil {
		t.Fatal(err)
	}
	d, _ := time.Parse("2006-01-02", "2025-06-30")
	p, err := mrpAt(h, d)
	if err != nil {
		t.Fatal(err)
	}
	if p.rate != 0.04 || p.used != 2024*12+11 || p.fallback() {
		t.Errorf("mrpAt 2025-06-30 = %+v, want 0.04 at December 2024, no fallback", p)
	}
}

func TestMRPMessages(t *testing.T) {
	h, err := readHistory(td + "ust20_history.csv")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		date string
		rate float64
		warn bool
		msg  string
	}{
		{"2025-06-30", 0.04, false, "AIRG mean reversion point: 4.00%, from the 20-year Treasury history (ust20_history.csv) at December 2024, the December before the valuation date 2025-06-30."},
		{"2024-12-31", 0.0375, false, "AIRG mean reversion point: 3.75%, from the 20-year Treasury history (ust20_history.csv) at December 2023, the December before the valuation date 2024-12-31."},
		{"2026-01-31", 0.04, true, "Warning: AIRG mean reversion point: the 20-year Treasury history (ust20_history.csv) ends at December 2024, but the standard date is December 2025 (the December before the valuation date 2026-01-31). Using December 2024 instead: 4.00%. Add the history through December 2025 to use the standard date."},
	} {
		d, _ := time.Parse("2006-01-02", c.date)
		p, err := mrpAt(h, d)
		if err != nil {
			t.Fatal(err)
		}
		msg, warn := mrpMessage(p, td+"ust20_history.csv", d)
		if p.rate != c.rate || warn != c.warn || msg != c.msg {
			t.Errorf("%s: rate %v warn %v\n%s\nwant rate %v warn %v\n%s", c.date, p.rate, warn, msg, c.rate, c.warn, c.msg)
		}
	}
}

// A history ending mid-year falls back to its latest December, and one with
// no December at or before the one needed is an error.
func TestMRPFallbackAndNoDecember(t *testing.T) {
	h := &history{}
	for m := 2020*12 + 0; m <= 2025*12+5; m++ { // 2020-01 to 2025-06
		h.months = append(h.months, m)
		h.rates = append(h.rates, 0.03)
	}
	d, _ := time.Parse("2006-01-02", "2026-09-30")
	p, err := mrpAt(h, d)
	if err != nil || p.used != 2024*12+11 || p.wanted != 2025*12+11 || p.rate != 0.03 {
		t.Errorf("history to 2025-06, valuation 2026-09: %+v, %v; want December 2024", p, err)
	}
	h.months, h.rates = h.months[12:], h.rates[12:] // 2021-01 to 2025-06
	for _, date := range []string{"2021-06-30", "2020-12-31"} {
		d, _ := time.Parse("2006-01-02", date)
		if _, err := mrpAt(h, d); err == nil {
			t.Errorf("%s: history from 2021-01 has no December 2020 or earlier; want an error", date)
		}
	}
	short := &history{months: []int{2025*12 + 0, 2025*12 + 1}, rates: []float64{0.03, 0.03}} // 2025-01, 2025-02
	d, _ = time.Parse("2006-01-02", "2027-03-31")
	if _, err := mrpAt(short, d); err == nil {
		t.Error("a history with no December at all: want an error")
	}
}

// The config's plan carries the standard-case line, which the layout's
// header records.
func TestMRPNoteInPlanAndHeader(t *testing.T) {
	g := airgGenFor(t)
	p := g.Plan()
	want := "AIRG mean reversion point: 3.75%, from the 20-year Treasury history (ust20_history.csv) at December 2023, the December before the valuation date 2024-12-31."
	if p.MRPNote != want || p.MRPWarn {
		t.Errorf("plan MRPNote %q warn %v", p.MRPNote, p.MRPWarn)
	}
	w := &writers{c: g.c, p: p}
	if h := w.header("Interest rate scenarios"); !strings.Contains(h, "# "+want+"\n") {
		t.Errorf("header lacks the MRP line:\n%s", h)
	}
}
