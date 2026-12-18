package compile

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/reporting"
)

// TestVM20SeedYearMissingNamesTheField: a seed year the Moody's averages
// do not have is reported as the valuation's seed year, not through the
// net premium reserve basis the compile writes in its work folder
// (LIM-VMS-008).
func TestVM20SeedYearMissingNamesTheField(t *testing.T) {
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		rates := *c.NPRRates
		rates.SeedYear = 2099
		c.NPRRates = &rates
	})
	_, _, rep := vm20Run(t, setup, vm20Model(t))
	r := vm20Out(t, rep, "us_stat/vm20.npr/unit=tb/term")
	why := r.NotComputed
	if why == "" {
		t.Fatal("the net premium reserve was computed with a seed year the averages do not have")
	}
	if r.CloseInput != (CloseInput{Reason: ReserveNoMoodysSeries, Ref: "seed"}) {
		t.Errorf("typed close input %+v, want the seed", r.CloseInput)
	}
	for _, internal := range []string{vm20Sets, "basis.yaml", "reserves.yaml"} {
		if strings.Contains(why, internal) {
			t.Errorf("the reason names the generated basis (%s): %s", internal, why)
		}
	}
	for _, want := range []string{"2099", "seed year", nprBasisWords} {
		if !strings.Contains(why, want) {
			t.Errorf("the reason does not name %q: %s", want, why)
		}
	}
}
