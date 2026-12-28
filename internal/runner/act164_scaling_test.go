package runner

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A scaling below, beside or above rows left on Base, over a product that
// leaves the key blank or gives it. Each policy left on Base runs as it does
// under the same files without the rows (each case's control); F1's typed 1.6
// is scaled where the scaling is above it. An all-lines file is below a
// line's own.
func TestScalingWithRowsOnBase(t *testing.T) {
	const op, linked = "{times: 1.1}", "[{sex: female, value: 1.6}, {from_base: true}]"
	const read = "{from_inforce: lapse_adj, default: 0.6}"
	run := func(product, mid, line, allLines string) (map[string]string, error) {
		t.Helper()
		dir := act351Model(t)
		tables, err := filepath.Abs("../../tables")
		if err != nil {
			t.Fatal(err)
		}
		write := func(name, text string) {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		scalar := func(v string) string { // with nothing given, no lapse block: an empty one would clear it
			if v == "" {
				return ""
			}
			return "lapse:\n  scalar: " + v + "\n"
		}
		given := strings.TrimPrefix(scalar(product), "lapse:\n")
		write("line.yaml", "format_version: 2\nbasis_name: b\ndiscount_rate: 0.05\nlapse:\n  rates_by_policy_year: [0.10]\n"+given+"mortality:\n  table: "+tables+"/USA_Mortality/2015_preneed_basic_alb.csv\n")
		o := Options{Projection: filepath.Join(dir, "projection.yaml"), Out: filepath.Join(dir, "out"), Detail: "all", Financials: "none", Nonforfeiture: "none"}
		from := filepath.Join(o.Out, "term")
		if mid != "" || line != "" || allLines != "" {
			entry, base := "", "line.yaml"
			if mid != "" || line == "" {
				write("mid.yaml", "extends: line.yaml\n"+scalar(mid))
				base = "mid.yaml"
			}
			if allLines != "" {
				write("all.yaml", scalar(allLines))
				entry += "    all_lines: all.yaml\n"
			}
			if line != "" || mid != "" {
				write("over.yaml", "extends: "+base+"\n"+scalar(line))
				entry += "    lines: {term: over.yaml}\n"
			}
			write("sensitivities.yaml", "sensitivities:\n  - name: s\n"+entry)
			o.Sensitivities = filepath.Join(dir, "sensitivities.yaml")
			from = filepath.Join(o.Out, "sensitivities", "s", "term")
		}
		if err := Run(context.Background(), o); err != nil {
			return nil, err
		}
		out := map[string]string{}
		for _, id := range []string{"M1", "F1"} {
			out[id] = mustReadFile(t, filepath.Join(from, id+"_cashflows.csv"))
		}
		return out, nil
	}
	for _, c := range []struct {
		name, product, mid, line, all string
		want                          string // the scalars typed on the product
	}{
		{"below, blank product", "", op, linked, "", "[{sex: female, value: 1.6}, {value: 1.1}]"},
		{"below, product 0.5", "0.5", op, linked, "", "[{sex: female, value: 1.6}, {value: 0.55}]"},
		{"below, every row on base", "", op, "[{sex: female, from_base: true}, {from_base: true}]", "", "1.1"},
		{"below, one link", "", op, "[{from_base: true}]", "", "1.1"},
		{"below and all lines, blank product", "", op, linked, op, "[{sex: female, value: 1.6}, {value: 1.2100000000000002}]"},
		{"all lines, blank product", "", "", linked, op, "[{sex: female, value: 1.6}, {value: 1.1}]"},
		{"all lines, product 0.5", "0.5", "", linked, op, "[{sex: female, value: 1.6}, {value: 0.55}]"},
		{"above, blank product", "", linked, op, "", "[{sex: female, value: 1.7600000000000002}, {value: 1.1}]"},
		{"above, product 0.5", "0.5", linked, op, "", "[{sex: female, value: 1.7600000000000002}, {value: 0.55}]"},
		// Any other on Default: blank whatever the product gives, beside a row on Base (ACT-426).
		{"default beside a link, blank product", "", "", "[{sex: male, from_base: true}, {value: ~}]", "", "1"},
		{"default beside a link, product 1.5", "1.5", "", "[{sex: male, from_base: true}, {value: ~}]", "", "[{sex: male, value: 1.5}, {value: 1}]"},
		// Over a read: M1's cell is 0.5 and is scaled, F1's is blank and is the default, scaled.
		{"a read", read, "", op, "", "[{sex: male, value: 0.55}, {value: 0.66}]"},
		{"a read, a new default between", read, "{default: 0.8}", op, "", "[{sex: male, value: 0.55}, {value: 0.8800000000000001}]"},
		{"a read, scaled twice", read, op, op, "", "[{sex: male, value: 0.6050000000000001}, {value: 0.7260000000000001}]"},
		{"a read, rows on base", read, op, linked, "", "[{sex: female, value: 1.6}, {value: 0.55}]"},
	} {
		t.Run(c.name, func(t *testing.T) {
			got, err := run(c.product, c.mid, c.line, c.all)
			if err != nil {
				t.Fatal(err)
			}
			want, err := run(c.want, "", "", "")
			if err != nil {
				t.Fatal(err)
			}
			for id := range want {
				if got[id] != want[id] {
					t.Errorf("%s runs otherwise than with lapse.scalar at %s", id, c.want)
				}
			}
			none := func(s string) string { return strings.NewReplacer(linked, "").Replace(s) }
			control, err := run(c.product, none(c.mid), none(c.line), c.all)
			if err != nil {
				t.Fatal(err)
			}
			if got["M1"] != control["M1"] {
				t.Error("M1, on Base, runs otherwise than under the same files without the rows")
			}
		})
	}
	// A code with no value stops the run under an operator and under rows
	// left on Base as it does alone; it never runs as a number.
	for _, over := range []string{"", op, "{plus: 0.1}", linked} {
		if _, err := run(read, "{codes: {Y: ~}}", over, ""); err == nil || !strings.Contains(err.Error(), "codes.Y: no value") {
			t.Errorf("a code with no value under %q: %v", over, err)
		}
	}
}
