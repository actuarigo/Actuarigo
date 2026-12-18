//go:build audit

package runner

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"
)

// panicLog panics on the first write that contains trigger: a stand-in for
// any panic in the runner outside Engine.Run's recovered batches (statements,
// asset projection, earned-rate solve, output writers, summaries).
type panicLog struct{ trigger []byte }

func (p panicLog) Write(b []byte) (int, error) {
	if bytes.Contains(b, p.trigger) {
		panic("audit: simulated runner panic")
	}
	return len(b), nil
}

// A run that panics after it has started writing its output folder must
// leave RUN_INCOMPLETE.txt (it did not finish). Today the deferred done(err)
// runs with err == nil during the panic and removes the marker.
func TestAuditIncompleteMarkerOnPanic(t *testing.T) {
	out := t.TempDir()
	o := incompleteRun(out, "preneed")
	o.Log = panicLog{trigger: []byte("== company, by line of business")}
	func() {
		defer func() {
			if r := recover(); r == nil {
				t.Fatal("the run did not panic")
			}
		}()
		_ = Run(context.Background(), o)
	}()
	if _, err := os.Stat(filepath.Join(out, "preneed")); err != nil {
		t.Fatalf("the run wrote no line output before the panic: %v", err)
	}
	if _, err := os.Stat(filepath.Join(out, IncompleteFile)); err != nil {
		t.Fatalf("the run panicked after writing %s/preneed, but %s is gone (%v): the folder looks finished", out, IncompleteFile, err)
	}
}
