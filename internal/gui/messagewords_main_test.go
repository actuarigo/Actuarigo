package gui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/projection"
)

// mainWordsFile holds what the message words gave on main for every message
// TestMessagesAsOnMain reads (recorded in a worktree of main with
// MESSAGES_AS_ON_MAIN_RECORD=<file>).
const mainWordsFile = "../../testdata/gui_messages/main_words.json"

// mainWords is one message as the page's words give it: uiMessages' texts
// and titles of the error, uiText's of its text, and messageWordsOf's.
type mainWords struct {
	Messages []string `json:"messages"`
	Titles   []string `json:"titles"`
	Text     string   `json:"text"`
	Words    string   `json:"words"`
}

// Messages that are not a holdings format's read byte for byte as on main
// (walk finding 97's holdings words are confined to holdings formats): the
// guard fixtures' errors, two path phrasings, and an in-force format with a
// table that cannot be found beside another broken field.
func TestMessagesAsOnMain(t *testing.T) {
	type one struct {
		name string
		err  error
	}
	var cases []one
	for _, c := range guardErrors(t) {
		if c.err != nil {
			cases = append(cases, one{c.name, c.err})
		}
	}
	for _, s := range []string{"the path /opt/a /opt/b is odd", "config/a.yaml and/or config/b.yaml: x", "read dir/a.csv dir/b.csv failed"} {
		cases = append(cases, one{s, errors.New(s)})
	}
	dir := t.TempDir()
	raw, err := os.ReadFile(filepath.Join(guardDir, "inforce_layout.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Replace(string(raw), "  face:          {column: face}", "  face:          {from_table: nope.csv}\n  plan_code: [{plan: A, value: B}]", 1)
	os.WriteFile(filepath.Join(dir, "inforce_layout.yaml"), []byte(text), 0o644)
	if l, err := projection.LoadInforceLayout(filepath.Join(dir, "inforce_layout.yaml")); err != nil {
		cases = append(cases, one{"an in-force format: a table that cannot be found and a field reading itself", err})
	} else if _, err := projection.NewInforceReader(strings.NewReader("id,sex,issue_age,issue_date,face,policy_count,premium_mode,prem\n"), l); err != nil {
		cases = append(cases, one{"an in-force format: a table that cannot be found and a field reading itself", err})
	} else {
		t.Fatal("the in-force format loaded")
	}
	repo, _ := filepath.Abs("../..")
	norm := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, dir, "<tmp>"), repo, "<repo>") }
	got := map[string]mainWords{}
	for _, c := range cases {
		var w mainWords
		for _, m := range uiMessages(c.err) {
			w.Messages = append(w.Messages, norm(m.Text))
			w.Titles = append(w.Titles, norm(m.Title))
		}
		w.Text = norm(uiText(c.err.Error()).Text)
		words, _ := messageWordsOf(c.err.Error(), func(string, keyPlace) {}, true)
		w.Words = norm(words)
		got[c.name] = w
	}
	if rec := os.Getenv("MESSAGES_AS_ON_MAIN_RECORD"); rec != "" {
		out, _ := json.MarshalIndent(got, "", "  ")
		if err := os.WriteFile(rec, append(out, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	body, err := os.ReadFile(mainWordsFile)
	if err != nil {
		t.Fatal(err)
	}
	var want map[string]mainWords
	if err := json.Unmarshal(body, &want); err != nil {
		t.Fatal(err)
	}
	for name, w := range want {
		g, ok := got[name]
		if !ok {
			t.Errorf("%s: no longer read", name)
			continue
		}
		gj, _ := json.Marshal(g)
		wj, _ := json.Marshal(w)
		if string(gj) != string(wj) {
			t.Errorf("%s:\n got  %s\n main %s", name, gj, wj)
		}
	}
	if len(got) != len(want) {
		t.Errorf("%d messages read, %d recorded on main", len(got), len(want))
	}
}
