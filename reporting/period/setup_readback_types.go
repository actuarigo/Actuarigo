package period

type SetupSettingReadback struct {
	Name         string              `json:"name"`
	Kind         string              `json:"kind"`
	Label        string              `json:"label"`
	Per          string              `json:"per"`
	Values       []string            `json:"values"`
	ValuesFrom   string              `json:"values_from"`
	Default      any                 `json:"default"`
	Registered   bool                `json:"registered"`
	Blank        string              `json:"blank,omitempty"`
	Requirements map[string][]string `json:"requirements"`
}
type SetupBasisReadback struct {
	Regime       string                 `json:"regime"`
	Label        string                 `json:"label"`
	Path         string                 `json:"path"`
	RelativePath string                 `json:"relative_path"`
	Unvetted     bool                   `json:"unvetted"`
	Note         string                 `json:"note"`
	Settings     []SetupSettingReadback `json:"settings"`
	Output       string                 `json:"output"`
	Movements    []MovementDeclaration  `json:"movements"`
	Enabled      bool                   `json:"enabled"`
	Subtitle     string                 `json:"subtitle"`
}
type SetupEntityReadback struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}
type SetupBlockReadback struct {
	Name   string `json:"name"`
	Entity string `json:"entity"`
}
type SetupStructureReadback struct {
	Entities []SetupEntityReadback `json:"entities"`
	Blocks   []SetupBlockReadback  `json:"blocks"`
}
type SetupScopeReadback struct {
	Entities []string `json:"entities"`
}
type SetupSourceReadback struct {
	Role       string   `json:"role"`
	Label      string   `json:"label"`
	RequiredBy []string `json:"required_by"`
	Files      []string `json:"files"`
	Origin     string   `json:"origin"`
	CanBind    bool     `json:"can_bind"`
	Message    string   `json:"message"`
}
type SetupSharedReadback struct {
	ValuationDate string `json:"valuation_date"`
}
type SetupReadback struct {
	File     string                    `json:"file"`
	Content  string                    `json:"content"`
	Bases    []SetupBasisReadback      `json:"bases"`
	Catalog  []SetupBasisReadback      `json:"catalog"`
	Settings map[string]map[string]any `json:"settings"`
	// Choices are the basis's own key of the valuation file (us_stat:,
	// US2b §4) as the file writes it, by regime; the page draws them from
	// the valuation schema's rows under that key.
	Choices map[string]any `json:"choices,omitempty"`
	Periods string         `json:"periods"`
	// HorizonYears is the valuation's horizon as its file gives it, nil
	// when blank; HorizonBlank what a blank runs at (EB2a).
	HorizonYears    *int                          `json:"horizon_years"`
	HorizonBlank    int                           `json:"horizon_blank"`
	SharedInputs    SetupSharedReadback           `json:"shared_inputs"`
	Structure       SetupStructureReadback        `json:"structure"`
	Scope           map[string]SetupScopeReadback `json:"scope"`
	Curves          []string                      `json:"curves"`
	MarketFiles     []string                      `json:"market_files"`
	Checks          []string                      `json:"checks"`
	QuietNote       string                        `json:"quiet_note,omitempty"`
	Explanation     string                        `json:"explanation,omitempty"`
	Sources         []SetupSourceReadback         `json:"sources"`
	SourcePeriod    string                        `json:"source_period"`
	MarketMessage   string                        `json:"market_message"`
	SourceTarget    string                        `json:"source_target"`
	PeriodsRelative string                        `json:"periods_relative"`
	// PickLists are, by the valuation schema field's key, the names a field
	// naming the program's own things picks from (US3b: the exclusion test
	// groups an election names, compile.ExclusionGroupNames), so the page
	// never asks them typed.
	PickLists map[string][]string `json:"pick_lists,omitempty"`
	// PickLabels are, by the same key, each picked name in words (US4: an
	// exclusion test group, "block ub, All Other").
	PickLabels map[string]map[string]string `json:"pick_labels,omitempty"`
	// Unreadable is the page's quiet line naming the bases whose
	// plan could not be read (skipped from the catalog); "" for none.
	Unreadable string `json:"unreadable,omitempty"`
}
type HomeBasisStatusReadback struct {
	State             string `json:"state"`
	Requirements      *int   `json:"requirements"`
	RequirementsKnown bool   `json:"requirements_known"`
	NeedsText         string `json:"needs_text"`
	NeedsWarning      bool   `json:"needs_warning"`
}
type HomePeriodReadbackValue struct {
	Date         string                             `json:"date"`
	Label        string                             `json:"label"`
	Labels       map[string]string                  `json:"labels"`
	Bases        []string                           `json:"bases"`
	Entities     []string                           `json:"entities"`
	State        string                             `json:"state"`
	Prior        string                             `json:"prior"`
	Requirements int                                `json:"requirements"`
	Failed       int                                `json:"failed"`
	Restatements int                                `json:"restatements"`
	Note         string                             `json:"note"`
	SignedBy     string                             `json:"signed_by"`
	SignedAt     string                             `json:"signed_at"`
	BasisStatus  map[string]HomeBasisStatusReadback `json:"basis_status"`
	SnapshotDate string                             `json:"snapshot_date"`
	Waiting      []string                           `json:"waiting"`
}
