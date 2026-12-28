//go:build e2e

package e2e

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const pendingCopy = "pending_copy.yaml"

var pendingTableCases = []struct {
	name, key, product, edit, reason string
}{
	{"empty", "lapse.rates_by_policy_year", "liability_assumptions_term.yaml", "", "Enter a table value before making a copy."},
	{"treaty", "treaty.allowance_pct_of_premium_by_policy_year", "liability_assumptions.yaml", "0.07", "Save the treaty before copying the product."},
}

// Exercise the document's Save as dialog with the registered table editor.
// Keep the table's owner in memory so we can see exactly when it gets an edit.
func TestSaveAsPendingTable(t *testing.T) {
	for _, tc := range pendingTableCases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_ul.yaml")
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			e.open("/doc/liability/" + enc(path) + "?product=ul")
			e.advanced(true)
			defer e.advanced(false)
			e.wait(`[...document.querySelectorAll("button")].some(b => b.textContent === "Save as…")`)
			e.js(`(async () => {
				const { editor } = await import("./form.js");
				const key = "`+tc.key+`";
				const draft = window.copyDraft = { edits: [] };
				draft.page = editor("table_page")({ generic: true }, { key, kind: "vector" }, null, {
					values: { [key]: [0.03] },
					dirty() {},
					set(f, value) { draft.edits.push(value); },
					beforeSave(fn) { draft.save = fn; }
				});
				document.body.append(draft.page);
				draft.enter = value => {
					const cell = draft.page.querySelector("input[data-col]");
					cell.value = value;
					cell.dispatchEvent(new Event("input"));
				};
			})()`, nil)
			e.wait(`!!copyDraft.save && !!copyDraft.page.querySelector("input[data-col]")`)
			e.js(`copyDraft.enter("`+tc.edit+`")`, nil)

			e.expectBlockedTableCopy(tc.reason)
			var intact bool
			e.js(`copyDraft.page.isConnected && !copyDraft.edits.length &&
				copyDraft.page.querySelector("input[data-col]").value === "`+tc.edit+`"`, &intact)
			if !intact {
				t.Fatal("blocked copy changed the draft")
			}
			e.js(`copyDraft.enter("0.08")`, nil)
			if tc.name == "treaty" {
				e.js(`copyDraft.save()`, nil)
			}
			e.copyPendingTable()
			e.wait(`[...document.querySelectorAll(".toast")].some(x => x.textContent === "Saved as pending_copy.yaml")`)
			var edits string
			e.js(`JSON.stringify(copyDraft.edits)`, &edits)
			if edits != "[[0.08]]" {
				t.Errorf("table owner received %s, want only the corrected value", edits)
			}
			if info, err := os.Stat(filepath.Join(e.td, pendingCopy)); err != nil || info.Size() == 0 {
				t.Errorf("missing or empty corrected copy, stat returned %v", err)
			}
			if after, err := os.ReadFile(path); err != nil || !bytes.Equal(before, after) {
				t.Errorf("original changed or unreadable, read returned %v", err)
			}
			e.noErrors("corrected copy")
		})
	}
}

func (e *env) copyPendingTable() {
	e.t.Helper()
	e.click("body", "Save as…")
	e.wait(`!!document.querySelector("dialog .browser .entry")`)
	e.clickSel("dialog .dfoot .primary")
	e.typeIn("dialog [data-ask-text]", pendingCopy)
	e.clickSel("dialog .dfoot .primary")
}

func (e *env) expectBlockedTableCopy(reason string) {
	e.t.Helper()
	// Count even a write that would leave identical bytes on disk.
	e.js(`(() => {
		const send = window.fetch;
		window.copyWrites = [];
		window.fetch = function(url, options) {
			if (options?.method === "POST" && ["/api/doc", "/api/table/write"].includes(url)) copyWrites.push(url);
			return send.apply(this, arguments);
		};
	})()`, nil)
	e.copyPendingTable()
	e.wait(`[...document.querySelectorAll(".toast")].some(x => x.textContent === ` + jsString(reason) + `)`)
	e.noErrors("blocked copy")
	var writes []string
	e.js(`copyWrites`, &writes)
	if len(writes) != 0 {
		e.t.Fatalf("blocked copy attempted writes to %v", writes)
	}
	if _, err := os.Stat(filepath.Join(e.td, pendingCopy)); !os.IsNotExist(err) {
		e.t.Fatalf("expected no copy, stat returned %v", err)
	}
}

// Exercise the product's own editors and save hooks, including the separate
// treaty file. A refused copy must leave the original draft usable.
func TestSaveAsPendingTableOnProduct(t *testing.T) {
	for _, tc := range pendingTableCases {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			const treaty = "reinsurance_preneed.yaml"
			productBefore, treatyBefore := e.readFile(tc.product), e.readFile(treaty)
			if tc.name == "empty" {
				e.lapseNew()
			} else {
				e.open("/product/preneed_re/reinsurance/0/table:allowance_pct_of_premium_by_policy_year")
			}
			e.advanced(true)
			defer e.advanced(false)
			if tc.name == "empty" {
				e.typeIn("select[data-shape-rows]", "policy_year")
			}
			const cell = "[data-table-page-of] input[data-row='0'][data-col='0']"
			e.typeIn(cell, tc.edit)
			e.expectBlockedTableCopy(tc.reason)
			if e.readFile(tc.product) != productBefore || e.readFile(treaty) != treatyBefore {
				t.Fatal("blocked copy changed the product or treaty")
			}
			e.wait(`!document.querySelector("dialog[open]") && document.querySelector("` + cell + `").value === "` + tc.edit + `" && !!document.querySelector(".unsaved:not(.hidden)")`)
			e.typeIn(cell, "0.08")
			if tc.name == "treaty" {
				e.save()
				e.wait(`!document.querySelector(".unsaved:not(.hidden)")`)
				if !strings.Contains(e.readFile(treaty), "allowance_pct_of_premium_by_policy_year: [0.08,") {
					t.Fatal("corrected allowance was not saved to the treaty")
				}
			}
			e.copyPendingTable()
			e.wait(`[...document.querySelectorAll(".toast")].some(x => x.textContent === "Saved as pending_copy.yaml")`)
			got := e.readFile(pendingCopy)
			if got == "" || tc.name == "empty" && !strings.Contains(got, "rates_by_policy_year: [0.08]") {
				t.Error("missing product data or corrected lapse rate in copy")
			}
			if e.readFile(tc.product) != productBefore {
				t.Error("copy changed the original product")
			}
			e.noErrors("corrected product copy")
		})
	}
}
