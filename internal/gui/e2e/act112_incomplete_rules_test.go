//go:build e2e

package e2e

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// ACT-112: a rule of More than one field… left with no value where the
// file needs one (a scheduled premium's blank fallback, a rider's
// mortality rules left on Base) must not replace a product's or a
// sensitivity's file that runs. The save is refused before the file is
// written, the rows named, the rules kept on the page; finished, the save
// goes through and each rule's branch projects as a plain value does.

// act112Capture keeps each POST /api/doc's request path and answer on
// window.__act112.
const act112Capture = `(() => {
	window.__act112 = [];
	if (window.__act112Wrapped) return true;
	window.__act112Wrapped = true;
	const f = window.fetch;
	window.fetch = function (...args) {
		const doc = args[0] === "/api/doc" && args[1] && args[1].method === "POST";
		return f.apply(this, args).then(async (r) => {
			if (doc) {
				const req = JSON.parse(args[1].body);
				const res = await r.clone().json().catch(() => ({}));
				window.__act112.push({ path: req.path, res });
			}
			return r;
		});
	};
	return true;
})()`

type act112Save struct {
	Path string `json:"path"`
	Res  struct {
		OK      bool     `json:"ok"`
		Saved   bool     `json:"saved"`
		Refused bool     `json:"refused"`
		Errors  []string `json:"errors"`
	} `json:"res"`
}

func (e *env) act112Saves() []act112Save {
	e.t.Helper()
	var out []act112Save
	e.js(`window.__act112 || []`, &out)
	return out
}

// act112Rows reads the rules editor's rows inside SEL: each row's value
// box as typed, "" when it shows none.
const act112Rows = `(async () => {
	const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
	const box = document.querySelector(SEL);
	if (!box) return null;
	const v = box.querySelector(".varies") || box.closest(".varies") || [...document.querySelectorAll("#main .varies")].find((x) => x.querySelector("table.rules"));
	if (!v) return null;
	const more = [...v.querySelectorAll("button")].find((b) => b.textContent === "more…");
	if (more) { more.click(); await sleep(80); }
	const t = v.querySelector("table.rules");
	if (!t) return null;
	const rows = [...t.querySelectorAll(":scope > tr, :scope > tbody > tr")].slice(1);
	const head = v.parentElement && v.parentElement.querySelector(":scope > .lbl .vary");
	const chips = (head && head.querySelector(".varyby") ? head : v).querySelectorAll(".varyby .chip[data-dim]").length;
	return rows.map((r) => { const c = r.children[chips]; const i = c && [...c.querySelectorAll("input")].find((x) => x.value); return i ? i.value : ""; });
})()`

func (e *env) act112RowValues(sel string) []string {
	e.t.Helper()
	var out []string
	e.js(strings.Replace(act112Rows, "SEL", jsString(sel), 1), &out)
	return out
}

// act112Snapshot hashes every file under dir, by path.
func act112Snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		h := sha256.Sum256(b)
		out[p] = hex.EncodeToString(h[:])
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// act112Diff says which files differ between two snapshots ("" none).
func act112Diff(a, b map[string]string) string {
	var out []string
	for p, h := range a {
		if b[p] != h {
			out = append(out, "changed or removed: "+p)
		}
	}
	for p := range b {
		if _, ok := a[p]; !ok {
			out = append(out, "added: "+p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// act112Run runs one line of the e2e run file on projection proj into out,
// with the sensitivities file sens ("" none).
func (e *env) act112Run(proj, line, sens, out string) error {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		return err
	}
	o := rf.Options(run)
	o.Projection, o.Lines, o.Out, o.Sensitivities = proj, line, out, sens
	return runner.Run(context.Background(), o)
}

// act112Outputs are a run's CSV files, by their path in the run's folder;
// not run_inputs.csv, which records the run's own files and folder.
func act112Outputs(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	out := map[string][]byte{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".csv") || d.Name() == "run_inputs.csv" {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, p)
		if d.Name() == "aggregate_summary.csv" {
			b = act112DropSources(t, b)
		}
		out[rel] = b
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(out) == 0 {
		t.Fatalf("%s: the run wrote no CSV", dir)
	}
	return out
}

// act112DropSources is aggregate_summary.csv without the columns naming
// the run's source files (their names and hashes): a control written by
// hand is another file, the numbers are what is compared.
func act112DropSources(t *testing.T, b []byte) []byte {
	t.Helper()
	recs, err := csv.NewReader(bytes.NewReader(b)).ReadAll()
	if err != nil || len(recs) == 0 {
		t.Fatalf("aggregate_summary.csv: %v", err)
	}
	var keep []int
	for i, h := range recs[0] {
		if !strings.HasSuffix(h, "_sha256") && h != "basis_sources" {
			keep = append(keep, i)
		}
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	for _, r := range recs {
		row := make([]string, 0, len(keep))
		for _, i := range keep {
			row = append(row, r[i])
		}
		w.Write(row)
	}
	w.Flush()
	return buf.Bytes()
}

// act112SameOutputs says how two runs' CSVs differ ("" when byte for byte
// the same).
func act112SameOutputs(t *testing.T, a, b string) string {
	t.Helper()
	x, y := act112Outputs(t, a), act112Outputs(t, b)
	var out []string
	for p, bx := range x {
		if by, ok := y[p]; !ok {
			out = append(out, "only in the first: "+p)
		} else if !bytes.Equal(bx, by) {
			out = append(out, "differs: "+p)
		}
	}
	for p := range y {
		if _, ok := x[p]; !ok {
			out = append(out, "only in the second: "+p)
		}
	}
	sort.Strings(out)
	return strings.Join(out, "\n")
}

// act112Branches are the three rules' branches of the tests' rules: female
// issue ages 40 to 59, male, everyone else.
var act112Branches = []struct {
	name string
	in   func(sex string, age float64) bool
	sex  string
	age  string
}{
	{"female 40-59", func(s string, a float64) bool { return s == "F" && a >= 40 && a <= 59 }, "F", "45"},
	{"male", func(s string, a float64) bool { return s == "M" }, "M", "45"},
	{"everyone else", func(s string, a float64) bool { return s != "M" && (s != "F" || a < 40 || a > 59) }, "F", "30"},
}

// act112Subset writes the records of the in-force file src in branch b
// (and attaching rider, when given) to dst; a branch no such record is in
// gets the first such record, its sex and issue age set to the branch's.
// It says whether a record was made so.
func act112Subset(t *testing.T, src, dst string, b int, rider string) bool {
	t.Helper()
	f, err := os.Open(src)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	r := csv.NewReader(f)
	r.FieldsPerRecord = -1
	recs, err := r.ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	head := recs[0]
	col := func(name string) int {
		for i, h := range head {
			if h == name {
				return i
			}
		}
		t.Fatalf("%s: no %s column", src, name)
		return -1
	}
	sx, ag := col("sex"), col("issue_age")
	attaches := func(rec []string) bool { return rider == "" || strings.Contains(rec[col("riders")], rider) }
	keep := [][]string{head}
	var first []string
	for _, rec := range recs[1:] {
		if !attaches(rec) {
			continue
		}
		if first == nil {
			first = rec
		}
		var age float64
		fmt.Sscan(rec[ag], &age)
		if act112Branches[b].in(rec[sx], age) {
			keep = append(keep, rec)
		}
	}
	made := false
	if len(keep) == 1 {
		if first == nil {
			t.Fatalf("%s: no record attaches %s", src, rider)
		}
		rec := append([]string(nil), first...)
		rec[sx], rec[ag] = act112Branches[b].sex, act112Branches[b].age
		keep = append(keep, rec)
		made = true
	}
	var buf bytes.Buffer
	w := csv.NewWriter(&buf)
	w.WriteAll(keep)
	if err := os.WriteFile(dst, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return made
}

// act112LineProjection is the projection text proj with line's in-force
// file (and its layout and assumptions file, when given) replaced.
func act112LineProjection(t *testing.T, proj, line, inforce, layout, assumptions string) string {
	t.Helper()
	at := strings.Index(proj, "{name: "+line+",")
	if at < 0 {
		t.Fatalf("no line %s", line)
	}
	end := at + strings.Index(proj[at:], "\n")
	entry := proj[at:end]
	entry = regexp.MustCompile(`inforce: [^,}]+`).ReplaceAllString(entry, "inforce: "+inforce)
	if layout != "" {
		entry = regexp.MustCompile(`inforce_layout: [^,}]+`).ReplaceAllString(entry, "inforce_layout: "+layout)
	}
	if assumptions != "" {
		entry = regexp.MustCompile(`assumptions: [^,}]+`).ReplaceAllString(entry, "assumptions: "+assumptions)
	}
	return proj[:at] + entry + proj[end:]
}

func act112Write(t *testing.T, p, text string) {
	t.Helper()
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (e *env) act112PageText() string {
	e.t.Helper()
	var text string
	e.js(`(document.getElementById("banners").innerText + "\n" + document.getElementById("main").innerText)`, &text)
	return text
}

func (e *env) act112Unsaved() bool {
	e.t.Helper()
	var unsaved bool
	e.js(`!document.getElementById("unsaved").classList.contains("hidden")`, &unsaved)
	return unsaved
}

const act112Premium = "[data-scheduled-premium]"

// Case A: Scheduled premium › Varies by… › More than one field…, female
// issue ages 40 to 59 at 1.23% of the face, male at 4.56%, the fallback
// blank, on each of the four products that take a scheduled premium.
func TestACT112ScheduledPremiumBlankFallback(t *testing.T) {
	for _, c := range []struct{ line, file, inforce string }{
		{"endowment", "liability_assumptions_endowment.yaml", "modelpoints_endowment.csv"},
		{"iswl", "liability_assumptions_iswl.yaml", "modelpoints_iswl.csv"},
		{"iul", "liability_assumptions_iul.yaml", "modelpoints_iul.csv"},
		{"preneed", "liability_assumptions.yaml", "modelpoints.csv"},
	} {
		t.Run(c.line, func(t *testing.T) {
			e := newEnv(t)
			proj := filepath.Join(e.td, "e2e_projection.yaml")
			p := filepath.Join(e.td, c.file)
			before := readBytes(t, p)
			outBefore := filepath.Join(t.TempDir(), "before")
			if err := e.act112Run(proj, c.line, "", outBefore); err != nil {
				t.Fatalf("the original does not run: %v", err)
			}
			snap := act112Snapshot(t, e.td)

			e.moreOpen("/product/"+c.line+"/premiums", act112Premium)
			e.js(act112Capture, nil)
			if o := e.more(act112Premium, "more"); o.Err != "" || o.Editors != 1 {
				t.Fatalf("More than one field…: %+v", o)
			}
			r := e.rules([]string{"sex", "issue_age"}, 2, []map[string]string{{"sex": "female", "issue_age": "40-59"}, {"sex": "male"}}, []string{"0.0123", "0.0456"})
			if r.Err != "" || r.Rules != 3 || !r.Unsaved {
				t.Fatalf("rules: %+v", r)
			}
			var saved bool
			e.js(saveClick, &saved)
			if saved {
				t.Fatal("a blank fallback was saved")
			}

			// Refused before the file was written: nothing in the model's
			// folder changed (no check file left either), and it runs as
			// it did.
			saves := e.act112Saves()
			if len(saves) != 1 || saves[0].Path != p || saves[0].Res.Saved || !saves[0].Res.Refused || saves[0].Res.OK {
				t.Fatalf("the save's answer: %+v", saves)
			}
			const want = "Scheduled premium: rule 3 of 3 (everyone else) has no value; give it one, or remove the rule"
			if len(saves[0].Res.Errors) != 1 || saves[0].Res.Errors[0] != want {
				t.Fatalf("refusal: %q", saves[0].Res.Errors)
			}
			if !bytes.Equal(before, readBytes(t, p)) {
				t.Fatalf("the file changed:\n%s", readBytes(t, p))
			}
			if d := act112Diff(snap, act112Snapshot(t, e.td)); d != "" {
				t.Fatalf("the model's files changed:\n%s", d)
			}
			outRefused := filepath.Join(t.TempDir(), "refused")
			if err := e.act112Run(proj, c.line, "", outRefused); err != nil {
				t.Fatalf("no longer runs after the refusal: %v", err)
			}
			if d := act112SameOutputs(t, outBefore, outRefused); d != "" {
				t.Fatalf("the run moved after the refusal:\n%s", d)
			}

			// The page says which rule, and keeps the rules to finish.
			if text := e.act112PageText(); !strings.Contains(text, "rule 3 of 3 (everyone else) has no value") {
				t.Fatalf("the page does not name the rule:\n%s", text)
			}
			if !e.act112Unsaved() {
				t.Fatal("the page dropped its changes")
			}
			if got := e.act112RowValues(act112Premium); len(got) != 3 || got[0] != "0.0123" || got[1] != "0.0456" || got[2] != "" {
				t.Fatalf("the rules kept: %q", got)
			}

			// Finished with a 2.34% fallback, the save goes through.
			if r := e.rules(nil, 0, []map[string]string{}, []string{"", "", "0.0234"}); r.Err != "" || r.Rules != 3 {
				t.Fatalf("fallback: %+v", r)
			}
			e.js(act112Capture, nil)
			if msg := e.saveDocument(p); msg != "" {
				t.Fatalf("the finished rules were not saved: %s", msg)
			}
			if s := e.act112Saves(); len(s) != 1 || !s[0].Res.Saved || !s[0].Res.OK {
				t.Fatalf("the save's answer: %+v", s)
			}
			text := string(readBytes(t, p))
			block := regexp.MustCompile(`(?m)^(\s*)pct_by_policy_year:\n\s+- \{sex: female, issue_age: \[40, 59\], value: \[0\.0123\]\}\n\s+- \{sex: male, value: \[0\.0456\]\}\n\s+- \{value: \[0\.0234\]\}\n`)
			if !block.MatchString(text) || !strings.Contains(text, "type: fixed_pct") {
				t.Fatalf("saved:\n%s", text)
			}
			if d := act112Diff(snap, act112Snapshot(t, e.td)); d != "changed or removed: "+p {
				t.Fatalf("files changed beside the product's:\n%s", d)
			}

			// Reopened cold, the three rules are there.
			e.moreOpen("/product/"+c.line+"/premiums", act112Premium)
			if got := e.act112RowValues(act112Premium); len(got) != 3 || got[0] != "0.0123" || got[1] != "0.0456" || got[2] != "0.0234" {
				t.Fatalf("reopened: %q", got)
			}

			// Each branch against an independent control: the branch's
			// records under a plain share written by hand, and (to show
			// the check can fail) under another branch's share.
			projText := string(readBytes(t, proj))
			shares := []string{"0.0123", "0.0456", "0.0234"}
			for b := range act112Branches {
				in := fmt.Sprintf("act112_%s_b%d.csv", c.line, b)
				if act112Subset(t, filepath.Join(e.td, c.inforce), filepath.Join(e.td, in), b, "") {
					t.Logf("%s: no record in branch %q: one made from the first record", c.line, act112Branches[b].name)
				}
				run := func(name, assumptions string) string {
					pp := filepath.Join(e.td, fmt.Sprintf("act112_%s_%s.yaml", c.line, name))
					act112Write(t, pp, act112LineProjection(t, projText, c.line, in, "", assumptions))
					out := filepath.Join(t.TempDir(), name)
					if err := e.act112Run(pp, c.line, "", out); err != nil {
						t.Fatalf("%s: %v", name, err)
					}
					return out
				}
				control := func(share string) string {
					f := fmt.Sprintf("act112_%s_flat%s.yaml", c.line, strings.TrimPrefix(share, "0."))
					act112Write(t, filepath.Join(e.td, f), block.ReplaceAllString(text, "${1}pct_by_policy_year: ["+share+"]\n"))
					return f
				}
				varied := run(fmt.Sprintf("varied%d", b), "")
				same := run(fmt.Sprintf("control%d", b), control(shares[b]))
				other := run(fmt.Sprintf("other%d", b), control(shares[(b+1)%3]))
				if d := act112SameOutputs(t, varied, same); d != "" {
					t.Errorf("branch %q: the rules and a plain %s differ:\n%s", act112Branches[b].name, shares[b], d)
				}
				if act112SameOutputs(t, varied, other) == "" {
					t.Errorf("branch %q: the run does not tell %s from %s", act112Branches[b].name, shares[b], shares[(b+1)%3])
				}
			}
		})
	}
}

const act112Mortality = "[data-table-std='mortality']"
const act112Cells = ".krider .varies table.rules [data-table-std='mortality']"

// Case B: a Term product sensitivity › Riders › TERM_SPOUSE › Mortality on
// three rules, their values left on Base; then one table given and two
// left; then three tables.
func TestACT112RiderMortalityBaseRules(t *testing.T) {
	e := newEnvWith(t, walkProjection)
	proj := filepath.Join(e.td, "e2e_projection.yaml")
	sensFile := filepath.Join(e.td, "sensitivities.yaml")
	act112Write(t, sensFile, "format_version: 2\n\nsensitivities:\n")
	p := filepath.Join(e.td, "sens", "spouse.yaml")
	orig := "format_version: 2\nextends: ../riders_term.yaml\n"
	act112Write(t, p, orig)
	tables := make([]string, 3)
	for i := range tables {
		tables[i] = filepath.Join(e.td, fmt.Sprintf("spouse%d.csv", i+1))
		// Every attained age, a level of its own for each table.
		var b strings.Builder
		b.WriteString("attained_age,rate\n")
		for a := 0; a <= 120; a++ {
			fmt.Fprintf(&b, "%d,0.00%d\n", a, 2*(i+1))
		}
		act112Write(t, tables[i], b.String())
	}
	e.openSens("spouse", "rterm", p, "riders")
	outBefore := filepath.Join(t.TempDir(), "before")
	if err := e.act112Run(proj, "rterm", sensFile, outBefore); err != nil {
		t.Fatalf("the original does not run: %v", err)
	}
	snap := act112Snapshot(t, e.td)

	route := sensRoute("spouse", "rterm", "riders/0")
	e.open(route)
	e.wait(`!!document.querySelector("[data-table-std='mortality'] [data-base]")`)
	e.js(act112Capture, nil)
	if o := e.more(act112Mortality, "more"); o.Editors != 1 {
		t.Fatalf("rule editor: %+v", o)
	}
	if r := e.rules([]string{"sex", "issue_age"}, 2, []map[string]string{{"sex": "female", "issue_age": "40-59"}, {"sex": "male"}}, nil); r.Err != "" || r.Rules != 3 {
		t.Fatalf("rules: %+v", r)
	}
	cells := func() int {
		var n int
		e.js(`document.querySelectorAll(`+jsString(act112Cells)+`).length`, &n)
		return n
	}
	if n := cells(); n != 3 {
		t.Fatalf("%d mortality cells", n)
	}
	refused := func(rules ...int) {
		t.Helper()
		var saved bool
		e.js(saveClick, &saved)
		if saved {
			t.Fatal("rules left on Base were saved")
		}
		s := e.act112Saves()
		if len(s) != 1 || s[0].Path != p || s[0].Res.Saved || !s[0].Res.Refused {
			t.Fatalf("the save's answer: %+v", s)
		}
		var want []string
		for _, r := range rules {
			w := fmt.Sprintf("Mortality of rider TERM_SPOUSE: rule %d of 3 has no value; give it one, or remove the rule", r)
			if r == 3 {
				w = strings.Replace(w, "of 3 has", "of 3 (everyone else) has", 1)
			}
			want = append(want, w)
		}
		if strings.Join(s[0].Res.Errors, "\n") != strings.Join(want, "\n") {
			t.Fatalf("refusal:\n%s\nwant\n%s", strings.Join(s[0].Res.Errors, "\n"), strings.Join(want, "\n"))
		}
		if got := string(readBytes(t, p)); got != orig {
			t.Fatalf("the sensitivity's file changed:\n%s", got)
		}
		if d := act112Diff(snap, act112Snapshot(t, e.td)); d != "" {
			t.Fatalf("the model's files changed:\n%s", d)
		}
		text := e.act112PageText()
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Fatalf("the page does not say %q:\n%s", w, text)
			}
		}
		if n := cells(); n != 3 || !e.act112Unsaved() {
			t.Fatalf("the page dropped its rules: %d cells, unsaved %v", n, e.act112Unsaved())
		}
		e.js(act112Capture, nil)
	}
	shows := func(i int) string {
		var got string
		e.js(fmt.Sprintf(`document.querySelectorAll(%s)[%d]?.querySelector("input")?.value || ""`, jsString(act112Cells), i), &got)
		return got
	}
	pick := func(i int) {
		t.Helper()
		e.js(fmt.Sprintf(`document.querySelectorAll(%s)[%d].dataset.pickRow = "%d"`, jsString(act112Cells), i, i), nil)
		e.srcTable(fmt.Sprintf("[data-pick-row='%d']", i), tables[i])
		if got := shows(i); !strings.HasSuffix(got, filepath.Base(tables[i])) {
			t.Fatalf("row %d shows %q", i+1, got)
		}
	}

	// The three rules on their untouched Base controls.
	refused(1, 2, 3)
	outRefused := filepath.Join(t.TempDir(), "refused")
	if err := e.act112Run(proj, "rterm", sensFile, outRefused); err != nil {
		t.Fatalf("no longer runs after the refusal: %v", err)
	}
	if d := act112SameOutputs(t, outBefore, outRefused); d != "" {
		t.Fatalf("the run moved after the refusal:\n%s", d)
	}
	// One table given: the two rules still on Base are named, only them.
	pick(0)
	refused(2, 3)
	// Three tables: saved.
	pick(1)
	pick(2)
	if msg := e.saveDocument(p); msg != "" {
		t.Fatalf("three tables were not saved: %s", msg)
	}
	text := string(readBytes(t, p))
	mort := regexp.MustCompile(`(?m)^(\s*)mortality:\n\s+- \{sex: female, issue_age: \[40, 59\], value: (.+)\}\n\s+- \{sex: male, value: (.+)\}\n\s+- \{value: (.+)\}\n`)
	m := mort.FindStringSubmatch(text)
	if m == nil {
		t.Fatalf("saved:\n%s", text)
	}
	values := []string{m[2], m[3], m[4]}
	for i, v := range values {
		if !strings.Contains(v, fmt.Sprintf("spouse%d.csv", i+1)) || strings.Contains(v, `""`) {
			t.Fatalf("rule %d saved as %q", i+1, v)
		}
	}
	// Nothing of the base's changed: only the sensitivity's file.
	if d := act112Diff(snap, act112Snapshot(t, e.td)); d != "changed or removed: "+p {
		t.Fatalf("files changed beside the sensitivity's:\n%s", d)
	}
	// Reopened cold, the three tables are there.
	e.open(sensRoute("spouse", "rterm", "riders"))
	e.open(route)
	e.reload()
	e.wait(`document.querySelectorAll(` + jsString(act112Cells) + `).length===3`)
	for i := range 3 {
		if got := shows(i); !strings.HasSuffix(got, filepath.Base(tables[i])) {
			t.Fatalf("reopened row %d shows %q", i+1, got)
		}
	}

	// Each branch against an independent control: the branch's records
	// under a sensitivity giving the rider that one table, no rules, and
	// (to show the check can fail) another branch's table. The records are
	// the riders fixture's (the term line's own attach no rider), each
	// branch's with TERM_SPOUSE on a secondary life.
	projText := string(readBytes(t, proj))
	for b := range act112Branches {
		in := fmt.Sprintf("act112_rterm_b%d.csv", b)
		if act112Subset(t, filepath.Join(e.td, "modelpoints_riders_term.csv"), filepath.Join(e.td, in), b, "TERM_SPOUSE") {
			t.Logf("no record in branch %q: one made from the first record", act112Branches[b].name)
		}
		pp := filepath.Join(e.td, fmt.Sprintf("act112_rterm_b%d.yaml", b))
		act112Write(t, pp, act112LineProjection(t, projText, "rterm", in, "inforce/actuarigo_riders.yaml", ""))
		run := func(name, sens string) string {
			out := filepath.Join(t.TempDir(), name)
			if err := e.act112Run(pp, "rterm", sens, out); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			return out
		}
		control := func(v int) string {
			f := filepath.Join(e.td, "sens", fmt.Sprintf("act112_flat%d.yaml", v))
			act112Write(t, f, mort.ReplaceAllString(text, "${1}mortality: "+values[v]+"\n"))
			s := filepath.Join(e.td, fmt.Sprintf("act112_sens_flat%d.yaml", v))
			act112Write(t, s, fmt.Sprintf("format_version: 2\n\nsensitivities:\n  - name: spouse\n    lines:\n      rterm: sens/act112_flat%d.yaml\n", v))
			return s
		}
		varied := run(fmt.Sprintf("varied%d", b), sensFile)
		same := run(fmt.Sprintf("control%d", b), control(b))
		other := run(fmt.Sprintf("other%d", b), control((b+1)%3))
		if d := act112SameOutputs(t, varied, same); d != "" {
			t.Errorf("branch %q: the rules and a plain %s differ:\n%s", act112Branches[b].name, values[b], d)
		}
		if act112SameOutputs(t, varied, other) == "" {
			t.Errorf("branch %q: the run does not tell %s from %s", act112Branches[b].name, values[b], values[(b+1)%3])
		}
	}
}
