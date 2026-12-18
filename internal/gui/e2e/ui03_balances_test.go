//go:build e2e

package e2e

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// UI03 balances: an in-force field an input page reads per policy (UL's
// face, on Current balances, CB1) is the standard source
// field. Each source writes the line's file format and reads back after
// the page is opened again: Value (value:), Table (from_table:), Varies
// by… (a rule list), Default (not mapped) and In-force (a column); the
// engine reads each record's face from what was written.
func TestUI03BalanceSources(t *testing.T) {
	e := newEnv(t)
	format := filepath.Join(e.td, "inforce", "actuarigo_ul.yaml")
	os.WriteFile(filepath.Join(e.td, "inforce", "ul_faces.csv"), []byte("plan_code,value\nUL1,123000\n"), 0o644)
	const page = "/product/ul/balances"
	const field = `[data-inforce-key="face"]`
	src := func() string {
		var s string
		e.js(`(() => { const el = document.querySelector('`+field+`'); return el ? el.dataset.inforceSource : "missing"; })()`, &s)
		return s
	}
	reopen := func(want string) {
		t.Helper()
		e.open(page)
		e.wait(`!!document.querySelector('` + field + ` .src')`)
		if got := src(); got != want {
			t.Fatalf("reopened: face's source %q, want %q", got, want)
		}
	}
	spec := func() string {
		raw, _ := os.ReadFile(format)
		for _, l := range strings.Split(string(raw), "\n") {
			if strings.HasPrefix(strings.TrimSpace(l), "face:") {
				return strings.Join(strings.Fields(l), " ")
			}
		}
		return ""
	}
	pick := func(value string) {
		t.Helper()
		e.clickSel(field + " .src")
		item := `.kmenu button[data-value` + value + `]`
		e.wait(`!!document.querySelector('` + item + `')`)
		e.clickSel(item)
	}
	// faces are the faces the engine reads through the format, by plan:
	// each plan's one face, or -1 when its records differ.
	faces := func() map[string]float64 {
		t.Helper()
		l, err := projection.LoadInforceLayout(format)
		if err != nil {
			t.Fatal(err)
		}
		f, _ := os.Open(filepath.Join(e.td, "modelpoints_ul.csv"))
		defer f.Close()
		ir, err := projection.NewInforceReader(f, l)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for {
			mp, err := ir.Next()
			if err == io.EOF {
				return out
			}
			if err != nil {
				t.Fatal(err)
			}
			if x, ok := out[mp.PlanCode]; ok && x != mp.Face {
				out[mp.PlanCode] = -1
			} else {
				out[mp.PlanCode] = mp.Face
			}
		}
	}
	check := func(what string, ul1, others float64) {
		t.Helper()
		got := faces()
		for plan, x := range got {
			want := others
			if plan == "UL1" {
				want = ul1
			}
			if x != want {
				t.Errorf("%s: the faces read %v, want %v for UL1 and %v for the others", what, got, ul1, others)
				return
			}
		}
	}

	reopen("inforce")
	// The menu offers the five sources.
	e.clickSel(field + " .src")
	e.wait(`!!document.querySelector('.kmenu')`)
	var offers []string
	e.js(`[...document.querySelectorAll('.kmenu button')].map(b => b.dataset.value)`, &offers)
	joined := strings.Join(offers, " ")
	for _, w := range []string{"default", "value", "inforce:face", "drawer", "more:Varies by…"} {
		if !strings.Contains(joined, w) {
			t.Errorf("the menu has no %q: %v", w, offers)
		}
	}
	e.js(`document.querySelectorAll('.kmenu').forEach(m => { m.unplace && m.unplace(); m.remove(); })`, nil)

	// Value: one face for every policy.
	pick(`="value"`)
	e.wait(`!!document.querySelector('` + field + `[data-source=value] input')`)
	e.typeIn(field+" input", "100000")
	waitFor(t, func() bool { return strings.Contains(spec(), "value:") })
	if s := spec(); s != `face: {value: "100000"}` {
		t.Errorf("Value wrote %q", s)
	}
	reopen("value")
	var typed string
	e.js(`document.querySelector('`+field+` input').value`, &typed)
	if typed != "100000" {
		t.Errorf("Value reads back %q", typed)
	}
	check("Value", 100000, 100000)

	// Table: a CSV beside the format, keyed by plan (a plan with no row
	// reads blank: 0).
	e.clickSel(field + " .src")
	e.browserPick("ul_faces.csv")
	waitFor(t, func() bool { return strings.Contains(spec(), "from_table") })
	if s := spec(); s != "face: {from_table: ul_faces.csv}" {
		t.Errorf("Table wrote %q", s)
	}
	reopen("table")
	check("Table", 123000, 0)

	// Varies by…: by plan, then everyone else.
	pick(`="more:Varies by…"`)
	e.wait(`!!document.querySelector('.kmenu[data-menu=varies-by] button[data-value=plan]')`)
	e.clickSel(`.kmenu[data-menu=varies-by] button[data-value=plan]`)
	e.wait(`!!document.querySelector('dialog [data-vary-value="UL1"]')`)
	e.typeIn(`dialog [data-vary-value="UL1"]`, "250000")
	e.typeIn(`dialog [data-vary-value=""]`, "5000")
	e.act(`(() => { const b = [...document.querySelectorAll("dialog .dfoot button")].find(b => b.textContent === "Save"); b.click(); return true; })()`)
	waitFor(t, func() bool { return strings.Contains(spec(), "plan:") })
	if s := spec(); s != "face: [{plan: UL1, value: 250000}, {value: 5000}]" {
		t.Errorf("Varies by wrote %q", s)
	}
	reopen("varies")
	check("Varies by", 250000, 5000)

	// Default: not mapped.
	pick(`="default"`)
	waitFor(t, func() bool { return spec() == "" })
	reopen("default")
	check("Default", 0, 0)

	// In-force: the column again.
	e.mapIn("face", "face")
	e.waitMapped("face", "face")
	reopen("inforce")
	if s := spec(); s != "face: {column: face}" {
		t.Errorf("In-force wrote %q", s)
	}
	e.noErrors("balance sources")
}

// waitFor polls ok (a file the page saves, say) for up to 15 seconds.
func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(100 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatal("timed out")
}
