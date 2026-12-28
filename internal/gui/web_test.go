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
// canceled.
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

// pathWord is a name that says it holds a path or a folder (ctx.dir,
// runDir, sample_path), pathSubject one a text cut is called by when it is
// one (p, abs); made is what may be made of a name before its use:
// dir.replace(/x$/, "").
var (
	pathWord    = regexp.MustCompile(`(?i)(?:^|[._$])(?:\w*(?:dir|dirname|folder|path|root))$`)
	pathSubject = regexp.MustCompile(`(?i)^(?:p|pth|abs|file|\w*(?:dir|folder|path|file))$`)
	pathSource  = regexp.MustCompile(`(?i)(?:dir|dirname|folder|path|root)\b`)
	made        = `(?:\.replace\(/(?:\\.|\[(?:\\.|[^\]])*\]|[^/\\\[])+/\w*,\s*"[^"]*"\))?`
	name        = `([\w$]+(?:\.[\w$]+)*?)`
	// The start of a text tested: the text, the folder, a separator added.
	cutTest = regexp.MustCompile(name + `\.(?:startsWith|indexOf)\(\s*` + name + made + `\s*(?:(\+\s*["'](?:/|\\\\)["'])\s*)?\)`)
	cutHead = regexp.MustCompile(name + `\.(?:slice|substring|substr)\(\s*0\s*,\s*` + name + made + `\.length\s*\)\s*===?\s*` + name + `(?:[^\w$.]|$)`)
	cutAway = regexp.MustCompile(name + `\.replace\(\s*` + name + made + `\s*(\+\s*["'](?:/|\\\\)["']\s*)?,\s*(?:""|'')\s*\)`)
)

// prefixCut finds the lines of a script that cut a path at a folder's
// length themselves: a test of the start (p.startsWith(dir),
// p.indexOf(dir + "/"), p.slice(0, d.length) === d) with a cut at that
// length there or within two lines, the length written there or held in a
// variable, and p.replace(dir, ""). Such a cut takes /m/config2/t.csv as
// inside /m/config and writes "2/t.csv", another file (ACT-355), or, with
// "/" alone as the separator, takes no file as inside a Windows folder
// (ACT-358): picker.js relTo is the one helper. Only a path counts: the
// folder or the text cut is named as one (pathWord, pathSubject), the
// folder's name was given one within the ten lines before, or a separator
// is added to it; the start of a key or a word is no concern of this.
func prefixCut(src string) map[int]string {
	lines := strings.Split(src, "\n")
	at := map[int]string{} // the folder's name, by line
	for i, line := range lines {
		near := strings.Join(lines[max(i-2, 0):min(i+3, len(lines))], "\n")
		after := strings.Join(lines[i:min(i+3, len(lines))], "\n")
		isPath := func(text, dir, sep string) bool {
			if sep != "" || pathWord.MatchString(dir) || pathSubject.MatchString(text[strings.LastIndex(text, ".")+1:]) {
				return true
			}
			given := regexp.MustCompile(`(?:^|[^\w$.])` + regexp.QuoteMeta(dir) + `\s*=\s*([^=;,][^;]*)`)
			for _, l := range lines[max(i-10, 0) : i+1] {
				if m := given.FindStringSubmatch(l); m != nil && pathSource.MatchString(m[1]) {
					return true
				}
			}
			return false
		}
		for _, m := range cutTest.FindAllStringSubmatch(line, -1) {
			length := regexp.QuoteMeta(m[2]) + made + `\.length\b`
			cut := regexp.MustCompile(`\.(?:slice|substring|substr)\(\s*` + length).MatchString(after)
			for _, held := range regexp.MustCompile(`([\w$]+)\s*=\s*`+length).FindAllStringSubmatch(near, -1) {
				cut = cut || regexp.MustCompile(`\.(?:slice|substring|substr)\(\s*`+regexp.QuoteMeta(held[1])+`\b`).MatchString(after)
			}
			if cut && isPath(m[1], m[2], m[3]) {
				at[i+1] = m[2]
			}
		}
		for _, m := range cutHead.FindAllStringSubmatch(line, -1) {
			if m[2] == m[3] && isPath(m[1], m[2], "") {
				at[i+1] = m[2]
			}
		}
		for _, m := range cutAway.FindAllStringSubmatch(line, -1) {
			if isPath(m[1], m[2], m[3]) {
				at[i+1] = m[2]
			}
		}
	}
	return at
}

// No page cuts a path at a folder's length itself, with the separator or
// without (picker.js relTo is the shared helper).
func TestNoPrefixPathCut(t *testing.T) {
	// A line that may, by its file and its text (its number moves with any
	// change above it), with why.
	fine := map[string]string{
		`web/picker.js: return file.startsWith(at + "/") ? file.slice(at.length).replace(/^\/+/, "") : p;`:                                                                                               "relTo itself",
		`web/pages/portfolios.js: const within = (hash) => { const r = hash.split("?")[0]; return r === salesBase || (r.startsWith(salesBase + "/") && /^\d+$/.test(r.slice(salesBase.length + 1))); };`: "a page's route, always with /",
	}
	found := map[string]bool{}
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		lines := strings.Split(string(raw), "\n")
		for n, dir := range prefixCut(string(raw)) {
			at := p + ": " + strings.TrimSpace(lines[n-1])
			found[at] = true
			if fine[at] == "" {
				t.Errorf("%s:%d cuts a path at the length of %s: use picker.js relTo", p, n, dir)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for p := range fine {
		if !found[p] {
			t.Errorf("%s no longer needs its exception: remove it", p)
		}
	}
	for src, want := range map[string]bool{
		// The copies ACT-355 and ACT-358 removed, each form.
		`const rel = (p) => { const d = ctx.dir || ""; return d && p.startsWith(d) ? p.slice(d.length).replace(/^[\\/]+/, "") : p; };`:                        true,
		`const relTo = (dir, p) => (p && p.startsWith(dir + "/") ? p.slice(dir.length + 1) : p);`:                                                             true,
		`const relToDir = (dir, p) => (p && p.startsWith(dir.replace(/[\\/]$/, "") + "/") ? p.slice(dir.replace(/[\\/]$/, "").length + 1) : p);`:              true,
		`const r = /^([\\/]|[A-Za-z]:)/.test(v) && dir && v.startsWith(dir.replace(/[\\/]$/, "") + "/") ? v.slice(dir.replace(/[\\/]$/, "").length + 1) : v;`: true,
		`const rel = (p) => { const d = dirname(path); return p && p.startsWith(d + "/") ? p.slice(d.length + 1) : p; };`:                                     true,
		`const rel = (p) => (p && p.startsWith(m.dir + "/") ? p.slice(m.dir.length + 1) : p);`:                                                                true,
		`rv.financials = p.startsWith(runDir + "/") ? p.slice(runDir.length + 1) : p || NONE;`:                                                                true,
		`const fromRun = (abs) => (abs.startsWith(runDir + "/") ? abs.slice(runDir.length + 1) : abs);`:                                                       true,
		"const dir = dirname(st.projection) + \"/\";\nconst shown = (p) => (p.startsWith(dir) ? p.slice(dir.length) : p);":                                    true,
		`runs.filter((r) => r.dir.startsWith(runs.dir + "/")).map((r) => r.dir.slice(runs.dir.length + 1) + "/");`:                                            true,
		// The same written another way.
		"if (p.indexOf(ctx.dir) === 0) {\n  return p.substring(ctx.dir.length + 1);\n}": true,
		`p.indexOf(dir + "/") === 0 ? p.slice(dir.length + 1) : p`:                      true,
		`v.startsWith(dir.replace(/[\\/]$/, "")) ? v.slice(dir.length) : v`:             true,
		"const n = d.length;\nreturn p.startsWith(d) ? p.slice(n) : p;":                 true,
		"const at = dirname(x);\nreturn v.startsWith(at) ? v.slice(at.length) : v;":     true,
		`v.startsWith(at + "\\") ? v.slice(at.length + 1) : v`:                          true,
		`p.slice(0, d.length) === d ? p.slice(d.length + 1) : p`:                        true,
		`p.replace(d, "")`:       true,
		`v.replace(dir, "")`:     true,
		`v.replace(d + "/", "")`: true,
		// No path, or no cut.
		`relTo(dir, p)`:                                              false,
		`hash.startsWith(base + "/")`:                                false,
		`p.replace(/\/$/, "").startsWith(dir + "/")`:                 false,
		`name.replace(suffix, "")`:                                   false,
		`hash.startsWith(PREFIX) ? hash.slice(PREFIX.length) : hash`: false,
		`id.startsWith(key) ? id.slice(key.length) : ""`:             false,
	} {
		if got := len(prefixCut(src)) > 0; got != want {
			t.Errorf("found %v, want %v: %s", got, want, src)
		}
	}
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
// gray of a value from the base, !!ctx.inherited), never tested to pick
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
