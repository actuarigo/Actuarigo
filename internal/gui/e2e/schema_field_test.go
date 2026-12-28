//go:build e2e

package e2e

import "testing"

// Add a scalar to a section without a page callback or a registered widget.
func TestSchemaFieldInLayout(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	var result string
	e.js(`(async () => {
		const { createForm, editor } = await import("./form.js");
		for (const kind of ["list", "varies", "varied", "table_page"]) {
			if (typeof editor(kind) !== "function") return "missing editor " + kind;
		}
		const key = "fixture.amount";
		const schema = { fields: [{ key, kind: "number", name: "Amount" }] };
		const layout = { sections: [{ id: "terms", title: "Terms", blocks: [
			{ title: "Payments", items: [{ kind: "field", key, label: "Annual payment" }] }
		] }] };
		const form = createForm({ schema, layout, section: "terms", values: { [key]: 12 } });
		const root = document.createElement("div");
		form.mount(root);
		const row = () => root.querySelector('[data-section="terms"] [data-key="fixture.amount"]');
		const input = row()?.querySelector('input[aria-label="Annual payment"]');
		if (input?.value !== "12") return root.outerHTML;
		const type = text => {
			input.value = text;
			input.dispatchEvent(new Event("input", { bubbles: true }));
		};
		type("invalid");
		if (form.values()[key] !== 12 || !row().querySelector("[data-num-err]")?.textContent.includes("Must be a number")) return row().outerHTML;
		type("24.5");
		if (form.values()[key] !== 24.5 || row().querySelector("[data-num-err]")) return row().outerHTML;
		form.redraw();
		return row().querySelector("input").value;
	})()`, &result)
	if result != "24.5" {
		t.Fatalf("schema field after edit and redraw: %s", result)
	}
}
