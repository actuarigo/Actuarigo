// Run with node internal/gui/e2e/save_transaction_test.mjs
import { readFile } from "node:fs/promises";

// The GUI serves ES modules directly, without a Node package.
const source = await readFile(new URL("../web/save_transaction.js", import.meta.url), "utf8");
const { saveTransaction } = await import("data:text/javascript," + encodeURIComponent(source));

function check(actual, want) {
  if (JSON.stringify(actual) !== JSON.stringify(want)) {
    throw new Error(JSON.stringify({ actual, want }));
  }
}

const saved = { ok: true, saved: true, mode: "patched", errors: [], messages: [] };
const refused = { ok: false, saved: false, errors: ["File is busy."] };
const diagnostic = { ...saved, ok: false, errors: ["Check rates."] };

async function cases() {
  const calls = [];
  const first = {
    label: "Statements",
    write() { calls.push("statements"); return diagnostic; },
  };
  const second = {
    label: "Scenarios",
    write() { calls.push("scenarios"); return refused; },
  };
  const cancel = saveTransaction([
    { ...first, approve: () => true },
    { ...second, approve: async () => false },
  ]);
  check((await cancel()).message, "Canceled. No files were written.");
  check(calls, []);

  const concurrent = saveTransaction([{
    label: "Product",
    write() { calls.push("create"); return saved; },
  }]);
  await Promise.all([concurrent(), concurrent()]);
  check(calls.splice(0), ["create"]);

  let attempts = 0;
  const resume = saveTransaction([first, {
    ...second,
    write() { return attempts++ ? saved : second.write(); },
  }]);
  const partial = await resume();
  check(partial.message, "Statements saved with issues. Check rates. Scenarios not saved. File is busy.");
  check(partial.completed, ["Statements"]);
  check(partial.pending, ["Scenarios"]);
  check((await resume()).message, "Statements saved with issues. Check rates. Scenarios saved.");
  check((await resume()).status, "diagnostics");
  check(calls, ["statements", "scenarios"]);
  check(attempts, 2);

  for (const applied of [true, false]) {
    const events = [];
    let reads = 0;
    const retry = saveTransaction([{
      label: "Run list",
      write() {
        events.push("write");
        if (events.length > 1) return saved;
        if (applied) throw new Error("Lost receipt");
        return {}; // api.js can receive an unreadable response body.
      },
      reread() {
        events.push("read");
        if (++reads === 1) throw new Error("Offline");
        if (reads === 2) return "conflict";
        return applied ? "applied" : "unchanged";
      },
    }]);
    check((await retry()).message, "Run list save unconfirmed. Check the file before retrying.");
    check(events, ["write"]);
    check((await retry()).status, "unknown");
    check((await retry()).status, "unknown");
    check((await retry()).status, "saved");
    check(events, ["write", "read", "read", "read", ...(applied ? [] : ["write"])]);
  }
}

await cases();

// A new edit invalidates the plan, including the rest of an uncertain
// save. Check the disk before abandoning it and never replay stale data.
for (const state of ["applied", "unchanged"]) {
  let current = true;
  const calls = [];
  const save = saveTransaction([{
    label: "Statements",
    write() { calls.push("write"); return {}; },
    reread() { calls.push("read"); return state; },
    done() { calls.push("done"); },
  }, {
    label: "Run",
    write() { calls.push("stale"); return saved; },
  }], () => current);
  check((await save()).status, "unknown");
  current = false;
  check((await save()).status, "edited");
  check(calls, state === "applied" ? ["write", "read", "done"] : ["write", "read"]);
}
