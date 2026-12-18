//go:build e2e

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppFixB06(t *testing.T) {
	e := appFixStarter(t)
	e.open("/product/us_preneed/modeling")
	const field = "#field-basis_name"
	const input = field + " input[type=text]"
	e.wait(`document.querySelector(` + jsString(input) + `)?.value === "preneed_base"`)
	name := strings.TrimSpace("Preneed walk " + strings.Repeat("long name ", 24))
	e.typeIn(input, name)
	e.appFixSave()
	e.reload()
	e.wait(`document.querySelector(` + jsString(input) + `)?.value === ` + jsString(name))
	e.click(field, "Revert to base")
	if got := e.appFixValue(input); got != "preneed_base" {
		t.Fatalf("draft reverts to %q", got)
	}
	e.appFixSave()
	e.reload()
	e.wait(`!!document.querySelector(` + jsString(input) + `) && ` + quiet)
	var base bool
	e.js(`document.querySelector("`+field+`")?.textContent.includes("from Base")`, &base)
	if got := e.appFixValue(input); got != "preneed_base" || !base {
		e.screenshot("b06_before")
		t.Fatalf("basis reopens as %q, from Base=%t", got, base)
	}
	raw, err := os.ReadFile(filepath.Join(e.td, "config", "assumptions", "preneed.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\nbasis_name:") {
		t.Fatal("the child file still sets its own Basis name")
	}
	e.screenshot("b06_after")
}
