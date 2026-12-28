//go:build e2e

package e2e

// A sensitivity over a product whose field already varies by policy keeps
// every row the page shows (kickback 1 of the item-source fix): rows left
// on Base, or typed equal to the base, are written as links to the product's
// rules, reopen and run as the base's value. Real clicks on the shipped
// starter model, Save pressed with the mouse.

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/chromedp/chromedp"
	"github.com/goccy/go-yaml"
)

// mouseSave presses Save with the mouse (a real click, as a user does) and
// waits for the page to be saved: no unsaved changes, nothing in flight. A
// page that never says it has changes is a failure, not a page saved (ACT-430).
// A first press the page did not take (a known fault, same on main) is
// pressed again once, and logged.
func (e *env) mouseSave() {
	e.t.Helper()
	saved := func() bool {
		var ok bool
		e.js(`(async () => { for (let i = 0; i < 100; i++) { if (document.getElementById("unsaved").classList.contains("hidden")) return true; if (document.querySelector(".banner.bad")) return false; await new Promise(r => setTimeout(r, 100)); } return false; })()`, &ok)
		return ok
	}
	var marked bool
	e.js(`(async () => { for (let i = 0; i < 100; i++) { if (!document.getElementById("unsaved").classList.contains("hidden")) return true; await new Promise(r => setTimeout(r, 50)); } return false; })()`, &marked)
	if !marked {
		e.t.Fatal("Save: the page shows no unsaved changes, so there is nothing to wait for")
	}
	for i := 0; i < 2; i++ {
		if err := chromedp.Run(e.ctx, chromedp.Click("#btnSave", chromedp.ByQuery)); err != nil {
			e.t.Fatal(err)
		}
		if saved() {
			chromedp.Run(e.ctx, chromedp.Sleep(300*time.Millisecond))
			return
		}
		e.t.Logf("Save pressed with the mouse: not saved yet (press %d)", i+1)
	}
	var msg string
	e.js(`(document.querySelector(".banner.bad") || {}).textContent || ""`, &msg)
	e.t.Fatalf("not saved: %s", msg)
}

// The kickback's steps: the deferred annuity's maintenance expense Rate by
// sex (female 70, male 50, any other 0.5); a new sensitivity on it; its
// Rate put on Value (every row on Base), Female 80 and Any other 0.6
// typed, Male left on Base. The sensitivity's file holds the three rules,
// male 50 among them; it reopens with three rules; and the sensitivity's
// run has the men exactly as the base's run (50), the women at 80. Then
// the same with Male typed as 50.
func TestSensitivityRowsOnBaseKept(t *testing.T) {
	e := appFixStarter(t)
	model := e.td
	sel := `.kcostitem [data-row="rate"]`
	e.open("/product/us_fda/expenses/0")
	e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
	e.srcPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(fieldBox(sel) + `?.dataset.view === "expanded"`)
	e.typeIn(sel+` [data-branch="female"] input`, "70")
	e.typeIn(sel+` [data-branch="male"] input`, "50")
	e.typeIn(sel+` [data-branch-rest] input`, "0.5")
	e.mouseSave()
	base := filepath.Join(e.td, "config", "assumptions", "deferred_annuity.yaml")
	if text, _ := os.ReadFile(base); !strings.Contains(string(text), "{sex: male, value: 50}") {
		t.Fatalf("the product's Rate is not saved by sex:\n%s", text)
	}

	e.open("/sensitivities/new")
	e.typeIn("#sensName", "rows_on_base")
	e.pick("#main", "Choose products")
	e.clickSel(`#main input[type=checkbox][aria-label="us_fda"]`)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/rows_on_base")`)

	for _, round := range []struct {
		name, male string // male "": left on Base
	}{{"male left on Base", ""}, {"male typed as the base", "50"}} {
		e.open("/sensitivity/rows_on_base/product/us_fda/expenses/0")
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
		if src, _ := e.srcShown(sel); src != "Base" {
			// The first round's rules: back to the base first.
			e.srcPick(sel, "base")
			e.dialogNext("Back to the base?")
			e.mouseSave()
			e.open("/sensitivity/rows_on_base/product/us_fda/expenses/0")
			e.reload()
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
		}
		if src, text := e.srcShown(sel); src != "Base" || !strings.Contains(text, "3 rules") {
			t.Fatalf("%s: the sensitivity's Rate opens as %s %q, not the base's three rules", round.name, src, text)
		}
		e.srcPick(sel, "value")
		e.wait(fieldBox(sel) + `?.querySelector(".src")?.textContent.startsWith("Varies by")`)
		if !e.has(sel + ` [data-branch="female"]`) {
			e.clickSel(sel + " [data-varied-toggle]")
		}
		e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="female"]`) + `)`)
		for _, r := range []struct{ row, v string }{{`[data-branch="female"]`, "80"}, {`[data-branch-rest]`, "0.6"}, {`[data-branch="male"]`, round.male}} {
			if r.v == "" {
				continue
			}
			rs := sel + " " + r.row
			if !e.has(rs + " input:not([readonly])") {
				e.sensPick(rs, "value")
				e.wait(`!!document.querySelector(` + jsString(rs+" input:not([readonly])") + `)`)
			}
			e.typeIn(rs+" input", r.v)
		}
		var said string
		e.js(fieldBox(sel)+`.querySelector("[data-varied-readback]")?.textContent || ""`, &said)
		if !strings.Contains(said, "female, 80") || !strings.Contains(said, "male") {
			t.Fatalf("%s: the page says %q", round.name, said)
		}
		e.mouseSave()
		sensFile := findSensFile(t, model, "rows_on_base")
		text, _ := os.ReadFile(sensFile)
		for _, want := range []string{"{sex: female, value: 80}", "{sex: male, from_base: true}", "{value: 0.6}"} {
			if !strings.Contains(string(text), want) {
				t.Errorf("%s: the sensitivity's file has no %s:\n%s", round.name, want, text)
			}
		}
		if bt, _ := os.ReadFile(base); !strings.Contains(string(bt), "{sex: male, value: 50}") || strings.Contains(string(bt), "80") {
			t.Errorf("%s: the save wrote the base file:\n%s", round.name, bt)
		}
		e.open("/sensitivity/rows_on_base/product/us_fda/expenses/0")
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
		if src, txt := e.srcShown(sel); src != "Varies by" || !strings.Contains(txt, "3 rules") {
			t.Errorf("%s: reopened as %s %q", round.name, src, txt)
		}
		sensRunMenAsBase(t, e, model, round.name)
	}
	e.noErrors("rows on Base")
}

// findSensFile is the liability file of the sensitivity name over us_fda,
// from the run's sensitivities file.
func findSensFile(t *testing.T, model, name string) string {
	t.Helper()
	var found string
	filepath.WalkDir(filepath.Join(model, "config"), func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(p, ".yaml") {
			return nil
		}
		if b, _ := os.ReadFile(p); strings.Contains(string(b), "extends:") && strings.Contains(string(b), "Maintenance per policy") && strings.Contains(p, name) {
			found = p
		}
		return nil
	})
	if found == "" {
		t.Fatalf("no liability file of sensitivity %s", name)
	}
	return found
}

// sensRunMenAsBase runs the starter's deferred annuity and the sensitivity
// over it, every policy's detail, and checks each man's projection under
// the sensitivity is the base's (men at 50 in both) and each woman's is
// not (80 against 70).
func sensRunMenAsBase(t *testing.T, e *env, model, round string) {
	t.Helper()
	cfg := filepath.Join(model, "config")
	out := filepath.Join(t.TempDir(), "out")
	sensYAML := ""
	filepath.WalkDir(cfg, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "name: rows_on_base") && strings.Contains(string(b), "sensitivities:") {
				sensYAML = p
			}
		}
		return nil
	})
	if sensYAML == "" {
		t.Fatal("no sensitivities file naming rows_on_base")
	}
	o := runner.Options{Projection: filepath.Join(cfg, "projections", "all_blocks.projection.yaml"), Nonforfeiture: "none", Financials: "none", Lines: "us_fda",
		Out: out, Detail: "all", Workers: 2, Batch: 200, Sensitivities: sensYAML, SensitivitiesRun: []string{"rows_on_base"}}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("%s: the run: %v", round, err)
	}
	baseDir := filepath.Join(out, "us_fda")
	var sensDir string
	filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "us_fda" && p != baseDir {
			sensDir = p
		}
		return nil
	})
	if sensDir == "" {
		t.Fatalf("%s: no sensitivity output for us_fda under %s", round, out)
	}
	f, err := os.Open(filepath.Join(cfg, "inforce", "us_fda.csv"))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := csv.NewReader(f).ReadAll()
	f.Close()
	men, women, womenMoved := 0, 0, 0
	for _, r := range rows[1:] {
		a, err1 := os.ReadFile(filepath.Join(baseDir, r[0]+"_cashflows.csv"))
		b, err2 := os.ReadFile(filepath.Join(sensDir, r[0]+"_cashflows.csv"))
		if err1 != nil || err2 != nil {
			t.Fatalf("%s: %s: %v %v", round, r[0], err1, err2)
		}
		switch r[2] {
		case "M":
			men++
			if string(a) != string(b) {
				t.Errorf("%s: man %s runs otherwise under the sensitivity than at the base's 50", round, r[0])
			}
		case "F":
			women++
			if string(a) != string(b) {
				womenMoved++
			}
		}
	}
	if men == 0 || women == 0 || womenMoved == 0 {
		t.Errorf("%s: %d men, %d women, %d women moved by 80: the run shows nothing", round, men, women, womenMoved)
	}
	t.Logf("%s: %d men run as the base (50), %d of %d women moved (80)", round, men, womenMoved, women)
}

// A sensitivity varying by another field than the base's rules (owner's
// review of #547): the base's Rate by sex (female 70, male 50, any other
// 1); the sensitivity's by plan, plan A typed 80 and plan B left on Base.
// Plan B's policies run as the base runs them, each its own (women 70,
// men 50), never at the base's rule for any other (1): with any other
// plan on Base, plan B writes no rule and falls through to the base's
// rules; with any other plan typed (0.6), plan B writes the base's rules
// for its policies ahead of it.
func TestSensitivityRowsOnBaseOtherField(t *testing.T) {
	e := appFixStarter(t)
	model := e.td
	// Two plans in the in-force file: A on even rows, B on odd.
	inforce := filepath.Join(model, "config", "inforce", "us_fda.csv")
	f, err := os.Open(inforce)
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := csv.NewReader(f).ReadAll()
	f.Close()
	planOf := map[string]string{}
	var out strings.Builder
	w := csv.NewWriter(&out)
	w.Write(rows[0])
	for i, r := range rows[1:] {
		r[1] = map[bool]string{true: "A", false: "B"}[i%2 == 0]
		planOf[r[0]] = r[1]
		w.Write(r)
	}
	w.Flush()
	if err := os.WriteFile(inforce, []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	sel := `.kcostitem [data-row="rate"]`
	e.open("/product/us_fda/expenses/0")
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
	e.srcPick(sel, "more:Varies by…")
	e.wait(`!!document.querySelector('.kmenu button[data-value="dim:sex"]')`)
	e.clickSel(`.kmenu button[data-value="dim:sex"]`)
	e.wait(fieldBox(sel) + `?.dataset.view === "expanded"`)
	e.typeIn(sel+` [data-branch="female"] input`, "70")
	e.typeIn(sel+` [data-branch="male"] input`, "50")
	e.typeIn(sel+` [data-branch-rest] input`, "1")
	e.mouseSave()
	base := filepath.Join(model, "config", "assumptions", "deferred_annuity.yaml")
	baseText, _ := os.ReadFile(base)
	if !strings.Contains(string(baseText), "{sex: male, value: 50}") {
		t.Fatalf("the product's Rate is not saved by sex:\n%s", baseText)
	}
	e.open("/sensitivities/new")
	e.typeIn("#sensName", "rows_on_base")
	e.pick("#main", "Choose products")
	e.clickSel(`#main input[type=checkbox][aria-label="us_fda"]`)
	e.click("#main", "Create")
	e.wait(`location.hash.startsWith("#/sensitivity/rows_on_base")`)
	for _, round := range []struct{ name, rest string }{{"any other plan on Base", ""}, {"any other plan typed", "0.6"}} {
		e.open("/sensitivity/rows_on_base/product/us_fda/expenses/0")
		e.reload()
		e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
		if src, _ := e.srcShown(sel); src != "Base" {
			e.srcPick(sel, "base")
			e.dialogNext("Back to the base?")
			e.mouseSave()
			e.open("/sensitivity/rows_on_base/product/us_fda/expenses/0")
			e.reload()
			e.wait(`!!document.querySelector(` + jsString(sel+" [data-varied]") + `)`)
		}
		// The Rate on Value: its rows by the base's field (sex) open in
		// place; varying by sex stopped (one value kept); then by plan.
		e.sensPick(sel, "more:Varies by…")
		e.wait(`!!document.querySelector(` + jsString(sel+` [data-varied-collapse]`) + `)`)
		e.clickSel(sel + ` [data-varied-collapse]`)
		e.dialogNext("Stop varying by sex")
		e.wait(`!document.querySelector("dialog[open]")`)
		e.sensPick(sel, "more:Varies by…")
		e.wait(`!!document.querySelector(".kmenu[data-menu=varies-by] button[data-value='dim:plan']:not(:disabled)")`)
		e.clickSel(".kmenu[data-menu=varies-by] button[data-value='dim:plan']")
		e.wait(`!!document.querySelector(` + jsString(sel+` [data-branch="A"]`) + `)`)
		// Plan B back on Base: as the base runs its policies (by sex).
		e.sensPick(sel+` [data-branch="B"]`, "base")
		e.wait(`document.querySelector(` + jsString(sel+` [data-branch="B"] .num`) + `)?.dataset.sens === "base"`)
		for _, r := range []struct{ row, v string }{{`[data-branch="A"]`, "80"}, {`[data-branch-rest]`, round.rest}} {
			if r.v == "" {
				continue
			}
			rs := sel + " " + r.row
			if !e.has(rs + " input:not([readonly])") {
				e.sensPick(rs, "value")
				e.wait(`!!document.querySelector(` + jsString(rs+" input:not([readonly])") + `)`)
			}
			e.typeIn(rs+" input", r.v)
		}
		var said string
		e.js(fieldBox(sel)+`.querySelector('[data-branch="B"]')?.textContent || ""`, &said)
		if strings.Contains(said, "undefined") || strings.Contains(said, "NaN") {
			t.Errorf("%s: plan B's row reads %q", round.name, said)
		}
		e.mouseSave()
		sensFile := findSensFile(t, model, "rows_on_base")
		text, _ := os.ReadFile(sensFile)
		// The rules as saved, the first matching a policy: plan A at 80;
		// plan B at the base's own, women 70 and men 50 (the base's rules
		// after a plan B with no rule of its own, or the base's rules for
		// plan B ahead of any other), never the base's any other (1).
		var doc struct {
			Expenses struct {
				Items sensCostItems `yaml:"items"`
			} `yaml:"expenses"`
		}
		// (As it runs: the rows left on Base are links to the product's.)
		merged, _, _, err := yamlx.LoadMergedWith(sensFile, assumptions.Options(nil))
		if err != nil {
			t.Fatal(err)
		}
		runs, _ := merged.Canonical()
		if err := yaml.Unmarshal(runs, &doc); err != nil {
			t.Fatalf("%s: %v\n%s", round.name, err, text)
		}
		var rules []map[string]any
		for _, it := range doc.Expenses.Items {
			if it.Name == "Maintenance per policy" {
				rules = it.Rate
			}
		}
		first := func(pol map[string]string) any {
			for _, r := range rules {
				ok := true
				for k, v := range r {
					if k != "value" && fmt.Sprint(v) != pol[k] {
						ok = false
					}
				}
				if ok {
					return r["value"]
				}
			}
			return "the base's"
		}
		for _, c := range []struct {
			pol  map[string]string
			want string
		}{
			{map[string]string{"plan": "A", "sex": "female"}, "80"},
			{map[string]string{"plan": "A", "sex": "male"}, "80"},
			{map[string]string{"plan": "B", "sex": "female"}, "70"},
			{map[string]string{"plan": "B", "sex": "male"}, "50"},
		} {
			if got := fmt.Sprint(first(c.pol)); got != c.want {
				t.Errorf("%s: plan %s, %s gets %s from the sensitivity's rules, want %s:\n%s", round.name, c.pol["plan"], c.pol["sex"], got, c.want, text)
			}
		}
		if bt, _ := os.ReadFile(base); string(bt) != string(baseText) {
			t.Errorf("%s: the save wrote the base file:\n%s", round.name, bt)
		}
		sensRunPlanBAsBase(t, model, planOf, round.name)
	}
	e.noErrors("rows on Base, another field")
}

// sensRunPlanBAsBase runs the starter's deferred annuity and the
// sensitivity rows_on_base, every policy's detail, and checks each plan B
// policy runs under the sensitivity exactly as under the base (women 70,
// men 50) and plan A's are moved (80).
func sensRunPlanBAsBase(t *testing.T, model string, planOf map[string]string, round string) {
	t.Helper()
	cfg := filepath.Join(model, "config")
	out := filepath.Join(t.TempDir(), "out")
	sensYAML := ""
	filepath.WalkDir(cfg, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(p, ".yaml") {
			if b, _ := os.ReadFile(p); strings.Contains(string(b), "name: rows_on_base") && strings.Contains(string(b), "sensitivities:") {
				sensYAML = p
			}
		}
		return nil
	})
	if sensYAML == "" {
		t.Fatal("no sensitivities file naming rows_on_base")
	}
	o := runner.Options{Projection: filepath.Join(cfg, "projections", "all_blocks.projection.yaml"), Nonforfeiture: "none", Financials: "none", Lines: "us_fda",
		Out: out, Detail: "all", Workers: 2, Batch: 200, Sensitivities: sensYAML, SensitivitiesRun: []string{"rows_on_base"}}
	if err := runner.Run(context.Background(), o); err != nil {
		t.Fatalf("%s: the run: %v", round, err)
	}
	baseDir := filepath.Join(out, "us_fda")
	var sensDir string
	filepath.WalkDir(out, func(p string, d os.DirEntry, err error) error {
		if err == nil && d.IsDir() && d.Name() == "us_fda" && p != baseDir {
			sensDir = p
		}
		return nil
	})
	if sensDir == "" {
		t.Fatalf("%s: no sensitivity output for us_fda under %s", round, out)
	}
	bSame, bAll, aMoved, aAll := 0, 0, 0, 0
	for id, plan := range planOf {
		a, err1 := os.ReadFile(filepath.Join(baseDir, id+"_cashflows.csv"))
		b, err2 := os.ReadFile(filepath.Join(sensDir, id+"_cashflows.csv"))
		if err1 != nil || err2 != nil {
			t.Fatalf("%s: %s: %v %v", round, id, err1, err2)
		}
		if plan == "B" {
			bAll++
			if string(a) == string(b) {
				bSame++
			} else {
				t.Errorf("%s: plan B policy %s runs otherwise under the sensitivity than under the base", round, id)
			}
		} else {
			aAll++
			if string(a) != string(b) {
				aMoved++
			}
		}
	}
	if bAll == 0 || aMoved == 0 {
		t.Errorf("%s: %d plan B, %d of %d plan A moved: the run shows nothing", round, bAll, aMoved, aAll)
	}
	t.Logf("%s: %d of %d plan B policies run as the base, %d of %d plan A moved (80)", round, bSame, bAll, aMoved, aAll)
}

// sensCostItems are a sensitivity's expense items as saved: a whole list,
// or the items it changes by name (change_by_name).
type sensCostItems []struct {
	Name string           `yaml:"name"`
	Rate []map[string]any `yaml:"rate"`
}

func (s *sensCostItems) UnmarshalYAML(unmarshal func(any) error) error {
	var list []struct {
		Name string           `yaml:"name"`
		Rate []map[string]any `yaml:"rate"`
	}
	if err := unmarshal(&list); err == nil {
		*s = list
		return nil
	}
	var named struct {
		Items sensCostItems `yaml:"change_by_name"`
	}
	if err := unmarshal(&named); err != nil {
		return err
	}
	*s = named.Items
	return nil
}
