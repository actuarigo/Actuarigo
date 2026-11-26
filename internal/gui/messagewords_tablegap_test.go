package gui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// A keyed table with no block for a policy reads, on a page, as the input's
// label and the table's file name (never its path), the policy's own
// blocks in words, then the policy and the product (EM_2a).
func TestTableGapMessage(t *testing.T) {
	var sb strings.Builder
	sb.WriteString("sex,smoker,uw_class,attained_age,rate\n")
	for _, sex := range []string{"M", "F"} {
		for _, sm := range []string{"NS", "SM"} {
			for _, c := range []string{"super_preferred", "preferred", "standard"} {
				fmt.Fprintf(&sb, "%s,%s,%s,40,0.001\n", sex, sm, c)
			}
		}
	}
	path := filepath.Join(t.TempDir(), "tables", "2001_cso_anb.csv")
	tbl, err := assumptions.ReadSelectUltimateCSV(path, strings.NewReader(sb.String()))
	if err != nil {
		t.Fatal(err)
	}
	_, err = tbl.For("mortality.table", assumptions.TableKey{Sex: assumptions.Male, Smoker: assumptions.Nonsmoker, UWClass: assumptions.Substandard})
	if err == nil {
		t.Fatal("a substandard policy found a block")
	}
	if !strings.HasPrefix(err.Error(), "mortality.table ("+path+") has no rates") {
		t.Errorf("command line: %s, want the input key and the table's path", err)
	}
	run := projection.WithProduct(&projection.TableGapError{Gap: mustGap(t, err), Policy: "ULSG00002", More: 212}, "5btest")
	m := uiMessage(run)
	want := "Mortality table (2001_cso_anb.csv) has no rates for male nonsmoker, substandard. " +
		"Its male nonsmoker rates are: super preferred, preferred, standard. " +
		"Policy ULSG00002, product 5btest, and 212 more policies with the same combination."
	if m.Text != want {
		t.Errorf("page:\n got %s\nwant %s", m.Text, want)
	}
	if strings.Contains(m.Text, "/") || strings.Contains(m.Text, "female") || strings.Contains(m.Text, " smoker") {
		t.Errorf("page: %q holds a path or another sex's or smoker status' blocks", m.Text)
	}
	if !strings.Contains(m.Title, path) {
		t.Errorf("hover %q, want the table's path", m.Title)
	}
	if len(m.Refs) != 1 || m.Refs[0].Key != "mortality.table" {
		t.Errorf("refs %+v, want the mortality table", m.Refs)
	}
}

func mustGap(t *testing.T, err error) *assumptions.NoBlockError {
	t.Helper()
	nb, ok := err.(*assumptions.NoBlockError)
	if !ok {
		t.Fatalf("%T, want a NoBlockError", err)
	}
	return nb
}
