package runner

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/store"
)

// A run_manifest.yaml written before CL2a (program naming the version
// alone, no started or finished) still loads, and Invalidated reads it.
func TestManifestBeforeStampLoads(t *testing.T) {
	const old = "# What each result of this run read, by input hash (run_inputs.csv lists the files).\n" +
		"format_version: 1\nprogram: actuarigo 0.1.0\ninputs:\n  - hash: " + hashA + "\n    file: /m/a.yaml\n    role: assumptions\n" +
		"results:\n  - id: line/a/scenario/1\n    kind: lcf\n    reads: [" + hashA + "]\n    reused: false\n"
	m, err := ParseManifest([]byte(old), ManifestFile)
	if err != nil {
		t.Fatal(err)
	}
	if m.Program != "actuarigo 0.1.0" || m.Started != "" || m.Finished != "" || len(m.Inputs) != 1 {
		t.Errorf("old manifest read as %+v", m)
	}
	if ids := m.Invalidated(map[store.Hash]bool{hashA: true}); len(ids) != 1 {
		t.Errorf("Invalidated on an old manifest: %v", ids)
	}
}

const hashA = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"

// The record's words: the log's first line and the times as written.
func TestRunRecordWords(t *testing.T) {
	r := runRecord{program: "actuarigo 0.2.0 (rev 0123456789ab)", started: testRunClock, finished: testRunClock.Add(90e9)}
	if got := r.logLine(); got != "actuarigo 0.2.0 (rev 0123456789ab), started 2026-11-26T09:30:00Z" {
		t.Errorf("logLine %q", got)
	}
	if r.finishedText() != "2026-11-26T09:31:30Z" || (runRecord{}).startedText() != "" {
		t.Errorf("times %q %q", r.finishedText(), (runRecord{}).startedText())
	}
}
