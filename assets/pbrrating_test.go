package assets

import (
	"os"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// tableKPath is the shipped Table K (US2a §2).
const tableKPath = "../tables/USA_Assets/vm20_table_k.csv"

// tableKTyped is VM-20 Table K typed a second time from the NAIC's
// workbook (Table K Conversion to PBR Numeric Rating): each scale's codes
// for numeric ratings 1 to 20, "" where the scale has none.
var tableKTyped = map[string][20]string{
	"moodys":    {"Aaa", "Aa1", "Aa2", "Aa3", "A1", "A2", "A3", "Baa1", "Baa2", "Baa3", "Ba1", "Ba2", "Ba3", "B1", "B2", "B3", "Caa1", "Caa2", "Caa3", "Ca"},
	"sp":        {"AAA", "AA+", "AA", "AA-", "A+", "A", "A-", "BBB+", "BBB", "BBB-", "BB+", "BB", "BB-", "B+", "B", "B-", "CCC+", "CCC", "CCC-", "CC"},
	"fitch":     {"AAA", "AA+", "AA", "AA-", "A+", "A", "A-", "BBB+", "BBB", "BBB-", "BB+", "BB", "BB-", "B+", "B", "B-", "CCC+", "CCC", "CCC-", "CC"},
	"dbrs":      {"AAA", "AA high", "AA", "AA low", "A high", "A", "A low", "BBB high", "BBB", "BBB low", "BB high", "BB", "BB low", "B high", "B", "B low", "CCC high", "CCC", "CCC low", "CC"},
	"realpoint": {"AAA", "AA+", "AA", "AA-", "A+", "A", "A-", "BBB+", "BBB", "BBB-", "BB+", "BB", "BB-", "B+", "B", "B-", "CCC+", "CCC", "CCC-", "D"},
	"am_best":   {"aaa", "aa+", "aa", "aa-", "a+", "a", "a-", "bbb+", "bbb", "bbb-", "bb+", "bb", "bb-", "b+", "b", "b-", "ccc+", "ccc", "ccc-", "cc"},
	"naic":      {"1", "1", "1", "1", "1", "1", "1", "2", "2", "2", "3", "3", "3", "4", "4", "4", "5", "5", "5", "6"},
	"cm":        {"", "", "", "", "", "", "CM1", "", "", "CM2", "CM3", "CM4", "CM5", "", "", "", "", "", "", ""},
}

// TestShippedTableK reads every row of the shipped Table K back against
// the typed copy above, and its header's source line.
func TestShippedTableK(t *testing.T) {
	body, err := os.ReadFile(tableKPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{yamlx.UnvettedNote,
		"Source: NAIC, Table K Conversion to PBR Numeric Rating, https://content.naic.org/sites/default/files/inline-files/pbr_data_table_k_conversion.xlsx",
		"retrieved 2026-11-12"} {
		if !strings.Contains(string(body), s) {
			t.Errorf("header lacks %q", s)
		}
	}
	rows := 0
	for _, line := range strings.Split(string(body), "\n") {
		if line != "" && !strings.HasPrefix(line, "#") && line != "scale,rating,pbr_rating" {
			rows++
		}
	}
	want := 0
	for _, codes := range tableKTyped {
		for _, c := range codes {
			if c != "" {
				want++
			}
		}
	}
	if rows != want {
		t.Errorf("%d rows, want %d", rows, want)
	}
	k, err := loadTableK(tableKPath)
	if err != nil {
		t.Fatal(err)
	}
	for scale, codes := range tableKTyped {
		for i, code := range codes {
			n := i + 1
			switch {
			case code == "":
			case scale == "naic":
				if !containsInt(k.naic[code], n) {
					t.Errorf("naic %s lacks numeric rating %d (%v)", code, n, k.naic[code])
				}
			default:
				if got := k.byCode[scale][normCode(code)]; got != n {
					t.Errorf("%s %s: %d, want %d", scale, code, got, n)
				}
			}
		}
	}
	if len(k.naic) != 6 {
		t.Errorf("%d NAIC designations, want 6", len(k.naic))
	}
}

func containsInt(v []int, n int) bool {
	for _, x := range v {
		if x == n {
			return true
		}
	}
	return false
}

// TestPBRRating is 9.F.3: the average of the agency ratings rounded
// (halves up), the letters rating as one of them; a designation not from
// agency ratings (or with none given) its second least favourable; a
// mortgage its CM category's; below the table 21; none without any.
func TestPBRRating(t *testing.T) {
	k, err := loadTableK(tableKPath)
	if err != nil {
		t.Fatal(err)
	}
	ag := func(moodys, sp, fitch string) *creditInputs {
		return &creditInputs{agency: [6]string{moodys, sp, fitch}}
	}
	for _, c := range []struct {
		name, scheme, rating string
		credit               *creditInputs
		mortgage             bool
		want                 int
	}{
		{"letters A alone", RatingsLetters, "A", nil, false, 6},
		{"letters BBB with Moody's Baa1", RatingsLetters, "BBB", ag("Baa1", "", ""), false, 9}, // (9+8)/2 = 8.5, up to 9
		{"three agencies", RatingsLetters, "", ag("A3", "BBB+", "bbb"), false, 8},              // (7+8+9)/3
		{"DBRS spelling", RatingsLetters, "", &creditInputs{agency: [6]string{3: "aa  HIGH"}}, false, 2},
		{"below the table", RatingsLetters, "", ag("C", "D", ""), false, 21},
		{"NR is not rated", RatingsLetters, "NR", ag("", "NR", ""), false, 0},
		{"blank", RatingsLetters, "", nil, false, 0},
		{"NAIC 1, no agency ratings", RatingsNAIC, "1", nil, false, 6},
		{"NAIC 2, no agency ratings", RatingsNAIC, "2", nil, false, 9},
		{"NAIC 6 spans one", RatingsNAIC, "6", nil, false, 20},
		{"NAIC 2 from its agency ratings", RatingsNAIC, "2", ag("Baa3", "BBB-", ""), false, 10},
		{"NAIC 1 adjusted", RatingsNAIC, "1", &creditInputs{agency: [6]string{"Aaa"}, adjusted: true}, false, 6},
		{"CM2", RatingsLetters, "CM2", nil, true, 10},
	} {
		b := &Bond{ID: "X", Rating: c.rating, credit: c.credit}
		if c.mortgage {
			b.Mortgage = &MortgageTerms{}
		}
		got, err := k.pbrOf(b, c.scheme)
		if err != nil || got != c.want {
			t.Errorf("%s: %d, %v; want %d", c.name, got, err, c.want)
		}
	}
	if _, err := k.pbrOf(&Bond{credit: ag("Baa9", "", "")}, RatingsLetters); err == nil || !strings.Contains(err.Error(), "moodys_rating") {
		t.Errorf("an unknown Moody's code: %v", err)
	}
}
