package assumptions

import (
	"os"
	"strings"
	"testing"
)

// The settings renamed before 1.0.0 are no longer read under their old
// names (account_value.timing and universal_life.timing, now the
// projection's cash_flow_timing; the one universal_life.secondary_guarantee,
// now the secondary_guarantees list): a product file that gives one is
// refused with the loader's ordinary unknown-key message (an IUL's block
// decodes on its own, so its message names the key without its block).
func TestRemovedSettingNames(t *testing.T) {
	iul, err := os.ReadFile("../testdata/liability_assumptions_iul.yaml")
	if err != nil {
		t.Fatal(err)
	}
	fda := func(add string) string {
		return writeBasis(t, validYAML+strings.Replace(accountValueYAML, "account_value:\n", "account_value:\n"+add, 1))
	}
	ul := func(add string) string {
		return writeULBasis(t, strings.Replace(universalLifeYAML, "universal_life:\n", "universal_life:\n"+add, 1))
	}
	indexed := func(add string) string {
		return writeIULBasis(t, strings.Replace(string(iul), "indexed_universal_life:\n", "indexed_universal_life:\n"+add, 1))
	}
	sg := "  secondary_guarantee:\n    name: one\n    kind: specified_premium\n    lifetime: true\n"
	for name, c := range map[string]struct {
		basis func(string) string
		add   string
		key   string // the dotted key, for the message
	}{
		"fda timing":   {fda, "  timing: 0.5\n", "account_value.timing"},
		"ul timing":    {ul, "  timing: 0.5\n", "universal_life.timing"},
		"ul singular":  {ul, sg, "universal_life.secondary_guarantee"},
		"iul timing":   {indexed, "  timing: 0.5\n", "indexed_universal_life.timing"},
		"iul singular": {indexed, sg, "indexed_universal_life.secondary_guarantee"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadFixture(t, c.basis(c.add))
			leaf := c.key[strings.LastIndex(c.key, ".")+1:]
			if err == nil || !strings.Contains(err.Error(), `unknown field "`+leaf+`"`) || strings.Contains(err.Error(), "deprecated") {
				t.Fatalf("err = %v, want the unknown-key message for %s", err, c.key)
			}
			if !strings.HasPrefix(c.key, iulKey) && !strings.Contains(err.Error(), c.key+`: unknown field "`+leaf+`"`) {
				t.Errorf("err = %v, want it to name %s", err, c.key)
			}
		})
	}
	// The same files without the old name load.
	for name, path := range map[string]string{"fda": fda(""), "ul": ul(""), "iul": indexed("")} {
		if _, err := loadFixture(t, path); err != nil {
			t.Errorf("%s without the old name: %v", name, err)
		}
	}
}
