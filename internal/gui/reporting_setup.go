// Unreachable since VP3c: the setup read-back GET /api/reporting/setup decorates, read only by the period page (pages/period.js, #/period/ redirected to Home); kept with it for the series that rebuilds sign-off on a valuation's page (P1). The setup page and its save went with the Reporting menu.

package gui

// Standing reporting configuration and the bases on offer: the built-in
// bases and the setup's own plan folders. Nothing is copied into a model.
import (
	"fmt"
	"log"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/regimes"
	"github.com/actuarigo/actuarigo/reporting"
	"github.com/actuarigo/actuarigo/reporting/compile"
	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/reporting/plan"
)

// reportingCatalog is every basis the setup page offers: the built-in bases
// (regimes, EB1a) and the setup's own plan folders. Nothing is discovered
// in the model's folder or beside the executable: a model holds no copy of
// a basis. A basis whose plan does not load is skipped, logged, and named
// in unreadable, so one bad plan never breaks the page.
func (s *Server) reportingCatalog(setup reporting.Setup) (ps []*plan.Plan, unreadable []string, err error) {
	entries := slices.Clone(regimes.Names())
	for _, b := range setup.Bases {
		if !slices.Contains(entries, b) {
			entries = append(entries, b)
		}
	}
	ps = []*plan.Plan{}
	for _, entry := range entries {
		loaded, err := s.reportingPlans(reporting.Setup{Bases: []string{entry}})
		if err != nil {
			log.Printf("reporting: basis %s skipped: %v", entry, err)
			unreadable = append(unreadable, entry)
			continue
		}
		ps = append(ps, loaded[0])
	}
	sort.Slice(ps, func(i, j int) bool {
		if ps[i].Regime == ps[j].Regime {
			return compile.Basis(ps[i]) < compile.Basis(ps[j])
		}
		return ps[i].Regime < ps[j].Regime
	})
	return ps, unreadable, nil
}

// reportingBoundPeriod selects the requested period, or the latest existing
// period for standing setup. It never discovers source files by directory.
func (s *Server) reportingBoundPeriod(setup reporting.Setup, date string) (*period.Period, error) {
	f, _, err := s.reportingFolder(setup.Name, nil)
	if err != nil {
		return nil, err
	}
	if date != "" {
		return f.Get(date)
	}
	idx, err := period.Scan(setup.Periods)
	if err != nil {
		return nil, err
	}
	if len(idx.Periods) == 0 {
		return nil, nil
	}
	return f.Get(idx.Periods[len(idx.Periods)-1].Date)
}
func (s *Server) decorateReportingSetup(setup reporting.Setup, active []*plan.Plan, out *period.SetupReadback, periodDate string) (any, error) {
	catalog, unreadable, err := s.reportingCatalog(setup)
	if err != nil {
		return nil, err
	}
	bound, err := s.reportingBoundPeriod(setup, periodDate)
	if err != nil {
		return nil, err
	}
	decorated, err := (period.SetupReadbackReader{ModelPath: s.modelPath()}).Decorate(setup, active, catalog, bound, out, periodDate)
	if err != nil {
		return nil, err
	}
	// One quiet line names the bases whose plans could not be read.
	if len(unreadable) > 0 {
		dir := filepath.Dir(setup.File)
		names := []string{}
		for _, u := range unreadable {
			if regimes.Bare(u) {
				names = append(names, u)
				continue
			}
			names = append(names, relTo(dir, u))
		}
		word := "1 basis could not be read: "
		if len(names) > 1 {
			word = fmt.Sprintf("%d bases could not be read: ", len(names))
		}
		decorated.Unreadable = word + strings.Join(names, ", ")
	}
	return decorated, nil
}

func reportingSettingsChecks(req compile.Requirements) []string { return period.SetupChecks(req) }
