//go:build race

package gui

import (
	"testing"
	"time"
)

// TestAuditRunSpeedPreferenceSynchronization checks the run completion
// writer and the output view reader on an isolated server (gui-jobs-05).
// Run it with both the audit tag and the race detector.
func TestAuditRunSpeedPreferenceSynchronization(t *testing.T) {
	s := &Server{configDir: t.TempDir()}
	dir := t.TempDir()
	start := make(chan struct{})
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-start
		s.recordSpeed(dir, 1, time.Second, time.Now())
	}()
	close(start)
	s.withSpeed(&runFolder{Dir: dir})
	<-done
	result := runFolder{Dir: dir}
	s.withSpeed(&result)
	if result.PolicyProjections != 1 || result.Seconds != 1 {
		t.Fatalf("completed run speed = %d projections in %v seconds, want one projection in one second", result.PolicyProjections, result.Seconds)
	}
}
