// Package session supplies the shared CLI and GUI period options.
package session

import (
	"io"

	"github.com/actuarigo/actuarigo/reporting/aoc"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// Options enables the same analysis of change and retention for both front ends.
func Options(version string, log io.Writer, projections []string) period.Options {
	return period.Options{Version: version, Log: log, Ladder: aoc.Runner{}, Projections: projections}
}
