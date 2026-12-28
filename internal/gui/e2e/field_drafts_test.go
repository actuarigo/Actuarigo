//go:build e2e

package e2e

import "testing"

// TestAppFixB08FieldDrafts exercises the draft adapter in isolation. The
// live page exercises the same revision tracking in TestAppFixB08.
func TestAppFixB08FieldDrafts(t *testing.T) {
	e := newEnv(t)
	e.open("")
	var passed bool
	e.js(`(async () => {
  const { fieldDrafts } = await import("./field-drafts.js");
  const { field, checkNumber } = await import("./ui.js");
  const assert = (ok, message) => { if (!ok) throw new Error(message); };
  const store = fieldDrafts();
  const scope = { model: "A", document: "liability_assumptions_spia.yaml", sensitivity: null };
  const doc = store.open(scope);
  const rate = "discount_rate";
  const read = () => doc.field(rate, 0.05);
  const section = document.createElement("section");
  document.body.append(section);
  try {
    function draw() {
      const box = field({ name: "Discount rate", kind: "number", rate: true }, read().raw, () => {});
      section.replaceChildren(box);
      const input = box.querySelector("input");
      input.addEventListener("input", () => doc.edit(rate, input.value));
      checkNumber(input, undefined, box.querySelector(".errtext"));
      return input;
    }
    function type(raw) {
      const input = draw();
      input.value = raw;
      input.dispatchEvent(new Event("input", { bubbles: true }));
    }
    const writes = [];
    const save = () => doc.save(values => { writes.push(values); return true; });
    const triggers = { footer: save, keyboard: save, desktopMenu: save, leave: save };

    type(" 0.0x ");
    section.querySelector(".errtext").textContent = "Format incorrect";
    section.querySelector("input").title = "";
    section.replaceChildren();
    for (const trigger of Object.keys(triggers)) {
      assert(!await triggers[trigger](), trigger + " accepted an invalid draft");
    }
    assert(!writes.length && read().state === "invalid" && read().committed === 0.05, "invalid write");
    const restored = draw();
    assert(restored.value === " 0.0x " && restored.getAttribute("aria-invalid") === "true", "redraw");

    for (const change of [{ model: "B" }, { document: "other.yaml" }, { sensitivity: "up" }, { sensitivity: "down" }]) {
      const other = store.open({ ...scope, ...change });
      assert(other.field(rate, 0.03).raw === "0.03" && !other.dirty, "scope collision");
      other.edit(rate, "0.07");
    }
    assert(store.open({ ...scope }) === doc && read().state === "invalid", "lost document");
    doc.field("expense", 1);
    doc.edit("expense", "2");
    assert(!await save() && !writes.length, "partial save");

    type("");
    assert(read().state === "blank" && draw().value === "", "blank redraw");
    const revision = read().revision;
    let release;
    const pending = doc.save(values => new Promise(resolve => {
      assert(values[rate] === null && values.expense === 2, "blank payload");
      release = resolve;
    }));
    type("0");
    release(true);
    assert(!await pending && doc.dirty && !doc.field("expense").dirty, "late acknowledgment");
    assert(read().revision > revision && read().state === "valid" && draw().value === "0", "lost zero");
    assert(read().committed === null && read().dirty, "blank confused with zero");
    assert(await triggers.keyboard() && writes[0][rate] === 0 && !doc.dirty, "zero save");
    assert(store.open({ ...scope, model: "B" }).field(rate).dirty, "cleared another model");

    type("0.060");
    const slow = doc.save(() => new Promise(resolve => { release = resolve; }));
    type("bad");
    release(true);
    assert(!await slow && draw().value === "bad" && read().dirty, "late save erased invalid text");

    type("0.08");
    const older = doc.save(() => new Promise(resolve => { release = resolve; }));
    type("0.090");
    assert(await triggers.leave(), "newer save failed");
    release(true);
    assert(!await older && read().committed === 0.09 && draw().value === "0.090", "reversed replies");
    type("0.10");
    assert(!await doc.save(() => false) && read().dirty && read().committed === 0.09, "refusal");
    for (const trigger of Object.keys(triggers)) {
      type("0.11");
      assert(await triggers[trigger]() && !doc.dirty, trigger + " failed after correction");
    }
    assert(writes.length === 6, "unexpected write count");
    type("0.12");
    const obsolete = doc.save(() => new Promise(resolve => { release = resolve; }));
    doc.discard(rate);
    type("0.13");
    release(true);
    assert(!await obsolete && read().committed === 0.05 && read().dirty, "discarded field acknowledged");
    return true;
  } finally {
    section.remove();
  }
})()`, &passed)
	if !passed {
		t.Fatal("draft checks did not complete")
	}
}
