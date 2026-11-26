package drift

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/projection"
)

// ---- Default structure == absent (VB01_4e) -------------------------------

// For each golden run whose statements project an asset pool: the
// invisible structure written out as declared files (one entity, one pooled
// block of every line, one segment of every portfolio) projects as the run
// without them, structure_summary.csv aside (written only with structure).
// With structure, the company's asset projection is the sum of its
// segments' (financials/segments.go); one segment of everything is exactly
// the company pool.
//
// A golden run on a legacy asset file (assets:, the alm run) is the company
// pool with no segment, so the relation holds there without the segment
// code running. Each such run is also taken upgraded (actuarigo upgrade's
// cross-file step, upgrade.SplitAssets, on the variant's copy of the
// inputs: its holdings in asset_portfolios), where the one segment does
// run; the run log must say so ("segment     general: pooled"), and the
// test fails when no variant took the segment path.
func TestDefaultStructureEqualsAbsent(t *testing.T) {
	t.Parallel()
	ran, segmented := 0, 0
	type form struct {
		name     string
		upgraded bool
	}
	var subtests []func()
	for _, r := range goldenRuns {
		if r.financials == "none" {
			continue
		}
		probe := newVariant(t)
		fin := probe.read(t, r.financials)
		if !strings.Contains(fin, "asset_portfolio") {
			continue
		}
		ran++
		forms := []form{{r.name, false}}
		if upgrade.HasLegacyAssets([]byte(fin)) {
			forms = append(forms, form{r.name + "_asset_portfolios", true})
			segmented++
		} else if len(probeSettings(t, probe, r).Portfolios) > 0 {
			segmented++
		}
		for _, f := range forms {
			subtests = append(subtests, func() {
				t.Run(f.name, func(t *testing.T) {
					t.Parallel()
					absent, on := newVariant(t), newVariant(t)
					var opts func(*runner.Options)
					if f.upgraded {
						opts = upgradeAssets(t, absent, r)
						upgradeAssets(t, on, r)
					}
					ports := writeDefaultStructure(t, on, r)
					want := absent.run(t, r, opts)
					var log bytes.Buffer
					got := on.run(t, r, func(o *runner.Options) {
						if opts != nil {
							opts(o)
						}
						o.Log = &log
					})
					if took := strings.Contains(log.String(), "segment     "+projection.DefaultSegment+": pooled"); took != (len(ports) > 0) {
						t.Fatalf("segment path taken: %v, with portfolios %v; run log:\n%s", took, ports, log.String())
					}
					diff, err := treeDiff(want, got, comparison{tol: tolerance(), ignore: provenance, paths: true,
						skip: func(f string) bool { return filepath.Base(f) == "structure_summary.csv" }})
					if err != nil {
						t.Fatal(err)
					}
					check(t, "default structure == absent/"+f.name, diff)
				})
			})
		}
	}
	if ran == 0 {
		t.Fatal("no golden run projects an asset pool")
	}
	if segmented == 0 {
		t.Fatal("no variant holds its assets in asset_portfolios: the segment path is never taken")
	}
	for _, s := range subtests {
		s()
	}
}

func probeSettings(t *testing.T, v variant, r goldenRun) projection.Settings {
	t.Helper()
	set, err := projection.LoadSettings(v.path(r.projection))
	if err != nil {
		t.Fatal(err)
	}
	return set
}

// upgradeAssets moves the legacy asset file of r's financials in v into
// the model's asset_portfolios and asset_strategies (upgrade.SplitAssets,
// as actuarigo upgrade does), and returns the options selecting them (what
// the upgrade writes into a run file).
func upgradeAssets(t *testing.T, v variant, r goldenRun) func(*runner.Options) {
	t.Helper()
	changes, err := upgrade.SplitAssets(upgrade.ModelAssets{Model: v.path(r.projection), Financials: []string{v.path(r.financials)}})
	if err != nil {
		t.Fatal(err)
	}
	if len(changes) == 0 {
		t.Fatalf("%s: the upgrade changes nothing", r.financials)
	}
	for _, c := range changes {
		if err := c.WriteNew(); err != nil {
			t.Fatal(err)
		}
	}
	set := probeSettings(t, v, r)
	if len(set.Portfolios) == 0 || len(set.Strategies) != 1 {
		t.Fatalf("upgraded %s: portfolios %v, strategies %v", r.projection, set.Portfolios, set.Strategies)
	}
	var ports []string
	for _, p := range set.Portfolios {
		ports = append(ports, p.Name)
	}
	strategy := set.Strategies[0].Name
	return func(o *runner.Options) {
		o.Portfolios, o.Strategy = strings.Join(ports, ","), strategy
		if o.Log == nil {
			o.Log = io.Discard
		}
	}
}

// writeDefaultStructure writes the invisible structure of r's model in v
// as declared files (one entity, one pooled block of every line, one
// segment of every portfolio, when the model lists any) and names them in
// its projection; it returns the portfolios.
func writeDefaultStructure(t *testing.T, v variant, r goldenRun) []string {
	t.Helper()
	set := probeSettings(t, v, r)
	var ports []string
	for _, p := range set.Portfolios {
		ports = append(ports, p.Name)
	}
	lines := lineNames(set.Lines)
	// A legacy asset file (no asset_portfolios) is the company pool with
	// no segment: the block names none.
	segment, files := "", "entities: structure_entities.yaml, blocks: structure_blocks.yaml"
	if len(ports) > 0 {
		segment = ", segment: " + projection.DefaultSegment
		files += ", segments: structure_segments.yaml"
		v.write(t, "structure_segments.yaml", "format_version: 1\nsegments:\n  - {name: "+projection.DefaultSegment+", entity: "+projection.DefaultEntity+
			", portfolios: ["+strings.Join(ports, ", ")+"]}\n")
	}
	v.write(t, "structure_entities.yaml", "format_version: 1\nentities:\n  - {name: "+projection.DefaultEntity+"}\n")
	v.write(t, "structure_blocks.yaml", "format_version: 1\nblocks:\n  - {name: "+projection.DefaultBlock+", entity: "+projection.DefaultEntity+
		", fungibility: pooled"+segment+", lines: ["+strings.ReplaceAll(lines, ",", ", ")+"]}\n")
	v.write(t, r.projection, v.read(t, r.projection)+"\nstructure: {"+files+"}\n")
	if st, err := projection.LoadSettings(v.path(r.projection)); err != nil || st.Structure == nil || !st.Structure.Declared {
		t.Fatalf("the variant's structure is not read as declared: %v", err)
	}
	return ports
}
