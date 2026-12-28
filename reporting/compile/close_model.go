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
// valuation date and the valuation's horizon, and returns its path. A
// valuation's load of it leaves out the model's index scenarios
// (runner.ValuationIndex). The
// settings loader's own extends reads it: one settings reader, and the two
// values reach every key that reads them (the LCF key, the scenario sets'
// horizon, the curves' terms). Everything else is the model's: its lines,
// portfolios, structure and run settings. A close's run writes it beside the
// materialized projection; a page's preview into a scratch folder.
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

// ModelSettings are the model's settings as a valuation reads them: its
// projection file at path without its index scenarios, which a valuation
// never reads (projection.LoadSettingsWithoutIndex).
func ModelSettings(path string) (projection.Settings, error) {
	s, err := projection.LoadSettingsWithoutIndex(path)
	if err != nil {
		return projection.Settings{}, err
	}
	return *s, nil
}

// ValuationIndex is the index scenario set the valuation names for its
// close on date (its Scenarios and rates page, carried from an earlier
// close's entry), for every model a close of it loads: none is a flat
// index. A valuation never reads the model's own index file (owner,
// 2026-12-13; runner.ValuationIndex).
func ValuationIndex(setup reporting.Setup, date string) *runner.ValuationIndex {
	p, _ := setup.IndexScenarios(date)
	return &runner.ValuationIndex{File: p}
}

// WithHeld is setup, a valuation of the model whose settings are set, with
// the entities an earlier valuation of the model on the same basis lists
// (EB2a §5, P4): for each basis, in the model's order, an entity belongs to
// the first valuation listing it (a blank list lists every entity), and a
// later one leaves it out (Setup.HeldElsewhere); Setup.Others are the
// earlier valuations' files read. An earlier file of the basis that its page
// is to put right (reporting.Repair) is refused, as its own run refuses it;
// one of another basis says nothing this valuation reads.
func WithHeld(set projection.Settings, setup reporting.Setup) (reporting.Setup, error) {
	return withHeld(set, setup, nil)
}

// WithHeldForPage is WithHeld for a page and a save, where an earlier
// valuation whose file is to be put right still says its entities: stopped
// are those valuations' names. A run, which WithHeld stops, is refused until
// their files are put right.
func WithHeldForPage(set projection.Settings, setup reporting.Setup) (out reporting.Setup, stopped []string, err error) {
	out, err = withHeld(set, setup, &stopped)
	return out, stopped, err
}

func withHeld(set projection.Settings, setup reporting.Setup, stopped *[]string) (reporting.Setup, error) {
	if setup.Basis() == "" {
		return setup, nil
	}
	setup.HeldElsewhere, setup.Others = nil, nil
	for _, other := range set.Reporting {
		if other.Name == setup.Name {
			break
		}
		o, repairs, err := reporting.ReadSetup(other.File, other.Name)
		if err == nil && len(repairs) > 0 && o.Basis() == setup.Basis() {
			if stopped != nil {
				*stopped = append(*stopped, other.Name)
			} else {
				_, err = reporting.LoadSetup(other.File, other.Name)
			}
		}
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
// check): the held-elsewhere scope (WithHeldForPage) and the per-close settings of
// date (ForClose), the path a close's run takes. date "" is the
// valuation's own first date (OwnDate): never the model's.
func PreviewSetup(set projection.Settings, setup reporting.Setup, plans []*plan.Plan, date string) (reporting.Setup, error) {
	if date == "" {
		date = OwnDate(setup)
	}
	setup, _, err := WithHeldForPage(set, setup)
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

// OwnDate is a valuation's own date before its closes are read: its first
// valuation date (first_valuation_date), else the zero date. A valuation's
// dates are its own: no model's or projection's date is read (PJ1a).
func OwnDate(setup reporting.Setup) string {
	if setup.FirstDate != "" {
		return setup.FirstDate
	}
	return time.Time{}.Format(time.DateOnly)
}
