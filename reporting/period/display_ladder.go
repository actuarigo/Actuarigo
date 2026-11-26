package period

import "github.com/actuarigo/actuarigo/internal/store"

// LadderReadback is deterministic evidence from the ladder that actually ran.
// Runtime timings and cache-hit states remain in the run log.
type LadderReadback struct {
	Basis string       `yaml:"basis" json:"basis"`
	Label string       `yaml:"label" json:"label"`
	Rungs []LadderRung `yaml:"rungs" json:"rungs"`
}

type LadderRung struct {
	Row           string        `yaml:"row" json:"row"`
	Name          string        `yaml:"name" json:"name"`
	Prefix        string        `yaml:"prefix,omitempty" json:"prefix,omitempty"`
	Inputs        []LadderInput `yaml:"inputs" json:"inputs"`
	SelectedRoles []string      `yaml:"selected_roles,omitempty" json:"selected_roles,omitempty"`
	ChangedRoles  []string      `yaml:"changed_roles,omitempty" json:"changed_roles,omitempty"`
	Notes         []string      `yaml:"notes,omitempty" json:"notes,omitempty"`
	Omitted       []string      `yaml:"omitted,omitempty" json:"omitted,omitempty"`
	Cost          *LadderCost   `yaml:"cost,omitempty" json:"cost,omitempty"`
	Levels        []LadderLevel `yaml:"levels,omitempty" json:"levels,omitempty"`
}

type LadderInput struct {
	File    string     `yaml:"file" json:"file"`
	Hash    store.Hash `yaml:"hash" json:"hash"`
	Roles   []string   `yaml:"roles" json:"roles"`
	Changed bool       `yaml:"changed" json:"changed"`
}

type LadderCost struct {
	Projections int      `yaml:"projections" json:"projections" blank:"0" blankclass:"feature"`
	Solves      int      `yaml:"solves" json:"solves" blank:"0" blankclass:"feature"`
	Reused      int      `yaml:"reused" json:"reused" blank:"0" blankclass:"feature"`
	CachedLines []string `yaml:"cached_lines,omitempty" json:"cached_lines,omitempty"`
	Lines       []string `yaml:"lines,omitempty" json:"lines,omitempty"`
	Omitted     []string `yaml:"omitted,omitempty" json:"omitted,omitempty"`
}

type LadderLevel struct {
	Rung            string   `yaml:"rung" json:"rung"`
	Step            string   `yaml:"step" json:"step"`
	Component       string   `yaml:"component" json:"component"`
	Entity          string   `yaml:"entity,omitempty" json:"entity,omitempty"`
	Block           string   `yaml:"block,omitempty" json:"block,omitempty"`
	Unit            string   `yaml:"unit,omitempty" json:"unit,omitempty"`
	Node            string   `yaml:"node" json:"node"`
	Value           *float64 `yaml:"value,omitempty" json:"value,omitempty" blank:"0" blankclass:"feature"`
	Residual        *float64 `yaml:"residual,omitempty" json:"residual,omitempty" blank:"0" blankclass:"feature"`
	Binding         *int     `yaml:"binding,omitempty" json:"binding,omitempty" blank:"0" blankclass:"feature"`
	EndpointOnly    bool     `yaml:"endpoint_only,omitempty" json:"endpoint_only,omitempty"`
	Recomposed      bool     `yaml:"recomposed,omitempty" json:"recomposed,omitempty"`
	CarriedEndpoint bool     `yaml:"carried_endpoint,omitempty" json:"carried_endpoint,omitempty"`
	Note            string   `yaml:"note,omitempty" json:"note,omitempty"`
}
