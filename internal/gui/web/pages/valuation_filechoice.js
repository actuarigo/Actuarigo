// pages/valuation_filechoice.js: how a valuation page's file row chooses
// its file (the frame's scenario file row, valuation.js scenarioFileRow,
// v.scenarioFile, given how.choose): a menu of the row's choices, the
// server's (r.options; a menu closed with nothing picked leaves the row as
// it is): the file another row holds ("same:<input>", offered while that
// row holds one and this row another), a file picked as it is ("pick"), or
// none (""). What the row then says, the file picked included, is the
// server's: say(path) answers it. Any kind of row that names a file can
// use it.
import { pickFile } from "../ui.js";
import { menuAt } from "../kit.js";

// fileChoice is a row's how.choose: r the row, v the page's view, say(path)
// the server's words for a file picked, menu the menu's name.
export const fileChoice = (r, v, say, menu) => (start, el) => new Promise((done) => {
  // (A legal entity's row, r.member: that entity's own file, IP2d.)
  const mine = r.member ? v.memberOf(r, { name: r.member, value: r.value }) || "" : v.current(r.input);
  const shared = (o) => (o.value.startsWith("same:") ? v.current(o.value.slice(5)) : "");
  const items = (r.options || []).filter((o) => (o.value.startsWith("same:") ? shared(o) && shared(o) !== mine : o.value !== "" || mine));
  menuAt(el, items.map((o) => ({ label: o.label, value: o.value })), async (x) => {
    if (x === "") return done({ path: "", said: { name: "", small: r.words || "", error: "" } });
    const path = x === "pick" ? await pickFile({ start, title: items.find((o) => o.value === "pick").label }) : x.startsWith("same:") ? shared({ value: x }) : x;
    if (!path) return done(undefined);
    done({ path, said: await say(path).catch((e) => ({ name: "", small: "", error: String(e.message || e) })) });
  }, { name: menu });
});
