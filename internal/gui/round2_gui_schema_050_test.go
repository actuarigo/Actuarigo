//go:build audit

package gui

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
)

// The run file's load_report, left out, is on (runner.RunFile.options); the
// schema gives the page no default, so the page's yes/no (ui.js bool: off
// when the value is blank and the field not required) shows No.
func TestAuditLoadReportDefault(t *testing.T) {
	s, _ := schemaFor(docRun)
	for _, f := range s.Fields {
		if f.Key != "load_report" {
			continue
		}
		t.Logf("load_report: kind=%s default=%v defaulted=%v", f.Kind, f.Default, f.Defaulted)
		var rf runner.RunFile
		on := rf.LoadReport == nil || *rf.LoadReport
		if on && f.Default != true {
			t.Errorf("absent load_report is on in the run, but the schema's default is %v: the page shows No", f.Default)
		}
	}
}
