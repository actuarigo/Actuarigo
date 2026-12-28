//go:build starter

package compile

import "testing"

// TestStarterSolvesOpenOnlyKeyedFiles is TestSolveOpensOnlyKeyedFiles on the
// shipped starter model.
func TestStarterSolvesOpenOnlyKeyedFiles(t *testing.T) {
	solveOpensOnlyKeyed(t, []string{"../../examples/starter/model/config"})
}
