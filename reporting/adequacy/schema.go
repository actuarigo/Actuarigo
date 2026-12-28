package adequacy

import "github.com/actuarigo/actuarigo/internal/yamlx"

// Settings describes the backend election independently of the page schema.
var Settings = []Field{
	{Name: "enabled", Label: "Run asset adequacy", Unit: "boolean", Nullable: true, Blank: "off"},
	{Name: "sets", Label: "Scenario sets in order", Unit: "names", Nullable: true, Blank: "no calculated test"},
	{Name: "pools", Label: "Blocks by pool", Unit: "block IDs", Nullable: true, Blank: "group shared segments"},
	{Name: "aggregates", Label: "Pools by aggregate", Unit: "pool IDs", Nullable: true, Blank: "no aggregates"},
	{Name: "detail", Label: "Keep monthly detail", Unit: "boolean", Nullable: true, Blank: "off"},
}

// Index describes the future close interchange. A download exists only
// after its file has been produced. Reasons are keyed by stable codes.
type Index struct {
	Version     int                 `json:"schema_version"`
	Notice      string              `json:"notice"`
	Snapshot    string              `json:"snapshot_hash"`
	Tax         string              `json:"tax"`
	Discount    string              `json:"discount"`
	Release     string              `json:"release"`
	Entities    map[string]Scope    `json:"entities"`
	Files       map[string]Download `json:"files"`
	Limitations []string            `json:"limitations"`
	Reasons     map[string]string   `json:"reasons"`
}

type Scope struct {
	Election   Election            `json:"election"`
	Provenance map[string]string   `json:"provenance"`
	Hashes     map[string]string   `json:"input_hashes"`
	Scenarios  map[string][]string `json:"scenario_ids"`
}

type Download struct {
	Link   string  `json:"link"`
	Rows   int64   `json:"rows"`
	Fields []Field `json:"fields"`
}

func (p Plan) NewIndex(snapshot string) Index {
	return Index{Version: p.Version, Notice: yamlx.UnvettedNote, Snapshot: snapshot,
		Tax: p.Tax, Discount: p.Discount, Release: p.Release,
		Entities: map[string]Scope{}, Files: map[string]Download{}, Reasons: map[string]string{}}
}
