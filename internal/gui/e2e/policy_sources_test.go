//go:build e2e

package e2e

import (
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

type policyCase struct {
	page         isPage
	product, key string
	male, female string
}

func (e *env) policyWrite(name, data string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.td, name), []byte(data), 0644); err != nil {
		e.t.Fatal(err)
	}
}

func (c policyCase) prepare(e *env) itemSrcValues {
	p := c.page
	src := itemSrcLines[p.line]
	row := 1
	if p.route == "commissions/1" {
		// Exercise the renewal rate on an in-force contract. A single
		// premium was already paid before the projection began.
		const schedule = "rate_by_policy_year: [0.0025]"
		raw := e.readFile(p.file)
		if !strings.Contains(raw, schedule) {
			e.t.Fatal("missing renewal commission")
		}
		e.policyWrite(p.file, strings.Replace(raw, schedule, "rate: 0.0025", 1))
	}
	if c.product == "term" {
		// The claim rate itself takes a table. Its scale has all four
		// numerical sources and appears when the file supplies a scale.
		row = 2
		const rate = "claim_rate: {table: riders/adb_q.csv}"
		raw := e.readFile(p.file)
		if !strings.Contains(raw, rate) {
			e.t.Fatal("missing ADB claim rate")
		}
		e.policyWrite(p.file, strings.Replace(raw, rate, "claim_rate: {table: riders/adb_q.csv, scalar: 1}", 1))
	}
	if c.product == "ul" {
		src = [2]string{"modelpoints_ulsg.csv", "inforce/actuarigo_ulsg.yaml"}
		// Keep just the specified premium test. No other guarantee can mask a failure.
		before, _, ok := strings.Cut(e.readFile(p.file), "    - name: nlg")
		if !ok {
			e.t.Fatal("missing shadow account")
		}
		e.policyWrite(p.file, before+"    - name: spec\n      kind: specified_premium\n      to_age: 121\n      specified_premium_annual: 900\n      catch_up: not_allowed\n")
	}
	e.itemSrcInforce(p.line, src[0], src[1])
	name := "is_" + p.line + ".csv"
	rows, err := csv.NewReader(strings.NewReader(e.readFile(name))).ReadAll()
	if err != nil {
		e.t.Fatal(err)
	}
	var b strings.Builder
	w := csv.NewWriter(&b)
	records := [][]string{rows[0]}
	for i, value := range []string{c.male, c.female} {
		r := slices.Clone(rows[row])
		set := func(key, val string) { r[slices.Index(rows[0], key)] = val }
		set("id", []string{"A", "B"}[i])
		set("sex", []string{"M", "F"}[i])
		set("policy_count", fmt.Sprint(2+i))
		set(srcRate, value)
		if c.product == "ul" {
			set("modal_premium", "600")
			set("account_value", "100")
		}
		records = append(records, r)
	}
	if err := w.WriteAll(records); err != nil {
		e.t.Fatal(err)
	}
	e.policyWrite(name, b.String())
	v := itemSrcValues{srcRate, "policy_values.csv", []string{c.female, c.male, c.male}}
	e.policyWrite(v.table, "sex,value\nM,"+c.male+"\nF,"+c.female+"\n")
	return v
}

func (c policyCase) save(t *testing.T, source, value string) *env {
	t.Helper()
	p := c.page
	head, _, _ := strings.Cut(itemSrcProjection, "lines_of_business:")
	spec := fmt.Sprintf("lines_of_business:\n  - {name: %[1]s, product: %[2]s, inforce: is_%[1]s.csv, inforce_layout: inforce/is_%[1]s.yaml, assumptions: %[3]s, reserve_method: pv_cash_flows}\n", p.line, c.product, p.file)
	e := newEnvWith(t, strings.Replace(head, "horizon_years: 50", "horizon_years: 5", 1)+spec)
	v := c.prepare(e)
	sel := p.scope + ` [data-row="` + c.key + `"]`
	open := func(reload bool) {
		if c.product == "ul" {
			sel = sgItem("spec") + ` [data-part="specified_premium_annual"]`
			if reload {
				e.reload()
			} else {
				e.open("/product/ulsg/features/secondary_guarantees")
			}
			e.wait("!!document.querySelector(" + jsString(sgItem("spec")) + ")")
			e.openGuarantee("spec")
		} else {
			e.isOpen(p, false)
		}
		e.wait("!!" + fieldBox(sel))
	}
	open(false)
	if source == "Value" {
		e.srcValueFirst(sel, value)
		e.typeIn(sel+" [data-varied] input", value)
	} else {
		e.srcSet(sel, source, v)
	}
	if msg := e.saveDocument(filepath.Join(e.td, p.file)); msg != "" {
		t.Fatalf("%s %s save: %s", c.key, source, msg)
	}
	open(true)
	if source == "Value" {
		if src, txt := e.srcShown(sel); src != "Value" || txt != value {
			t.Fatalf("%s reopened as %q %q, want Value %s", c.key, src, txt, value)
		}
	} else if msg := e.srcWant(sel, source, v); msg != "" {
		t.Fatalf("%s %s: %s", c.key, source, msg)
	}
	return e
}

// Run one case with go test -tags e2e ./internal/gui/e2e -run 'TestPolicySources/FIA/Table$'.
// Value is a scalar, so save it twice in separate models, once per policy.
func TestPolicySources(t *testing.T) {
	const fia = "liability_assumptions_fia.yaml"
	cases := []policyCase{
		{isPage{"UL", "ulsg", "features/secondary_guarantees", sgBlock, "liability_assumptions_ulsg.yaml"}, "ul", "specified_premium_annual", "300", "1200"},
		{isPage{"FIA", "fia", "strategies/0", "[data-strategy=SP500_CAP]", fia}, "fia", "participation", "0.21", "0.42"},
		{isPage{"Commission", "fia", "commissions/1", ".kcostitem", fia}, "fia", "rate", "0.021", "0.032"},
		{isPage{"Rider", "rterm", "riders/2", ".krider", "riders_term.yaml"}, "term", "claim_rate.scalar", "0.8", "1.2"},
	}
	for _, c := range cases {
		t.Run(c.page.name, func(t *testing.T) {
			serial(t)
			var controls [2]map[string]policyOutput
			for i, value := range []string{c.male, c.female} {
				controls[i] = c.save(t, "Value", value).projectSaved(c.page.line)
			}
			if c.product == "ul" {
				checkExhaustion(t, controls[0]["A"], controls[1]["A"])
			}
			for i, id := range []string{"A", "B"} {
				if diff := firstPolicyDiff(id, c.key, "opposite value", controls[1-i][id], controls[i][id]); diff == "" {
					t.Fatalf("%s %s insensitive to source", id, c.key)
				} else {
					t.Log(diff)
				}
			}
			for _, s := range []struct{ name, source string }{{"In-force", "column"}, {"Table", "table"}, {"VariesBy", "rules3"}} {
				t.Run(s.name, func(t *testing.T) {
					serial(t)
					e := c.save(t, s.source, "")
					got := e.projectSaved(c.page.line)
					for i, id := range []string{"A", "B"} {
						if diff := firstPolicyDiff(id, c.key, s.name, got[id], controls[i][id]); diff != "" {
							t.Error(diff)
						}
					}
					// Corrupt only this subtest's private input, then project again.
					// Swapping the rows must reproduce each policy's opposite control.
					if s.source == "table" {
						e.policyWrite("policy_values.csv", "sex,value\nM,"+c.female+"\nF,"+c.male+"\n")
						swapped := e.projectSaved(c.page.line)
						for i, id := range []string{"A", "B"} {
							if diff := firstPolicyDiff(id, c.key, "Table (swapped)", swapped[id], controls[i][id]); diff == "" {
								t.Fatalf("%s missed swapped table", id)
							} else {
								t.Log(diff)
							}
							if diff := firstPolicyDiff(id, c.key, "opposite control", swapped[id], controls[1-i][id]); diff != "" {
								t.Error(diff)
							}
						}
					}
					// Participation defaults to 1 when omitted, so a dropped binding
					// still projects and must be caught by numerical comparison.
					if s.source == "column" && c.key == "participation" {
						if !e.withBaseField(c.page, c.key, nil) {
							t.Fatal("could not drop participation")
						}
						dropped := e.projectSaved(c.page.line)
						for i, id := range []string{"A", "B"} {
							if diff := firstPolicyDiff(id, c.key, "In-force (dropped)", dropped[id], controls[i][id]); diff == "" {
								t.Fatalf("%s missed dropped source", id)
							} else {
								t.Log(diff)
							}
						}
					}

				})
			}
		})
	}
}
