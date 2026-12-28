package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/backslash"
	"github.com/actuarigo/actuarigo/internal/upgrade"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// withBackslashes writes each relative path in the YAML files under dir
// that keep takes with \, as a model saved on Windows by 0.3.0 can hold
// (ACT-386); it answers how many it changed.
func withBackslashes(t *testing.T, dir string, keep func(file string) bool) int {
	t.Helper()
	n, err := backslash.Rewrite(dir, backslash.Options{Keep: keep})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// The Tables page, each table's Used by, Home and the valuations' pages are the same whether the model's
// files name its tables with / or \, and when some use one and some the
// other: one file, listed once, with every place that reads it.
func TestBackslashPathsAreOneFile(t *testing.T) {
	s, model := packagedStarter(t)
	config := filepath.Join(model, "config")
	vbt := filepath.Join(model, "tables", "USA_Mortality", "2015_vbt_anb.csv")
	read := func(all bool) string {
		s := &Server{configDir: s.configDir, homeDir: s.homeDir}
		s.OpenModel(filepath.Join(config, "projection.yaml"))
		page := browse(t, s, url.Values{})
		listed := 0
		for _, x := range browserPlaceOf(t, page, "model").Tables {
			if filepath.Base(x.Path) == filepath.Base(vbt) {
				listed++
			}
		}
		uses := s.tableUsersOf(vbt)
		if listed != 1 || len(uses) < 2 {
			t.Errorf("%s listed %d times, used by %+v", filepath.Base(vbt), listed, uses)
		}
		pages := map[string]any{"tables": page, "uses": uses, "all uses": s.tableUses(func(string) bool { return true })}
		names := []string{"us_stat", "bermuda_ebs", "ifrs17"}
		if all {
			pages["home"] = s.home()
		} else {
			names = nil
		}
		for _, name := range names {
			var v any
			serve(t, s.valuationHandle(s.getValuation), "GET", "/api/valuation?name="+name, nil, &v)
			pages[name] = v
		}
		out, err := json.MarshalIndent(pages, "", " ")
		if err != nil {
			t.Fatal(err)
		}
		// A page's field holds the path as its file writes it.
		return strings.ReplaceAll(string(out), `\\`, "/")
	}
	some := 0
	for i, step := range []struct {
		what string
		want string
		keep func(string) bool
	}{
		{"one product with \\", read(false), func(p string) bool { return filepath.Base(p) == "whole_life.yaml" }},
		{"every file with \\", read(true), func(string) bool { return true }},
	} {
		n := withBackslashes(t, config, step.keep)
		if n == 0 {
			t.Fatalf("%s: nothing changed", step.what)
		}
		some += n
		if got, want := read(i == 1), step.want; got != want {
			g, w := strings.Split(got, "\n"), strings.Split(want, "\n")
			for i := range g {
				if i >= len(w) || g[i] != w[i] {
					t.Errorf("%s: line %d: %s\nwant %s", step.what, i, g[i], w[min(i, len(w)-1)])
					break
				}
			}
		}
	}
	if some < 80 {
		t.Errorf("only %d paths written with \\", some)
	}
}

// A page opened and saved with no edit leaves a file holding \ paths as it
// was, for every kind of document in the starter model.
func TestBackslashPathsUntouchedSave(t *testing.T) {
	s, model := packagedStarter(t)
	config := filepath.Join(model, "config")
	withBackslashes(t, config, func(string) bool { return true })
	saved := map[docKind]int{}
	filepath.WalkDir(config, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !isYAML(p) {
			return err
		}
		k, _ := upgrade.KindOfFile(p)
		kind := tb4DocKind(k)
		before, _ := os.ReadFile(p)
		if kind == "" || !bytes.Contains(before, []byte(`\`)) {
			return nil
		}
		doc, ok := tb4GetDoc(s, kind, p)
		if !ok {
			t.Errorf("%s does not open: %s", rel(config, p), doc.Path)
			return nil
		}
		if out := apiSaveDoc(t, s, reqFrom(doc, "")); out["saved"] != true {
			t.Errorf("%s is not saved: %v", rel(config, p), out["errors"])
			return nil
		}
		if v, _ := yamlx.Version(before); v < yamlx.FormatVersion && slices.Contains(versionedKinds, kind) {
			before, _, _ = upgrade.Text(before, string(kind)) // as every save does
		}
		if after, _ := os.ReadFile(p); !bytes.Equal(before, after) {
			t.Errorf("%s changed: %s", rel(config, p), firstDiff(before, after))
		}
		saved[kind]++
		return nil
	})
	if saved[docLiability] < 5 || saved[docProjection] == 0 {
		t.Errorf("saved %v", saved)
	}
}

// A page joins a saved path to its folder as text, so it asks for
// /m/sub\t.csv: the server answers with /m/sub/t.csv, in a query and in a
// body, unless a file has the name as sent.
func TestPagePathBackslash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`\ separates folders on Windows: nothing to read twice`)
	}
	s, dir := emptyModelServer(t)
	table := filepath.Join(dir, "sub", "t.csv")
	if err := os.MkdirAll(filepath.Dir(table), 0o755); err != nil {
		t.Fatal(err)
	}
	put := func(p string) {
		if err := os.WriteFile(p, []byte("policy_year,rate\n1,0.02\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	put(table)
	s.mux = http.NewServeMux()
	s.routes()
	asked := dir + `/sub\t.csv`
	grid := func() tableGrid {
		var g tableGrid
		rec := s.call("GET", "/api/table/grid?"+url.Values{"path": {asked}}.Encode(), nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &g); err != nil {
			t.Fatalf("%v: %s", err, rec.Body.String())
		}
		return g
	}
	if g := grid(); g.Error != "" || g.Path != table || len(g.Rows) != 1 {
		t.Errorf("asked for %s: %+v", asked, g)
	}
	if got := pagePath(asked); got != table {
		t.Errorf("a body's path reads %s", got)
	}
	for _, as := range []string{dir + `/sub\missing.csv`, `C:\m\t.csv`, `sub\t.csv`, table} {
		if got := pagePath(as); got != as {
			t.Errorf("%s was changed to %s", as, got)
		}
	}
	put(asked)
	if g := grid(); g.Path != asked {
		t.Errorf("a file of that very name exists, read %s", g.Path)
	}
}

// Save model as: a table outside the model named with \ is written whole in
// the copy, as one named with / is.
func TestCopiedLinkBackslash(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "model")
	for _, p := range []string{filepath.Join(src, "config", "x"), filepath.Join(root, "shared")} {
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	table := filepath.Join(root, "shared", "t.csv")
	if err := os.WriteFile(table, []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(src, "config")
	var got []string
	for _, v := range []string{"../../shared/t.csv", `..\..\shared\t.csv`} {
		nv, out, ok := (&Server{}).copiedLink(dir, src, filepath.Join(root, "copy"), v)
		if !ok || out != table {
			t.Errorf("%s: %q, %q, %v", v, nv, out, ok)
		}
		got = append(got, nv)
	}
	if !slices.Equal(got, []string{table, table}) || yamlx.Resolve(dir, got[1]) != table {
		t.Errorf("written %q", got)
	}
}

// Duplicate product on a product whose file is named with \: the copy is
// written beside that file, keeping its text, and its line names it there.
func TestDuplicateProductBackslash(t *testing.T) {
	s, model := packagedStarter(t)
	config := filepath.Join(model, "config")
	withBackslashes(t, config, func(string) bool { return true })
	if r := changeProd(t, s, productsReq{Action: "duplicate", From: "us_wl", Name: "wl2", How: "copy"}); r["ok"] != true {
		t.Fatalf("duplicate: %v", r)
	}
	copied := filepath.Join(config, "assumptions", "liability_assumptions_wl2.yaml")
	if got, want := read(t, copied), read(t, filepath.Join(config, "assumptions", "whole_life.yaml")); got != want {
		t.Errorf("the copy's text changed: %s", firstDiff([]byte(want), []byte(got)))
	}
	if !strings.Contains(read(t, filepath.Join(config, "projection.yaml")), "assumptions/liability_assumptions_wl2.yaml") {
		t.Error("the new line does not name the copy")
	}
}

// Every path a request carries is read so, not its path= alone: the query
// keys, a body's fields by any name, in a list and in a list's items, and a
// body a handler reads itself; a document's values and a layout's own
// from_table stay as the page sent them.
func TestRequestPathsBackslash(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip(`\ separates folders on Windows: nothing to read twice`)
	}
	s, model := packagedStarter(t)
	s.mux = http.NewServeMux()
	s.routes()
	config := filepath.Join(model, "config")
	file := filepath.Join(config, "inforce", "us_term.csv")
	layout := filepath.Join(config, "inforce", "term_layout.yaml")
	sent := func(p string) string { return config + "/" + strings.ReplaceAll(rel(config, p), "/", `\`) }
	summary := func(inforce, layout string) string {
		return s.call("GET", "/api/inforce/summary?"+url.Values{"inforce": {inforce}, "layout": {layout}}.Encode(), nil).Body.String()
	}
	want, got := summary(file, layout), summary(sent(file), sent(layout))
	if !strings.Contains(want, `"records":`) || strings.Contains(want, "cannot be") {
		t.Fatalf("the in-force summary: %.300s", want)
	}
	if got != want {
		t.Errorf("the summary of %s: %.300s\nwant %.300s", sent(file), got, want)
	}
	if body := s.call("GET", "/api/browse?"+url.Values{"dir": {config + `/formats\assets`}, "exact": {"1"}}.Encode(), nil).Body.String(); strings.Contains(body, "does not exist") {
		t.Errorf("browse: %.300s", body)
	}
	var opened openModelResp
	rec := s.call("POST", "/api/models/open", map[string]any{"path": model + `/config\projection.yaml`, "dry": true})
	if err := json.Unmarshal(rec.Body.Bytes(), &opened); err != nil || opened.NotModel || opened.Model == nil {
		t.Errorf("open: %s", rec.Body.String())
	}
	read := func(v any, body map[string]any) {
		t.Helper()
		raw, _ := json.Marshal(body)
		if err := readJSON(&http.Request{Body: io.NopCloser(bytes.NewReader(raw))}, v); err != nil {
			t.Fatal(err)
		}
	}
	var checked reinsCheckReq
	read(&checked, map[string]any{"files": []any{map[string]any{"path": sent(file), "values": map[string]any{"table": sent(file)}}}})
	if checked.Files[0].Path != file || checked.Files[0].Values["table"] != sent(file) {
		t.Errorf("a list item's path and its document's value: %+v", checked.Files)
	}
	var added tablesAddReq
	read(&added, map[string]any{"files": []string{sent(file), sent(layout)}, "folder": `a\b`})
	if !slices.Equal(added.Files, []string{file, layout}) || added.Folder != `a\b` {
		t.Errorf("a list of paths: %+v", added)
	}
	var doc docReq
	read(&doc, map[string]any{"kind": "liability", "path": sent(file), "extends": sent(layout), "values": map[string]any{"mortality": map[string]any{"table": sent(file)}}})
	if doc.Path != file || doc.Extends != layout || !strings.Contains(fmt.Sprint(doc.Values), `\`) {
		t.Errorf("a document's paths and values: %q %q %v", doc.Path, doc.Extends, doc.Values)
	}
	table := `sub\t.csv`
	var saved saveLayoutReq
	read(&saved, map[string]any{"path": sent(layout), "sample": sent(file), "layout": map[string]any{"fields": map[string]any{"plan_code": map[string]any{"from_table": table}}}})
	if saved.Path != layout || saved.Sample != file || *saved.Layout.Fields["plan_code"].FromTable != table {
		t.Errorf("a layout's paths and its own table: %+v", saved)
	}
	// A folder whose own name holds a \ keeps it.
	odd := filepath.Join(t.TempDir(), `odd\name`, "sub", "t.csv")
	if err := os.MkdirAll(filepath.Dir(odd), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(odd, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := pagePath(filepath.Dir(filepath.Dir(odd)) + `/sub\t.csv`); got != odd {
		t.Errorf("under a folder named with \\: %s, want %s", got, odd)
	}
}
