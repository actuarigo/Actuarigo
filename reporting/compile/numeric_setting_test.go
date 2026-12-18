package compile

import (
	"reflect"
	"testing"

	"github.com/actuarigo/actuarigo/reporting/plan"
)

// A number setting typed in exponent form with no decimal point (3e+07,
// which the YAML reader leaves as text) passes its check and reaches the
// steps as the number, in a member map too (the EBS modified ECR's
// ecr: {entities: {bermuda: 3e+07}}); other values are left as they are.
func TestNumericSettingReadsExponentText(t *testing.T) {
	number := plan.SettingDecl{Name: "ecr", Kind: "number", Per: "entity"}
	given := map[string]any{"default": "1e3", "entities": map[string]any{"bermuda": "3e+07", "other": uint64(5)}}
	if err := checkSetting(number, given); err != nil {
		t.Fatalf("checkSetting refuses %v: %v", given, err)
	}
	want := map[string]any{"default": 1000.0, "entities": map[string]any{"bermuda": 30_000_000.0, "other": uint64(5)}}
	if got := numericSetting(number, given); !reflect.DeepEqual(got, want) {
		t.Fatalf("numericSetting = %#v, want %#v", got, want)
	}
	if given["default"] != "1e3" {
		t.Fatal("numericSetting changed the given map")
	}
	if got := numericSetting(plan.SettingDecl{Kind: "rate"}, "1e-7"); got != 1e-7 {
		t.Fatalf("a rate 1e-7 = %#v", got)
	}
	// Not a number setting, or not number text: as given.
	if got := numericSetting(plan.SettingDecl{Kind: "choice"}, "3e+07"); got != "3e+07" {
		t.Fatalf("a choice = %#v", got)
	}
	if err := checkSetting(number, "30,000,000"); err == nil {
		t.Fatal("30,000,000 is accepted as a number")
	}
	plain := map[string]any{"entities": map[string]any{"bermuda": 30_000_000.0}}
	if got := numericSetting(number, plain); reflect.ValueOf(got).Pointer() != reflect.ValueOf(plain).Pointer() {
		t.Fatal("a map with no number text is copied")
	}
}
