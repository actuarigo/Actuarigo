// markdown.js: the Help pages' Markdown, the subset the documentation uses
// and nothing more: ATX headings with GitHub-style ids, paragraphs,
// emphasis, inline code, fenced code blocks (a ```math block is shown as
// its LaTeX source, labelled), ordered and unordered lists nested by
// indent, pipe tables with alignment, block quotes, links, horizontal
// rules, images and backslash escapes. HTML comments are dropped; the one HTML tag
// read is an empty anchor, <a id="name"></a> (the notation tables' link
// targets); any other HTML is text. Nodes are built with h(), never
// innerHTML.
//
// render(text, {link, image}) returns the nodes. link(target, text) says
// what a link becomes: a node (the caller's), or null for an ordinary link.
// image(target, alt) says what an image ![alt](target) becomes: a node, or
// null for its alt text alone (also with no image given).

import { h } from "./ui.js";

const FENCE = /^ {0,3}(`{3,}|~{3,})\s*([^`\s]*)/;
const HEADING = /^ {0,3}(#{1,6})(?:\s+(.*?))?\s*#*\s*$/;
const RULE = /^ {0,3}([-*_])(?:\s*\1){2,}\s*$/;
const QUOTE = /^ {0,3}> ?/;
const ITEM = /^(\s*)([-*+]|\d{1,9}[.)])(\s+|$)/;
const DELIM = /^\s*\|?\s*:?-+:?\s*(\|\s*:?-+:?\s*)*\|?\s*$/;
const PUNCT = "!\"#$%&'()*+,-./:;<=>?@[\\]^_`{|}~";

const indent = (line) => line.match(/^\s*/)[0].replace(/\t/g, "    ").length;
const blank = (line) => line.trim() === "";

// slug is GitHub's heading id: lower case, punctuation dropped, spaces to -.
export function slug(text) {
  return text.trim().toLowerCase().replace(/[^\p{L}\p{N}\s_-]/gu, "").replace(/\s/g, "-");
}

// startsBlock: a line that ends a paragraph.
const startsBlock = (line, next) => FENCE.test(line) || HEADING.test(line) || RULE.test(line) || QUOTE.test(line) ||
  ITEM.test(line) || /^\s*<!--/.test(line) || (line.includes("|") && next !== undefined && DELIM.test(next) && next.includes("-"));

export function render(text, opts) {
  const ctx = { link: (opts && opts.link) || (() => null), image: (opts && opts.image) || (() => null), ids: {} };
  return blocks(text.replace(/\r\n?/g, "\n").split("\n"), ctx);
}

function blocks(lines, ctx) {
  const out = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    let m;
    if (blank(line)) { i++; continue; }
    if (/^\s*<!--/.test(line)) { // a comment: dropped, to its end
      while (i < lines.length && !lines[i].includes("-->")) i++;
      const rest = (lines[i] || "").slice((lines[i] || "").indexOf("-->") + 3);
      i++;
      if (rest.trim()) lines.splice(i, 0, rest);
      continue;
    }
    if ((m = line.match(FENCE))) {
      const close = new RegExp("^ {0,3}" + m[1][0] + "{" + m[1].length + ",}\\s*$");
      const body = [];
      for (i++; i < lines.length && !close.test(lines[i]); i++) body.push(lines[i]);
      i++;
      const pre = h("pre", { class: "md-code" }, h("code", { text: body.join("\n") }));
      out.push(m[2] === "math" ? h("figure", { class: "md-formula" }, h("figcaption", { text: "Formula (LaTeX)" }), pre) : pre);
      continue;
    }
    if ((m = line.match(HEADING))) {
      const el = h("h" + m[1].length, { class: "md-h" }, inline(m[2] || "", ctx));
      let id = slug(el.textContent);
      if (ctx.ids[id] !== undefined) id += "-" + ++ctx.ids[id];
      else ctx.ids[id] = 0;
      el.id = id;
      out.push(el);
      i++;
      continue;
    }
    if (RULE.test(line)) { out.push(h("hr")); i++; continue; }
    if (QUOTE.test(line)) {
      const body = [];
      while (i < lines.length && !blank(lines[i]) && (QUOTE.test(lines[i]) || !startsBlock(lines[i], lines[i + 1]))) body.push(lines[i++].replace(QUOTE, ""));
      out.push(h("blockquote", {}, blocks(body, ctx)));
      continue;
    }
    if (line.includes("|") && i + 1 < lines.length && DELIM.test(lines[i + 1]) && lines[i + 1].includes("-")) {
      const align = cells(lines[i + 1]).map((c) => (/^:-+:$/.test(c) ? "center" : /-:$/.test(c) ? "right" : /^:/.test(c) ? "left" : ""));
      const head = cells(line);
      const rows = [];
      for (i += 2; i < lines.length && !blank(lines[i]) && lines[i].includes("|"); i++) rows.push(cells(lines[i]));
      const cell = (tag, text, j) => h(tag, { class: align[j] ? "md-" + align[j] : "" }, inline(text, ctx));
      out.push(h("div", { class: "md-tablewrap" }, h("table", { class: "md-table" },
        h("thead", {}, h("tr", {}, head.map((c, j) => cell("th", c, j)))),
        rows.length ? h("tbody", {}, rows.map((r) => h("tr", {}, head.map((_, j) => cell("td", r[j] || "", j))))) : null)));
      continue;
    }
    if (ITEM.test(line)) { i = list(lines, i, out, ctx); continue; }
    const para = [line.trim()];
    for (i++; i < lines.length && !blank(lines[i]) && !startsBlock(lines[i], lines[i + 1]); i++) para.push(lines[i].trim());
    out.push(h("p", {}, inline(para.join("\n"), ctx)));
  }
  return out;
}

// cells splits a table row on its unescaped pipes; \| is a pipe in a cell.
export function cells(row) {
  let s = row.trim();
  if (s.startsWith("|")) s = s.slice(1);
  if (s.endsWith("|") && !s.endsWith("\\|")) s = s.slice(0, -1);
  return s.split(/(?<!\\)\|/).map((c) => c.trim().replace(/\\\|/g, "|"));
}

// list reads the list starting at lines[i] (its items at that indent, each
// item's own lines dedented and read as blocks) into out; the next line.
function list(lines, i, out, ctx) {
  const first = lines[i].match(ITEM);
  const base = indent(first[1]);
  const ordered = /\d/.test(first[2]);
  const items = [];
  let loose = false;
  while (i < lines.length) {
    const m = lines[i].match(ITEM);
    if (!m || indent(m[1]) !== base || /\d/.test(m[2]) !== ordered) break;
    const offset = m[0].length;
    const body = [lines[i].slice(offset)];
    let gap = false;
    for (i++; i < lines.length; i++) {
      const l = lines[i];
      if (blank(l)) { gap = true; body.push(""); continue; }
      if (indent(l) > base) { if (gap) loose = true; gap = false; body.push(l.slice(Math.min(indent(l), offset))); continue; }
      if (!gap && !startsBlock(l, lines[i + 1])) { body.push(l.trim()); continue; } // a lazy continuation
      break;
    }
    while (body.length && blank(body[body.length - 1])) body.pop();
    if (gap && i < lines.length && ITEM.test(lines[i]) && indent(lines[i].match(ITEM)[1]) === base) loose = true;
    items.push({ body, start: ordered ? parseInt(m[2], 10) : null });
  }
  const el = h(ordered ? "ol" : "ul", { class: "md-list", start: ordered && items[0].start !== 1 ? items[0].start : null });
  for (const it of items) {
    const kids = blocks(it.body, ctx);
    // A tight list's paragraphs are the item's text.
    el.append(h("li", {}, loose ? kids : kids.map((k) => (k.tagName === "P" ? [...k.childNodes] : k))));
  }
  out.push(el);
  return i;
}

// inline reads a paragraph's text: code, escapes, comments, anchors, images,
// links, emphasis; everything else is text.
function inline(s, ctx) {
  const out = [];
  let buf = "";
  const flush = () => { if (buf) out.push(buf); buf = ""; };
  for (let i = 0; i < s.length;) {
    const c = s[i];
    if (c === "\\" && PUNCT.includes(s[i + 1] || " ")) { buf += s[i + 1]; i += 2; continue; }
    if (c === "`") {
      const run = s.slice(i).match(/^`+/)[0];
      const end = codeEnd(s, i + run.length, run.length);
      if (end < 0) { buf += run; i += run.length; continue; }
      let code = s.slice(i + run.length, end).replace(/\n/g, " ");
      if (/^ .*[^ ].* $/.test(code)) code = code.slice(1, -1);
      flush();
      out.push(h("code", { text: code }));
      i = end + run.length;
      continue;
    }
    if (s.startsWith("<!--", i)) {
      const end = s.indexOf("-->", i + 4);
      if (end >= 0) { i = end + 3; continue; }
    }
    if (c === "<") {
      const a = s.slice(i).match(/^<a id="([^"<>]+)"\s*><\/a>/);
      if (a) { flush(); out.push(h("a", { id: a[1], class: "md-anchor" })); i += a[0].length; continue; }
    }
    if (c === "!" && s[i + 1] === "[") {
      const l = link(s, i + 1);
      if (l) {
        flush();
        out.push(ctx.image(l.target, l.text) || l.text);
        i = l.end;
        continue;
      }
    }
    if (c === "[") {
      const l = link(s, i);
      if (l) {
        flush();
        const kids = inline(l.text, ctx);
        out.push(ctx.link(l.target, kids) || h("a", { href: l.target }, kids));
        i = l.end;
        continue;
      }
    }
    if (c === "*" || c === "_") {
      const e = emphasis(s, i);
      if (e) {
        flush();
        out.push(h(e.n === 2 ? "strong" : "em", {}, inline(s.slice(i + e.n, e.close), ctx)));
        i = e.close + e.n;
        continue;
      }
    }
    if (c === "\n") { buf += " "; i++; continue; }
    buf += c;
    i++;
  }
  flush();
  return out;
}

// codeEnd is where the code span opened by n backticks closes (a run of
// exactly n), or -1.
function codeEnd(s, from, n) {
  const re = /`+/g;
  re.lastIndex = from;
  for (let m; (m = re.exec(s));) if (m[0].length === n) return m.index;
  return -1;
}

// link reads [text](target) at s[i]: brackets in the text nest, and a code
// span in it may hold any bracket. Null when it is not a link.
function link(s, i) {
  let depth = 0, j = i;
  for (; j < s.length; j++) {
    const c = s[j];
    if (c === "\\") { j++; continue; }
    if (c === "`") {
      const run = s.slice(j).match(/^`+/)[0];
      const end = codeEnd(s, j + run.length, run.length);
      if (end >= 0) { j = end + run.length - 1; continue; }
      j += run.length - 1;
      continue;
    }
    if (c === "[") depth++;
    else if (c === "]" && --depth === 0) break;
  }
  if (depth !== 0 || s[j + 1] !== "(") return null;
  const m = s.slice(j + 2).match(/^\s*<?([^\s()<>]*)>?(?:\s+"[^"]*")?\s*\)/);
  if (!m) return null;
  return { text: s.slice(i + 1, j), target: m[1], end: j + 2 + m[0].length };
}

// emphasis reads the *em*, **strong**, _em_ or __strong__ opened at s[i]:
// the opener is followed by a non-space and closed by the same run after a
// non-space; an underscore inside a word (snake_case, κ^D_y) is text.
// Null when it is not emphasis.
function emphasis(s, i) {
  const c = s[i];
  const run = s.slice(i).match(c === "*" ? /^\*+/ : /^_+/)[0];
  const n = Math.min(run.length, 2);
  if (run.length > 2 || !s[i + n] || /\s/.test(s[i + n])) return null;
  const word = /[\p{L}\p{N}]/u;
  if (c === "_" && i > 0 && word.test(s[i - 1])) return null;
  for (let j = i + n; j < s.length; j++) {
    if (s[j] === "\\") { j++; continue; }
    if (s[j] === "`") {
      const r = s.slice(j).match(/^`+/)[0];
      const end = codeEnd(s, j + r.length, r.length);
      j = (end >= 0 ? end + r.length : j + r.length) - 1;
      continue;
    }
    if (s[j] !== c) continue;
    const close = s.slice(j).match(c === "*" ? /^\*+/ : /^_+/)[0];
    if (close.length === n && !/\s/.test(s[j - 1]) && j > i + n && !(c === "_" && word.test(s[j + n] || ""))) return { n, close: j };
    j += close.length - 1;
  }
  return null;
}
