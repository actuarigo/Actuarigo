package gui

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// A list group beyond the strategies (a test-only one: riders, their
// amounts in a list the catalogue has) reads as the strategies row does:
// its pairs, each code with its policies and the item its code table
// gives, a code ignored (its entry dropped, the policy kept), one the
// table lacks pending with a suggestion from its words, an item in two
// pairs, and what the headers say.
func TestListRowGroup(t *testing.T) {
	remove := RegisterListGroup(ListGroupSpec{Names: "riders", Values: []ListValue{{Field: "shadow_account_value", Role: "amount", Label: "Amount column", None: "None"}},
		Label: "Riders", Item: "rider", Items: "riders", Products: []string{"ul"}, Defined: []string{"ADB", "WP"}, Ignorable: true})
	defer remove()
	dir := t.TempDir()
	csv := "id,sex,issue_age,issue_date,policy_count,premium_mode,pay_years,RDR_CD_1,RDR_AMT_1,RDR_CD_2,RDR_AMT_2,ADB_FACE\n" +
		"a,M,40,2020-01-01,1,annual,10,ADB,1000,CHILD,5,1\n" +
		"b,M,40,2020-01-01,1,annual,10,WPX,1,,,1\n" +
		"c,M,40,2020-01-01,1,annual,10,ADB,2000,ADB,10,1\n"
	in, lay := filepath.Join(dir, "f.csv"), filepath.Join(dir, "f.yaml")
	os.WriteFile(in, []byte(csv), 0o644)
	os.WriteFile(lay, []byte("name: x\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n  issue_age: {column: issue_age}\n  issue_date: {column: issue_date}\n"+
		"  policy_count: {column: policy_count}\n  premium_mode: {column: premium_mode}\n  pay_years: {column: pay_years}\n"+
		"  riders: {columns: [RDR_CD_1, RDR_CD_2], values: {ADB: ADB}, ignore: [CHILD]}\n  shadow_account_value: {columns: [RDR_AMT_1, RDR_AMT_2]}\n"), 0o644)
	sum := summarize(disk, in, lay, "")
	row := sum.Lists["riders"]
	if row == nil || row.Form != "pairs" || len(row.Pairs) != 2 || row.Pairs[0] != (listPair{Description: "RDR_CD_1", Amount: "RDR_AMT_1", Filled: 3}) {
		t.Fatalf("%+v", row)
	}
	if sum.Strategies != nil {
		t.Errorf("strategies row %+v", sum.Strategies)
	}
	r := row.clone()
	r.resolve(nil, sum.Columns)
	codes := map[string]listCode{}
	for _, c := range r.Codes {
		codes[c.Value] = c
	}
	if c := codes["ADB"]; c.Item != "ADB" || c.Policies != 2 || c.Pairs != 2 || c.Pending {
		t.Errorf("ADB %+v", c)
	}
	if c := codes["CHILD"]; !c.Ignored || c.Pending || c.Item != "" || c.Policies != 1 {
		t.Errorf("CHILD %+v", c)
	}
	if c := codes["WPX"]; !c.Pending || c.Suggest != "WP" || c.Why != "its name" {
		t.Errorf("WPX %+v", c)
	}
	if r.Unmatched != 1 || r.UnmatchedPolicies != 1 || r.Ignored != 1 || r.Twice != 1 || !r.Coded {
		t.Errorf("unmatched %d on %d, ignored %d, twice %d", r.Unmatched, r.UnmatchedPolicies, r.Ignored, r.Twice)
	}
	if len(r.Held) != 1 || r.Held[0].Item != "ADB" || r.Held[0].Policies != 2 || r.Held[0].Amount != 3010 || !r.Held[0].Defined {
		t.Errorf("held %+v", r.Held)
	}
	if d := r.Detected; d == nil || d.Form != "both" || len(d.Pairs) != 2 || !slices.Equal([]string{d.Columns[0].Item, d.Columns[0].Amount}, []string{"ADB", "ADB_FACE"}) {
		t.Errorf("detected %+v", d)
	}
	// The policy holding WPX, a code the table lacks, is left out so the
	// rest reads; CHILD's is kept; the reader's rejection on the riders (ADB
	// twice) is the row's, by reason.
	if len(row.Rejected) != 1 || row.Rejected[0] != (reasonCount{Text: "riders: rider ADB is attached twice", Count: 1}) {
		t.Errorf("rejected %+v", row.Rejected)
	}
	if sum.Records != 1 || row.LeftOut != 0 || sum.Rejected != 2 {
		t.Errorf("%d records, %d left out (%s)", sum.Records, row.LeftOut, sum.FirstReject)
	}
	// The specs for pairs: the codes' columns with the table, leave_out and
	// ignore; the amounts' columns.
	sp := listSpecs(r.Group, r.Pairs, map[string]string{"ADB": "ADB"}, nil, []string{"CHILD"})
	if got := renderSpec(sp["riders"]); got != `{columns: [RDR_CD_1, RDR_CD_2], values: {"ADB": ADB}, ignore: [CHILD]}` {
		t.Errorf("riders spec %s", got)
	}
	if got := renderSpec(sp["shadow_account_value"]); got != "{columns: [RDR_AMT_1, RDR_AMT_2]}" {
		t.Errorf("amounts spec %s", got)
	}
}
