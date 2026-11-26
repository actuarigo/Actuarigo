//go:build e2e

package e2e

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// SN2b: a sensitivity's liability files on the product page's frame.

// addSens adds a sensitivity to the run's sensitivities file (td's): name
// changing line through file (absolute; written relative to the
// sensitivities file), or every product (line "").
func (e *env) addSens(name, line, file string) {
	e.t.Helper()
	sp := filepath.Join(e.td, "sensitivities.yaml")
	raw, err := os.ReadFile(sp)
	if err != nil || !strings.Contains(string(raw), "sensitivities:") {
		raw = []byte("format_version: 2\n\nsensitivities:\n")
	}
	rel, _ := filepath.Rel(filepath.Dir(sp), file)
	s := strings.TrimRight(string(raw), "\n") + "\n  - name: " + name + "\n"
	if line == "" {
		s += "    all_lines: " + rel + "\n"
	} else {
		s += "    lines:\n      " + line + ": " + rel + "\n"
	}
	if err := os.WriteFile(sp, []byte(s), 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// sensRoute is a sensitivity's page for a product (line "": every
// product), at a section.
func sensRoute(name, line, section string) string {
	r := "/sensitivity/" + url.PathEscape(name)
	if line == "" {
		r += "/products"
	} else {
		r += "/product/" + url.PathEscape(line)
	}
	if section != "" {
		r += "/" + section
	}
	return r
}

// openSens adds a sensitivity over one line (addSens) and opens its page
// at a section, waiting for it drawn.
func (e *env) openSens(name, line, file, section string) {
	e.t.Helper()
	e.addSens(name, line, file)
	e.open(sensRoute(name, line, section))
	e.wait(`!!document.getElementById("page-title") && !!document.querySelector("#sens-head") && !!document.querySelector(".kpage")`)
}

// railSections are the index's sections, by name.
func (e *env) railSections() []string {
	e.t.Helper()
	var out []string
	e.js(`[...document.querySelectorAll("#rail nav.list a")].map((a) => a.textContent)`, &out)
	return out
}
