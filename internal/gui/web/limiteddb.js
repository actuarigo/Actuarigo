// limiteddb.js: the limited death benefit (limited_death_benefit, kind
// v_limited_death_benefit, SPEC_L3), one varies-by rule's value: none
// ("Full face from issue", with Add a schedule), or the schedule by policy
// month on the range editor (ranges mode: a row per period, through month,
// share of face, premiums paid ×, pays the greater or lesser), the face
// the share applies to and accidental deaths; and the share of deaths
// that are accidental by attained age band (accidental_death_share, kind
// v_age_bands), in the Mortality block. The block's read-back is the Go
// describer's (limiteddb.go), read through the loader.

import { h, button, register, fill, segmented, rangeEditor } from "./ui.js";
import { scrollToField } from "./pages/doc.js";

const isObj = (v) => v !== null && typeof v === "object" && !Array.isArray(v);

// part is one labeled input, data-part its inner key (the read-back puts
// a loader error on it).
const part = (key, label, ...body) => h("div", { class: "field", "data-part": key }, h("span", { class: "label", text: label }), ...body);

// DESIGNS are the common designs Fill from writes (generic names, no
// insurer's), each a list of periods.
const DESIGNS = [
  ["refund", "Premium refund, then share of face", () => [
    { to_month: 6, face_share: 1, premiums_multiple: 1.1, pays: "lesser" },
    { to_month: 12, face_share: 0.35, premiums_multiple: 1 },
    { to_month: 24, face_share: 0.75, premiums_multiple: 1 }]],
  ["monthly", "Share of face by month", () => Array.from({ length: 24 }, (_, i) => ({ to_month: i + 1, face_share: +((i + 1) / 25).toFixed(4) }))],
  ["yearly", "Share of face by year, never below premiums", () => [
    { to_month: 12, face_share: 0.25, premiums_multiple: 1 },
    { to_month: 24, face_share: 0.5, premiums_multiple: 1 }]],
  ["greater", "Face or premiums paid, whichever is more", () => [{ face_share: 1, premiums_multiple: 1 }]],
];

// toRanges and toPeriods convert between the file's periods and the range
// editor's rows ({to, v: [share, multiple, pays]}). A period writes its
// multiple when above 0 or with pays lesser (so the loader's error on a
// lesser of nothing shows), and pays only when lesser: as SPEC_L2 writes
// them.
const toRanges = (periods) => periods.map((p) => ({ to: p.to_month ?? null, v: [p.face_share, p.premiums_multiple ?? 0, p.pays || "greater"] }));
const toPeriods = (rows) => rows.map((r) => {
  const p = {};
  if (r.to !== null) p.to_month = r.to;
  if (r.v[0] !== undefined && r.v[0] !== null) p.face_share = r.v[0];
  const lesser = r.v[2] === "lesser";
  if (Number(r.v[1]) || lesser) p.premiums_multiple = r.v[1];
  if (lesser) p.pays = "lesser";
  return p;
});

// limitedDeathBenefit is one rule's value: none, or {face, accidental_deaths,
// periods}. Accidental deaths paid the full face name the share of deaths
// that are accidental (Experience assumptions › Mortality), which the page
// then shows and requires.
function limitedDeathBenefit(def, value, onChange) {
  let v = isObj(value) ? { ...value, periods: Array.isArray(value.periods) ? value.periods.map((p) => ({ ...p })) : [] } : null;
  const box = h("div", { class: "limiteddb", "data-limited": "" });
  const emit = () => onChange(v ? { ...v, periods: v.periods.map((p) => ({ ...p })) } : "none");
  const draw = () => {
    if (!v) {
      fill(box, h("div", { class: "row" }, h("span", { class: "muted", "data-full-face": "", text: "Full face from issue" }),
        button("Add a schedule", () => { v = { periods: [{ to_month: 12, face_share: 0.5 }] }; emit(); draw(); }, "small", { "data-add-schedule": "" })));
      return;
    }
    const fillFrom = h("select", { "aria-label": "Fill from", "data-fill-from": "",
      onchange: () => {
        const d = DESIGNS.find((x) => x[0] === fillFrom.value);
        if (!d) return;
        v.periods = d[2]();
        emit();
        draw();
      } }, h("option", { value: "", text: "Fill from a common design…" }), DESIGNS.map(([id, label]) => h("option", { value: id, text: label })));
    const table = rangeEditor({
      name: "Schedule by policy month", cell: "policy month", head: "Months", through: "Through month", tail: "Full face, with growth",
      step: 12, addLabel: "+ Add a row", pasteFirst: "Paste a column of shares", empty: "No rows: the full face from issue.",
      columns: [
        { name: "Share of face", label: "Share of face", rate: true, share: true, first: 1 },
        { name: "Premiums paid ×", label: "Premiums paid ×", first: 0 },
        { name: "Pays the", label: "Pays the", choice: [["greater", "Greater"], ["lesser", "Lesser"]], first: "greater" }],
      ranges: toRanges(v.periods),
      onRanges: (rows) => { v.periods = toPeriods(rows); emit(); },
      rowError: (x) => (x[2] === "lesser" && !(Number(x[1]) > 0) ? "Lesser with a multiple of 0 pays nothing more than the share of face: give a multiple above 0, or choose Greater." : ""),
    });
    const full = v.accidental_deaths === "full_face";
    // The share is on Mortality's page: scrollToField opens it there.
    const goShare = (e) => {
      e.preventDefault();
      scrollToField("accidental_death_share");
    };
    fill(box,
      h("div", { class: "fields" },
        part("periods", "Schedule by policy month",
          h("div", { class: "row" }, fillFrom, button("Remove the schedule", () => { v = null; emit(); draw(); }, "link small", { "data-remove-schedule": "" })),
          table,
          h("div", { class: "help vfoot", text: "A multiple of 0 pays the share of face only. Lesser caps a premium refund at the face. Leave the last row's month blank to run it to the end of the policy." })),
        part("face", "Share of face applies to", segmented("Share of face applies to", [["current", "Current face, with growth"], ["initial", "Face at issue"]], v.face === "initial" ? "initial" : "current",
          (x) => { if (x === "initial") v.face = "initial"; else delete v.face; emit(); })),
        part("accidental_deaths", "Accidental deaths",
          segmented("Accidental deaths", [["limited", "Limited, as other deaths"], ["full_face", "Pay the full face while the benefit is limited"]], full ? "full_face" : "limited",
            (x) => { if (x === "full_face") v.accidental_deaths = "full_face"; else delete v.accidental_deaths; emit(); draw(); }),
          full ? h("div", { class: "help", "data-accidental-help": "" }, "Paid the full face for the share of deaths that are accidental, set under ",
            h("a", { href: "#", onclick: goShare }, "Mortality › Share of deaths that are accidental"), ".") : null)));
  };
  draw();
  return box;
}
register("v_limited_death_benefit", limitedDeathBenefit);

// ageBands is a share by attained age band, [{to_age, share}, ..., {share}]
// (accidental_death_share): the range editor by age from 0, the last band
// always open.
function ageBands(def, value, onChange) {
  const bands = Array.isArray(value) ? value.filter(isObj) : [];
  return rangeEditor({
    name: def.name || "Share of deaths that are accidental", cell: "age", head: "Attained ages", start: 0, step: 10, openLast: true, empty: "None yet",
    columns: [{ name: "Share", label: "Share of deaths that are accidental", rate: true, share: true, first: 0 }],
    ranges: bands.map((b, i) => ({ to: i === bands.length - 1 ? null : b.to_age ?? null, v: [b.share] })),
    onRanges: (rows) => onChange(rows.length ? rows.map((r, i) => (i === rows.length - 1 || r.to === null ? { share: r.v[0] } : { to_age: r.to, share: r.v[0] })) : null),
  });
}
register("v_age_bands", ageBands);
