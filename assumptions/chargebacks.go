package assumptions

import (
	"errors"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Chargebacks are commission chargebacks (clawbacks): a share of the
// commission already paid on a policy returned to the company when the
// policy dies or lapses early (projection/expenses.go). Every product that
// pays commissions takes them; the block is optional, inside commissions:
//
//	commissions:
//	  chargebacks:
//	    base: upfront                       # optional: upfront (default) or all
//	    death_by_policy_year: [1.00, 0.50]  # share charged back on a death in policy year 1, 2, ...
//	    lapse_by_policy_year: [1.00, 0.50]  # share charged back on a lapse in policy year 1, 2, ...
//
// Both vectors are required ([] for none). Unlike most vectors, the last
// rate does NOT repeat: after the last entry the rate is 0 (the chargeback
// period has ended). All three keys can vary by policy.
type Chargebacks struct {
	Base  Varying[ChargebackBase]
	Death Varying[[]float64]
	Lapse Varying[[]float64]
}

// ChargebackBase is the commission a chargeback is a share of.
type ChargebackBase string

const (
	// ChargebackUpfront is every upfront commission paid (policy year 1),
	// on premium or on account value.
	ChargebackUpfront ChargebackBase = "upfront"
	// ChargebackAll is every commission paid since issue, upfront and trail.
	ChargebackAll ChargebackBase = "all"
)

// ChargebackBaseValues are the bases; the first is the default.
var ChargebackBaseValues = []string{string(ChargebackUpfront), string(ChargebackAll)}

const chargebacksKey = "commissions.chargebacks"

// PolicyChargebacks is the block resolved for one policy.
type PolicyChargebacks struct {
	Base         ChargebackBase
	Death, Lapse EndingVector // by policy year from year 1; 0 after the last
}

// AnyLapse reports whether any policy has a lapse rate above 0.
func (c *Chargebacks) AnyLapse() bool {
	for _, v := range c.Lapse.Values() {
		for _, x := range v {
			if x != 0 {
				return true
			}
		}
	}
	return false
}

// For resolves the block for one policy.
func (c *Chargebacks) For(p Policy) (*PolicyChargebacks, error) {
	var out PolicyChargebacks
	var errs [3]error
	out.Base, errs[0] = c.Base.For(p)
	out.Death, errs[1] = c.Death.For(p)
	out.Lapse, errs[2] = c.Lapse.For(p)
	if err := errors.Join(errs[:]...); err != nil {
		return nil, err
	}
	return &out, nil
}

// chargebacksFile mirrors the YAML block.
type chargebacksFile struct {
	Base  *Varying[string]    `yaml:"base"`
	Death *Varying[[]float64] `yaml:"death_by_policy_year" tail:"zero" blank:"0" blankclass:"feature"`
	Lapse *Varying[[]float64] `yaml:"lapse_by_policy_year" tail:"zero" blank:"0" blankclass:"feature"`
}

func (f *chargebacksFile) build() (*Chargebacks, error) {
	b := &block{key: chargebacksKey}
	c := &Chargebacks{Base: Flat(ChargebackUpfront).Named(b.at("base"))}
	if f.Base != nil {
		var err error
		c.Base, err = MapVarying(*f.Base, b.at("base"), func(s string) (ChargebackBase, error) {
			v, err := yamlx.Choice(b.at("base"), s, ChargebackBaseValues...)
			return ChargebackBase(v), err
		})
		b.add(err)
	}
	c.Death = orNone(b, f.Death, "death_by_policy_year", []float64{})
	b.add(Check(&c.Death, b.at("death_by_policy_year"), yamlx.Units)...)
	c.Lapse = orNone(b, f.Lapse, "lapse_by_policy_year", []float64{})
	b.add(Check(&c.Lapse, b.at("lapse_by_policy_year"), yamlx.Units)...)
	return c, errors.Join(b.errs...)
}

// ReadChargebacks reads one commissions.chargebacks block (as YAML text,
// each key a single value or a varies-by list) through the loader's
// checks: the GUI's read-back puts the block in words from what it builds.
func ReadChargebacks(raw []byte) (*Chargebacks, error) {
	var f chargebacksFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return nil, err
	}
	return f.build()
}
