package assumptions

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// juvenileFiles are the shipped select tables whose smoker-distinct and
// preferred blocks gained rows below their first published issue age
// (OT1d; tools/build_select_tables.sh): that age, and the SHA-256 of the
// file as shipped before, which the file with those rows taken out must
// still have.
var juvenileFiles = []struct {
	file   string
	first  int // the dedicated blocks' first published issue age
	before string
}{
	{"2001_cso_anb.csv", 16, "9717ea228cf759d393f8e57b4844b81e77a710e3332a2097fcd4acc33fc555e4"},
	{"2001_cso_alb.csv", 16, "458b500e5c38162d0c80ac1fd69f9d597ab3892d939666613125e082eb791fc3"},
	{"2017_cso_loaded_anb.csv", 18, "4e4944b1bcb672f802b98ec4a3d25d6b2f6c73ded519987993d48b03cb229297"},
	{"2017_cso_loaded_alb.csv", 18, "37215377763f6ef4b83bae31fbbcdb6a3c6522366b59c40583cd320b6c31234f"},
	{"2015_vbt_anb.csv", 18, "9b1f11ba7c495506f00f7486ad0f71966a3ea81b6cba76a3b79c3ba957cf5438"},
}

// OT1d test 2: every rate the files held before is unchanged. Taking the
// added rows out (a block with a smoker status, an issue age below the
// block's first published one) gives back the file shipped before, byte for
// byte; and the added rows are exactly issue ages 0 to that age less one in
// every such block.
func TestShippedTablesKeepOldCells(t *testing.T) {
	for _, c := range juvenileFiles {
		raw, err := os.ReadFile("../tables/USA_Mortality/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		_, body, _, err := yamlx.TableMetadataReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		rows, err := yamlx.NewCSVReader(body).ReadAll()
		if err != nil {
			t.Fatal(err)
		}
		header := rows[0]
		smoker, policyYear, age := -1, -1, -1
		for i, h := range header {
			switch h {
			case "smoker":
				smoker = i
			case "issue_age":
				age = i
			case "policy_year":
				policyYear = i
			}
		}
		if smoker < 0 || age < 0 || policyYear < 0 {
			t.Fatalf("%s: header %v has no smoker, issue age or policy year column", c.file, header)
		}
		tbl, err := LoadSelectUltimateCSV("../tables/USA_Mortality/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		// Restore the original wide coordinates to check the historical
		// byte digest, copying the published cell text from the long grid.
		var kept bytes.Buffer
		kept.WriteString(strings.Join(header[:policyYear], ","))
		for y := 1; y <= tbl.SelectPeriod; y++ {
			fmt.Fprint(&kept, ",dur", y)
		}
		kept.WriteString(",ultimate\n")
		added := map[string]int{}
		for _, cells := range rows[1:] {
			x, err := strconv.Atoi(cells[age])
			if err != nil {
				t.Fatalf("%s: issue age %q", c.file, cells[age])
			}
			y, err := strconv.Atoi(cells[policyYear])
			if err != nil {
				t.Fatalf("%s: policy year %q", c.file, cells[policyYear])
			}
			if cells[smoker] != "" && x < c.first {
				if y == 1 {
					added[strings.Join(cells[:age], ",")]++
				}
				continue
			}
			if y == 1 {
				kept.WriteString(strings.Join(cells[:policyYear], ","))
			}
			kept.WriteByte(',')
			kept.WriteString(cells[policyYear+1])
			if y == tbl.SelectPeriod+1 {
				kept.WriteByte('\n')
			}
		}
		sum := sha256.Sum256(kept.Bytes())
		if got := hex.EncodeToString(sum[:]); got != c.before {
			t.Errorf("%s without the added rows: SHA-256 %s, want the file shipped before, %s", c.file, got, c.before)
		}
		dedicated := 0
		for _, n := range added {
			dedicated++
			if n != c.first {
				t.Errorf("%s: a block with %d added rows, want %d (issue ages 0 to %d)", c.file, n, c.first, c.first-1)
			}
		}
		if want := len(tbl.Blocks()) - 2; dedicated != want {
			t.Errorf("%s: %d blocks with added rows, want %d (every block but the two composites)", c.file, dedicated, want)
		}
	}
}

// OT1d test 1: in every smoker-distinct and preferred block, a row below
// the block's first published issue age reads the same sex's composite
// block while the attained age is below that age, and the block's own table
// from there: on the 2017 CSO and the 2015 VBT, whose tables have no rows
// for those issue ages, the block's ultimate rate at the attained age (the
// same rate an older issue age reads there); on the 2001 CSO the SOA's own
// select rates for the issue age. The rates pinned below are the SOA's,
// copied from the XTbML (https://mort.soa.org/data/t<number>.xml).
func TestShippedJuvenileRows(t *testing.T) {
	for _, c := range juvenileFiles {
		tbl, err := LoadSelectUltimateCSV("../tables/USA_Mortality/" + c.file)
		if err != nil {
			t.Fatal(err)
		}
		for _, k := range tbl.blocks.order {
			if k.Smoker == "" {
				continue
			}
			b := tableBlock(t, tbl, k)
			comp := tableBlock(t, tbl, TableKey{Sex: k.Sex})
			if b.MinIssueAge != 0 {
				t.Errorf("%s %+v: first issue age %d, want 0", c.file, k, b.MinIssueAge)
				continue
			}
			for x := 0; x < c.first; x++ {
				if _, err := b.QxStrict(x, 1); err != nil {
					t.Errorf("%s %+v issue age %d: %v", c.file, k, x, err)
				}
				for y := 1; x+y-1 <= b.LastAge(); y++ {
					a := x + y - 1
					got := b.Qx(x, y)
					switch {
					case a < c.first:
						if want := comp.Qx(x, y); got != want {
							t.Errorf("%s %+v issue age %d year %d (age %d): q = %g, want the composite's %g", c.file, k, x, y, a, got, want)
						}
					case a >= c.first+b.SelectPeriod:
						// The ultimate rate at the attained age, as the first published row reads it.
						if want := b.Qx(c.first, a-c.first+1); got != want {
							t.Errorf("%s %+v issue age %d year %d (age %d): q = %g, want the block's ultimate %g", c.file, k, x, y, a, got, want)
						}
					case c.first == 18:
						// No rows of its own: one ultimate rate per attained age, whatever the issue age.
						if want := b.Qx(0, a+1); got != want {
							t.Errorf("%s %+v issue age %d year %d (age %d): q = %g, want %g as at issue age 0", c.file, k, x, y, a, got, want)
						}
					}
				}
			}
		}
	}

	ns, sm := Nonsmoker, Smoker
	for _, w := range []struct {
		file           string
		k              TableKey
		issueAge, year int
		q              float64
	}{
		// 2001 CSO male nonsmoker ANB (table 1137; composite 1136).
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 1, 0.00097},   // composite, age 0
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 16, 0.00061},  // composite, age 15
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 17, 0.00074},  // 1137's own select, age 16
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 25, 0.00097},  // 1137's own (composite: 0.00105)
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 26, 0.00098},  // 1137's ultimate at 25
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 15, 1, 0.00038},  // composite, age 15
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 15, 2, 0.00064},  // 1137's own, age 16
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: ns}, 15, 26, 0.00146}, // 1137's ultimate at 40
		// 2001 CSO male smoker residual standard ANB (table 1080).
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: sm, UWClass: Standard}, 3, 13, 0.00047}, // composite, age 15
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: sm, UWClass: Standard}, 3, 14, 0.00079}, // 1080's own, age 16 (composite: 0.00066)
		{"2001_cso_anb.csv", TableKey{Sex: Male, Smoker: sm, UWClass: Standard}, 3, 30, 0.00203}, // 1080's ultimate at 32
		// 2001 CSO female smoker preferred ALB (table 1104; composite 1515).
		{"2001_cso_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Preferred}, 10, 6, 0.00032},  // composite, age 15
		{"2001_cso_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Preferred}, 10, 7, 0.00028},  // 1104's own, age 16 (composite: 0.00034)
		{"2001_cso_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Preferred}, 10, 26, 0.00117}, // 1104's ultimate at 35
		// 2017 CSO male nonsmoker ANB (table 3291; composite 3287).
		{"2017_cso_loaded_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 18, 0.00069},  // composite, age 17
		{"2017_cso_loaded_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 19, 0.00083},  // 3291's ultimate at 18
		{"2017_cso_loaded_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 26, 0.00085},  // 3291's ultimate at 25
		{"2017_cso_loaded_anb.csv", TableKey{Sex: Male, Smoker: ns}, 17, 1, 0.00069},  // composite, age 17
		{"2017_cso_loaded_anb.csv", TableKey{Sex: Male, Smoker: ns}, 17, 26, 0.00161}, // 3291's ultimate at 42
		// 2017 CSO female smoker residual standard ALB (table 3318; composite 3290).
		{"2017_cso_loaded_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Standard}, 5, 13, 0.00033}, // composite, age 17
		{"2017_cso_loaded_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Standard}, 5, 14, 0.00042}, // 3318's ultimate at 18 (composite: 0.00033)
		{"2017_cso_loaded_alb.csv", TableKey{Sex: Female, Smoker: sm, UWClass: Standard}, 5, 26, 0.00059}, // 3318's ultimate at 30
		// 2015 VBT male nonsmoker (table 3265; unismoke 3273) and female smoker (3268; 3274).
		{"2015_vbt_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 18, 0.00057},   // unismoke, age 17
		{"2015_vbt_anb.csv", TableKey{Sex: Male, Smoker: ns}, 0, 19, 0.00069},   // 3265's ultimate at 18 (unismoke: 0.00072)
		{"2015_vbt_anb.csv", TableKey{Sex: Male, Smoker: ns}, 17, 26, 0.00136},  // 3265's ultimate at 42
		{"2015_vbt_anb.csv", TableKey{Sex: Female, Smoker: sm}, 9, 9, 0.00026},  // unismoke, age 17
		{"2015_vbt_anb.csv", TableKey{Sex: Female, Smoker: sm}, 9, 26, 0.00065}, // 3268's ultimate at 34
	} {
		tbl, err := LoadSelectUltimateCSV("../tables/USA_Mortality/" + w.file)
		if err != nil {
			t.Fatal(err)
		}
		if q := tableBlock(t, tbl, w.k).Qx(w.issueAge, w.year); q != w.q {
			t.Errorf("%s %+v issue age %d year %d: q = %g, want %g", w.file, w.k, w.issueAge, w.year, q, w.q)
		}
	}
}
