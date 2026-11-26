package compile

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// CloseModelPrefix starts the name of a close's model file (CloseModel).
const CloseModelPrefix = ".close_"

// CloseModel writes the close's model file (EB2a §2.1, D4) into dir: a file
// that extends the model's projection file projectionFile with the close's
// valuation date and the valuation's horizon, and returns its path. The
// settings loader's own extends reads it: one settings reader, and the two
// values reach every key that reads them (the LCF key, the scenario sets'
// horizon, the curves' terms). Everything else is the model's: its lines,
// portfolios, structure and run settings. A close's run writes it beside the
// materialised projection; a page's preview into a scratch folder.
func CloseModel(dir, projectionFile, date string, horizonYears int) (string, error) {
	d, err := time.Parse(time.DateOnly, date)
	if err != nil {
		return "", fmt.Errorf("close %q: a date as YYYY-MM-DD", date)
	}
	if err := yamlx.MonthEnd("valuation_date", d); err != nil {
		return "", err
	}
	base := filepath.Base(projectionFile)
	path := filepath.Join(dir, CloseModelPrefix+base)
	ref := base
	if dir != filepath.Dir(projectionFile) {
		if ref, err = filepath.Abs(projectionFile); err != nil {
			return "", err
		}
	}
	body := "# The close's model (EB2a): the model's file at the close's valuation date and the valuation's horizon. Written by actuarigo for a run.\n" +
		"extends: " + strconv.Quote(ref) + "\n" +
		"valuation_date: " + date + "\n" +
		"horizon_years: " + strconv.Itoa(horizonYears) + "\n"
	if err := yamlx.WriteFileAtomic(path, []byte(body), 0o644); err != nil {
		return "", err
	}
	return path, nil
}

// WithHeld is setup, a valuation of the model whose settings are set, with
// the entities an earlier valuation of the model on the same basis lists
// (EB2a §5, P4): for each basis, in the model's order, an entity belongs to
// the first valuation listing it (a blank list lists every entity), and a
// later one leaves it out (Setup.HeldElsewhere); Setup.Others are the
// earlier valuations' files read. Nothing is refused.
func WithHeld(set projection.Settings, setup reporting.Setup) (reporting.Setup, error) {
	if setup.Basis() == "" {
		return setup, nil
	}
	setup.HeldElsewhere, setup.Others = nil, nil
	for _, other := range set.Reporting {
		if other.Name == setup.Name {
			break
		}
		o, err := reporting.LoadSetup(other.File, other.Name)
		if err != nil {
			return setup, fmt.Errorf("valuation %s: %w", other.Name, err)
		}
		setup.Others = append(setup.Others, o.Sources...)
		if o.Basis() != setup.Basis() {
			continue
		}
		listed := o.Scope[o.Regime].Entities
		if listed == nil && set.Structure != nil {
			for _, e := range set.Structure.Entities {
				listed = append(listed, e.Name)
			}
		}
		for _, e := range listed {
			if setup.HeldElsewhere == nil {
				setup.HeldElsewhere = map[string]string{}
			}
			if _, held := setup.HeldElsewhere[e]; !held {
				setup.HeldElsewhere[e] = other.Name
			}
		}
	}
	return setup, nil
}

// PreviewSetup is setup as the close of date reads it, for a page that
// compiles a valuation outside a close (the setup readback, a setup save's
// check): the held-elsewhere scope (WithHeld) and the per-close settings of
// date (ForClose), the path a close's run takes. date "" is the model's own
// valuation date.
func PreviewSetup(set projection.Settings, setup reporting.Setup, plans []*plan.Plan, date string) (reporting.Setup, error) {
	if date == "" {
		date = set.ValuationDate.Format(time.DateOnly)
	}
	setup, err := WithHeld(set, setup)
	if err != nil {
		return setup, err
	}
	setup, _, err = ForClose(setup, plans, date)
	return setup, err
}

// PreviewModel loads the model o names as the close of date with the
// horizon given reads it (CloseModel, written into a scratch folder that is
// removed once the model is loaded). date "" loads the model's own file.
func PreviewModel(o runner.Options, date string, horizonYears int) (*runner.Model, error) {
	if date == "" {
		return runner.LoadModel(o)
	}
	scratch, err := os.MkdirTemp("", "actuarigo-close-model-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	if o.Projection, err = CloseModel(scratch, o.Projection, date, horizonYears); err != nil {
		return nil, err
	}
	return runner.LoadModel(o)
}
