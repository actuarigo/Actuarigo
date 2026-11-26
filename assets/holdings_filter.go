package assets

import (
	"fmt"
	"slices"
	"strings"
)

// HoldingsFilter selects a starting portfolio; it never changes the source config.
// Values are matched case-insensitively. With Keep, a holding is held only
// when its field is one of Keep's values: a blank field is always excluded.
// With Drop (all but these), a holding is held unless its field is one of
// Drop's values: a blank field is held. A filter gives one of the two; Drop
// wins when it is not empty.
type HoldingsFilter struct {
	Field string
	Keep  []string
	Drop  []string
}

// HoldingSelection describes the assets a filter kept and excluded at clean
// market value. The blank count and value are the excluded holdings whose
// field is blank (none under Drop).
type HoldingSelection struct {
	KeptIDs             []string
	ExcludedCount       int
	ExcludedMarketValue float64
	BlankCount          int
	BlankMarketValue    float64
}

// CheckHoldingsFilterField rejects a field that the filter cannot read.
func CheckHoldingsFilterField(field string) error {
	if !slices.Contains([]string{"sba_category", "segment", "asset_id", "rating", "asset_class", "portfolio", "statement_schedule"}, field) {
		return fmt.Errorf("holdings filter field %q is not a supported holdings text field", field)
	}
	return nil
}

// HoldingsFilterFieldLabel is a holdings filter field in plain words, for
// a message ("SBA category").
func HoldingsFilterFieldLabel(field string) string {
	if l, ok := map[string]string{"sba_category": "SBA category", "asset_id": "asset ID", "asset_class": "asset class", "statement_schedule": "statement schedule"}[field]; ok {
		return l
	}
	return field
}

// HoldingsFilterValueLabel is a holdings filter value in plain words, for a
// message ("not eligible").
func HoldingsFilterValueLabel(field, value string) string {
	if field == sbaCategoryField.Name {
		return strings.ReplaceAll(value, "_", " ")
	}
	return value
}

func holdingFilterValue(b *Bond, field string) string {
	switch field {
	case "sba_category":
		return b.SBACategory.String()
	case "segment":
		return b.Segment
	case "asset_id":
		return b.ID
	case "rating":
		return b.Rating
	case "asset_class":
		return b.AssetClass
	case "portfolio":
		return b.Portfolio
	case "statement_schedule":
		return b.StatementSchedule
	}
	return ""
}

// FilterHoldings returns a shallow config copy whose starting holdings are the
// selected assets. Bonds and external holdings share the same selection path.
func (c *Config) FilterHoldings(filter *HoldingsFilter) (*Config, HoldingSelection, error) {
	var selection HoldingSelection
	if filter == nil {
		return c, selection, nil
	}
	if err := CheckHoldingsFilterField(filter.Field); err != nil {
		return nil, selection, err
	}
	// held says whether a holding with this field value (trimmed) is held.
	listed := map[string]bool{}
	held := func(value string) bool { return value != "" && listed[strings.ToLower(value)] }
	values := filter.Keep
	if len(filter.Drop) > 0 {
		values = filter.Drop
		held = func(value string) bool { return !listed[strings.ToLower(value)] }
	}
	for _, value := range values {
		listed[strings.ToLower(value)] = true
	}
	cp := *c
	cp.Bonds = make([]Bond, 0, len(c.Bonds))
	for i := range c.Bonds {
		b := &c.Bonds[i]
		value := strings.TrimSpace(holdingFilterValue(b, filter.Field))
		if held(value) {
			cp.Bonds = append(cp.Bonds, *b)
			selection.KeptIDs = append(selection.KeptIDs, b.ID)
		} else {
			selection.ExcludedCount++
			selection.ExcludedMarketValue += b.MarketValue
			if value == "" {
				selection.BlankCount++
				selection.BlankMarketValue += b.MarketValue
			}
		}
	}
	return &cp, selection, nil
}
