package gui

// Scenario sets: the interest rate and index scenario layouts in the
// model's folder, and any other a projection reads, with their counts,
// tenors or indices and the projections reading each (GET
// /api/scenario-sets, Economics › Scenario sets). Each projection picks
// its own on Projections › Settings (SPEC_32a's override and rows,
// projections.go).

import (
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/actuarigo/actuarigo/reporting/period"
	"github.com/actuarigo/actuarigo/scenarios"
)

// scenarioSet is one scenario layout file as Economics › Scenario sets
// lists it.
type scenarioSet struct {
	Path   string   `json:"path"` // absolute
	Name   string   `json:"name"` // setName
	Kind   string   `json:"kind"` // interest or index
	Count  int      `json:"count"`
	Labels []string `json:"labels"`  // the tenors, or the indices
	ReadBy []string `json:"read_by"` // the projections reading it
	Error  string   `json:"error,omitempty"`
	// Described: written by the Describe this file sheet (SCN_1), so
	// Economics › Scenario sets offers Edit.
	Described bool `json:"described,omitempty"`
}

type scenarioSetsResp struct {
	Sets []scenarioSet `json:"sets"`
}

// maxSetDepth and maxSetFiles bound the walk of the model's folder.
const maxSetDepth, maxSetFiles = 4, 4000

// setKind is a layout file's kind from its top level: interest (file and
// tenors), index (file and indices), else "".
func setKind(top map[string]any) string {
	if _, ok := top["file"].(map[string]any); !ok {
		return ""
	}
	if _, ok := top["tenors"].([]any); ok {
		return "interest"
	}
	if _, ok := top["indices"].([]any); ok {
		return "index"
	}
	return ""
}

// scenarioLayoutsIn are the scenario layout files under dir (hidden folders
// left out), sorted. c is the cache the files' top levels are read through
// (nil: none).
func scenarioLayoutsIn(c *parseCache, files Files, dir string) []string {
	var out []string
	seen := 0
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		des, err := files.ReadDir(d)
		if err != nil {
			return
		}
		for _, de := range des {
			n := de.Name()
			if strings.HasPrefix(n, ".") || seen >= maxSetFiles {
				continue
			}
			p := filepath.Join(d, n)
			if de.IsDir() {
				// A valuation's close folder holds its results and inputs,
				// never a scenario set of the model's.
				if depth < maxSetDepth && !files.Exists(filepath.Join(p, period.PeriodFile)) {
					walk(p, depth+1)
				}
				continue
			}
			if !strings.HasSuffix(n, ".yaml") || strings.HasSuffix(n, ownProjectionSuffix) {
				continue
			}
			seen++
			if c.top(files, p).set != "" {
				out = append(out, p)
			}
		}
	}
	walk(dir, 0)
	sort.Strings(out)
	return out
}

// setCache keeps each layout's count and labels while the layout and its
// data file are unchanged (a set may be large).
var setCache = struct {
	sync.Mutex
	m map[string]setCached
}{m: map[string]setCached{}}

type setCached struct {
	layout, data time.Time
	set          scenarioSet
}

// describeSet reads a scenario layout's count and labels.
func describeSet(files Files, path, kind string) scenarioSet {
	set := scenarioSet{Path: path, Name: setName(path), Kind: kind, Labels: []string{}, ReadBy: []string{}}
	mod := func(p string) time.Time {
		if fi, err := files.Stat(p); err == nil {
			return fi.ModTime()
		}
		return time.Time{}
	}
	data := ""
	if f, _ := yamlTop(files, path)["file"].(map[string]any); f != nil {
		s, _ := f["path"].(string)
		data = resolve(filepath.Dir(path), s)
	}
	lm, dm := mod(path), mod(data)
	setCache.Lock()
	c, ok := setCache.m[path]
	setCache.Unlock()
	if ok && c.layout.Equal(lm) && c.data.Equal(dm) && c.set.Kind == kind {
		return c.set
	}
	switch kind {
	case "interest":
		r, err := scenarios.LoadInterestRates(path)
		if err != nil {
			set.Error = uiErr(err)
			break
		}
		set.Count = len(r.Scenarios)
		for _, t := range r.Tenors {
			set.Labels = append(set.Labels, t.Label)
		}
	case "index":
		l, err := scenarios.LoadIndexLevels(path)
		if err != nil {
			set.Error = uiErr(err)
			break
		}
		set.Count, set.Labels = len(l.Scenarios), slices.Clone(l.Indices)
	}
	setCache.Lock()
	setCache.m[path] = setCached{layout: lm, data: dm, set: set}
	setCache.Unlock()
	return set
}

// scenarioSets lists the scenario sets in the model's folder, and any other
// a projection reads, with the projections reading each.
func (s *Server) scenarioSets() scenarioSetsResp {
	resp := scenarioSetsResp{Sets: []scenarioSet{}}
	list := s.projections()
	if list.Model == "" {
		return resp
	}
	files := s.files()
	paths := scenarioLayoutsIn(&s.parsed, files, filepath.Dir(list.Model))
	for _, p := range list.Projections {
		for _, f := range []string{p.InterestFile, p.IndexFile} {
			if f != "" && !slices.Contains(paths, f) {
				paths = append(paths, f)
			}
		}
	}
	for _, p := range paths {
		kind := setKind(yamlTop(files, p))
		if kind == "" {
			// A file a projection names that is not a layout (or does not
			// read): listed by the key that names it.
			kind = "interest"
			for _, q := range list.Projections {
				if q.IndexFile == p {
					kind = "index"
				}
			}
		}
		set := describeSet(files, p, kind)
		set.ReadBy = []string{}
		if raw, err := files.Read(p); err == nil {
			set.Described = isDescribed(raw)
		}
		for _, q := range list.Projections {
			if kind == "interest" && q.InterestFile == p || kind == "index" && q.IndexFile == p {
				set.ReadBy = append(set.ReadBy, q.Name)
			}
		}
		resp.Sets = append(resp.Sets, set)
	}
	sort.SliceStable(resp.Sets, func(i, j int) bool {
		a, b := resp.Sets[i], resp.Sets[j]
		if a.Kind != b.Kind {
			return a.Kind == "interest"
		}
		return a.Name < b.Name
	})
	return resp
}

func (s *Server) getScenarioSets(r *http.Request) (any, error) {
	return s.scenarioSets(), nil
}
