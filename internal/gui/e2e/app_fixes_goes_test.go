//go:build e2e

package e2e

import (
	"os"
	"strings"
	"testing"
)

func TestWalkGOESModeSwitch(t *testing.T) {
	e := newPageWalkStarter(t)
	e.createWalkGenerator("airg", "audit_airg")
	e.typeIn(`[data-key="scenarios"] input`, "2")
	e.typeIn(`[data-key="months"] input`, "24")
	e.save()
	e.js(generateClick, nil)
	e.wait(`/Generated 2 scenarios of 24 months/.test(document.getElementById("generate-status").textContent) && !!document.getElementById("btn-use-set")`)
	var config string
	e.js(`decodeURIComponent(location.hash.split("/").at(-1))`, &config)
	before, err := os.ReadFile(config)
	if err != nil {
		t.Fatal(err)
	}
	e.chooseGenerator("[id=field-generator] select", "goes_import")
	e.wait(`!!document.getElementById("field-file")`)
	e.quietPage()
	var result string
	e.js(`document.getElementById("generate-panel").textContent`, &result)
	var use bool
	e.js(`!!document.getElementById("btn-use-set")`, &use)
	ok := !use && !strings.Contains(result, "Generated") && !strings.Contains(result, "mean reversion") && !strings.Contains(result, "scenarios ×")
	e.walkScreenshot("goes-mode-switch", ok, "#generate-panel")
	if !ok {
		t.Fatalf("previous type is still presented: %s", result)
	}
	after, err := os.ReadFile(config)
	if err != nil || string(after) != string(before) {
		t.Fatalf("the type changed on disk without Save: %v", err)
	}
	e.noErrors("GOES type switch")
}
