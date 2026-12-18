package generate

// The AIRG's statistics file (output.stats), accumulated while the
// scenarios stream: percentiles of the 1-, 10- and 20-year rates and of
// each fund's wealth ratio (its index level, 1 at month 0) at months 12,
// 60, 120, 240 and 360, and the mean 20-year rate by month. Only the
// months needed are kept.
//
// The file is long: variable,month,statistic,value, one row each, so a
// reference file from the Academy's workbook in the same shape compares
// row by row (TestAIRGCalibration). Percentiles interpolate linearly
// between order statistics (Excel's PERCENTILE.INC, numpy's default).

import (
	"bytes"
	"fmt"
	"math"
	"slices"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios"
)

// statMonths and statPercentiles are what the statistics file reports.
var (
	statMonths      = []int{12, 60, 120, 240, 360}
	statPercentiles = []float64{1, 2.5, 5, 10, 25, 50, 75, 90, 95, 97.5, 99}
	statTenors      = []struct {
		name   string
		months int
	}{{"ust_1y", 12}, {"ust_10y", 120}, {"ust_20y", 240}}
)

type stats struct {
	months  []int    // statMonths within the plan
	vars    []string // ust_1y, ust_10y, ust_20y, then each written fund
	rateCol []int    // the rates' tenor columns
	values  [][][]float64
	sum20   []float64 // sum of the 20-year rate by month
	n       int
	col20   int
}

func newStats(p Plan) *stats {
	s := &stats{col20: -1}
	for _, m := range statMonths {
		if m <= p.Months {
			s.months = append(s.months, m)
		}
	}
	for _, t := range statTenors {
		if k, err := scenarios.TenorIndex(p.Tenors, fmt.Sprintf("%dm", t.months)); err == nil {
			s.vars = append(s.vars, t.name)
			s.rateCol = append(s.rateCol, k)
			if t.months == 240 {
				s.col20 = k
			}
		}
	}
	s.vars = append(s.vars, p.Indices...)
	s.values = make([][][]float64, len(s.vars))
	for i := range s.values {
		s.values[i] = make([][]float64, len(s.months))
	}
	if s.col20 >= 0 {
		s.sum20 = make([]float64, p.Months+1)
	}
	return s
}

// add takes one scenario's values.
func (s *stats) add(b *ScenarioBuf) {
	if s == nil {
		return
	}
	s.n++
	for mi, m := range s.months {
		for i, k := range s.rateCol {
			s.values[i][mi] = append(s.values[i][mi], b.Rates[m][k])
		}
		for j := range b.Levels[m] {
			i := len(s.rateCol) + j
			s.values[i][mi] = append(s.values[i][mi], b.Levels[m][j])
		}
	}
	for t := range s.sum20 {
		s.sum20[t] += b.Rates[t][s.col20]
	}
}

// percentile is the p-th percentile (0 to 100) of sorted xs, linear
// between order statistics.
func percentile(sorted []float64, p float64) float64 {
	n := len(sorted)
	if n == 1 {
		return sorted[0]
	}
	h := p / 100 * float64(n-1)
	lo := int(math.Floor(h))
	if lo >= n-1 {
		return sorted[n-1]
	}
	return sorted[lo] + (h-float64(lo))*(sorted[lo+1]-sorted[lo])
}

func (s *stats) csv() []byte {
	var b bytes.Buffer
	b.WriteString("variable,month,statistic,value\n")
	row := func(v string, m int, stat string, x float64) {
		b.WriteString(v)
		b.WriteByte(',')
		b.WriteString(strconv.Itoa(m))
		b.WriteByte(',')
		b.WriteString(stat)
		b.WriteByte(',')
		b.WriteString(strconv.FormatFloat(x, 'f', decimals, 64))
		b.WriteByte('\n')
	}
	for i, v := range s.vars {
		for mi, m := range s.months {
			xs := slices.Clone(s.values[i][mi])
			slices.Sort(xs)
			for _, p := range statPercentiles {
				row(v, m, "p"+strconv.FormatFloat(p, 'f', -1, 64), percentile(xs, p))
			}
		}
	}
	for t, sum := range s.sum20 {
		row("ust_20y", t, "mean", sum/float64(s.n))
	}
	return b.Bytes()
}

// write is used when checking the calibration without writing a scenario set.
func (s *stats) write(path string) error {
	return yamlx.WriteNewFileAtomic(path, s.csv(), 0o644)
}
