package main

// actuarigo upgrade: rewrites input files to the current format version
// (internal/upgrade), keeping their comments. Given a projection or a run
// file, it upgrades it and every file it names; it also moves the scenario
// keys into the projection (upgrade-scenarios, which it absorbs).

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/scenarios"
	"github.com/goccy/go-yaml"
)

// upgradeFiles runs the upgrade subcommand on its arguments.
func upgradeFiles(args []string) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	check := fs.Bool("check", false, "report what would change, and write nothing")
	fin := fs.String("financials", "", "with a projection: the financial statement assumptions YAML to upgrade too (its asset portfolio's scenario keys move as well)")
	also := fs.String("also", "", "further files to upgrade, comma-separated")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: actuarigo upgrade [-check] [-financials F] [-also A,B] FILE|PROJECTION.yaml|RUN.yaml ...\n\n"+
			"Rewrites each file to format version %d, in place, keeping the old text as FILE.v1.bak:\n"+
			"moved keys go to their new blocks (with the comments above them) and format_version is written.\n"+
			"Given a projection, also every liability assumption, reinsurance and in-force layout file it names\n"+
			"(and the bases they extend), and the scenario keys move into the projection's scenarios block. In a\n"+
			"layout, payment_timing's old values arrears and advance become immediate and due. Given a run file,\n"+
			"also its projection, financials, asset portfolio, sensitivities file and override files.\n"+
			"A financials file naming a legacy asset file (assets:) moves with its model: the asset file\n"+
			"becomes a portfolio assumptions file (assets/NAME_assumptions.yaml) and a strategy file\n"+
			"(strategies/NAME.yaml) beside the model, listed in its asset_portfolios and asset_strategies,\n"+
			"and each run file over the model using that financials selects them (portfolios:, strategy:).\n\n", yamlx.FormatVersion)
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() == 0 {
		fs.Usage()
		return fmt.Errorf("give at least one file")
	}
	u := &upgrader{kinds: map[string]string{}, hasScenarios: map[string]bool{}}
	for _, a := range strings.Split(*also, ",") {
		if a = strings.TrimSpace(a); a != "" {
			u.add(a, "")
		}
	}
	if *fin != "" && *fin != "none" {
		u.addFinancials(*fin)
	}
	for _, path := range fs.Args() {
		kind, err := upgrade.KindOfFile(path) // a projection that extends a base is one
		if err != nil {
			return err
		}
		switch kind {
		case upgrade.KindProjection:
			if err := u.addProjection(path); err != nil {
				return err
			}
		case upgrade.KindRun:
			if err := u.addRun(path); err != nil {
				return err
			}
		case "":
			return fmt.Errorf("%s: not a file the upgrade knows (liability assumptions, reinsurance, assets, sensitivities, financials, in-force layout, projection or run file)", path)
		default:
			u.add(path, "")
		}
	}
	if u.err != nil {
		return u.err
	}
	// The scenario keys move first: they are deleted from the files the
	// key moves then read. pending is each file's text as the steps so far
	// leave it, which the later steps read: with -check nothing is written,
	// and a preview still sees what the upgrade would.
	pending := map[string][]byte{}
	for _, proj := range u.projections {
		if u.hasScenarios[proj] {
			continue // the projection names its scenarios already
		}
		changed, err := scenarios.UpgradeProjectionTree(proj, u.products, u.assets)
		if err != nil {
			return err
		}
		if err := writeScenarioMove(changed, *check, ": scenario keys into "+proj); err != nil {
			return err
		}
		for p, text := range changed {
			if abs, err := filepath.Abs(p); err == nil {
				pending[abs] = text
			}
		}
	}
	// The asset files' cross-file step (format version 3): each model whose
	// financials name a legacy asset file gets its portfolio and strategy.
	n := 0
	for _, proj := range u.projections {
		fins := u.fins
		if *fin != "" && *fin != "none" {
			fins = append(fins, *fin)
		}
		changes, err := upgrade.SplitAssets(upgrade.ModelAssets{Model: proj, Financials: fins, Runs: u.runs, Pending: pending})
		if err != nil {
			return err
		}
		for _, c := range changes {
			n++
			pending[c.Path] = c.New
			verb, would := "rewrote", "rewrite"
			if c.Old == nil {
				verb, would = "wrote", "write"
			}
			if *check {
				fmt.Printf("would %s %s (%s): %s\n", would, c.Path, c.Kind, strings.Join(c.Made, "; "))
				continue
			}
			if err := c.WriteNew(); err != nil {
				return err
			}
			fmt.Printf("%s %s (%s): %s\n", verb, c.Path, c.Kind, strings.Join(c.Made, "; "))
		}
	}
	for _, p := range u.order {
		raw, ok := pending[p]
		if !ok {
			var err error
			if raw, err = yamlx.ReadFile(p); err != nil {
				return err
			}
		}
		c, err := upgrade.FileText(p, u.kinds[p], raw)
		if err != nil {
			return err
		}
		if c == nil {
			continue
		}
		n++
		if *check {
			fmt.Printf("would rewrite %s (%s): %s\n", p, c.Kind, strings.Join(c.Made, "; "))
			continue
		}
		if err := c.Write(); err != nil {
			return err
		}
		fmt.Printf("rewrote %s (%s): %s\n", p, c.Kind, strings.Join(c.Made, "; "))
	}
	if n == 0 {
		fmt.Printf("every file is at format version %d\n", yamlx.FormatVersion)
	}
	return nil
}

// upgrader collects the files an upgrade rewrites, each once, in order.
type upgrader struct {
	order       []string
	kinds       map[string]string // "" is found from the file
	projections []string
	// hasScenarios: the projection (or a base it extends) names its
	// scenarios already, so they do not move into it.
	hasScenarios map[string]bool
	products     []string // liability files, for the scenario move
	assets       []string // asset portfolio files, for the scenario move
	fins         []string // financials files, for the asset files' move
	runs         []string // run files, for the asset files' move
	err          error
}

func (u *upgrader) add(path, kind string) {
	abs, err := filepath.Abs(path)
	if err != nil {
		u.err = err
		return
	}
	if _, ok := u.kinds[abs]; ok {
		return
	}
	u.kinds[abs] = kind
	u.order = append(u.order, abs)
}

// addChain adds a file and the bases it extends.
func (u *upgrader) addChain(path, kind string) {
	chain, err := upgrade.Chain(path)
	if err != nil {
		u.err = err
		return
	}
	for _, p := range chain {
		u.add(p, kind)
	}
}

// topKeys reads a YAML file's top-level map.
func topKeys(path string) (map[string]any, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var doc map[string]any
	if err := yaml.Unmarshal(raw, &doc); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return doc, nil
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return strings.TrimSpace(s)
	}
	return ""
}

// addProjection adds a projection and the files it names, read as the
// engine reads them (projection.LoadSettings): the projection and the bases
// it extends, each line's liability assumptions and treaty files (with the
// bases they extend) and in-force layout, a line declared only in a base
// and a linked new-sales line's inherited files included.
func (u *upgrader) addProjection(path string) error {
	s, err := projection.LoadSettings(path)
	if err != nil {
		return err
	}
	if !slices.Contains(u.projections, path) {
		u.projections = append(u.projections, path)
	}
	u.hasScenarios[path] = s.HasScenarios()
	for _, p := range s.SourceFiles {
		u.add(p, upgrade.KindProjection)
	}
	for _, l := range s.Lines {
		if l.Assumptions != "" {
			u.products = append(u.products, l.Assumptions)
			u.addChain(l.Assumptions, upgrade.KindLiability)
		}
		for _, r := range l.ReinsurancePaths() {
			u.addChain(r, upgrade.KindReinsurance)
		}
		if l.InforceLayout != "" && !strings.HasPrefix(l.InforceLayout, projection.BuiltinPrefix) {
			u.add(l.InforceLayout, upgrade.KindLayout)
		}
	}
	return u.err
}

// writeScenarioMove writes the files the scenario move changed
// (scenarios.UpgradeProjectionTree), in path order, each with its backup
// (Change.Write), or with dry says only which it would; each line printed
// ends with what.
func writeScenarioMove(changed map[string][]byte, dry bool, what string) error {
	paths := make([]string, 0, len(changed))
	for p := range changed {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, p := range paths {
		if dry {
			fmt.Printf("would rewrite %s%s\n", p, what)
			continue
		}
		// As every step writes: the text before the upgrade kept as the
		// backup, which a later step's write keeps.
		old, err := yamlx.ReadFile(p)
		if err != nil {
			return err
		}
		if err := (&upgrade.Change{Path: p, Old: old, New: changed[p]}).Write(); err != nil {
			return err
		}
		fmt.Printf("rewrote %s%s\n", p, what)
	}
	return nil
}

func (u *upgrader) addFinancials(path string) {
	u.fins = append(u.fins, path)
	u.addChain(path, upgrade.KindFinancials)
	full, err := legacyAssets(path)
	if err != nil {
		u.err = err
		return
	}
	if full != "" {
		u.assets = append(u.assets, full)
		u.add(full, upgrade.KindAssets)
	}
}

// legacyAssets is the legacy asset file a financials file names (assets:),
// read from its text (the loader no longer reads the key): its own, or as
// it inherits it from a base it extends, the child's key winning. "" for
// none.
func legacyAssets(fin string) (string, error) {
	chain, err := upgrade.Chain(fin)
	if err != nil {
		return "", err
	}
	for _, f := range chain {
		doc, err := topKeys(f)
		if err != nil {
			return "", err
		}
		if v, ok := doc["assets"]; ok {
			if a := str(v); a != "" && a != "none" {
				return yamlx.Resolve(filepath.Dir(f), a), nil
			}
			return "", nil
		}
	}
	return "", nil
}

func (u *upgrader) addRun(path string) error {
	rf, err := runner.LoadRunFile(path)
	if err != nil {
		return err
	}
	u.runs = append(u.runs, path)
	if rf.Financials != "" && rf.Financials != "none" {
		u.addFinancials(yamlx.Resolve(filepath.Dir(path), rf.Financials))
	}
	if err := u.addProjection(yamlx.Resolve(filepath.Dir(path), rf.Projection)); err != nil {
		return err
	}
	if rf.Sensitivities != "" {
		sp := yamlx.Resolve(filepath.Dir(path), rf.Sensitivities)
		u.add(sp, upgrade.KindSensitivities)
		list, err := runner.LoadSensitivities(sp)
		if err != nil {
			return err
		}
		for _, s := range list {
			for _, l := range s.LineOrder {
				u.products = append(u.products, s.Lines[l])
				u.addChain(s.Lines[l], upgrade.KindLiability)
			}
			if s.Financials != "" {
				u.addChain(s.Financials, upgrade.KindFinancials)
			}
		}
	}
	return u.err
}
