package projection

import (
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"github.com/actuarigo/actuarigo/assumptions"
)

// policyKey is an assumptions.Policy as a comparable value: every field a
// basis lookup can read (TestPolicyKeyCoversPolicy). Two policies with the
// same key get the same answer from any lookup on the same basis, so a
// lookup made for many records can be made once per key (lookupMemo).
type policyKey struct {
	sex         assumptions.Sex
	issueAge    int
	plan        string
	uwClass     assumptions.UWClass
	smoker      assumptions.SmokerStatus
	cohort      string
	attrs       string  // every attribute, name and value each after its length, in name order
	numbers     *string // the layout's number attributes, by identity (one list per layout)
	numbersLen  int
	clock       assumptions.PolicyClock
	levelMonths int
}

// policyKeyOf is p's key.
func policyKeyOf(p *assumptions.Policy) policyKey {
	k := policyKey{sex: p.Sex, issueAge: p.IssueAge, plan: p.PlanCode, uwClass: p.UWClass, smoker: p.Smoker, cohort: p.Cohort,
		numbers: unsafe.SliceData(p.Numbers), numbersLen: len(p.Numbers), clock: p.Clock, levelMonths: p.LevelMonths}
	if len(p.Attrs) > 0 {
		var buf [16]string
		names := buf[:0]
		for n := range p.Attrs {
			names = append(names, n)
		}
		slices.Sort(names)
		var b strings.Builder
		for _, n := range names {
			v := p.Attrs[n]
			b.WriteString(strconv.Itoa(len(n)))
			b.WriteByte(':')
			b.WriteString(n)
			b.WriteString(strconv.Itoa(len(v)))
			b.WriteByte(':')
			b.WriteString(v)
		}
		k.attrs = b.String()
	}
	return k
}

// maxLookupMemo bounds a lookupMemo: past it, answers are looked up for
// each record and not kept (a file of mostly distinct policies).
const maxLookupMemo = 4096

// lookupMemo keeps the answers of one lookup on one basis by policy key,
// at most maxLookupMemo of them: the answer for a policy is the answer
// the lookup gave for the first policy with its key, its error included.
type lookupMemo[V any] struct {
	m map[policyKey]V
}

// find is the answer kept for key k, if any. A nil memo keeps nothing.
func (c *lookupMemo[V]) find(k *policyKey) (V, bool) {
	if c == nil {
		var zero V
		return zero, false
	}
	v, ok := c.m[*k]
	return v, ok
}

// keep keeps v as the answer for key k, when there is room.
func (c *lookupMemo[V]) keep(k *policyKey, v V) {
	if c == nil {
		return
	}
	if c.m == nil {
		c.m = map[policyKey]V{}
	}
	if len(c.m) < maxLookupMemo {
		c.m[*k] = v
	}
}
