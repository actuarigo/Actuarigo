package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"maps"
	"math"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// ACT-460: a save changes the text of what the user changed and of nothing
// else, on the first save of a file as on later ones. Every save here is a
// first save: the server has not written the file before, or it has been
// written outside since, so nothing is remembered of it (savehistory.go).

// notedFile is a shipped file with notes and long-form numbers put in.
type notedFile struct {
	path     string
	kind     docKind
	allLines bool
	text     []byte
}

func (f notedFile) open(s *Server) (docReq, error) {
	if f.allLines {
		d, err := s.loadAllLinesDoc(f.path)
		if err != nil {
			return docReq{}, err
		}
		// (Through JSON, as the page has it.)
		d.Values = jsonRoundMap(d.Values)
		q := reqFrom(*d, "")
		q.AllLines, q.Overrides, q.Operators = true, d.Overrides, d.Operators
		return q, nil
	}
	d, ok := tb4GetDoc(s, f.kind, f.path)
	if !ok {
		return docReq{}, fmt.Errorf("does not open: %s", d.Path)
	}
	return reqFrom(d, ""), nil
}

var (
	yamlToken  = regexp.MustCompile(`[^\s,\[\]{}]+`)
	yamlNumber = regexp.MustCompile(`^[+-]?\d+(\.\d+)?$`)
)

// longNumbers writes the numbers of a line longer.
func longNumbers(code string, whole bool) string {
	var out strings.Builder
	at := 0
	for _, m := range yamlToken.FindAllStringIndex(code, -1) {
		out.WriteString(code[at:m[1]])
		at = m[1]
		// A whole value, not a word of one.
		before, after := strings.TrimSpace(code[:m[0]]), strings.TrimSpace(code[m[1]:])
		if !yamlNumber.MatchString(code[m[0]:m[1]]) || before != "" && !strings.ContainsAny(before[len(before)-1:], ":-[,") || after != "" && !strings.ContainsAny(after[:1], ",]}") {
			continue
		}
		if strings.Contains(code[m[0]:m[1]], ".") {
			out.WriteString("00")
		} else if whole {
			out.WriteString(".00")
		}
	}
	return out.String() + code[at:]
}

// noted is text with a note at the end of every line, a comment line above
// every key and list item, and every number written longer: floats with two
// more zeros, whole numbers with two decimals where whole is set.
func noted(text []byte, notes, whole bool) []byte {
	lines := strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
	var out []string
	depth, block := 0, -1
	for i, l := range lines {
		body := strings.TrimSpace(l)
		indent := len(l) - len(strings.TrimLeft(l, " "))
		if block >= 0 && (body == "" || indent > block) {
			out = append(out, l)
			continue
		}
		block = -1
		if body == "" || body[0] == '#' || strings.HasPrefix(body, "---") || strings.HasPrefix(l, yamlx.FormatVersionKey) {
			out = append(out, l)
			continue
		}
		code, note := l, ""
		if at := strings.Index(l, " #"); at >= 0 {
			code, note = l[:at], l[at:]
		}
		code = longNumbers(code, whole)
		inside := depth > 0
		depth += strings.Count(code, "{") + strings.Count(code, "[") - strings.Count(code, "}") - strings.Count(code, "]")
		if end := strings.TrimRight(code, "+- "); strings.HasSuffix(end, "|") || strings.HasSuffix(end, ">") {
			block = indent
			out = append(out, code+note)
			continue
		}
		if notes && !inside {
			out = append(out, fmt.Sprintf("%s# above %d", strings.Repeat(" ", indent), i))
			if note == "" && depth == 0 {
				note = fmt.Sprintf("   # note %d", i)
			}
		}
		out = append(out, code+note)
	}
	return []byte(strings.Join(out, "\n"))
}

// notedFiles copies testdata/, examples/ and tables/ and annotates every
// YAML file the GUI opens as a document, each as fully as its loader takes.
func notedFiles(t *testing.T) (dir string, files []notedFile, plain int) {
	t.Helper()
	dir = t.TempDir()
	for _, d := range []string{"testdata", "examples", "tables"} {
		if out, err := exec.Command("cp", "-R", filepath.Join("../..", d), dir).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	every := map[string]bool{}
	var paths []string
	for _, top := range []string{"testdata", "examples"} {
		filepath.WalkDir(filepath.Join(dir, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (strings.HasSuffix(p, filepath.Join("golden", "expected")) || runWritten(p)) {
				return filepath.SkipDir
			}
			if filepath.Ext(p) != ".yaml" {
				return nil
			}
			paths = append(paths, p)
			if k, _ := upgrade.KindOfFile(p); k == upgrade.KindSensitivities {
				sens, _ := runner.LoadSensitivities(p)
				for _, x := range sens {
					if x.AllLines != "" {
						every[filepath.Clean(x.AllLines)] = true
					}
				}
			}
			return nil
		})
	}
	s := &Server{}
	for _, p := range paths {
		kf, _ := upgrade.KindOfFile(p)
		f := notedFile{path: p, kind: tb4DocKind(kf), allLines: every[p]}
		if f.kind == "" {
			continue
		}
		text, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if v, _ := yamlx.Version(text); v < yamlx.FormatVersion && slices.Contains(versionedKinds, f.kind) {
			// Its first save writes the current format.
			if text, _, err = upgrade.Text(text, string(f.kind)); err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, p, string(text))
		}
		was, err := f.open(s)
		if err != nil {
			t.Fatalf("%s: %v", rel(dir, p), err)
		}
		full := false
		for _, how := range [][2]bool{{true, true}, {true, false}, {false, false}} {
			f.text = noted(text, how[0], how[1])
			writeTestFile(t, p, string(f.text))
			if now, err := f.open(s); err == nil && sameValue(was.Values, now.Values) && sameDocument(text, f.text) {
				full = how[0]
				break
			}
			f.text = text
		}
		if !full {
			plain++
			t.Logf("%s: no notes put in", rel(dir, p))
		}
		if len(files)%3 == 2 && !bytes.HasPrefix(f.text, []byte("\ufeff")) {
			// Every third as Windows writes it: a byte-order mark, CRLF.
			f.text = append([]byte("\ufeff"), bytes.ReplaceAll(f.text, []byte("\n"), []byte("\r\n"))...)
		}
		writeTestFile(t, p, string(text))
		files = append(files, f)
	}
	return dir, files, plain
}

func sameLines(a, b []byte) string {
	var out strings.Builder
	x, y := strings.Split(string(a), "\n"), strings.Split(string(b), "\n")
	for i := range max(len(x), len(y)) {
		var p, q string
		if i < len(x) {
			p = x[i]
		}
		if i < len(y) {
			q = y[i]
		}
		if p != q {
			fmt.Fprintf(&out, "line %d\n- %s\n+ %s\n", i+1, p, q)
			if out.Len() > 700 {
				break
			}
		}
	}
	return out.String()
}

// onlyNumber reports whether b is a with the text of one number changed,
// the rest of its line, its note included, as it was.
func onlyNumber(a, b []byte) bool {
	// (A note keeps its column: the spaces before it are not the change.)
	gap := regexp.MustCompile(` +#`)
	x, y := strings.Split(gap.ReplaceAllString(string(a), " #"), "\n"), strings.Split(gap.ReplaceAllString(string(b), " #"), "\n")
	if len(x) != len(y) {
		return false
	}
	at := -1
	for i := range x {
		if x[i] != y[i] {
			if at >= 0 {
				return false
			}
			at = i
		}
	}
	if at < 0 {
		return false
	}
	p, q := x[at], y[at]
	i := 0
	for i < len(p) && i < len(q) && p[i] == q[i] {
		i++
	}
	j := 0
	for j < len(p)-i && j < len(q)-i && p[len(p)-1-j] == q[len(q)-1-j] {
		j++
	}
	number := regexp.MustCompile(`^["'\d.eE+-]*$`)
	return number.MatchString(p[i:len(p)-j]) && number.MatchString(q[i:len(q)-j])
}

// onlyAdded reports whether b is a with one piece of text put in, and no
// note in it: a value the file's base gave, now the file's own too.
func onlyAdded(a, b []byte) bool {
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	rest := len(a) - i
	return len(b) > len(a) && bytes.Equal(a[i:], b[len(b)-rest:]) && !bytes.Contains(b[i:len(b)-rest], []byte("#"))
}

type notedNumber struct {
	field, path string
	was         float64
	set         func(any)
}

func notedNumbers(field, path string, v any, set func(any), out *[]notedNumber) {
	switch x := v.(type) {
	case float64:
		*out = append(*out, notedNumber{field, path, x, set})
	case []any:
		for i := range x {
			notedNumbers(field, path+"#", x[i], func(n any) { x[i] = n }, out)
		}
	case map[string]any:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			key := field
			if path == "" {
				key = k
			}
			notedNumbers(key, path+"."+k, x[k], func(n any) { x[k] = n }, out)
		}
	}
}

// Every document file the repository holds, with notes and long-form
// numbers in every list and map: opened and saved untouched it keeps every
// byte, and one number changed changes that number's text alone.
func TestSaveKeepsEveryNote(t *testing.T) {
	dir, files, plain := notedFiles(t)
	if len(files) < 750 || plain > 12 {
		t.Errorf("%d files, %d of them with no notes", len(files), plain)
	}
	var mu sync.Mutex
	kinds := map[string]int{}
	untouched, windows, edits, inLists, operators := 0, 0, 0, 0, 0
	var refused, unused, asRule []string // each edit not compared, and why
	most := 1                            // of each kind of number in each group; REPLAY_ALL=1 every one
	if os.Getenv("REPLAY_ALL") == "1" {
		most = math.MaxInt
	}
	// A copy each: a file and those based on it are never edited at once.
	owns := []string{dir}
	for range 3 {
		own := t.TempDir()
		if out, err := exec.Command("cp", "-R", dir+"/.", own).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
		owns = append(owns, own)
	}
	t.Run("files", func(t *testing.T) {
		for g, own := range owns {
			t.Run(fmt.Sprint(g), func(t *testing.T) {
				t.Parallel()
				s := &Server{}
				count := map[string]int{} // the group's own: the edits tried are the same on every run
				for i := g; i < len(files); i += 4 {
					f := files[i]
					name := rel(dir, f.path)
					f.path = filepath.Join(own, name)
					shipped, _ := os.ReadFile(f.path)
					writeTestFile(t, f.path, string(f.text))
					bad := 0
					fail := func(format string, args ...any) {
						if bad++; bad <= 2 {
							t.Errorf(name+": "+format, args...)
						}
					}
					q, err := f.open(s)
					if err != nil {
						t.Fatal(err)
					}
					known := tb4Known[filepath.ToSlash(name)] != "" && !f.allLines
					if out := apiSaveDoc(t, s, q); out["saved"] != true {
						if !known {
							fail("untouched, not saved: %v", out["errors"])
						}
						writeTestFile(t, f.path, string(shipped))
						continue
					}
					if now, _ := os.ReadFile(f.path); !bytes.Equal(now, f.text) {
						fail("untouched save: %s", sameLines(f.text, now))
					}
					kind := string(f.kind)
					if f.allLines {
						kind = "every product"
					}
					mu.Lock()
					untouched++
					if bytes.Contains(f.text, []byte("\r\n")) {
						windows++
					}
					kinds[kind]++
					mu.Unlock()

					var all []notedNumber
					notedNumbers("", "", q.Values, nil, &all)
					doc := parsedDoc(f.text)
					for n, x := range all {
						if _, set := lookup(doc, x.field); !set {
							continue // not in the file: the page's default, or the base's
						}
						if _, op := q.Operators[x.field]; op {
							continue // the operator is what the page sends: below
						}
						if count[kind+x.path]++; count[kind+x.path] > most {
							continue
						}
						writeTestFile(t, f.path, string(f.text))
						q, err := f.open(s)
						if err != nil {
							t.Fatal(err)
						}
						var now []notedNumber
						notedNumbers("", "", q.Values, nil, &now)
						v := x.was / 2
						switch {
						case x.was == 0:
							v = 0.01
						case x.was == math.Trunc(x.was):
							v = x.was + 1
						}
						now[n].set(v)
						skip := func(list *[]string, why any) {
							mu.Lock()
							*list = append(*list, fmt.Sprintf("%s %s %v to %v: %v", name, x.path, x.was, v, why))
							mu.Unlock()
						}
						if out := apiSaveDoc(t, s, q); out["saved"] != true {
							skip(&refused, out["errors"])
							// A value the input does not take: said why, and
							// the file as it was.
							if errs, _ := out["errors"].([]any); len(errs) == 0 || strings.TrimSpace(fmt.Sprint(errs[0])) == "" {
								fail("%s %v to %v: refused without a word", x.path, x.was, v)
							}
							if now, _ := os.ReadFile(f.path); !bytes.Equal(now, f.text) {
								fail("%s %v to %v: refused, and the file changed: %s", x.path, x.was, v, sameLines(f.text, now))
							}
							continue
						}
						got, _ := os.ReadFile(f.path)
						if bytes.Equal(got, f.text) {
							skip(&unused, "saved, the file unchanged")
							continue
						}
						if f.allLines && x.field == "mortality.improvement" {
							// The file merges this map into each product's scale;
							// changed on the page it replaces the product's whole,
							// which only a rule says: another value, written anew.
							skip(&asRule, "a rule")
							continue
						}
						if !onlyNumber(f.text, got) && !(q.Extends != "" && onlyAdded(f.text, got)) {
							fail("%s %v to %v: %s", x.path, x.was, v, sameLines(f.text, got))
						}
						mu.Lock()
						edits++
						if strings.Contains(x.path, "#") {
							inLists++
						}
						mu.Unlock()
					}
					for _, field := range slices.Sorted(maps.Keys(q.Operators)) {
						writeTestFile(t, f.path, string(f.text))
						q, err := f.open(s)
						if err != nil {
							t.Fatal(err)
						}
						op := q.Operators[field]
						op.Operand /= 2
						q.Operators = maps.Clone(q.Operators)
						q.Operators[field] = op
						out := apiSaveDoc(t, s, q)
						got, _ := os.ReadFile(f.path)
						if out["saved"] != true || !onlyNumber(f.text, got) {
							fail("%s, an operator to %v: %v %s", field, op.Operand, out["errors"], sameLines(f.text, got))
						}
						mu.Lock()
						operators++
						mu.Unlock()
					}
					if bad > 2 {
						t.Errorf("%s: %d failures", name, bad)
					}
					writeTestFile(t, f.path, string(shipped))
				}
			})
		}
	})
	t.Logf("%d files untouched, %d of them Windows ones %v; %d numbers changed, %d of them in lists, and %d operators; %d refused, %d as a rule", untouched, windows, kinds, edits, inLists, operators, len(refused), len(asRule))
	for _, x := range append(slices.Clone(refused), unused...) {
		t.Log(x)
	}
	if operators < 3 {
		t.Errorf("only %d operators changed", operators)
	}
	if untouched < 750 || windows < 230 || edits < 1100 || inLists < 1030 {
		t.Errorf("only %d files untouched (%d Windows ones), %d numbers changed, %d in lists", untouched, windows, edits, inLists)
	}
	// (No limit on the refused: each is a value the test makes up that its
	// input does not take, checked above, and edits has a floor.)
	if len(asRule) > 6 {
		t.Errorf("%d edits written as a rule", len(asRule))
	}
	// A save that says saved and changes nothing drops what the user typed.
	if len(unused) > 0 {
		t.Errorf("%d edits saved and not in the file:\n%s", len(unused), strings.Join(unused, "\n"))
	}
}

// A product with every spelling of a number and every place of a note.
const act460Text = `# Made up for testing.
format_version: 2   # the shape

discount_rate: 0.0500   # board, June
mortality:
  table: tables/qx.csv
  # by plan, then sex
  scalar:   # the study
    # the first plan
    - {plan: A, value: 150.00}   # of A
    # the second
    - {plan: B, sex: male, value: 1e-3}   # of B, men
    - plan: B   # its plan
      # women
      sex: female
      value: 0.050   # of B, women
    # the rest
    - {plan: C, value: +5}   # of C
    - {plan: D, value: 1_000}   # of D
    - {value: 1.00}   # everyone else
    # the end of the study
expenses:
  items:
    # paid once
    - name: acquisition   # its name
      counts_as: acquisition
      charged_on: per_policy   # when sold
      rate: 200.00   # per policy
    # every year
    - name: maintenance
      counts_as: maintenance
      charged_on: per_policy
      rate:   # by plan
        - {plan: A, value: 5.250}   # A, a year
        # the others
        - {value: 6.500}   # the rest, a year
`

func act460File(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "tables", "qx.csv"), "age,qx\n0,0.001\n120,1\n")
	p := filepath.Join(dir, "wl.yaml")
	writeTestFile(t, p, act460Text)
	return p
}

// act460Save opens the file, edits it and saves it, on s.
func act460Save(t *testing.T, s *Server, p string, edit func(v map[string]any)) {
	t.Helper()
	d := apiGetDoc(t, s, docLiability, p, "whole_life")
	edit(d.Values)
	if out := apiSaveDoc(t, s, reqFrom(d, "whole_life")); out["saved"] != true {
		t.Fatalf("not saved: %v", out)
	}
}

func act460Row(v map[string]any, key string, i int) map[string]any {
	return v[key].([]any)[i].(map[string]any)
}

// Each rule and expense changed alone, on a first save: the other values
// keep their spelling, every note its own row, and the changed one its
// note. The same edit on a later save writes the same text.
func TestFirstSaveKeepsListText(t *testing.T) {
	rule := func(i int, v float64) func(map[string]any) {
		return func(m map[string]any) { act460Row(m, "mortality.scalar", i)["value"] = v }
	}
	for _, c := range []struct {
		name, was, is string
		edit          func(map[string]any)
	}{
		{"nothing", "", "", func(map[string]any) {}},
		{"a value beside the lists", "0.0500 ", "0.06   ", func(m map[string]any) { m["discount_rate"] = 0.06 }},
		{"the first rule", "150.00", "140", rule(0, 140)},
		{"a rule after a comment", "1e-3", "0.002", rule(1, 0.002)},
		{"a rule written as lines", "0.050 ", "0.06 ", rule(2, 0.06)},
		{"a rule with a plus sign", "+5", "6", rule(3, 6)},
		{"a rule with an underscore", "1_000", "900", rule(4, 900)},
		{"the last rule", "1.00}", "1.1}", rule(5, 1.1)},
		{"the first expense", "200.00", "210", func(m map[string]any) { act460Row(m, "expenses.items", 0)["rate"] = 210.0 }},
		{"a rule of an expense", "5.250", "6", func(m map[string]any) {
			act460Row(m, "expenses.items", 1)["rate"].([]any)[0].(map[string]any)["value"] = 6.0
		}},
		{"an expense's last rule", "6.500", "7", func(m map[string]any) {
			act460Row(m, "expenses.items", 1)["rate"].([]any)[1].(map[string]any)["value"] = 7.0
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := act460File(t)
			want := strings.Replace(act460Text, c.was, c.is, 1)
			act460Save(t, &Server{}, p, c.edit)
			if got := read(t, p); got != want {
				t.Errorf("first save: %s", sameLines([]byte(want), []byte(got)))
			}
			// The same edit once this session has saved the file.
			p = act460File(t)
			s := &Server{}
			act460Save(t, s, p, func(m map[string]any) { m["discount_rate"] = 0.07 })
			act460Save(t, s, p, func(m map[string]any) { m["discount_rate"] = 0.05 })
			if got := read(t, p); got != act460Text {
				t.Fatalf("put back: %s", sameLines([]byte(act460Text), []byte(got)))
			}
			act460Save(t, s, p, c.edit)
			if got := read(t, p); got != want {
				t.Errorf("later save: %s", sameLines([]byte(want), []byte(got)))
			}
		})
	}
}

// A value changed, the app restarted and the value put back: the file is
// as it was but for that value's own spelling, which the new session
// never saw.
func TestRestartKeepsNotes(t *testing.T) {
	p := act460File(t)
	act460Save(t, &Server{}, p, func(m map[string]any) {
		act460Row(m, "mortality.scalar", 0)["value"] = 140.0
		act460Row(m, "expenses.items", 0)["rate"] = 210.0
	})
	act460Save(t, &Server{}, p, func(m map[string]any) {
		act460Row(m, "mortality.scalar", 0)["value"] = 150.0
		act460Row(m, "expenses.items", 0)["rate"] = 200.0
	})
	want := strings.NewReplacer("150.00", "150", "200.00", "200").Replace(act460Text)
	if got := read(t, p); got != want {
		t.Error(sameLines([]byte(want), []byte(got)))
	}
}

// The writers beside /api/doc: a valuation's file and a file format, each
// file the repository holds with notes and long-form numbers put in, saved
// whole with nothing changed keep every byte, and a number or a name
// changed is the one change.
func TestOtherWritersKeepEveryNote(t *testing.T) {
	setups, numbers, formats := 0, 0, 0
	for _, top := range []string{"../../testdata", "../../examples"} {
		filepath.WalkDir(top, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && (strings.HasSuffix(p, filepath.Join("golden", "expected")) || runWritten(p)) {
				return filepath.SkipDir
			}
			if filepath.Ext(p) != ".yaml" {
				return nil
			}
			raw, _ := os.ReadFile(p)
			text := noted(raw, true, true)
			if !sameDocument(raw, text) {
				if text = noted(raw, true, false); !sameDocument(raw, text) {
					return nil
				}
			}
			switch kf, _ := upgrade.KindOfFile(p); kf {
			case upgrade.KindValuation:
				own := func() map[string]any {
					v := jsonRoundMap(parsedDoc(text))
					delete(v, yamlx.FormatVersionKey)
					return v
				}
				got, err := patchLeaves(text, own())
				if err != nil {
					t.Errorf("%s: %v", p, err)
					return nil
				}
				setups++
				if !bytes.Equal(got, text) {
					t.Errorf("%s untouched: %s", p, sameLines(text, got))
					return nil
				}
				v := own()
				var all []notedNumber
				notedNumbers("", "", v, nil, &all)
				for i := range all {
					v := own()
					var now []notedNumber
					notedNumbers("", "", v, nil, &now)
					now[i].set(now[i].was + 1)
					got, err := patchLeaves(text, v)
					if err != nil {
						t.Errorf("%s %s: %v", p, now[i].path, err)
					} else if !onlyNumber(text, got) {
						t.Errorf("%s %s: %s", p, now[i].path, sameLines(text, got))
					}
					numbers++
				}
			case upgrade.KindLayout:
				st, err := fromYAML(text, p)
				if err != nil {
					return nil
				}
				got, err := patchLayout(text, p, st)
				if err != nil || !bytes.Equal(got, text) {
					t.Errorf("%s untouched: %v %s", p, err, sameLines(text, got))
				}
				formats++
				for n, spec := range st.Fields {
					// One field left out: its line (and what it says) alone goes.
					was := st.Fields[n]
					delete(st.Fields, n)
					got, err := patchLayout(text, p, st)
					st.Fields[n] = was
					if err != nil || spec == nil {
						continue
					}
					x, y := strings.Split(string(text), "\n"), strings.Split(string(got), "\n")
					at := 0
					for _, l := range x {
						if at < len(y) && y[at] == l {
							at++
						}
					}
					if at != len(y) {
						t.Errorf("%s without %s: %s", p, n, sameLines(text, got))
					}
					break
				}
			}
			return nil
		})
	}
	t.Logf("%d valuations' files, %d numbers changed in them, %d file formats", setups, numbers, formats)
	if setups < 20 || numbers < 40 || formats < 40 {
		t.Errorf("only %d valuations' files, %d numbers, %d file formats", setups, numbers, formats)
	}
}

// The run file and the list of sensitivities, which the app writes from
// nothing, and a template and an every-product file: a change writes what
// it changes.
func TestWholeWritersKeepText(t *testing.T) {
	dir := t.TempDir()
	run := filepath.Join(dir, "run.yaml")
	const runText = "# Our year-end run.\nprojection: projection.yaml   # the plan\nnonforfeiture: none\nfinancials: none\nout: ../output   # shared\nlines: [a,  b]   # two\nworkers: 0   # all\n"
	writeTestFile(t, run, runText)
	s := &Server{prefs: prefs{RunFile: run}}
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		t.Fatal(err)
	}
	rf.Lines = []string{"a", "c"}
	if err := s.writeRunFile(run, rf); err != nil {
		t.Fatal(err)
	}
	if got, want := read(t, run), strings.Replace(runText, "[a,  b]", "[a, c]", 1); got != want {
		t.Errorf("the run file: %s", sameLines([]byte(want), []byte(got)))
	}

	sens := filepath.Join(dir, "sensitivities.yaml")
	const sensText = "# Board set.\nformat_version: 2\n\nsensitivities:\n  # first\n  - name: up   # lapses\n    all_lines: 'sens/up.yaml'   # every product\n  # second\n  - name: down\n    all_lines: sens/down.yaml\n"
	writeTestFile(t, sens, sensText)
	list := []sensitivityForm{{Name: "up", AllLines: filepath.Join(dir, "sens/up.yaml")}, {Name: "down", AllLines: filepath.Join(dir, "sens/down.yaml")}}
	if err := s.saveSensitivityList(sens, list, false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, sens); got != sensText {
		t.Errorf("the list untouched: %s", sameLines([]byte(sensText), []byte(got)))
	}
	if err := s.saveSensitivityList(sens, append(list, sensitivityForm{Name: "new", AllLines: filepath.Join(dir, "sens/new.yaml")}), false); err != nil {
		t.Fatal(err)
	}
	if got := read(t, sens); !strings.HasPrefix(got, sensText) || !strings.Contains(got, "sens/new.yaml") {
		t.Errorf("one added: %s", sameLines([]byte(sensText), []byte(got)))
	}

	// An every-product file: the scale left alone still merges into each
	// product's (it was written as a rule, which replaces it whole).
	all := filepath.Join(dir, "all.yaml")
	const allText = "# Ours.\nformat_version: 2\n\nmortality:\n  scalar: 1.20   # the study\n  improvement:   # merged\n    rate: 0.0100   # a year\n    type: generational\n    base_year: 2015\n"
	writeTestFile(t, all, allText)
	d, err := s.loadAllLinesDoc(all)
	if err != nil {
		t.Fatal(err)
	}
	d.Values = jsonRoundMap(d.Values)
	q := reqFrom(*d, "")
	q.AllLines, q.Overrides, q.Operators = true, d.Overrides, d.Operators
	q.Values["mortality.scalar"] = []any{map[string]any{"when": map[string]any{}, "value": 1.3}}
	if out := apiSaveDoc(t, s, q); out["saved"] != true {
		t.Fatal(out)
	}
	if got, want := read(t, all), strings.Replace(allText, "1.20 ", "1.3  ", 1); got != want {
		t.Errorf("the every-product file: %s", sameLines([]byte(want), []byte(got)))
	}
}

// Two rules that say the same, each with its own note: removing one is
// saved, and the other's note stays: the first's where the page does not
// say which; so too where the other's value changes in the
// same save (ACT-460).
func TestIdenticalRulesKeepNotes(t *testing.T) {
	const (
		one, two = "    - {sex: male, value: 0.80}   # one\n", "    - {sex: male, value: 0.80}   # two\n"
		rest     = "    - {value: 0.200}   # the rest\n"
	)
	td := copyTree(t)
	text := string(readFile(t, filepath.Join(td, "liability_assumptions_term.yaml")))
	from := strings.Index(text, "    - {issue_age: [0, 39],  value: 0.12}\n")
	end := strings.Index(text, "    - {value: 0.20}\n")
	if from < 0 || end < from {
		t.Fatal("the term's mortality scalar is not as the test expects")
	}
	head, tail := text[:from], text[end+len("    - {value: 0.20}\n"):]
	path := filepath.Join(td, "act460_twins.yaml")
	for _, c := range []struct {
		name    string
		first   float64 // the value of the rule left
		removed []int
		want    string
	}{
		{"the first", 0.8, []int{0}, two},
		{"the second", 0.8, []int{1}, one},
		{"not said which", 0.8, nil, one},
		{"the first, the other changed", 0.7, []int{0}, strings.Replace(two, "0.80", "0.7", 1)},
		{"the second, the other changed", 0.7, []int{1}, strings.Replace(one, "0.80", "0.7", 1)},
		{"not said which, the other changed", 0.7, nil, strings.Replace(one, "0.80", "0.7", 1)},
	} {
		t.Run(c.name, func(t *testing.T) {
			writeTestFile(t, path, head+one+two+rest+tail)
			s := fixtureRun(t, path)
			req := reqFrom(apiGetDoc(t, s, docLiability, path, "term"), "term")
			rules := req.Values["mortality.scalar"].([]any)
			rules[1].(map[string]any)["value"] = c.first
			req.Values["mortality.scalar"] = rules[1:]
			if c.removed != nil {
				req.RemovedRows = yamlx.Removed{"mortality.scalar": c.removed}
			}
			if out := apiSaveDoc(t, s, req); out["saved"] != true {
				t.Fatalf("not saved: %v", out["errors"])
			}
			if got, want := string(readFile(t, path)), head+c.want+rest+tail; got != want {
				t.Errorf("%s", sameLines([]byte(want), []byte(got)))
			}
		})
	}
}

// A block listed twice in the blocks file, removed once on Structure: the
// save is made, and the first's note stays (ACT-460).
func TestStructureCopyRemoved(t *testing.T) {
	s, dir := entitiesModel(t)
	path := filepath.Join(dir, "blocks.yaml")
	text := string(readFile(t, path))
	const row = "  - {name: b1, entity: B, fungibility: pooled, lines: [fda]}"
	if !strings.Contains(text, row+"\n") {
		t.Fatal("the blocks file is not as the test expects")
	}
	writeTestFile(t, path, strings.Replace(text, row+"\n", row+"   # one\n"+row+"   # two\n", 1))
	docs := readStructure(t, s).Documents
	rows := docs["blocks"]["blocks"].([]any)
	docs["blocks"]["blocks"] = rows[:len(rows)-1]
	body, _ := json.Marshal(map[string]any{"documents": docs})
	if _, err := s.postStructure(httptest.NewRequest("POST", "/api/structure", bytes.NewReader(body))); err != nil {
		t.Fatal(err)
	}
	if got, want := string(readFile(t, path)), strings.Replace(text, row+"\n", row+"   # one\n", 1); got != want {
		t.Errorf("%s", sameLines([]byte(want), []byte(got)))
	}
}
