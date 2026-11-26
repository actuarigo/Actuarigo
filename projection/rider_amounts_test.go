package projection

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// riderFixtures are the riders fixtures, their layouts and products.
var riderFixtures = []struct {
	product, layout, data string
}{
	{ProductTerm, "actuarigo_riders.yaml", "modelpoints_riders_term.csv"},
	{ProductWholeLife, "actuarigo_riders.yaml", "modelpoints_riders_wl.csv"},
	{ProductPreneed, "actuarigo_riders.yaml", "modelpoints_riders_preneed.csv"},
	{ProductUL, "actuarigo_ul_riders.yaml", "modelpoints_riders_ul.csv"},
}

// riderEntries are a legacy riders cell's entries as name and amount
// ("" for none).
func riderEntries(cell string) (names, amounts []string) {
	if cell == "" {
		return nil, nil
	}
	for _, e := range strings.Split(cell, "|") {
		n, a, _ := strings.Cut(e, "=")
		names, amounts = append(names, n), append(amounts, a)
	}
	return names, amounts
}

// riderPairsFile is a riders fixture with its riders cell written as n
// code and amount pairs, RDR_CD_k and RDR_AMT_k (blank after the last).
func riderPairsFile(rows [][]string, n int) [][]string {
	ri := indexOf(rows[0], "riders")
	var out [][]string
	for r, row := range rows {
		o := append([]string(nil), row[:ri]...)
		names, amounts := riderEntries(row[ri])
		for k := range n {
			switch {
			case r == 0:
				o = append(o, "RDR_CD_"+strconv.Itoa(k+1), "RDR_AMT_"+strconv.Itoa(k+1))
			case k < len(names):
				o = append(o, names[k], amounts[k])
			default:
				o = append(o, "", "")
			}
		}
		out = append(out, append(o, row[ri+1:]...))
	}
	return out
}

// riderColumnsFile is a riders fixture with one column per rider name:
// its amount, Y for a rider held with no amount, blank (or, every other
// row, N or 0) for one not held.
func riderColumnsFile(rows [][]string, names []string) [][]string {
	ri := indexOf(rows[0], "riders")
	var out [][]string
	for r, row := range rows {
		o := append([]string(nil), row[:ri]...)
		held, amounts := riderEntries(row[ri])
		for j, n := range names {
			if r == 0 {
				o = append(o, n+"_AMT")
				continue
			}
			cell := []string{"", "N", "0"}[(r+j)%3]
			if k := indexOf(held, n); k >= 0 {
				cell = amounts[k]
				if cell == "" {
					cell = "Y"
				}
			}
			o = append(o, cell)
		}
		out = append(out, append(o, row[ri+1:]...))
	}
	return out
}

// The riders fixtures read the same model points from their legacy |
// cells (NAME=amount), from code and amount pairs (riders and
// rider_amounts from columns), and from one amount column per rider (the
// riders a constant list).
func TestRiderAmountsThreeForms(t *testing.T) {
	for _, fx := range riderFixtures {
		t.Run(fx.data, func(t *testing.T) {
			layoutPath, dataPath := "../testdata/inforce/"+fx.layout, "../testdata/"+fx.data
			l, err := LoadInforceLayout(layoutPath)
			if err != nil {
				t.Fatal(err)
			}
			rows := csvRows(t, dataPath)
			want, err := ReadInforce(strings.NewReader(writeCSV(t, rows)), l, fx.product)
			if err != nil {
				t.Fatal(err)
			}
			attached := 0
			for _, mp := range want {
				attached += len(mp.Riders.Attached)
			}
			if attached == 0 {
				t.Fatal("the fixture attaches no riders")
			}

			pairs := writeCSV(t, riderPairsFile(rows, 3))
			pl := riderLayout(t, layoutPath, map[string]string{
				"riders":        "{columns: [RDR_CD_1, RDR_CD_2, RDR_CD_3]}",
				"rider_amounts": "{columns: [RDR_AMT_1, RDR_AMT_2, RDR_AMT_3]}",
			})
			got, err := ReadInforce(strings.NewReader(pairs), pl, fx.product)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("pairs: model points differ:\n got %+v\nwant %+v", got, want)
			}

			var names []string
			for _, mp := range want {
				for _, a := range mp.Riders.Attached {
					if !contains(names, a.Name) {
						names = append(names, a.Name)
					}
				}
			}
			wide := writeCSV(t, riderColumnsFile(rows, names))
			cols := make([]string, len(names))
			for k, n := range names {
				cols[k] = n + "_AMT"
			}
			cl := riderLayout(t, layoutPath, map[string]string{
				"riders":        "{value: [" + strings.Join(names, ", ") + "]}",
				"rider_amounts": "{columns: [" + strings.Join(cols, ", ") + "]}",
			})
			got, err = ReadInforce(strings.NewReader(wide), cl, fx.product)
			if err != nil {
				t.Fatal(err)
			}
			// One column per rider lists the riders in the columns' order.
			for i := range got {
				g, w := got[i].Riders.Attached, want[i].Riders.Attached
				if len(g) != len(w) {
					t.Errorf("columns: %s: riders %+v, want %+v", got[i].ID, g, w)
					continue
				}
				for _, a := range w {
					k := slicesIndexRider(g, a.Name)
					if k < 0 || !reflect.DeepEqual(g[k], a) {
						t.Errorf("columns: %s: %s reads %+v, want %+v", got[i].ID, a.Name, g, a)
					}
				}
				got[i].Riders.Attached, want[i].Riders.Attached = nil, nil
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("columns: model points differ beyond the riders")
			}
		})
	}
}

func slicesIndexRider(as []RiderAttachment, name string) int {
	for k, a := range as {
		if a.Name == name {
			return k
		}
	}
	return -1
}

// A record giving its amounts both as NAME=amount and in rider_amounts is
// refused, as are amounts that do not line up with the riders and an
// amount in a pair with no rider; N leaves a rider out.
func TestRiderAmountsRefused(t *testing.T) {
	const layoutPath = "../testdata/inforce/actuarigo_riders.yaml"
	rows := csvRows(t, "../testdata/modelpoints_riders_term.csv")
	ri := indexOf(rows[0], "riders")
	base := append([]string(nil), rows[2]...) // TERM_INS=100000|ADB=250000
	withAmounts := func(riders, amounts string) string {
		hdr := append(append([]string(nil), rows[0]...), "rider_amounts")
		row := append(append([]string(nil), base...), amounts)
		row[ri] = riders
		return writeCSV(t, [][]string{hdr, row})
	}
	l := riderLayout(t, layoutPath, map[string]string{"rider_amounts": "{column: rider_amounts}"})
	for _, c := range []struct{ riders, amounts, want string }{
		{"TERM_INS=100000|ADB=250000", "100000|250000", "give them in rider_amounts only"},
		{"TERM_INS|ADB", "100000", "rider_amounts has 1 entries and riders 2"},
		{"", "100000", "riders names no rider"},
	} {
		_, err := ReadInforce(strings.NewReader(withAmounts(c.riders, c.amounts)), l, ProductTerm)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%q / %q: %v, want mention of %q", c.riders, c.amounts, err, c.want)
		}
	}
	mps, err := ReadInforce(strings.NewReader(withAmounts("TERM_INS|ADB", "100000|N")), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	if a := mps[0].Riders.Attached; len(a) != 1 || a[0].Name != "TERM_INS" || *a[0].Amount != 100000 {
		t.Errorf("N: %+v", a)
	}

	pairs := riderPairsFile(rows, 3)
	pairs[1][ri], pairs[1][ri+1], pairs[1][ri+2], pairs[1][ri+3] = "", "", "", "500"
	pl := riderLayout(t, layoutPath, map[string]string{
		"riders":        "{columns: [RDR_CD_1, RDR_CD_2, RDR_CD_3]}",
		"rider_amounts": "{columns: [RDR_AMT_1, RDR_AMT_2, RDR_AMT_3]}",
	})
	_, err = ReadInforce(strings.NewReader(writeCSV(t, pairs)), pl, ProductTerm)
	if err == nil || !strings.Contains(err.Error(), "pair 2 holds 500 with no rider") {
		t.Errorf("an amount with no rider: %v", err)
	}
}

// An ignored rider code drops its amount with it (the riders and
// rider_amounts are aligned) and keeps the policy.
func TestRiderAmountsIgnore(t *testing.T) {
	const layoutPath = "../testdata/inforce/actuarigo_riders.yaml"
	rows := csvRows(t, "../testdata/modelpoints_riders_term.csv")
	pairs := riderPairsFile(rows, 3)
	ri := indexOf(rows[0], "riders")
	pairs[4][ri+2], pairs[4][ri+3] = "CHILD", "10000" // RT30_F30_M: none, then CHILD
	pairs[2][ri+4], pairs[2][ri+5] = "CHILD", "5000"
	pl := riderLayout(t, layoutPath, map[string]string{
		"riders":        "{columns: [RDR_CD_1, RDR_CD_2, RDR_CD_3], ignore: [CHILD]}",
		"rider_amounts": "{columns: [RDR_AMT_1, RDR_AMT_2, RDR_AMT_3]}",
	})
	ir, err := NewInforceReader(strings.NewReader(writeCSV(t, pairs)), pl)
	if err != nil {
		t.Fatal(err)
	}
	if err := ir.SetProduct(ProductTerm); err != nil {
		t.Fatal(err)
	}
	var got []ModelPoint
	for {
		mp, err := ir.Next()
		if err != nil {
			break
		}
		got = append(got, mp)
	}
	l, _ := LoadInforceLayout(layoutPath)
	want, err := ReadInforce(strings.NewReader(writeCSV(t, rows)), l, ProductTerm)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("model points differ:\n got %+v\nwant %+v", got, want)
	}
	if ig := ir.Ignored(); len(ig) != 1 || ig[0].Value != "CHILD" || ig[0].Entries != 2 {
		t.Errorf("ignored: %+v", ig)
	}
}

// riderLayout is a riders layout with its riders line replaced by the
// specs given (riders, and rider_amounts beside it).
func riderLayout(t *testing.T, path string, specs map[string]string) *InforceLayout {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	for _, line := range strings.Split(string(raw), "\n") {
		name, _, _ := strings.Cut(strings.TrimSpace(line), ":")
		if name != "riders" {
			b.WriteString(line + "\n")
			continue
		}
		for _, f := range []string{"riders", "rider_amounts"} {
			if spec, ok := specs[f]; ok {
				fmt.Fprintf(&b, "  %s: %s\n", f, spec)
			} else if f == "riders" {
				b.WriteString(line + "\n")
			}
		}
	}
	l, err := ParseInforceLayout([]byte(b.String()), path)
	if err != nil {
		t.Fatal(err)
	}
	return l
}
