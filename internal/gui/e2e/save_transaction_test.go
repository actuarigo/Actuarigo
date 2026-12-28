//go:build e2e

package e2e

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// Refuse the first run update at the disk boundary. All other operations
// use the server's normal files, validation and response encoding.
type transactionFiles struct {
	gui.Files
	attempts atomic.Int32
}

func (f *transactionFiles) Write(path string, data []byte) error {
	if filepath.Base(path) == "e2e_run.yaml" && f.attempts.Add(1) == 1 {
		return fs.ErrPermission
	}
	return f.Files.Write(path, data)
}

func TestSaveTransaction(t *testing.T) {
	files := &transactionFiles{Files: gui.Disk()}
	e := newEnvFiles(t, e2eProjection, files)
	e.open("/liabilities/products")
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join(e.td, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	const projection = "e2e_projection.yaml"
	const run = "e2e_run.yaml"
	const product = "liability_assumptions_newterm.yaml"
	before, original := read(projection), read(run)

	var message string
	e.js(fmt.Sprintf(`(async () => {
	  const { saveTransaction } = await import("/save_transaction.js");
	  const { api } = await import("/api.js");
	  const path = %q;
	  const { values } = await api.doc("run", path);
	  const req = { kind: "run", path, values: { ...values, lines: ["preneed"] } };
	  let approved = false;
	  const events = [];
	  window.resumeSave = saveTransaction([{
	    label: "Product",
	    write: async () => {
	      events.push("create");
	      const r = await api.changeProducts({ action: "create", name: "newterm", product: "term", start: "blank" });
	      return { ...r, saved: r.ok };
	    },
	  }, {
	    label: "Run list",
	    approve: () => approved,
	    write: async () => {
	      events.push("write");
	      const r = await api.saveDoc(req);
	      if (r.saved) throw new Error("Drop the receipt after the write");
	      return r;
	    },
	    reread: async () => {
	      events.push("read");
	      const fresh = await api.doc("run", path, "", true);
	      return JSON.stringify(fresh.values.lines) === '["preneed"]' ? "applied" : "conflict";
	    },
	  }]);
	  window.saveEvents = events;
	  const canceled = await window.resumeSave();
	  approved = true;
	  return canceled.message;
	})()`, filepath.Join(e.td, run)), &message)
	if message != "Canceled. No files were written." || read(projection) != before || read(run) != original ||
		files.Exists(filepath.Join(e.td, product)) || files.attempts.Load() != 0 {
		t.Fatalf("cancellation: %q", message)
	}

	e.js("resumeSave().then(r => r.message)", &message)
	created, assumptions := read(projection), read(product)
	if !strings.HasPrefix(message, "Product saved. Run list not saved. ") ||
		!strings.Contains(created, product) || assumptions == "" || read(run) != original || files.attempts.Load() != 1 {
		t.Fatalf("refused run update: %q, projection %s", message, created)
	}

	e.js("resumeSave().then(r => r.message)", &message)
	updated := read(run)
	if message != "Product saved. Run list save unconfirmed. Check the file before retrying." ||
		updated == original || !strings.Contains(updated, "preneed") || files.attempts.Load() != 2 {
		t.Fatalf("lost receipt: %q, run %s", message, updated)
	}

	e.js("resumeSave().then(r => r.message + ' ' + saveEvents.join(','))", &message)
	if message != "Product saved. Run list verified on disk. create,write,write,read" ||
		read(run) != updated || read(projection) != created || read(product) != assumptions || files.attempts.Load() != 2 {
		t.Fatalf("reread: %q", message)
	}
	e.noErrors("save transaction")
}

func TestSaveTransactionDiagnostics(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/products")
	path := filepath.Join(e.td, "unfinished.yaml")
	var result struct {
		Message string
		Errors  []string
	}
	e.js(fmt.Sprintf(`(async () => {
	  const { saveTransaction } = await import("/save_transaction.js");
	  const { api } = await import("/api.js");
	  const req = { kind: "liability", product: "term", new: true, draft: true,
	    path: %q, extends: %q, values: { basis_name: "Unfinished" }, overrides: ["basis_name"] };
	  const save = saveTransaction([{ label: "Product", write: () => api.saveDoc(req) }]);
	  const r = await save();
	  return { message: r.message, errors: r.receipts[0]?.errors };
	})()`, path, filepath.Join(e.td, "missing-base.yaml")), &result)
	b, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(b), "missing-base.yaml") || !strings.Contains(string(b), "Unfinished") ||
		len(result.Errors) == 0 || result.Message != "Product saved with issues. "+strings.Join(result.Errors, " ") {
		t.Fatalf("draft: %+v, file %s, read error %v", result, b, err)
	}
	e.noErrors("diagnostic save")
}

// Exercise the page's Save across sections. Refuse its second POST, then
// lose the reply to the retry after the real server has written the model.
func TestSaveTransactionProjectionPage(t *testing.T) {
	e, _, plan := scenarioSetsEnv(t)
	const fin, model = "financials.yaml", "e2e_projection.yaml"
	before, original := e.readFile(fin), e.readFile(model)
	e.onSettings("e2e_run")
	e.projGo("statements")
	e.typeIn("#field-company_name input", "Transaction Test")
	e.projGo("scenarios")
	e.js(`document.querySelector("[data-browse='scenarios.interest']").click()`, nil)
	e.pickPath(plan)
	e.wait(`/plan_2026/.test(document.getElementById("field-scenarios.interest").textContent)`)
	e.js(`(() => {
	  const send = window.fetch;
	  window.writes = [];
	  window.fetch = async (...args) => {
	    if (args[0] === "/api/doc" && args[1]?.method === "POST") {
	      writes.push(JSON.parse(args[1].body).kind);
	      if (writes.length === 2) return Response.json({ ok: false, saved: false, errors: ["Busy"] });
	      if (writes.length === 3) { await send(...args); return new Response(""); }
	    }
	    return send(...args);
	  };
	})()`, nil)
	check := func(want string) {
		t.Helper()
		var got string
		e.js("writes.join(',')", &got)
		if got != want {
			t.Fatalf("writes %q, want %q", got, want)
		}
	}
	e.clickSel("#btnSave")
	e.wait(`!!document.getElementById("sharing-warning")`)
	e.click("dialog .dfoot", "Cancel")
	e.wait(`[...document.querySelectorAll(".toast")].some(t => t.textContent.includes("Canceled. No files were written."))`)
	check("")
	if e.readFile(fin) != before || e.readFile(model) != original {
		t.Fatal("cancel changed files")
	}
	e.clickSel("#btnSave")
	e.wait(`!!document.getElementById("sharing-warning")`)
	e.click("dialog .dfoot", "Change them")
	e.wait(`document.getElementById("banners").textContent.includes("Statements saved. Model not saved. Busy")`)
	check("financials,projection")
	saved := e.readFile(fin)
	if !strings.Contains(saved, "Transaction Test") || e.readFile(model) != original {
		t.Fatal("expected only the statements edit")
	}
	e.clickSel("#btnSave")
	e.wait(`document.getElementById("banners").textContent.includes("Model save unconfirmed")`)
	updated := e.readFile(model)
	if !strings.Contains(updated, "plan_2026.yaml") {
		t.Fatal("missing model edit")
	}
	e.clickSel("#btnSave")
	e.wait(`document.getElementById("unsaved").classList.contains("hidden") && !document.querySelector("#banners .bad")`)
	check("financials,projection,projection")
	if e.readFile(fin) != saved || e.readFile(model) != updated {
		t.Fatal("verification changed files")
	}
	e.noErrors("projection retry")
}

func TestSaveTransactionProductPage(t *testing.T) {
	files := &transactionFiles{Files: gui.Disk()}
	e := newEnvFiles(t, e2eProjection, files)
	const model, run, product = "e2e_projection.yaml", "e2e_run.yaml", "liability_assumptions_newterm.yaml"
	before := e.readFile(run)
	e.open("/liabilities/products")
	e.click("#stripActions", "New product…")
	e.wait(`!!document.querySelector("dialog select[aria-label='Product type']")`)
	e.js(`(() => {
	  const s = document.querySelector("dialog select[aria-label='Product type']");
	  s.value = "term";
	  s.dispatchEvent(new Event("change"));
	  document.querySelector("dialog input[aria-label='Name']").value = "newterm";
	})()`, nil)
	e.click("dialog .dfoot", "Create")
	e.wait(`document.querySelector("dialog")?.textContent.includes("Product newterm saved. Run list for e2e_run not saved.")`)
	created, assumptions := e.readFile(model), e.readFile(product)
	if !strings.Contains(created, product) || assumptions == "" || e.readFile(run) != before || files.attempts.Load() != 1 {
		t.Fatal("expected only product creation")
	}
	e.click("dialog .dfoot", "Retry")
	e.noInforceFile()
	e.wait(`location.hash === "#/product/newterm/policies/inforce"`)
	updated := e.readFile(run)
	if files.attempts.Load() != 2 || e.readFile(model) != created || e.readFile(product) != assumptions ||
		updated == before || !strings.Contains(updated, "preneed") || strings.Contains(updated, "newterm") {
		t.Fatalf("retry did not update just the run list: %s", updated)
	}
	e.noErrors("product retry")
}
