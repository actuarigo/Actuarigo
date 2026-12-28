package gui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// earlierErrors are errors a product can have before a table of it is
// saved: how the UL fixture is given each, and what the page then says.
var earlierErrors = []struct {
	name, said string
	give       func(t *testing.T, m takeBackModel)
}{
	{"no scenarios chosen", "cenario", func(t *testing.T, m takeBackModel) {
		p := filepath.Join(m.td, "k40_projection.yaml")
		replaceIn(t, p, "scenarios: {interest: interest_scenarios_3.yaml, index: index_scenarios.yaml, run: 1}\n", "")
	}},
	{"another table that does not load", "ul_sc_per_1000.csv", func(t *testing.T, m takeBackModel) {
		replaceIn(t, filepath.Join(m.td, "ul_sc_per_1000.csv"), "0,2,13.50", "0,2,-13.50")
	}},
	{"a table before it that does not load", "bad_withdrawals.csv", func(t *testing.T, m takeBackModel) {
		writeFile(t, filepath.Join(m.td, "bad_withdrawals.csv"), "policy_year,rate\n1,0.01\n3,0.02\n")
		text := gotFile(t, m.base())
		i, j := strings.Index(text, "  partial_withdrawal_by_policy_year:"), strings.Index(text, "  premium_persistency_by_policy_year:")
		writeFile(t, m.base(), text[:i]+"  partial_withdrawal_by_policy_year: {from_table: bad_withdrawals.csv}\n"+text[j:])
	}},
	{"a value out of its range", "-9", func(t *testing.T, m takeBackModel) {
		replaceIn(t, m.base(), "policy_fee_monthly: 9.00", "policy_fee_monthly: -9.00")
	}},
	{"a key it does not know", "zz_unknown", func(t *testing.T, m takeBackModel) {
		writeFile(t, m.base(), gotFile(t, m.base())+"zz_unknown: 3\n")
	}},
	{"a missing file", "sc_to_come.csv", func(t *testing.T, m takeBackModel) {
		replaceIn(t, m.base(), "table: ul_sc_per_1000.csv", "table: sc_to_come.csv")
	}},
}

// base is the product's file, m.file or the one it is over.
func (m takeBackModel) base() string { return filepath.Join(m.td, "liability_assumptions_ul.yaml") }

func replaceIn(t *testing.T, path, was, is string) {
	t.Helper()
	text := gotFile(t, path)
	if !strings.Contains(text, was) {
		t.Fatalf("%s no longer has %q", filepath.Base(path), was)
	}
	writeFile(t, path, strings.Replace(text, was, is, 1))
}

// ACT-437: on a product that already has an error, a table its loader
// refuses is refused and put back, the page saying why, and a good one is
// saved, the page saying only what was wrong already. For a table the
// product reads, a new one, one of a sensitivity over it, and another one
// it is given with the save.
func TestTableOfAProductWithAnError(t *testing.T) {
	const key = "lapse.rates_by_policy_year"
	for _, e := range earlierErrors {
		for _, at := range []string{"its own", "new", "picked", "a sensitivity's", "a sensitivity's new"} {
			t.Run(e.name+"/"+at, func(t *testing.T) {
				t.Parallel()
				for _, bad := range []bool{true, false} {
					m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
					sens := strings.HasPrefix(at, "a sens")
					if sens {
						file = filepath.Join(m.td, "sens", "ul_loads.yaml")
						m.table = filepath.Join(m.td, "sens", "lapse_sens.csv")
						m.file = file
						writeFile(t, file, "format_version: 2\n\nextends: ../liability_assumptions_ul.yaml\nbasis_name: \"ul lapses\"\nlapse:\n  rates_by_policy_year: {from_table: lapse_sens.csv}\n")
						replaceIn(t, filepath.Join(m.td, "sensitivities.yaml"), "  - name: iul_loans\n", "  - name: ul_loads\n    lines:\n      ul: sens/ul_loads.yaml\n  - name: iul_loans\n")
						writeFile(t, m.table, goodLapse)
					}
					e.give(t, m)
					names := false
					if at == "new" || at == "picked" || at == "a sensitivity's new" {
						m.table = filepath.Join(filepath.Dir(m.table), "lapse_next.csv")
						names = true
					}
					existed := at != "new" && at != "a sensitivity's new"
					if at == "picked" {
						writeFile(t, m.table, goodLapse)
					}
					doc := gotFile(t, file)
					req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
					if sens {
						req.Extends, req.Overrides = m.base(), []string{key}
					}
					if names {
						req.Values[key] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "lapse_next.csv"}}}
					}
					year := "2"
					if bad {
						year = "2.5"
					}
					receipt := m.write([]string{"1", "0.09"}, []string{year, "0.06"})
					written := gotFile(t, m.table)
					req.Tables, req.Before = []string{receipt}, *m.before
					out := apiSaveDoc(t, m.s, req)
					raw, _ := json.Marshal(out["errors"])
					said := string(raw)
					undone := m.takeBack(receipt)
					now, err := os.ReadFile(m.table)
					if !bad {
						if out["saved"] != true || undone || string(now) != written || !strings.Contains(said, e.said) || strings.Contains(said, filepath.Base(m.table)) {
							t.Errorf("a good table: saved %v, taken back %v, said %s", out["saved"], undone, said)
						}
						continue
					}
					if out["saved"] != false || !undone || gotFile(t, file) != doc || !strings.Contains(said, filepath.Base(m.table)) {
						t.Errorf("a bad table: saved %v, taken back %v, said %s", out["saved"], undone, said)
					}
					if strings.Contains(said, os.TempDir()+string(filepath.Separator)+"actuarigo-table-check") {
						t.Errorf("a file of the check is named: %s", said)
					}
					if existed && string(now) != goodLapse || !existed && !os.IsNotExist(err) {
						t.Errorf("a bad table is left: %v\n%s", err, now)
					}
				}
			})
		}
	}
}

// A product with an error is never refused a table for a fault the table
// had before, nor when one of its faults is put right.
func TestTableNoWorseOnAProductWithAnError(t *testing.T) {
	for _, e := range earlierErrors {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			for name, c := range map[string]struct {
				csv  string
				rows [][]string
			}{
				"the same fault, a row up": {"policy_year,rate\n1,0.09\n2,0.08\n3.5,0.07\n", [][]string{{"1", "0.09"}, {"3.5", "0.07"}}},
				"one of two put right":     {"policy_year,rate\n1,0.09\n2.5,0.08\n3.5,0.07\n", [][]string{{"1", "0.09"}, {"2", "0.08"}, {"3.5", "0.07"}}},
				"put right":                {"policy_year,rate\n1,0.09\n2.5,0.08\n", [][]string{{"1", "0.09"}, {"2", "0.08"}}},
			} {
				m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", c.csv)
				e.give(t, m)
				req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
				receipt := m.write(c.rows...)
				req.Tables, req.Before = []string{receipt}, *m.before
				if out := apiSaveDoc(t, m.s, req); out["saved"] != true || m.takeBack(receipt) {
					t.Errorf("%s: %v", name, out)
				}
			}
		})
	}
}

// A save that ends before its document is written, on a product with an
// error: refused for something else, or stopped by the page. A bad table is
// put back, a good one stays.
func TestTakeBackOnAProductWithAnError(t *testing.T) {
	for _, e := range earlierErrors {
		t.Run(e.name, func(t *testing.T) {
			t.Parallel()
			for _, sent := range []bool{true, false} {
				for _, year := range []string{"2.5", "2"} {
					m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
					e.give(t, m)
					doc := gotFile(t, file)
					req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
					req.Values[loanCreditedKey] = nil // no collateral rate: refused
					req.TablesOnly = !sent
					receipt := m.write([]string{"1", "0.09"}, []string{year, "0.06"})
					written := gotFile(t, m.table)
					req.Tables, req.Before = []string{receipt}, *m.before
					if out := apiSaveDoc(t, m.s, req); out["saved"] != false || gotFile(t, file) != doc {
						t.Errorf("sent %v: %v", sent, out)
					}
					bad, want := year == "2.5", written
					if bad {
						want = goodLapse
					}
					if undone := m.takeBack(receipt); undone != bad || gotFile(t, m.table) != want {
						t.Errorf("sent %v, year %s: taken back %v, the table:\n%s", sent, year, undone, gotFile(t, m.table))
					}
				}
			}
		})
	}
}

// An asset class with an error, as a product: another table that does not
// load, a missing file, a value out of its range, a key it does not know.
func TestTableOfAnAssetClassWithAnError(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp) // Windows
	const good = "loan_age,value\n0,0\n1,0.02\n2,0.05\n"
	for name, earlier := range map[string]string{
		"another table":  "\nmaintenance: {from_table: other.csv}\n",
		"a missing file": "\ninvestment_expense: {from_table: to_come.csv}\n",
		"a value":        "\ninvestment_expense: -3\n",
		"a key":          "\nzz_unknown: 3\n",
	} {
		dir := t.TempDir()
		file, table := filepath.Join(dir, "class.yaml"), filepath.Join(dir, "cpr.csv")
		writeFile(t, file, "format_version: 2\nprepayment: {cpr: {from_table: cpr.csv}}"+earlier)
		writeFile(t, filepath.Join(dir, "other.csv"), "rating\nx\n")
		s, req := &Server{}, docReq{Kind: docAssetClass, Path: file}
		if s.saveCheck(req) == nil {
			t.Fatalf("%s: the class has no error", name)
		}
		for _, existed := range []bool{true, false} {
			for _, c := range []struct {
				text string
				bad  bool
			}{{strings.Replace(good, "0.02", "1.5", 1), true}, {strings.Replace(good, "0.02", "x", 1), true}, {strings.Replace(good, "0.02", "0.03", 1), false}} {
				writeFile(t, table, c.text)
				if v := s.checkTable(req, madeTable{path: table, text: []byte(c.text), existed: existed, was: []byte(good)}, nil); (v.own != nil) != c.bad || v.stops != nil {
					t.Errorf("%s, existed %v: %v for\n%s", name, existed, v, c.text)
				}
			}
		}
	}
	if left, _ := os.ReadDir(tmp); len(left) > 0 {
		t.Errorf("the check left %v in the temporary folder", left)
	}
}

// Every table each liability fixture reads: a bad one is found with no
// scenarios chosen (each), behind an unknown key and behind another table
// missing (some), and the table as it is never is.
func TestTableOwnErrorsOnEveryFixture(t *testing.T) {
	td := copyTree(t)
	// Two tables no fixture reads.
	for name, text := range map[string]string{
		"iul":  "indexed_universal_life:\n  coi: {guaranteed_table: ul_guaranteed_coi.csv}\n",
		"iswl": "interest_sensitive_whole_life:\n  surrender_charge_by_policy_year: ~\n  surrender_charge_per_1000: {table: ul_sc_per_1000.csv}\n",
	} {
		writeFile(t, filepath.Join(td, "liability_assumptions_"+name+"_more.yaml"), "format_version: 2\nextends: liability_assumptions_"+name+".yaml\n"+text)
	}
	files, _ := filepath.Glob(filepath.Join(td, "liability_assumptions*.yaml"))
	var tried atomic.Int32
	t.Cleanup(func() {
		if n := tried.Load(); n < 90 && !t.Failed() {
			t.Errorf("only %d cases tried", n)
		}
	})
	for _, file := range files {
		name := strings.TrimSuffix(filepath.Base(file), ".yaml")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			doc, _, _, err := yamlx.LoadMergedWith(file, tableDocOptions(docLiability))
			if err != nil {
				t.Skip(err) // a fixture of a sensitivity's keys alone
			}
			var refs []string
			eachText(doc, func(n *yamlx.Node) {
				if strings.HasSuffix(n.Str, ".csv") && !slices.Contains(refs, n.Str) {
					refs = append(refs, n.Str)
				}
			})
			text := gotFile(t, file)
			req := docReq{Kind: docLiability, Path: filepath.Join(td, "case_"+name+".yaml")}
			for i, ref := range refs {
				table := resolve(td, ref)
				good, err := os.ReadFile(table)
				if err != nil {
					continue
				}
				cut := strings.TrimRight(string(good), "\n")
				m := madeTable{path: table, text: []byte(cut[:strings.LastIndex(cut, ",")+1] + "x\n"), existed: true, was: good}
				earlier := map[string]string{"no scenarios chosen": text}
				if i == 0 {
					earlier["an unknown key"] = text + "\nzz_unknown: 3\n"
				}
				if o := refs[(i+1)%len(refs)]; i%2 == 0 && o != ref && strings.Contains(text, o) {
					earlier[o+" missing"] = strings.ReplaceAll(text, o, "to_come.csv")
				}
				for why, with := range earlier {
					writeFile(t, req.Path, with)
					s := &Server{}
					if s.checkTable(req, m, nil).own == nil {
						t.Errorf("%s: a bad %s is not found", why, ref)
					}
					if v := s.checkTable(req, madeTable{path: table, text: good}, nil); v.own != nil || v.stops != nil {
						t.Errorf("%s: a good %s: %v", why, ref, v)
					}
					tried.Add(1)
				}
			}
		})
	}
}
