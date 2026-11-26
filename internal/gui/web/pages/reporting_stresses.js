// Required stresses are ordinary sensitivity overlays. All applicability,
// filled-state and shock-pair comparisons are read from the server.
import { api } from "../api.js";
import { h } from "../ui.js";
import { kgroup, linkRow, mutedRow, note } from "../kit.js";
import { sensPageHref } from "./senspage.js";

export async function requiredStressGroups(m) {
  if (!m.st.reporting_on) return null;
  let response;
  try { response = await api.reportingStresses(); }
  catch (e) { return note("warn", e.message); }
  return h("div", {}, response.quiet_note ? note("muted", response.quiet_note) : null,
    (response.bases || []).map((basis) => h("details", { "data-required-basis": basis.regime },
      h("summary", { class: "gh", text: basis.label || basis.regime }),
      kgroup(null, (basis.stresses || []).flatMap((stress) => {
        // A stress with a file opens its page (SN3b §2.5), its sensitivities
        // file kept; one the program writes from its change has none (EB1a).
        const link = stress.href ? linkRow({ name: stress.name, label: stress.name, small: stress.lines_text, href: sensPageHref(stress.name, stress.file) }) : mutedRow(stress.name, stress.lines_text);
        link.setAttribute("data-required-stress", stress.name);
        return [link, ...(stress.pairs || []).map((pair) => mutedRow(pair.member || "Scoped products", pair.text)),
          ...((stress.edits || []).length > 1 ? stress.edits.map((edit) => linkRow({ label: edit.line, small: edit.path, href: edit.href })) : [])];
      })))));
}
