//go:build e2e

package e2e

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reinsurance"
)

// act175Projection is the browser fixture's reinsured preneed line alone,
// valued 2026-01-31 over five years: a run of it is quick.
var act175Projection = `valuation_date: 2026-01-31
horizon_years: 5
time_step: monthly
scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}
lines_of_business:
  - {name: preneed_re, product: preneed, inforce: modelpoints.csv, inforce_layout: inforce/actuarigo_standard.yaml, assumptions: liability_assumptions.yaml, reinsurance: reinsurance_preneed.yaml, reserve_method: pv_cash_flows}
`

// ACT-175 (K70) through the app: on a treaty's page, Takes effect on a
// date before the projection's valuation date saves, reopens as saved,
// loads, and the projection's Run finishes with the treaty in force from
// the first month and no inception settlement. Recapture on a date before
// the valuation date saves and runs with nothing ceded. A recapture on or
// before the start date is refused at Save, with why. On main both runs
// stopped: "effective ... is before the valuation date", "recapture_date
// ... is not after the valuation date".
func TestTreatyDatesBeforeValuationRun(t *testing.T) {
	e := newEnvWith(t, act175Projection)
	// The fixture's sensitivities name lines this projection leaves out.
	out := filepath.Join(e.td, "out")
	if err := os.WriteFile(filepath.Join(e.td, "e2e_run.yaml"), []byte("projection: e2e_projection.yaml\nnonforfeiture: none\nfinancials: financials.yaml\nout: "+out+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	const name = "coins_mp5_50"
	file := filepath.Join(e.td, "reinsurance_preneed.yaml")

	// A start before the valuation date.
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.openTreaty(name)
	e.seg("Takes effect", "date")
	e.typeIn(`#treaty-page input[aria-label='Takes effect on']`, "2025-06-30")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("Takes effect 2025-06-30 not saved: %s", msg)
	}
	if b := treatyBlock(e.readFile("reinsurance_preneed.yaml"), name); !regexp.MustCompile(`effective: "?2025-06-30"?`).MatchString(b) {
		t.Fatalf("the saved treaty:\n%s", b)
	}
	// Reopened from the disk: the page shows the saved date.
	e.reload()
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.openTreaty(name)
	var shown string
	e.js(`(document.querySelector("#treaty-page input[aria-label='Takes effect on']") || {}).value || ""`, &shown)
	if shown != "2025-06-30" {
		t.Errorf("reopened, Takes effect on shows %q", shown)
	}
	// The loaded model: the file the run reads holds the date.
	ts, err := reinsurance.Load(file)
	if err != nil {
		t.Fatal(err)
	}
	if c := ts.Treaties[0]; c.Name != name || c.Effective == nil || c.Effective.String() != "2025-06-30" || ts.Treaties[1].Effective != nil {
		t.Fatalf("loaded: %+v", c)
	}
	e.open("/projection")
	e.pressRun()
	started := act175Ceded(t, out, name)
	if started.rows == 0 || started.ceded == 0 || started.settled != 0 {
		t.Errorf("started before the valuation date: %+v (want ceded from the first month, no inception settlement)", started)
	}
	if started.firstMonthCeded == 0 {
		t.Errorf("nothing ceded in the first month: %+v", started)
	}

	// A recapture before the valuation date, back to always in force.
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.openTreaty(name)
	e.seg("Takes effect", "always")
	e.typeIn(`#treaty-page [data-row='recapture_date'] input`, "2025-12-31")
	if msg := e.treatySave(); msg != "" {
		t.Fatalf("Recapture 2025-12-31 not saved: %s", msg)
	}
	if b := treatyBlock(e.readFile("reinsurance_preneed.yaml"), name); !regexp.MustCompile(`recapture_date: "?2025-12-31"?`).MatchString(b) || strings.Contains(b, "effective") {
		t.Fatalf("the saved treaty:\n%s", b)
	}
	e.open("/projection")
	e.pressRun()
	if gone := act175Ceded(t, out, name); gone.rows == 0 || gone.ceded != 0 || gone.settled != 0 {
		t.Errorf("recaptured before the valuation date: %+v (want nothing ceded or settled)", gone)
	}

	// A recapture on or before the start: refused at Save, the file as it was.
	before := e.readFile("reinsurance_preneed.yaml")
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.openTreaty(name)
	e.seg("Takes effect", "date")
	e.typeIn(`#treaty-page input[aria-label='Takes effect on']`, "2026-01-15")
	if msg := e.treatySave(); !strings.Contains(msg, "would never cede") {
		t.Errorf("a recapture before the start: the page says %q", msg)
	}
	if now := e.readFile("reinsurance_preneed.yaml"); now != before {
		t.Errorf("the refused save changed the file:\n%s", now)
	}
}

type act175Totals struct {
	rows                            int
	ceded, firstMonthCeded, settled float64
}

// act175Ceded totals a treaty's ceded premiums and death benefits, those
// in the first month, and its settlements (initial premium, commission,
// recapture payment) over the run's reinsurance_cashflows.csv.
func act175Ceded(t *testing.T, out, treaty string) act175Totals {
	t.Helper()
	f, err := os.Open(filepath.Join(out, "preneed_re", "reinsurance_cashflows.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	col := map[string]int{}
	for i, h := range rows[0] {
		col[h] = i
	}
	num := func(r []string, k string) float64 {
		i, ok := col[k]
		if !ok || r[i] == "" {
			return 0
		}
		v, err := strconv.ParseFloat(r[i], 64)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	var tot act175Totals
	for _, r := range rows[1:] {
		if r[col["treaty"]] != treaty || r[col["group"]] == "ALL" {
			continue
		}
		tot.rows++
		c := num(r, "ceded_premiums") + num(r, "ceded_death_benefits")
		tot.ceded += c
		if r[col["month"]] == "1" {
			tot.firstMonthCeded += c
		}
		tot.settled += num(r, "initial_premium") + num(r, "ceding_commission") + num(r, "recapture_payment")
	}
	return tot
}
