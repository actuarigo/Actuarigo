package assets

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/scenarios"
)

// tradingCopy writes assets_trading.yaml to a temporary folder, its paths
// absolute, with its scenario keys left in or taken out.
func tradingCopy(t *testing.T, keepKeys bool) string {
	t.Helper()
	td, _ := filepath.Abs("../testdata/assets")
	raw, err := os.ReadFile(filepath.Join(td, "assets_trading.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var lines []string
	for _, l := range strings.Split(string(raw), "\n") {
		if !keepKeys && (strings.HasPrefix(l, "interest_scenarios:") || strings.HasPrefix(l, "scenario:")) {
			continue
		}
		for _, f := range []string{"asset_inforce_rated.csv", "spreads_by_rating_term.csv", "interest_scenarios_trading.yaml"} {
			l = strings.Replace(l, " "+f, " "+filepath.ToSlash(filepath.Join(td, f)), 1)
		}
		lines = append(lines, l)
	}
	p := filepath.Join(t.TempDir(), "assets.yaml")
	if err := os.WriteFile(p, []byte(strings.Join(lines, "\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func interestFile(t *testing.T, name string) *scenarios.InterestRates {
	t.Helper()
	r, err := scenarios.LoadInterestRates(name)
	if err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestAssetsFromProjection(t *testing.T) {
	trading := interestFile(t, "../testdata/assets/interest_scenarios_trading.yaml")
	other := interestFile(t, "../testdata/interest_scenarios_3.yaml")

	legacy, err := LoadConfig(tradingCopy(t, true))
	if err != nil {
		t.Fatal(err)
	}
	if len(legacy.Warnings) != 2 || !strings.Contains(legacy.Warnings[0], "interest_scenarios is deprecated: name the interest rate scenario file once, as projection.scenarios.interest") ||
		!strings.Contains(legacy.Warnings[1], "scenario is deprecated: give the scenarios to run as projection.scenarios.run") {
		t.Errorf("legacy warnings %q", legacy.Warnings)
	}

	proj := LoadOptions{InterestRates: trading, ScenarioFromProjection: true}
	moved, err := LoadConfigWith(tradingCopy(t, false), proj)
	if err != nil {
		t.Fatal(err)
	}
	if moved.InterestRates != trading || moved.Scenario != 1 || len(moved.Warnings) != 0 {
		t.Errorf("moved: rates %p (want %p), scenario %d, warnings %q", moved.InterestRates, trading, moved.Scenario, moved.Warnings)
	}
	// The same calibration as on its own key.
	for i := range legacy.Bonds {
		if !reflect.DeepEqual(legacy.Bonds[i], moved.Bonds[i]) {
			t.Fatalf("bond %d calibrates differently: %+v vs %+v", i, legacy.Bonds[i], moved.Bonds[i])
		}
	}

	same, err := LoadConfigWith(tradingCopy(t, true), proj)
	if err != nil {
		t.Fatal(err)
	}
	if same.InterestRates != trading || len(same.Warnings) != 2 || !strings.Contains(same.Warnings[0], "interest_scenarios is deprecated and ignored") ||
		!strings.Contains(same.Warnings[1], "scenario is deprecated and ignored") {
		t.Errorf("matching key: rates %p, warnings %q", same.InterestRates, same.Warnings)
	}

	_, err = LoadConfigWith(tradingCopy(t, true), LoadOptions{InterestRates: other, ScenarioFromProjection: true})
	if err == nil || !strings.Contains(err.Error(), "but the projection reads "+other.LayoutFile+" (projection.scenarios.interest); remove the key") {
		t.Errorf("different file: %v", err)
	}
	_, err = LoadConfigWith(tradingCopy(t, true), LoadOptions{ScenarioFromProjection: true})
	if err == nil || !strings.Contains(err.Error(), "but the projection names no interest rate scenario file") {
		t.Errorf("no projection file: %v", err)
	}
	// A floater with no file anywhere names the projection's key first.
	_, err = LoadConfigWith(tradingCopy(t, false), LoadOptions{ScenarioFromProjection: true})
	if err == nil || !strings.Contains(err.Error(), "a floater needs the interest rate scenarios: give projection.scenarios.interest (or the deprecated interest_scenarios)") {
		t.Errorf("floater, no file: %v", err)
	}
}
