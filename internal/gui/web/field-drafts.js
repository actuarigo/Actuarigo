// Numeric field drafts for one editor session. The caller supplies stable
// model, document and sensitivity IDs, and drops the store on session end.
import { num } from "./ui.js";
import { forget } from "./mistyped.js";

export function fieldDrafts() {
  const documents = new Map();
  return {
    open({ model, document, sensitivity = null }) {
      if (![model, document].every(id => typeof id === "string" && id.length) ||
          (sensitivity !== null && typeof sensitivity !== "string")) {
        throw new TypeError("Expected model and document IDs and an optional sensitivity ID");
      }
      const key = JSON.stringify([model, document, sensitivity]);
      if (!documents.has(key)) documents.set(key, documentDrafts());
      return documents.get(key);
    },
  };
}

function parse(raw, read = num) {
  const value = read(raw);
  if (Number.isNaN(value)) return { raw, state: "invalid", value: undefined };
  return { raw, state: value === null ? "blank" : "valid", value };
}

export function documentDrafts() {
  const fields = new Map();
  let revision = 0;
  const dirty = () => [...fields.values()].some(f => f.dirty);

  return {
    get dirty() { return dirty(); },

    // Seed once from the loaded document. A redraw can pass the original
    // value again without resetting an edit or a successful save.
    field(name, initial = null) {
      if (!fields.has(name)) {
        const parsed = parse(String(initial ?? ""));
        if (parsed.state === "invalid") throw new TypeError("Invalid initial number");
        fields.set(name, Object.freeze({ ...parsed, instance: Symbol(), committed: parsed.value, revision: 0, committedRevision: 0, dirty: false }));
      }
      return fields.get(name);
    },

    // (Text another box of the field could not read goes too: mistyped.js. True when any was let go.)
    discard(name) {
      const invalid = fields.get(name)?.state === "invalid";
      fields.delete(name);
      return forget(name) || invalid;
    },
    get invalidKey() { return [...fields].find(([, f]) => f.state === "invalid")?.[0]; },

    edit(name, raw, read) {
      const previous = fields.get(name);
      if (!previous) throw new Error("Load the field before editing");
      fields.set(name, Object.freeze({
        ...previous, ...parse(raw, read), revision: ++revision, dirty: true,
      }));
    },

    // All save triggers use this gate. write receives a patch and must
    // resolve to true only after acceptance. Rejections propagate unchanged.
    // A false result keeps the caller on the page, even after a stale success.
    async save(write) {
      const submitted = [...fields].filter(([, f]) => f.dirty);
      if (submitted.some(([, f]) => f.state === "invalid")) return false;
      // A document write can also include changes outside the numeric fields.
      const patch = Object.fromEntries(submitted.map(([name, f]) => [name, f.value]));
      if (await write(patch) !== true) return false;

      let current = true;
      for (const [name, sent] of submitted) {
        const latest = fields.get(name);
        if (latest?.instance !== sent.instance) { current = false; continue; }
        const changed = latest.revision !== sent.revision;
        if (changed) current = false;
        // A newer acknowledgment may already have advanced the baseline.
        if (sent.revision <= latest.committedRevision) continue;
        fields.set(name, Object.freeze({
          ...latest, committed: sent.value, committedRevision: sent.revision, dirty: changed,
        }));
      }
      return current && !dirty();
    },
  };
}
