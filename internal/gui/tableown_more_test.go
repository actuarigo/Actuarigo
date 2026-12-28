package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
)

const ratesKey = "lapse.rates_by_policy_year"

func fromTable(name string) any {
	return []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": name}}}
}

func inJSON(v any) string { raw, _ := json.Marshal(v); return string(raw) }

// An existing table picked with the save and edited to a bad value, the save
// refused for another field, or stopped by the page: the file on disk does
// not name the table. It is put back and the page told why; a good one stays.
func TestPickedTableOfASaveNotWritten(t *testing.T) {
	for _, c := range []struct {
		name   string
		values map[string]any
		only   bool
	}{
		{"no collateral rate", map[string]any{loanCreditedKey: nil}, false},
		{"a blank rule", map[string]any{"premium.type": "fixed_pct", "premium.pct_by_policy_year": []any{
			map[string]any{"when": map[string]any{"sex": "male"}, "value": []any{0.05}}, map[string]any{"when": map[string]any{}, "value": nil}}}, false},
		{"stopped by the page", nil, true},
	} {
		for _, earlier := range []string{"", "no scenarios chosen", "a missing file"} {
			if c.name == "a blank rule" && earlier != "" {
				continue // an unfinished product keeps a blank rule
			}
			t.Run(c.name+"/"+earlier, func(t *testing.T) {
				t.Parallel()
				for _, year := range []string{"2.5", "2"} {
					m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
					for _, e := range earlierErrors {
						if e.name == earlier {
							e.give(t, m)
						}
					}
					m.table = filepath.Join(m.td, "lapse_next.csv")
					writeFile(t, m.table, goodLapse)
					doc := gotFile(t, file)
					req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
					req.Values[ratesKey], req.TablesOnly = fromTable("lapse_next.csv"), c.only
					for k, v := range c.values {
						req.Values[k] = v
					}
					receipt := m.write([]string{"1", "0.09"}, []string{year, "0.06"})
					written := gotFile(t, m.table)
					req.Tables, req.Before = []string{receipt}, *m.before
					out := apiSaveDoc(t, m.s, req)
					bad, want := year == "2.5", written
					if bad {
						want = goodLapse
					}
					if why := inJSON(out["table_errors"]); out["saved"] != false || gotFile(t, file) != doc || bad != strings.Contains(why, "2.5") {
						t.Errorf("year %s: %v", year, out)
					}
					if undone := m.takeBack(receipt); undone != bad || gotFile(t, m.table) != want {
						t.Errorf("year %s: taken back %v, the table:\n%s", year, undone, gotFile(t, m.table))
					}
				}
			})
		}
	}
}

// A document that cannot be read past its error: a bad table is still found
// where the document alone tells it, and for a good one the answer says that
// it was not checked, and why; it is never refused.
func TestTableThatCannotBeChecked(t *testing.T) {
	for _, year := range []string{"2.5", "2"} {
		m, _ := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		m.file, m.table = filepath.Join(m.td, "sens", "ul_x.yaml"), filepath.Join(m.td, "sens", "lapse_sens.csv")
		writeFile(t, m.file, "format_version: 2\n\nextends: ../gone.yaml\nbasis_name: \"x\"\nlapse:\n  rates_by_policy_year: {from_table: lapse_sens.csv}\n")
		writeFile(t, m.table, goodLapse)
		receipt := m.write([]string{"1", "0.09"}, []string{year, "0.06"})
		out := apiSaveDoc(t, m.s, docReq{Kind: docLiability, Path: m.file, Product: "ul", Extends: filepath.Join(m.td, "gone.yaml"), Overrides: []string{ratesKey, "basis_name"},
			Values: map[string]any{"basis_name": "x", ratesKey: fromTable("lapse_sens.csv")}, Tables: []string{receipt}, Before: *m.before})
		bad := year == "2.5"
		if undone := m.takeBack(receipt); undone != bad || out["saved"] != !bad || !bad && !strings.Contains(inJSON(out["tables_unchecked"]), "gone.yaml") {
			t.Errorf("year %s: taken back %v, %v", year, undone, out)
		}
	}
	// Two keys that cannot both be given, said by no whole key.
	td := copyTree(t)
	file, table := filepath.Join(td, "both.yaml"), filepath.Join(td, "ul_sc_per_1000.csv")
	writeFile(t, file, "format_version: 2\nextends: liability_assumptions_iswl.yaml\ninterest_sensitive_whole_life:\n  surrender_charge_per_1000: {table: ul_sc_per_1000.csv}\n")
	text := []byte(gotFile(t, table))
	v := (&Server{}).checkTable(docReq{Kind: docLiability, Path: file, Product: "iswl"}, madeTable{path: table, text: text, existed: true, was: text}, nil)
	if v.own != nil || v.stops != nil {
		t.Errorf("two keys that cannot both be given: %+v", v)
	}
	// One that loads but for what its product needs is read: nothing to say.
	m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
	ul := gotFile(t, file)
	i, j := strings.Index(ul, "  coi:\n"), strings.Index(ul, "  nar_discount_rate")
	writeFile(t, file, ul[:i]+ul[j:])
	if v := m.s.checkTable(docReq{Kind: docLiability, Path: file, Product: "ul"}, madeTable{path: m.table, text: []byte(goodLapse), existed: true, was: []byte(goodLapse)}, nil); v.own != nil || v.stops != nil {
		t.Errorf("a product with a charge to come: %+v", v)
	}
}

// Two tables in one save, one bad: the good one that was there stays saved,
// also with no earlier error; a good new one, which nothing names yet, is
// removed (the page keeps its cells and writes it again at the next save).
func TestTwoTablesInOneSave(t *testing.T) {
	const persist = "universal_life.premium_persistency_by_policy_year"
	for _, scenarios := range []bool{true, false} {
		for _, existed := range []bool{true, false} {
			m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
			if !scenarios {
				earlierErrors[0].give(t, m)
			}
			good := filepath.Join(m.td, "persist.csv")
			const was = "policy_year,rate\n1,1\n2,0.9\n"
			req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
			if existed {
				writeFile(t, good, was)
				text := gotFile(t, file)
				i, j := strings.Index(text, "  premium_persistency_by_policy_year:"), strings.Index(text, "  premium_stop_age")
				writeFile(t, file, text[:i]+"  premium_persistency_by_policy_year: {from_table: persist.csv}\n"+text[j:])
				req = reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
			} else {
				req.Values[persist] = fromTable("persist.csv")
			}
			bad := m.write([]string{"1", "0.09"}, []string{"2.5", "0.06"})
			before := *m.before
			lapse := m.table
			m.table = good
			other := m.write([]string{"1", "1"}, []string{"2", "0.8"})
			req.Tables, req.Before = []string{bad, other}, before
			out := apiSaveDoc(t, m.s, req)
			if said := inJSON(out["errors"]); out["saved"] != false || !strings.Contains(said, "lapse.csv") || strings.Contains(said, "persist.csv") {
				t.Errorf("scenarios %v, existed %v: %v", scenarios, existed, out)
			}
			undoneBad, undoneGood := m.takeBack(bad), m.takeBack(other)
			if !undoneBad || gotFile(t, lapse) != goodLapse {
				t.Errorf("scenarios %v, existed %v: the bad table is left", scenarios, existed)
			}
			if _, err := os.Stat(good); undoneGood == existed || (err == nil) != existed || existed && !strings.Contains(gotFile(t, good), "0.8") {
				t.Errorf("scenarios %v, existed %v: the good table taken back %v, %v", scenarios, existed, undoneGood, err)
			}
		}
	}
}

// A table with a fault of its own, picked or first copied by a sensitivity
// with an edit that puts one fault right or leaves it: saved, as the edit is
// not what is wrong.
func TestTableThatWasBadAlready(t *testing.T) {
	const bad = "policy_year,rate\n1,0.09\n2.5,0.08\n3.5,0.07\n"
	m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
	m.table = filepath.Join(m.td, "lapse_next.csv")
	writeFile(t, m.table, bad)
	req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
	req.Values[ratesKey] = fromTable("lapse_next.csv")
	receipt := m.write([]string{"1", "0.09"}, []string{"2", "0.08"}, []string{"3.5", "0.07"})
	req.Tables, req.Before = []string{receipt}, *m.before
	if out := apiSaveDoc(t, m.s, req); out["saved"] != true || m.takeBack(receipt) {
		t.Errorf("picked, one fault put right: %v", out)
	}
	for _, c := range []struct {
		rate  string
		saved bool
	}{{"0.10", true}, {"1.5", false}} {
		m, _ := newTakeBackModel(t, "liability_assumptions_ul.yaml", "policy_year,rate\n1,0.09\n2,1.7\n")
		m.file = filepath.Join(m.td, "sens", "ul_x.yaml")
		writeFile(t, m.file, "format_version: 2\n\nextends: ../liability_assumptions_ul.yaml\nbasis_name: \"x\"\n")
		req := reqFrom(apiGetDoc(t, m.s, docLiability, m.file, "ul"), "ul")
		req.Tables, req.Before = nil, m.s.checkFirst(docReq{Kind: docLiability, Path: m.file, Product: "ul"})
		out := apiPost(t, m.s.tableWrite, tableWriteReq{Path: m.table, Key: ratesKey, Header: []string{"policy_year", "rate"}, Rows: [][]string{{"1", c.rate}, {"2", "1.7"}}, ForSensitivity: m.file})
		receipt := out["made"].(string)
		req.Values[ratesKey] = fromTable(out["rel"].(string))
		req.Overrides, req.Tables = append(req.Overrides, ratesKey), []string{receipt}
		if got := apiSaveDoc(t, m.s, req); got["saved"] != c.saved || m.takeBack(receipt) == c.saved {
			t.Errorf("a sensitivity's first copy, its first rate %s: %v", c.rate, got)
		}
	}
}

// A sensitivity's file over a portfolio is checked as the model's, over the
// portfolio and on its holdings: a table it reads, behind an unknown key.
func TestTableOfAPortfolioStressWithAnError(t *testing.T) {
	s, dir := almModel(t)
	file, table := filepath.Join(dir, "sens", "pf.yaml"), filepath.Join(dir, "sens", "default_rates.csv")
	writeFile(t, file, "format_version: 3\nextends: ../assets/portfolio_assumptions.yaml\ndefaults:\n  rate: {from_table: default_rates.csv}\nzz_unknown: 3\n")
	writeFile(t, filepath.Join(dir, "sensitivities.yaml"), "sensitivities:\n  - name: defaults\n    portfolios: {starter: sens/pf.yaml}\n")
	rf, _ := runner.LoadRunFile(s.prefs.RunFile)
	rf.Sensitivities = "sensitivities.yaml"
	runner.SaveRunFile(s.prefs.RunFile, rf)
	const good = "rating,value\nAAA,0.001\nAA,0.001\nA,0.002\nBBB,0.003\nBB,0.01\n"
	for rate, bad := range map[string]bool{"0.004": false, "7": true, "x": true} {
		text := strings.Replace(good, "\nA,0.002", "\nA,"+rate, 1)
		writeFile(t, table, text)
		req := docReq{Kind: docPortfolioStress, Path: file}
		if err := s.saveCheck(req); err == nil || !strings.Contains(err.Error(), "zz_unknown") && !strings.Contains(err.Error(), "default_rates") {
			t.Fatalf("the file's error: %v", err)
		}
		v := s.checkTable(req, madeTable{path: table, text: []byte(text), existed: true, was: []byte(good)}, nil)
		if (v.own != nil) != bad || v.stops != nil {
			t.Errorf("a rate of %s: %+v", rate, v)
		}
	}
	// The check stands in for the model's file: the sensitivity that names it.
	if err := s.checkPortfolioOverride(file, file); err == nil || !strings.Contains(err.Error(), "starter") {
		t.Errorf("not checked over its portfolio: %v", err)
	}
}

// A portfolio's own file, as the model's portfolio reads it.
func TestTableOfAPortfolioWithAnError(t *testing.T) {
	s, dir := almModel(t)
	file, table := filepath.Join(dir, "assets", "portfolio_assumptions.yaml"), filepath.Join(dir, "assets", "tiers.csv")
	const good = "rating,value\nAAA,1\nAA,2\nA,3\nBBB,4\nBB,5\n"
	for _, earlier := range []string{"zz_unknown: 3\n", ""} { // (none: the other error is the table's alone)
		writeFile(t, file, "format_version: 3\nratings: {scheme: letters}\ndefaults: {method: par_decrement}\nsale_priority: {from_table: tiers.csv}\n"+earlier)
		for tier, bad := range map[string]bool{"6": false, "x": true} {
			text := strings.Replace(good, "\nA,3", "\nA,"+tier, 1)
			writeFile(t, table, text)
			v := s.checkTable(docReq{Kind: docPortfolio, Path: file}, madeTable{path: table, text: []byte(text), existed: true, was: []byte(good)}, nil)
			if (v.own != nil) != bad || v.stops != nil || bad && !strings.Contains(v.own.Error(), "ortfolio starter") {
				t.Errorf("%q, a tier of %s: %+v", earlier, tier, v)
			}
		}
	}
}

// Paths as Windows writes them: either slash, any case.
func TestTableCheckPaths(t *testing.T) {
	const doc, table = `C:\Users\RUNNER~1\Temp\actuarigo-table-check-1\ul.yaml`, "C:/Users/RUNNER~1/Temp/actuarigo-table-check-1/actuarigo_table_check.csv"
	if got := afterFile(`C:/Users/Runner~1/Temp/actuarigo-table-check-1/ul.yaml: line 3: bad`, doc); got != "line 3: bad" {
		t.Error(got)
	}
	l := `lapse C:\Users\RUNNER~1\Temp\actuarigo-table-check-1\actuarigo_table_check.csv line 3: bad`
	if !errorNamesFile(l, table) || errorNamesFile(`lapse C:\m\rates.csv line 3: bad`, table) {
		t.Error("the table's error is not told by its path")
	}
	if got := replacePath(l, table, "tables/rates.csv"); got != "lapse tables/rates.csv line 3: bad" {
		t.Error(got)
	}
}

// The folders of checks that never ended are removed a day later, and only
// those.
func TestSweepTableChecks(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	t.Setenv("TMP", tmp) // Windows
	for _, n := range []string{tableCheckFolder + "1", "another"} {
		writeFile(t, filepath.Join(tmp, n, tableCheckFile), "x")
	}
	for _, c := range []struct {
		after time.Duration
		left  int
	}{{time.Hour, 2}, {25 * time.Hour, 1}} {
		sweepTableChecks(time.Now().Add(c.after))
		if left, _ := os.ReadDir(tmp); len(left) != c.left {
			t.Errorf("%v later: %v", c.after, left)
		}
	}
}

func apiPost(t *testing.T, do func(*http.Request) (any, error), body any) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	handle(do)(rec, httptest.NewRequest("POST", "/", bytes.NewReader(raw)))
	var out map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("%s", rec.Body.String())
	}
	return out
}

// The document cannot be read past its error: a picked table that was wrong
// already and is partly put right is saved, with the note, never put back.
func TestPickedTableThatCannotBeChecked(t *testing.T) {
	const bad = "policy_year,rate\n1,0.09\n2.5,0.08\n3.5,0.07\n"
	m, _ := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
	m.file, m.table = filepath.Join(m.td, "sens", "ul_x.yaml"), filepath.Join(m.td, "sens", "lapse_next.csv")
	writeFile(t, m.file, "format_version: 2\n\nextends: ../gone.yaml\nbasis_name: \"x\"\n")
	writeFile(t, m.table, bad)
	receipt := m.write([]string{"1", "0.09"}, []string{"2", "0.08"}, []string{"3.5", "0.07"})
	written := gotFile(t, m.table)
	out := apiSaveDoc(t, m.s, docReq{Kind: docLiability, Path: m.file, Product: "ul", Extends: filepath.Join(m.td, "gone.yaml"), Overrides: []string{ratesKey, "basis_name"},
		Values: map[string]any{"basis_name": "x", ratesKey: fromTable("lapse_next.csv")}, Tables: []string{receipt}, Before: *m.before})
	if undone := m.takeBack(receipt); out["saved"] != true || undone || gotFile(t, m.table) != written || !strings.Contains(inJSON(out["tables_unchecked"]), "gone.yaml") {
		t.Errorf("taken back %v, %v", undone, out)
	}
}

// A line's records refuse the product (a guarantee's end read from an in-force
// column that is not a number), finished or not. A table that was there is not
// blamed for it; whether a new one is cannot be told, and the page says so.
// (A table's own values are refused by its loader, and a policy with no row in
// it reads a blank: no table was found that only the records refuse.)
func TestTableBesideWhatTheRecordsRefuse(t *testing.T) {
	for earlier, more := range map[string]string{"none": "", "a key it does not know": "zz_unknown: 3\n", "a block it does not use": "maturity_age: 100\n"} {
		for _, existed := range []bool{true, false} {
			m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
			text := gotFile(t, filepath.Join(m.td, "liability_assumptions_ulsg.yaml"))
			text = lapseBlock.ReplaceAllString(strings.Replace(text, "to_age: 100", "to_age: {from_inforce: sg_end}", 1), "lapse:\n  rates_by_policy_year: {from_table: lapse.csv}\n")
			writeFile(t, file, text+more)
			layout := filepath.Join(m.td, "inforce", "actuarigo_ul.yaml")
			writeFile(t, layout, gotFile(t, layout)+"\nattributes:\n  sg_end: {column: sex}\n")
			if !existed {
				os.Remove(m.table)
			}
			req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
			req.Line, req.Before = "ul", m.s.checkFirst(docReq{Kind: docLiability, Path: file, Product: "ul", Line: "ul"})
			receipt := m.write([]string{"1", "0.09"}, []string{"2", "0.06"})
			req.Tables = []string{receipt}
			out := apiSaveDoc(t, m.s, req)
			if note := inJSON(out["tables_unchecked"]); out["saved"] != true || m.takeBack(receipt) || !existed != strings.Contains(note, "sg_end") {
				t.Errorf("%s, existed %v: %v", earlier, existed, out)
			}
		}
	}
}

// The loads are counted over a whole save, and a save that has none left says
// that its table was not checked: saved, never refused or put back, also one
// picked that was wrong already.
func TestTableLoadsOfASave(t *testing.T) {
	for _, c := range []struct {
		name   string
		max    int
		picked bool
		told   bool
	}{{"the program's limit", maxTableLoads, false, true}, {"few", 4, false, false}, {"none", 0, false, false}, {"few, picked", 2, true, false}} {
		m, file := newTakeBackModel(t, "liability_assumptions_iul.yaml", goodLapse)
		text := gotFile(t, file)
		text = strings.Replace(strings.Replace(text, "policy_fee_monthly:", "policy_fee_monthly: -9 #", 1), "table: ul_coi_select_ultimate.csv", "table: gone.csv", 1) + "zz_unknown: 3\n"
		if c.picked { // the table's error is among the others
			text = gotFile(t, file) + "zz_unknown: 3\n"
		}
		writeFile(t, file, text)
		earlierErrors[0].give(t, m)
		m.product = "iul"
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "iul"), "iul")
		rows := [][]string{{"1", "0.09"}, {"2", "0.06"}}
		if c.picked {
			m.table = filepath.Join(m.td, "lapse_next.csv")
			writeFile(t, m.table, "policy_year,rate\n1,0.09\n2.5,0.08\n3.5,0.07\n")
			req.Values[ratesKey] = fromTable("lapse_next.csv")
			rows = append(rows, []string{"3.5", "0.07"})
		}
		receipt := m.write(rows...)
		written := gotFile(t, m.table)
		req.Tables, req.Before, req.loads = []string{receipt}, *m.before, &tableLoads{max: c.max}
		out := m.s.saveCounted(req)
		t.Logf("%s: %d loads, unchecked %.200s", c.name, req.loads.n, inJSON(out["tables_unchecked"]))
		if out["saved"] != true || m.takeBack(receipt) || gotFile(t, m.table) != written || (out["tables_unchecked"] == nil) != c.told || req.loads.n > c.max || !c.told && req.loads.n != c.max {
			t.Errorf("%s: %d loads, %v", c.name, req.loads.n, out)
		}
	}
}
