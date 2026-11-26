package yamlx

import (
	"fmt"
	"strings"
	"testing"
)

func TestParseYesNo(t *testing.T) {
	for text, want := range map[string]bool{"Y": true, "YES": true, "TRUE": true, "1": true, "N": false, "NO": false, "FALSE": false, "0": false} {
		for _, spelling := range []string{text, strings.ToLower(text), strings.ToUpper(text[:1]) + strings.ToLower(text[1:])} {
			got, err := ParseYesNo(spelling)
			if err != nil || got != want {
				t.Errorf("%q: %v, %v", spelling, got, err)
			}
		}
	}
	for _, text := range []string{"", "yes please", "2", " Y ", "unknown"} {
		if _, err := ParseYesNo(text); err == nil || err.Error() != fmt.Sprintf("%q must be Y or N", text) {
			t.Errorf("%q: %v", text, err)
		}
	}
}
