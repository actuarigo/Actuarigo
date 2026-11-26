package assets

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func TestDuplicateAgencyRating(t *testing.T) {
	a := writeTable(t, "audit18-a.csv", "rating,wal_at_valuation,rate\nPBR5,2,0.01\nPBR6,2,0.02\n")
	f := writeTable(t, "audit18-f.csv", "rating,wal_at_valuation,spread\nPBR5,2,0\nPBR6,2,0\n")
	h := writeTable(t, "audit18-h.csv", "rating,wal_at_valuation,spread\nPBR5,2,0\nPBR6,2,0\n")
	defaults := fmt.Sprintf("defaults: {method: vm20, baseline_table: %s, current_spread_table: %s, long_term_spread_table: %s}", a, f, h)
	run := func(sp string) (*Config, *Result) {
		rows := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,moodys_rating,sp_rating\n" + fmt.Sprintf("BA,fixed,1000,1000,1000,0.05,1,2031-12-31,,,BBB,Aaa,%s\n", sp)
		c, err := costsFixture(t, rows, defaults, "")
		if err != nil {
			t.Fatal(err)
		}
		r, err := Project(c, Options{ValuationDate: c.ValuationDate, Months: 12})
		if err != nil {
			t.Fatal(err)
		}
		return c, r
	}
	c0, r0 := run("")
	c1, r1 := run("BBB")
	t.Logf("S&P BBB + Moody's Aaa: PBR=%d year1par=%.9f; identical S&P BBB copied into sp_rating: PBR=%d year1par=%.9f", c0.Bonds[0].pbr, r0.Par[11], c1.Bonds[0].pbr, r1.Par[11])
	if c0.Bonds[0].pbr != 5 {
		t.Fatal("two-agency control should round (9+1)/2 to5")
	}
	if c1.Bonds[0].pbr != 5 || math.Abs(r1.Par[11]-990) > 1e-8 {
		t.Error("an identical redundant S&P rating must not become a third agency vote or change default outgo")
	}
}

func TestAgencyVotesClosedForm(t *testing.T) {
	k, err := loadTableK("")
	if err != nil {
		t.Fatal(err)
	}
	for _, x := range []struct {
		rating, sp, moodys, fitch string
		want                      int
	}{
		{"BBB", "BBB", "", "", 9},
		{"BBB", "AA", "", "", 3},
		{"BBB", "BBB", "Aaa", "BBB", (9 + 1 + 9 + 1) / 3},
		{"BBB", "NR", "Aaa", "", 1},
	} {
		b := Bond{Rating: x.rating, credit: &creditInputs{agency: [6]string{x.moodys, x.sp, x.fitch}}}
		got, err := k.pbrOf(&b, RatingsLetters)
		if err != nil || got != x.want {
			t.Fatalf("%+v got %d, %v", x, got, err)
		}
	}
}

func TestConflictingAgencyLoadWarning(t *testing.T) {
	rows := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,sp_rating\nBA,fixed,1000,1000,1000,0.05,1,2031-12-31,,,BBB,AA\n"
	c, err := costsFixture(t, rows, "defaults: {method: vm20}", "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Bonds[0].pbr != 3 {
		t.Fatalf("explicit S&P rating got %d want 3", c.Bonds[0].pbr)
	}
	count := 0
	for _, w := range c.Warnings {
		if strings.Contains(w, "1 holdings have conflicting S&P ratings") {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("want one conflict count, warnings %v", c.Warnings)
	}
}

func TestExplicitUnratedSPTakesPrecedence(t *testing.T) {
	for _, tc := range []struct {
		sp, moodys string
		want       uint8
	}{
		{"", "", 3},
		{"NR", "", 0},
		{"WR", "", 0},
		{"NR", "Aaa", 1},
		{"WR", "Aaa", 1},
	} {
		rows := "asset_id,coupon_type,par,book_value,market_value,coupon_rate,frequency,maturity_date,index,spread,rating,moodys_rating,sp_rating\n" +
			fmt.Sprintf("BA,fixed,1000,1000,1000,0.05,1,2031-12-31,,,AA,%s,%s\n", tc.moodys, tc.sp)
		c, err := costsFixture(t, rows, "defaults: {method: vm20}", "")
		if err != nil {
			t.Fatal(err)
		}
		if got := c.Bonds[0].pbr; got != tc.want {
			t.Fatalf("AA with S&P %q and Moody's %q: PBR %d, want %d", tc.sp, tc.moodys, got, tc.want)
		}
		warnings := strings.Join(c.Warnings, "\n")
		if strings.Contains(warnings, "conflicting S&P ratings") != (tc.sp != "") {
			t.Errorf("S&P %q: wrong conflict notice in %s", tc.sp, warnings)
		}
		if strings.Contains(warnings, "no PBR credit rating") != (tc.want == 0) {
			t.Errorf("S&P %q and Moody's %q: wrong no-PBR notice in %s", tc.sp, tc.moodys, warnings)
		}
	}
}
