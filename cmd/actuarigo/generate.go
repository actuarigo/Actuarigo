package main

// actuarigo generate: generates a scenario set from a generator config
// (scenarios/generate) and writes it in the engine's scenario formats.

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strconv"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// generateScenarios runs the generate subcommand on its arguments.
func generateScenarios(args []string) error {
	fs := flag.NewFlagSet("generate", flag.ContinueOnError)
	config := fs.String("config", "", "generator config YAML")
	n := fs.Int("scenarios", 0, "generate the first N scenarios only (at most the config's)")
	seed := fs.String("seed", "", "the AIRG's seed, instead of the config's")
	workers := fs.Int("workers", 0, "parallel generators (0 = all CPUs)")
	list := fs.Bool("list", false, "list the generators and exit")
	fs.Usage = func() {
		fmt.Fprintf(fs.Output(), "usage: actuarigo generate -config generator.yaml [-scenarios N] [-seed S] [-workers W]\n"+
			"       actuarigo generate -list\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *list {
		for _, name := range generate.Names() {
			fmt.Printf("%-14s %s\n", name, generate.About(name))
		}
		return nil
	}
	if *config == "" || fs.NArg() != 0 {
		fs.Usage()
		return fmt.Errorf("give -config generator.yaml")
	}
	c, err := generate.ReadSettings(*config)
	if err != nil {
		return err
	}
	opt := generate.Options{Scenarios: *n, Workers: *workers, CreateOnly: true}
	if *seed != "" {
		s, err := strconv.ParseUint(*seed, 10, 64)
		if err != nil {
			return fmt.Errorf("-seed %q must be a whole number", *seed)
		}
		opt.Seed = &s
	}
	g, p, err := generate.Describe(c, opt)
	if err != nil {
		return err
	}
	if g == nil { // nothing to generate: the plan's note says why
		fmt.Println(p.Note)
		return nil
	}
	fmt.Printf("generator %s: %d scenarios × %d months × %d tenors", p.Generator, p.Scenarios, p.Months+1, len(p.Tenors))
	if len(p.Indices) > 0 {
		fmt.Printf(", %d indices", len(p.Indices))
	}
	fmt.Printf(", about %s of CSV\n", size(p.EstimatedBytes()))
	if !p.StartDate.IsZero() { // an imported set starts on its file's date (or the one typed) and own curve
		fmt.Printf("starts on %s, on the file's own curve:", p.StartDate.Format(yamlx.DateLayout))
		for k, t := range p.Tenors {
			fmt.Printf(" %s %s", t.Label, strconv.FormatFloat(p.StartRates[k], 'f', -1, 64))
		}
		fmt.Println()
	}
	if p.Note != "" && p.Generator == "goes_import" {
		fmt.Println(p.Note)
		fmt.Println(p.PublishedLine(c.GOES.Set))
	}
	switch {
	case p.MRPWarn:
		fmt.Fprintln(os.Stderr, p.MRPNote)
	case p.MRPNote != "":
		fmt.Println(p.MRPNote)
	case p.Generator == "airg":
		fmt.Printf("mean reversion point used: %s\n", strconv.FormatFloat(p.MRP, 'f', -1, 64))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	s, err := generate.Run(ctx, c, opt)
	if err != nil {
		return err
	}
	fmt.Printf("done in %s\n", s.Elapsed.Round(1e6))
	fmt.Printf("interest rates: %s\n", s.Interest)
	if s.Index != "" {
		fmt.Printf("index levels:   %s\n", s.Index)
	}
	if s.Stats != "" {
		fmt.Printf("statistics:     %s\n", s.Stats)
	}
	return nil
}

func size(b int64) string {
	switch {
	case b >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(b)/(1<<30))
	case b >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(b)/(1<<20))
	}
	return fmt.Sprintf("%.0f kB", float64(b)/(1<<10))
}
