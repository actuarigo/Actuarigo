//go:build audit

package gui

import (
	"strings"
	"testing"
)

func TestAuditIULAllocationHelp(t *testing.T) {
	f, ok := fieldByKey(optionalIULAlloc)
	if !ok || f.Help == "" {
		t.Fatal("missing IUL allocation help")
	}
	if strings.Contains(strings.ToLower(f.Help), "equal shares") {
		t.Errorf("IUL schema still promises equal shares when a record holds no strategies: %q", f.Help)
	}
	for _, section := range iulLayout.Sections {
		for _, block := range section.Blocks {
			for _, item := range block.Items {
				if item.Key == optionalIULAlloc && strings.Contains(strings.ToLower(item.Help), "equal shares") {
					t.Errorf("IUL page overrides the help with stale copy: %q", item.Help)
				}
			}
		}
	}
}
