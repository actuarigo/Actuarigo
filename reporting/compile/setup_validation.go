package compile

import (
	"errors"
	"os"
	"path/filepath"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

// ValidateSetupContent loads a candidate beside its intended path so relative
// paths and extends retain their meaning. It never replaces the user's file.
// The candidate, the valuation named valuation, compiles as the close of date
// reads it (PreviewSetup, PreviewModel: its per-close settings, its scope,
// its horizon; date "" the model's own date). What the file at path already
// holds for its page to put right (reporting.Repair) refuses no save of
// something else; what the candidate adds is refused.
func ValidateSetupContent(path, valuation, projectionPath, date string, body []byte, files map[string][]string) (Requirements, error) {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".reporting-*.yaml")
	if err != nil {
		return Requirements{}, err
	}
	name := tmp.Name()
	defer os.Remove(name)
	if _, err = tmp.Write(body); err != nil {
		tmp.Close()
		return Requirements{}, err
	}
	if err = tmp.Close(); err != nil {
		return Requirements{}, err
	}
	setup, repairs, err := reporting.ReadSetup(name, valuation)
	if err != nil {
		return Requirements{}, err
	}
	if len(repairs) > 0 {
		// Counted: a third group of a name used twice is the candidate's.
		_, had, _ := reporting.ReadSetup(path, valuation)
		left := map[string]int{}
		for _, h := range had {
			left[h.Said]++
		}
		for _, x := range repairs {
			if left[x.Said]--; left[x.Said] < 0 {
				return Requirements{}, errors.New(x.Said)
			}
		}
	}
	plans, err := LoadPlans(setup, StoreBuiltins(setup.StoreFolder(projectionPath)))
	if err != nil {
		return Requirements{}, err
	}
	set, parseErr := ModelSettings(projectionPath)
	if parseErr == nil {
		if date == "" {
			date = OwnDate(setup)
		}
		if setup, err = PreviewSetup(set, setup, plans, date); err != nil {
			return Requirements{}, err
		}
	} else {
		date = ""
	}
	model, err := PreviewModel(runner.Options{Valuation: true, StatutoryValuation: setup.Regime == "us_stat", Projection: projectionPath, Nonforfeiture: setup.Nonforfeiture, Financials: setup.Financials, ValuationIndex: ValuationIndex(setup, date)}, date, setup.HorizonYears)
	if err != nil {
		if parseErr != nil {
			return Requirements{}, parseErr
		}
		for _, p := range plans {
			if _, checkErr := EffectiveStructureSettings(setup, p, set.Structure); checkErr != nil {
				return Requirements{}, checkErr
			}
		}
		c := &compiler{setup: setup}
		if checkErr := c.checkSettingsRegimes(plans); checkErr != nil {
			return Requirements{}, checkErr
		}
		if checkErr := c.checkScopeRegimes(plans); checkErr != nil {
			return Requirements{}, checkErr
		}
		return Requirements{Inputs: []MissingInput{{Kind: "input", What: err.Error()}}}, nil
	}
	_, req, err := Compile(setup, plans, model, Inputs{Files: files})
	return req, err
}
