package assets

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
)

// Sale priority (AM0c, owner decision D12): which holdings a strategy sells
// first, which last and which never. The portfolio assumptions file's
// sale_priority, and the strategy file's bought_assets.sale_priority for
// what the strategy buys, are holding rules giving each holding a tier, an
// integer from 1 (sold first), or never:
//
//	sale_priority:
//	  - {kind: external, value: never}
//	  - {rating: [BBB, BB, B, CCC], value: 2}
//	  - {value: 1}
//
// A whole tier is sold before the next: the shortfall rule (sell_pro_rata,
// sell_shortest, sell_losses_first, ...) orders the holdings within a tier
// and breaks its ties (NewMoney.cover), and a target mix sells an
// overweight bucket's excess from its tier 1 holdings first (TargetMix).
// A never holding is unsellable exactly as an external asset is
// (State.Sellable): never sold for a shortfall, and in a target mix
// counted in T but in no bucket. Absent everywhere, every holding is in
// tier 1: one tier, today's behaviour.
//
// When one portfolio of a pool gives sale_priority every portfolio must
// (tiers are compared across the pool), its rules must resolve for every
// holding, and bought_assets must give it too. External assets take only
// never (they are hold-only).

// saleTier is a holding's sale tier: 1 (sold first), 2, ..., or saleNever.
type saleTier int

// saleNever is the tier of a holding that is never sold.
const saleNever saleTier = -1

// saleTierWord is the YAML word for saleNever.
const saleTierWord = "never"

// saleTierHelp ends a message about a sale_priority value.
const saleTierHelp = "give an integer from 1 (sold first), or never"

// UnmarshalYAML reads a tier: an integer from 1, or the word never.
func (t *saleTier) UnmarshalYAML(unmarshal func(any) error) error {
	var raw any
	if err := unmarshal(&raw); err != nil {
		return err
	}
	switch x := raw.(type) {
	case string:
		if strings.TrimSpace(x) == saleTierWord {
			*t = saleNever
			return nil
		}
		if n, err := strconv.ParseInt(strings.TrimSpace(x), 10, 64); err == nil {
			got, err := tierOf(float64(n), x)
			*t = got
			return err
		}
		return fmt.Errorf("sale_priority %q is not a sale tier: %s", x, saleTierHelp)
	case uint64:
		got, err := tierOf(float64(x), strconv.FormatUint(x, 10))
		*t = got
		return err
	case int64:
		got, err := tierOf(float64(x), strconv.FormatInt(x, 10))
		*t = got
		return err
	case float64:
		got, err := tierOf(x, strconv.FormatFloat(x, 'g', -1, 64))
		*t = got
		return err
	}
	return fmt.Errorf("sale_priority %v is not a sale tier: %s", raw, saleTierHelp)
}

// FromNumber is a tier read from a holdings attribute (from_holdings).
func (saleTier) FromNumber(x float64) (saleTier, error) {
	return tierOf(x, strconv.FormatFloat(x, 'g', -1, 64))
}

// tierOf checks a number as a tier: an integer from 1 that fits an int32
// (tiers are sorted, never allocated by).
func tierOf(x float64, text string) (saleTier, error) {
	if x < 1 || x != math.Trunc(x) || x > math.MaxInt32 {
		return 0, fmt.Errorf("sale_priority %s is not a sale tier: %s", text, saleTierHelp)
	}
	return saleTier(x), nil
}

func (t saleTier) String() string {
	if t == saleNever {
		return saleTierWord
	}
	return strconv.Itoa(int(t))
}

// saleTier is a bond's sale tier: its holding rules', or 1.
func (b *Bond) saleTier() saleTier {
	if b.assumed == nil || b.assumed.tier == 0 {
		return 1
	}
	return b.assumed.tier
}

// SaleTier is holding i's sale tier (sale_priority): tier 1 is sold first;
// never reports a holding the built-in strategies never sell (Sellable is
// false for it). A Go strategy may read it or ignore it.
func (s *State) SaleTier(i int) (tier int, never bool) {
	t := s.Holdings[i].Bond.saleTier()
	if t == saleNever {
		return 0, true
	}
	return int(t), false
}

// byTier splits holdings (indexes into s.Holdings, none of them never) by
// sale tier, lowest first, each tier's holdings in their order in live.
// With one tier it is [][]int{live}.
func byTier(s *State, live []int) [][]int {
	var tiers []saleTier
	for _, i := range live {
		if t := s.Holdings[i].Bond.saleTier(); !slices.Contains(tiers, t) {
			tiers = append(tiers, t)
		}
	}
	if len(tiers) <= 1 {
		return [][]int{live}
	}
	slices.Sort(tiers)
	out := make([][]int, len(tiers))
	for _, i := range live {
		k := slices.Index(tiers, s.Holdings[i].Bond.saleTier())
		out[k] = append(out[k], i)
	}
	return out
}

// SaleTiers summarises a portfolio's sale_priority as loaded, for the load
// report: the tiers its holdings are in, lowest first, and how many are
// never sold. Nil when the portfolio gives no sale_priority.
type SaleTiers struct {
	Tiers []int
	Never int
}

// String is the summary as the load report writes it: "tiers 1, 2; never 3".
func (t *SaleTiers) String() string {
	parts := make([]string, len(t.Tiers))
	for i, n := range t.Tiers {
		parts[i] = strconv.Itoa(n)
	}
	s := "tiers " + strings.Join(parts, ", ")
	if len(t.Tiers) == 1 {
		s = "tier " + parts[0]
	}
	if len(t.Tiers) == 0 {
		s = "no tier"
	}
	return fmt.Sprintf("%s; never %d", s, t.Never)
}

// checkSaleCoverage refuses a pool where some portfolios give sale_priority
// and others do not: tiers are compared across the pool, so a stated and an
// unstated basis never mix.
func checkSaleCoverage(ps []PortfolioSpec, as []*PortfolioAssumptions) error {
	given := -1
	for i, a := range as {
		if a.HasSalePriority() {
			given = i
			break
		}
	}
	if given < 0 {
		return nil
	}
	var errs errList
	for i, a := range as {
		if !a.HasSalePriority() {
			errs.addf("portfolio %s gives no sale_priority (%s), but portfolio %s does (%s): tiers are compared across the pool, so give %s one",
				ps[i].Name, a.SourceFile, ps[given].Name, as[given].SourceFile, ps[i].Name)
		}
	}
	return errs.joined("")
}

// saleTiersOf summarises bonds' sale tiers (SaleTiers).
func saleTiersOf(bonds []Bond) *SaleTiers {
	out := &SaleTiers{}
	for i := range bonds {
		switch t := bonds[i].saleTier(); {
		case t == saleNever:
			out.Never++
		case !slices.Contains(out.Tiers, int(t)):
			out.Tiers = append(out.Tiers, int(t))
		}
	}
	slices.Sort(out.Tiers)
	return out
}
