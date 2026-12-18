// pages/homemenu.js: the pieces of a Home row every kind of row shares:
// the ⋯ button beside a row's name with its menu (homeMenu), and a row's
// status, a dot and its words (freshDot).

import { h, whenText } from "../ui.js";

// homeMenu is the ⋯ button beside a row's name (name) and its menu, which
// behaves as the bar's (menus.js): it opens on a click (Enter, Space or
// ↓ with its first item chosen), ↑ ↓ move (wrapping), Enter follows,
// Esc closes it back to its button, Tab or a click outside closes it.
// Its items are links, as the bar's: entries are {label, desc, act,
// attrs}; an entry with act runs it, one without follows its href.
export function homeMenu(name, entries) {
  const item = (label, desc, act, attrs) => h("a", { role: "menuitem", tabIndex: -1, class: "menuitem", href: "#", ...attrs,
    onclick: (e) => { close(); if (act) { e.preventDefault(); act(); } } },
  h("span", { class: "mi-head" }, h("span", { class: "mi-label", text: label })), desc ? h("span", { class: "mi-desc", text: desc }) : null);
  const panel = h("div", { class: "menupanel hmenu hidden", role: "menu", "aria-label": name },
    entries.map((x) => item(x.label, x.desc, x.act, x.attrs)));
  const btn = h("button", { type: "button", class: "hdots", "aria-label": "More for " + name, "aria-haspopup": "menu", "aria-expanded": "false", "data-more": name, text: "⋯" });
  const wrap = h("span", { class: "hmenuwrap" }, btn, panel);
  const items = () => [...panel.querySelectorAll("[role=menuitem]")];
  const outside = (e) => { if (!wrap.contains(e.target)) close(); };
  function close(toButton) {
    if (panel.classList.contains("hidden")) return;
    panel.classList.add("hidden");
    btn.setAttribute("aria-expanded", "false");
    document.removeEventListener("click", outside, true);
    if (toButton) btn.focus();
  }
  const open = (focus) => {
    panel.classList.remove("hidden");
    btn.setAttribute("aria-expanded", "true");
    document.addEventListener("click", outside, true);
    const its = items();
    if (focus === "first") its[0].focus();
    if (focus === "last") its[its.length - 1].focus();
  };
  btn.addEventListener("click", (e) => {
    if (e.detail === 0) return; // a click made by Enter or Space: the keys below open it
    if (panel.classList.contains("hidden")) open();
    else close();
  });
  btn.addEventListener("keydown", (e) => {
    const k = e.key;
    if (k === "Enter" || k === " " || k === "ArrowDown") { e.preventDefault(); open("first"); }
    else if (k === "ArrowUp") { e.preventDefault(); open("last"); }
    else if (k === "Escape") close();
  });
  panel.addEventListener("keydown", (e) => {
    const its = items();
    const i = its.indexOf(document.activeElement);
    const k = e.key;
    if (k === "ArrowDown" || k === "ArrowUp") {
      e.preventDefault();
      its[(i + (k === "ArrowDown" ? 1 : -1) + its.length) % its.length].focus();
    } else if (k === "Home" || k === "End") {
      e.preventDefault();
      its[k === "Home" ? 0 : its.length - 1].focus();
    } else if (k === "Escape") {
      e.preventDefault();
      close(true);
    } else if (k === "Tab") {
      setTimeout(() => close(), 0);
    }
  });
  return wrap;
}

// freshDot is a row's status: a dot and its words, the color never alone
// (tone: ok green, warn amber, none gray); state is its data-state, title
// its hover text.
export const freshDot = (tone, state, text, title) => h("span", { class: "hfresh " + tone, "data-state": state, title: title || "" }, h("span", { class: "hdot", "aria-hidden": "true" }), h("span", { text }));

// freshWords is a projection's run state in Home's words, [tone, text]
// (freshness.go): green up to date, amber out of date, didn't finish or
// untracked, gray not run. Home's rows and the projection page's Summary
// say it alike.
export const freshWords = (p) => {
  const f = p.freshness, lr = p.last_run;
  return {
    not_run: ["none", "Not run yet"],
    failed: ["warn", `Last run didn't finish: ${f.title}`],
    untracked: ["warn", "Run again to track changes"],
    out_of_date: ["warn", "Out of date · " + f.first + (f.results ? " (" + f.results + ")" : "")],
    up_to_date: ["ok", "Up to date · ran " + (lr ? whenText(lr.written) : "")],
  }[f.state] || ["none", ""];
};
