package projection

import (
	"io"
	"math"
	"strings"
	"testing"
	"time"
)

// The fund by deposit year file: shares read in order, a policy whose shares
// do not sum to 1 scaled and flagged, a policy of zero shares blank.
func TestReadFundByDepositYear(t *testing.T) {
	text := "\ufeffid,deposit_year,fund_share\nA,2015,0.5\nA,2020,0.5\nB,2018,2\nB,2019,2\nC,2010,0\n\nD, 2021 , 0.25\n"
	f, err := ReadFundByDepositYear(strings.NewReader(text), "fund.csv")
	if err != nil {
		t.Fatal(err)
	}
	a, scaled := f.Of("A").SharesOf(), f.Of("A").Scaled
	if scaled || len(a) != 2 || a[0] != (DepositShare{2015, 0.5}) || a[1] != (DepositShare{2020, 0.5}) {
		t.Errorf("A: %v scaled %v", a, scaled)
	}
	b, scaled := f.Of("B").SharesOf(), f.Of("B").Scaled
	if !scaled || len(b) != 2 || b[0].Share != 0.5 || b[1].Share != 0.5 {
		t.Errorf("B: %v scaled %v, want halves, scaled", b, scaled)
	}
	if c := f.Of("C"); c != nil {
		t.Errorf("C (all zero): %v, want blank", c)
	}
	if d, scaled := f.Of("D").SharesOf(), f.Of("D").Scaled; !scaled || len(d) != 1 || d[0] != (DepositShare{2021, 1}) {
		t.Errorf("D: %v scaled %v, want 2021 whole, scaled", d, scaled)
	}
	if e := f.Of("E"); e != nil {
		t.Errorf("E (no rows): %v", e)
	}
	var none *FundByDepositYear
	if none.Of("A") != nil || none.Of("A").SharesOf() != nil {
		t.Error("no file: shares")
	}
	for name, bad := range map[string]string{
		"header":      "policy,year,share\n",
		"year":        "id,deposit_year,fund_share\nA,20x5,1\n",
		"share":       "id,deposit_year,fund_share\nA,2015,half\n",
		"infinite":    "id,deposit_year,fund_share\nA,2015,Inf\n",
		"negative":    "id,deposit_year,fund_share\nA,2015,-0.1\n",
		"twice":       "id,deposit_year,fund_share\nA,2015,0.5\nA,2015,0.5\n",
		"blank id":    "id,deposit_year,fund_share\n,2015,1\n",
		"extra cells": "id,deposit_year,fund_share\nA,2015,1,x\n",
	} {
		if _, err := ReadFundByDepositYear(strings.NewReader(bad), "fund.csv"); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if _, err := ReadFundByDepositYear(strings.NewReader("id,deposit_year,fund_share\nA,2015,Inf\n"), "fund.csv"); err == nil || !strings.Contains(err.Error(), "is not a finite number") {
		t.Errorf("infinite: %v", err)
	}
}

// The in-force reader gives each record its shares and counts the records
// with none and the records scaled; with no file set, nothing.
func TestInforceReaderFundByDepositYear(t *testing.T) {
	f, err := ReadFundByDepositYear(strings.NewReader("id,deposit_year,fund_share\nA,2015,0.3\nA,2020,0.3\n"), "fund.csv")
	if err != nil {
		t.Fatal(err)
	}
	l := parseLayout(t, "name: fund\nfile: {type: delimited, header: true}\nfields:\n  id: {column: id}\n  sex: {column: sex}\n"+
		"  issue_age: {column: age}\n  issue_date: {column: date, date_format: YYYY-MM-DD}\n  account_value: {column: av}\n")
	rows := "id,sex,age,date,av\nA,M,50,2015-01-01,1000\nB,F,55,2016-01-01,2000\nC,F,55,2016-01-01,2000\n"
	for _, set := range []bool{true, false} {
		ir, err := NewInforceReader(strings.NewReader(rows), l)
		if err != nil {
			t.Fatal(err)
		}
		ir.SetValuationDate(time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC))
		if err := ir.SetProduct(ProductFDA); err != nil {
			t.Fatal(err)
		}
		if set {
			ir.SetFundByDepositYear(f)
		}
		got := map[string][]DepositShare{}
		for {
			mp, err := ir.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			got[mp.ID] = mp.AccountValue.FundByDepositYear.SharesOf()
		}
		if len(got) != 3 {
			t.Fatalf("set %v: read %d records", set, len(got))
		}
		blank, scaled := ir.FundByDepositYearCounts()
		if !set {
			if got["A"] != nil || blank != 0 || scaled != 0 {
				t.Errorf("no file: A %v, counts %d %d", got["A"], blank, scaled)
			}
			continue
		}
		if a := got["A"]; len(a) != 2 || math.Abs(a[0].Share-0.5) > 1e-15 || a[1].Year != 2020 {
			t.Errorf("A: %v", a)
		}
		if got["B"] != nil || got["C"] != nil || blank != 2 || scaled != 1 {
			t.Errorf("B %v C %v, counts blank %d scaled %d; want none, 2, 1", got["B"], got["C"], blank, scaled)
		}
	}
}

// Records with different shares never group together.
func TestGroupKeyFundByDepositYear(t *testing.T) {
	a := []DepositShare{{2015, 0.5}, {2020, 0.5}}
	b := []DepositShare{{2015, 0.4}, {2020, 0.6}}
	if depositSharesText(a) == depositSharesText(b) || depositSharesText(nil) != "" {
		t.Error("shares text")
	}
}
