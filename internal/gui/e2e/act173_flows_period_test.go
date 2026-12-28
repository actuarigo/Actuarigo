//go:build e2e

package e2e

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/projection"
)

// periodState is the cash flow format's "Each row's period is a" as step 3
// shows it: the radio on, the rows drawn for date and month, and the
// column the drawn one reads.
type periodState struct {
	Choice, Column string
	Date, Month    bool
}

func (e *env) periodState() periodState {
	e.t.Helper()
	var s periodState
	e.js(`(() => { const on = document.querySelector("#w-time input:checked"), d = document.querySelector('#step-3 [data-from="date"]'), m = document.querySelector('#step-3 [data-from="month"]');
		const s = d || m; return { Choice: on ? on.value : "", Date: !!d, Month: !!m, Column: s ? s.selectedOptions[0].textContent.split("  —  ")[0] : "" }; })()`, &s)
	return s
}

// ACT-173 (K05): a cash flow format whose period column is a date is moved
// to a projection month column. The choice stays while its column is
// picked, saves as the month alone (every other line as it was), and shows
// again when the format is reopened from disk. The run that reads the
// month column has the run's numbers from the date column (the control:
// the same file's two columns name the same months).
func TestFlowsPeriodMovesToMonth(t *testing.T) {
	e, model := newStarterEnv(t, "assets_coverage")
	addExternalClass(t, model)
	// external_flows.csv has a month column; the model is valued at
	// 2026-01-31, so month n is 2026-01 plus n months.
	csvPath := filepath.Join(model, "external_flows.csv")
	valued, n := time.Date(2026, 1, 31, 0, 0, 0, 0, time.UTC), 0
	body := regexp.MustCompile(`(?m)^([^,]+),(\d+),`).ReplaceAllStringFunc(readText(t, csvPath), func(s string) string {
		n++
		p := strings.Split(s, ",")
		month, _ := strconv.Atoi(p[1])
		return p[0] + "," + projection.AddMonths(valued, month).Format("2006-01-02") + "," + p[1] + ","
	})
	body = strings.Replace(body, "asset_id,month,", "asset_id,date,month,", 1)
	if n == 0 || !strings.HasPrefix(body, "asset_id,date,month,") {
		t.Fatalf("the dated file:\n%.300s", body)
	}
	writeTo(t, csvPath, body)
	format := filepath.Join(model, "formats", "external_flows.yaml")
	byDate := strings.Replace(readText(t, format), "month: {column: month}", "date: {column: date}", 1)
	writeTo(t, format, byDate)
	control := flowsRun(t, model)

	route := "/assets/formats/edit?layout=" + enc(format) + "&sample=" + enc(csvPath) + "&step=3"
	e.open(route)
	e.wait(`!!document.querySelector('#step-3 [data-from="date"]')`)
	if s := e.periodState(); s != (periodState{"date", "date", true, false}) {
		t.Fatalf("the format by date opens as %+v", s)
	}
	e.clickSel(`[data-choice="w-time:month"]`)
	e.wait(`!!document.querySelector('#step-3 [data-from="month"]')`)
	e.js(`(async () => { `+wizJS+` await sleep(900); return true; })()`, nil) // past the preview's redraw
	if s := e.periodState(); s != (periodState{"month", "Not in this file", false, true}) {
		t.Fatalf("Projection month chosen, the step shows %+v", s)
	}
	// Back to Date and to Projection month again, before anything is saved.
	e.clickSel(`[data-choice="w-time:date"]`)
	e.wait(`!!document.querySelector('#step-3 [data-from="date"]')`)
	e.clickSel(`[data-choice="w-time:month"]`)
	e.wait(`!!document.querySelector('#step-3 [data-from="month"]')`)
	e.js(`(async () => { `+wizJS+`
		const o = [...q('#step-3 [data-from="month"]').options].find((x) => x.textContent.startsWith("month  —"));
		await choose('#step-3 [data-from="month"]', o.value);
		await settled();
		return true; })()`, nil)
	e.js(`document.getElementById("w-save").click()`, nil)
	e.wait(`location.hash.startsWith("#/assets/formats?layout=")`)

	if d := lineDiff([]byte(byDate), []byte(readText(t, format))); len(d) != 2 || !regexp.MustCompile(`month:\s+\{column: month\}`).MatchString(d[0]) || !strings.HasPrefix(strings.TrimSpace(d[1][1:]), "date:") {
		t.Errorf("the save changed more than the period:\n%q", d)
	}
	if _, err := assets.LoadLayout(format); err != nil {
		t.Fatal(err)
	}
	if d := differing(control, flowsRun(t, model)); len(d) > 0 {
		t.Errorf("read by month, these differ from the run by date: %v", d)
	}
	// The comparison sees the period: other months move the results.
	writeTo(t, csvPath, regexp.MustCompile(`(?m)^([^,]+,[^,]+),(\d+),`).ReplaceAllString(body, "$1,1$2,"))
	if len(differing(control, flowsRun(t, model))) == 0 {
		t.Error("the run does not depend on the flows' months")
	}
	writeTo(t, csvPath, body)

	// Reopened from disk, twice.
	for range 2 {
		e.open("/assets/formats")
		e.reload()
		e.open(route)
		e.wait(`!!document.querySelector("#w-time input:checked")`)
		if s := e.periodState(); s != (periodState{"month", "month", false, true}) {
			t.Errorf("reopened as %+v", s)
		}
	}
	e.noErrors("the period by month")
}

// A new cash flow format keeps the period chosen, too, over the one its
// sample's headers suggest.
func TestFlowsPeriodNewFormat(t *testing.T) {
	e, model := hmEnv(t)
	writeTo(t, filepath.Join(model, "external_flows.csv"), "asset_id,date,month,interest,principal\nX01,2027-01-31,12,50000,0\nX01,2028-01-31,24,50000,1000000\n")
	e.open("/assets/formats/new?record=external_cashflows")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.js(`document.querySelector("#step-1 button.primary").click()`, nil)
	e.pickSample(nil, "external_flows.csv")
	e.wait(`!!document.querySelector('#step-3 [data-from="date"]')`)
	e.clickSel(`[data-choice="w-time:month"]`)
	e.wait(`!!document.querySelector('#step-3 [data-from="month"]')`)
	// The sample read again (its first row, off and on) suggests again.
	for _, v := range []string{"no", "yes"} {
		e.js(`(async () => { `+wizJS+` await choose("#w-header", "`+v+`"); await sleep(500); return true; })()`, nil)
		e.quietPage()
	}
	if s := e.periodState(); s.Choice != "month" || s.Date {
		t.Errorf("the sample read again, the step shows %+v", s)
	}
	e.noErrors("a new format's period")
}

// addExternalClass adds the holdings mappings fixture's external assets and
// their cash flows to the coverage example, whose annuity line and strategy
// make a run project them (the fixture alone has no liabilities, and a
// portfolio with none to back is left unprojected).
func addExternalClass(t *testing.T, model string) {
	t.Helper()
	from := "../../../testdata/holdings_mappings"
	for _, n := range []string{"external.csv", "external_flows.csv", "formats/external.yaml", "formats/external_flows.yaml"} {
		writeTo(t, filepath.Join(model, n), readText(t, filepath.Join(from, n)))
	}
	writeTo(t, filepath.Join(model, "external_assumptions.yaml"), "format_version: 3\n\ndefaults:\n  rate: 0.002\n")
	insert := func(name, at, text string) {
		p := filepath.Join(model, name)
		before := readText(t, p)
		if strings.Count(before, at) != 1 {
			t.Fatalf("%s: not one %q", name, at)
		}
		writeTo(t, p, strings.Replace(before, at, text+at, 1))
	}
	insert("assets/portfolio_assumptions.yaml", "  - {kind: mortgages, value: 3}\n", "  - {kind: external, value: never}\n")
	insert("projection.yaml", "\nasset_strategies:", `      - name: External
        type: external
        file: external.csv
        layout: formats/external.yaml
        assumptions: external_assumptions.yaml
        cashflows:
          - {file: external_flows.csv, layout: formats/external_flows.yaml}
`)
}

// flowsRun runs the model and returns every CSV it wrote but the inputs'
// record, the columns that fingerprint the input files blanked.
func flowsRun(t *testing.T, model string) map[string][]byte {
	t.Helper()
	out := spreadRun(t, model)
	for name, b := range out {
		if filepath.Base(name) == "aggregate_summary.csv" {
			out[name] = blankSHAColumns(t, b)
		}
	}
	return out
}
