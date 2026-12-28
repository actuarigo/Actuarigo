//go:build e2e

package e2e

import (
	"context"
	"encoding/csv"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assets"
	"github.com/actuarigo/actuarigo/internal/runner"
)

// K batch 8: a field goes back to blank and a feature switches on with
// nothing typed. Each case saves in the page, is opened again from disk
// and runs; its run is compared with a file written by hand without the
// key.

func kb8Read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// kb8Run runs one line on the env's files as they are (sens: under a
// sensitivity file of that line) and gives every results file's text by
// name, the assumption files' names and hashes left out.
func (e *env) kb8Run(line, sens string) map[string]string {
	e.t.Helper()
	run := filepath.Join(e.td, "e2e_run.yaml")
	rf, err := runner.LoadRunFile(run)
	if err != nil {
		e.t.Fatal(err)
	}
	dir := e.t.TempDir()
	o := rf.Options(run)
	o.Out, o.Lines = filepath.Join(dir, "out"), line
	from := filepath.Join(o.Out, line)
	o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
	os.WriteFile(o.Sensitivities, []byte("format_version: 2\n\nsensitivities: []\n"), 0o644)
	if sens != "" {
		os.WriteFile(o.Sensitivities, []byte("format_version: 2\n\nsensitivities:\n  - name: kb8\n    lines:\n      "+line+": "+sens+"\n"), 0o644)
		from = filepath.Join(o.Out, "sensitivities", "kb8", line)
	}
	if err := runner.Run(context.Background(), o); err != nil {
		e.t.Fatalf("the run: %v", err)
	}
	out := map[string]string{}
	filepath.Walk(from, func(p string, i os.FileInfo, err error) error {
		if err != nil || i.IsDir() || filepath.Ext(p) != ".csv" {
			return nil
		}
		f, err := os.Open(p)
		if err != nil {
			e.t.Fatal(err)
		}
		defer f.Close()
		rows, err := csv.NewReader(f).ReadAll()
		if err != nil || len(rows) == 0 {
			return nil
		}
		var b strings.Builder
		for _, r := range rows {
			for j, c := range r {
				if h := rows[0][j]; h != "basis_sources" && h != "basis_sha256" {
					b.WriteString(c + ",")
				}
			}
			b.WriteString("\n")
		}
		out[filepath.Base(p)] = b.String()
		return nil
	})
	if len(out) == 0 {
		e.t.Fatalf("no results under %s", from)
	}
	return out
}

func kb8Differ(a, b map[string]string) []string {
	var out []string
	for k := range a {
		if a[k] != b[k] {
			out = append(out, k)
		}
	}
	for k := range b {
		if _, ok := a[k]; !ok {
			out = append(out, k)
		}
	}
	slices.Sort(out)
	return out
}

// ACT-179: a cash or borrowing rate of the US statutory asset rules, once
// entered, is cleared again: the key goes, the file is as it shipped.
func TestACT179CashRatesClear(t *testing.T) {
	e := appFixStarter(t)
	path := filepath.Join(e.td, "config", "us", "asset_rules.yaml")
	shipped := kb8Read(t, path)
	route := "/doc/asset_overlay/" + url.PathEscape(path) + "?s=section-Cash-account"
	for _, key := range []string{"cash.borrowing_rate", "cash.rate"} {
		box := "[id='field-" + key + "'] input[type=text], [id='field-" + key + "'] input[type=number]"
		value := func() (v string) {
			e.wait(`!!document.querySelector(` + jsString(box) + `)`)
			e.js(`document.querySelector(`+jsString(box)+`).value`, &v)
			return v
		}
		e.coldOpen(route)
		if v := value(); v != "" {
			t.Fatalf("%s opens on %q", key, v)
		}
		e.typeIn(box, "0.02")
		e.appFixSave()
		if !strings.Contains(kb8Read(t, path), "0.02") {
			t.Fatalf("%s: 0.02 not written", key)
		}
		e.coldOpen(route)
		if v := value(); !strings.HasPrefix(v, "0.02") && !strings.HasPrefix(v, "2") {
			t.Fatalf("%s reopens on %q", key, v)
		}
		e.typeIn(box, "")
		e.saveSens(key + " cleared")
		if got := kb8Read(t, path); got != shipped {
			t.Errorf("%s cleared, the file:\n%s", key, got)
		}
		e.coldOpen(route)
		if v := value(); v != "" {
			t.Errorf("%s cleared, reopens on %q", key, v)
		}
		if _, err := assets.LoadOverlay(path); err != nil {
			t.Errorf("%s cleared, the rules do not load: %v", key, err)
		}
	}
	e.noErrors("asset rules")
}

const kb8COI = `[id="field-universal_life.coi.additive"]`

// ACT-195: the Varies by rules of the COI's Addition to the rate removed
// one by one, the last too: Default, saved, reopened and run as a file
// without the key.
func TestACT195LastRuleRemoved(t *testing.T) {
	for _, c := range []struct{ name, rules string }{
		{"table", "    additive:\n      - {issue_age: 30-39, sex: M, value: 0.0011}\n      - {issue_age: 30-39, sex: F, value: 0.0012}\n      - {issue_age: 40-49, sex: M, value: 0.0013}\n"},
		{"every rule", "    additive:\n      - {issue_age: 30-39, sex: M, smoker: N, value: 0.0011}\n      - {issue_age: 40-59, sex: F, smoker: N, value: 0.0012}\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			path := filepath.Join(e.td, "liability_assumptions_ul.yaml")
			plain := kb8Read(t, path)
			control := e.kb8Run("ul", "")
			ruled := strings.Replace(plain, "  coi:\n", "  coi:\n"+c.rules, 1)
			if ruled == plain {
				t.Fatal("fixture moved")
			}
			os.WriteFile(path, []byte(ruled), 0o644)
			e.open("/product/ul/charges")
			for n := strings.Count(c.rules, "value:"); n > 0; n-- {
				rm := kb8COI + ` button[aria-label^="remove r"]`
				e.wait(fmt.Sprintf(`document.querySelectorAll(%s).length === %d`, jsString(rm), n))
				e.clickSel(rm)
			}
			source := kb8COI + ` .num[data-source]`
			e.wait(`(document.querySelector(` + jsString(source) + `) || {dataset: {}}).dataset.source === "default"`)
			e.saveSens("every rule removed")
			if got := kb8Read(t, path); got != plain {
				t.Error("the saved file is not the file without the key")
			}
			e.coldOpen("/product/ul/charges")
			e.wait(`(document.querySelector(` + jsString(source) + `) || {dataset: {}}).dataset.source === "default"`)
			if d := kb8Differ(control, e.kb8Run("ul", "")); len(d) > 0 {
				t.Errorf("runs otherwise than without the key: %v", d)
			}
			e.noErrors("charges")
		})
	}
}

const kb8Shares = `[...document.querySelectorAll('[data-row^="default_premium_allocation."]')].map((r) => r.dataset.row.slice(27))`

// ACT-199: both shares of the new premium allocation cleared leave the
// fields, blank, and the key out of the file; a file with the key there
// but blank opens on the fields too.
func TestACT199AllocationClears(t *testing.T) {
	e := newEnv(t)
	path := filepath.Join(e.td, "liability_assumptions_fia.yaml")
	const route = "/product/fia/strategies"
	names := func(where string) (out []string) {
		t.Helper()
		e.wait(`!!document.querySelector("[data-group=Allocation]")`)
		e.js(kb8Shares, &out)
		var text string
		e.js(`document.querySelector("[data-group=Allocation]").textContent`, &text)
		if len(out) < 2 || strings.Contains(text, "Varies by policy") {
			t.Fatalf("%s: shares %v, the group: %s", where, out, text)
		}
		return out
	}
	set := func(name, v string) { e.typeIn(`[data-row="default_premium_allocation.`+name+`"] input`, v) }
	e.open(route)
	all := names("opened")
	for _, n := range all {
		set(n, "")
	}
	e.saveSens("cleared")
	blank := kb8Read(t, path)
	if strings.Contains(blank, "\n  default_premium_allocation:") {
		t.Fatal("cleared, the key is still in the file")
	}
	control := e.kb8Run("fia", "")

	e.coldOpen(route)
	names("cleared and reopened")
	set(all[0], "0.45")
	set(all[1], "0.55")
	e.saveSens("two shares")
	e.coldOpen(route)
	names("two shares reopened")
	set(all[0], "")
	set(all[1], "")
	names("cleared again")
	e.saveSens("cleared again")
	if strings.Contains(kb8Read(t, path), "\n  default_premium_allocation:") {
		t.Error("cleared again, the key is still in the file")
	}
	e.coldOpen(route)
	names("cleared again and reopened")
	if d := kb8Differ(control, e.kb8Run("fia", "")); len(d) > 0 {
		t.Errorf("runs otherwise than without the key: %v", d)
	}

	// The key there, blank.
	tilde := strings.Replace(blank, "fixed_indexed_annuity:\n", "fixed_indexed_annuity:\n  default_premium_allocation: ~\n", 1)
	if tilde == blank {
		t.Fatal("fixture moved")
	}
	os.WriteFile(path, []byte(tilde), 0o644)
	e.coldOpen(route)
	names("a blank key")
	set(all[0], "1")
	e.saveSens("a share over the blank key")
	if got := kb8Read(t, path); !strings.Contains(strings.ReplaceAll(got, `"`, ""), "default_premium_allocation: {"+all[0]+":1}") && !strings.Contains(strings.ReplaceAll(got, `"`, ""), "default_premium_allocation: {"+all[0]+": 1}") {
		t.Errorf("the share is not in the file:\n%s", got)
	}
	e.noErrors("strategies")
}

// ACT-207: a feature the product does not have, switched On in a
// one-product sensitivity with nothing typed, saves; reopened it is On;
// it runs as the product does.
func TestACT207FeatureOnBlank(t *testing.T) {
	for _, c := range []struct{ line, base, section, feature string }{
		{"fda", "liability_assumptions_fda.yaml", "features/mva", "mva"},
		{"fia", "liability_assumptions_fia.yaml", "features/mva", "mva"},
		{"ul", "liability_assumptions_ul.yaml", "features/secondary_guarantees", "secondary_guarantees"},
		{"ul", "liability_assumptions_ul.yaml", "riders", "riders"},
		{"term", "liability_assumptions_term.yaml", "riders", "riders"},
	} {
		t.Run(c.line+" "+c.feature, func(t *testing.T) {
			e := newEnv(t)
			file := e.sensFile("kb8", c.base)
			before := kb8Read(t, filepath.Join(e.td, c.base))
			e.openSens("kb8", c.line, file, c.section)
			if st, _ := e.switchState(c.feature); st != "base" {
				t.Fatalf("opens on %q", st)
			}
			e.pickSwitch(c.feature, "on")
			e.saveSens("on, nothing typed")
			t.Logf("the file:\n%s", kb8Read(t, file))
			e.coldOpen(sensRoute("kb8", c.line, c.section))
			if st, _ := e.switchState(c.feature); st != "on" {
				t.Errorf("reopens on %q", st)
			}
			if kb8Read(t, filepath.Join(e.td, c.base)) != before {
				t.Error("the product's file changed")
			}
			control := e.sensFile("control", c.base)
			if d := kb8Differ(e.kb8Run(c.line, control), e.kb8Run(c.line, file)); len(d) > 0 {
				t.Errorf("runs otherwise than the product: %v", d)
			}
			e.noErrors(c.section)
		})
	}
}
