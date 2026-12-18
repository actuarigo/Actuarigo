package buildstamp

import "testing"

const commit = "0123456789abcdef0123456789abcdef01234567"

// The stamp of a release build, a build with local changes and a build
// that records nothing, from build information passed in.
func TestOf(t *testing.T) {
	for _, c := range []struct {
		version string
		in      Info
		want    string
	}{
		{"0.2.0", Info{Module: "(devel)", Revision: commit}, "actuarigo 0.2.0 (rev 0123456789ab)"},
		{"0.2.0", Info{Module: "(devel)", Revision: commit, Modified: true}, "actuarigo 0.2.0 (rev 0123456789ab+modified)"},
		{"", Info{}, "actuarigo dev (rev unknown)"},
		{"dev", Info{Modified: true}, "actuarigo dev (rev unknown)"}, // nothing recorded: no +modified on unknown
		{"1.0.0", Info{Revision: "abc"}, "actuarigo 1.0.0 (rev abc)"},
	} {
		if got := Of(c.version, c.in); got != c.want {
			t.Errorf("Of(%q, %+v) = %q, want %q", c.version, c.in, got, c.want)
		}
	}
}

// The engine a close records keeps the whole commit, as period.Engine
// always wrote it.
func TestEngine(t *testing.T) {
	for _, c := range []struct {
		version string
		in      Info
		want    string
	}{
		{"0.2.0", Info{Revision: commit}, "actuarigo 0.2.0 (rev " + commit + ")"},
		{"0.2.0", Info{Revision: commit, Modified: true}, "actuarigo 0.2.0 (rev " + commit + "+modified)"},
		{"", Info{Modified: true}, "actuarigo dev (rev unknown)"},
	} {
		if got := Engine(c.version, c.in); got != c.want {
			t.Errorf("Engine(%q, %+v) = %q, want %q", c.version, c.in, got, c.want)
		}
	}
}

// Under go test there is no commit to read: the stamp is stable.
func TestStampUnderTest(t *testing.T) {
	if got := Stamp(""); got != "actuarigo dev (rev unknown)" {
		t.Errorf("Stamp under go test = %q", got)
	}
}

// A stamp reads back, and so does the version alone of a run made before
// the stamp named the commit.
func TestParseAndWords(t *testing.T) {
	for _, c := range []struct {
		stamp, version, rev, words string
		ok                         bool
	}{
		{"actuarigo 0.2.0 (rev 0123456789ab)", "0.2.0", "0123456789ab", "Actuarigo 0.2.0 (0123456789ab)", true},
		{"actuarigo 0.2.0 (rev 0123456789ab+modified)", "0.2.0", "0123456789ab+modified", "Actuarigo 0.2.0 (0123456789ab+modified)", true},
		{"actuarigo 0.2.0 (rev " + commit + "+modified)", "0.2.0", commit + "+modified", "Actuarigo 0.2.0 (0123456789ab+modified)", true},
		{"actuarigo dev (rev unknown)", "dev", "", "Actuarigo dev", true},
		{"actuarigo 0.1.0", "0.1.0", "", "Actuarigo 0.1.0", true},
		{"something else", "", "", "", false},
		{"actuarigo ", "", "", "", false},
		{"actuarigo 0.2.0 (rev )", "", "", "", false},
	} {
		v, r, ok := Parse(c.stamp)
		if v != c.version || r != c.rev || ok != c.ok {
			t.Errorf("Parse(%q) = %q, %q, %v", c.stamp, v, r, ok)
		}
		if w := Words(c.stamp); w != c.words {
			t.Errorf("Words(%q) = %q, want %q", c.stamp, w, c.words)
		}
	}
	if s := Of("0.2.0", Info{Revision: commit, Modified: true}); Words(s) != "Actuarigo 0.2.0 (0123456789ab+modified)" {
		t.Errorf("round trip %q", Words(s))
	}
}
