package scenarios

// Curve extrapolation past the last liquid point (VB01_2d, decision D6):
// flat_forward (the rule the generators use, made explicit) and
// smith_wilson. Every parameter is the user's input; nothing ships a UFR.
//
// Smith-Wilson follows the convention EIOPA documents in its technical
// documentation of the risk-free rate term structure: the zero-coupon price
// is P(t) = e^(−ωt) + Σ_j ζ_j W(t, u_j), t in years, ω = ln(1 + UFR) the
// continuously compounded UFR, with the Wilson kernel
//
//	W(t, u) = e^(−ω(t+u)) (α min(t,u) − e^(−α max(t,u)) sinh(α min(t,u)))
//
// fitted so P(u_j) equals the observed price at every liquid tenor u_j (a
// linear system), and α the smallest value ≥ 0.05 for which the
// instantaneous forward at the convergence point is within the tolerance of
// ω. These calculations have not been vetted. Do not rely on them for
// valuation reporting. They have not been compared with a regulator's own
// output: the numbers are to be checked against its published curve.
// Two readings are the author's:
// the tolerance is compared on the continuously compounded forward, and the
// months up to the last liquid point keep the curve's own spots (the fit
// reproduces its prices at the tenors, and differs from linear interpolation
// between them).

import (
	"errors"
	"fmt"
	"math"
	"slices"

	"github.com/actuarigo/actuarigo/internal/numeric"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// Extrapolation methods.
const (
	ExtrapSmithWilson = "smith_wilson"
	ExtrapFlatForward = "flat_forward"
)

// ExtrapolationMethods are the methods a curve may name.
var ExtrapolationMethods = []string{ExtrapSmithWilson, ExtrapFlatForward}

// MinAlpha is the smallest convergence speed Smith-Wilson tries (EIOPA's
// floor).
const MinAlpha = 0.05

// Extrapolation is a curve's extrapolation block.
type Extrapolation struct {
	Method               string
	LastLiquidMonths     int
	UltimateForwardRate  float64 // smith_wilson: annual effective
	ConvergenceMonths    int     // smith_wilson
	ConvergenceTolerance float64 // smith_wilson, on the continuous forward
}

// extend returns the annual effective spots by month, index 0 to
// max(through, L), where liquid holds the spots up to the last liquid point
// L (index L is the last) and tenorMonths the liquid tenors' months.
func (e *Extrapolation) extend(liquid []float64, tenorMonths []int, through int) ([]float64, error) {
	L := e.LastLiquidMonths
	if len(liquid) != L+1 {
		return nil, fmt.Errorf("extrapolation: %d liquid spots, want %d", len(liquid), L+1)
	}
	n := max(through, L)
	switch e.Method {
	case ExtrapFlatForward:
		d := Discounts(liquid, n)
		out := slices.Clone(liquid)
		for m := L + 1; m <= n; m++ {
			out = append(out, math.Pow(d[m], -12/float64(m))-1)
		}
		return out, nil
	case ExtrapSmithWilson:
		fit, err := FitSmithWilson(liquid, tenorMonths, e.UltimateForwardRate, e.ConvergenceMonths, e.ConvergenceTolerance)
		if err != nil {
			return nil, err
		}
		out := slices.Clone(liquid)
		for m := L + 1; m <= n; m++ {
			out = append(out, math.Pow(fit.Price(float64(m)/12), -12/float64(m))-1)
		}
		return out, nil
	}
	return nil, fmt.Errorf("extrapolation method %q is not known", e.Method)
}

// SmithWilson is a fitted Smith-Wilson curve.
type SmithWilson struct {
	Omega, Alpha float64
	u, zeta      []float64 // liquid tenors in years, kernel weights
}

func swKernel(omega, alpha, t, u float64) float64 {
	lo, hi := math.Min(t, u), math.Max(t, u)
	// e^(−α hi) sinh(α lo) written without overflow
	s := 0.5 * (math.Exp(-alpha*(hi-lo)) - math.Exp(-alpha*(hi+lo)))
	return math.Exp(-omega*(t+u)) * (alpha*lo - s)
}

// swKernelDt is dW(t, u)/dt.
func swKernelDt(omega, alpha, t, u float64) float64 {
	w := swKernel(omega, alpha, t, u)
	var dbr float64 // derivative of the bracket
	if t >= u {
		dbr = 0.5*alpha*math.Exp(-alpha*(t-u)) - 0.5*alpha*math.Exp(-alpha*(t+u))
	} else {
		dbr = alpha - 0.5*alpha*math.Exp(-alpha*(u-t)) - 0.5*alpha*math.Exp(-alpha*(u+t))
	}
	return -omega*w + math.Exp(-omega*(t+u))*dbr
}

// Price is the zero-coupon price at t years.
func (f *SmithWilson) Price(t float64) float64 {
	p := math.Exp(-f.Omega * t)
	for j, u := range f.u {
		p += f.zeta[j] * swKernel(f.Omega, f.Alpha, t, u)
	}
	return p
}

// Forward is the instantaneous (continuously compounded) forward at t years.
func (f *SmithWilson) Forward(t float64) float64 {
	dp := -f.Omega * math.Exp(-f.Omega*t)
	for j, u := range f.u {
		dp += f.zeta[j] * swKernelDt(f.Omega, f.Alpha, t, u)
	}
	return -dp / f.Price(t)
}

// swFitAlpha fits the kernel weights at one alpha.
func swFitAlpha(omega, alpha float64, u, prices []float64) (*SmithWilson, error) {
	n := len(u)
	a := make([][]float64, n)
	for i := range a {
		a[i] = make([]float64, n+1)
		for j := range u {
			a[i][j] = swKernel(omega, alpha, u[i], u[j])
		}
		a[i][n] = prices[i] - math.Exp(-omega*u[i])
	}
	zeta, err := solveLinear(a)
	if err != nil {
		return nil, err
	}
	return &SmithWilson{Omega: omega, Alpha: alpha, u: u, zeta: zeta}, nil
}

// solveLinear solves the augmented system a (n × n+1) by Gaussian
// elimination with partial pivoting.
func solveLinear(a [][]float64) ([]float64, error) {
	n := len(a)
	for c := 0; c < n; c++ {
		p := c
		for r := c + 1; r < n; r++ {
			if math.Abs(a[r][c]) > math.Abs(a[p][c]) {
				p = r
			}
		}
		if math.Abs(a[p][c]) < 1e-300 {
			return nil, errors.New("the Smith-Wilson system is singular")
		}
		a[c], a[p] = a[p], a[c]
		for r := c + 1; r < n; r++ {
			m := a[r][c] / a[c][c]
			for k := c; k <= n; k++ {
				a[r][k] -= m * a[c][k]
			}
		}
	}
	x := make([]float64, n)
	for r := n - 1; r >= 0; r-- {
		s := a[r][n]
		for k := r + 1; k < n; k++ {
			s -= a[r][k] * x[k]
		}
		x[r] = s / a[r][r]
	}
	for _, v := range x {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return nil, errors.New("the Smith-Wilson system has no finite solution")
		}
	}
	return x, nil
}

// FitSmithWilson fits the kernel to the prices implied by the liquid spots
// (annual effective, by month; index m) at the liquid tenors, and finds
// alpha as the smallest value ≥ MinAlpha putting the instantaneous forward
// at convergenceMonths within tol of ln(1 + ufr).
func FitSmithWilson(spots []float64, tenorMonths []int, ufr float64, convergenceMonths int, tol float64) (*SmithWilson, error) {
	if len(tenorMonths) == 0 {
		return nil, errors.New("smith_wilson needs at least one liquid tenor")
	}
	if !(1+ufr > 0) {
		return nil, errors.New("ultimate_forward_rate must be above −1")
	}
	omega := math.Log1p(ufr)
	u := make([]float64, len(tenorMonths))
	prices := make([]float64, len(tenorMonths))
	for i, m := range tenorMonths {
		if m < 1 || m >= len(spots) {
			return nil, fmt.Errorf("liquid tenor of %d months is outside the curve", m)
		}
		u[i] = float64(m) / 12
		prices[i] = math.Pow(1+spots[m], -u[i])
	}
	T := float64(convergenceMonths) / 12
	gap := func(alpha float64) (float64, error) {
		f, err := swFitAlpha(omega, alpha, u, prices)
		if err != nil {
			return 0, err
		}
		return math.Abs(f.Forward(T)-omega) - tol, nil
	}
	lo := MinAlpha
	g, err := gap(lo)
	if err != nil {
		return nil, err
	}
	alpha := lo
	if g > 0 {
		hi := lo
		for g > 0 {
			hi *= 2
			if hi > 1000 {
				return nil, fmt.Errorf("no alpha puts the forward at the convergence point within %g of the ultimate forward rate: move convergence_point out or loosen convergence_tolerance", tol)
			}
			if g, err = gap(hi); err != nil {
				return nil, err
			}
		}
		lo = hi / 2
		res, err := numeric.FindRoot(gap, numeric.Bracket{Lo: lo, Hi: hi}, numeric.Tolerance{AbsX: 1e-12, MaxIter: 200})
		if err != nil {
			return nil, err
		}
		if !res.Settled {
			return nil, fmt.Errorf("the Smith-Wilson alpha search did not settle: %s", res.Reason)
		}
		alpha = res.X
		// the root sits on the tolerance; step to the side that meets it
		if g, err = gap(alpha); err != nil {
			return nil, err
		}
		for i := 0; g > 0 && i < 1000; i++ {
			alpha += 1e-12 * math.Max(1, alpha)
			if g, err = gap(alpha); err != nil {
				return nil, err
			}
		}
		if g > 0 {
			return nil, errors.New("the Smith-Wilson alpha search did not meet the tolerance")
		}
	}
	return swFitAlpha(omega, alpha, u, prices)
}

// readExtrapolation checks an extrapolation block against the curve it is on.
func readExtrapolation(c StartingCurve, method, last *string, ufr *float64, conv *string, tol *float64) (*Extrapolation, error) {
	var errs []error
	e := &Extrapolation{}
	if method == nil {
		return nil, yamlx.Missing("method", ExtrapolationMethods...)
	}
	m, err := yamlx.Choice("method", *method, ExtrapolationMethods...)
	if err != nil {
		return nil, err
	}
	e.Method = m
	if last == nil {
		errs = append(errs, yamlx.Missing("last_liquid_point", "a tenor of the curve, such as 20y"))
	} else if t, err := ParseTenor(*last); err != nil {
		errs = append(errs, fmt.Errorf("last_liquid_point: %w", err))
	} else {
		e.LastLiquidMonths = t.Months
		if !slices.ContainsFunc(c.Tenors, func(x Tenor) bool { return x.Months == t.Months }) {
			errs = append(errs, fmt.Errorf("last_liquid_point %s is not a tenor of the curve", *last))
		}
	}
	if m == ExtrapFlatForward {
		for k, set := range map[string]bool{"ultimate_forward_rate": ufr != nil, "convergence_point": conv != nil, "convergence_tolerance": tol != nil} {
			if set {
				errs = append(errs, fmt.Errorf("%s is not used by flat_forward", k))
			}
		}
		return e, errors.Join(errs...)
	}
	if ufr == nil {
		errs = append(errs, yamlx.Missing("ultimate_forward_rate", "an annual rate, no default"))
	} else if err := yamlx.AboveMinusOne("ultimate_forward_rate", *ufr); err != nil {
		errs = append(errs, err)
	} else {
		e.UltimateForwardRate = *ufr
	}
	if conv == nil {
		errs = append(errs, yamlx.Missing("convergence_point", "a tenor such as 60y"))
	} else if t, err := ParseTenor(*conv); err != nil {
		errs = append(errs, fmt.Errorf("convergence_point: %w", err))
	} else {
		e.ConvergenceMonths = t.Months
		if t.Months <= e.LastLiquidMonths {
			errs = append(errs, errors.New("convergence_point must be after last_liquid_point"))
		}
		if t.Months > yamlx.MaxMonths {
			errs = append(errs, yamlx.OverLimit("convergence_point", t.Label, fmt.Sprintf("%dy", yamlx.MaxHorizonYears), "a curve runs at most 150 years"))
		}
	}
	if tol == nil {
		errs = append(errs, yamlx.Missing("convergence_tolerance", "a rate such as 0.0001"))
	} else if err := yamlx.Positive("convergence_tolerance", *tol); err != nil {
		errs = append(errs, err)
	} else {
		e.ConvergenceTolerance = *tol
	}
	return e, errors.Join(errs...)
}

// tail rules for a curve past its last tenor when it has no extrapolation.
const (
	flatSpot    = false // the spot repeats (the quoted rate flat, as a scenario file reads it)
	flatForward = true  // the last one-month forward holds (the forward generator's rule)
)

// build is the curve's annual effective spots by month, index 0 to
// max(through, natural length), under a shock (nil: none). The shock is
// applied to the liquid spots before extrapolation when the curve has an
// extrapolation block, to the spots as they are otherwise.
func (c *NamedCurve) build(sh *shockSpec, through int, tail bool) ([]float64, error) {
	base, err := c.Spots()
	if err != nil {
		return nil, err
	}
	if ex := c.Extrapolation; ex != nil {
		L := ex.LastLiquidMonths
		if L >= len(base) {
			return nil, fmt.Errorf("curve %s: last_liquid_point is past the curve", c.Name)
		}
		liquid := slices.Clone(base[:L+1])
		if sh != nil {
			liquid = sh.apply(liquid)
		}
		var months []int
		for _, t := range c.Tenors {
			if t.Months <= L {
				months = append(months, t.Months)
			}
		}
		return ex.extend(liquid, months, through)
	}
	if sh != nil {
		base = sh.apply(base)
	}
	n := max(through, len(base)-1)
	if tail == flatForward {
		d := Discounts(base, n)
		out := slices.Clone(base)
		for m := len(base); m <= n; m++ {
			out = append(out, math.Pow(d[m], -12/float64(m))-1)
		}
		return out, nil
	}
	for len(base) <= n {
		base = append(base, base[len(base)-1])
	}
	return base, nil
}

// SpotsTo is the curve's annual effective spots by month term, index 0 to
// max(months, the curve's last tenor): the curve's extrapolation past its
// last liquid point, or without one the last spot repeated (flat beyond the
// last tenor, as a scenario file reads it).
func (c *NamedCurve) SpotsTo(months int) ([]float64, error) {
	if months > yamlx.MaxMonths {
		return nil, yamlx.OverLimit("months", months, yamlx.MaxMonths, "a curve runs at most 150 years")
	}
	return c.build(nil, months, flatSpot)
}

// ShockedSpots is a shock's base curve with the shock applied, by month
// term to max(months, the curve's last tenor), and where the shock applied:
// "before extrapolation" (the curve has an extrapolation block) or "after
// extrapolation" (it has none, the spots as they are).
func (s *Snapshot) ShockedSpots(shock string, months int) ([]float64, string, error) {
	sd, err := s.shock(shock)
	if err != nil {
		return nil, "", err
	}
	return s.shocked(sd, months, flatSpot)
}

func (s *Snapshot) shock(name string) (ShockDef, error) {
	var names []string
	for _, sd := range s.Shocks {
		if sd.Name == name {
			return sd, nil
		}
		names = append(names, sd.Name)
	}
	return ShockDef{}, fmt.Errorf("no shock %q in the snapshot (shocks: %s)", name, yamlx.OrList(names))
}

func (s *Snapshot) shocked(sd ShockDef, months int, tail bool) ([]float64, string, error) {
	if months > yamlx.MaxMonths {
		return nil, "", yamlx.OverLimit("months", months, yamlx.MaxMonths, "a curve runs at most 150 years")
	}
	c, err := s.Curve(sd.Base)
	if err != nil {
		return nil, "", err
	}
	sp, err := parseShock(sd)
	if err != nil {
		return nil, "", fmt.Errorf("shock %s: %w", sd.Name, err)
	}
	order := "after extrapolation"
	if c.Extrapolation != nil {
		order = "before extrapolation"
	}
	spots, err := c.build(sp, months, tail)
	return spots, order, err
}
