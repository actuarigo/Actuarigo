package runner

// A deferred annuity line's fund by deposit year (UC2f; projection/
// depositfund.go): the file the line names (fund_by_deposit_year), read
// for each in-force read, and the run log's note on the records it gives
// no shares (each valued with its whole fund from its issue year on the
// change-in-fund basis) and the records whose shares were scaled to 1.

import (
	"fmt"

	"github.com/actuarigo/actuarigo/projection"
)

// setFundByDepositYear gives the reader the line's fund by deposit year:
// its file's, or, on a reserve basis valuing on the change-in-fund basis
// with no file, none, so that the records are counted for the note.
func (pl *preparedLine) setFundByDepositYear(src *projection.InforceReader) error {
	switch {
	case pl.line.FundByDepositYear != "":
		f, err := projection.LoadFundByDepositYear(pl.line.FundByDepositYear)
		if err != nil {
			return err
		}
		src.SetFundByDepositYear(f)
	case pl.resBasis.ChangeInFund():
		src.SetFundByDepositYear(&projection.FundByDepositYear{})
	}
	return nil
}

// fundByDepositYearNote is the run log's note on a line's fund by deposit
// year counts; "" when there is nothing to say or the line's reserve basis
// does not value on the change-in-fund basis.
func (pl *preparedLine) fundByDepositYearNote(blank, scaled int) string {
	if !pl.resBasis.ChangeInFund() || blank == 0 && scaled == 0 {
		return ""
	}
	note := fmt.Sprintf("note        %s: change-in-fund basis:", pl.line.Name)
	if blank > 0 {
		note += fmt.Sprintf(" %d records have no fund by deposit year and are valued with their whole fund from the issue year;", blank)
	}
	if scaled > 0 {
		note += fmt.Sprintf(" %d records' deposit year shares did not sum to 1 and were scaled to 1;", scaled)
	}
	return note[:len(note)-1]
}
