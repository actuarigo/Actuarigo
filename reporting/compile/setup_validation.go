package compile

import (
	"os"
	"path/filepath"
	"time"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// ValidateSetupContent loads a candidate beside its intended path so relative
// paths and extends retain their meaning. It never replaces the user's file.
// The candidate, the valuation named valuation, compiles as the close of date
// reads it (PreviewSetup, PreviewModel: its per-close settings, its scope,
// its horizon; date "" the model's own date).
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
	setup, err := reporting.LoadSetup(name, valuation)
	if err != nil {
		return Requirements{}, err
	}
	plans, err := LoadPlans(setup, StoreBuiltins(setup.StoreFolder(projectionPath)))
	if err != nil {
		return Requirements{}, err
	}
	set, parseErr := projection.LoadSettings(projectionPath)
	if parseErr == nil {
		if date == "" {
			date = set.ValuationDate.Format(time.DateOnly)
		}
		if setup, err = PreviewSetup(set, setup, plans, date); err != nil {
			return Requirements{}, err
		}
	} else {
		date = ""
	}
	model, err := PreviewModel(runner.Options{Projection: projectionPath, Reserves: setup.Reserves, Nonforfeiture: setup.Nonforfeiture, Financials: setup.Financials}, date, setup.HorizonYears)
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
