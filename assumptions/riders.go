package assumptions

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Riders are benefits attached to a base policy (projection/riders.go): each
// is defined once in the line's liability assumptions, by name, and a record
// attaches it in its riders in-force field (NAME or NAME=amount). In YAML:
//
//	riders:
//	  - name: ADB
//	    kind: accidental_death
//	    claim_rate: {table: ../tables/adb_q.csv}           # annual rate per 1 by attained age
//	    premium_per_1000: {table: ../tables/adb_prem.csv}  # per 1,000 of the amount, by attained age
//	    to_age: 70
//	  - name: WP
//	    kind: claim_cost
//	    claim_cost_per_1000: {table: ../tables/wp_cost.csv}
//	    benefit_basis: annual_premium
//	    premium_pct_of_base_premium: 0.06
//	    to_age: 60
//	  - name: TERM_SPOUSE
//	    kind: term
//	    life: secondary
//	    premium_per_1000: {table: ../tables/term_prem.csv, by_issue_age: level}
//	    term_years: 20
//	  - name: CI_ACC
//	    kind: accelerated_ci
//	    incidence: {table: ../tables/ci_incidence.csv, scalar: 1.0}
//	    residual_death_benefit: true
//	    to_age: 70
//
// A rate is {table, scalar, by_issue_age}: a CSV in the layout of the
// mortality tables (age,ultimate for a rate by attained age, or select and
// ultimate by issue age), times scalar (default 1); a premium rate with
// by_issue_age: level is the rate at the issue age, level for the rider's
// term, and otherwise the rate at the attained age, repriced every policy
// year. Rates (claim_rate, incidence, mortality) are per 1, from 0 to 1;
// claim costs and premiums are per 1,000, from 0 to 1,000. Every rate, the
// premium percentage and the commission and expense overrides can vary by
// policy like any other assumption.
//
// The keys by kind (every kind takes name, kind, premium_per_1000 or
// premium_pct_of_base_premium, commission_pct_of_premium,
// expense_pct_of_premium, to_age, term_years, premium_years and, with
// premium_per_1000, premium_mode):
//
//	accidental_death  claim_rate (required)
//	term              life (insured, the default, or secondary), mortality
//	                  (secondary only; default the base's mortality rules on the
//	                  secondary life's sex and issue age)
//	claim_cost        claim_cost_per_1000 and benefit_basis (both required:
//	                  annual_premium, face or fixed)
//	accelerated_ci    incidence (required), acceleration (from_amount, the
//	                  default and only one), residual_death_benefit (default
//	                  true), premiums_after_claim (waived, the default, or
//	                  continue; only with a residual death benefit)
type Rider struct {
	Name string
	Kind RiderKind
	// ClaimRate is an accidental death benefit's annual claim rate per 1.
	ClaimRate Varying[*RiderRate]
	// ClaimCost is a claim cost rider's annual claim cost per 1,000 of its
	// benefit (BenefitBasis).
	ClaimCost    Varying[*RiderRate]
	BenefitBasis RiderBenefitBasis
	// Incidence is an accelerated critical illness rider's annual incidence
	// rate per 1.
	Incidence Varying[*RiderRate]
	// ResidualDeathBenefit keeps an accelerated CI claimant in force on the
	// face not accelerated; PremiumsContinue has it pay premiums on that
	// face (else they are waived).
	ResidualDeathBenefit bool
	PremiumsContinue     bool
	// Life is whose death a term rider pays on, and Mortality the secondary
	// life's annual q; the zero Varying (no mortality key) takes the base's
	// mortality rules for the secondary life.
	Life      RiderLife
	Mortality Varying[*RiderRate]
	// Premium is the premium per 1,000 of the rider's benefit, and
	// PremiumPctOfBase the premium as a share of the base premium; the zero
	// Varying is none (at most one of the two is set).
	Premium          Varying[*RiderRate]
	PremiumPctOfBase Varying[float64]
	// Commission and Expense override the base's commission and premium
	// expense rates on the rider's premiums; nil uses the base's.
	Commission, Expense *Varying[float64]
	// ToAge ends the rider at the anniversary at this attained age (of the
	// secondary life for a secondary life term rider), and TermYears this
	// many years after issue; 0 is no limit.
	ToAge, TermYears int
	// PremiumYears ends the rider's premiums this many years after issue; 0
	// is the default: the base's premium period, or on a single premium
	// base the rider's cover. PremiumMode is how often a premium_per_1000
	// premium is paid once the base pays no more (from issue on a single
	// premium base): annual, semiannual, quarterly or monthly; "" is the
	// base's mode, annual on a single premium base.
	PremiumYears int
	PremiumMode  string
	// PerPolicy builds the rider for a policy when the file gives any of
	// its numbers per policy (UI03, items.go); nil when it gives none.
	PerPolicy *ItemPolicy[*Rider]
}

// RiderKind is how a rider pays.
type RiderKind string

const (
	RiderAccidentalDeath RiderKind = "accidental_death"
	RiderTerm            RiderKind = "term"
	RiderClaimCost       RiderKind = "claim_cost"
	RiderAcceleratedCI   RiderKind = "accelerated_ci"
)

// BlankResidualDeathBenefit is what a run uses for residual_death_benefit
// when the file leaves it out; the riders page (internal/gui) reads it here.
const BlankResidualDeathBenefit = true

// RiderKinds are the rider kinds, in order.
var RiderKinds = []RiderKind{RiderAccidentalDeath, RiderTerm, RiderClaimCost, RiderAcceleratedCI}

// Decrement reports whether the rider changes the base's lives and face (an
// accelerated CI rider) rather than being an overlay on it.
func (k RiderKind) Decrement() bool { return k == RiderAcceleratedCI }

// DeathClaims reports whether the rider's claims are death claims (paid
// through DeathBenefits) rather than living claims.
func (k RiderKind) DeathClaims() bool { return k == RiderAccidentalDeath || k == RiderTerm }

// RiderBenefitBasis is what a claim cost rider's benefit is.
type RiderBenefitBasis string

const (
	BenefitAnnualPremium RiderBenefitBasis = "annual_premium" // the base's annual premium per policy
	BenefitFace          RiderBenefitBasis = "face"           // the base's face per policy
	BenefitFixed         RiderBenefitBasis = "fixed"          // the record's amount
)

// RiderLife is the life a term rider is on.
type RiderLife string

const (
	LifeInsured   RiderLife = "insured"
	LifeSecondary RiderLife = "secondary"
)

// RiderRate is a rate table times a scalar. Level is a premium rate at the
// issue age for the rider's term (by_issue_age: level).
type RiderRate struct {
	Table  *SelectUltimateTable
	Scalar float64
	Level  bool
	// Path is the table's file as the YAML names it.
	Path string
}

// Rate is the annual rate for a life issued at issueAge in a 1-based
// policy year (the policy year is ignored for a level rate).
func (r *RiderRate) Rate(issueAge, policyYear int) float64 {
	if r == nil {
		return 0
	}
	if r.Level {
		policyYear = 1
	}
	return r.Scalar * r.Table.Qx(issueAge, policyYear)
}

// DecrementQ is Rate read as a decrement (a secondary life's mortality):
// kept within [0, 1], and 1 where the table ends (Ended), whatever the
// scalar.
func (r *RiderRate) DecrementQ(issueAge, policyYear int) float64 {
	if r == nil {
		return 0
	}
	if r.Table.Ended(issueAge, policyYear) {
		return 1
	}
	return math.Max(0, math.Min(1, r.Rate(issueAge, policyYear)))
}

func (r *RiderRate) forPolicy(p Policy, err error) (*RiderRate, error) {
	if err != nil || r == nil || !r.Table.UsesPolicyClock() {
		return r, err
	}
	out := *r
	out.Table, err = r.Table.ForPolicy("rider rate", p)
	return &out, err
}

// PolicyRider is a rider resolved for one policy.
type PolicyRider struct {
	*Rider
	ClaimRate, ClaimCost, Incidence, Mortality, Premium *RiderRate
	PremiumPctOfBase                                    float64
	// Commission and Expense are nil for the base's rates.
	Commission, Expense *float64
}

// For resolves the rider's varying terms for one policy.
func (r *Rider) For(p Policy) (*PolicyRider, error) {
	if r.PerPolicy != nil { // numbers per policy: the policy's own rider
		own, err := r.PerPolicy.For(p)
		if err != nil {
			return nil, err
		}
		r = own
	}
	out := &PolicyRider{Rider: r}
	var errs [8]error
	out.ClaimRate, errs[0] = r.ClaimRate.For(p)
	out.ClaimRate, errs[0] = out.ClaimRate.forPolicy(p, errs[0])
	out.ClaimCost, errs[1] = r.ClaimCost.For(p)
	out.ClaimCost, errs[1] = out.ClaimCost.forPolicy(p, errs[1])
	out.Incidence, errs[2] = r.Incidence.For(p)
	out.Incidence, errs[2] = out.Incidence.forPolicy(p, errs[2])
	out.Mortality, errs[3] = r.Mortality.For(p)
	out.Mortality, errs[3] = out.Mortality.forPolicy(p, errs[3])
	out.Premium, errs[4] = r.Premium.For(p)
	out.Premium, errs[4] = out.Premium.forPolicy(p, errs[4])
	out.PremiumPctOfBase, errs[5] = r.PremiumPctOfBase.For(p)
	// A rule with no value, or no table row, is the key left out for its
	// policies: the base's commission or premium expense items.
	if r.Commission != nil && !r.Commission.asLeftOut(p) {
		c, err := r.Commission.For(p)
		out.Commission, errs[6] = &c, err
	}
	if r.Expense != nil && !r.Expense.asLeftOut(p) {
		x, err := r.Expense.For(p)
		out.Expense, errs[7] = &x, err
	}
	if err := errors.Join(errs[:]...); err != nil {
		return nil, fmt.Errorf("riders %s: %w", r.Name, err)
	}
	return out, nil
}

// Rider is the basis' rider with a name, or nil.
func (b *Basis) Rider(name string) *Rider {
	for _, r := range b.Riders {
		if r.Name == name {
			return r
		}
	}
	return nil
}

// riderRateFile is a rate in YAML: {table, scalar, by_issue_age}.
type riderRateFile struct {
	Table      *tableRef `yaml:"table"`
	Scalar     *float64  `yaml:"scalar" blank:"1" blankclass:"multiplicative"`
	ByIssueAge *string   `yaml:"by_issue_age"`
}

// riderFile is one rider in YAML.
type riderFile struct {
	Name *string `yaml:"name"`
	Kind *string `yaml:"kind"`

	ClaimRate          *Varying[riderRateFile] `yaml:"claim_rate" kindby:"kind"`
	ClaimCost          *Varying[riderRateFile] `yaml:"claim_cost_per_1000" kindby:"kind" meaning:"benefit_basis"`
	BenefitBasis       *string                 `yaml:"benefit_basis"`
	Incidence          *Varying[riderRateFile] `yaml:"incidence" kindby:"kind"`
	Acceleration       *string                 `yaml:"acceleration"`
	ResidualDeath      *bool                   `yaml:"residual_death_benefit"`
	PremiumsAfterClaim *string                 `yaml:"premiums_after_claim"`
	Life               *string                 `yaml:"life"`
	Mortality          *Varying[riderRateFile] `yaml:"mortality" kindby:"kind" meaning:"life"`

	Premium          *Varying[riderRateFile] `yaml:"premium_per_1000"`
	PremiumPctOfBase *Varying[float64]       `yaml:"premium_pct_of_base_premium" blank:"0" blankclass:"feature"`
	Commission       *Varying[float64]       `yaml:"commission_pct_of_premium" blank:"the base's commission rates" blankclass:"additive"`
	Expense          *Varying[float64]       `yaml:"expense_pct_of_premium" blank:"the base's premium expense rates" blankclass:"additive"`
	ToAge            *int                    `yaml:"to_age" blank:"no limit" blankclass:"feature"`
	TermYears        *int                    `yaml:"term_years" blank:"no limit" blankclass:"feature"`
	PremiumYears     *int                    `yaml:"premium_years" blank:"while the base pays premiums" blankclass:"feature"`
	PremiumMode      *string                 `yaml:"premium_mode"`
	// Reads are the rider's numbers given per policy ({from_inforce},
	// {from_table}, a rule list: items.go), built again per policy
	// (Rider.PerPolicy).
	Reads ItemReads `yaml:"-"`
}

// riderPlain is riderFile with no decoder of its own, for DecodeItem.
type riderPlain riderFile

// UnmarshalYAML reads a rider, its numbers per policy where the file gives
// them so (items.go).
func (f *riderFile) UnmarshalYAML(unmarshal func(any) error) error {
	var p riderPlain
	reads, err := DecodeItem(unmarshal, &p)
	*f = riderFile(p)
	f.Reads = reads
	return err
}

// kindKeys are the rider's keys that belong to one kind only.
func (f *riderFile) kindKeys() []modeKey {
	adb, cc, ci, term := []string{string(RiderAccidentalDeath)}, []string{string(RiderClaimCost)}, []string{string(RiderAcceleratedCI)}, []string{string(RiderTerm)}
	return []modeKey{
		{"claim_rate", f.ClaimRate != nil, adb},
		{"claim_cost_per_1000", f.ClaimCost != nil, cc},
		{"benefit_basis", f.BenefitBasis != nil, cc},
		{"incidence", f.Incidence != nil, ci},
		{"acceleration", f.Acceleration != nil, ci},
		{"residual_death_benefit", f.ResidualDeath != nil, ci},
		{"premiums_after_claim", f.PremiumsAfterClaim != nil, ci},
		{"life", f.Life != nil, term},
		{"mortality", f.Mortality != nil, term},
	}
}

// riderNameChar is a character a rider's name may have: not |, =, ;, a
// comma or a space, since the in-force riders field lists the names.
func riderNameChar(r rune) bool { return !strings.ContainsRune("|=;, \t", r) }

// buildRiders checks the riders list and reads its tables, relative to the
// liability assumptions file base. Each table file is read once.
func buildRiders(base string, files []riderFile) ([]*Rider, error) {
	type cached struct {
		t   *SelectUltimateTable
		err error
	}
	tables := map[string]cached{}
	load := func(p string, perThousand bool) (*SelectUltimateTable, error) {
		p = TablePath(base, p) // a flat rate kept as written (flattable.go)
		k := fmt.Sprint(perThousand, p)
		if c, ok := tables[k]; ok {
			return c.t, c.err
		}
		var t *SelectUltimateTable
		var err error
		if perThousand {
			t, err = LoadCOITableCSV(p) // rates per 1,000, from 0 to 1,000
		} else {
			t, err = LoadSelectUltimateCSV(p)
		}
		if err == nil && t.Keyed() {
			// A rider's rate is read by issue age and policy year only (a
			// term rider may be on a secondary life of another sex).
			t, err = nil, ErrKeyed(t)
		}
		tables[k] = cached{t, err}
		return t, err
	}
	var out []*Rider
	var errs []error
	names := listNames{}
	for i, f := range files {
		r, err := f.build(i, load)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		// Numbers per policy: the rider built again for each policy, its
		// tables already read (load's cache).
		r.PerPolicy = NewItemPolicy(fmt.Sprintf("riders[%d]", i), "riders "+r.Name, f.Reads, func(reads ItemReads, p Policy) (*Rider, error) {
			ff, err := ReadItem(f, reads, p)
			if err != nil {
				return nil, err
			}
			return ff.build(i, load)
		})
		if err := names.twice(fmt.Sprintf("riders[%d]", i), r.Name); err != nil {
			errs = append(errs, err)
		}
		out = append(out, r)
	}
	return out, errors.Join(errs...)
}

// ReadRider reads one rider from its YAML (a mapping, as the riders list
// holds it) and checks it as the loader does, without reading its tables
// (each rate's Table is nil; its Path is the file named); errors name it
// riders[i], or riders NAME once it has a name. The product page's rider
// read-back (internal/gui) reads the page's values through it.
func ReadRider(raw []byte, i int) (*Rider, error) {
	var f riderFile
	if err := yamlx.Decode(raw, &f); err != nil {
		return &Rider{}, fmt.Errorf("riders[%d]: %w", i, err)
	}
	r, err := f.build(i, func(string, bool) (*SelectUltimateTable, error) { return nil, nil })
	if r == nil {
		r = &Rider{}
	}
	return r, err
}

// build checks one rider: its name, its kind's keys and its values.
func (f *riderFile) build(i int, load func(path string, perThousand bool) (*SelectUltimateTable, error)) (*Rider, error) {
	b := &block{key: fmt.Sprintf("riders[%d]", i)}
	r := &Rider{BenefitBasis: "", Life: LifeInsured, ResidualDeathBenefit: BlankResidualDeathBenefit}
	switch {
	case f.Name == nil || strings.TrimSpace(*f.Name) == "": // blank: named by its place, rider_1
		r.Name = fmt.Sprintf("rider_%d", i+1)
		b.key = "riders " + r.Name
	default:
		if err := checkListName(b.key, *f.Name, riderNameChar, "must not contain |, =, ;, a comma or a space (the in-force riders field lists them as NAME=amount|NAME)"); err != nil {
			b.add(err)
			break
		}
		r.Name = strings.TrimSpace(*f.Name)
		b.key = "riders " + r.Name
	}
	if f.Kind == nil { // blank: a claim cost rider whose cost and benefit are blank: it pays nothing
		r.Kind = RiderClaimCost
	} else {
		r.Kind = choice(b, f.Kind, "kind", r.Kind, RiderKinds...)
	}
	if r.Kind != "" {
		b.add(otherModeKeys(b, "kind", string(r.Kind), f.kindKeys())...)
	}
	// rate reads a rate key; perThousand rates are per 1,000.
	rate := func(p *Varying[riderRateFile], name string, perThousand, premium bool) Varying[*RiderRate] {
		if p == nil {
			return Varying[*RiderRate]{}
		}
		v, err := MapVarying(*p, b.at(name), func(rf riderRateFile) (*RiderRate, error) {
			if rf.Table == nil || strings.TrimSpace(string(*rf.Table)) == "" { // blank: a rate of 0
				return &RiderRate{Scalar: yamlx.DeclaredValue(rf, "Scalar", rf.Scalar), Table: noDeathsTable()}, nil
			}
			rr := &RiderRate{Scalar: yamlx.DeclaredValue(rf, "Scalar", rf.Scalar), Path: strings.TrimSpace(rf.Table.Filename())}
			if err := yamlx.NonNegative("scalar", rr.Scalar); err != nil {
				return nil, err
			}
			if rf.ByIssueAge != nil {
				if !premium {
					return nil, errors.New("by_issue_age is for a premium rate only")
				}
				if _, err := yamlx.Choice("by_issue_age", *rf.ByIssueAge, "level"); err != nil {
					return nil, yamlx.Hint(err, "leave it out for a rate by attained age")
				}
				rr.Level = true
			}
			t, err := load(string(*rf.Table), perThousand)
			rr.Table = t
			return rr, err
		})
		if err != nil {
			b.addf("%s: %w", name, err)
		}
		return v
	}
	r.ClaimRate = rate(f.ClaimRate, "claim_rate", false, false)
	r.ClaimCost = rate(f.ClaimCost, "claim_cost_per_1000", true, false)
	r.Incidence = rate(f.Incidence, "incidence", false, false)
	r.Mortality = rate(f.Mortality, "mortality", false, false)
	r.Premium = rate(f.Premium, "premium_per_1000", true, true)
	switch r.Kind {
	case RiderAccidentalDeath:
		if f.ClaimRate == nil { // blank: a rate of 0
			r.ClaimRate = Flat(&RiderRate{Scalar: 1, Table: noDeathsTable()}).Named(b.at("claim_rate"))
		}
	case RiderClaimCost:
		if f.ClaimCost == nil { // blank: a cost of 0
			r.ClaimCost = Flat(&RiderRate{Scalar: 1, Table: noDeathsTable()}).Named(b.at("claim_cost_per_1000"))
		}
		// blank benefit basis: fixed, the record's rider amount
		r.BenefitBasis = choice(b, f.BenefitBasis, "benefit_basis", BenefitFixed, BenefitAnnualPremium, BenefitFace, BenefitFixed)
	case RiderAcceleratedCI:
		if f.Incidence == nil { // blank: a rate of 0
			r.Incidence = Flat(&RiderRate{Scalar: 1, Table: noDeathsTable()}).Named(b.at("incidence"))
		}
		choice(b, f.Acceleration, "acceleration", "from_amount", "from_amount")
		r.ResidualDeathBenefit = yamlx.DeclaredValue(f, "ResidualDeath", f.ResidualDeath, r.ResidualDeathBenefit)
		r.PremiumsContinue = choice(b, f.PremiumsAfterClaim, "premiums_after_claim", "waived", "waived", "continue") == "continue"
		if r.PremiumsContinue && !r.ResidualDeathBenefit {
			b.errorf("premiums_after_claim: continue needs residual_death_benefit: true (without it the claimants leave)")
		}
	case RiderTerm:
		r.Life = choice(b, f.Life, "life", r.Life, LifeInsured, LifeSecondary)
		if f.Mortality != nil && r.Life != LifeSecondary {
			b.errorf("mortality is the secondary life's, so it needs life: secondary (an insured life rider pays on the base's deaths)")
		}
	}
	if f.Premium != nil && f.PremiumPctOfBase != nil {
		b.errorf("give premium_per_1000 or premium_pct_of_base_premium, not both")
	}
	if f.PremiumPctOfBase != nil {
		r.PremiumPctOfBase = f.PremiumPctOfBase.Named(b.at("premium_pct_of_base_premium"))
		b.add(Check(&r.PremiumPctOfBase, b.at("premium_pct_of_base_premium"), func(k string, x float64) error {
			return yamlx.Hint(yamlx.Unit(k, x), "use a decimal: 0.06 = 6%")
		})...)
	}
	for _, x := range []struct {
		p    *Varying[float64]
		name string
		dst  **Varying[float64]
	}{{f.Commission, "commission_pct_of_premium", &r.Commission}, {f.Expense, "expense_pct_of_premium", &r.Expense}} {
		if x.p == nil {
			continue
		}
		v := x.p.Named(b.at(x.name))
		b.add(Check(&v, b.at(x.name), func(k string, x float64) error {
			return yamlx.Hint(yamlx.Within(k, x, 0, 2), "use a decimal: 0.9 = 90%")
		})...)
		*x.dst = &v
	}
	toLimit := func(k string, n int) error { return yamlx.Hint(yamlx.AtLeastInt(k, n, 1), "leave it out for no limit") }
	r.ToAge = checked(b, f.ToAge, "to_age", toLimit)
	r.TermYears = checked(b, f.TermYears, "term_years", toLimit)
	r.PremiumYears = checked(b, f.PremiumYears, "premium_years", func(k string, n int) error {
		return yamlx.Hint(yamlx.AtLeastInt(k, n, 1), "leave it out for the base's premium period")
	})
	r.PremiumMode = choice(b, f.PremiumMode, "premium_mode", r.PremiumMode, "annual", "semiannual", "quarterly", "monthly")
	if f.PremiumMode != nil && f.Premium == nil {
		// Typed (yamlx.Worded, the message unchanged) so that a GUI save
		// giving a mode with no rate per 1,000 is refused at its field and
		// the file left as it was (ACT-157).
		b.add(yamlx.Worded(b.key+": premium_mode goes with premium_per_1000 (a premium as a share of the base premium is paid with the base's)",
			&yamlx.ValueError{Key: b.at("premium_mode"), Value: *f.PremiumMode, Rule: "goes with premium_per_1000"}))
	}
	return r, errors.Join(b.errs...)
}
