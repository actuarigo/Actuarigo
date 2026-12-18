package projection

// The fund by deposit year (UC2f): an optional in-force file of a deferred
// annuity line, one row per policy and calendar year of deposit, giving the
// share of the policy's valuation-date fund that came from that year's
// money. The US statutory change-in-fund basis values each share on its own
// year's valuation rates (reserves/us_stat_carvm_cif.go).
//
// Columns, in this order (a header row, then the rows):
//
//	id,deposit_year,fund_share
//
// id is the in-force record's policy number, deposit_year a calendar year,
// fund_share a decimal share of the fund (0.25, not 25%). One value per
// column. Blank: a policy with no rows (or a line with no file) has its whole
// fund from its issue year. A policy whose shares do not sum to 1 is scaled
// to 1 and counted; one whose shares are all 0 is blank. A row whose share
// is 0 holds no fund and is dropped. A positive share's year is from the
// policy's issue year to the valuation year (InforceReader.Next refuses
// another).

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// DepositShare is one deposit year's share of a policy's valuation-date fund.
type DepositShare struct {
	Year  int
	Share float64
}

// DepositYears is one policy's fund by deposit year: its shares in the
// file's order, summing to 1, and whether the file's shares were scaled to
// do so. A record carries a pointer to it (AccountValueTerms), shared by
// every record of the policy, so that the model point stays one word larger.
type DepositYears struct {
	Shares []DepositShare
	Scaled bool
}

// FundByDepositYear is a line's fund by deposit year, by policy.
type FundByDepositYear struct {
	policies map[string]*DepositYears
}

// fundShareTolerance is how far a policy's shares may sum from 1 and be
// taken as summing to 1 (rounding in the file).
const fundShareTolerance = 1e-9

// fundByDepositYearHeader is the file's header.
const fundByDepositYearHeader = "id,deposit_year,fund_share"

// LoadFundByDepositYear reads the fund by deposit year file at path.
func LoadFundByDepositYear(path string) (*FundByDepositYear, error) {
	f, err := yamlx.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return ReadFundByDepositYear(f, path)
}

// ReadFundByDepositYear reads a fund by deposit year file; name names it in
// errors.
func ReadFundByDepositYear(r io.Reader, name string) (*FundByDepositYear, error) {
	h, err := yamlx.ReadHeadedCSV(r, name, fundByDepositYearHeader, "id", "deposit_year", "fund_share")
	if err != nil {
		return nil, err
	}
	h.Max = 3
	f := &FundByDepositYear{policies: map[string]*DepositYears{}}
	for {
		row, err := h.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, err
		}
		id := strings.TrimSpace(row[0])
		if id == "" {
			return nil, h.Errorf("line %d: the policy number is blank", h.Line())
		}
		year, err := strconv.Atoi(strings.TrimSpace(row[1]))
		if err != nil || year < 1800 || year > 2300 {
			return nil, h.Errorf("line %d: deposit year %q is not a calendar year", h.Line(), row[1])
		}
		share, err := yamlx.ParseFinite(strings.TrimSpace(row[2]))
		switch {
		case errors.Is(err, yamlx.ErrNotFinite):
			return nil, h.Errorf("line %d: share %q is not a finite number", h.Line(), row[2])
		case err != nil:
			return nil, h.Errorf("line %d: share %q is not a number", h.Line(), row[2])
		case share < 0:
			return nil, h.Errorf("line %d: share %v is below 0", h.Line(), share)
		}
		d := f.policies[id]
		if d == nil {
			d = &DepositYears{}
			f.policies[id] = d
		}
		for _, s := range d.Shares {
			if s.Year == year {
				return nil, h.Errorf("line %d: policy %s has deposit year %d twice", h.Line(), id, year)
			}
		}
		d.Shares = append(d.Shares, DepositShare{Year: year, Share: share})
	}
	for id, d := range f.policies {
		sum := 0.0
		kept := d.Shares[:0]
		for _, s := range d.Shares {
			if s.Share > 0 { // an empty deposit year has nothing to value
				kept = append(kept, s)
				sum += s.Share
			}
		}
		d.Shares = kept
		switch {
		case !(sum > 0):
			delete(f.policies, id) // every share 0: the blank
		case math.Abs(sum-1) > fundShareTolerance:
			for i := range d.Shares {
				d.Shares[i].Share /= sum
			}
			d.Scaled = true
		}
	}
	return f, nil
}

// Of is policy id's fund by deposit year; nil: none, the whole fund from
// the issue year.
func (f *FundByDepositYear) Of(id string) *DepositYears {
	if f == nil {
		return nil
	}
	return f.policies[id]
}

// checkDates refuses a positive share of record mp dated before its issue
// year or, with a valuation date, after the valuation year.
func (d *DepositYears) checkDates(mp *ModelPoint, valuation time.Time) error {
	if d == nil || mp.IssueDate.IsZero() {
		return nil
	}
	first, last := mp.IssueDate.Year(), 0
	if !valuation.IsZero() {
		last = valuation.Year()
	}
	for _, s := range d.Shares {
		if s.Year < first || (last > 0 && s.Year > last) {
			span := fmt.Sprintf("from its issue year %d", first)
			if last > 0 {
				span = fmt.Sprintf("between its issue year %d and the valuation year %d", first, last)
			}
			return fmt.Errorf("%s: the fund by deposit year gives deposit year %d, not %s", mp.ID, s.Year, span)
		}
	}
	return nil
}

// SharesOf is d's shares; nil for none (d nil).
func (d *DepositYears) SharesOf() []DepositShare {
	if d == nil {
		return nil
	}
	return d.Shares
}

// depositSharesText is shares as group key text ("" for none).
func depositSharesText(ss []DepositShare) string {
	if len(ss) == 0 {
		return ""
	}
	var b strings.Builder
	for _, s := range ss {
		fmt.Fprintf(&b, "%d:%s|", s.Year, strconv.FormatFloat(s.Share, 'g', -1, 64))
	}
	return b.String()
}
