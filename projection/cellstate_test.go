package projection

import (
	"slices"
	"testing"
)

// stateNotOnList are the in-force fields declared in the "values" section
// (balances and states at the valuation date) that CellStateFields does not
// list, each with why. The in-force field table has no "state" flag (its
// section is the product page's grouping, and some listed state fields sit
// in "details"), so the list stays hand-kept and this test ties it to the
// table (TD1d).
//
// The first two are choices made at issue, not state. The rest are state a
// rolled snapshot writes (their help says so) or that a seasoned policy
// carries; none is on CellStateFields today, so a cells file that maps one
// reads it as known at issue, a known gap.
var stateNotOnList = map[string]string{
	"strategies":                          "the strategies held are chosen at issue, not state",
	"strategy_premium_allocation":         "the split of new premium is chosen at issue, not state",
	"commission_paid":                     "known gap: commission paid to date is state",
	"premiums_paid":                       "known gap: premiums paid to date is state",
	"eti_amount":                          "known gap: extended term cover is state",
	"eti_expiry_month":                    "known gap: extended term cover is state",
	"eti_endowment":                       "known gap: extended term cover is state",
	"premium_credit_held":                 "known gap: held premium credit is state",
	"glwb_roll_up_years":                  "known gap: GLWB roll-up progress is state",
	"loan_collateral":                     "known gap: loan collateral is state",
	"sg_lost_guarantees":                  "known gap: secondary guarantee status is state",
	"sg_failed_last_test":                 "known gap: secondary guarantee status is state",
	"grace_months_in_default":             "known gap: grace period state",
	"grace_arrears_fees":                  "known gap: grace period state",
	"grace_arrears_coi":                   "known gap: grace period state",
	"glwb_guaranteed_amount":              "known gap: GLWB state",
	"glwb_utilization_reached":            "known gap: GLWB state",
	"glwb_roll_up_base":                   "known gap: GLWB state",
	"premium_face":                        "known gap: rolled snapshot state",
	"strategy_average_sum":                "known gap: index term state",
	"strategy_average_months":             "known gap: index term state",
	"strategy_average_start":              "known gap: index term state",
	"glwb_withdrawing_policies":           "known gap: GLWB state",
	"glwb_withdrawing_values":             "known gap: GLWB state",
	"glwb_withdrawing_base":               "known gap: GLWB state",
	"glwb_withdrawing_amount":             "known gap: GLWB state",
	"glwb_withdrawing_roll_up_base":       "known gap: GLWB state",
	"glwb_withdrawing_minimum_cash_value": "known gap: GLWB state",
}

// stateInDetails are the fields on CellStateFields that the table puts in
// the "details" section, not "values": a date or a payment basis, or a rate,
// that describes the policy's state at the valuation date. The test requires
// each on the list, and every other listed "details" field to be named here.
var stateInDetails = []string{"payment_basis", "first_payment_date", "loan_rate"}

// CellStateFields names only declared in-force fields, each once, and every
// in-force field the table puts in its "values" section is on the list or on
// stateNotOnList with its reason: a new state field left off both would be
// read from a new-sales file as if it were known at issue.
func TestCellStateFieldsTieToTheFieldTable(t *testing.T) {
	seen := map[string]bool{}
	for _, n := range CellStateFields {
		if fieldNumber(n) < 0 {
			t.Errorf("CellStateFields (projection/cells.go) names %q, which is not a field of inforceFields (projection/inforce.go)", n)
		}
		if seen[n] {
			t.Errorf("CellStateFields lists %q twice", n)
		}
		seen[n] = true
		if _, both := stateNotOnList[n]; both {
			t.Errorf("%q is on CellStateFields and on stateNotOnList (cellstate_test.go): remove it from the test's list", n)
		}
	}
	for _, f := range inforceFields {
		_, listedOff := stateNotOnList[f.name]
		if f.section == sectionValues && !seen[f.name] && !listedOff {
			t.Errorf("in-force field %q is in the Policy values section (inforceFields, projection/inforce.go) but is on neither CellStateFields (projection/cells.go) nor stateNotOnList (cellstate_test.go): add it to one", f.name)
		}
	}
	for _, n := range stateInDetails {
		if !seen[n] {
			t.Errorf("%q is a state field in the Details section (stateInDetails, cellstate_test.go) but is not on CellStateFields (projection/cells.go)", n)
		}
	}
	for _, n := range CellStateFields {
		if i := fieldNumber(n); i >= 0 && inforceFields[i].section == sectionDetails && !slices.Contains(stateInDetails, n) {
			t.Errorf("CellStateFields lists %q, which inforceFields puts in the Details section: name it in stateInDetails (cellstate_test.go)", n)
		}
	}
	for n := range stateNotOnList {
		if i := fieldNumber(n); i < 0 || inforceFields[i].section != sectionValues {
			t.Errorf("stateNotOnList (cellstate_test.go) names %q, which is not a field in the Policy values section", n)
		}
	}
	if !slices.Contains(CellStateFields, "account_value") {
		t.Error("CellStateFields lost account_value")
	}
}
