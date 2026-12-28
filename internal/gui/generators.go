package gui

// Economics › Generators: the scenario generator configs in a model's
// scenarios folder, and a generation job in the background (one at a
// time), as a run is (api.go's startRun).
//
//	GET  /api/generators?dir=   the generator configs in dir
//	POST /api/generate          {path, scenarios?, dry?}: the plan (dry), or start
//	GET  /api/generate/status   progress, the summary, or the error

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/scenarios/generate"
)

// genState is the one generation the GUI can have going at a time.
type genState struct {
	job
	path, generator string
	done, total     int
	err             string
	errs            []string
	nameInUse       bool
	summary         *genSummary
}

// genPlan is a plan as the page reads it.
type genPlan struct {
	Generator      string   `json:"generator"`
	Scenarios      int      `json:"scenarios"`
	Months         int      `json:"months"`
	Tenors         []string `json:"tenors"`
	Indices        []string `json:"indices"`
	Rates          string   `json:"rates"`
	MRP            float64  `json:"mrp,omitempty"`
	MRPNote        string   `json:"mrp_note,omitempty"` // where the MRP came from, read from a history
	MRPWarn        bool     `json:"mrp_warn,omitempty"` // MRPNote is a warning: the history's latest December was used
	EstimatedBytes int64    `json:"estimated_bytes"`
	// Nothing: the config has no scenarios to create; Note is the one line
	// that says why. Nothing is
	// generated and no set is offered to the projection.
	Nothing bool   `json:"nothing,omitempty"`
	Note    string `json:"note,omitempty"`
	// StartNote is an imported set's start date and where it came from;
	// Assumed the limitation it carries, where one applies.
	StartNote string `json:"start_note,omitempty"`
	Assumed   string `json:"assumed,omitempty"`
}

type genSummary struct {
	genPlan
	Interest string  `json:"interest"`
	Index    string  `json:"index,omitempty"`
	Stats    string  `json:"stats,omitempty"`
	Seconds  float64 `json:"seconds"`
}

func planOf(p generate.Plan) genPlan {
	out := genPlan{Generator: p.Generator, Scenarios: p.Scenarios, Months: p.Months, Indices: p.Indices,
		Rates: p.Rates.Type + ", " + p.Rates.Compounding, MRP: p.MRP, MRPNote: p.MRPNote, MRPWarn: p.MRPWarn, EstimatedBytes: p.EstimatedBytes(),
		StartNote: p.StartNote, Assumed: p.Assumed}
	if p.Scenarios == 0 { // nothing to generate: the plan's note says why
		out.Nothing, out.Note = true, p.Note
	}
	for _, t := range p.Tenors {
		out.Tenors = append(out.Tenors, t.Label)
	}
	if out.Indices == nil {
		out.Indices = []string{}
	}
	return out
}

// loadGeneratorDraft treats a custom set with no definition as a blank
// draft in the app. The generator still checks any definition supplied to it.
func loadGeneratorDraft(path string) (config *generate.Config, blankDefinition bool, err error) {
	config, err = generate.ReadSettings(path)
	for e := err; e != nil; {
		switch v := e.(type) {
		case *yamlx.MissingError:
			if v.Key == "deterministic.definition" {
				return nil, true, nil
			}
			return config, false, err
		case interface{ Unwrap() []error }:
			// Do not hide any other checks on the draft.
			children := v.Unwrap()
			if len(children) != 1 {
				return config, false, err
			}
			e = children[0]
		default:
			e = errors.Unwrap(e)
		}
	}
	return config, false, err
}

// genConfig is one config in a folder.
type genConfig struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Generator string `json:"generator"`
	Interest  string `json:"interest"` // the interest output, absolute, "" when the config does not load
	Error     string `json:"error,omitempty"`
}

// listGenerators lists the generator configs in a folder: its YAML files
// that read as a generator config (upgrade.Kind).
func (s *Server) listGenerators(r *http.Request) (any, error) {
	dir := r.URL.Query().Get("dir")
	if !filepath.IsAbs(dir) {
		return nil, errors.New("dir must be absolute")
	}
	out := []genConfig{}
	// used are the names of the folder's files (without extension): a new
	// config's name may not be one, in any case.
	used := []string{}
	entries, err := s.files().ReadDir(dir)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			used = append(used, strings.TrimSuffix(e.Name(), filepath.Ext(e.Name())))
		}
		ext := strings.ToLower(filepath.Ext(e.Name()))
		if e.IsDir() || (ext != ".yaml" && ext != ".yml") {
			continue
		}
		p := filepath.Join(dir, e.Name())
		if raw, err := s.files().Read(p); err != nil || upgrade.Kind(raw) != upgrade.KindGenerator {
			continue
		}
		g := genConfig{Path: p, Name: e.Name()}
		if c, blank, err := loadGeneratorDraft(p); err != nil {
			g.Error = uiErr(err)
		} else if blank {
			g.Generator = "deterministic"
		} else {
			g.Generator, g.Interest = c.Generator, c.Output.Interest
		}
		out = append(out, g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return map[string]any{"dir": dir, "configs": out, "used": used, "generators": s.generatorChoices()}, nil
}

// generatorChoices are the generators New generator… offers, with their
// labels.
func (s *Server) generatorChoices() []map[string]string {
	var out []map[string]string
	for _, n := range offeredGenerators() {
		// Transcribing the SBA set enables reporting's choice without
		// changing the projection-only model's existing creation menu.
		if n == "bma_sba" && !s.reportingOn() {
			continue
		}
		out = append(out, map[string]string{"name": n, "label": generatorLabels[n], "about": generatorAbout(n)})
	}
	return out
}

type generateReq struct {
	Path      string `json:"path" path:"file"`
	Scenarios int    `json:"scenarios"`
	Dry       bool   `json:"dry"`
}

// startGenerate answers a dry request with the plan, and otherwise starts
// the generation in the background. A config that does not load answers
// {ok: false, errors}, for the page's banner.
func (s *Server) startGenerate(r *http.Request) (any, error) {
	req, err := decode[generateReq](r)
	if err != nil {
		return nil, err
	}
	if !filepath.IsAbs(req.Path) {
		return nil, errors.New("internal error: path must be absolute")
	}
	c, blank, err := loadGeneratorDraft(req.Path)
	if blank {
		return map[string]any{"ok": true, "plan": genPlan{
			Generator: "deterministic", Nothing: true,
			Note: "Without a definition file, no scenarios are generated.",
		}}, nil
	}
	var plan generate.Plan
	opt := generate.Options{Scenarios: req.Scenarios, Version: s.version, CreateOnly: true}
	if err == nil {
		_, plan, err = generate.Describe(c, opt)
	}
	if err != nil {
		return failed(err), nil
	}
	if req.Dry || plan.Scenarios == 0 { // nothing to generate starts nothing
		return map[string]any{"ok": true, "plan": planOf(plan)}, nil
	}
	if err := generate.CheckDestinations(c, plan); err != nil {
		resp := failed(err)
		resp["name_in_use"] = errors.Is(err, os.ErrExist)
		return resp, nil
	}
	g := &s.gen
	ctx, cancel := context.WithCancel(context.Background())
	if !g.claim(cancel, func() {
		g.path, g.generator = req.Path, c.Generator
		g.done, g.total, g.err, g.errs, g.summary = 0, plan.Scenarios, "", nil, nil
		g.nameInUse = false
		g.began, g.ended = time.Now(), time.Time{}
	}) {
		return nil, conflict(errors.New("a generation is already running: wait for it to finish"))
	}
	opt.Progress = func(done, total int) {
		g.mu.Lock()
		g.done, g.total = done, total
		g.mu.Unlock()
	}
	go s.generateInBackground(ctx, cancel, c, opt)
	return map[string]any{"ok": true, "plan": planOf(plan)}, nil
}

// generateInBackground runs the generation and records how it ended; a
// panic becomes its error, so the app keeps serving.
func (s *Server) generateInBackground(ctx context.Context, cancel context.CancelFunc, c *generate.Config, opt generate.Options) {
	defer cancel()
	var sum generate.Summary
	err := guard(func() (err error) {
		sum, err = runGenerate(ctx, c, opt)
		return err
	})
	g := &s.gen
	g.finish(func() {
		switch {
		case errors.Is(err, context.Canceled):
			g.err = "stopped by the user: nothing was written"
		case err != nil:
			g.err, g.errs = statusError(err), uiTexts(err)
			g.nameInUse = errors.Is(err, os.ErrExist)
		default:
			g.summary = &genSummary{genPlan: planOf(sum.Plan), Interest: sum.Interest, Index: sum.Index, Stats: sum.Stats, Seconds: sum.Elapsed.Seconds()}
		}
	})
}

// runGenerate generates a set; a test replaces it to hold a generation.
var runGenerate = generate.Run

func (s *Server) generateStatus(r *http.Request) (any, error) {
	g := &s.gen
	g.mu.Lock()
	resp := map[string]any{"running": g.running, "path": g.path, "generator": g.generator, "done": g.done, "total": g.total, "error": g.err, "errors": g.errs, "name_in_use": g.nameInUse, "summary": g.summary}
	if !g.began.IsZero() {
		resp["seconds"] = g.elapsed().Seconds()
	}
	g.mu.Unlock()
	return resp, nil
}
