package gui

import (
	"encoding/json"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A generator seed typed as a whole number is saved as a YAML integer and
// read back to the browser as exact digits. Both forms of the request work.
func TestR1AuditGeneratorSeedSavedAsTyped(t *testing.T) {
	s, err := schemaFor(docGenerator)
	if err != nil {
		t.Fatal(err)
	}
	for _, seed := range []string{"9007199254740990", "9007199254740991", "9007199254740992", "9007199254740993", "9223372036854775807"} {
		wires := []string{seed, strconv.Quote(seed)}
		if seed == "9007199254740993" {
			wires = append(wires, "9.007199254740993e15")
		}
		for _, wire := range wires {
			t.Run(wire, func(t *testing.T) {
				body := `{"kind":"generator","values":{"generator":"airg","seed":` + wire + `}}`
				req, err := decode[docReq](httptest.NewRequest("POST", "/api/doc", strings.NewReader(body)))
				if err != nil {
					t.Fatal(err)
				}
				out, err := emitGeneric(s, req.Values, t.TempDir())
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(string(out), "\nseed: "+seed+"\n") {
					t.Fatalf("seed not saved as typed:\n%s", out)
				}
				var cfg struct {
					Version   int    `yaml:"format_version"`
					Generator string `yaml:"generator"`
					Seed      int64  `yaml:"seed"`
				}
				if _, err := yamlx.Parse(out, "generator.yaml", &cfg); err != nil || strconv.FormatInt(cfg.Seed, 10) != seed {
					t.Fatalf("strict reload seed = %d, error %v", cfg.Seed, err)
				}
				values, err := parseGeneric(s.Fields, out)
				if err != nil {
					t.Fatal(err)
				}
				encoded, err := json.Marshal(jsonRoundMap(values)["seed"])
				if err != nil || string(encoded) != strconv.Quote(seed) {
					t.Errorf("seed sent to browser = %s, error %v", encoded, err)
				}
			})
		}
	}
}

func TestPaddedGeneratorSeedPageValue(t *testing.T) {
	s, err := schemaFor(docGenerator)
	if err != nil {
		t.Fatal(err)
	}
	values, err := parseGeneric(s.Fields, []byte("seed: 010\n"))
	if err != nil || values["seed"] != "10" {
		t.Fatalf("seed on the page = %#v, error %v", values["seed"], err)
	}
}

func TestGenericWholeNumberSettingsKeepLargeIntegers(t *testing.T) {
	s, err := schemaFor(docReinsurance)
	if err != nil {
		t.Fatal(err)
	}
	const key = "recapture_after_policy_year"
	for _, tc := range []struct {
		text string
		want any
	}{
		{"12", float64(12)},
		{"9007199254740991", float64(9007199254740991)},
		{"9007199254740993", "9007199254740993"},
	} {
		t.Run(tc.text, func(t *testing.T) {
			body := `{"kind":"reinsurance","values":{"treaties":[{"` + key + `":` + tc.text + `}]}}`
			req, err := decode[docReq](httptest.NewRequest("POST", "/api/doc", strings.NewReader(body)))
			if err != nil {
				t.Fatal(err)
			}
			if value := req.Values["treaties"].([]any)[0].(map[string]any)[key]; value != tc.want {
				t.Errorf("value accepted from client = %#v, want %#v", value, tc.want)
			}
			out, err := emitGeneric(s, req.Values, t.TempDir())
			if err != nil || !strings.Contains(string(out), key+": "+tc.text+"\n") {
				t.Fatalf("wrong whole number or error %v:\n%s", err, out)
			}
			values, err := parseGeneric(s.Fields, out)
			if err != nil {
				t.Fatal(err)
			}
			rules := jsonRoundMap(values)["treaties"].([]any)[0].(map[string]any)[key].([]any)
			if value := rules[0].(map[string]any)["value"]; value != tc.want {
				t.Errorf("value sent to client = %#v, want %#v", value, tc.want)
			}
		})
	}
}

func TestGeneratorSeedWholeNumberSpellings(t *testing.T) {
	s, err := schemaFor(docGenerator)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ input, want string }{
		{"1e3", "1000"},
		{"1.0", "1"},
		{"010", "10"},
		{"0x10", "16"},
		{"9.007199254740993e15", "9007199254740993"},
	} {
		t.Run(tc.input, func(t *testing.T) {
			out, err := emitGeneric(s, map[string]any{"seed": tc.input}, t.TempDir())
			if err != nil || !strings.Contains(string(out), "\nseed: "+tc.want+"\n") {
				t.Fatalf("wanted seed %s, error %v, file:\n%s", tc.want, err, out)
			}
		})
	}
}

func TestStrategyYearKeepsJSONDigits(t *testing.T) {
	s, err := schemaFor(docStrategy)
	if err != nil {
		t.Fatal(err)
	}
	const doc = `{"kind":"strategy","values":{"weights_by_projection_year":[{"from_year":1},{"from_year":9007199254740993}]}}`
	req, err := decode[docReq](httptest.NewRequest("POST", "/api/doc", strings.NewReader(doc)))
	if err != nil {
		t.Fatal(err)
	}
	out, err := emitGeneric(s, req.Values, t.TempDir())
	if err != nil || !strings.Contains(string(out), "from_year: 9007199254740993\n") {
		t.Fatalf("saved schedule error %v, file:\n%s", err, out)
	}
	values, err := parseGeneric(s.Fields, out)
	if err != nil {
		t.Fatal(err)
	}
	rows := jsonRoundMap(values)["weights_by_projection_year"].([]any)
	if got := rows[1].(map[string]any)["from_year"]; got != "9007199254740993" {
		t.Errorf("year sent back to browser = %#v", got)
	}
}

func TestWideScalarRuleAndRebalanceKeepDigits(t *testing.T) {
	for _, tc := range []struct {
		kind   docKind
		values string
	}{
		{docReinsurance, `"treaties":[{"recapture_after_policy_year":[{"when":{},"value":9007199254740993}]}]`},
		{docReinsurance, `"treaties":[{"recapture_after_policy_year":[{"when":{},"value":"9007199254740993"}]}]`},
		{docStrategy, `"rebalance_months":9007199254740993`},
	} {
		t.Run(tc.values, func(t *testing.T) {
			s, err := schemaFor(tc.kind)
			if err != nil {
				t.Fatal(err)
			}
			req, err := decode[docReq](httptest.NewRequest("POST", "/api/doc", strings.NewReader(`{"kind":"`+string(tc.kind)+`","values":{`+tc.values+`}}`)))
			if err != nil {
				t.Fatal(err)
			}
			out, err := emitGeneric(s, req.Values, t.TempDir())
			if err != nil || !strings.Contains(string(out), ": 9007199254740993\n") {
				t.Fatalf("saved value not exact (%v):\n%s", err, out)
			}
		})
	}
}
