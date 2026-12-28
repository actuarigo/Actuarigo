// Keep both versions of a document for a lost response. Comparing the
// emitted YAML handles relative paths, omitted defaults and removed keys.
import { api } from "./api.js";
import { shell } from "./shell.js";
import { refusal } from "./save_transaction.js";

export function documentStep(label, request, done) {
  let req, before, expected;
  const step = {
    label,
    async write() {
      try {
        req = typeof request === "function" ? await request() : request;
        const [file, preview] = await Promise.all([
          req.draft ? null : api.file(req.path).catch(() => null),
          api.previewDoc(req),
        ]);
        before = file?.content;
        expected = preview.yaml;
      } catch (err) {
        return refusal(err.message);
      }
      return api.saveDoc(req);
    },
    async reread() {
      const fresh = await api.doc(req.kind, req.path, "", true);
      if (fresh.exists === false && req.draft) return "unchanged";
      if (!fresh.exists || !Array.isArray(fresh.errors)) return "conflict";
      const { content } = await api.file(req.path);
      if (expected && content === expected) {
        return { applied: true, receipt: { saved: true, ok: !fresh.errors.length, errors: fresh.errors } };
      }
      return typeof before === "string" && content === before ? "unchanged" : "conflict";
    },
    done(receipt) {
      if (receipt?.ok === false) shell.fileBanner(req.kind, req.path, label + " saved, but the file does not load:", receipt.errors);
      else shell.clearFile(req.path);
      done?.();
    },
  };
  return step;
}
