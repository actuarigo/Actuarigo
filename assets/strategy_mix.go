package assets

// TargetMix is strategy kind target_mix: invest_new_money (its weights,
// shortfall rule and min_trade) plus a rebalance to target weights by
// bucket every rebalance_months.
//
// On a rebalance month (month a multiple of rebalance_months), with each
// holding valued by the measure (market: market value + accrued interest;
// book: book value + accrued interest) and assigned to the first bucket it
// matches (rating, in the scheme or the cm scale, and remaining term in
// (lo, hi] years, to the holding's current final principal month):
//
//	T          = Σ holding values + (cash − floor)
//	weight_b   = V_b / T, V_b the bucket's value
//
// Sales: every bucket over target_b + tolerance sells each of its holdings
// by the fraction (V_b − target_b × T) / V_b. With sale_priority the excess
// V_b − target_b × T is sold tier by tier: each of the bucket's tier 1
// holdings by min(1, excess / V_tier), what that leaves from tier 2, and so
// on. If cash after those sales is still below the minimum, the shortfall
// rule covers the rest, tier by tier too.
// Purchases: with T recomputed after the sales, every bucket under
// target_b − tolerance buys par = target_b × T − V_b of its templates in
// equal shares, all such purchases scaled down together if they need more
// than the investable cash. A bucket of cm ratings only (mortgage loans,
// held only) has no templates and buys nothing, whatever its weight.
// Buckets inside the band trade nothing; holdings in no bucket, external
// assets (hold-only) and holdings in sale_priority's never tier are counted
// in T but never rebalanced.
// Reinvest (every month): what cash is left above the minimum is invested
// as invest_new_money would.
type TargetMix struct {
	NewMoney
}

func (m *TargetMix) rebalances(month int) bool { return month%m.Spec.RebalanceMonths == 0 }

// pricesAt: a rebalancing month values the holdings and sells at market,
// and any month short of the cash minimum sells (pricesWhen).
func (m *TargetMix) pricesAt(month int, s *State, x *Context) bool {
	return m.rebalances(month) || m.NewMoney.pricesAt(month, s, x)
}

// value is a holding's value by the measure.
func (m *TargetMix) value(h *Holding) float64 {
	if m.Spec.Measure == MeasureBook {
		return h.BookValue + h.AccruedInterest
	}
	return h.MarketValue + h.AccruedInterest
}

// bucketOf is the index of the first bucket h matches at the end of month,
// or −1.
func (m *TargetMix) bucketOf(h *Holding, month int) int {
	return firstBucket(m.Spec.Buckets, h.Bond.Rating, remaining(h, month))
}

// values returns each bucket's value, each holding's bucket and T.
func (m *TargetMix) values(s *State, x *Context) (v []float64, of []int, total float64) {
	v, of = make([]float64, len(m.Spec.Buckets)), make([]int, len(s.Holdings))
	total = s.Cash - x.CashMinimum
	for i := range s.Holdings {
		h := &s.Holdings[i]
		of[i] = -1
		if h.Matured {
			continue
		}
		val := m.value(h)
		total += val
		if !s.Sellable(i) {
			continue // an external asset or a never holding: in T, in no bucket
		}
		if of[i] = m.bucketOf(h, x.Month); of[i] >= 0 {
			v[of[i]] += val
		}
	}
	return v, of, total
}

func (m *TargetMix) Sales(month int, s *State, x *Context) []Sale {
	var out []Sale
	cash := s.Cash
	var left []float64
	if m.rebalances(month) {
		v, of, total := m.values(s, x)
		if total > 0 {
			left = make([]float64, len(s.Holdings))
			for i := range left {
				left[i] = 1
			}
			for k := range m.Spec.Buckets {
				target := m.Spec.targetAt(k, month)
				if v[k] <= 0 || v[k]/total <= target+m.Spec.Tolerance {
					continue
				}
				// The excess is sold tier by tier (sale_priority): from tier
				// 1's holdings in the bucket at one fraction, and only what
				// they cannot cover from tier 2, and so on. With one tier,
				// every holding of the bucket at f = excess / V_b.
				var in []int
				for i := range s.Holdings {
					if of[i] == k {
						in = append(in, i)
					}
				}
				excess := v[k] - target*total
				for t, tier := range byTier(s, in) {
					vt := 0.0
					for _, i := range tier {
						vt += m.value(&s.Holdings[i])
					}
					if t > 0 && excess <= 1e-9*max(1, vt) {
						break // covered by the tiers before: rounding is not a trade
					}
					f := min(1, excess/vt)
					for _, i := range tier {
						h := &s.Holdings[i]
						if f*h.Par < m.Spec.MinTrade {
							continue
						}
						out = append(out, Sale{Holding: i, Fraction: f, Reason: ReasonRebalance})
						cash += SaleProceeds(h, f, x.CostRate)
						left[i] = 1 - f
					}
					excess -= f * vt
				}
			}
		}
	}
	if short := x.CashMinimum - cash; short > 0 {
		out = append(out, m.cover(s, x, short, left)...)
	}
	return out
}

func (m *TargetMix) Purchases(month int, s *State, x *Context) []Purchase {
	if !m.rebalances(month) {
		return nil
	}
	v, _, total := m.values(s, x)
	investable := s.Cash - x.CashMinimum
	if total <= 0 || investable <= 0 {
		return nil
	}
	need := make([]float64, len(v))
	spend := 0.0
	for k, b := range m.Spec.Buckets {
		if len(b.Templates) == 0 {
			continue // a bucket of mortgages (cm ratings only) buys nothing
		}
		if target := m.Spec.targetAt(k, month); v[k]/total < target-m.Spec.Tolerance {
			need[k] = target*total - v[k]
			spend += need[k] * (1 + x.CostRate)
		}
	}
	scale := 1.0
	if spend > investable {
		scale = investable / spend
	}
	var out []Purchase
	for k, b := range m.Spec.Buckets {
		if need[k] <= 0 {
			continue
		}
		par := scale * need[k] / float64(len(b.Templates))
		if par < m.Spec.MinTrade {
			continue
		}
		for _, t := range b.Templates {
			out = append(out, x.Buy(t, par, ReasonRebalance))
		}
	}
	return out
}
