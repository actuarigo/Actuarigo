package projection

import (
	"encoding/csv"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
)

// csvRows reads a CSV fixture's rows (the header first).
func csvRows(t *testing.T, path string) [][]string {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

// writeCSV writes rows as CSV text.
func writeCSV(t *testing.T, rows [][]string) string {
	t.Helper()
	var b strings.Builder
	w := csv.NewWriter(&b)
	if err := w.WriteAll(rows); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// widen rewrites a CSV's list columns: each named column becomes n
// columns, <name>_1 ... <name>_n, holding its entries (blank after the
// last), by entry (cell(k, entry)).
func widen(rows [][]string, n int, lists []string, cell func(list string, k int, entry string) string) [][]string {
	var out [][]string
	for r, row := range rows {
		var o []string
		for c, v := range row {
			name := rows[0][c]
			if !contains(lists, name) {
				o = append(o, v)
				continue
			}
			var parts []string
			if v != "" {
				parts = strings.Split(v, "|")
			}
			for k := range n {
				switch {
				case r == 0:
					o = append(o, fmt.Sprintf("%s_%d", name, k+1))
				case k < len(parts):
					o = append(o, cell(name, k, parts[k]))
				default:
					o = append(o, "")
				}
			}
		}
		out = append(out, o)
	}
	return out
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// columnsLayout is a layout file's text with its list fields' column:
// lines replaced by columns: (the widened headers; none for n = 0) and
// the fields in extra given its specs.
func columnsLayout(t *testing.T, path string, n int, extra map[string]string) *InforceLayout {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), ":")
		if spec, ok := extra[name]; ok {
			fmt.Fprintf(&b, "  %s: %s\n", name, spec)
			continue
		}
		if n > 0 && contains(strategyFieldNames(), name) && strings.Contains(line, "{column:") {
			cols := make([]string, n)
			for k := range cols {
				cols[k] = fmt.Sprintf("%s_%d", name, k+1)
			}
			fmt.Fprintf(&b, "  %s: {columns: [%s]}\n", name, strings.Join(cols, ", "))
			continue
		}
		b.WriteString(line + "\n")
	}
	l, err := ParseInforceLayout([]byte(b.String()), path)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func strategyFieldNames() []string {
	var out []string
	for _, i := range strategyFields {
		out = append(out, inforceFields[i].name)
	}
	return out
}

// The starter FIA's file, written with one amount (and allocation) column
// per strategy and its strategies a constant list, reads the same model
// points as its | file.
func TestStrategiesOneColumnEach(t *testing.T) {
	const dir = "../testdata/examples_legacy/fia/"
	l, err := LoadInforceLayout(dir + "inforce_layout.yaml")
	if err != nil {
		t.Fatal(err)
	}
	want, err := ReadInforce(strings.NewReader(writeCSV(t, csvRows(t, dir+"inforce.csv"))), l, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	rows := csvRows(t, dir+"inforce.csv")
	wide := widen(rows, 3, []string{"strategy_values", "strategy_premium_allocation"}, func(_ string, _ int, e string) string { return e })
	drop := indexOf(wide[0], "strategies")
	for i := range wide {
		wide[i] = dropColumn(wide[i], drop)
	}
	data := writeCSV(t, wide)
	if strings.Contains(data, "|") {
		t.Fatalf("the file still holds |:\n%s", data)
	}
	cl := columnsLayout(t, dir+"inforce_layout.yaml", 3, map[string]string{"strategies": "{value: [FIXED, SP500_CAP, SP500_TRIGGER]}"})
	got, err := ReadInforce(strings.NewReader(data), cl, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("model points differ:\n got %+v\nwant %+v", got, want)
	}
}

func indexOf(xs []string, x string) int {
	for i, y := range xs {
		if y == x {
			return i
		}
	}
	return -1
}

func dropColumn(row []string, i int) []string {
	if i < 0 {
		return row
	}
	return append(append([]string(nil), row[:i]...), row[i+1:]...)
}

// The GLWB fixture, whose records hold different strategies in different
// orders, read with one amount column per strategy (a blank amount: a
// strategy not held, 0 in it) and its strategies a constant list: each
// record holds the same value in each strategy as from its | file.
func TestGLWBFileOneColumnEach(t *testing.T) {
	const layoutPath, data = "../testdata/inforce/actuarigo_fia_glwb.yaml", "../testdata/modelpoints_fia_glwb.csv"
	l, err := LoadInforceLayout(layoutPath)
	if err != nil {
		t.Fatal(err)
	}
	rows := csvRows(t, data)
	want, err := ReadInforce(strings.NewReader(writeCSV(t, rows)), l, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"FIXED", "SP500_CAP", "SP500_PAR", "SP500_SPREAD", "NDX_PAR_2Y"}
	si, vi := indexOf(rows[0], "strategies"), indexOf(rows[0], "strategy_values")
	var wide [][]string
	for r, row := range rows {
		var o []string
		for c, v := range row {
			switch c {
			case si:
			case vi:
				for _, n := range names {
					if r == 0 {
						o = append(o, n+"_value")
						continue
					}
					cell := ""
					for k, s := range strings.Split(row[si], "|") {
						if s == n {
							cell = strings.Split(v, "|")[k]
						}
					}
					o = append(o, cell)
				}
			default:
				o = append(o, v)
			}
		}
		wide = append(wide, o)
	}
	text := writeCSV(t, wide)
	if strings.Contains(text, "|") {
		t.Fatalf("the file still holds |")
	}
	cols := make([]string, len(names))
	for k, n := range names {
		cols[k] = n + "_value"
	}
	cl := columnsLayout(t, layoutPath, 0, map[string]string{
		"strategies":      "{value: [" + strings.Join(names, ", ") + "]}",
		"strategy_values": "{columns: [" + strings.Join(cols, ", ") + "]}",
	})
	got, err := ReadInforce(strings.NewReader(text), cl, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	for i := range want {
		w, g := want[i], got[i]
		if len(g.FIA.Strategies) != len(names) {
			t.Fatalf("%s: strategies %v", g.ID, g.FIA.Strategies)
		}
		for k, n := range g.FIA.Strategies {
			wv := 0.0
			for j, s := range w.FIA.Strategies {
				if s == n {
					wv = w.FIA.Values[j]
				}
			}
			if g.FIA.Values[k] != wv {
				t.Errorf("%s: %s holds %v, want %v", g.ID, n, g.FIA.Values[k], wv)
			}
		}
		g.FIA, w.FIA = FIATerms{}, FIATerms{}
		if !reflect.DeepEqual(g, w) {
			t.Errorf("%s: model points differ beyond the strategies", g.ID)
		}
	}
}

// fivePairs is a layout reading the strategies from five pairs of admin
// columns, STRATk_DESC and STRATk_AMT, through a code table.
const fivePairs = `name: five pairs
file: {type: delimited, header: true}
fields:
  id: {column: id}
  plan_code: {value: FIA7}
  sex: {value: M}
  issue_age: {value: 60}
  issue_date: {value: 2024-03-15}
  policy_count: {value: 1}
  premium_mode: {value: single}
  pay_years: {value: 1}
  modal_premium: {value: 100000}
  face: {value: 0}
  account_value: {column: av}
  strategies:
    columns: [STRAT1_DESC, STRAT2_DESC, STRAT3_DESC, STRAT4_DESC, STRAT5_DESC]
    values:
      FIXED ACCOUNT: FIXED
      S&P 500 ANNUAL PTP CAP: SP500_CAP
      S&P 500 ANN PTP CAP: SP500_CAP
      S&P 500 ANNUAL PTP PAR: SP500_PAR
    leave_out: [S&P 500 2YR PTP PAR]
  strategy_values: {columns: [STRAT1_AMT, STRAT2_AMT, STRAT3_AMT, STRAT4_AMT, STRAT5_AMT]}
  strategy_current_rates: {columns: [STRAT1_RATE, STRAT2_RATE, STRAT3_RATE, STRAT4_RATE, STRAT5_RATE]}
`

const fivePairsHeader = "id,av,STRAT1_DESC,STRAT1_AMT,STRAT1_RATE,STRAT2_DESC,STRAT2_AMT,STRAT2_RATE,STRAT3_DESC,STRAT3_AMT,STRAT3_RATE,STRAT4_DESC,STRAT4_AMT,STRAT4_RATE,STRAT5_DESC,STRAT5_AMT,STRAT5_RATE\n"

func fivePairsLayout(t *testing.T) *InforceLayout {
	t.Helper()
	l, err := ParseInforceLayout([]byte(fivePairs), "five_pairs.yaml")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// Five pairs of columns: blank pairs are skipped, a blank amount is 0, the
// same strategy at two positions is one (values added), and the GLWB
// fixture's records read the same model points as from their | file.
func TestStrategiesFivePairs(t *testing.T) {
	data := fivePairsHeader +
		"A,,S&P 500 ANNUAL PTP CAP,60000,0.09,,,,FIXED ACCOUNT,40000,,,,,,,\n" +
		"B,100000,FIXED ACCOUNT,30000,,S&P 500 ANN PTP CAP,50000,,S&P 500 ANNUAL PTP CAP,20000,0.1,S&P 500 ANNUAL PTP PAR,,,,,\n"
	mps, err := ReadInforce(strings.NewReader(data), fivePairsLayout(t), ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	a, b := mps[0].FIA, mps[1].FIA
	if strings.Join(a.Strategies, ",") != "SP500_CAP,FIXED" || !reflect.DeepEqual(a.Values, []float64{60000, 40000}) || mps[0].AccountValue.Value != 100000 {
		t.Errorf("A: %+v", a)
	}
	if len(a.CurrentRates) != 2 || *a.CurrentRates[0] != 0.09 || a.CurrentRates[1] != nil {
		t.Errorf("A: current rates %v", a.CurrentRates)
	}
	if strings.Join(b.Strategies, ",") != "FIXED,SP500_CAP,SP500_PAR" || !reflect.DeepEqual(b.Values, []float64{30000, 70000, 0}) {
		t.Errorf("B: %+v", b)
	}
	if len(b.CurrentRates) != 3 || b.CurrentRates[0] != nil || *b.CurrentRates[1] != 0.1 {
		t.Errorf("B: current rates %v", b.CurrentRates)
	}

	// The GLWB fixture written as five pairs, with the admin's names.
	admin := map[string]string{"FIXED": "FIXED ACCOUNT", "SP500_CAP": "S&P 500 ANNUAL PTP CAP", "SP500_PAR": "S&P 500 ANNUAL PTP PAR"}
	rows := csvRows(t, "../testdata/modelpoints_fia_glwb.csv")
	l, err := LoadInforceLayout("../testdata/inforce/actuarigo_fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	var keep [][]string
	for i, row := range rows {
		ok := true
		if i > 0 {
			for _, s := range strings.Split(row[indexOf(rows[0], "strategies")], "|") {
				ok = ok && admin[s] != ""
			}
		}
		if ok {
			keep = append(keep, row)
		}
	}
	want, err := ReadInforce(strings.NewReader(writeCSV(t, keep)), l, ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	var b2 strings.Builder
	b2.WriteString(fivePairsHeader)
	for _, row := range keep[1:] {
		get := func(name string) string { return row[indexOf(keep[0], name)] }
		cells := []string{get("id"), get("account_value")}
		strats, vals := strings.Split(get("strategies"), "|"), strings.Split(get("strategy_values"), "|")
		for k := range 5 {
			if k < len(strats) {
				cells = append(cells, admin[strats[k]], vals[k], "")
			} else {
				cells = append(cells, "", "", "")
			}
		}
		b2.WriteString(strings.Join(cells, ",") + "\n")
	}
	if strings.Contains(b2.String(), "|") {
		t.Fatal("the file still holds |")
	}
	got, err := ReadInforce(strings.NewReader(b2.String()), fivePairsLayout(t), ProductFIA)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) || len(got) < 3 {
		t.Fatalf("%d records, want %d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i].FIA.Strategies, want[i].FIA.Strategies) || !reflect.DeepEqual(got[i].FIA.Values, want[i].FIA.Values) {
			t.Errorf("%s: %+v, want %+v", want[i].ID, got[i].FIA, want[i].FIA)
		}
	}
}

// The pairing rules' rejections, and an unknown description: one load
// error listing every one, with the cells holding it.
func TestStrategiesPairsRejected(t *testing.T) {
	l := fivePairsLayout(t)
	// row pads a row's cells to the header's 17 columns.
	row := func(cells string) string { return cells + strings.Repeat(",", 16-strings.Count(cells, ",")) + "\n" }
	cases := map[string]string{
		row("A,,,500,,FIXED ACCOUNT,100"):                      "A: pair 1 holds 500 with no strategy",
		row("A,,FIXED ACCOUNT,100,0.03,FIXED ACCOUNT,50,0.04"): "A: FIXED appears twice with different current rates",
		row("A,,S&P 500 2YR PTP PAR,100"):                      `strategies: "S&P 500 2YR PTP PAR" is set to be left out`,
	}
	for row, want := range cases {
		_, err := ReadInforce(strings.NewReader(fivePairsHeader+row), l, ProductFIA)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want mention of %q", row, err, want)
		}
	}
	// The same rate twice is one.
	mps, err := ReadInforce(strings.NewReader(fivePairsHeader+row("A,,FIXED ACCOUNT,100,0.03,FIXED ACCOUNT,50,0.03")), l, ProductFIA)
	if err != nil || len(mps[0].FIA.Values) != 1 || mps[0].FIA.Values[0] != 150 || *mps[0].FIA.CurrentRates[0] != 0.03 {
		t.Errorf("same rate twice: %v %+v", err, mps)
	}

	data := fivePairsHeader +
		row("A,,S&P 500 MONTHLY SUM,100,,FIXED ACCOUNT,50") +
		row("B,,S&P 500 MONTHLY SUM,100,,NASDAQ CAP,50") +
		row("C,,S&P 500 2YR PTP PAR,100")
	_, err = ReadInforce(strings.NewReader(data), l, ProductFIA)
	if err == nil || !strings.Contains(err.Error(), `strategies: "S&P 500 MONTHLY SUM" (2 cells), "NASDAQ CAP" (1 cell)`) || strings.Contains(err.Error(), "2YR") {
		t.Errorf("unknown descriptions: %v", err)
	}
}

// A cells file read through a layout taking the strategies from columns:
// the state columns (the amounts, the rates) are not in the file, and the
// strategies it names hold nothing yet.
func TestCellsStrategiesFromColumns(t *testing.T) {
	basis := loadBasisFile(t, "../testdata/fia_glwb.yaml")
	cells, err := ReadCells(strings.NewReader("STRAT1_DESC,STRAT2_DESC,STRAT3_DESC,STRAT4_DESC,STRAT5_DESC,weight\nFIXED ACCOUNT,S&P 500 ANNUAL PTP CAP,,,,1\n"), fivePairsLayout(t), ProductFIA, basis)
	if err != nil {
		t.Fatal(err)
	}
	if f := cells[0].ModelPoint.FIA; strings.Join(f.Strategies, ",") != "FIXED,SP500_CAP" || !reflect.DeepEqual(f.Values, []float64{0, 0}) || f.CurrentRates != nil {
		t.Errorf("cell: %+v", f)
	}
}
