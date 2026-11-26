package assets

import (
	"slices"
	"strings"
	"testing"
)

func TestSBACategoryHoldings(t *testing.T) {
	for _, cat := range []*struct{ record string }{{RecordBondHoldings}, {RecordExternalHoldings}, {RecordMortgageHoldings}, {RecordStructuredHoldings}} {
		var found bool
		for _, catalogue := range Catalogues() {
			if catalogue.RecordName() == cat.record {
				found = catalogue.Field("sba_category") >= 0
			}
		}
		if !found {
			t.Errorf("%s missing SBA category", cat.record)
		}
	}
	fields := []string{"asset_id", "coupon_type", "par", "book_value", "market_value", "coupon_rate", "maturity_date", "sba_category"}
	layout := layoutOf(t, RecordBondHoldings, fields, "")
	for _, category := range []string{"ACCEPTABLE", "approval", "limited", "not_eligible", ""} {
		bonds, _, err := ReadBondHoldings(strings.NewReader(strings.Join(fields, ",")+"\nb,fixed,100,100,100,0,2030-01-31,"+category+"\n"), layout, nil)
		if err != nil || len(bonds) != 1 {
			t.Fatalf("%s: %v", category, err)
		}
		if bonds[0].SBACategory.String() != strings.ToLower(category) {
			t.Fatalf("category %q", bonds[0].SBACategory)
		}
	}
	if _, _, err := ReadBondHoldings(strings.NewReader(strings.Join(fields, ",")+"\nb,fixed,100,100,100,0,2030-01-31,invented\n"), layout, nil); err == nil || !strings.Contains(err.Error(), "sba_category") {
		t.Fatalf("invalid category: %v", err)
	}
	without := layoutOf(t, RecordBondHoldings, fields[:7], "")
	bonds, _, err := ReadBondHoldings(strings.NewReader(strings.Join(fields[:7], ",")+"\nb,fixed,100,100,100,0,2030-01-31\n"), without, nil)
	if err != nil || bonds[0].SBACategory != SBAUncategorised {
		t.Fatalf("unmapped category: %v", err)
	}
}

func TestFilterHoldings(t *testing.T) {
	config := &Config{Bonds: []Bond{
		{ID: "a", SBACategory: SBAAcceptable, MarketValue: 10},
		{ID: "b", SBACategory: SBAApproval, MarketValue: 20},
		{ID: "c", SBACategory: SBALimited, MarketValue: 30},
		{ID: "d", SBACategory: SBANotEligible, MarketValue: 40},
		{ID: "blank", MarketValue: 50},
	}}
	filtered, summary, err := config.FilterHoldings(&HoldingsFilter{Field: "sba_category", Keep: []string{"ACCEPTABLE", "approval"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(summary.KeptIDs, []string{"a", "b"}) || summary.ExcludedCount != 3 || summary.ExcludedMarketValue != 120 || summary.BlankCount != 1 || summary.BlankMarketValue != 50 {
		t.Fatalf("summary %+v", summary)
	}
	if len(filtered.Bonds) != 2 || len(config.Bonds) != 5 {
		t.Fatalf("filtered/source holdings: %d/%d", len(filtered.Bonds), len(config.Bonds))
	}
	filtered.Bonds[0].MarketValue = 999
	if config.Bonds[0].MarketValue != 10 {
		t.Fatal("filter mutated original holdings")
	}
	// All but these (drop): a blank field is held, only the listed values are left out.
	config.Bonds = append(config.Bonds, Bond{ID: "e", SBACategory: SBANotEligible, MarketValue: 5})
	filtered, summary, err = config.FilterHoldings(&HoldingsFilter{Field: "sba_category", Drop: []string{"Not_Eligible"}})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(summary.KeptIDs, []string{"a", "b", "c", "blank"}) || len(filtered.Bonds) != 4 || summary.ExcludedCount != 2 || summary.ExcludedMarketValue != 45 || summary.BlankCount != 0 || summary.BlankMarketValue != 0 {
		t.Fatalf("drop summary %+v", summary)
	}
	if got := HoldingsFilterValueLabel("sba_category", "not_eligible"); got != "not eligible" {
		t.Fatalf("value label %q", got)
	}
	if _, _, err := config.FilterHoldings(&HoldingsFilter{Field: "invented"}); err == nil {
		t.Fatal("unknown filter field accepted")
	}
}
