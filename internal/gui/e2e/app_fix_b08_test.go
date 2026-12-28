//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

func TestAppFixB08(t *testing.T) {
	t.Run("Discount rate drafts", appFixDiscountDrafts)
	t.Run("Annuity modeling", func(t *testing.T) {
		appFixBadNumber(t, "/product/bm_spia/modeling", "#field-discount_rate", "0.05", "0.06", "b08")
	})
	t.Run("Bonds investment expenses", func(t *testing.T) {
		appFixBadNumber(t, "/asset/us_preneed%20bonds/expenses", "#field-investment_expense", "", "0.001", "b08_bonds")
	})
}

func appFixBadNumber(t *testing.T, route, field, before, corrected, shot string) {
	t.Helper()
	e := appFixStarter(t)
	e.open(route)
	input := field + " input[type=text]"
	e.wait(`!!document.querySelector(` + jsString(input) + `) && ` + quiet)
	if before != "" && e.appFixValue(input) != before {
		t.Fatalf("original value = %q, want %q", e.appFixValue(input), before)
	}
	e.typeIn(input, "abc")
	hint := `document.querySelector("` + field + `")?.textContent.includes("Must be a number")`
	e.wait(hint)
	var saved, notes bool
	e.js(saveClick, &saved)
	e.js(hint, &notes)
	var banner string
	e.js(`[...document.querySelectorAll("#banners, .toast")].map(e => e.textContent).join(" ")`, &banner)
	if got := e.appFixValue(input); got != "abc" || !notes || strings.Contains(banner, "Saved") {
		e.screenshot(shot + "_before")
		t.Fatalf("after invalid Save: value=%q note=%t clean=%t message=%q", got, notes, saved, banner)
	}
	e.screenshot(shot + "_after")
	e.typeIn(input, corrected)
	e.appFixSave()
	e.reload()
	e.wait(`document.querySelector(` + jsString(input) + `)?.value === ` + jsString(corrected))
}

// Exercise the live form, including the time when its section has no DOM.
func appFixDiscountDrafts(t *testing.T) {
	e := appFixStarter(t)
	e.open("/product/bm_spia/modeling")
	const input = "#field-discount_rate input[type=text]"
	e.wait(`document.querySelector("` + input + `")?.value === "0.05" && ` + quiet)
	e.js(countSaves, nil)
	e.typeIn(input, " 0.0x ")
	e.js(`document.querySelector("#field-discount_rate .errtext").textContent = "Format incorrect"`, nil)
	e.modKey("s")
	e.toSection("mortality")
	e.wait(`!document.querySelector("#field-discount_rate")`)
	e.js(`document.querySelector("#btnSave").click()`, nil)
	e.quietPage()
	e.wait(`!!document.querySelector("` + input + `")`)
	if got := e.appFixValue(input); got != " 0.0x " {
		t.Fatalf("redrawn discount rate = %q", got)
	}
	// The shell suppresses a menu press within 500 ms of the same key.
	e.js(`(async () => {
   await new Promise(resolve => setTimeout(resolve, 510));
   const {shell} = await import("./shell.js");
   if (!await shell.menuAction("save")) throw Error("desktop Save was not invoked");
   location.hash = "#/home";
 })()`, nil)
	e.wait(`!!document.querySelector("dialog[open] .dfoot .primary")`)
	e.js(`document.querySelector("dialog[open] .dfoot .primary").click()`, nil)
	e.wait(`!document.querySelector("dialog[open]")`)
	e.js(`(async () => {
   const {shell} = await import("./shell.js");
   await shell.queueSave(() => {});
   if (window.__saves || !shell.dirty || !document.querySelector("#field-discount_rate input[aria-invalid=true]"))
     throw Error("invalid Save wrote, left or cleared the draft");
 })()`, nil)

	e.typeIn(input, "0.060")
	e.holdSave("/api/doc", false)
	e.typeIn(input, "bad")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 1`)
	e.js(`(async () => {
   const {shell} = await import("./shell.js");
   await shell.queueSave(() => {});
   if (!probe.replies[0].saved || !shell.dirty || document.querySelector("#field-discount_rate input").value !== "bad")
     throw Error("late response replaced a newer invalid edit");
 })()`, nil)
	e.typeIn(input, "")
	e.toSection("mortality")
	e.toSection("modeling")
	e.wait(`document.querySelector("` + input + `")?.value === ""`)
	e.typeIn(input, "0")
	e.appFixSave()
	e.reload()
	e.wait(`document.querySelector("` + input + `")?.value === "0"`)
}

// A model switch waits for the pending write, then asks about the newer
// edit. Discarding that edit must not apply it to the newly opened model.
func TestAppFixB08ModelSwitch(t *testing.T) {
	e := appFixStarter(t)
	beta := betaModel(t, t.TempDir(), "Beta", "beta")
	e.open("/product/bm_spia/modeling")
	const input = "#field-discount_rate input"
	e.wait(`!!document.querySelector("` + input + `") && ` + quiet)
	e.typeIn(input, "0.06")
	e.holdSave("/api/doc", false)
	e.typeIn(input, "0.070")
	e.js(`(async () => {
   const {shell} = await import("./shell.js");
   window.switched = shell.switchModel(`+jsString(beta)+`);
   probe.release();
 })()`, nil)
	e.wait(`probe.finished === 1 && !!document.querySelector("dialog[open]")`)
	if got := e.appFixValue(input); got != "0.070" {
		t.Fatalf("edit during model switch = %q", got)
	}
	e.click("dialog .dfoot", "Discard")
	e.wait(modelBtn("Beta"))
	e.js(`(async () => {
   const {shell} = await import("./shell.js");
   if (!(await switched).opened || shell.dirty || probe.started !== 1 || !probe.replies[0].saved)
     throw Error("unexpected write or dirty state in Beta");
 })()`, nil)
}

func TestAppFixB08Sensitivity(t *testing.T) {
	e, _ := sn2aEnv(t)
	route := func(section string) string { return sensRoute("lapse_fda", "fda", section) }
	e.open(route("modeling"))
	const field = "#field-discount_rate"
	const operand = field + " input[data-operand]"
	e.wait(`!!document.querySelector("#field-discount_rate .src")`)
	e.sensPick(field, "scale")
	e.typeIn(operand, "2x")
	e.open(route("lapse"))
	e.open(route("modeling"))
	if got := e.appFixValue(operand); got != "2x" {
		t.Fatalf("redrawn scale = %q", got)
	}
	e.typeIn(operand, "110%")
	e.appFixSave()
	e.reload()
	e.wait(`document.querySelector("#field-discount_rate input[data-operand]")?.value === "1.1"`)
}
