package gui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// The Index strategies row (SPEC_I3a).

func headersOf(t *testing.T, path string) []string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	head, _, _ := strings.Cut(string(raw), "\n")
	return strings.Split(head, ",")
}

// Headers that differ only by a number are pairs, numbered by it; headers
// naming a strategy are one column per strategy; with both, neither is
// chosen.
func TestDetectStrategies(t *testing.T) {
	d := detectStrategies(headersOf(t, "../../testdata/inforce/fia_pairs.csv"), []string{"FIXED"})
	if d.Form != "pairs" || len(d.Pairs) != 5 || len(d.Columns) != 0 {
		t.Fatalf("%+v", d)
	}
	for k, p := range d.Pairs {
		n := string(rune('1' + k))
		if p.Description != "STRAT"+n+"_DESC" || p.Amount != "STRAT"+n+"_AMT" || p.Rate != "" || p.Return != "" {
			t.Errorf("pair %d: %+v", k+1, p)
		}
	}
	if d.Text != "5 pairs found from the headers STRAT1_DESC … STRAT5_DESC and STRAT1_AMT … STRAT5_AMT." {
		t.Errorf("%q", d.Text)
	}
	d = detectStrategies(headersOf(t, "../../testdata/inforce/fia_glwb_columns.csv"), []string{"FIXED", "SP500_CAP"})
	if d.Form != "columns" || len(d.Pairs) != 0 || len(d.Columns) != 3 || d.Columns[0] != (strategyColumn{Strategy: "FIXED", Amount: "fixed_value"}) {
		t.Fatalf("%+v", d)
	}
	// Numbered out of order, with rate and return columns for every pair
	// (STRATEGY holds RATE: the words after it say the role); a return
	// column for one pair only is not taken.
	d = detectStrategies([]string{"ID", "Strategy 2 Name", "Strategy 1 Name", "Strategy 1 Amount", "Strategy 2 Amount", "Strategy 1 Rate", "Strategy 2 Rate", "Strategy 1 Return"}, nil)
	if d.Form != "pairs" || len(d.Pairs) != 2 || d.Pairs[0] != (strategyPair{Description: "Strategy 1 Name", Amount: "Strategy 1 Amount", Rate: "Strategy 1 Rate"}) {
		t.Fatalf("%+v", d)
	}
	d = detectStrategies([]string{"S1_DESC", "S1_AMT", "S2_DESC", "S2_AMT", "fixed_value"}, []string{"FIXED"})
	if d.Form != "both" || !strings.Contains(d.Text, "Choose how the file holds them") {
		t.Errorf("%+v", d)
	}
	if d := detectStrategies([]string{"id", "sex"}, nil); d.Form != "" {
		t.Errorf("%+v", d)
	}
}

// A description's words suggest the strategy whose name, method and index
// they match best, and say why; a tie or no match suggests none.
func TestSuggestStrategy(t *testing.T) {
	b, err := assumptions.LoadBasis("../../testdata/liability_assumptions_fia.yaml")
	if err != nil {
		t.Fatal(err)
	}
	have := b.FixedIndexedAnnuity.Strategies
	for desc, want := range map[string][2]string{
		"S&P 500 Annual Cap":             {"SP500_CAP", "SP500, cap"},
		"S&P 500 Participation":          {"SP500_PAR", "SP500, participation"},
		"Fixed Account":                  {"FIXED", "fixed"},
		"SP500 Trigger":                  {"SP500_TRIGGER", "its name"},
		"S&P 500 Point to Point Trigger": {"SP500_TRIGGER", "SP500, trigger"},
		"Volatility Control Fund":        {"", ""},
	} {
		s, why := suggestStrategy(desc, have)
		if s != want[0] || why != want[1] {
			t.Errorf("%s: %s (%s), want %s (%s)", desc, s, why, want[0], want[1])
		}
	}
}

// pairsModel is a model of one FIA line on the five-pair file.
func pairsModel(t *testing.T, file string) (*Server, string) {
	t.Helper()
	dir := t.TempDir()
	raw, err := os.ReadFile("../../testdata/inforce/" + file)
	if err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(dir, "inforce"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, "inforce", "fia.csv"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
	writeProj(t, dir, "")
	return &Server{prefs: prefs{RunFile: filepath.Join(dir, "run.yaml")}}, dir
}

// Attaching the five-pair file writes the pairs, a description that is a
// strategy's name mapped to it; the row lists the one that is not, with
// the rows holding it, and the summary still reads the rest. Once picked,
// the next quarter's file keeps the table and asks only about its new
// description.
func TestAttachPairs(t *testing.T) {
	s, dir := pairsModel(t, "fia_pairs.csv")
	file := filepath.Join(dir, "inforce", "fia.csv")
	strategies := []string{"FIXED", "SP500_CAP", "SP500_PAR", "SP500_TRIGGER"}
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs, Strategies: strategies})
	if code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	if got := out.Matched["strategies"]; len(got) != 5 || got[0] != "STRAT1_DESC" {
		t.Errorf("strategies from %v", got)
	}
	if slices.ContainsFunc(out.Unused, func(c string) bool { return strings.HasPrefix(c, "STRAT") }) {
		t.Errorf("unused %v", out.Unused)
	}
	raw, _ := os.ReadFile(out.Layout)
	if !strings.Contains(string(raw), `values: {"FIXED": FIXED, "SP500_CAP": SP500_CAP, "SP500_PAR": SP500_PAR, "SP500_TRIGGER": SP500_TRIGGER}`) {
		t.Errorf("code table:\n%s", raw)
	}
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, err := s.summaryFor("", "", "fia")
	if err != nil || sum.Error != "" {
		t.Fatalf("%v %s", err, sum.Error)
	}
	row := sum.Strategies
	if row == nil || row.Form != "pairs" || len(row.Pairs) != 5 || row.Rows != 80 {
		t.Fatalf("%+v", row)
	}
	if row.Pairs[0].Filled != 80 || row.Pairs[4].Filled >= row.Pairs[3].Filled {
		t.Errorf("filled %d … %d", row.Pairs[0].Filled, row.Pairs[4].Filled)
	}
	if row.Unmatched != 1 || row.UnmatchedPolicies != 10 {
		t.Errorf("unmatched %d on %d", row.Unmatched, row.UnmatchedPolicies)
	}
	i := slices.IndexFunc(row.Descriptions, func(d strategyDesc) bool { return d.Value == "S&P 500 Annual Cap" })
	if i < 0 || !row.Descriptions[i].Pending || row.Descriptions[i].Policies != 10 {
		t.Errorf("%+v", row.Descriptions)
	}
	if row.AVRows != 80 || row.AddUp != 80 {
		t.Errorf("add up on %d of %d", row.AddUp, row.AVRows)
	}
	// The strategies held (SPEC_C3): each with its descriptions, the rows
	// holding it and their amounts; the pending description's rows are no
	// strategy's.
	var heldTotal float64
	for _, h := range row.Held {
		if !h.InBasis || h.Policies == 0 || h.Amount <= 0 || len(h.Descriptions) == 0 {
			t.Errorf("held %+v", h)
		}
		heldTotal += h.Amount
	}
	if pend := row.Descriptions[i].Amount; heldTotal+pend < row.Amount-0.01 || heldTotal+pend > row.Amount+0.01 || pend <= 0 {
		t.Errorf("held %v + pending %v, the file %v", heldTotal, pend, row.Amount)
	}
	// The rest reads: the policies holding the description are left out.
	if sum.Records != 70 {
		t.Errorf("%d records (%s)", sum.Records, sum.FirstReject)
	}
	if row.LeftOut != 0 {
		t.Errorf("left out %d", row.LeftOut)
	}

	// The description picked: the format's table has it.
	st := readState(t, out.Layout)
	st.Fields["strategies"].Values["S&P 500 Annual Cap"] = "SP500_CAP"
	os.WriteFile(out.Layout, renderLayout(st, file, nil, testDay), 0o644)
	sum, _ = s.summaryFor("", "", "fia")
	if sum.Strategies.Unmatched != 0 || sum.Records != 80 || sum.Strategies.Twice == 0 {
		t.Errorf("after the pick: %d unmatched, %d records, %d twice", sum.Strategies.Unmatched, sum.Records, sum.Strategies.Twice)
	}

	// A description mapped to a strategy the basis lacks isn't a strategy
	// yet: unmatched, its rows counted; the strategies held are the
	// basis' first, in its order.
	st.Fields["strategies"].Values["S&P 500 Annual Cap"] = "SP500_2Y"
	os.WriteFile(out.Layout, renderLayout(st, file, nil, testDay), 0o644)
	sum, _ = s.summaryFor("", "", "fia")
	basis := &assumptions.Basis{FixedIndexedAnnuity: &assumptions.FixedIndexedAnnuity{}}
	for _, n := range strategies {
		basis.FixedIndexedAnnuity.Strategies = append(basis.FixedIndexedAnnuity.Strategies, assumptions.FIAStrategy{Name: n, Method: assumptions.FIACap})
	}
	row = sum.Strategies.clone()
	row.resolve(basis, nil)
	i = slices.IndexFunc(row.Descriptions, func(d strategyDesc) bool { return d.Value == "S&P 500 Annual Cap" })
	if row.Unmatched != 1 || row.UnmatchedPolicies != 10 || i < 0 || !row.Descriptions[i].NotInBasis || row.Descriptions[i].Pending {
		t.Errorf("not in the basis: %d unmatched on %d, %+v", row.Unmatched, row.UnmatchedPolicies, row.Descriptions)
	}
	if j := slices.IndexFunc(row.Held, func(h strategyHeld) bool { return h.Strategy == "SP500_2Y" }); j != len(row.Held)-1 || row.Held[j].InBasis || row.Held[j].Policies != 10 {
		t.Errorf("held %+v", row.Held)
	}
	if row.Held[0].Strategy != "FIXED" || row.Held[1].Strategy != "SP500_CAP" {
		t.Errorf("held, the basis' order first: %+v", row.Held)
	}
	st.Fields["strategies"].Values["S&P 500 Annual Cap"] = "SP500_CAP"
	os.WriteFile(out.Layout, renderLayout(st, file, nil, testDay), 0o644)

	// Next quarter: the table kept, one new description to pick.
	q2, _ := os.ReadFile("../../testdata/inforce/fia_pairs_q2.csv")
	os.WriteFile(file, q2, 0o644)
	if _, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs, Strategies: strategies}); code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	raw, _ = os.ReadFile(out.Layout)
	if !strings.Contains(string(raw), `"S&P 500 Annual Cap": SP500_CAP`) {
		t.Errorf("the table was not kept:\n%s", raw)
	}
	sum, _ = s.summaryFor("", "", "fia")
	var pending []string
	for _, d := range sum.Strategies.Descriptions {
		if d.Pending {
			pending = append(pending, d.Value)
		}
	}
	if !slices.Equal(pending, []string{"Nasdaq 100 Two Year Par"}) {
		t.Errorf("pending %v", pending)
	}
}

// Leave out: the rows holding a description leave_out names are rejected,
// counted as left out, not as descriptions to confirm.
func TestStrategiesLeaveOut(t *testing.T) {
	s, dir := pairsModel(t, "fia_pairs.csv")
	file := filepath.Join(dir, "inforce", "fia.csv")
	out, code, body := postAttach(t, s, attachReq{Line: "fia", Inforce: file, Fields: fiaInputs, Strategies: []string{"FIXED", "SP500_CAP", "SP500_PAR", "SP500_TRIGGER"}})
	if code != 200 {
		t.Fatalf("%d: %s", code, body)
	}
	st := readState(t, out.Layout)
	st.Fields["strategies"].LeaveOut = []string{"S&P 500 Annual Cap"}
	os.WriteFile(out.Layout, renderLayout(st, file, nil, testDay), 0o644)
	writeProj(t, dir, "    inforce_layout: inforce/fia_format.yaml\n")
	sum, _ := s.summaryFor("", "", "fia")
	row := sum.Strategies
	if row.Unmatched != 0 || row.LeftOut != 10 || sum.Records != 70 || sum.Rejected != 10 {
		t.Errorf("%d unmatched, %d left out, %d records, %d rejected", row.Unmatched, row.LeftOut, sum.Records, sum.Rejected)
	}
	i := slices.IndexFunc(row.Descriptions, func(d strategyDesc) bool { return d.Value == "S&P 500 Annual Cap" })
	if i < 0 || !row.Descriptions[i].LeftOut || row.Descriptions[i].Pending {
		t.Errorf("%+v", row.Descriptions)
	}
}

// The pairing rules' rejections are counted by reason, the record's name
// taken off; a pair holding money with no description is counted.
func TestStrategiesRejections(t *testing.T) {
	dir := t.TempDir()
	csv := "id,sex,issue_age,issue_date,account_value,D1,A1,D2,A2\n" +
		"a,M,60,2024-01-01,100,FIXED,60,,40\n" +
		"b,M,60,2024-01-01,100,FIXED,60,,40\n" +
		"c,M,60,2024-01-01,100,FIXED,60,,\n"
	os.WriteFile(filepath.Join(dir, "f.csv"), []byte(csv), 0o644)
	lay := "name: x\nfile: {type: delimited, delimiter: \",\", header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n" +
		"  issue_date: {column: issue_date}\n  account_value: {column: account_value}\n  strategies: {columns: [D1, D2]}\n  strategy_values: {columns: [A1, A2]}\n"
	os.WriteFile(filepath.Join(dir, "f.yaml"), []byte(lay), 0o644)
	sum := summarize(disk, filepath.Join(dir, "f.csv"), filepath.Join(dir, "f.yaml"), "")
	row := sum.Strategies
	if row == nil || row.NoStrategy != 2 || row.Skipped != 1 || row.AddUp != 2 || row.AVRows != 3 {
		t.Fatalf("%+v", row)
	}
	if len(row.Rejected) != 1 || row.Rejected[0].Count != 2 || row.Rejected[0].Text != "pair 2 holds 40 with no strategy" {
		t.Errorf("%+v", row.Rejected)
	}
}

var testDay = time.Date(2026, 10, 27, 0, 0, 0, 0, time.UTC)

// readState is a layout file as the wizard's state.
func readState(t *testing.T, path string) *layoutState {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	st, err := fromYAML(raw, path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := projection.ParseInforceLayout(raw, path); err != nil {
		t.Fatal(err)
	}
	return st
}
