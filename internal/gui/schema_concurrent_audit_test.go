package gui

import (
	"sync"
	"testing"
)

// Run with -race to check that two requests can build the liability schema
// at once without writing to shared item fields or blank defaults.
func TestAuditLiabilitySchemaConcurrent(t *testing.T) {
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := schemaFor(docLiability); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
}
