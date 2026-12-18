//go:build audit

package gui

import (
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/assumptions"
)

// The UL page's maturity age help says 0 is "the COI table's last age"; the
// loader matures at the age after it (PolicyUniversalLife.MaturityAge).
func TestR1AULMaturityHelp(t *testing.T) {
	help := ""
	for _, block := range ulFeaturesBlocks(ulPrefix) {
		for _, item := range block.Items {
			if item.Key == ulPrefix+"maturity_age" {
				help = item.Help
			}
		}
	}
	if help == "" {
		t.Fatal("missing maturity help")
	}
	b, err := loadFixture(t, "../../testdata/liability_assumptions_ul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	pb, err := b.For(assumptions.Policy{IssueAge: 35})
	if err != nil {
		t.Fatal(err)
	}
	last, got := pb.UniversalLife.COITable.LastAge(), pb.UniversalLife.MaturityAge()
	t.Logf("help: %q; COI table last age %d; maturity with 0: %d", help, last, got)
	if strings.Contains(help, "COI table's last age") && got != last {
		t.Errorf("help says 0 is the COI table's last age (%d); the engine matures at %d", last, got)
	}
}
