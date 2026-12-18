package gui

import (
	"path/filepath"
	"time"

	"github.com/actuarigo/actuarigo/internal/buildstamp"
)

// The run line (CL2a, P15): which build made the run whose results a page
// shows, and when. The server says it; the pages show it.

// ranWith is the Outputs page's and the run panel's sentence for a run
// made by the build of the stamp program at the time at: "Run with
// Actuarigo 0.2.0 (abc123def456) on 2026-11-26 10:31."; the version alone
// for a run with no commit recorded (one made before CL2a, or by a build
// that records none). "" when program is not a stamp.
func ranWith(program string, at time.Time) string {
	words := buildstamp.Words(program)
	if words == "" {
		return ""
	}
	if at.IsZero() {
		return "Run with " + words + "."
	}
	return "Run with " + words + " on " + ranAt(at) + "."
}

// ranWithBuild is the words a valuation's Results subtitle adds after
// "ran <date time>": "with Actuarigo 0.2.0 (abc123def456)", from the
// engine its close recorded (period.yaml); "" when it is not a stamp.
func ranWithBuild(engine string) string {
	if words := buildstamp.Words(engine); words != "" {
		return "with " + words
	}
	return ""
}

// runFolderRanWith is the run line of the run that wrote the folder dir:
// its run_inputs.csv's program at the time it finished, else (a run made
// before CL2a) at the time the folder was written. "" when the folder
// records no program.
func runFolderRanWith(files Files, dir string, written time.Time) string {
	head, _, err := readRunInputs(files, filepath.Join(dir, runInputsFile))
	if err != nil {
		return ""
	}
	at := written
	if t, err := time.Parse(time.RFC3339, head.finished); err == nil {
		at = t
	}
	return ranWith(head.program, at)
}
