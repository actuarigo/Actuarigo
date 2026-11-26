package gui

import (
	"fmt"
	"strconv"
	"time"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// emptyModelFile is the text of a new model's one file,
// <folder>/config/projection.yaml (MF overview, P2): its format version,
// the version of Actuarigo that created it (created_with, P11; quoted,
// so that a version that reads as a number stays a string) and no
// products, and nothing else. No valuation date, horizon, scenarios or
// tables are written (D2), and no run file goes with it (D6): the model
// opens with no projection. lines_of_business: [] is kept because it is
// what marks the file as a model (launchModel, topFacts.hasLines). MF2a's
// New model writes it; testdata/gui/empty_model is written from it
// (TestEmptyModelFixture).
func emptyModelFile(version string) string {
	return fmt.Sprintf("format_version: %d\ncreated_with: %s\nlines_of_business: []\n",
		upgrade.Current(upgrade.KindProjection), strconv.Quote(version))
}

// modelDate is a model's valuation date as a page shows it: YYYY-MM-DD,
// "" when the model has none (the zero date, MF1a), never 0001-01-01.
func modelDate(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(yamlx.DateLayout)
}
