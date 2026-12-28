// Setting something up again when files an earlier set-up left still have
// the names it writes (the server's keptfiles.go): new sales, a table of
// model points, the starter portfolio. Nothing is written until the user
// chooses to use those files or names others.

import { h, modal, toast } from "./ui.js";
import { nameProblem } from "./model.js";

// askKept asks about the kept files ({files, name, usable}): resolves to
// {use_kept: true}, {name} or null when canceled. words: {use} what using
// them does, {save} what saving under another name does, {label} the name's.
async function askKept(kept, { use, save, label, taken = [] }) {
  const input = h("input", { type: "text", value: kept.name, "aria-label": label, id: "kept-name" });
  let name = "";
  const choice = await modal({ title: "Files with these names are already there",
    body: h("div", { class: "stack", id: "kept-files" },
      h("p", { text: "These files are in the model's folder and stay as they are:" }),
      h("ul", { class: "plain small removelist" }, kept.files.map((f) => h("li", {}, h("code", { text: f })))),
      kept.usable ? h("p", { text: use }) : null,
      h("p", { text: save }),
      h("label", { class: "field" }, h("span", { class: "label", text: label }), input)),
    actions: [{ label: "Cancel" }, ...(kept.usable ? [{ label: "Use these files", value: "use" }] : []),
      { label: "Save under this name", primary: true, value: "name", run: () => {
        name = input.value.trim();
        const why = nameProblem(name, { taken });
        if (why) { toast(why, "bad"); return false; }
      } }] });
  return choice === "use" ? { use_kept: true } : choice === "name" ? { name } : null;
}

// withKept sends a set-up (send(choice), {} at first) and, while its answer
// names kept files, asks and sends it again with the choice. Resolves to
// the last answer, with choice the choice it was sent with; canceled: true
// when the user chose neither.
export async function withKept(send, words) {
  let choice = {};
  for (;;) {
    const r = await send(choice);
    if (r.ok || !r.kept) return { ...r, choice };
    const next = await askKept(r.kept, words);
    if (!next) return { ...r, choice, canceled: true };
    choice = next;
  }
}
