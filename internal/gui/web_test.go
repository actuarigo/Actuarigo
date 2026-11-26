package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"unicode"
)

// api.js is the page's one seam to the server: no other module calls fetch.
func TestOnlyAPIFetches(t *testing.T) {
	call := regexp.MustCompile(`\bfetch\(`)
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") || p == "web/api.js" {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if call.MatchString(line) {
				t.Errorf("%s:%d calls fetch; use api.js", p, i+1)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The pages ask in their own dialogs (ui.js modal, askText), never with
// the browser's prompt, alert or confirm, which a desktop window does not
// show (DW2a): prompt answers nothing there, and the page goes on as if
// cancelled.
func TestNoBrowserDialogs(t *testing.T) {
	call := regexp.MustCompile(`(^|[^\w$.]|window\.)(prompt|alert|confirm)\s*\(`)
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(p, ".js") || strings.HasSuffix(p, ".html")) {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if call.MatchString(line) {
				t.Errorf("%s:%d calls the browser's %s: ask in the page's own dialog (ui.js askText, modal)", p, i+1, call.FindStringSubmatch(line)[2])
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The scripts set no inline styles: the page is styled by classes.
func TestNoInlineStyles(t *testing.T) {
	style := regexp.MustCompile(`\.style\.|style:|setAttribute\("style"`)
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if style.MatchString(line) {
				t.Errorf("%s:%d sets an inline style", p, i+1)
			}
		}
		return nil
	})
}

// Every input's source menu is built by kit.js sourceMenu, in one place
// (UI04): no other file writes the menu's entries (Default, Value, the
// In-force column heading, Varies by…, the no-file line) itself, so a
// change to the menu reaches every input.
func TestOneSourceMenu(t *testing.T) {
	inline := regexp.MustCompile(`menu: (async )?\(\) => \(\{ items: (\w+ \? )?\[\{ ?label:`)
	entry := regexp.MustCompile(`label: "Default"|label: "Value"|heading: "In-force column"|label: "Varies by…", value:|label: "No in-force file yet"|label: "By policy year", value:|label: "Table…"`)
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") || p == "web/kit.js" {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			// A menu's items written out by hand (SN2b QA: every source
			// menu, however short, is sourceMenu's).
			if inline.MatchString(line) {
				t.Errorf("%s:%d writes a source menu's items by hand: use kit.js sourceMenu", p, i+1)
			}
			if entry.MatchString(line) {
				t.Errorf("%s:%d builds a source menu entry itself: use kit.js sourceMenu", p, i+1)
			}
		}
		return nil
	})
}

// Every route the server mounts is one api.js calls, and every path api.js
// calls is mounted: no dead endpoint, no call to a missing one.
func TestEveryRouteInAPIJS(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	src := []byte{}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		src = append(src, raw...)
	}
	js, _ := fs.ReadFile(webFS, "web/api.js")
	// A parameterized endpoint is the same mounted route for every date.
	js = []byte(strings.ReplaceAll(strings.ReplaceAll(string(js), "${encodeURIComponent(date)}", "{date}"), "`", "\""))
	routed := map[string]bool{}
	for _, m := range regexp.MustCompile(`HandleFunc\("(?:GET|POST) (/api/[^"]+)"`).FindAllStringSubmatch(string(src), -1) {
		routed[m[1]] = true
		if !strings.Contains(string(js), `"`+m[1]+`"`) && !strings.Contains(string(js), `"`+m[1]+`?`) {
			t.Errorf("%s is mounted but api.js never calls it", m[1])
		}
	}
	for _, m := range regexp.MustCompile(`"(/api/[^"?]+)`).FindAllStringSubmatch(string(js), -1) {
		if !routed[m[1]] {
			t.Errorf("api.js calls %s, which is not mounted", m[1])
		}
	}
	if len(routed) < 10 {
		t.Errorf("only %d routes found", len(routed))
	}
}

// model.js' NAME, the pages' rule for a new name, is the server's
// productName and projectionName, so a name the page accepts is one the
// server takes.
// model.js' CLASS_NAME is the server's className.
func TestClassNameRuleMatchesServer(t *testing.T) {
	js, _ := fs.ReadFile(webFS, "web/model.js")
	m := regexp.MustCompile(`export const CLASS_NAME = /(.*)/u;`).FindSubmatch(js)
	if m == nil || string(m[1]) != className.String() {
		t.Errorf("model.js' CLASS_NAME %q, className /%s/", m, className)
	}
	// The loader's rule (projection checkClassName): any trimmed one-line
	// text without a control character.
	for _, n := range []string{"CML 2026 Q3", "cml_q3", "two  spaces", "a/b", "Prêts 2026 · Q3", "tab\there", "line\nbreak", "bell\a"} {
		if got, want := className.MatchString(n), !strings.ContainsFunc(n, unicode.IsControl); got != want {
			t.Errorf("className on %q: %v, the loader's rule %v", n, got, want)
		}
	}
	for n, want := range map[string]string{"CML 2026 Q3": "CML_2026_Q3", "a/b": "a_b", "Prêts": "Pr_ts"} {
		if got := classStem(n); got != want {
			t.Errorf("a class's file stem of %q: %q, want %q", n, got, want)
		}
	}
}

func TestNameRuleMatchesServer(t *testing.T) {
	js, _ := fs.ReadFile(webFS, "web/model.js")
	m := regexp.MustCompile(`export const NAME = /(.*)/;`).FindSubmatch(js)
	if m == nil {
		t.Fatal("model.js declares no NAME")
	}
	for name, re := range map[string]*regexp.Regexp{"productName": productName, "projectionName": projectionName} {
		if re.String() != string(m[1]) {
			t.Errorf("model.js' NAME is /%s/, %s is /%s/", m[1], name, re)
		}
	}
}

// TestSensitivityNoOlderEditor: no widget chooses an older editor on a
// sensitivity's page (SN2b §2.1): ctx.allLines is read nowhere but
// form.js's mode plumbing, ctx.inherited only passed on as a state (the
// grey of a value from the base, !!ctx.inherited), never tested to pick
// an editor; form.js draws every section in sensitivity mode (no
// SENS_SECTIONS gate).
func TestSensitivityNoOlderEditor(t *testing.T) {
	tested := regexp.MustCompile(`ctx\.inherited`)
	fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for i, line := range strings.Split(string(raw), "\n") {
			if p != "web/form.js" && strings.Contains(line, "ctx.allLines") {
				t.Errorf("%s:%d reads ctx.allLines: a widget draws the product page's editor in sensitivity mode", p, i+1)
			}
			for _, at := range tested.FindAllStringIndex(line, -1) {
				before := line[:at[0]]
				if !strings.HasSuffix(before, "!!") && !strings.HasSuffix(before, "!!(ctx && ") && !strings.HasSuffix(before, "inherited: ") {
					t.Errorf("%s:%d tests ctx.inherited: it is a state passed on, not a choice of editor", p, i+1)
				}
			}
			if p == "web/form.js" && strings.Contains(line, "SENS_SECTIONS") {
				t.Errorf("%s:%d: sensitivity mode is gated by section", p, i+1)
			}
		}
		return nil
	})
}
