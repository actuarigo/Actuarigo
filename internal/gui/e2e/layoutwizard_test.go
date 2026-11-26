//go:build e2e

package e2e

import (
	"context"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// wizJS are the helpers the wizard tests' scripts use: set a select or a
// box and fire its event, wait for a condition.
const wizJS = `
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const until = async (f, what) => { for (let i = 0; i < 200; i++) { const v = f(); if (v) return v; await sleep(50); } throw new Error("timed out: " + what); };
const q = (s) => document.querySelector(s);
const choose = async (s, v) => { const el = await until(() => q(s), s); el.value = v; el.dispatchEvent(new Event("change")); await sleep(30); };
const type = async (s, v) => { const el = await until(() => q(s), s); el.value = v; el.dispatchEvent(new Event("input")); el.dispatchEvent(new Event("change")); await sleep(30); };
const click = async (s) => { (await until(() => q(s), s)).click(); await sleep(30); };
// The page's requests are counted (once per page), so that settled can
// wait for the preview's to answer rather than for a fixed time.
if (!window.__e2eNet) {
	const f = window.fetch, net = window.__e2eNet = { n: 0, quietSince: Date.now() };
	window.fetch = function (...args) { net.n++; return f.apply(this, args).finally(() => { net.n--; net.quietSince = Date.now(); }); };
}
// settled waits for the preview to answer the last change: past its
// debounce (250 ms), then no request in flight for 150 ms.
const settled = async () => {
	await sleep(400);
	await until(() => window.__e2eNet.n === 0 && Date.now() - window.__e2eNet.quietSince >= 150, "the preview's requests");
	await until(() => q("#w-counts") || q("#step-6 .banner.bad"), "the preview");
};
`

// pickSample chooses a file in the open file browser: dirs, then the file.
func (e *env) pickSample(dirs []string, file string) {
	e.t.Helper()
	for _, d := range dirs {
		e.wait(`[...document.querySelectorAll("dialog .browser .entry.dir")].some((x) => x.textContent === "` + d + `")`)
		e.js(`[...document.querySelectorAll("dialog .browser .entry.dir")].find((x) => x.textContent === "`+d+`").click()`, nil)
	}
	e.wait(`[...document.querySelectorAll("dialog .browser .entry")].some((x) => x.textContent === "` + file + `")`)
	e.js(`[...document.querySelectorAll("dialog .browser .entry")].find((x) => x.textContent === "`+file+`").click()`, nil)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
}

// wizardCounts are the wizard's preview counts and the file it saves to.
type wizardCounts struct{ Read, Rejected, File string }

// run runs one line of the e2e run file into out, with its projection.
func (e *env) runLine(proj, line, out string) {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	o := rf.Options(run)
	o.Projection, o.Lines, o.Out, o.Sensitivities = proj, line, out, ""
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatal(err)
	}
}
