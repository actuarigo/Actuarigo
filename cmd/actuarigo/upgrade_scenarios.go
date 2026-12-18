package main

// actuarigo upgrade-scenarios: moves the scenario keys of a projection's
// liability assumption files (and its asset portfolio's) into a scenarios:
// block on the projection (scenarios.UpgradeProjectionTree).

import (
	"flag"
	"fmt"
	"strings"

	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
)

// upgradeScenarios runs the upgrade-scenarios subcommand on its arguments.
func upgradeScenarios(args []string) error {
	fs := flag.NewFlagSet("upgrade-scenarios", flag.ContinueOnError)
	fin := fs.String("financials", "", "financial statement assumptions YAML whose asset portfolio's scenario keys move too")
	also := fs.String("also", "", "further liability assumption files to upgrade, comma-separated (sensitivity overrides, say)")
	dry := fs.Bool("n", false, "print the files that would change, and write nothing")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: actuarigo upgrade-scenarios [-financials F] [-also A,B] [-n] PROJECTION.yaml\n\n"+
			"Moves interest_scenarios, index_scenarios and scenario out of the projection's liability assumption files\n"+
			"(and the bases they extend) and its asset portfolio into a scenarios: block on the projection, and\n"+
			"rewrites index: {scenario: NAME} to index: NAME. The files must name one world.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return fmt.Errorf("give one projection YAML")
	}
	proj := fs.Arg(0)
	s, err := projection.LoadSettings(proj)
	if err != nil {
		return err
	}
	if s.HasScenarios() {
		return fmt.Errorf("%s already has a scenarios block", proj)
	}
	var products, assets []string
	for _, l := range s.Lines {
		products = append(products, l.Assumptions)
	}
	for _, a := range strings.Split(*also, ",") {
		if a = strings.TrimSpace(a); a != "" {
			products = append(products, a)
		}
	}
	if *fin != "" && *fin != "none" {
		// The asset file the financials names or inherits (assets:), as
		// upgrade finds it (addFinancials).
		a, err := legacyAssets(*fin)
		if err != nil {
			return err
		}
		if a != "" {
			assets = append(assets, a)
		}
	}
	changed, err := scenarios.UpgradeProjectionTree(proj, products, assets)
	if err != nil {
		return err
	}
	if len(changed) == 0 {
		fmt.Println("nothing to upgrade: no file names a scenario key")
		return nil
	}
	return writeScenarioMove(changed, *dry, "")
}
