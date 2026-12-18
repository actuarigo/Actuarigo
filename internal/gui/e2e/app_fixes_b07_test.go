//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

func TestWalkB07NewSBA(t *testing.T) {
	e := newPageWalkStarter(t)
	e.createWalkGenerator("bma_sba", "audit_sba")
	e.js(generateClick, nil)
	e.wait(`/Generated 9 scenarios/.test(document.getElementById("generate-status").textContent) || /Not generated/.test(document.getElementById("banners").textContent)`)
	var status string
	e.js(`document.getElementById("generate-status").textContent || document.getElementById("banners").textContent`, &status)
	ok := strings.Contains(status, "Generated 9 scenarios")
	e.walkScreenshot("b07", ok, "#generate-panel")
	if !ok {
		t.Fatalf("new BMA SBA generator: %s", status)
	}
}
