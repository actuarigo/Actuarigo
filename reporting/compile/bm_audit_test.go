//go:build audit

package compile

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

func TestAuditSolveAlreadyComputedIsCacheable(t *testing.T) {
	if !Portable(&Result{Scalars: []runner.Scalar{{Name: "reserve", Value: 100}}}) {
		t.Fatal("control: reserve scalar unexpectedly nonportable")
	}
	if !Portable(&Result{Scalars: []runner.Scalar{{Name: "reserve", Value: 100}}, Solve: &runner.SolveOutcome{}}) {
		t.Fatal("solve results are not eligible for node output cache even with valid scalar values")
	}
}
