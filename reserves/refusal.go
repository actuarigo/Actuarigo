package reserves

// PRODUCT: every product a statutory method values.
// VALUATION BASIS: none of its own: the record refusals of the us_stat
// methods (CARVM, AG 35, Model 585 / AG 38, the VM-20 net premium reserve),
// read before a record is projected (UC1a).
// REGULATORY REGIME: US statutory; not vetted. These calculations have not been vetted. Do not rely on them for valuation reporting.
// The methods' own notes apply.
//
// A reserve method refuses some contracts it has no method for (a market
// value adjustment under CARVM, a specified amount plus fund death benefit
// under the legacy universal life guarantee method): each refusal is made
// when the method sets up the policy (the hooks of us_stat_carvm_*.go,
// ulContract), as a *Refusal carrying the method's message and its words
// for a page.
// RecordRefusal asks the same constructors, on the record and its policy
// basis only, before anything is projected, so that a valuation can leave
// the record out of that reserve and count it; a projection naming the
// method directly still stops on the refusal, as before.

import (
	"errors"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/projection"
)

// Refusal is a reserve method's refusal of a contract it has no method for.
// Its message is the method's own; Method and Feature say it for a page
// ("CARVM", "a market value adjustment").
type Refusal struct {
	Method, Feature string
	// Reason is the method's explanation for a statutory close, when its
	// projection error also contains details used for direct runs.
	Reason string
	err    error
}

func (r *Refusal) Error() string { return r.err.Error() }

func (r *Refusal) Unwrap() error { return r.err }

// refuse is err as a Refusal of method for a contract with feature.
func refuse(method, feature string, err error) error {
	return &Refusal{Method: method, Feature: feature, err: err}
}

// RecordRefusal is the refusal of record mp, on its policy basis (pb, read
// only by a method that refuses records), by the basis's method, read
// before projecting; nil when the method values it (or the method cannot
// tell before projecting: the projection then says what it says today).
func (b *Basis) RecordRefusal(mp *projection.ModelPoint, pb func() (*assumptions.PolicyBasis, bool)) *Refusal {
	return b.RecordRefusalCeding(mp, pb, nil)
}

// RecordRefusalCeding checks the record on a line with ceded treaties.
func (b *Basis) RecordRefusalCeding(mp *projection.ModelPoint, pb func() (*assumptions.PolicyBasis, bool), ceded []projection.CededFlows) *Refusal {
	return b.RecordRefusalWithEngine(mp, pb, ceded, nil)
}

// RecordRefusalWithEngine supplies resolved projection inputs for refusals
// that also depend on policy duration, attached riders or cash values from issue.
func (b *Basis) RecordRefusalWithEngine(mp *projection.ModelPoint, pb func() (*assumptions.PolicyBasis, bool), _ []projection.CededFlows, engine *projection.Engine) *Refusal {
	if b != nil {
		if u, ok := b.ReserveBasis.(*USStat); ok {
			return u.recordRefusal(mp, pb, engine)
		}
	}
	return nil
}

func extendedTermReserveRefusal() *Refusal {
	return &Refusal{Method: "US statutory reserve", Feature: "extended term insurance", err: errors.New("The US statutory reserve does not value policies on extended term insurance yet. Their reserve would be zero.")}
}

func attachedTermReserveRefusal() *Refusal {
	return &Refusal{Method: "US statutory reserve", Feature: "an attached term rider", err: errors.New("The US statutory reserve values the base policy only. A term rider attached to this policy would hold no reserve.")}
}

// usStatRecordChecker is a method whose refusals of a record can be read
// before projecting.
type usStatRecordChecker interface {
	recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error
}

func (u *USStat) recordRefusal(mp *projection.ModelPoint, policy func() (*assumptions.PolicyBasis, bool), engine *projection.Engine) *Refusal {
	m := usStatMethods[u.product]
	if m == nil || u.product == "" {
		return nil // the product's refusal (RefusesProduct)
	}
	traditional := projection.ProductStatLife(u.product)
	riders := engine != nil && len(mp.Riders.Attached) != 0
	_, checksRecords := m.(usStatRecordChecker)
	if !checksRecords && !traditional && !riders && mp.Traditional.ETI == nil {
		return nil
	}
	upb, err := u.basis.resolve(u.product, mp)
	if err != nil {
		return nil
	}
	pb, ok := policy()
	if !ok {
		return nil
	}
	// The record's route, as PolicyReservesWith takes it (the summary's
	// contract terms are the policy basis's).
	probe := projection.Summary{ModelPoint: *mp, UniversalLife: pb.UniversalLife}
	if projection.ProductVM20IndexedSG(u.product) && pb.IndexedUniversalLife != nil {
		probe.UniversalLife = pb.IndexedUniversalLife.PolicyUL
	}
	if bm := recordBandMethod(u.product, upb.band, &probe); bm != nil {
		m = bm
	}
	if mp.Traditional.ETI != nil || traditional && engine.CanElectExtendedTerm(mp, pb) {
		return extendedTermReserveRefusal()
	}
	if riders && engine.HasAttachedTermRider(mp, pb) {
		return attachedTermReserveRefusal()
	}
	var r *Refusal
	if _, isTermNPR := m.(usStatVM20NPR); isTermNPR && engine != nil {
		if err := termCashRecordRefusal(mp, pb, upb, engine); errors.As(err, &r) {
			return r
		}
	}
	if c, ok := m.(usStatRecordChecker); ok {
		if err := c.recordRefusal(mp, pb, upb); errors.As(err, &r) {
			return r
		}
	}
	return nil
}

// recordRefusal: CARVM's surrender value and extra streams hooks.
func (usStatCARVM) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error {
	terms := pb.AccountValue
	if terms == nil || upb.band.carvm == nil {
		return nil
	}
	if _, err := newCARVMSurrender(terms, upb.band.carvm); err != nil {
		return err
	}
	_, err := newCARVMStreams(terms, upb.band.carvm)
	return glwbRecordRefusal(mp, terms, err)
}

// recordRefusal: AG 35's indexed fund and streams, and the CARVM hooks on
// the contract's shared terms (as fillReserves sets them up).
func (usStatIndexedCARVM) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error {
	fia := pb.FixedIndexedAnnuity
	if fia == nil || upb.band.carvm == nil {
		return nil
	}
	if _, err := carvmIndexedHeld(mp, fia); err != nil {
		return err
	}
	terms := indexedCARVMContract(fia)
	if _, err := newCARVMSurrender(terms, upb.band.carvm); err != nil {
		return err
	}
	_, err := newCARVMStreams(terms, upb.band.carvm)
	return glwbRecordRefusal(mp, terms, err)
}

// recordRefusal: the universal life contract (Model 585 and AG 38).
func (usStatUL) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error {
	if pb.UniversalLife == nil {
		return nil
	}
	if err := ulRefusal(mp, pb.UniversalLife); err != nil {
		return err
	}
	if err := legacyULSGRefusal(mp, pb.UniversalLife, upb); err != nil {
		return err
	}
	ul, o := pb.UniversalLife, upb.band.life
	if o != nil && o.xxx.appliesTo(mp) {
		options := o.ag38.forPlan(mp.PlanCode)
		if options.method == "method_ii" {
			for _, g := range ul.SecondaryGuarantees {
				if ulGuaranteeYears(g, mp.IssueAge, ul.MaturityAge()-mp.IssueAge) > 0 {
					_, err := options.section(mp.IssueDate)
					return err
				}
			}
		}
	}
	return nil
}

// recordRefusal: the universal life contract (the VM-20 NPR with a
// secondary guarantee, 3.B.5).
func (u usStatVM20ULSG) recordRefusal(mp *projection.ModelPoint, pb *assumptions.PolicyBasis, upb *usStatPolicyBasis) error {
	if u.indexed && pb.IndexedUniversalLife != nil {
		if err := iulRefusal(mp, pb.IndexedUniversalLife); err != nil {
			return err
		}
		return indexedULSGRateRefusal(upb)
	}
	if pb.UniversalLife == nil {
		return nil
	}
	return ulRefusal(mp, pb.UniversalLife)
}
