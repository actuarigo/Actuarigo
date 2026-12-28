//go:build e2e

package e2e

import (
	"testing"
)

func TestLeaveRejectedSave(t *testing.T) {
	for _, route := range []string{"explicit", "hash"} {
		t.Run(route, func(t *testing.T) {
			e := newEnv(t)
			e.open("/home")
			e.wait(`!!document.querySelector("[data-run]")`)
			e.js(`(async () => {
				const { shell } = await import("/shell.js");
				window.editor = shell;
				window.startHash = location.hash;
				window.leaveNow = () => {
					window.left = null;
					if ("`+route+`" === "hash") location.hash = "#/liabilities/products";
					else shell.mayLeave().then(v => window.left = v);
				};
			})()`, nil)
			for _, action := range []string{"Cancel", "Save", "Discard"} {
				e.js(`(() => {
					editor.clearBanners();
					editor.setDirty(true);
					let first = true;
					editor.setSave(() => editor.queueSave(async () => {
						if (first) {
							first = false;
							throw new Error("Rejected write");
						}
						editor.setDirty(false);
						return true;
					}), "Save", "Test");
					leaveNow();
				})()`, nil)
				e.wait(`!!document.querySelector("dialog[open]")`)
				e.click("dialog .dfoot", "Save")
				e.wait(`document.querySelector("#banners").textContent.includes("Rejected write") && editor.dirty && location.hash===startHash`)
				e.js(`leaveNow()`, nil)
				e.wait(`!!document.querySelector("dialog[open]")`)
				e.click("dialog .dfoot", action)
				if action == "Cancel" {
					e.wait(`!document.querySelector("dialog[open]") && editor.dirty && location.hash===startHash`)
				} else if route == "hash" {
					e.wait(`location.hash==="#/liabilities/products" && !editor.dirty && !!document.querySelector(".pcard")`)
					if action == "Save" {
						e.open("/home")
						e.wait(`!!document.querySelector("[data-run]")`)
					}
				} else {
					e.wait(`window.left === true && !editor.dirty`)
				}
			}
			e.noErrors("retry leave")
		})
	}
}
