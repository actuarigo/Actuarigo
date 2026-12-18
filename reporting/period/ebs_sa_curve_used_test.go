package period

import (
	"path/filepath"
	"strings"
	"testing"
)

// The standard approach discount curve is asked for only where a block is
// valued on the standard approach: the market snapshot no longer requires
// it, but the standard BEL that discounts on it still does.
func TestEBSStandardCurveRequiredWhenUsed(t *testing.T) {
	p, run := sbaAuditPeriodAllowFailed(t, func(dir string) {
		sbaAuditReplace(t, filepath.Join(dir, "reporting/setup.yaml"), "  sa_curve: sa\n", "")
	})
	req := readText(t, filepath.Join(p.Dir, RequirementsFile))
	if len(run.Open) == 0 || !strings.Contains(req, "sa_curve") {
		t.Errorf("the standard approach block runs without its discount curve:\n%s", req)
	}
	if !strings.Contains(req, "bel_sa") {
		t.Errorf("the requirement is not the standard BEL's:\n%s", req)
	}
}
