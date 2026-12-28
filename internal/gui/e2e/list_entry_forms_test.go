//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

// The forms a list typed as one value is taken in, and the ones refused
// with their reason (inforcemap.js listEntries): a comma or space that may
// be inside one number never splits it.
func TestListEntryForms(t *testing.T) {
	const (
		thousands = "Type numbers without thousands commas"
		decimals  = "Type decimals with a point"
		spaces    = "Separate numbers with |, not spaces"
		numbers   = "Must be numbers separated by |"
		names     = "Must be names separated by |"
		comma     = "Separate entries with |, not a comma alone"
	)
	e := newEnv(t)
	e.open("/home")
	for _, c := range []struct{ entries, typed, takes, refused string }{
		{"numbers", "60000", "60000", ""},
		{"numbers", "60000|45000", "60000|45000", ""},
		{"numbers", "60000 | 45000", "60000|45000", ""},
		{"numbers", "[60000, 45000]", "60000|45000", ""},
		{"numbers", "260, 280, 300", "260|280|300", ""},
		{"numbers", "60000,45000", "60000|45000", ""},
		{"numbers", "0.05,0.06", "0.05|0.06", ""},
		{"numbers", "-0.01|0.02", "-0.01|0.02", ""},
		{"numbers_or_blank", "0.5||0.25", "0.5||0.25", ""},
		{"names", "nlg|cat", "nlg|cat", ""},
		{"names", "nlg, cat", "nlg|cat", ""},
		{"names", "nlg,cat", "nlg|cat", ""},
		{"names", "Plan A|Plan B", "Plan A|Plan B", ""},
		{"names", "a b", "a b", ""}, // one name
		{"names", "60,000|45,000", "60,000|45,000", ""},
		{"numbers", "60,000", "", thousands},
		{"numbers", "60,000.50", "", thousands},
		{"numbers", "1,234,567", "", thousands},
		{"numbers", "260,280,300", "", thousands},
		{"numbers", "60,000|45,000", "", thousands},
		{"numbers", "60000|45,000", "", thousands},
		{"numbers", "01,02", "01|02", ""},
		{"numbers", "0,05", "", decimals},
		{"numbers", "1,05", "", decimals},
		{"numbers", "0.05,0,06", "", decimals},
		{"numbers", "60000 45000", "", spaces},
		{"numbers", "60 000", "", spaces},
		{"numbers", "60000|", "", numbers},
		{"numbers", "60000|abc", "", numbers},
		{"numbers_or_blank", "|", "", numbers},
		{"names", "nlg|", "", names},
		{"names", "100,200", "", comma},
		{"names", "10,000", "", comma},
	} {
		var got []string
		e.js(`(async () => { const { listEntries } = await import("./inforcemap.js"); return listEntries(`+jsString(c.typed)+`, `+jsString(c.entries)+`); })()`, &got)
		if len(got) != 2 {
			t.Fatalf("%s %q: %v", c.entries, c.typed, got)
		}
		switch {
		case c.refused == "" && (got[0] != c.takes || got[1] != ""):
			t.Errorf("%s %q: reads %q (%s), want %q", c.entries, c.typed, got[0], got[1], c.takes)
		case c.refused != "" && (!strings.HasPrefix(got[1], c.refused) || !strings.HasSuffix(got[1], "you typed "+c.typed)):
			t.Errorf("%s %q: %q, want it refused: %s", c.entries, c.typed, got[1], c.refused)
		}
	}
	e.noErrors("list entries")
}
