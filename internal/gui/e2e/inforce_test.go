//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// Liabilities › In-force files: a card per file the projection reads (the
// preneed file two lines read is one card); the term card's records and
// face total are the summary's; the SPIA card shows no face total; Show
// the first rows draws a table.
func TestInforceFilesPage(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/inforce")
	e.wait(`document.querySelectorAll(".card.ifile").length > 0`)
	var files []string
	e.js(`[...document.querySelectorAll(".card.ifile")].map((c) => c.dataset.file)`, &files)
	want := []string{"modelpoints.csv", "modelpoints_term.csv", "modelpoints_spia.csv", "modelpoints_fda.csv", "modelpoints_ul.csv", "modelpoints_ulsg.csv",
		"modelpoints_fia.csv", "modelpoints_iul.csv", "modelpoints_iswl.csv", "modelpoints_endowment.csv"}
	if strings.Join(files, " ") != strings.Join(want, " ") {
		t.Errorf("cards:\n%v\nwant\n%v", files, want)
	}
	var users int
	e.js(`document.querySelectorAll('.card.ifile[data-file="modelpoints.csv"] .user').length`, &users)
	if users != 2 {
		t.Errorf("the preneed file's card lists %d lines, want 2 (preneed, preneed_re)", users)
	}

	var got struct{ Records, Face, WantRecords, WantFace string }
	e.js(`(async () => {
		const s = await (await fetch("/api/inforce/summary?line=term", { headers: { "X-Token": new URLSearchParams(location.search).get("t") } })).json();
		const c = document.querySelector('.card.ifile[data-file="modelpoints_term.csv"]');
		return { Records: c.querySelector("[data-records]").textContent, Face: c.querySelector('[data-total="face"] strong').textContent,
			WantRecords: s.records.toLocaleString("en-US"), WantFace: Math.round(s.totals.face).toLocaleString("en-US") };
	})()`, &got)
	if got.Records != got.WantRecords || got.Face != got.WantFace || got.Face == "0" {
		t.Errorf("term card: %+v", got)
	}
	var spiaFace, spiaPolicies bool
	e.js(`!!document.querySelector('.card.ifile[data-file="modelpoints_spia.csv"] [data-total="face"]')`, &spiaFace)
	e.js(`!!document.querySelector('.card.ifile[data-file="modelpoints_spia.csv"] [data-total="policies"]')`, &spiaPolicies)
	if spiaFace || !spiaPolicies {
		t.Errorf("SPIA card: face total shown %v, policies shown %v", spiaFace, spiaPolicies)
	}

	e.js(`[...document.querySelectorAll('.card.ifile[data-file="modelpoints_term.csv"] button')].find((b) => b.textContent === "Show the first rows").click()`, nil)
	e.wait(`document.querySelectorAll('.card.ifile[data-file="modelpoints_term.csv"] table.data tbody tr').length > 0`)
	e.screenshot("inforce")
	e.noErrors("in-force files")
}

// Use another file… writes the line's inforce key, and the Projections
// › Lines line dialog shows the same file.
func TestInforceUseAnotherFile(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/inforce")
	e.wait(`!!document.querySelector('.card.ifile[data-file="modelpoints_term.csv"]')`)
	e.js(`[...document.querySelectorAll('.card.ifile[data-file="modelpoints_term.csv"] button')].find((b) => b.textContent === "Use another file…").click()`, nil)
	e.wait(`[...document.querySelectorAll("dialog .browser .entry")].some((x) => x.textContent === "modelpoints_term_plt.csv")`)
	e.js(`[...document.querySelectorAll("dialog .browser .entry")].find((x) => x.textContent === "modelpoints_term_plt.csv").click()`, nil)
	e.js(`document.querySelector("dialog .dfoot .primary").click()`, nil)
	e.wait(`!!document.querySelector('.card.ifile[data-file="modelpoints_term_plt.csv"]')`)
	raw, _ := os.ReadFile(filepath.Join(e.td, "e2e_projection.yaml"))
	var proj struct {
		Lines []struct{ Name, Inforce string } `yaml:"lines_of_business"`
	}
	if err := yaml.Unmarshal(raw, &proj); err != nil {
		t.Fatal(err)
	}
	for _, l := range proj.Lines {
		if (l.Name == "term") != (l.Inforce == "modelpoints_term_plt.csv") {
			t.Errorf("%s reads %q after Use another file… on term", l.Name, l.Inforce)
		}
	}
	e.noErrors("use another file")
}

// File formats: the standard layout's card lists the lines that use it; a
// code table shows as a codes extra (the fixed width example's sex); with
// Advanced on, Edit as text opens the layout's text and Cancel changes
// nothing.
func TestFileFormatsPage(t *testing.T) {
	e := newEnv(t)
	e.open("/liabilities/formats")
	e.wait(`document.querySelectorAll(".card.fmtcard").length > 0`)
	var users []string
	e.js(`[...document.querySelectorAll('.card.fmtcard[data-path$="/actuarigo_standard.yaml"] .user a')].map((a) => a.textContent)`, &users)
	if strings.Join(users, " ") != "preneed term endowment preneed_re" {
		t.Errorf("standard layout used by %v", users)
	}
	var face, sex string
	e.js(`document.querySelector('.card.fmtcard[data-path$="/actuarigo_standard.yaml"] tr[data-field="face"] td:nth-child(2)').textContent`, &face)
	e.js(`document.querySelector('.card.fmtcard[data-path$="/admin_fixed_width_example.yaml"] tr[data-field="sex"] td:nth-child(3)').textContent`, &sex)
	if face != `column "face"` || !strings.Contains(sex, "codes: 1 = male, 2 = female") {
		t.Errorf("face from %q; sex read as %q", face, sex)
	}
	e.screenshot("formats")
	var unused bool
	e.js(`document.querySelector('.card.fmtcard[data-path$="/admin_fixed_width_example.yaml"] .users').textContent.includes("Used by no product")`, &unused)
	if !unused {
		t.Error("the fixed width example does not say it is not used")
	}
	var editBefore bool
	e.js(`[...document.querySelectorAll(".card.fmtcard button")].some((b) => b.textContent === "Edit as text")`, &editBefore)
	if editBefore {
		t.Error("Edit as text shown with Advanced off")
	}

	path := filepath.Join(e.td, "inforce", "actuarigo_standard.yaml")
	before, _ := os.ReadFile(path)
	e.js(`document.querySelector('#advSwitch input').click()`, nil)
	e.wait(`[...document.querySelectorAll('.card.fmtcard[data-path$="/actuarigo_standard.yaml"] button')].some((b) => b.textContent === "Edit as text")`)
	e.js(`[...document.querySelectorAll('.card.fmtcard[data-path$="/actuarigo_standard.yaml"] button')].find((b) => b.textContent === "Edit as text").click()`, nil)
	e.wait(`!!document.querySelector("dialog textarea") && document.querySelector("dialog textarea").value.includes("Actuarigo standard model point CSV")`)
	e.js(`[...document.querySelectorAll("dialog .dfoot button")].find((b) => b.textContent === "Cancel").click()`, nil)
	e.wait(`!document.querySelector("dialog")`)
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("Cancel changed the layout")
	}
	e.js(`localStorage.setItem("actuarigo.advanced", "0")`, nil)
	e.noErrors("file formats")
}
