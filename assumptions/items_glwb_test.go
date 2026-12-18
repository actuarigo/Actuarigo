package assumptions

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// glwbWith is the GLWB fixture basis with each old text replaced by its
// new one, beside extra files (name → text).
func glwbWith(t *testing.T, repl []string, extra map[string]string) string {
	t.Helper()
	raw, err := os.ReadFile("../testdata/fia_glwb.yaml")
	if err != nil {
		t.Fatal(err)
	}
	base, _ := filepath.Abs("../testdata/liability_assumptions_fia.yaml")
	text := strings.Replace(string(raw), "extends: liability_assumptions_fia.yaml", "extends: "+base, 1)
	for i := 0; i+1 < len(repl); i += 2 {
		if !strings.Contains(text, repl[i]) {
			t.Fatalf("the fixture has no %q", repl[i])
		}
		text = strings.Replace(text, repl[i], repl[i+1], 1)
	}
	dir := t.TempDir()
	for name, body := range extra {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "glwb.yaml")
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// An income rider's numbers per policy: the roll-up rate from the
// in-force file, the roll-up years from a table, the fee by rules: the
// policy's rider is the rider the same numbers give flat.
func TestGLWBNumbersPerPolicy(t *testing.T) {
	const rollUp = "      roll_up: {rate: 0.07, type: simple, years: 10, until_first_withdrawal: true, from: issue}\n"
	const fee = "      fee_pct: 0.0095\n"
	flat, err := loadFixture(t, glwbWith(t, []string{rollUp, "      roll_up: {rate: 0.06, type: simple, years: 8, until_first_withdrawal: true, from: issue}\n"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 60, PlanCode: "A", Attrs: map[string]string{"ru": "0.06"}}
	fp, err := flat.For(p)
	if err != nil {
		t.Fatal(err)
	}
	want := fp.FixedIndexedAnnuity.GLWB
	b, err := loadFixture(t, glwbWith(t, []string{
		rollUp, "      roll_up: {rate: {from_inforce: ru, default: 0.07}, type: simple, years: {from_table: years.csv}, until_first_withdrawal: true, from: issue}\n",
		fee, "      fee_pct: [{sex: female, value: 0.0095}, {value: 0.01}]\n",
	}, map[string]string{"years.csv": "plan_code,value\nA,8\nB,10\n"}))
	if err != nil {
		t.Fatal(err)
	}
	if b.FixedIndexedAnnuity.GLWB.PerPolicy == nil {
		t.Fatal("the rider reads nothing per policy")
	}
	gp, err := b.For(p)
	if err != nil {
		t.Fatal(err)
	}
	got := gp.FixedIndexedAnnuity.GLWB
	if got.RollUp != want.RollUp || got.FeePct != want.FeePct || !reflect.DeepEqual(got.WithdrawalPct, want.WithdrawalPct) {
		t.Errorf("roll-up %+v fee %v, want %+v %v", got.RollUp, got.FeePct, want.RollUp, want.FeePct)
	}
	male, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "B"})
	if err != nil {
		t.Fatal(err)
	}
	if g := male.FixedIndexedAnnuity.GLWB; g.FeePct != 0.01 || g.RollUp.Rate != 0.07 || g.RollUp.Years != 10 {
		t.Errorf("male, plan B: fee %v roll-up %+v", g.FeePct, g.RollUp)
	}
	if _, err := b.For(Policy{Sex: Male, IssueAge: 60, PlanCode: "B", Attrs: map[string]string{"ru": "1.5"}}); err == nil || !strings.Contains(err.Error(), "roll_up.rate") {
		t.Errorf("a roll-up rate of 1.5: %v", err)
	}
}

// An income rider's table by attained age read per policy (UI04): one
// share at every age from an in-force column or a table of numbers, as the
// table [{age: 0, value: x}] gives it.
func TestGLWBStepsPerPolicy(t *testing.T) {
	const use = "      utilization_by_age: [{age: 60, value: 0.10}, {age: 65, value: 0.50}, {age: 70, value: 0.80}, {age: 75, value: 0.95}]\n"
	flat, err := loadFixture(t, glwbWith(t, []string{use, "      utilization_by_age: [{age: 0, value: 0.4}]\n"}, nil))
	if err != nil {
		t.Fatal(err)
	}
	p := Policy{Sex: Female, IssueAge: 60, PlanCode: "A", Attrs: map[string]string{"use": "0.4"}}
	fp, err := flat.For(p)
	if err != nil {
		t.Fatal(err)
	}
	want := fp.FixedIndexedAnnuity.GLWB.UtilizationByAge
	for _, src := range []string{"{from_inforce: use}", "{from_table: use.csv}"} {
		b, err := loadFixture(t, glwbWith(t, []string{use, "      utilization_by_age: " + src + "\n"}, map[string]string{"use.csv": "plan_code,value\nA,0.4\nB,0.9\n"}))
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		gp, err := b.For(p)
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if got := gp.FixedIndexedAnnuity.GLWB.UtilizationByAge; !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %+v, want %+v", src, got, want)
		}
	}
}
