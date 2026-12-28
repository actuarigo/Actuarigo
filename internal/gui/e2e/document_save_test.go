//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// Hold the first POST before it reaches the server. Record whether another
// write starts before its response, independently of which write wins.
func (e *env) holdSave(url string, refuse bool) {
	e.t.Helper()
	e.holdWrite(url, "", refuse)
}

func (e *env) holdWrite(url, kind string, refuse bool) {
	e.t.Helper()
	e.holdAction(url, kind, refuse, "#btnSave")
}

func (e *env) holdAction(url, kind string, refuse bool, trigger string) {
	e.t.Helper()
	e.js(`(() => {
		const send = window.fetch;
		const probe = window.probe = { started: 0, finished: 0, overlap: false, paths: [], replies: [] };
		window.fetch = async function (...args) {
			if (args[0] !== `+jsString(url)+` || args[1]?.method !== "POST") return send.apply(this, args);
			const request = JSON.parse(args[1].body), kind = `+jsString(kind)+`;
			if (kind && request.kind !== kind) return send.apply(this, args);
			const n = ++probe.started;
			probe.paths.push(request.path);
			if (n > probe.finished + 1) probe.overlap = true;
			if (n === 1) {
				await new Promise(resolve => probe.release = resolve);
				// If the second escaped, force its acknowledgment before
				// sending the old request, regardless of server scheduling.
				if (probe.started > 1 && !probe.finished) await new Promise(resolve => probe.second = resolve);
			}
			if (n === 2 && probe.failRollback) {
				probe.finished++;
				probe.failed = true;
				return new Response(JSON.stringify({error:"Rollback failed"}), {status:503});
			}
			const response = n === 1 && `+strconv.FormatBool(refuse)+`
				? new Response(JSON.stringify({saved:false, ok:false, errors:["Rejected"]}), {status:probe.status || 200})
				: await send.apply(this, args);
			probe.replies.push(await response.clone().json());
			probe.finished++;
			if (n === 2) probe.second?.();
			if (n === 1 && probe.lostAck) return new Response(JSON.stringify({error:"ack lost"}), {status:503});
			return response;
		};
		const trigger = `+jsString(trigger)+`;
        if (trigger) document.querySelector(trigger).click();
	})()`, nil)
	if trigger != "" {
		e.wait("!!probe.release")
	}
}

func (e *env) queueKeyboardSave() {
	e.t.Helper()
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	var valid bool
	e.js(`!probe.overlap && probe.replies.every(r => r.saved && r.ok)`, &valid)
	if !valid {
		e.t.Error("document saves overlapped or failed")
	}
}

func TestOrderedDocumentSaves(t *testing.T) {
	for _, c := range byYearCases {
		if c.name != "IUL guarantee credited rate" && c.name != "FIA participation strategy" {
			continue
		}
		t.Run(c.name, func(t *testing.T) {
			e := newByYearEnv(t)
			e.seed(c.p.file, c.seed[0], c.seed[1])
			key, want := e.openByYear(c, byYearPages[0])
			e.holdSave("/api/doc", false)
			for i, v := range want {
				want[i] = bump(v)
				e.retype(gridCell(key, i), want[i])
			}
			e.queueKeyboardSave()
			_, _, got, ok := e.named(c, byYearPages[0], byYearForm{})
			if !ok || !sameNums(got, nums(want)) {
				t.Errorf("disk %v, want %v", got, want)
			}
			fresh := newEnvOn(t, filepath.Dir(e.td))
			if _, got := fresh.openByYear(c, byYearPages[0]); !slices.Equal(got, want) {
				t.Errorf("reopened %v, want %v", got, want)
			}
		})
	}
	t.Run("preneed WP sensitivity", func(t *testing.T) {
		e := newItemSrcEnv(t)
		p := isPage{"rider", "rpre", "riders/1", ".krider", "riders_preneed.yaml"}
		e.isOpen(p, true)
		sel := p.scope + ` [data-row="commission_pct_of_premium"]`
		e.holdSave("/api/doc", false)
		e.srcSet(sel, "rules3", srcOfRate)
		e.queueKeyboardSave()
		b, err := loadBasis(filepath.Join(e.td, "sens/is_rpre.yaml"))
		if err != nil {
			t.Fatal(err)
		}
		r, err := b.Riders[1].For(assumptions.Policy{Sex: assumptions.Female, IssueAge: 50})
		if err != nil || r.Commission == nil || *r.Commission != 0.011 {
			t.Fatalf("WP commission, want 0.011: %+v, %v", r, err)
		}
		fresh := newEnvOn(t, filepath.Dir(e.td))
		fresh.isOpen(p, true)
		if why := fresh.srcWant(sel, "rules3", srcOfRate); why != "" {
			t.Fatal(why)
		}
	})
}

// A later edit must survive the first response, including a refusal. The
// table has its own dirty flag, distinct from the document's dirty flag.
func TestEditDuringSave(t *testing.T) {
	for _, tc := range []struct {
		name, url string
		refuse    bool
	}{
		{"document", "/api/doc", false},
		{"refused", "/api/doc", true},
		{"table", "/api/table/write", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newByYearEnv(t)
			c := byYearCases[slices.IndexFunc(byYearCases, func(c byYearCase) bool { return c.name == "FIA participation strategy" })]
			e.seed(c.p.file, c.seed[0], c.seed[1])
			form := byYearForm{}
			if tc.name == "table" {
				form.csv = "par.csv"
				e.fileForm(c, form.csv)
			}
			key, _ := e.openByYear(c, byYearPages[0])
			e.retype(gridCell(key, 0), "0.47")
			e.holdSave(tc.url, tc.refuse)
			e.retype(gridCell(key, 0), "0.48")
			e.js(`probe.release()`, nil)
			e.wait(`probe.finished === 1`)
			e.quietPage()
			if !e.has("#unsaved:not(.hidden)") || e.gridCells()[0] != "0.48" {
				t.Fatal("first response cleared the pending edit")
			}
			if msg := e.saveDocument(filepath.Join(e.td, c.p.file)); msg != "" {
				t.Fatal(msg)
			}
			if _, _, got, ok := e.named(c, byYearPages[0], form); !ok || got[0] != 0.48 {
				t.Fatalf("retry wrote %v, want 0.48 in year one", got)
			}
		})
	}
}

// Use the page API that programmatic saves call. Navigation may proceed
// only after the last requested write, even if the first one failed.
func TestQueuedProgrammaticSaveAndLeave(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	path := filepath.Join(e.td, "liability_assumptions.yaml")
	e.js(`(async()=>{const {openDocument}=await import("./pages/doc.js");
		window.testPage=await openDocument({kind:"liability",path:`+jsString(filepath.ToSlash(path))+`,product:"preneed"});
	})()`, nil)
	const field = "#field-discount_rate input"
	e.typeIn(field, "0.041")
	e.holdSave("/api/doc", true)
	e.typeIn(field, "0.042")
	e.js(`probe.status = 503; window.retry = testPage.save(false); location.hash="#/liabilities/products";`, nil)
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && !!document.querySelector(".pcard")`)
	var ok bool
	e.js(`(async()=>await retry && !probe.overlap && !probe.replies[0].saved && probe.replies[1].ok)()`, &ok)
	if !ok || !strings.Contains(e.readFile("liability_assumptions.yaml"), "discount_rate: 0.042") {
		t.Fatal("queued save did not finish before leaving")
	}
}

func TestReserveEditDuringProjectionSave(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/valuation")
	e.wait(`!!document.querySelector("#reserve-anchor input")`)
	e.clickSel("#reserve-anchor input")
	e.wait(`!!document.querySelector("#reserve-missing-unscaled")`)
	e.holdSave("/api/doc", false)
	e.pick(`[data-row="reserve_anchor_missing_groups"]`, "Left unscaled")
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished >= 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	if line := fdaLine(t, e.td); line["reserve_anchor"] != "ledger" || line["reserve_anchor_missing_groups"] != "unscaled" {
		t.Fatalf("queued reserve edit was lost: %v", line)
	}
}

func TestTextEditAfterStructuredSave(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed?s=field-discount_rate")
	e.advanced(true)
	e.wait(`!!document.querySelector("#field-discount_rate input")`)
	e.typeIn("#field-discount_rate input", "0.041")
	e.holdSave("/api/doc", false)
	e.js(`(() => {
		const send = window.fetch;
		window.fetch = function (...args) {
			if (args[0].startsWith("/api/file") && !probe.finished) probe.overlap = true;
			return send.apply(this, args);
		};
		[...document.querySelectorAll("button")].find(b => b.textContent === "Edit as text").click();
	})()`, nil)
	e.js(`probe.release()`, nil)
	e.wait(`!!document.querySelector('textarea[aria-label="File text"]')`)
	var readLatest bool
	e.js(`!probe.overlap && document.querySelector('textarea[aria-label="File text"]').value.includes("discount_rate: 0.041")`, &readLatest)
	if !readLatest {
		t.Fatal("text editor read before the structured save completed")
	}
	e.js(`(() => {
		const box = document.querySelector('textarea[aria-label="File text"]');
		box.value = box.value.replace("discount_rate: 0.041", "discount_rate: 0.042");
		box.closest("dialog").querySelector(".dfoot .primary").click();
	})()`, nil)
	e.wait(`document.querySelector("#field-discount_rate input")?.value === "0.042"`)
	if !strings.Contains(e.readFile("liability_assumptions.yaml"), "discount_rate: 0.042") {
		t.Fatal("the structured save overwrote the text edit")
	}
}

func TestEditDuringNewTableWrite(t *testing.T) {
	e := newEnv(t)
	e.lapseNew()
	e.clickSel("[data-varies-add]")
	e.wait(`!!document.querySelector(".kmenu[data-menu=varies-add] button[data-value=sex]")`)
	e.clickSel(".kmenu[data-menu=varies-add] button[data-value=sex]")
	e.wait(`!!document.querySelector("[data-values-switch]")`)
	const cell = "[data-table-page-of] input[data-row='0'][data-col='0']"
	e.typeIn(cell, "0.03")
	e.holdSave("/api/table/write", false)
	e.typeIn(cell, "0.04")
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	const file = "tables/liability_assumptions_term_lapse_rates.csv"
	files, err := filepath.Glob(filepath.Join(e.td, "tables/liability_assumptions_term_lapse_rates*.csv"))
	if err != nil || len(files) != 1 || !strings.Contains(e.readFile("liability_assumptions_term.yaml"), file) || !strings.Contains(e.readFile(file), ",0.04\n") {
		t.Fatalf("expected just the referenced file with the latest edit, got %v (%v)", files, err)
	}
}

// A page hook can write before the form captures its own generation. A
// second save must see the newer draft even when it undoes the first edit.
func TestEditDuringTreatySave(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.treatyRow("yrt_xs_600")
	const cell = `#treaty-page [data-row="per_policy_annual"] input`
	// First change to a new value, then restore that value while another
	// change is in flight. The second round must compare against 1.5.
	for range 2 {
		e.typeIn(cell, "1.5")
		e.holdSave("/api/doc", false)
		e.typeIn(cell, "1.75")
		e.modKey("s")
		e.js(`probe.release()`, nil)
		e.wait(`probe.finished >= 2 && document.getElementById("unsaved").classList.contains("hidden")`)
		e.quietPage()
		var written bool
		e.js(`!probe.overlap && probe.paths.filter(p => p.endsWith("reinsurance_preneed.yaml")).length === 2 && probe.replies.every(r => r.saved && r.ok)`, &written)
		if !written {
			t.Fatal("expected two successful serialized treaty writes")
		}
		if got := treatyBlock(e.readFile("reinsurance_preneed.yaml"), "yrt_xs_600"); !strings.Contains(got, "per_policy_annual: 1.75") {
			t.Fatalf("queued edit missing in saved treaty: %s", got)
		}
	}
}

func TestEditDuringSalesPlanSave(t *testing.T) {
	proj := salesProjection + "  - {name: spda, product: fda, new_business: nb_fda.yaml, assumptions: liability_assumptions_fda.yaml, inforce_layout: inforce/actuarigo_fda.yaml}\n"
	e := newEnvWith(t, proj)
	e.open("/product/spda/policies/new_sales")
	const sheet = "[data-sheet='Sales by period']"
	e.typeCell(sheet, 1, 2, "60000000")
	e.holdSave("/api/newsales/plan", false)
	e.typeCell(sheet, 1, 2, "70000000")
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	var ok bool
	e.js(`!probe.overlap && probe.replies.every(r => r.ok)`, &ok)
	if !ok || !strings.Contains(e.readFile("nb_fda.yaml"), "policies_per_year: 70000000") {
		t.Fatal("the newer sales plan was not saved")
	}
}

// The draft starts after all files' treaties. Its saved slot is in the
// first file, before the second file's treaties.
func TestNewTreatyDuringSaveAcrossFiles(t *testing.T) {
	e := newEnvWith(t, strings.Replace(e2eProjection, "reinsurance: reinsurance_preneed.yaml,",
		"reinsurance: [reinsurance_preneed.yaml, reinsurance_bonus.yaml],", 1))
	other := e.readFile("reinsurance_bonus.yaml")
	e.open("/product/preneed_re/reinsurance")
	e.reinsOn()
	e.pickPreset("other")
	e.wait(`!!document.querySelector("#treaty-page[data-form='yrt']")`)
	const field = `#treaty-page [data-row='excess_of_retention'] input`
	e.typeIn(field, "250000")
	e.pickSource(`#treaty-page [data-row="rates"]`, "value")
	e.typeIn(`#treaty-page [data-row="rates"] input`, "1.25")
	e.holdWrite("/api/doc", "reinsurance", false)
	e.typeIn(field, "260000")
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	var ok bool
	e.js(`!probe.overlap && probe.paths.every(p => p.endsWith("reinsurance_preneed.yaml")) && probe.replies.every(r => r.saved && r.ok)`, &ok)
	raw := e.readFile("reinsurance_preneed.yaml")
	if !ok || other != e.readFile("reinsurance_bonus.yaml") || strings.Count(raw, "excess_of_retention: 260000") != 1 || strings.Contains(raw, "excess_of_retention: 250000") {
		t.Fatalf("wrong destination for the queued treaty edit: %s", raw)
	}
}

func TestSwitchOffDuringSalesCreation(t *testing.T) {
	for _, stage := range []string{"plan", "lostPlan", "retryPlan", "link", "rollback503", "lostAck", "run"} {
		t.Run(stage, func(t *testing.T) {
			e := newEnvWith(t, salesProjection)
			enable := func() {
				e.open("/product/fda/policies/new_sales")
				e.wait(`!!document.querySelector("#feature-new_sales input")`)
				e.clickSel("#feature-new_sales input")
				e.wait(`!!document.querySelector("#ns-sales")`)
				e.setSeg("Amounts are in", "Premium")
				e.typeCell("#ns-sales", 0, 0, "40000000")
				e.clickSel("#copy-mix")
				e.wait(`!!document.querySelector("dialog #copy-heatmap")`)
				e.click("dialog .dfoot", "Use this mix")
				e.wait(`!document.querySelector("dialog") && /copied from/.test(document.querySelector("[data-summary-row='Model points']").textContent)`)
			}
			enable()
			run := e.readFile("e2e_run.yaml")

			if stage == "plan" || stage == "lostPlan" || stage == "retryPlan" {
				e.holdSave("/api/newsales/plan", false)
			} else if stage == "run" {
				// A model without listed runs otherwise needs no run POST.
				e.js(`(async()=>{const {api}=await import("./api.js");
                api.projections=async()=>({projections:[{run_file:`+jsString(filepath.ToSlash(filepath.Join(e.td, "e2e_run.yaml")))+`} ]});
                })()`, nil)
				e.holdWrite("/api/doc", "run", false)
			} else {
				e.holdWrite("/api/doc", "projection", false)
			}
			if stage == "lostAck" || stage == "lostPlan" || stage == "retryPlan" {
				e.js("probe.lostAck = true", nil)
			}
			if stage == "retryPlan" {
				e.modKey("s")
				e.js(`probe.release()`, nil)
				e.wait(`probe.finished >= 1 && document.getElementById("unsaved").classList.contains("hidden")`)
				e.quietPage()
				var ok bool
				e.js(`!probe.overlap && probe.replies[0].receipt && probe.replies.every(r => r.ok)`, &ok)
				if !ok || strings.Count(e.readFile("e2e_projection.yaml"), "new_sales_of: fda") != 1 || len(salesFiles(e.td, "fda_nb")) != 3 {
					t.Fatal("retry after a lost plan response did not create exactly one linked sale")
				}
				return
			}
			if stage == "rollback503" {
				e.js(`probe.failRollback = true`, nil)
			}
			e.clickSel("#feature-new_sales input")
			if !e.has("#unsaved:not(.hidden)") {
				t.Fatal("switch off was marked clean before creation completed")
			}
			e.modKey("s")
			e.js(`probe.release()`, nil)
			e.wait(`probe.finished > 0 && document.getElementById("unsaved").classList.contains("hidden")`)
			e.quietPage()
			var ok bool
			e.js(`!probe.overlap && probe.replies.every(r => r.ok) && !document.querySelector("#feature-new_sales input").checked`, &ok)
			if stage == "rollback503" {
				var retried bool
				e.js(`probe.failed && probe.finished === 3 && probe.replies.length === 2`, &retried)
				if !retried {
					t.Fatal("the queued save did not retry the failed unlink")
				}
			}
			if !ok || strings.Contains(e.readFile("e2e_projection.yaml"), "fda_nb") {
				t.Fatal("switched-off sales were linked to the product")
			}
			if stage == "run" {
				savedOnly(t, filepath.Join(e.td, "e2e_run.yaml"), []byte(run))
			} else if e.readFile("e2e_run.yaml") != run {
				t.Fatal("cancellation changed run selection")
			}
			if files := salesFiles(e.td, "fda_nb"); len(files) != 0 {
				t.Fatalf("unlinked files remain: %v", files)
			}
			if stage == "lostAck" || stage == "plan" || stage == "lostPlan" {
				e.open("/home")
				enable()
				e.modKey("s")
				e.wait(`document.getElementById("unsaved").classList.contains("hidden")`)
				e.quietPage()
				text := e.readFile("e2e_projection.yaml")
				if !strings.Contains(text, "sales_fda_nb.yaml") || strings.Count(text, "new_sales_of: fda") != 1 {
					t.Fatalf("could not re-enable after reopen: %s", text)
				}
			}
		})
	}
}

// The reserve hook writes the whole projection after the sales hook.
func TestRemoveSalesWithPendingReserve(t *testing.T) {
	e := newEnvWith(t, salesProjection+"  - {name: fda_nb, new_sales_of: fda, new_business: nb_fda.yaml}\n")
	e.open("/product/fda/valuation")
	e.wait(`!!document.querySelector("#reserve-method")`)
	e.reserveMenu("account_value")
	e.js(`location.hash = "#/product/fda/policies/new_sales"`, nil)
	e.wait(`!!document.querySelector("#ns-sales")`)
	e.clickSel("#feature-new_sales input")
	e.wait(`!document.querySelector("#ns-sales")`)
	e.js(`document.getElementById("btnSave").click()`, nil)
	if text := e.dialogText(); !strings.Contains(text, "fda_nb") {
		t.Fatal(text)
	}
	e.click("dialog .dfoot", "Remove")
	e.wait(`!document.querySelector("dialog") && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	if strings.Contains(e.readFile("e2e_projection.yaml"), "fda_nb") || fdaLine(t, e.td)["reserve_method"] != "account_value" {
		t.Fatal("the projection must retain the reserve edit and omit the removed line")
	}
}

// An earlier request started outside saveButton's fetch observer. Its
// successor can be queued for longer than the helper's quiet-network
// refusal interval even though both writes will succeed.
func TestVerifyQueuedSave(t *testing.T) {
	e := newEnv(t)
	e.open("/product/preneed?s=field-discount_rate")
	const field = "#field-discount_rate input"
	e.wait(`!!document.querySelector("#field-discount_rate input")`)
	e.typeIn(field, "0.041")
	e.holdSave("/api/doc", false)
	e.typeIn(field, "0.042")
	path := filepath.ToSlash(filepath.Join(e.td, "liability_assumptions.yaml"))
	var saved bool
	e.js(`(async () => {
		const pending = `+saveButton+`(`+jsString(path)+`);
		setTimeout(probe.release, 600);
		return await pending;
	})()`, &saved)
	if !saved || !strings.Contains(e.readFile("liability_assumptions.yaml"), "discount_rate: 0.042") {
		t.Fatal("the helper did not confirm the queued edit")
	}
}

func TestQueuedDifferencesSave(t *testing.T) {
	const file = "liability_assumptions_fda_new_sales.yaml"
	e := newEnvWith(t, salesProjection+"  - {name: fda_new_sales, new_sales_of: fda, new_business: nb_fda.yaml, assumptions: "+file+"}\n")
	if err := os.WriteFile(filepath.Join(e.td, file), []byte("extends: liability_assumptions_fda.yaml\nbasis_name: fda_new_sales\nexpenses:\n  premium_tax: 0.03\n"), 0644); err != nil {
		t.Fatal(err)
	}
	e.open("/product/fda_new_sales")
	const field = `[id='diff-expenses.premium_tax'] .dme`
	e.wait(`!!document.querySelector("[id='diff-expenses.premium_tax']")`)
	e.setIn(field, "input", "0.041")
	e.holdWrite("/api/doc", "liability", false)
	e.setIn(field, "input", "0.042")
	e.finishQueuedWrite()
	if !strings.Contains(e.readFile(file), "premium_tax: 0.042") {
		t.Fatalf("wrong override: %s", e.readFile(file))
	}
}

func (e *env) finishQueuedWrite() {
	e.t.Helper()
	e.modKey("s")
	e.js(`probe.release()`, nil)
	e.wait(`probe.finished === 2 && document.getElementById("unsaved").classList.contains("hidden")`)
	e.quietPage()
	var overlap bool
	e.js("probe.overlap", &overlap)
	if overlap {
		e.t.Fatal("second write started before the first response")
	}
}

func TestQueuedValuationSave(t *testing.T) {
	e := newModelEnv(t, "e2e_run.yaml", "projection: reporting/ifrs17/projection.yaml\nnonforfeiture: none\nfinancials: none\nout: out\n", nil)
	const route = "/valuation/ifrs17/liabilities"
	const field = `[data-row="block:ifrs17.treaties.coins_term_50.non_performance"] input`
	e.open(route)
	e.wait("!!document.querySelector(" + jsString(field) + ")")
	e.typeIn(field, "0.012")
	e.holdSave("/api/valuation?name=ifrs17", false)
	e.typeIn(field, "0.013")
	e.finishQueuedWrite()
	if !strings.Contains(e.readFile("reporting/ifrs17/valuations/ifrs17.yaml"), "non_performance: 0.013") {
		t.Fatal("newer valuation value missing")
	}
	e.open("/home")
	e.open(route)
	e.wait("document.querySelector(" + jsString(field) + ")?.value === '0.013'")
}

func TestQueuedProjectionSave(t *testing.T) {
	e := appFixStarter(t)
	const years = "#main input[aria-label='Projection horizon']"
	e.open("/projection")
	e.wait(`!!document.getElementById("proj-readback")`)
	e.projGo("dates")
	e.wait(`!!document.querySelector(` + jsString(years) + `) && ` + quiet)
	e.typeIn(years, "4")
	e.holdWrite("/api/doc", "projection", false)
	e.typeIn(years, "5")
	e.finishQueuedWrite()
	if !strings.Contains(e.readFile("config/projections/all_blocks.projection.yaml"), "horizon_years: 5") {
		t.Fatal("newer horizon missing")
	}
}

func TestProgrammaticSaveWithDraft(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	path := filepath.ToSlash(filepath.Join(e.td, "liability_assumptions.yaml"))
	e.js(`(async()=>{const {openDocument}=await import("./pages/doc.js");
  window.testPage=await openDocument({kind:"liability",path:`+jsString(path)+`,product:"preneed",hasDrafts:()=>true});
 })()`, nil)
	e.typeIn("#field-discount_rate input", "0.043")
	var ok bool
	e.js(`(async()=>await testPage.save(false) && !document.getElementById("unsaved").classList.contains("hidden"))()`, &ok)
	if !ok || !strings.Contains(e.readFile("liability_assumptions.yaml"), "discount_rate: 0.043") {
		t.Fatal("successful write must report success and leave the other draft dirty")
	}
}

func TestFailedTextRead(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(`(async()=>{const {editText}=await import("./ui.js");const {api}=await import("./api.js");
 api.file=async()=>{throw Error("read failed")};
 window.readDone=false;
 editText("unavailable.yaml","liability").then(()=>window.readDone=true);
 })()`, nil)
	e.wait(`window.readDone || !!document.querySelector("dialog textarea")`)
	if e.has("dialog textarea") {
		t.Fatal("failed read opened a writable text editor")
	}
}

func TestGeneratorSnapshotDuringSave(t *testing.T) {
	e, dir := retypeEnv(t)
	path := filepath.Join(dir, "fwd.yaml")
	if err := os.WriteFile(path, []byte(retypeSaved("forward", "fwd")), 0644); err != nil {
		t.Fatal(err)
	}
	e.reopen("/economics/generators/" + url.PathEscape(path))
	const field = `#main [data-key="output.interest"] input`
	e.typeIn(field, "submitted.yaml")
	e.holdWrite("/api/doc", "generator", false)
	e.typeIn(field, "pending.yaml")
	e.js("probe.release()", nil)
	e.wait("probe.finished === 1 && " + quiet)
	e.chooseType("bma_sba")
	e.chooseType("forward")
	var shown string
	e.js("document.querySelector("+jsString(field)+").value", &shown)
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "submitted.yaml") || shown != "submitted.yaml" {
		t.Fatalf("restored %q after save: %v, %s", shown, err, raw)
	}
}

func TestTreatyRetryAfterLinkFailure(t *testing.T) {
	e := newEnv(t)
	e.open("/product/term/reinsurance")
	e.reinsOn()
	e.pickPreset("coins_qs")
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.5")
	e.js(`[...document.querySelectorAll("dialog.presets [data-input='allowance'] button")].find(b=>b.textContent==="+ Add a range").click()`, nil)
	if msg := e.presetAdd(); msg != "" {
		t.Fatal(msg)
	}
	e.holdWrite("/api/doc", "projection", true)
	e.js("probe.status=503; probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	if !e.has("#unsaved:not(.hidden)") {
		t.Fatal("failed attachment cleared dirty state")
	}
	e.modKey("s")
	e.wait(`probe.finished===2 && document.getElementById("unsaved").classList.contains("hidden")`)
	files, err := filepath.Glob(filepath.Join(e.td, "reinsurance_term_[0-9]*.yaml"))
	if _, statErr := os.Stat(filepath.Join(e.td, "reinsurance_term.yaml")); statErr != nil {
		t.Fatal(statErr)
	}
	if err != nil || len(files) != 0 || strings.Count(e.readFile("e2e_projection.yaml"), "reinsurance_term.yaml") != 1 {
		t.Fatalf("retry failed to reuse the same treaty: %v, %v", files, err)
	}
}

func TestGuaranteeDuringColumnDiscovery(t *testing.T) {
	e := newEnvWith(t, emptyProjection)
	e.freshUL("g5", "id,sex,issue_age,issue_date,face,policy_count,premium_mode,pay_years,modal_premium,account_value,shadow_account_value",
		"P1,M,45,2016-03-01,250000,1,annual,30,2400,6000,1234.5",
		"P2,F,50,2020-07-01,200000,1,annual,30,2000,3000,-250")
	e.toSection("features")
	e.wait(`!!document.querySelector("#sg-balance-note")`)
	e.sgOn()
	e.addGuarantee("Shadow account")
	const field = `[data-part="name"] input[aria-label="Name"]`
	e.wait("!!document.querySelector(" + jsString(field) + ")")
	e.holdSave("/api/layouts/attribute", false)
	e.typeIn(field, "latest_shadow")
	e.modKey("s")
	e.js("probe.release()", nil)
	e.wait(`probe.finished>0 && document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(e.readFile("liability_assumptions_g5.yaml"), "latest_shadow") {
		t.Fatal("column discovery overwrote the new guarantee name")
	}
}

func TestStructureEditWhileSaving(t *testing.T) {
	e := newEnvWith(t, salesProjection+"structure: {entities: entities.yaml, blocks: blocks.yaml}\n")
	for f, text := range map[string]string{"entities.yaml": "entities: [{name: us, label: US Sub}]\n", "blocks.yaml": "blocks: [{name: life, entity: us, fungibility: pooled, lines: [fda]}]\n"} {
		if err := os.WriteFile(filepath.Join(e.td, f), []byte(text), 0644); err != nil {
			t.Fatal(err)
		}
	}
	e.open("/structure/entities")
	e.wait(`!!document.querySelector("#group-name")`)
	e.setText("#group-name", "first_group")
	e.wait(`!!document.querySelector('[data-row-menu="group"]')`)
	e.holdSave("/api/structure", false)
	e.setText("#group-name", "second_group")
	e.modKey("s")
	e.js("probe.release()", nil)
	e.wait(`probe.finished===4 && document.getElementById("unsaved").classList.contains("hidden")`)
	if !strings.Contains(e.readFile("entities.yaml"), "second_group") {
		t.Fatal("the saved structure lost the second group name")
	}
}

func TestLeaveDialogDrainsQueuedSave(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(`(async()=>{const {shell}=await import("./shell.js");
 shell.setDirty(true);
 shell.setSave(()=>shell.queueSave(async()=>{
 shell.setDirty(false);
 shell.queueSave(()=>new Promise(resolve=>window.finishWrite=resolve));
 return true;
 }),"Save","test");
 shell.mayLeave().then(ok=>window.allowed=ok);
 })()`, nil)
	e.wait(`!!document.querySelector("dialog .dfoot")`)
	e.click("dialog .dfoot", "Save")
	e.wait("!!window.finishWrite")
	var early bool
	e.js("window.allowed !== undefined", &early)
	if early {
		t.Fatal("navigation was authorized with a queued write still pending")
	}
	e.js("finishWrite(true)", nil)
	e.wait("window.allowed===true")
}

func TestImmediateLoanSettingOrder(t *testing.T) {
	e := newEnvWith(t, loansProjection)
	e.open("/product/wl_loans/loans")
	e.wait(`!!document.querySelector("#loan-statements-asset")`)
	e.holdAction("/api/doc", "financials", false, "#loan-statements-asset")
	e.pick("[data-loan-statements]", "Netted from the reserve")
	e.js("probe.release()", nil)
	e.wait("probe.finished===2 && " + quiet)
	var ok bool
	e.js(`!probe.overlap && probe.replies.every(r=>r.saved && r.ok)`, &ok)
	if !ok || strings.Contains(e.readFile("financials.yaml"), "policy_loans: asset") {
		t.Fatal("first selection overwrote the second")
	}
	e.reload()
	e.wait(`document.querySelector("#loan-statements-liability_offset")?.checked`)
}

func TestWizardSaveDuringEdit(t *testing.T) {
	e := newEnv(t)
	e.open("/assets/formats/new?record=bond_holdings")
	e.wait(`!!document.querySelector("#step-1 button.primary")`)
	e.clickSel("#step-1 button.primary")
	e.pickSample([]string{"assets", "vendor_like"}, "bonds_sp.csv")
	e.wait(`!!document.getElementById("w-delim") && !!document.querySelector('#step-2 [data-record-fixed="bond_holdings"]')`)
	e.js(`(async()=>{`+wizJS+`
 await click("#w-optional");
 while (q("#step-3 .tag.suggested")) await click("#step-3 .tag.suggested");
 await choose('[data-scale="spread"]',"0.0001");
 await type("#w-name","Delayed bonds");
 await settled();
 })()`, nil)
	e.wait(`!!document.querySelector("#w-save:not(:disabled)")`)
	e.holdAction("/api/layouts/save", "", false, "#w-save")
	e.typeIn("#w-file", "latest_bonds.yaml")
	e.js("probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	if !e.has("#w-file") || !e.has("#unsaved:not(.hidden)") {
		t.Fatal("wizard left the pending file name")
	}
	e.modKey("s")
	e.wait(`probe.finished===2 && location.hash.startsWith("#/assets/formats?layout=")`)
	if !strings.Contains(e.readFile("formats/assets/latest_bonds.yaml"), "Delayed bonds") {
		t.Fatal("new file name lost")
	}
}

func TestReserveFailureDoesNotLeak(t *testing.T) {
	e := newEnv(t)
	e.open("/product/fda/valuation")
	e.wait(`!!document.querySelector("#reserve-anchor input")`)
	e.clickSel("#reserve-anchor input")
	e.holdWrite("/api/doc", "projection", true)
	e.js("probe.status=503; probe.release()", nil)
	e.wait("probe.finished===1 && " + quiet)
	if !e.has("#unsaved:not(.hidden)") || fdaLine(t, e.td)["reserve_anchor"] == "ledger" {
		t.Fatal("failed reserve submission was acknowledged")
	}
	// Dismiss the expected HTTP failure before checking for new errors.
	e.js(`(async()=>{const {shell}=await import("./shell.js");shell.clearBanners()})()`, nil)
	e.clickSel("#reserve-anchor input")
	e.js(`location.hash="#/product/fda/reinsurance"`, nil)
	e.reinsOn()
	e.pickPreset("coins_qs")
	e.typeIn(`dialog.presets input[aria-label='Share ceded']`, "0.5")
	e.js(`[...document.querySelectorAll("dialog.presets [data-input='allowance'] button")].find(b=>b.textContent==="+ Add a range").click()`, nil)
	if msg := e.presetAdd(); msg != "" {
		t.Fatal(msg)
	}
	if msg := e.saveDocument(filepath.Join(e.td, "liability_assumptions_fda.yaml")); msg != "" {
		t.Fatal(msg)
	}
	if line := fdaLine(t, e.td); line["reserve_anchor"] == "ledger" || line["reinsurance"] == nil {
		t.Fatalf("wrong line after treaty link: %v", line)
	}
}

// The second value is typed before the first acknowledgment, but its
// change event arrives afterwards. The first reply cannot acknowledge it.
func TestPortfolioTagsDuringSave(t *testing.T) {
	e, _ := newClassesEnv(t)
	e.open("/portfolio/coverage")
	e.wait(`!!document.querySelector("input#portfolio-tags")`)
	e.holdAction("/api/portfolios", "", false, "")
	e.typeIn("#portfolio-tags", "submitted_tag")
	e.wait("!!probe.release")
	e.js(`(()=>{const i=document.querySelector("#portfolio-tags");i.value="later_tag";i.dispatchEvent(new Event("input"));probe.release()})()`, nil)
	e.wait("probe.finished===1 && " + quiet)
	if !strings.Contains(e.readFile("projection.yaml"), "submitted_tag") {
		t.Fatal("first tag was not written")
	}
	e.js(`document.querySelector("#portfolio-tags").dispatchEvent(new Event("change"))`, nil)
	e.wait("probe.finished===2 && " + quiet)
	if got := e.readFile("projection.yaml"); !strings.Contains(got, "later_tag") || strings.Contains(got, "submitted_tag") {
		t.Fatal("first reply acknowledged an unsubmitted tag")
	}
	e.reload()
	e.wait(`document.querySelector("#portfolio-tags")?.value==="later_tag"`)
}

func TestRepeatedPolicyIDOrder(t *testing.T) {
	e := newEnvWith(t, featuresProjection)
	e.open("/product/spia/policies/inforce")
	const sw = "#allow-duplicate-ids input"
	e.wait(`document.querySelector("#allow-duplicate-ids input")?.checked===false`)
	e.holdAction("/api/doc", "projection", false, sw)
	e.clickSel(sw)
	e.js("probe.release()", nil)
	e.wait(`probe.finished===2 && document.querySelector("#allow-duplicate-ids input")?.checked===false && ` + quiet)
	var good bool
	e.js(`!probe.overlap && probe.replies.every(r=>r.saved && r.ok)`, &good)
	if !good || strings.Contains(e.readFile("e2e_projection.yaml"), "allow_duplicate_ids: true") {
		t.Fatal("earlier SPIA choice survived the switch back")
	}
	e.reload()
	e.wait(`document.querySelector("#allow-duplicate-ids input")?.checked===false`)
}

func TestSensitivityStrategyOrder(t *testing.T) {
	e, _ := sn3aEnv(t, "alm", `{name: "s", all_portfolios: true}`)
	e.open("/sensitivity/s/strategy")
	e.wait(`!!document.querySelector("#sens-strategy select")`)
	e.holdAction("/api/sensitivities/strategy", "", false, "")
	pick := func(value string) {
		e.js(`(()=>{const dd=document.querySelector("#sens-strategy select"); dd.value=`+jsString(value)+`;dd.dispatchEvent(new Event("change"))})()`, nil)
	}
	pick("none")
	e.wait("!!probe.release")
	pick("\x00base")
	e.js("probe.release()", nil)
	e.wait(`probe.finished===2 && document.querySelector("#sens-strategy")?.dataset.strategy==="base" && ` + quiet)
	var good bool
	e.js(`!probe.overlap && probe.replies.every(r=>r.ok)`, &good)
	if !good || strings.Contains(e.readFile("sensitivities.yaml"), "strategy:") {
		t.Fatal("returning to Base did not clear the pending override")
	}
	e.reload()
	e.wait(`document.querySelector("#sens-strategy")?.dataset.strategy==="base"`)
}
