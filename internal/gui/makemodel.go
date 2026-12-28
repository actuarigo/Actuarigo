package gui

// Making models (MF2a): New model (POST /api/models/new) writes a new
// model's one file, and Save model as (POST /api/models/copy) copies the
// open model to a new folder, its files but not its run history (D9). The
// page then opens the new model through POST /api/models/open (shell.js
// switchModel), so the unsaved-changes guard and the job check apply.

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"net/http"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/actuarigo/actuarigo/internal/yamlx"
	"github.com/actuarigo/actuarigo/projection"
	"github.com/actuarigo/actuarigo/reporting"
)

// errMakeBusy is the refusal to make a model while a run, a generation or
// a reporting job is going.
var errMakeBusy = errors.New("A run is going. Stop it or wait for it to finish, then make the model.")

// modelNameProblem says why name may not be a new model's ("" when it
// may): blank, "." or "..", holding / or \ or a control character, or
// longer than nameMax. Any other text is a name (spaces too: "Pricing
// 2026 copy"). web/modelmenu.js
// MODEL_NAME is the same rule.
func modelNameProblem(name string) string {
	switch {
	case name == "":
		return "Give the model a name."
	case name == "." || name == "..":
		return "A model's name cannot be . or .."
	case strings.ContainsAny(name, `/\`) || strings.IndexFunc(name, unicode.IsControl) >= 0:
		return `A model's name cannot hold / or \.`
	case utf8.RuneCountInString(name) > nameMax:
		return fmt.Sprintf("Too long: a name has at most %d characters", nameMax)
	}
	return ""
}

// nameMax is the longest model name, in characters: a folder name kept well
// under what a disk takes (12-09 #10). web/model.js NAME_MAX is the same.
const nameMax = 80

// makeModelReq is POST /api/models/new's and /api/models/copy's request:
// the new model's folder's name and the folder it goes in.
type makeModelReq struct {
	Name  string `json:"name"`
	Where string `json:"where" path:"file"`
}

// makeModelResp is the answer: the new model's projection file, and for a
// copy the files the model names that were left where they are (outside
// its folder), absolute and sorted.
type makeModelResp struct {
	Projection string   `json:"projection"`
	Outside    []string `json:"outside"`
}

// newModelTarget reads the request and says where the new model goes:
// <where>/<name>, absolute. Refused with nothing written: a bad name, a
// where that is not a folder, or a folder of that name there already
// that is not empty (an empty one is used; existed says so). With
// makeWhere (New model, CL3 item 4), a where that does not exist is the
// folders to make: top is the highest of them ("" when where exists); a
// where under a file is still refused.
func (s *Server) newModelTarget(r *http.Request, makeWhere bool) (dst string, existed bool, top string, err error) {
	var req makeModelReq
	if err := readJSON(r, &req); err != nil {
		return "", false, "", err
	}
	name := strings.TrimSpace(req.Name)
	if why := modelNameProblem(name); why != "" {
		return "", false, "", errors.New(why)
	}
	where := s.expandHome(strings.TrimSpace(req.Where))
	if where == "" {
		return "", false, "", errors.New("Choose the folder the model goes in.")
	}
	where, _ = filepath.Abs(where)
	fi, err := s.files().Stat(where)
	if err != nil && makeWhere {
		top = s.missingTop(where)
	}
	if top == "" && (err != nil || !fi.IsDir()) {
		return "", false, "", fmt.Errorf("There is no folder %s.", where)
	}
	dst = filepath.Join(where, name)
	if fi, err := s.files().Stat(dst); err == nil {
		des, derr := s.files().ReadDir(dst)
		if !fi.IsDir() || derr != nil || len(des) > 0 {
			return "", false, "", conflict(fmt.Errorf("There is already a folder named %s there. Choose another name.", name))
		}
		existed = true
	}
	return dst, existed, top, nil
}

// missingTop is the highest folder of dir's path that does not exist,
// when the nearest one that does is a folder; "" when dir exists or its
// nearest existing path is a file.
func (s *Server) missingTop(dir string) string {
	top := ""
	for d := dir; ; d = filepath.Dir(d) {
		fi, err := s.files().Stat(d)
		if err == nil {
			if !fi.IsDir() {
				return ""
			}
			return top
		}
		top = d
		if filepath.Dir(d) == d {
			return ""
		}
	}
}

// holdForMaking refuses while a run, a generation or a reporting job is
// going (as opening a model does), else holds the job slot until release.
func (s *Server) holdForMaking(what string) (func(), error) {
	if s.gen.isRunning() {
		return nil, conflict(errMakeBusy)
	}
	release, err := s.holdJob(what)
	if err != nil {
		return nil, conflict(errMakeBusy)
	}
	return release, nil
}

// postNewModel is POST /api/models/new {name, where}: <where>/<name>/config/
// made (and where's own folders, when they do not exist) and emptyModelFile
// written there as projection.yaml, atomically, and
// nothing else (P2: no run file, D6; no tables, no output folder). It
// answers {projection}; the page opens it.
func (s *Server) postNewModel(r *http.Request) (any, error) {
	dst, _, top, err := s.newModelTarget(r, true)
	if err != nil {
		return nil, err
	}
	release, err := s.holdForMaking("Making a model")
	if err != nil {
		return nil, err
	}
	defer release()
	// The folders above the model's that do not exist are made too, and
	// taken away again if the write fails (modelWriter.undo).
	root := dst
	if top != "" {
		root = top
	}
	w := &modelWriter{files: s.files(), root: root}
	proj := filepath.Join(dst, "config", "projection.yaml")
	if err := w.write(proj, []byte(emptyModelFile(s.version))); err != nil {
		w.undo()
		return nil, fmt.Errorf("The model could not be made in %s: %v", dst, err)
	}
	return makeModelResp{Projection: proj, Outside: []string{}}, nil
}

// postCopyModel is POST /api/models/copy {name, where}: Save model as. The
// open model's folder copied to <where>/<name> (copyModel), and {projection,
// outside}: the copy's projection file and the files it names that were not
// copied. Refused with no model open, or with <where>/<name> inside the
// model's own folder.
func (s *Server) postCopyModel(r *http.Request) (any, error) {
	proj := s.openModelPath()
	if proj == "" {
		return nil, errNoModel
	}
	// A packaged model can take its products from a base in a sibling
	// folder. Copy the package, not just that base's folder.
	for _, p := range projectionChainOf(&s.parsed, s.files(), s.runProjectionPath()) {
		if filepath.Base(p) == "projection.yaml" && filepath.Base(filepath.Dir(p)) == "config" &&
			inside(modelFolder(p), proj) && s.files().Exists(p) {
			proj = p
			break
		}
	}
	dst, existed, _, err := s.newModelTarget(r, false)
	if err != nil {
		return nil, err
	}
	src := modelFolder(proj)
	if dst == src || inside(src, dst) {
		return nil, errors.New("The copy cannot go inside the model's own folder. Choose another place.")
	}
	release, err := s.holdForMaking("Saving the model as a copy")
	if err != nil {
		return nil, err
	}
	defer release()
	return s.copyModel(proj, dst, existed)
}

// modelWriter writes a new model's files under root and remembers what it
// made, so that a failure part-way removes exactly that (undo): the files
// written and the folders made, never anything that was there before.
type modelWriter struct {
	files Files
	root  string
	wrote []string
	made  []string // folders made, in the order made
}

// mkdir makes dir (under root) and the folders above it up to root,
// remembering each one made.
func (w *modelWriter) mkdir(dir string) error {
	var missing []string
	for d := dir; ; d = filepath.Dir(d) {
		if w.files.Exists(d) {
			break
		}
		missing = append(missing, d)
		if d == w.root || filepath.Dir(d) == d {
			break
		}
	}
	for i := len(missing) - 1; i >= 0; i-- {
		if err := w.files.MkdirAll(missing[i]); err != nil {
			return err
		}
		w.made = append(w.made, missing[i])
	}
	return nil
}

// write writes a file atomically (Files.Write), its folder made first.
func (w *modelWriter) write(path string, data []byte) error {
	if err := w.mkdir(filepath.Dir(path)); err != nil {
		return err
	}
	w.wrote = append(w.wrote, path)
	return w.files.Write(path, data)
}

// copy copies the file src to path, streamed (Files.WriteFrom), its
// folder made first.
func (w *modelWriter) copy(path, src string) error {
	if err := w.mkdir(filepath.Dir(path)); err != nil {
		return err
	}
	f, err := w.files.Open(src)
	if err != nil {
		return err
	}
	defer f.Close()
	w.wrote = append(w.wrote, path)
	return w.files.WriteFrom(path, f)
}

// undo removes the files written and the folders made, the deepest first.
func (w *modelWriter) undo() {
	for i := len(w.wrote) - 1; i >= 0; i-- {
		w.files.Remove(w.wrote[i])
	}
	for i := len(w.made) - 1; i >= 0; i-- {
		w.files.Remove(w.made[i])
	}
}

// copyModel copies the model whose projection file is proj to the folder
// dst (P9, D9):
//   - the model folder's tree, less its run history (runHistory) and any
//     folder that held only that;
//   - each YAML file's links that leave the model folder (modelLinks): a
//     relative one is written absolute, so it still reaches its file; an
//     absolute one is left as it is; a link into the model folder stays as
//     written (an absolute one is moved to the copy's own file);
//   - each run file's out pointing inside the copy (the same relative path
//     when it was inside the model folder, else the copy's output/), so a
//     run of the copy never writes into the original's outputs;
//   - created_with in the copy's model file set to this version.
//
// The files that the model names outside its folder are not copied; they
// are listed in the answer. On a failure part-way, what was written is
// removed (modelWriter.undo).
func (s *Server) copyModel(proj, dst string, existed bool) (makeModelResp, error) {
	files := s.files()
	src := modelFolder(proj)
	skip, configDirs, results := s.runHistory(proj)
	w := &modelWriter{files: files, root: dst}
	outside := map[string]bool{}
	required := map[string]bool{proj: true}
	stack := map[string]bool{}
	var walk func(dir string, throughLink bool) (bool, error)
	// walk copies dir's tree; kept reports whether anything of it was
	// copied (or it was an empty folder to begin with).
	walk = func(dir string, throughLink bool) (bool, error) {
		canonical := dir
		if throughLink {
			if real, err := filepath.EvalSymlinks(dir); err == nil {
				canonical = real
			}
		}
		if stack[canonical] {
			return false, nil // a directory link back to an ancestor
		}
		stack[canonical] = true
		defer delete(stack, canonical)
		des, err := files.ReadDir(dir)
		if err != nil {
			return false, err
		}
		target := filepath.Join(dst, mustRel(src, dir))
		if len(des) == 0 {
			return true, w.mkdir(target)
		}
		kept := false
		for _, de := range des {
			p := filepath.Join(dir, de.Name())
			if skip[p] || historyName(de.Name()) {
				continue
			}
			fi, err := files.Stat(p)
			if err != nil {
				return false, err
			}
			linked := throughLink || de.Type()&fs.ModeSymlink != 0
			if linked && de.Type()&fs.ModeSymlink != 0 {
				// A linked directory or file can have an ordinary name,
				// even though its target is part of a close's owned tree.
				if real, err := filepath.EvalSymlinks(p); err == nil && inCloseHistory(files, real) {
					if fi.IsDir() {
						skip[p] = true
					} else {
						results[p] = true
					}
					continue
				}
			}
			if fi.IsDir() {
				if !configDirs[p] && files.Exists(filepath.Join(p, "period.yaml")) {
					continue
				}
				k, err := walk(p, linked)
				if err != nil {
					return false, err
				}
				kept = kept || k
				continue
			}
			if results[p] || linked && linkedResultFile(files, p) {
				results[p] = true
				continue
			}
			to := filepath.Join(dst, mustRel(src, p))
			if !isYAML(p) {
				// Any other file is copied as it is, streamed (CL3 item 5):
				// a large in-force file is never held whole in memory.
				if err := w.copy(to, p); err != nil {
					return false, err
				}
				kept = true
				continue
			}
			raw, err := files.Read(p)
			if err != nil {
				return false, err
			}
			raw = s.copiedYAML(p, to, src, dst, raw, outside, required)
			if p == proj {
				raw = []byte(replaceTopKey(string(raw), "created_with", strconv.Quote(s.version)))
			}
			if _, ok := readRunFileWith(files, p); ok {
				err = s.copyRunFile(w, to, raw)
			} else {
				err = w.write(to, raw)
			}
			if err != nil {
				return false, err
			}
			kept = true
		}
		return kept, nil
	}
	if !skip[src] {
		if _, err := walk(src, false); err != nil {
			w.undo()
			return makeModelResp{}, fmt.Errorf("The model could not be copied to %s: %v", dst, err)
		}
	}
	resp := makeModelResp{Projection: filepath.Join(dst, mustRel(src, proj)), Outside: []string{}}
	for _, p := range slices.Sorted(maps.Keys(required)) {
		if results[p] {
			w.undo()
			return makeModelResp{}, fmt.Errorf("The model could not be copied to %s. It uses a previous result as an input (%s), and results are not copied.", dst, mustRel(src, p))
		}
		if !files.Exists(filepath.Join(dst, mustRel(src, p))) {
			w.undo()
			for d := filepath.Dir(p); d == src || inside(src, d); d = filepath.Dir(d) {
				if skip[d] {
					return makeModelResp{}, fmt.Errorf("The model could not be copied to %s. It uses a file from a previous run (%s), and run history is not copied.", dst, mustRel(src, p))
				}
				if d == src {
					break
				}
			}
			return makeModelResp{}, fmt.Errorf("The model could not be copied to %s. The copy is missing %s.", dst, mustRel(src, p))
		}
	}
	for _, p := range slices.Sorted(maps.Keys(outside)) {
		resp.Outside = append(resp.Outside, p)
	}
	return resp, nil
}

// copyRunFile writes a copied run file in a new model's folder: Save
// model as is one of P12's creators of a run file (TestRunFileCreators).
func (s *Server) copyRunFile(w *modelWriter, path string, text []byte) error {
	if err := s.mayWriteRunFile(path, true); err != nil {
		return err
	}
	return w.write(path, text)
}

// mustRel is p relative to base (p is under base).
func mustRel(base, p string) string {
	r, err := filepath.Rel(base, p)
	if err != nil {
		return filepath.Base(p)
	}
	return r
}

// isYAML reports whether a file is YAML by its name.
func isYAML(p string) bool {
	e := strings.ToLower(filepath.Ext(p))
	return e == ".yaml" || e == ".yml"
}

// historyName reports a name that is run history wherever it is: the
// Parquet cache, a file a run is writing, the Mac's folder notes.
func historyName(n string) bool {
	return n == ".actuarigo-cache" || strings.HasSuffix(n, ".tmp") || n == ".DS_Store"
}

// runHistory finds storage and legacy output-only folders, and protects
// folders holding configuration or local inputs from wholesale exclusion.
func (s *Server) runHistory(proj string) (skip, configDirs, results map[string]bool) {
	files := s.files()
	src := modelFolder(proj)
	skip = map[string]bool{filepath.Clean(reporting.DefaultStore(proj)): true}
	outputs := map[string]bool{}
	results = map[string]bool{}
	resultDirs := map[string]bool{}
	configDirs = map[string]bool{src: true}
	keepConfig := func(p string) {
		for dir := filepath.Dir(p); inside(src, dir) && !configDirs[dir]; dir = filepath.Dir(dir) {
			configDirs[dir] = true
		}
	}
	keepConfig(proj)
	var each func(dir string)
	each = func(dir string) {
		if isCloseHistory(files, dir) {
			skip[dir] = true
			return
		}
		des, err := files.ReadDir(dir)
		if err != nil {
			return
		}
		for _, de := range des {
			p := filepath.Join(dir, de.Name())
			if de.IsDir() {
				if de.Type()&fs.ModeSymlink == 0 {
					if isCloseHistory(files, p) {
						skip[p] = true
					} else if !historyName(de.Name()) {
						each(p)
					}
				}
				continue
			}
			if projectionResultFile(files, p) {
				results[p] = true
				for d := dir; inside(src, d) && !resultDirs[d]; d = filepath.Dir(d) {
					resultDirs[d] = true
				}
				continue
			}
			if !isYAML(p) || historyName(de.Name()) {
				continue
			}
			rf, isRun := readRunFileWith(files, p)
			if isRun {
				keepConfig(p)
				opt := rf.Options(p)
				if rf.Out != "" {
					if o, err := filepath.Abs(opt.Out); err == nil {
						outputs[o] = true
					}
				}
			}
			raw, err := files.Read(p)
			if err != nil {
				continue
			}
			doc, err := yamlx.ParseText(raw, p)
			if err != nil {
				continue
			}
			visitModelYAML(doc, isRun, func(n *yamlx.Node, isOut bool) {
				if !isOut {
					if path := modelInput(files, src, dir, n.Str); path != "" {
						keepConfig(path)
					}
				}
			})
		}
	}
	each(src)
	if st, err := projection.LoadSettings(proj); err == nil {
		for _, v := range st.Reporting {
			if o, _, err := reporting.ReadSetup(v.File, v.Name); err == nil && o.Periods != "" {
				skip[filepath.Clean(o.Periods)] = true
			}
		}
	}
	for dir := range outputs {
		if !configDirs[dir] && !resultDirs[dir] {
			skip[dir] = true // legacy output-only folder with no run record
		}
	}
	return skip, configDirs, results
}

// modelInput conservatively treats a scalar naming an existing local
// file as an input. A file's name alone cannot distinguish it from history.
func modelInput(files Files, src, dir, value string) string {
	v := strings.TrimSpace(value)
	if v == "" || v == "none" || strings.ContainsAny(v, "\n\r") || strings.Contains(v, "://") {
		return ""
	}
	p := yamlx.Resolve(dir, v)
	if !inside(src, p) {
		return ""
	}
	if fi, err := files.Stat(p); err == nil && !fi.IsDir() {
		return p
	}
	return ""
}

// modelLink is one link a copied YAML file holds that must change: the
// string node and its new value.
type modelLink struct {
	n   *yamlx.Node
	val string
}

// copiedYAML is the text of the YAML file from (in the model folder src)
// copied to to (in the copy dst): its links rewritten as copyModel says,
// on their own lines so that its comments and layout are kept (the whole
// file as canonical YAML when a link cannot be found on its line). The
// files it names outside src are added to outside. A file that does not
// parse is copied as it is.
func (s *Server) copiedYAML(from, to, src, dst string, raw []byte, outside, required map[string]bool) []byte {
	doc, err := yamlx.ParseText(raw, from)
	if err != nil {
		return raw
	}
	_, isRun := readRunFileWith(s.files(), from)
	var links []modelLink
	dir := filepath.Dir(from)
	actualSrc, _ := filepath.EvalSymlinks(src)
	visitModelYAML(doc, isRun, func(n *yamlx.Node, isOut bool) {
		if isOut {
			if nv, ok := copiedOut(dir, filepath.Dir(to), src, dst, n.Str); ok {
				links = append(links, modelLink{n, nv})
			}
			return
		}
		if p := modelInput(s.files(), src, dir, n.Str); p != "" {
			// A link to an external result is not itself a copied input.
			// Keep that link working even if the old path used a local alias.
			if real, err := filepath.EvalSymlinks(p); err == nil && actualSrc != "" && real != p &&
				!inside(actualSrc, real) && (projectionResultFile(s.files(), real) || inCloseHistory(s.files(), filepath.Dir(real))) {
				outside[real] = true
				links = append(links, modelLink{n, real})
				return
			}
			required[p] = true
		}
		if nv, out, ok := s.copiedLink(dir, src, dst, n.Str); ok {
			if out != "" {
				outside[out] = true
			}
			if nv != n.Str {
				links = append(links, modelLink{n, nv})
			}
		}
	})
	if len(links) == 0 {
		return raw
	}
	lines := strings.Split(string(raw), "\n")
	inPlace := true
	for _, l := range links {
		if l.n.Line < 1 || l.n.Line > len(lines) || !replaceOnLine(&lines[l.n.Line-1], l.n.Str, l.val) {
			inPlace = false
			break
		}
	}
	if inPlace {
		return []byte(strings.Join(lines, "\n"))
	}
	for _, l := range links {
		l.n.Str = l.val
	}
	text, _ := doc.Canonical()
	return text
}

// visitModelYAML visits strings and identifies a run's output destination
// separately from possible input files.
func visitModelYAML(doc *yamlx.Node, isRun bool, use func(*yamlx.Node, bool)) {
	var visit func(n *yamlx.Node, top bool)
	visit = func(n *yamlx.Node, top bool) {
		if n == nil {
			return
		}
		switch n.Kind {
		case yamlx.MapNode:
			for i, k := range n.Keys {
				v := n.Values[i]
				if top && isRun && k == "out" && v != nil && v.IsStr {
					use(v, true)
					continue
				}
				visit(v, false)
			}
		case yamlx.SeqNode:
			for _, it := range n.Items {
				visit(it, false)
			}
		case yamlx.ScalarNode:
			if !n.IsStr {
				return
			}
			use(n, false)
		}
	}
	visit(doc, true)
}

// copiedLink says what a string value v of a file in dir (in the model
// folder src) becomes in the copy dst, when it is a link (ok): a relative
// path to an existing file outside src is written absolute (out: that
// file); an absolute one outside src is left (out: it, when it exists);
// an absolute one inside src is moved to the copy's file; a relative one
// inside src is left as written. A value that names nothing on the disk
// is not a link.
func (s *Server) copiedLink(dir, src, dst, v string) (nv, out string, ok bool) {
	t := strings.TrimSpace(v)
	if t == "" || strings.ContainsAny(t, "\n\r") || strings.Contains(t, "://") {
		return "", "", false
	}
	if filepath.IsAbs(t) {
		p := filepath.Clean(t)
		if p == src || inside(src, p) {
			return filepath.Join(dst, mustRel(src, p)), "", true
		}
		if s.files().Exists(p) {
			return v, p, true
		}
		return "", "", false
	}
	if !slices.Contains(strings.Split(strings.ReplaceAll(t, `\`, "/"), "/"), "..") {
		return "", "", false // a relative value without .. stays in its own folder
	}
	p := yamlx.Resolve(dir, t)
	if p == src || inside(src, p) || !s.files().Exists(p) {
		return "", "", false
	}
	return p, p, true
}

// copiedOut is a run file's out (in dir, the run file's folder in src)
// for its copy (in toDir): an output folder inside src keeps its place in
// the copy (a relative one as written, an absolute one moved to the
// copy's); one outside src becomes the copy's own output/, so a run of the
// copy never writes into the original's outputs. Blank stays blank.
func copiedOut(dir, toDir, src, dst, v string) (string, bool) {
	t := strings.TrimSpace(v)
	if t == "" {
		return "", false
	}
	p := yamlx.Resolve(dir, t)
	if p == src || inside(src, p) {
		if filepath.IsAbs(t) {
			return filepath.Join(dst, mustRel(src, p)), true
		}
		return "", false
	}
	return filepath.ToSlash(relTo(toDir, filepath.Join(dst, "output"))), true
}

// replaceOnLine replaces the scalar old on a YAML line (after its key, as
// written: plain, single or double quoted) with new, quoted as YAML needs;
// false when it is not found there.
func replaceOnLine(line *string, old, new string) bool {
	start := 0
	if i := strings.Index(*line, ": "); i >= 0 {
		start = i + 2
	} else if j := strings.Index(*line, "- "); j >= 0 {
		start = j + 2
	}
	rest := (*line)[start:]
	for _, form := range []string{`"` + old + `"`, "'" + old + "'", yamlString(old), old} {
		if i := strings.Index(rest, form); i >= 0 {
			*line = (*line)[:start] + rest[:i] + yamlString(new) + rest[i+len(form):]
			return true
		}
	}
	return false
}
