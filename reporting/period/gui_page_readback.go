package period

import (
	"errors"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/reporting/plan"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type PageInputChange struct {
	Role string `json:"role"`
	File string `json:"file"`
	Was  string `json:"was"`
	Now  string `json:"now"`
}
type PageHistory struct {
	Reason string `json:"reason"`
	At     string `json:"at"`
	Signed string `json:"signed"`
}
type MovementDeclaration struct {
	Name string   `json:"name"`
	Rows []string `json:"rows"`
}
type PageBasisReadback struct {
	Regime    string                `json:"regime"`
	Label     string                `json:"label"`
	Movements []MovementDeclaration `json:"movements"`
	Note      string                `json:"note"`
}
type PageSummaryReadback struct {
	Scope string `json:"scope"`
	Date  string `json:"date"`
	Bases string `json:"bases"`
	Prior string `json:"prior"`
}
type PageReadback struct {
	Date          string              `json:"date"`
	Label         string              `json:"label"`
	Labels        map[string]string   `json:"labels"`
	Prior         string              `json:"prior"`
	Bases         []string            `json:"bases"`
	Entities      []string            `json:"entities"`
	Engine        string              `json:"engine"`
	SnapshotDate  string              `json:"snapshot_date"`
	Waiting       []string            `json:"waiting"`
	Failed        []string            `json:"failed"`
	InputsChanged []PageInputChange   `json:"inputs_changed"`
	Signed        string              `json:"signed"`
	Open          bool                `json:"open"`
	History       []PageHistory       `json:"history"`
	State         string              `json:"state"`
	SignReason    string              `json:"sign_reason"`
	Signable      bool                `json:"signable"`
	QuietNote     string              `json:"quiet_note,omitempty"`
	SignedBy      string              `json:"signed_by"`
	SignedAt      string              `json:"signed_at"`
	Readback      PageSummaryReadback `json:"readback"`
	BasisViews    []PageBasisReadback `json:"basis_views"`
	BoundInputs   map[string][]string `json:"bound_inputs"`
}

func (p *Period) ReadPeriodFacts(options ReadbackOptions) (*PageReadback, error) {
	files := options.defaults()
	waiting, failed := []string{}, []string{}
	raw, readErr := files.ReadFile(filepath.Join(p.Dir, RequirementsFile))
	if errors.Is(readErr, os.ErrNotExist) {
		var err error
		waiting, failed, err = p.Waiting()
		if err != nil {
			waiting = []string{err.Error()}
		}
	} else if readErr != nil {
		return nil, readErr
	} else {
		entries, err := DecodeRequirementEntries(raw)
		if err != nil {
			return nil, err
		}
		for _, entry := range entries {
			if entry.Category == "open" {
				waiting = append(waiting, entry.Text)
			} else if entry.Category == "failed" {
				failed = append(failed, entry.Text)
			}
		}
	}
	changed, err := p.InputsChanged()
	if err != nil {
		return nil, err
	}
	signed, err := p.Signed()
	if err != nil {
		return nil, err
	}
	return &PageReadback{Date: p.Date, Label: p.Meta.Label, Labels: p.Meta.Labels, Prior: p.Meta.Prior, Bases: p.Meta.Bases, Entities: p.Meta.Entities, Engine: p.Meta.Engine, SnapshotDate: p.Meta.Created, Waiting: waiting, Failed: failed, InputsChanged: inputChangeReadbacks(changed), Signed: signed, Open: p.Open(), History: historyReadbacks(p.Meta.History)}, nil
}
func inputChangeReadbacks(changes []Change) []PageInputChange {
	out := []PageInputChange{}
	for _, c := range changes {
		out = append(out, PageInputChange{Role: c.Role, File: c.File, Was: string(c.Was), Now: string(c.Now)})
	}
	return out
}
func historyReadbacks(history []Reopening) []PageHistory {
	out := []PageHistory{}
	for _, h := range history {
		out = append(out, PageHistory{Reason: h.Reason, At: h.At, Signed: h.Signed})
	}
	return out
}

// PageFacts keeps period action eligibility in the engine.
func (p *Period) PageFacts(v *PageReadback, view *Inspection, index *Index, entry Entry, running bool) (*PageReadback, error) {
	state := entry.State
	if state == StateNeedsRerun {
		state = "needs re-run"
	}
	if running {
		state = "running"
	}
	action, err := p.SignAction()
	if err != nil {
		return nil, err
	}
	if state == StateOpen && action.Available {
		state = "ready to sign"
	}
	v.State, v.SignReason, v.Signable = state, action.Reason, action.Available
	if !action.Available && p.Open() {
		v.QuietNote = action.Reason
	}
	v.SignedBy, v.SignedAt = "", ""
	if p.Meta.Signed != nil {
		v.SignedBy, v.SignedAt = p.Meta.Signed.By, p.Meta.Signed.At
	}
	scope, labels := "all products", []string{}
	bases := []PageBasisReadback{}
	for _, pl := range view.Plans {
		label := pl.Label
		if label == "" {
			label = pl.Regime
		}
		labels = append(labels, label)
		if !view.Scopes[pl.Regime].All {
			scope = "the selected blocks"
		}
		bases = append(bases, PageBasisReadback{Regime: pl.Regime, Label: label, Movements: movementDeclarations(pl), Note: view.Notices[pl.Regime]})
	}
	date, err := time.Parse(time.DateOnly, p.Date)
	if err != nil {
		return nil, err
	}
	prior := ""
	if p.Meta.Prior != "" && p.Meta.Prior != "none" {
		old, ok := index.Get(p.Meta.Prior)
		if ok {
			prior = old.Label
		} else {
			prior = p.Meta.Prior
		}
	}
	v.Readback = PageSummaryReadback{Scope: scope, Date: date.Format("2 Jan 2006"), Bases: strings.Join(labels, ", "), Prior: prior}
	v.BasisViews = bases
	bound, err := p.BoundInputs()
	if err != nil {
		return nil, err
	}
	v.BoundInputs = bound
	return v, nil
}

type RequirementItemReadback struct {
	Basis       string   `json:"basis"`
	Text        string   `json:"text"`
	Consequence string   `json:"consequence"`
	Category    string   `json:"category"`
	Kind        string   `json:"kind"`
	Ref         string   `json:"ref"`
	Member      string   `json:"member"`
	Nodes       []string `json:"nodes"`
	Target      string   `json:"target"`
}
type RequirementsReadback struct {
	FormatVersion int                       `json:"format_version"`
	Open          []string                  `json:"open"`
	Failed        []string                  `json:"failed"`
	NotNeeded     []string                  `json:"not_needed,omitempty"`
	Information   []string                  `json:"information,omitempty"`
	Entries       []RequirementEntry        `json:"entries"`
	Items         []RequirementItemReadback `json:"items"`
}

func (p *Period) ReadRequirements(options ReadbackOptions) (*RequirementsReadback, error) {
	files := options.defaults()
	raw, err := files.ReadFile(filepath.Join(p.Dir, RequirementsFile))
	req := requirementsFile{FormatVersion: 1, Open: []string{}, Failed: []string{}}
	if errors.Is(err, os.ErrNotExist) {
		req.Entries, err = p.PreviewRequirementEntries()
		if err != nil {
			return nil, err
		}
		for _, entry := range req.Entries {
			if entry.Category == "open" {
				req.Open = append(req.Open, entry.Text)
			}
		}
	} else if err != nil {
		return nil, err
	} else {
		if err = yamlx.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		req.Entries, err = DecodeRequirementEntries(raw)
		if err != nil {
			return nil, err
		}
	}
	out := &RequirementsReadback{FormatVersion: req.FormatVersion, Open: req.Open, Failed: req.Failed, NotNeeded: req.NotNeeded, Information: req.Information, Entries: req.Entries, Items: []RequirementItemReadback{}}
	for _, entry := range req.Entries {
		target := ""
		switch entry.Kind {
		case "setting":
			if entry.Ref != "" {
				target = "reporting/setup?setting=" + url.QueryEscape(entry.Ref) + "&member=" + url.QueryEscape(entry.Member)
			}
		case "stress":
			target = "sensitivities/all?basis=" + url.QueryEscape(entry.Basis) + "&stress=" + url.QueryEscape(entry.Ref)
		case "file", "curve":
			file := entry.Ref
			if entry.Kind == "curve" {
				file = entry.File
			}
			kind := map[string]string{"market": "market", "assumptions": "liability", "sensitivity": "sensitivities", "asset_overlay": "asset_overlay"}[entry.Source]
			if kind != "" && file != "" {
				target = "doc/" + kind + "/" + url.PathEscape(file)
			}
		}
		out.Items = append(out.Items, RequirementItemReadback{Basis: entry.Basis, Text: entry.Text, Consequence: entry.Consequence, Category: entry.Category, Kind: entry.Kind, Ref: entry.Ref, Member: entry.Member, Nodes: entry.Nodes, Target: target})
	}
	return out, nil
}

func movementDeclarations(p *plan.Plan) []MovementDeclaration {
	out := []MovementDeclaration{}
	for _, m := range p.Movements {
		out = append(out, MovementDeclaration{Name: m.Name, Rows: m.Rows})
	}
	return out
}
