package period

import (
	"strings"
	"testing"
	"time"

	"github.com/actuarigo/actuarigo/projection"
)

// No line on a model's own valuation date, never the zero date, whether or
// not the model's file sets one that differs from the close's (PJ1a: a
// model has no date).
func TestInformationNoModelDate(t *testing.T) {
	c := &closeInputs{date: "2026-01-31"}
	for _, l := range c.information(nil, nil, nil) {
		if strings.Contains(l, "own valuation date") || strings.Contains(l, "0001") {
			t.Errorf("a model with no date of its own: %q", l)
		}
	}
	c.own = projection.Settings{ValuationDate: time.Date(2025, 12, 31, 0, 0, 0, 0, time.UTC)}
	if got := strings.Join(c.information(nil, nil, nil), "\n"); strings.Contains(got, "own valuation date") {
		t.Errorf("a model file with a date: %q", got)
	}
}
