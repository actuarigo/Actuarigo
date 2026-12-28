package gui

import (
	"io/fs"
	"regexp"
	"strings"
	"testing"
)

// jsCode is a script with its comments, strings, templates' texts and
// regular expressions blanked (the lines kept), so that its braces and
// calls can be read.
func jsCode(src string) string {
	out := []byte(src)
	blank := func(i int) {
		if out[i] != '\n' {
			out[i] = ' '
		}
	}
	var templates []int // the brace depth inside each open ${…}
	depth, i := 0, 0
	text := func(quote byte) { // from after an opening quote, or a template's }
		for ; i < len(src); i++ {
			switch {
			case src[i] == '\\':
				blank(i)
				i++
				if i < len(src) {
					blank(i)
				}
			case src[i] == quote:
				i++
				return
			case quote == '`' && strings.HasPrefix(src[i:], "${"):
				templates = append(templates, depth)
				blank(i)
				blank(i + 1)
				i += 2
				return
			default:
				blank(i)
			}
		}
	}
	last := byte('(') // the last code character: a / after a value divides
	for i < len(src) {
		c := src[i]
		switch {
		case strings.HasPrefix(src[i:], "//"):
			for i < len(src) && src[i] != '\n' {
				blank(i)
				i++
			}
			continue
		case strings.HasPrefix(src[i:], "/*"):
			end := strings.Index(src[i:], "*/") + i + 2
			for ; i < end; i++ {
				blank(i)
			}
			continue
		case c == '"' || c == '\'' || c == '`':
			i++
			text(c)
			last = '"'
			continue
		case c == '/' && (strings.IndexByte("(,=:[!&|?{};>+", last) >= 0 || strings.HasSuffix(strings.TrimRight(string(out[max(0, i-8):i]), " "), "return")):
			class := false
			for blank(i); src[i+1] != '/' || class; {
				i++
				switch src[i] {
				case '[':
					class = true
				case ']':
					class = false
				case '\\':
					blank(i)
					i++
				}
				blank(i)
			}
			i++
			blank(i)
			i++
			last = '"'
			continue
		case c == '{':
			depth++
		case c == '}' && len(templates) > 0 && templates[len(templates)-1] == depth:
			templates = templates[:len(templates)-1]
			blank(i)
			i++
			text('`')
			last = '"'
			continue
		case c == '}':
			depth--
		}
		if c != ' ' && c != '\n' {
			last = c
		}
		i++
	}
	return string(out)
}

var (
	jsFunction = regexp.MustCompile(`(?:=>|\bfunction\b[^{}]*\))\s*$`)
	jsAwait    = regexp.MustCompile(`\bawait\b`)
	jsArrow    = regexp.MustCompile(`\basync\b[^;{}\n]*=>[^;{}\n]*$`)
	jsAsks     = regexp.MustCompile(`\bshown\(\)|\bisConnected\b`)
	// What a page changes of what the user sees: main, the frame, the
	// strip, the crumbs, the index, and what opens a page in it.
	jsDraws = regexp.MustCompile(`\bfill\(main\b|\bshell\.main\(\)|\bshell\.(?:frame|rail|setCrumbs|setActions|setSave|setDone|offerAdvanced)\(|\bframe\.set\(|\bsetFieldRouter\(|\bform\.redraw\(|\b(?:openDocument|openTablePage|openWizard|openStrategy|openDifferences|openTreaties|sensSections|sensitivityPage|startScreen)\(`)
)

// lateDraws finds, in a script, what a function draws after an await with
// no shown() between: another page may have been opened meanwhile. Each
// function's own statements are read in order, those of the functions
// inside it apart.
func lateDraws(src string) map[int]string {
	code := jsCode(src)
	type fn struct {
		block  bool // a block of the function around it, not a function
		waited bool
	}
	at := map[int]string{}
	stack := []*fn{{}}
	owner := func() *fn {
		for i := len(stack) - 1; ; i-- {
			if !stack[i].block {
				return stack[i]
			}
		}
	}
	read := func(from, to int) {
		type event struct {
			pos  int
			kind byte
			name string
		}
		seg := code[from:to]
		var es []event
		for _, m := range jsAwait.FindAllStringIndex(seg, -1) {
			if jsArrow.MatchString(seg[:m[0]]) {
				continue // in an arrow function's one expression, not here
			}
			es = append(es, event{m[0], 'w', ""})
		}
		for _, m := range jsAsks.FindAllStringIndex(seg, -1) {
			es = append(es, event{m[0], 'a', ""})
		}
		for _, m := range jsDraws.FindAllStringIndex(seg, -1) {
			if strings.HasSuffix(seg[:m[0]], "function ") || strings.HasSuffix(seg[:m[0]], ".") {
				continue // its declaration, or another object's
			}
			es = append(es, event{m[0], 'd', seg[m[0]:m[1]]})
		}
		for len(es) > 0 {
			k := 0
			for i := range es {
				if es[i].pos < es[k].pos {
					k = i
				}
			}
			e := es[k]
			es = append(es[:k], es[k+1:]...)
			f := owner()
			draw := func(e event) {
				if f.waited {
					at[1+strings.Count(code[:from+e.pos], "\n")] = e.name
				}
			}
			switch e.kind {
			case 'w':
				// "await draw(…)": the draw is made, then awaited.
				for i := range es {
					if es[i].kind == 'd' && strings.TrimSpace(seg[e.pos+len("await"):es[i].pos]) == "" {
						draw(es[i])
						es = append(es[:i], es[i+1:]...)
						break
					}
				}
				f.waited = true
			case 'a':
				f.waited = false
			case 'd':
				draw(e)
			}
		}
	}
	from := 0
	for i := 0; i < len(code); i++ {
		switch code[i] {
		case '{':
			read(from, i)
			stack = append(stack, &fn{block: !jsFunction.MatchString(code[max(0, i-200):i])})
			from = i + 1
		case '}':
			read(from, i)
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
			from = i + 1
		}
	}
	read(from, len(code))
	return at
}

// A page draws what it awaited only while it is the page shown: another
// may have been opened meanwhile, with edits not saved, and the late page
// would draw over it and take its Save (ACT-357). Ask shown() (render's
// argument, or shell.opened() taken before the first await).
func TestNoLateDraw(t *testing.T) {
	for src, want := range map[string]int{
		"async () => {\n  const m = await model();\n  fill(main, m);\n}":                                                      1,
		"async () => {\n  const m = await model();\n  if (!shown()) return;\n  fill(main, m);\n}":                             0,
		"async () => {\n  await a();\n  if (!shown()) return;\n  await b();\n  shell.frame({});\n}":                           1,
		"async () => {\n  await a();\n  return openDocument({ kind });\n}":                                                    1,
		"async () => {\n  await a();\n  if (x) { page = await openDocument({ kind }); }\n}":                                   1,
		"async () => {\n  return openDocument({ kind });\n}":                                                                  0,
		"() => {\n  const save = async () => { await a(); };\n  fill(main, \"await {\", /* await */ save);\n}":                0,
		"() => {\n  const save = (x) => queue(async () => take(await a(x)));\n  shell.setSave(save);\n}":                      0,
		"async () => {\n  const draw = async () => {\n    const r = await a();\n    fill(main, r);\n  };\n  await draw();\n}": 1,
	} {
		if got := lateDraws(src); len(got) != want {
			t.Errorf("found %v, want %d late draws in:\n%s", got, want, src)
		}
	}
	err := fs.WalkDir(webFS, "web", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".js") || p == "web/shell.js" {
			return err
		}
		raw, _ := fs.ReadFile(webFS, p)
		for n, what := range lateDraws(string(raw)) {
			t.Errorf("%s:%d: %s after an await: ask shown() first", p, n, what)
		}
		// A page that has set its field router takes it away on every way out.
		if _, after, ok := strings.Cut(string(raw), "const unroute = setFieldRouter("); ok {
			opening, _, _ := strings.Cut(after, "unroute(); leave();")
			if strings.Contains(opening, "\n  if (!shown()) return;") {
				t.Errorf("%s: a page left while it opens keeps its field router: call unroute()", p)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
