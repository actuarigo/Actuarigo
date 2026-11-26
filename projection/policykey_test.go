package projection

import (
	"errors"
	"reflect"
	"strconv"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// policyKeyFields maps each assumptions.Policy field to the policyKey
// field that holds it: a Policy field a lookup can read and the key leaves
// out would let two policies share an answer they need not share.
var policyKeyFields = map[string]string{
	"Sex": "sex", "IssueAge": "issueAge", "PlanCode": "plan", "UWClass": "uwClass", "Smoker": "smoker", "Cohort": "cohort",
	"Attrs": "attrs", "Numbers": "numbers", "Clock": "clock", "LevelMonths": "levelMonths",
}

func TestPolicyKeyCoversPolicy(t *testing.T) {
	pt, kt := reflect.TypeFor[assumptions.Policy](), reflect.TypeFor[policyKey]()
	for i := range pt.NumField() {
		f := pt.Field(i)
		k, ok := policyKeyFields[f.Name]
		if !ok {
			t.Errorf("assumptions.Policy.%s is not in policyKey: add it to the key (policykey.go) and to policyKeyFields", f.Name)
			continue
		}
		if _, ok := kt.FieldByName(k); !ok {
			t.Errorf("policyKeyFields names policyKey.%s, which does not exist", k)
		}
	}
}

// Policies that differ in any one field have different keys; equal
// policies the same key.
func TestPolicyKeyDistinguishes(t *testing.T) {
	nums, nums2 := []string{"band"}, []string{"band"}
	base := assumptions.Policy{Sex: assumptions.Male, IssueAge: 50, PlanCode: "A", UWClass: "standard", Smoker: "nonsmoker", Cohort: "c",
		Attrs: map[string]string{"a": "x", "b": "y"}, Numbers: nums, Clock: assumptions.PolicyClock{Start: 24312, Duration: 7}, LevelMonths: 120}
	same := base
	same.Attrs = map[string]string{"b": "y", "a": "x"}
	if policyKeyOf(&base) != policyKeyOf(&same) {
		t.Fatal("equal policies have different keys")
	}
	for i, change := range []func(p *assumptions.Policy){
		func(p *assumptions.Policy) { p.Sex = assumptions.Female },
		func(p *assumptions.Policy) { p.IssueAge = 51 },
		func(p *assumptions.Policy) { p.PlanCode = "B" },
		func(p *assumptions.Policy) { p.UWClass = "preferred" },
		func(p *assumptions.Policy) { p.Smoker = "smoker" },
		func(p *assumptions.Policy) { p.Cohort = "d" },
		func(p *assumptions.Policy) { p.Attrs = map[string]string{"a": "x"} },
		func(p *assumptions.Policy) { p.Attrs = map[string]string{"a": "x", "b": "z"} },
		// No separator can be forged by a value.
		func(p *assumptions.Policy) { p.Attrs = map[string]string{"a": "x;b=y"} },
		func(p *assumptions.Policy) { p.Attrs = map[string]string{"a": "x1:b1:y"} },
		func(p *assumptions.Policy) { p.Attrs = nil },
		func(p *assumptions.Policy) { p.Numbers = nums2 },
		func(p *assumptions.Policy) { p.Numbers = nil },
		func(p *assumptions.Policy) { p.Clock.Start++ },
		func(p *assumptions.Policy) { p.Clock.Duration++ },
		func(p *assumptions.Policy) { p.LevelMonths++ },
	} {
		p := base
		change(&p)
		if policyKeyOf(&p) == policyKeyOf(&base) {
			t.Errorf("change %d: policies %v and %v share a key", i, p, base)
		}
	}
}

// The memo gives each key the first answer, error included, looks each
// key up once while it has room, and past its bound looks up every time.
func TestLookupMemo(t *testing.T) {
	var memo lookupMemo[error]
	calls := 0
	look := func(p *assumptions.Policy) error {
		calls++
		if p.PlanCode == "bad" {
			return errors.New("no rule for plan bad")
		}
		return nil
	}
	get := func(memo *lookupMemo[error], p assumptions.Policy) error { // as groupBy uses it
		k := policyKeyOf(&p)
		if v, ok := memo.find(&k); ok {
			return v
		}
		v := look(&p)
		memo.keep(&k, v)
		return v
	}
	bad := assumptions.Policy{PlanCode: "bad"}
	for range 3 {
		if err := get(&memo, bad); err == nil || err.Error() != "no rule for plan bad" {
			t.Fatalf("error %v, want the lookup's", err)
		}
	}
	if calls != 1 {
		t.Fatalf("%d lookups for one key, want 1", calls)
	}
	for i := range maxLookupMemo + 10 {
		if err := get(&memo, assumptions.Policy{PlanCode: strconv.Itoa(i)}); err != nil {
			t.Fatal(err)
		}
	}
	if len(memo.m) != maxLookupMemo {
		t.Fatalf("memo holds %d answers, want its bound %d", len(memo.m), maxLookupMemo)
	}
	calls = 0
	past := assumptions.Policy{PlanCode: strconv.Itoa(maxLookupMemo + 5)}
	get(&memo, past)
	get(&memo, past)
	if calls != 2 {
		t.Fatalf("a key past the bound was looked up %d times in 2 reads, want 2", calls)
	}
	calls = 0
	if err := get(nil, bad); err == nil || calls != 1 {
		t.Fatalf("a nil memo: error %v after %d lookups, want the lookup's after 1", err, calls)
	}
}

// policyOfPoint is a model point's policy (Policy has a pointer
// receiver), for tests holding a model point by value.
func policyOfPoint(mp ModelPoint) assumptions.Policy { return mp.Policy() }

// ptrTo is a pointer to a copy of v.
func ptrTo[T any](v T) *T { return &v }
