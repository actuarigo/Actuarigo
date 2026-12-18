package generate

// The generators' random numbers: their own, not math/rand, so a Go
// upgrade cannot move a generated set. Each normal draw is a function of
// (seed, scenario, stream, draw) alone, through a counter-based mixer
// (SplitMix64's finalizer), so scenario k is the same whether 10 or 10,000
// scenarios are generated, serially or in parallel. Matching the Academy
// workbook's random stream (its C3RNG) is not a goal.

import (
	"fmt"
	"math"
)

// mix is SplitMix64's step and finalizer (Steele, Lea and Flood, "Fast
// splittable pseudorandom number generators", 2014): a bijection of the 64
// bits that passes BigCrush on a counter.
func mix(x uint64) uint64 {
	x += 0x9e3779b97f4a7c15
	x = (x ^ (x >> 30)) * 0xbf58476d1ce4e5b9
	x = (x ^ (x >> 27)) * 0x94d049bb133111eb
	return x ^ (x >> 31)
}

// Random streams within a scenario: each process has its own, so adding a
// draw to one never moves another.
const (
	streamInterest = 1 // the AIRG's three interest rate shocks
	streamFunds    = 2 // the AIRG's eleven fund shocks
)

// stream is one scenario's stream of draws.
type stream struct {
	key uint64
}

func newStream(seed uint64, scenario int, s int) stream {
	h := mix(seed)
	h = mix(h ^ uint64(scenario))
	return stream{key: mix(h ^ uint64(s))}
}

// uniform is draw n of the stream, on (0, 1): the top 53 bits, centered in
// their interval, so neither 0 nor 1 is drawn.
func (s stream) uniform(n int) float64 {
	return (float64(mix(s.key^uint64(n))>>11) + 0.5) / (1 << 53)
}

// normal is draw n of the stream as a standard normal.
func (s stream) normal(n int) float64 {
	return invNormal(s.uniform(n))
}

// invNormal is the standard normal quantile, by Wichura's algorithm AS 241
// (PPND16, "The percentage points of the normal distribution", Applied
// Statistics 37, 1988), accurate to about 1e-16, for p in (0, 1).
func invNormal(p float64) float64 {
	q := p - 0.5
	if math.Abs(q) <= 0.425 {
		r := math.FMA(-q, q, 0.180625)
		return q * horner(r, &centralNum) / horner(r, &centralDen)
	}
	r := p
	if q > 0 {
		r = 1 - p
	}
	r = math.Sqrt(-logPortable(r))
	var x float64
	if r <= 5 {
		r -= 1.6
		x = horner(r, &nearNum) / horner(r, &nearDen)
	} else {
		r -= 5
		x = horner(r, &tailNum) / horner(r, &tailDen)
	}
	if q < 0 {
		return -x
	}
	return x
}

// horner is the polynomial with coefficients c (highest power first) at r,
// each step an explicit fused multiply-add: the compiler fuses a*r+b on
// some platforms (arm64) and not on others (amd64), so writing the fusion
// out makes every platform compute the same draws.
func horner(r float64, c *[8]float64) float64 {
	v := c[0]
	for _, k := range c[1:] {
		v = math.FMA(v, r, k)
	}
	return v
}

// logPortable is the natural logarithm of x > 0 by the algorithm of Go's
// pure-Go math.Log (fdlibm's e_log.c), with every product rounded on its
// own (an explicit float64 conversion prevents fusion). math.Log is
// assembly on amd64 and fusable Go on arm64, so the two can differ in the
// last bit; this one is the same on every platform. Within an ulp of
// math.Log (TestLogPortable).
func logPortable(x float64) float64 {
	const (
		ln2Hi = 6.93147180369123816490e-01 /* 3fe62e42 fee00000 */
		ln2Lo = 1.90821492927058770002e-10 /* 3dea39ef 35793c76 */
		l1    = 6.666666666666735130e-01   /* 3FE55555 55555593 */
		l2    = 3.999999999940941908e-01   /* 3FD99999 9997FA04 */
		l3    = 2.857142874366239149e-01   /* 3FD24924 94229359 */
		l4    = 2.222219843214978396e-01   /* 3FCC71C5 1D8E78AF */
		l5    = 1.818357216161805012e-01   /* 3FC74664 96CB03DE */
		l6    = 1.531383769920937332e-01   /* 3FC39A09 D078C69F */
		l7    = 1.479819860511658591e-01   /* 3FC2F112 DF3E5244 */
	)
	if !(x > 0) || math.IsInf(x, 1) {
		return math.Log(x) // the special cases; never a draw
	}
	f1, ki := math.Frexp(x)
	if f1 < math.Sqrt2/2 {
		f1 *= 2
		ki--
	}
	f := f1 - 1
	k := float64(ki)
	s := f / (2 + f)
	s2 := float64(s * s)
	s4 := float64(s2 * s2)
	t1 := float64(s2 * (l1 + float64(s4*(l3+float64(s4*(l5+float64(s4*l7)))))))
	t2 := float64(s4 * (l2 + float64(s4*(l4+float64(s4*l6)))))
	r := t1 + t2
	hfsq := float64(float64(0.5*f) * f)
	return float64(k*ln2Hi) - ((hfsq - (float64(s*(hfsq+r)) + float64(k*ln2Lo))) - f)
}

// Wichura's AS 241 coefficients, highest power first: numerator and
// denominator of the central region (|p-0.5| <= 0.425), the near tail
// (r <= 5) and the far tail.
var (
	centralNum = [8]float64{2509.0809287301226727, 33430.575583588128105, 67265.770927008700853, 45921.953931549871457, 13731.693765509461125, 1971.5909503065514427, 133.14166789178437745, 3.387132872796366608}
	centralDen = [8]float64{5226.495278852854561, 28729.085735721942674, 39307.89580009271061, 21213.794301586595867, 5394.1960214247511077, 687.1870074920579083, 42.313330701600911252, 1}
	nearNum    = [8]float64{7.7454501427834140764e-4, 0.0227238449892691845833, 0.24178072517745061177, 1.27045825245236838258, 3.64784832476320460504, 5.7694972214606914055, 4.6303378461565452959, 1.42343711074968357734}
	nearDen    = [8]float64{1.05075007164441684324e-9, 5.475938084995344946e-4, 0.0151986665636164571966, 0.14810397642748007459, 0.68976733498510000455, 1.6763848301838038494, 2.05319162663775882187, 1}
	tailNum    = [8]float64{2.01033439929228813265e-7, 2.71155556874348757815e-5, 0.0012426609473880784386, 0.026532189526576123093, 0.29656057182850489123, 1.7848265399172913358, 5.4637849111641143699, 6.6579046435011037772}
	tailDen    = [8]float64{2.04426310338993978564e-15, 1.4215117583164458887e-7, 1.8463183175100546818e-5, 7.868691311456132591e-4, 0.0148753612908506148525, 0.13692988092273580531, 0.59983220655588793769, 1}
)

// Cholesky is the lower triangular L with L Lᵀ = c, for a correlation
// matrix c; name names the matrix in the error when c is not symmetric
// positive definite.
func Cholesky(c [][]float64, name string) ([][]float64, error) {
	n := len(c)
	l := make([][]float64, n)
	for i := range l {
		if len(c[i]) != n {
			return nil, fmt.Errorf("%s: row %d has %d entries; the matrix is %d by %d", name, i+1, len(c[i]), n, n)
		}
		l[i] = make([]float64, n)
	}
	for i := 0; i < n; i++ {
		if c[i][i] != 1 {
			return nil, fmt.Errorf("%s: diagonal entry %d is %v; a correlation matrix has 1 on its diagonal", name, i+1, c[i][i])
		}
		for j := 0; j < i; j++ {
			if c[i][j] != c[j][i] {
				return nil, fmt.Errorf("%s: entries (%d,%d) = %v and (%d,%d) = %v differ; a correlation matrix is symmetric", name, i+1, j+1, c[i][j], j+1, i+1, c[j][i])
			}
			if c[i][j] < -1 || c[i][j] > 1 {
				return nil, fmt.Errorf("%s: entry (%d,%d) = %v is outside [-1, 1]", name, i+1, j+1, c[i][j])
			}
		}
	}
	for i := 0; i < n; i++ {
		for j := 0; j <= i; j++ {
			s := c[i][j]
			for k := 0; k < j; k++ {
				s -= l[i][k] * l[j][k]
			}
			if i == j {
				if !(s > 0) {
					return nil, fmt.Errorf("%s is not positive definite (it fails at row %d): check its correlations", name, i+1)
				}
				l[i][i] = math.Sqrt(s)
			} else {
				l[i][j] = s / l[j][j]
			}
		}
	}
	return l, nil
}

// correlate writes L z into out: independent normals z made correlated.
func correlate(l [][]float64, z, out []float64) {
	for i, row := range l {
		s := 0.0
		for j := 0; j <= i; j++ {
			s += row[j] * z[j]
		}
		out[i] = s
	}
}
