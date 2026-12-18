package projection

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// A secondary guarantee's end read per policy (walk finding 111): To age
// and Policy years from an in-force column, a table, three rules or five
// rules, each with and without a fallback, on the product's own file and
// in a named sensitivity's (a file extending it), project every policy of
// the ULSG test line exactly as the same end typed in for that policy.

// ulsgEndFixture is the ULSG test basis's text with its paths absolute.
func ulsgEndFixture(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile("../testdata/liability_assumptions_ulsg.yaml")
	if err != nil {
		t.Fatal(err)
	}
	td, _ := filepath.Abs("../testdata")
	tables, _ := filepath.Abs("../tables")
	r := []string{"../tables/", tables + "/"}
	for _, f := range []string{"ul_coi_select_ultimate.csv", "ul_sc_per_1000.csv", "ulsg_coi.csv", "ulsg_min_prem.csv"} {
		r = append(r, " "+f, " "+filepath.Join(td, f))
	}
	return strings.NewReplacer(r...).Replace(string(raw))
}

// nlgEnd is the fixture's shadow account guarantee's end, which the cases
// replace.
const nlgEnd = "    - name: nlg\n      kind: shadow_account\n      to_age: 100\n"

// withNLGEnd is the fixture with the nlg guarantee's end given as end (a
// YAML line, "      to_age: 92\n" or a read).
func withNLGEnd(t *testing.T, text, end string) string {
	t.Helper()
	if !strings.Contains(text, nlgEnd) {
		t.Fatal("the fixture's nlg guarantee is not as the test expects")
	}
	return strings.Replace(text, nlgEnd, "    - name: nlg\n      kind: shadow_account\n"+end, 1)
}

// ulsgEndBasis writes the text (and files, name to contents) to a new
// folder and loads it; sens writes the text as a sensitivity: the fixture
// as the product's file, the text's secondary guarantees in a file
// extending it.
func ulsgEndBasis(t *testing.T, base, text string, files map[string]string, sens bool) *assumptions.Basis {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "product.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	if sens {
		if err := os.WriteFile(path, []byte(base), 0o644); err != nil {
			t.Fatal(err)
		}
		at := strings.Index(text, "  secondary_guarantees:\n")
		if at < 0 {
			t.Fatal("no secondary_guarantees block")
		}
		path = filepath.Join(dir, "sensitivity.yaml")
		body := "extends: product.yaml\nbasis_name: ulsg_illustrative_v1\nuniversal_life:\n" + text[at:]
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	b, err := loadFixture(t, path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// sgEndCase is one source of the end: the YAML line(s) in the guarantee,
// its files, and each policy's end (0: none), with the policy's in-force
// attribute sg_end.
type sgEndCase struct {
	name  string
	end   string
	files map[string]string
	want  func(mp *ModelPoint) int
}

// sgEndCases are the four sources, each with and without a fallback, for
// the key (to_age or to_policy_year), from three distinct ends lo < mid <
// hi. Without a fallback some policies get none (a blank cell, no table
// row, no rule that matches): want 0, no guarantee for them; with one,
// the fallback (a default, a row for every policy, a catch-all rule)
// gives every policy its end.
func sgEndCases(key string, lo, mid, hi, blankAt int) []sgEndCase {
	n := strconv.Itoa
	byPlace := func(mp *ModelPoint) int { return []int{lo, mid, hi}[policyPlace(mp)%3] }
	column := func(mp *ModelPoint) int {
		if policyPlace(mp) == blankAt {
			return 0
		}
		return byPlace(mp)
	}
	columnDefault := func(mp *ModelPoint) int {
		if policyPlace(mp) == blankAt {
			return mid
		}
		return byPlace(mp)
	}
	three := func(mp *ModelPoint) int {
		switch {
		case mp.Sex == assumptions.Female:
			return mid
		case mp.PlanCode == "UL1":
			return lo
		}
		return hi
	}
	five := func(mp *ModelPoint) int {
		switch {
		case mp.Sex == assumptions.Female && mp.UWClass == assumptions.Preferred:
			return hi
		case mp.Sex == assumptions.Female:
			return mid
		case mp.PlanCode == "UL1" && mp.IssueAge < 50:
			return lo
		case mp.PlanCode == "UL1":
			return lo + 1
		}
		return hi
	}
	// Without a fallback the SGRS plan's men find no rule or row.
	noSGRS := func(f func(*ModelPoint) int) func(*ModelPoint) int {
		return func(mp *ModelPoint) int {
			if mp.Sex == assumptions.Male && mp.PlanCode == "SGRS" {
				return 0
			}
			return f(mp)
		}
	}
	rows := "sex,plan_code,value\nF,UL1," + n(mid) + "\nF,SGWD," + n(mid) + "\nF,SGRS," + n(mid) + "\nM,UL1," + n(lo) + "\nM,SGWD," + n(hi) + "\n"
	k := "      " + key + ":"
	return []sgEndCase{
		{"column", k + " {from_inforce: sg_end}\n", nil, column},
		{"column with fallback", k + " {from_inforce: sg_end, default: " + n(mid) + "}\n", nil, columnDefault},
		{"table", k + " {from_table: ends.csv}\n", map[string]string{"ends.csv": rows}, noSGRS(three)},
		{"table with fallback", k + " {from_table: ends.csv}\n", map[string]string{"ends.csv": rows + "M,SGRS," + n(hi) + "\n"}, three},
		{"three rules", k + "\n        - {sex: female, value: " + n(mid) + "}\n        - {sex: male, plan: UL1, value: " + n(lo) + "}\n        - {sex: male, plan: SGWD, value: " + n(hi) + "}\n", nil, noSGRS(three)},
		{"three rules with fallback", k + "\n        - {sex: female, value: " + n(mid) + "}\n        - {plan: UL1, value: " + n(lo) + "}\n        - {value: " + n(hi) + "}\n", nil, three},
		{"five rules", k + "\n        - {sex: female, uw_class: preferred, value: " + n(hi) + "}\n        - {sex: female, value: " + n(mid) + "}\n        - {sex: male, plan: UL1, issue_age: [0, 49], value: " + n(lo) + "}\n        - {sex: male, plan: UL1, value: " + n(lo+1) + "}\n        - {sex: male, plan: SGWD, value: " + n(hi) + "}\n", nil, noSGRS(five)},
		{"five rules with fallback", k + "\n        - {sex: female, uw_class: preferred, value: " + n(hi) + "}\n        - {sex: female, value: " + n(mid) + "}\n        - {plan: UL1, issue_age: [0, 49], value: " + n(lo) + "}\n        - {plan: UL1, value: " + n(lo+1) + "}\n        - {value: " + n(hi) + "}\n", nil, five},
	}
}

// policyPlace is a policy's place in the fixture's file, read from its
// attribute (set by the test).
func policyPlace(mp *ModelPoint) int {
	i, _ := strconv.Atoi(mp.Attrs["place"])
	return i
}

func TestSGEndPerPolicyEqualsTyped(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductUL, "../testdata/inforce/actuarigo_ulsg.yaml", "../testdata/modelpoints_ulsg.csv")
	fixture := ulsgEndFixture(t)
	project := func(b *assumptions.Basis, mp ModelPoint) Result {
		t.Helper()
		e, err := NewEngine(b, s.Config(&Line{Product: ProductUL}))
		if err != nil {
			t.Fatal(err)
		}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatalf("%s: %v", mp.ID, err)
		}
		return r
	}
	// The typed controls, one basis per end.
	typed := map[string]*assumptions.Basis{}
	control := func(t *testing.T, key string, end int) *assumptions.Basis {
		k := fmt.Sprintf("%s=%d", key, end)
		if typed[k] == nil {
			typed[k] = ulsgEndBasis(t, fixture, withNLGEnd(t, fixture, fmt.Sprintf("      %s: %d\n", key, end)), nil, false)
		}
		return typed[k]
	}
	base := ulsgEndBasis(t, fixture, fixture, nil, false)
	for _, f := range []struct {
		key         string
		lo, mid, hi int
	}{{"to_age", 76, 82, 88}, {"to_policy_year", 20, 25, 30}} {
		for _, c := range sgEndCases(f.key, f.lo, f.mid, f.hi, 4) {
			for _, sens := range []bool{false, true} {
				place := "product"
				if sens {
					place = "sensitivity"
				}
				t.Run(f.key+"/"+c.name+"/"+place, func(t *testing.T) {
					b := ulsgEndBasis(t, fixture, withNLGEnd(t, fixture, c.end), c.files, sens)
					zeroAV, moved, none := 0, 0, 0
					for i, mp := range mps {
						mp.Attrs = map[string]string{"place": strconv.Itoa(i)}
						end := c.want(&mp)
						mp.Attrs["sg_end"] = strconv.Itoa(end)
						if i == 4 {
							mp.Attrs["sg_end"] = "" // blank: none, or the default
						}
						got := project(b, mp)
						var ctl *assumptions.Basis
						if end == 0 { // no guarantee: as one ended at issue (to age 1)
							ctl, none = control(t, "to_age", 1), none+1
						} else {
							ctl = control(t, f.key, end)
						}
						want := project(ctl, mp)
						if d := bitDiff(reflect.ValueOf(got.Flows), reflect.ValueOf(want.Flows), "CashFlows"); d != "" {
							t.Errorf("%s (%s %d): not as typed: %s", mp.ID, f.key, c.want(&mp), d)
						}
						if d := bitDiff(reflect.ValueOf(got.PV), reflect.ValueOf(want.PV), "PV"); d != "" || got.EndInForce != want.EndInForce {
							t.Errorf("%s: present values or end in force not as typed: %s", mp.ID, d)
						}
						if d := bitDiff(reflect.ValueOf(got.Flows), reflect.ValueOf(project(base, mp).Flows), "CashFlows"); d != "" {
							moved++
						}
						if sg := got.Flows.SG; sg != nil {
							for m, x := range sg.GuaranteedZeroAV {
								if x > 0 && sg.Holding[m] == "nlg" {
									zeroAV++
									break
								}
							}
						}
					}
					if !strings.HasSuffix(c.name, "with fallback") && none == 0 {
						t.Error("no policy is left without a guarantee")
					}
					if moved == 0 {
						t.Error("no policy projects differently from the fixture's to_age 100: the end read changed nothing")
					}
					if zeroAV == 0 {
						t.Error("no policy reaches zero account value while the nlg guarantee holds it")
					}
				})
			}
		}
	}
}

// The month the guarantee ends, worked by hand for two policies whose To
// age is read from an in-force column (sg_end). The guarantee holds while
// the policy month is below 12 × (to age − issue age) (EndMonth); in
// projection month t (1, 2, …; index t − 1 of the monthly columns) the
// policy month is the valuation duration D plus t − 1.
//
//	SG_BONUS: issue age 35, issued 2008-02-01, valued 2026-01-31: D = 216
//	  (the engine's valuation duration). sg_end = 55: end month
//	  12 × (55 − 35) = 240. Projection month t has policy month 215 + t,
//	  below 240 through t = 24: the guarantee passes in month 24 (index 23)
//	  and never from month 25 (policy month 240).
//	SG_HIGH: issue age 45, issued 2015-02-01: D = 132. sg_end = 60: end
//	  month 12 × (60 − 45) = 180; policy month 131 + t is below 180
//	  through t = 48: passes in month 48 (index 47), never from month 49.
//
// Both policies' shadow accounts are funded well above 0 throughout, so
// the end, not the test, is what stops the guarantee.
func TestSGEndFromColumnByHand(t *testing.T) {
	s, err := LoadSettings("../testdata/projection.yaml")
	if err != nil {
		t.Fatal(err)
	}
	mps := readFile(t, ProductUL, "../testdata/inforce/actuarigo_ulsg.yaml", "../testdata/modelpoints_ulsg.csv")
	fixture := ulsgEndFixture(t)
	b := ulsgEndBasis(t, fixture, withNLGEnd(t, fixture, "      to_age: {from_inforce: sg_end}\n"), nil, false)
	e, err := NewEngine(b, s.Config(&Line{Product: ProductUL}))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]struct {
		end, issueAge, duration, lastMonth int
	}{"SG_BONUS": {55, 35, 216, 24}, "SG_HIGH": {60, 45, 132, 48}}
	seen := 0
	for _, mp := range mps {
		c, ok := cases[mp.ID]
		if !ok {
			continue
		}
		seen++
		mp.Attrs = map[string]string{"sg_end": strconv.Itoa(c.end)}
		r, err := e.Project(mp)
		if err != nil {
			t.Fatal(err)
		}
		if r.ModelPoint.IssueAge != c.issueAge || r.ModelPoint.DurationMonths != c.duration {
			t.Fatalf("%s: issue age %d, duration %d; the hand check has %d and %d", mp.ID, r.ModelPoint.IssueAge, r.ModelPoint.DurationMonths, c.issueAge, c.duration)
		}
		if got := 12*(c.end-c.issueAge) - c.duration; got != c.lastMonth {
			t.Fatalf("%s: the end month less the duration is %d, the hand check %d", mp.ID, got, c.lastMonth)
		}
		g := r.Flows.SG.Guarantees[0]
		if g.Name != "nlg" {
			t.Fatalf("first guarantee %s", g.Name)
		}
		for i, x := range g.Pass {
			if month := i + 1; month <= c.lastMonth && x != 1 {
				t.Errorf("%s: the guarantee does not pass in month %d, before its end", mp.ID, month)
			} else if month > c.lastMonth && x != 0 {
				t.Errorf("%s: the guarantee passes in month %d, after its end (month %d)", mp.ID, month, c.lastMonth)
			}
		}
	}
	if seen != 2 {
		t.Fatalf("found %d of the two policies", seen)
	}
}
