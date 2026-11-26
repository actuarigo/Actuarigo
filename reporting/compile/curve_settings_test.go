package compile

import (
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/store"
	"testing"
)

func TestCurveSettingRefs(t *testing.T) {
	for _, ref := range []string{"setting.curve", "market.setting.curve"} {
		want := "sa"
		if ref != "setting.curve" {
			want = "market.sa"
		}
		got, why := resolveCurveSetting(ref, map[string]any{"curve": "sa"})
		if got != want || why != "" {
			t.Fatalf("%s -> %s %s", ref, got, why)
		}
		if _, why := resolveCurveSetting(ref, nil); why == "" {
			t.Fatal("missing curve silently accepted")
		}
	}
	if Portable(&Result{Scalars: []runner.Scalar{{Value: 1}}, Held: map[string]float64{"deal": 1}}) {
		t.Fatal("held metadata cannot be dropped by scalar-only cache")
	}
	if Portable(&Result{Files: []store.Hash{"scenario-layout", "scenario-data"}}) {
		t.Fatal("scenario blob provenance cannot be dropped by scalar-only cache")
	}
}
