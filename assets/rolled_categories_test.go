package assets

import (
	"bytes"
	"encoding/csv"
	"reflect"
	"slices"
	"strings"
	"testing"
)

func TestRolledSBACategory(t *testing.T) {
	c, err := loadTrading("")
	if err != nil {
		t.Fatal(err)
	}
	for i := range c.Bonds {
		c.Bonds[i].SBACategory = SBAAcceptable
	}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12, OpeningCash: 1e6, SnapshotMonths: []int{12}, MarketValues: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, h := range r.Snapshots[0].Holdings {
		if h.Portfolio != PortfolioReinvestment && h.SBACategory != SBAAcceptable {
			t.Fatalf("lost snapshot category: %+v", h)
		}
	}
	files, err := RolledHoldings(r, 12)
	if err != nil {
		t.Fatal(err)
	}
	var body, layout []byte
	hf, lf, _ := RolledHoldingsFiles(12)
	for _, f := range files {
		if f.Name == hf {
			body = f.Body
		}
		if f.Name == lf {
			layout = f.Body
		}
	}
	if !bytes.Contains(body, []byte("sba_category")) || !bytes.Contains(layout, []byte("sba_category")) {
		t.Fatal("rolled file omitted tag")
	}
	l, err := ParseLayout(layout, lf)
	if err != nil {
		t.Fatal(err)
	}
	bonds, _, err := ReadBondHoldings(bytes.NewReader(body), l, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range bonds {
		if strings.HasPrefix(b.ID, "reinvest") {
			continue
		}
		if b.SBACategory != SBAAcceptable { // newly bought assets have no user eligibility tag
			found := false
			for _, source := range c.Bonds {
				if source.ID == b.ID {
					found = true
				}
			}
			if found {
				t.Fatalf("lost rolled category: %+v", b)
			}
		}
	}
}

func TestRolledCategoriesAllRecordsAndAbsentBytes(t *testing.T) {
	h, l, _ := RolledHoldingsFiles(12)
	eh, el, _, _ := RolledExternalFiles(12)
	pairs := [][2]string{{h, l}, {eh, el}}
	for _, f := range RolledRecordFiles(12) {
		if f.Record == RecordMortgageHoldings || f.Record == RecordStructuredHoldings {
			pairs = append(pairs, [2]string{f.File, f.Layout})
		}
	}
	var files []RolledFile
	for _, p := range pairs {
		files = append(files, RolledFile{p[0], []byte("asset_id,market_value\na,100\nb,200\n")}, RolledFile{p[1], []byte("fields:\n  asset_id: {column: asset_id}\n  market_value: {column: market_value}\n")})
	}
	want := append([]RolledFile(nil), files...)
	untagged, err := withRolledCategories(files, nil, 12)
	if err != nil || !reflect.DeepEqual(untagged, want) {
		t.Fatal("untagged files changed")
	}
	categories := map[string][]SBACategory{}
	for _, pair := range pairs {
		categories[pair[0]] = []SBACategory{SBAApproval, SBAUncategorised}
	}
	tagged, err := withRolledCategories(files, categories, 12)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < len(tagged); i += 2 {
		if !bytes.Contains(tagged[i].Body, []byte("a,100,approval\nb,200,\n")) || !bytes.Contains(tagged[i+1].Body, []byte("sba_category: {column: sba_category}")) {
			t.Fatalf("lost record tag: %s", tagged[i].Name)
		}
	}
}

// The emitted row order, not an identifier lookup, owns each category. A
// custom strategy may buy a tagged bond with the same ID as an existing one.
func TestRolledCategoryPurchasedDuplicateIdentity(t *testing.T) {
	c, err := loadTrading("")
	if err != nil {
		t.Fatal(err)
	}
	id := c.Bonds[0].ID
	c.Bonds[0].SBACategory = SBAApproval
	strategy := scripted{purchases: func(m int, _ *State) []Purchase {
		if m != 1 {
			return nil
		}
		tagged := buy(c, 0, m, 1000)
		tagged.Bond.ID = id
		tagged.Bond.SBACategory = SBALimited
		blank := buy(c, 0, m, 2000)
		blank.Bond.ID = id
		return []Purchase{tagged, blank}
	}}
	r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 2, OpeningCash: 1e6, Strategy: strategy, MarketValues: true, SnapshotMonths: []int{2}})
	if err != nil {
		t.Fatal(err)
	}
	// Trade execution disambiguates IDs. Simulate colliding IDs from separate
	// source portfolios in the snapshot without changing their actual tags.
	for i := range r.Snapshots[0].Holdings {
		h := &r.Snapshots[0].Holdings[i]
		if strings.HasPrefix(h.ID, id+"#") {
			h.ID = id
		}
	}
	files, err := RolledHoldings(r, 2)
	if err != nil {
		t.Fatal(err)
	}
	hf, lf, _ := RolledHoldingsFiles(2)
	var body, layout []byte
	for _, f := range files {
		if f.Name == hf {
			body = f.Body
		}
		if f.Name == lf {
			layout = f.Body
		}
	}
	if _, err := ParseLayout(layout, lf); err != nil {
		t.Fatal(err)
	}
	rows, err := csv.NewReader(bytes.NewReader(body)).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	idCol, categoryCol := slices.Index(rows[0], "asset_id"), slices.Index(rows[0], "sba_category")
	var got []string
	for _, row := range rows[1:] {
		if row[idCol] == id {
			got = append(got, row[categoryCol])
		}
	}
	if !reflect.DeepEqual(got, []string{"approval", "limited", ""}) {
		t.Fatalf("emitted categories %v", got)
	}
}
