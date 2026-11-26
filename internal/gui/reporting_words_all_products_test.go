package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

// allProductsRefused adds to UC3's all-products fixture at dir
// (testdata/reporting/us_stat_all_products) the records of its
// refused/additions.yaml's lines: (one for each refusal the UC series
// leaves, each left out, counted and said once), each line appended to the
// projection's lines and put in its block's lines (a block of its own,
// legacy only, when the fixture has none of that name), for
// TestUSStatTwoEntitiesMessagesHaveNoKeys's UC3 case. It returns the
// fixture's and the additions' line and block names, which are the user's.
func allProductsRefused(t *testing.T, dir string) []string {
	t.Helper()
	read := func(name string) string {
		t.Helper()
		raw, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	put := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var file struct {
		Lines []struct {
			Block string            `yaml:"block"`
			Line  map[string]string `yaml:"line"`
		} `yaml:"lines"`
	}
	if err := yaml.Unmarshal([]byte(read("refused/additions.yaml")), &file); err != nil {
		t.Fatal(err)
	}
	proj, blocks := read("projection.yaml"), read("blocks.yaml")
	var names []string
	for _, ln := range strings.Split(proj+"\n"+blocks, "\n") {
		if _, n, ok := strings.Cut(ln, "- name: "); ok {
			names = append(names, strings.TrimSpace(n))
		}
		if _, n, ok := strings.Cut(ln, "- {name: "); ok {
			names = append(names, strings.SplitN(n, ",", 2)[0])
		}
	}
	for _, a := range file.Lines {
		b, err := yaml.MarshalWithOptions(a.Line, yaml.Flow(true))
		if err != nil {
			t.Fatal(err)
		}
		proj = strings.Replace(proj, "asset_portfolios:\n", "  - "+strings.TrimSpace(string(b))+"\nasset_portfolios:\n", 1)
		head := "  - {name: " + a.Block + ","
		if i := strings.Index(blocks, head); i >= 0 {
			j := i + strings.Index(blocks[i:], "]}")
			blocks = blocks[:j] + ", " + a.Line["name"] + blocks[j:]
		} else {
			blocks += "  - {name: " + a.Block + ", entity: co, fungibility: pooled, lines: [" + a.Line["name"] + "]}\n"
		}
		names = append(names, a.Block, a.Line["name"])
	}
	put("projection.yaml", proj)
	put("blocks.yaml", blocks)
	return names
}
