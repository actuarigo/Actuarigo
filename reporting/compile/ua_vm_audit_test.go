//go:build audit

package compile

import (
	"path/filepath"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/reporting"
)

func TestAuditVM05MissingCategoryDR(t *testing.T) {
	scalar := func(v float64) *Result { return &Result{Scalars: []runner.Scalar{{Value: v}}} }
	in := rungraph.Inputs{
		"npr":                 &Result{Records: []RecordValue{{Line: "u", Value: 90, Gross: 90}, {Line: "w", Value: 10, Gross: 10}}},
		"dr":                  scalar(200),
		"dr/unit=g/ulsg":      scalar(100),
		"dr/unit=g/all_other": scalar(900),
	}
	run := func(t *testing.T) (float64, string) {
		p, n, _, why := vm20Group(in, func(s string) string { return s }, func(s string) string { return s }, "g", VM20Post, map[string]string{"u": "ulsg", "w": "all_other"}, []string{"npr"}, []string{"dr"}, nil, []string{"dr/unit=g/ulsg", "dr/unit=g/all_other"}, nil, reporting.GroupAmounts{}, nil)
		var total float64
		for _, x := range p {
			total += x.Reserve
		}
		t.Logf("total=%v reason=%q notes=%q", total, why, n)
		return total, why
	}
	if got, why := run(t); got != 270 || why != "" {
		t.Fatalf("control total=%v reason=%q, want 270 and no restriction", got, why)
	}
	for _, tc := range []struct {
		name        string
		ulsg, other rungraph.Output
	}{
		{"gated", scalar(100), rungraph.NotNeededOutput{}},
		{"no scalar", scalar(100), &Result{}},
		// Two present, explicit zeros are not a missing result: what a
		// zero-sum allocation does is not this finding's (status file,
		// 2026-12-06, group 46), so no case asserts it.
	} {
		t.Run(tc.name, func(t *testing.T) {
			in["dr/unit=g/ulsg"], in["dr/unit=g/all_other"] = tc.ulsg, tc.other
			if got, why := run(t); why == "" {
				t.Errorf("missing required allocation basis returned a reserve of %v, want unavailable", got)
			}
		})
	}

}

func TestAuditVM07QualifiedSRPool(t *testing.T) {
	calls := solveHook(t, func(c solveCall) float64 {
		if vm20CallOf(t, c).set == "sr" {
			return 2_000_000
		}
		return 100
	})
	setup := vm20Setup(t, func(c *reporting.ChapterChoices) {
		c.Tests = map[string]bool{"run_set": false}
		c.AltDemonstrated = true
		c.PrudentEstimate = ""
		c.Subgroups = []reporting.BlockGroup{{Name: "srpool", Blocks: []string{"ub", "wb"}}}
	})
	m, err := runner.LoadModel(runner.Options{Projection: filepath.Join(vm20Dir, "projection.yaml"), Lines: "vm20_wl_u,vm20_wl", Nonforfeiture: "none", Financials: "none", Workers: 1, Store: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	_, req, rep := vm20Run(t, setup, m)
	if !req.Empty() {
		t.Fatalf("valuation not available: %v", req.Sentences())
	}
	var total float64
	for _, u := range []string{"ub/all_other", "wb/all_other"} {
		v, _ := vm20GroupOf(t, rep, "minimum", u)
		total += v
	}
	joint := 0
	for _, c := range *calls {
		if vm20CallOf(t, c).set == "sr" && len(c.blocks) > 1 {
			joint++
		}
	}
	if joint == 0 {
		t.Errorf("accepted elected same-category SR pool produced no joint solves and a reserve of %.2f, want the requested joint solver contract of 2000000.00 or a refusal", total)
	}
}
