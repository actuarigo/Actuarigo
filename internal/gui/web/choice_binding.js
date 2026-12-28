// A document choice has one schema field and one serialization boundary.
// Staged hosts own the draft and include step() in their Save plan.
// Immediate hosts supply a separate document and never call page Save.
import { choiceOptions, segmented, h, basename, toast } from "./ui.js";
import { shell } from "./shell.js";
import { documentStep } from "./save_document.js";
import { saveTransaction } from "./save_transaction.js";

export const policyLoans = schema => documentChoice(schema, "financials", "policy_loans");

export function documentChoice(schema, kind, key) {
  const field = schema.kinds[kind].fields.find(f => f.key === key);
  const options = choiceOptions(field).filter(o => field.options.includes(o.value));
  const choice = value => options.find(o => o.value === value);
  const read = values => values[key] ?? (field.defaulted ? field.default : null);
  const invalid = value => field.name + ": unsupported choice “" + value + "”.";
  const step = (file, done, label = field.name) => {
    const values = structuredClone(file.doc.values);
    const request = { kind, path: file.path, values, draft: !file.doc.exists };
    return documentStep(label, () => {
      const value = read(values);
      if (value != null && !choice(value)) throw new Error(invalid(value));
      return request;
    }, done);
  };

  function bind(file, { mode, changed, idPrefix }) {
    if (!["immediate", "staged", "readonly"].includes(mode)) throw new Error("Unknown choice mode: " + mode);
    const values = file.doc.values;
    const current = read(values);
    const attrs = { "data-binding": kind + "." + key, "data-mode": mode };
    if (mode === "readonly") {
      return h("span", { ...attrs, class: "val", text: choice(current)?.label ?? invalid(current) });
    }
    const note = h("span", { role: "status", class: "small" });
    if (current != null && !choice(current)) note.textContent = invalid(current);
    if (mode === "staged") {
      return h("div", attrs, segmented(field.name, options, current, value => {
        note.replaceChildren();
        values[key] = value;
        changed();
      }, { idPrefix }), note);
    }

    let revision = 0, unresolved;
    async function save(run) {
      // Reconcile a lost reply before sending any newer snapshot. The
      // transaction's current() guard prevents replay of a superseded edit.
      if (unresolved) {
        const prior = unresolved;
        const result = await prior();
        if (result.status === "unknown") return result;
        unresolved = null;
        if (prior === run) return result;
      }
      const result = await run();
      if (result.status === "unknown") unresolved = run;
      return result;
    }

    const control = segmented(field.name, options, current, value => {
      const edit = ++revision;
      const run = saveTransaction([step({
        path: file.path, doc: { exists: file.doc.exists, values: { ...values, [key]: value } },
      }, () => { values[key] = value; })], () => edit === revision);
      const submit = () => {
        note.textContent = "Saving…";
        shell.queueSave(async () => {
          const result = await save(run);
          if (edit !== revision) return;
          note.replaceChildren();
          if (result.status === "unknown") {
            note.append(result.message + " ", h("button", { type: "button", class: "link", text: "Retry", onclick: submit }));
          } else if (result.status === "refused") {
            control.set(read(values));
            note.textContent = result.message;
          } else if (result.status === "saved") {
            toast("Saved to " + basename(file.path));
          }
          changed();
        });
      };
      submit();
    }, { idPrefix });
    return h("div", attrs, control, note);
  }
  return { field, read, bind, step };
}
