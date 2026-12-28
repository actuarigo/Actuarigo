package gui

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// takeBackModel is newK40's model with file's lapse rates read from
// lapse.csv, and its write and take-back as the page makes them.
type takeBackModel struct {
	*k40
	table         string
	file, product string  // the document that names it
	before        *string // the receipt of its check before the last write
}

var lapseBlock = regexp.MustCompile(`(?m)^lapse:\n(?:[ #].*\n)*`)

func newTakeBackModel(t *testing.T, file, csv string) (takeBackModel, string) {
	t.Helper()
	k := newK40(t)
	p := filepath.Join(k.td, file)
	text := gotFile(t, p)
	const block = "lapse:\n  rates_by_policy_year: {from_table: lapse.csv}\n"
	switch len(lapseBlock.FindAllString(text, -1)) {
	case 0: // its base's
		text += block
	default:
		text = lapseBlock.ReplaceAllString(text, block)
	}
	writeFile(t, p, text)
	product := "ul"
	if strings.Contains(file, "endowment") {
		product = "endowment"
	}
	m := takeBackModel{k, filepath.Join(k.td, "lapse.csv"), p, product, new(string)}
	writeFile(t, m.table, csv)
	return m, p
}

func gotFile(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

// write checks the document and writes rows to the table, as the page does,
// and gives the table's receipt.
func (m takeBackModel) write(rows ...[]string) string {
	m.t.Helper()
	ask, _ := json.Marshal(docReq{Kind: docLiability, Path: m.file, Product: m.product, Values: map[string]any{}, Check: true})
	first := httptest.NewRecorder()
	handle(m.s.previewDoc)(first, httptest.NewRequest("POST", "/api/doc/preview", bytes.NewReader(ask)))
	var checked struct{ Before string }
	if first.Code != 200 || json.Unmarshal(first.Body.Bytes(), &checked) != nil || checked.Before == "" {
		m.t.Fatalf("check: %s", first.Body.String())
	}
	*m.before = checked.Before
	body, _ := json.Marshal(tableWriteReq{Path: m.table, Key: "lapse.rates_by_policy_year", Header: []string{"policy_year", "rate"}, Rows: rows})
	rec := httptest.NewRecorder()
	handle(m.s.tableWrite)(rec, httptest.NewRequest("POST", "/api/table/write", bytes.NewReader(body)))
	var out map[string]any
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil || out["made"] == nil {
		m.t.Fatalf("write: %s", rec.Body.String())
	}
	return out["made"].(string)
}

// takeBack takes the table back, and reports whether it did.
func (m takeBackModel) takeBack(receipt string) bool {
	m.t.Helper()
	body, _ := json.Marshal(map[string][]string{"made": {receipt}})
	rec := httptest.NewRecorder()
	handle(m.s.tableTakeBack)(rec, httptest.NewRequest("POST", "/api/table/take-back", bytes.NewReader(body)))
	var out struct{ Undone []string }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		m.t.Fatalf("take back: %s", rec.Body.String())
	}
	return slices.Contains(out.Undone, receipt)
}

const goodLapse = "policy_year,rate\n1,0.09\n2,0.08\n3,0.07\n"

// A save refused before its document is written (a loan collateral rate
// left blank, a rule left blank, a rate where only a table loads) with a
// table that keeps the document from loading: the table is put back. With a
// good table it stays saved.
func TestTakeBackOnEveryEarlyRefusal(t *testing.T) {
	for _, c := range []struct {
		name, file, product string
		values              map[string]any
		said                string
	}{
		{"no collateral rate", "liability_assumptions_ul.yaml", "ul", map[string]any{loanCreditedKey: nil}, "ollateral"},
		{"a blank rule", "liability_assumptions_ul.yaml", "ul", map[string]any{"premium.type": "fixed_pct", "premium.pct_by_policy_year": []any{
			map[string]any{"when": map[string]any{"sex": "male"}, "value": []any{0.05}}, map[string]any{"when": map[string]any{}, "value": nil}}}, "has no value"},
		{"a rate for a table", "bonus_endowment_uk.yaml", "endowment", map[string]any{bonusCVKey: flatRule(0.05)}, "table file"},
	} {
		for _, bad := range []bool{true, false} {
			m, p := newTakeBackModel(t, c.file, goodLapse)
			doc := gotFile(t, p)
			req := reqFrom(apiGetDoc(t, m.s, docLiability, p, c.product), c.product)
			for k, v := range c.values {
				req.Values[k] = v
			}
			rate := "0.06"
			if bad {
				rate = "1.5"
			}
			receipt := m.write([]string{"1", "0.09"}, []string{"2", rate}, []string{"3", "0.07"})
			written := gotFile(t, m.table)
			req.Tables, req.Before = []string{receipt}, *m.before
			out := apiSaveDoc(t, m.s, req)
			if said, _ := json.Marshal(out["errors"]); out["saved"] != false || !strings.Contains(string(said), c.said) || gotFile(t, p) != doc {
				t.Errorf("%s: saved %v, said %s", c.name, out["saved"], said)
			}
			want := written
			if bad {
				want = goodLapse
			}
			if undone := m.takeBack(receipt); undone != bad || gotFile(t, m.table) != want {
				t.Errorf("%s, the table bad %v: undone %v, the table:\n%s", c.name, bad, undone, gotFile(t, m.table))
			}
		}
	}
}

// A table that was bad before: a row taken out above the bad one moves the
// same error up a line, and one of two bad rows put right shows the next.
// Neither save is refused. Another bad row is.
func TestTakeBackLeavesATableNoWorse(t *testing.T) {
	const p = "liability_assumptions_ul.yaml"
	row := func(year, rate string) []string { return []string{year, rate} }
	for _, c := range []struct {
		name, csv string
		rows      [][]string
		refused   bool
	}{
		{"a row above removed", "policy_year,rate\n1,0.09\n2,0.08\n3.5,0.07\n", [][]string{row("1", "0.09"), row("3.5", "0.07")}, false},
		{"one of two put right", "policy_year,rate\n1,0.09\n2.5,0.08\n3.5,0.07\n", [][]string{row("1", "0.09"), row("2", "0.08"), row("3.5", "0.07")}, false},
		{"the bad one put right", "policy_year,rate\n1,0.09\n2.5,0.08\n", [][]string{row("1", "0.09"), row("2", "0.08")}, false},
		{"a good table made bad", goodLapse, [][]string{row("1", "0.09"), row("2.5", "0.08")}, true},
	} {
		m, file := newTakeBackModel(t, p, c.csv)
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		receipt := m.write(c.rows...)
		req.Tables, req.Before = []string{receipt}, *m.before
		out := apiSaveDoc(t, m.s, req)
		if out["saved"] != !c.refused {
			t.Errorf("%s: %v", c.name, out)
		}
		if c.refused && (!m.takeBack(receipt) || gotFile(t, m.table) != c.csv) {
			t.Errorf("%s: the table is not as it was:\n%s", c.name, gotFile(t, m.table))
		}
		if !c.refused && m.takeBack(receipt) {
			t.Errorf("%s: a saved table was taken back", c.name)
		}
	}
}

// A save the page stopped before its document was sent (new sales refused):
// its tables are judged alone, and nothing is written.
func TestTakeBackOfASaveNotSent(t *testing.T) {
	for _, bad := range []bool{true, false} {
		m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		doc, rate := gotFile(t, file), "0.06"
		if bad {
			rate = "1.5"
		}
		receipt := m.write([]string{"1", "0.09"}, []string{"2", rate})
		written := gotFile(t, m.table)
		out := apiSaveDoc(t, m.s, docReq{Kind: docLiability, Path: file, Product: "ul", Values: map[string]any{}, Tables: []string{receipt}, Before: *m.before, TablesOnly: true})
		if out["saved"] != false || gotFile(t, file) != doc || gotFile(t, m.table) != written {
			t.Errorf("judging the tables wrote a file: %v", out)
		}
		want := written
		if bad {
			want = goodLapse
		}
		if undone := m.takeBack(receipt); undone != bad || gotFile(t, m.table) != want {
			t.Errorf("the table bad %v: undone %v, the table:\n%s", bad, undone, gotFile(t, m.table))
		}
	}
}

// A new table its loader refuses is not saved, nor the product that would
// name it: both were written, the page said "Saved", and the product did not
// load. A good one is saved with the product.
func TestNewTableTheLoaderRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		rows [][]string
		said string // "" for one that is saved
	}{
		{"year 0", [][]string{{"0", "0.09"}, {"1", "0.05"}}, "is not a policy year"},
		{"year 1.5", [][]string{{"1", "0.09"}, {"1.5", "0.05"}}, "is not a policy year"},
		{"year -2", [][]string{{"-2", "0.09"}, {"1", "0.05"}}, "is not a policy year"},
		{"a year missing", [][]string{{"1", "0.09"}, {"3", "0.05"}}, "policy_year 2 is missing"},
		{"a rate out of its range", [][]string{{"1", "0.09"}, {"2", "1.5"}}, "1.5"},
		{"good", [][]string{{"1", "0.09"}, {"2", "0.05"}}, ""},
	} {
		m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		m.table = filepath.Join(m.td, "lapse_new.csv")
		doc := gotFile(t, file)
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		req.Values["lapse.rates_by_policy_year"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "lapse_new.csv"}}}
		receipt := m.write(c.rows...)
		req.Tables, req.Before = []string{receipt}, *m.before
		out := apiSaveDoc(t, m.s, req)
		said, _ := json.Marshal(out["errors"])
		undone := m.takeBack(receipt)
		_, err := os.Stat(m.table)
		refused := c.said != ""
		if out["saved"] == refused || undone != refused || os.IsNotExist(err) != refused || (gotFile(t, file) == doc) != refused || !strings.Contains(string(said), c.said) {
			t.Errorf("%s: saved %v, taken back %v, the table there %v, said %s", c.name, out["saved"], undone, err == nil, said)
		}
	}
}

// An unfinished product (its surrender charge table not there yet) still
// saves with a new table, only the missing file listed. A bad new table is
// refused, though the loader stops at the missing file (ACT-437).
func TestNewTableOfAnUnfinishedProduct(t *testing.T) {
	for _, last := range []string{"2", "3"} { // good; year 2 missing
		m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		m.table = filepath.Join(m.td, "lapse_new.csv")
		text := gotFile(t, file)
		unfinished := strings.Replace(text, "table: ul_sc_per_1000.csv", "table: sc_to_come.csv", 1)
		if unfinished == text {
			t.Fatal("the fixture's surrender charge table moved")
		}
		writeFile(t, file, unfinished)
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		req.Values["lapse.rates_by_policy_year"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "lapse_new.csv"}}}
		receipt := m.write([]string{"1", "0.09"}, []string{last, "0.05"})
		req.Tables, req.Before = []string{receipt}, *m.before
		out := apiSaveDoc(t, m.s, req)
		said, _ := json.Marshal(out["errors"])
		about := map[bool]string{true: "sc_to_come.csv", false: "lapse_new.csv"}
		good := last == "2"
		if out["saved"] != good || out["ok"] != false || !strings.Contains(string(said), about[good]) || strings.Contains(string(said), about[!good]) {
			t.Errorf("years 1 and %s: saved %v, said %s", last, out["saved"], said)
		}
		undone := m.takeBack(receipt)
		if _, err := os.Stat(m.table); undone == good || os.IsNotExist(err) == good || (gotFile(t, file) != unfinished) != good {
			t.Errorf("years 1 and %s: taken back %v, the table: %v", last, undone, err)
		}
	}
}

func TestErrorNamesFile(t *testing.T) {
	const path = "/m/model/a/rates.csv"
	for text, want := range map[string]bool{
		"lapse a/rates.csv line 2: bad":          true,
		"rates.csv: bad":                         true,
		"lapse /m/model/a/rates.csv: bad":        true,
		"lapse ../a/rates.csv (plan T10): bad":   true,
		"no such column in rates.csv.":           true,
		"lapse A/Rates.CSV line 2: bad":          true, // as typed in the file, on a disk that ignores case
		`lapse a\rates.csv: bad`:                 true,
		"lapse a/lapse_rates.csv line 2: bad":    false,
		"lapse b/rates.csv line 2: bad":          false,
		"lapse /m/other/a/rates.csv line 2: bad": false,
		"lapse a/rates.csv.bak: bad":             false,
		"rates.csv.bak, then a/rates.csv: bad":   true,
		"no file named":                          false,
	} {
		if got := errorNamesFile(text, path); got != want {
			t.Errorf("%q: %v", text, got)
		}
	}
	if !errorNamesFile("lapse my tables/rates.csv line 2", `C:\m\my tables\rates.csv`) {
		t.Error("a folder with a space in its name")
	}
}

// Only an error the save adds counts: one the document had already, about a
// file of the same name, does not refuse a good new table.
func TestNewTableRefusedOnAddedErrorsOnly(t *testing.T) {
	s := &Server{}
	s.tableSaves.made().put("r", madeTable{path: "/m/a/rates.csv"})
	req, e := docReq{Tables: []string{"r"}}, errors.New
	old, other := e("mortality rates.csv line 4: bad"), e("premium: bad")
	s.tableSaves.checked().put("old", checkedDoc{old})
	s.tableSaves.checked().put("other", checkedDoc{other})
	req.Before = "old"
	if s.newTableRefused(req, old, errors.Join(old, other)) {
		t.Error("refused for an error it had before")
	}
	req.Before = "other"
	if !s.newTableRefused(req, other, errors.Join(other, e("lapse a/rates.csv line 2: bad"))) {
		t.Error("an added error naming the table did not refuse it")
	}
}

// diskWatch is the disk with its writes noted and a removal that can fail.
type diskWatch struct {
	Files
	wrote  []string
	remove error
}

func (d *diskWatch) Write(path string, data []byte) error {
	d.wrote = append(d.wrote, path)
	return d.Files.Write(path, data)
}

func (d *diskWatch) Remove(path string) error {
	if d.remove != nil {
		return d.remove
	}
	return d.Files.Remove(path)
}

func watchDisk(t *testing.T) *diskWatch {
	was := disk
	d := &diskWatch{Files: was}
	disk = d
	t.Cleanup(func() { disk = was })
	return d
}

// A save, refused or not, asks its questions without writing the table: a
// run started meanwhile, another tab or a loader that panics never meets the
// earlier text there.
func TestSaveNeverWritesTheTableToCheckIt(t *testing.T) {
	d := watchDisk(t)
	for _, rate := range []string{"0.06", "1.5"} {
		m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		receipt := m.write([]string{"1", "0.09"}, []string{"2", rate})
		req.Tables, req.Before = []string{receipt}, *m.before
		d.wrote = nil
		if out := apiSaveDoc(t, m.s, req); out["saved"] != (rate == "0.06") {
			t.Errorf("a rate of %s: %v", rate, out)
		}
		m.s.judgeTables(req)
		for _, p := range d.wrote {
			if p == m.table {
				t.Errorf("a rate of %s: the save wrote the table to check it", rate)
			}
		}
	}
}

// A refused save's new file that could not be removed is still that save's:
// the next one is refused as the first was, and removes it.
func TestNewTableRefusedAgainAfterAFailedTakeBack(t *testing.T) {
	d := watchDisk(t)
	m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
	m.table = filepath.Join(m.td, "lapse_new.csv")
	doc := gotFile(t, file)
	for i, fails := range []error{errors.New("the disk says no"), nil} {
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		req.Values["lapse.rates_by_policy_year"] = []any{map[string]any{"when": map[string]any{}, "raw": map[string]any{"from_table": "lapse_new.csv"}}}
		receipt := m.write([]string{"1", "0.09"}, []string{"3", "0.05"})
		req.Tables, req.Before = []string{receipt}, *m.before
		if out := apiSaveDoc(t, m.s, req); out["saved"] != false || gotFile(t, file) != doc {
			t.Errorf("save %d: %v", i+1, out)
		}
		d.remove = fails
		undone := m.takeBack(receipt)
		d.remove = nil
		if _, err := os.Stat(m.table); undone != (fails == nil) || os.IsNotExist(err) != undone {
			t.Errorf("save %d: undone %v, the file: %v", i+1, undone, err)
		}
	}
}

// A product that named the table before it was there: the same new table is
// refused as any other, and is not there again. A good one is saved.
func TestNewTableTheProductNamedAlready(t *testing.T) {
	for _, first := range []string{"0", "1"} {
		m, file := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
		doc := strings.Replace(gotFile(t, file), "from_table: lapse.csv", "from_table: lapse_new.csv", 1)
		writeFile(t, file, doc)
		m.table = filepath.Join(m.td, "lapse_new.csv")
		req := reqFrom(apiGetDoc(t, m.s, docLiability, file, "ul"), "ul")
		receipt := m.write([]string{first, "0.09"}, []string{"2", "0.05"})
		req.Tables, req.Before = []string{receipt}, *m.before
		out := apiSaveDoc(t, m.s, req)
		good := first == "1"
		undone := m.takeBack(receipt)
		_, err := os.Stat(m.table)
		if out["saved"] != good || undone == good || os.IsNotExist(err) == good || gotFile(t, file) != doc {
			t.Errorf("a first year of %s: saved %v, taken back %v, the file: %v", first, out["saved"], undone, err)
		}
	}
}

// The receipts of pages left before their save ended do not pile up.
func TestTableReceiptsAreBounded(t *testing.T) {
	m, _ := newTakeBackModel(t, "liability_assumptions_ul.yaml", goodLapse)
	var last string
	for range keptReceipts + 5 {
		last = m.write([]string{"1", "0.09"}, []string{"2", "1.5"})
	}
	if n, c := m.s.tableSaves.made().len(), m.s.tableSaves.checked().len(); n != keptReceipts || c != keptReceipts {
		t.Errorf("%d tables and %d checks kept, want %d", n, c, keptReceipts)
	}
	if _, ok := m.s.tableSaves.made().get(last); !ok {
		t.Error("the last receipt was dropped")
	}
}

func TestErrorsMoved(t *testing.T) {
	e := errors.New
	for _, c := range []struct {
		before, after error
		added, gone   bool
	}{
		{nil, e("a.csv line 4: bad"), true, false},
		{e("a.csv line 5: bad"), e("a.csv line 4: bad"), false, false},
		{e("x: 2 errors\n  k[2] = 5 is outside\n  j"), e("x: 2 errors\n  j\n  k[1] = 5 is outside"), false, false},
		{e("a.csv line 5: bad"), e("x: 2 errors\n a.csv line 4: bad\n a.csv line 6: bad"), true, false},
		{e("a.csv line 5: \"6x\""), e("a.csv line 7: \"8x\""), true, true},
	} {
		if more, gone := errorsMoved(c.before, c.after); len(more) > 0 != c.added || gone != c.gone {
			t.Errorf("%v to %v: added %v, gone %v", c.before, c.after, more, gone)
		}
	}
}
