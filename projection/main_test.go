package projection

import (
	"os"
	"testing"
)

// TestMain turns on the written-set check for every projection the
// package's tests run: every column of a group a projection did not mark
// written is exactly +0 (checkWritten).
func TestMain(m *testing.M) {
	SetVerifyWrittenSets(true)
	os.Exit(m.Run())
}
