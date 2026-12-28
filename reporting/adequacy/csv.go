package adequacy

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

var Headers = map[string]string{
	"ledger":      "pool,imr_total,imr_nonadmitted,imr_admitted,avr,authority,as_of",
	"releases":    "pool,month,amount",
	"assignments": "pool,segment,holding,share",
	"events":      "pool,holding,kind,classification,life_months",
	"runoff":      "pool,line,cell,component,month,amount",
	"terminal":    "pool,set,scenario,variant,trial_amount,asset_delta,liability_delta,evidence",
}

// Number distinguishes a supplied zero from a blank additive amount.
type Number struct {
	Value    float64
	Supplied bool
}

// Row holds the fields of one input record. TrialCents is exact for
// matching. TrialAmount is the corresponding amount in currency units.
type Row struct {
	Pool, Segment, Holding            string
	Kind, Classification              string
	Line, Cell, Component             string
	Set, Scenario, Variant            string
	Authority, Evidence               string
	Month                             int
	LifeMonths                        *int
	AsOf                              time.Time
	TrialCents                        int64
	AllTrials                         bool
	TrialAmount                       float64
	Total, Nonadmitted, Admitted, AVR Number
	Amount, Share                     Number
	AssetDelta, LiabilityDelta        Number
}

func decimal(s string) (Number, error) {
	if s == "" {
		return Number{}, nil
	}
	v, err := yamlx.ParseFinite(s)
	return Number{v, true}, err
}

func months(s string, min int) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || n < min {
		return 0, fmt.Errorf("expected an integer month of at least %d", min)
	}
	if n > yamlx.MaxMonths {
		return 0, yamlx.OverLimit("month", n, yamlx.MaxMonths, "shorten the series")
	}
	return n, nil
}

func parse(kind string, f []string) (Row, error) {
	r := Row{Pool: f[0]}
	var err error
	switch kind {
	case "ledger":
		for i, v := range []*Number{&r.Total, &r.Nonadmitted, &r.Admitted, &r.AVR} {
			if *v, err = decimal(f[i+1]); err != nil {
				return r, err
			}
		}
		r.Authority = f[5]
		if f[6] != "" {
			r.AsOf, err = time.Parse(time.DateOnly, f[6])
		}
	case "assignments":
		r.Segment, r.Holding = f[1], f[2]
		r.Share, err = decimal(f[3])
		if err == nil {
			err = yamlx.Within("share", r.Share.Value, 0, 1)
		}
	case "events":
		r.Holding, r.Kind, r.Classification = f[1], f[2], f[3]
		if !slices.Contains([]string{"sale", "call"}, r.Kind) || !slices.Contains([]string{"", "rate", "credit", "other", "unknown"}, r.Classification) {
			return r, fmt.Errorf("invalid event kind or classification")
		}
		if f[4] != "" {
			var life int
			life, err = months(f[4], 1)
			r.LifeMonths = &life
		}
	case "runoff", "releases":
		min := 1
		if kind == "runoff" {
			r.Line, r.Cell, r.Component = f[1], f[2], f[3]
			if !slices.Contains([]string{"vm20", "additional", "other"}, r.Component) {
				return r, fmt.Errorf("invalid runoff component %q", r.Component)
			}
			min = 0
		}
		if r.Month, err = months(f[len(f)-2], min); err == nil {
			r.Amount, err = decimal(f[len(f)-1])
		}
		if kind == "runoff" && r.Amount.Value < 0 {
			return r, fmt.Errorf("negative runoff")
		}
	case "terminal":
		r.Set, r.Scenario, r.Variant, r.Evidence = f[1], f[2], f[3], f[7]
		if r.Variant != "base" && r.Variant != "npr_only" {
			return r, fmt.Errorf("invalid variant %q", r.Variant)
		}
		if r.AssetDelta, err = decimal(f[5]); err != nil {
			return r, err
		}
		if r.LiabilityDelta, err = decimal(f[6]); err != nil {
			return r, err
		}
		if r.AllTrials = f[4] == "all"; r.AllTrials {
			if r.AssetDelta.Value != 0 || r.LiabilityDelta.Value != 0 {
				return r, fmt.Errorf("all trials requires zero deltas")
			}
		} else {
			r.TrialCents, err = strconv.ParseInt(f[4], 10, 64)
			if err != nil || r.TrialCents < 0 {
				return r, fmt.Errorf("expected nonnegative whole cents or all")
			}
			r.TrialAmount = float64(r.TrialCents) / 100
		}
	}
	return r, err
}

type rowKey struct {
	pool, a, b, c string
	month         int
	cents         int64
}

func (r Row) key(kind string) rowKey {
	k := rowKey{pool: r.Pool, month: r.Month}
	switch kind {
	case "assignments":
		k.a, k.b = r.Segment, r.Holding
	case "events":
		k.a, k.b = r.Holding, r.Kind
	case "runoff":
		k.a, k.b, k.c = r.Line, r.Cell, r.Component
	case "terminal":
		k.a, k.b, k.c = r.Set, r.Scenario, r.Variant
	}
	return k
}

// Read streams typed rows. Only the bounded uniqueness index is retained.
func Read(ctx context.Context, kind string, src io.Reader, visit func(Row) error) error {
	reader := yamlx.NewCSVReader(src)
	header, err := reader.Read()
	if err != nil {
		return err
	}
	if Headers[kind] == "" || !slices.Equal(header, strings.Split(Headers[kind], ",")) {
		return fmt.Errorf("%s: expected %s", kind, Headers[kind])
	}
	seen := map[rowKey]bool{}
	trials := map[rowKey]bool{}
	for i := 1; ; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		f, err := reader.Read()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		if i > yamlx.MaxRateTableRows {
			return yamlx.OverLimit(kind, i, yamlx.MaxRateTableRows, "reduce the number of rows")
		}
		for j := range f {
			f[j] = strings.TrimSpace(f[j])
		}
		r, err := parse(kind, f)
		if err != nil {
			return fmt.Errorf("%s row %d: %w", kind, i, err)
		}
		k := r.key(kind)
		needsPair := kind == "assignments" || kind == "runoff" || kind == "terminal"
		if k.pool == "" || (needsPair && (k.a == "" || k.b == "")) || (kind == "events" && k.a == "") {
			return fmt.Errorf("%s row %d: missing identifier", kind, i)
		}
		if kind == "terminal" {
			if all, ok := trials[k]; ok && (all || r.AllTrials) {
				return fmt.Errorf("terminal row %d: overlapping trials", i)
			}
			trials[k] = r.AllTrials
			k.cents = r.TrialCents
		}
		if seen[k] {
			return fmt.Errorf("%s row %d: duplicate key", kind, i)
		}
		seen[k] = true
		if err := visit(r); err != nil {
			return err
		}
	}
}
