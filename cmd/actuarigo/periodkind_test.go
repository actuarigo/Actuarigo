package main

import (
	"testing"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/reporting/period"
)

// The upgrade's period kind (internal/upgrade, which may not import the
// reporting tree) agrees with reporting/period: the signed file it leaves
// alone and the version it upgrades to (OT2d).
func TestUpgradePeriodKindAgrees(t *testing.T) {
	if upgrade.PeriodSignedFile != period.SignedFile {
		t.Errorf("upgrade's signed file %q, the period's %q", upgrade.PeriodSignedFile, period.SignedFile)
	}
	if upgrade.Current(upgrade.KindPeriod) != period.PeriodFormatVersion {
		t.Errorf("upgrade's period version %d, the period's %d", upgrade.Current(upgrade.KindPeriod), period.PeriodFormatVersion)
	}
}
