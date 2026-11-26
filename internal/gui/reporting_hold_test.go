package gui

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// The reporting writes (Refresh, Sign, Re-open, a Structure save) hold the shared job slot: while a run
// holds it each is refused in the run's plain words and writes nothing;
// while a write holds it a run is refused, and the status shows no run.
func TestReportingWritesHoldTheJobSlot(t *testing.T) {
	s, _ := reportingServer(t)
	_, cancel := context.WithCancel(context.Background())
	if !s.run.claim(cancel, func() { s.run.kind, s.run.name = "period", "Period 2026-01-31" }) {
		t.Fatal("could not claim the slot")
	}
	for _, c := range []struct {
		method, path string
		body         any
	}{
		{"POST", "/api/reporting/periods/2026-01-31/refresh", map[string]any{}},
		{"POST", "/api/reporting/periods/2026-01-31/sign", map[string]any{"by": "x"}},
		{"POST", "/api/reporting/periods/2026-01-31/reopen", map[string]any{"reason": "x"}},
		{"POST", "/api/structure", map[string]any{"documents": map[string]any{}}},
	} {
		r := s.call(c.method, c.path, c.body)
		if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "a run is in progress: Period 2026-01-31") {
			t.Errorf("%s %s while a run holds the slot: %d %s", c.method, c.path, r.Code, r.Body)
		}
	}
	s.run.unclaim()

	release, err := s.holdJob("The reporting setup save")
	if err != nil {
		t.Fatal(err)
	}
	status := reportingOK(t, s, "GET", "/api/run/status", nil)
	if status["running"] != false {
		t.Errorf("a held write shows as a run: %v", status)
	}
	r := s.call("POST", "/api/reporting/periods/2026-01-31/run", nil)
	if r.Code != http.StatusConflict || !strings.Contains(r.Body.String(), "The reporting setup save is in progress") {
		t.Errorf("a run while a write holds the slot: %d %s", r.Code, r.Body)
	}
	release()
	if s.run.isRunning() {
		t.Fatal("release left the slot held")
	}
	if _, err := s.holdJob("again"); err != nil {
		t.Fatalf("the slot was not given back: %v", err)
	}
}
