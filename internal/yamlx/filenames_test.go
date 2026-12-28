package yamlx

import "testing"

func TestFileNames(t *testing.T) {
	n := FileNames{}
	for _, c := range []struct{ name, want string }{
		{"wl", ""}, {"ul", ""}, {"b/1", ""}, {"b=1", ""},
		{"wl", `line name "wl" is used twice`},
		{"WL", `line names "wl" and "WL" differ only in letter case and would share a folder`},
		{"b__1", `line names "b/1" and "b__1" would share a folder`},
		{"B-1", `line names "b=1" and "B-1" would share a folder`},
	} {
		got := ""
		if err := n.TakeAnyCase("line", c.name, "a folder"); err != nil {
			got = err.Error()
		}
		if got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// Names are case sensitive but where a list says otherwise.
func TestFileNamesCaseSensitive(t *testing.T) {
	n := FileNames{}
	for _, name := range []string{"Life", "life", "b/1", "B/1", "B__2"} {
		if err := n.Take("group", name, "result files"); err != nil {
			t.Error(err)
		}
	}
	for _, name := range []string{"life", "b__1", "B__1"} {
		if err := n.Take("group", name, "result files"); err == nil {
			t.Errorf("%s is taken again", name)
		}
	}
}
