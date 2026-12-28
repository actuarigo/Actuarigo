package gui

import (
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/actuarigo/actuarigo/assumptions"
	"github.com/actuarigo/actuarigo/internal/runner"
	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// A product sensitivity changes items of named lists by name
// (list_changes.go). When a save renames or removes an item the sensitivity
// changes, the save carries the rename into the sensitivity, or drops its
// change to the removed item, so the sensitivity still runs and still means
// what the user chose. Only the run's sensitivities over the saved file are
// read.
type listFollower struct {
	name, path, base string
	names            map[string][]string // the base's item names before the save, by list
}

// changedByName are the lists a file changes by name, with their entries
// and how it gives them.
func changedByName(doc *yamlx.Node) map[string]listChanges {
	out := map[string]listChanges{}
	for _, key := range assumptions.NamedLists {
		for _, how := range []string{yamlx.ChangeByName, yamlx.ReplaceByName} {
			if n := doc.At(key).Get(how); n != nil && n.Kind == yamlx.SeqNode && len(n.Items) > 0 {
				out[key] = listChanges{how: how, entries: n.Items}
			}
		}
	}
	return out
}

// listFollowers are the run's product sensitivities that change items by
// name over path (directly or through their bases), with the names their
// bases give before path is saved.
func (s *Server) listFollowers(path string) []listFollower {
	_, ctx, err := s.sensContext()
	if err != nil || ctx.Path == "" {
		return nil
	}
	list, err := runner.LoadSensitivities(ctx.Path)
	if err != nil {
		return nil
	}
	files := s.files()
	var out []listFollower
	for _, x := range list {
		for _, line := range x.LineOrder {
			f := x.Lines[line]
			if f == "" || yamlx.SamePath(files.Stat, f, path) || slices.ContainsFunc(out, func(o listFollower) bool { return yamlx.SamePath(files.Stat, o.path, f) }) {
				continue
			}
			chain := s.inputExtendsChain(f)
			if len(chain) < 2 || !slices.ContainsFunc(chain[1:], func(c string) bool { return yamlx.SamePath(files.Stat, c, path) }) {
				continue
			}
			lists := changedByName(s.fileNode(f))
			if len(lists) == 0 {
				continue
			}
			names, ok := listNamesOf(chain[1])
			if !ok {
				continue
			}
			out = append(out, listFollower{x.Name, f, chain[1], names})
		}
	}
	return out
}

// listNamesOf are the names of the items of a file's lists, through its
// bases.
func listNamesOf(path string) (map[string][]string, bool) {
	doc, _, _, err := yamlx.LoadMergedWith(path, assumptions.Options(nil))
	if err != nil {
		return nil, false
	}
	out := map[string][]string{}
	for _, key := range assumptions.NamedLists {
		if list := doc.At(key); list != nil && list.Kind == yamlx.SeqNode {
			for _, it := range list.Items {
				out[key] = append(out[key], nodeText(it.Get("name")))
			}
		}
	}
	return out, true
}

// itemRenames reads a rename where a name changed in place and neither
// the old nor the new name is anywhere else; any other name gone is a
// removal.
func itemRenames(before, after []string) (renamed map[string]string, removed map[string]bool) {
	renamed, removed = map[string]string{}, map[string]bool{}
	if len(before) == len(after) {
		for i, old := range before {
			if now := after[i]; now != old && old != "" && now != "" && !slices.Contains(after, old) && !slices.Contains(before, now) {
				renamed[old] = now
			}
		}
	}
	for _, old := range before {
		if _, ok := renamed[old]; !ok && old != "" && !slices.Contains(after, old) {
			removed[old] = true
		}
	}
	return renamed, removed
}

// followItemNames updates each follower whose base's names the save
// changed: the sentences say what changed, in the page's words.
func (s *Server) followItemNames(followers []listFollower) ([]string, error) {
	var notes []string
	var errs []error
	for _, fl := range followers {
		after, ok := listNamesOf(fl.base)
		if !ok {
			continue
		}
		raw, ok, err := readDoc(s.files(), fl.path)
		if err != nil || !ok {
			continue
		}
		lists := changedByName(s.fileNode(fl.path))
		changed := map[string]bool{}
		var said []string
		for _, key := range assumptions.NamedLists {
			c, ok := lists[key]
			renamed, removed := itemRenames(fl.names[key], after[key])
			if !ok || len(renamed) == 0 && len(removed) == 0 {
				continue
			}
			var kept []*yamlx.Node
			for _, e := range c.entries {
				n := e.Get("name")
				name := nodeText(n)
				if now, ok := renamed[name]; ok {
					n.IsStr, n.Str = true, now
					said, changed[key] = append(said, fmt.Sprintf("Sensitivity %s now changes %s (renamed from %s).", fl.name, now, name)), true
				} else if removed[name] {
					said, changed[key] = append(said, fmt.Sprintf("Sensitivity %s no longer changes %s, which this save removed.", fl.name, name)), true
					continue
				}
				kept = append(kept, e)
			}
			c.entries = kept
			lists[key] = c
		}
		if len(changed) == 0 {
			continue
		}
		if err := s.writeLists(fl.path, raw, lists, changed); err != nil {
			errs = append(errs, err)
			continue
		}
		notes = append(notes, said...)
	}
	return notes, errors.Join(errs...)
}

// writeLists writes a sensitivity's changed lists into its text (raw); one
// with no change left leaves the file.
func (s *Server) writeLists(path string, raw []byte, lists map[string]listChanges, changed map[string]bool) error {
	text, err := patchFields(raw, assumptions.NamedLists, changed, func(k, ind string) (string, error) {
		return lists[k].render(ind), nil
	}, func(k string) bool { return len(lists[k].entries) == 0 })
	if err == nil {
		err = s.files().Write(path, text)
	}
	if err == nil {
		s.wrote(path, text)
	}
	return err
}

// lostItem is a change in a sensitivity's file with no single item of the
// product to change: the item was renamed or removed outside the app. The
// page offers to give it another item (To) or to drop it.
type lostItem struct {
	Text  string   `json:"text"`
	Noun  string   `json:"noun"`
	Key   string   `json:"key"`
	Name  string   `json:"name"`
	Item  int      `json:"item"`  // its place among the list's changes
	Names []string `json:"names"` // the product's items no other change is for
}

// lostItemIn is the first such change of a file, nil for none.
func (s *Server) lostItemIn(path string) (*lostItem, map[string]listChanges) {
	chain := s.inputExtendsChain(path)
	if len(chain) < 2 {
		return nil, nil
	}
	names, ok := listNamesOf(chain[1])
	if !ok {
		return nil, nil
	}
	lists := changedByName(s.fileNode(path))
	for _, key := range assumptions.NamedLists {
		c, ok := lists[key]
		if !ok {
			continue
		}
		var taken []string
		for _, e := range c.entries {
			taken = append(taken, nodeText(e.Get("name")))
		}
		for i, name := range taken {
			reason := ""
			switch n := count(names[key], name); {
			case strings.TrimSpace(name) == "" || slices.Index(taken, name) < i:
				reason = "needs a nonempty, unique name"
			case n == 0:
				reason = "has no matching base item"
			case n > 1:
				reason = "matches multiple base items"
			default:
				continue
			}
			_, noun := listNoun(key)
			lost := &lostItem{Text: namedItemWords(&yamlx.NamedItemError{Key: key, Name: name, Reason: reason}), Noun: noun, Key: key, Name: name, Item: i, Names: []string{}}
			for _, n := range names[key] {
				if n != "" && !slices.Contains(taken, n) && count(names[key], n) == 1 {
					lost.Names = append(lost.Names, n)
				}
			}
			return lost, lists
		}
	}
	return nil, nil
}

func count(list []string, x string) (n int) {
	for _, y := range list {
		if y == x {
			n++
		}
	}
	return n
}

// lostItemOf answers GET /api/sensitivities/lost-item: {lost}, null when
// every change has its item.
func (s *Server) lostItemOf(r *http.Request) (any, error) {
	path := r.URL.Query().Get("path")
	if !s.sensitivityOverride(path) {
		return map[string]any{"lost": nil}, nil
	}
	lost, _ := s.lostItemIn(path)
	return map[string]any{"lost": lost}, nil
}

type lostItemReq struct {
	Path string `json:"path" path:"file"`
	Key  string `json:"key"`
	Name string `json:"name"`
	Item int    `json:"item"`
	To   string `json:"to"` // the item it is to change; blank drops the change
}

// repairLostItem answers POST /api/sensitivities/lost-item: the change is
// for the item To, or is dropped; only the sensitivity's file is written.
func (s *Server) repairLostItem(r *http.Request) (any, error) {
	req, err := decode[lostItemReq](r)
	if err != nil {
		return nil, err
	}
	if !s.sensitivityOverride(req.Path) {
		return failed(errors.New("This is not one of the run's sensitivities.")), nil
	}
	lost, lists := s.lostItemIn(req.Path)
	if lost == nil || lost.Key != req.Key || lost.Name != req.Name || lost.Item != req.Item || req.To != "" && !slices.Contains(lost.Names, req.To) {
		return failed(errors.New("The product or this sensitivity changed since this page opened. Open the page again.")), nil
	}
	c := lists[req.Key]
	if req.To == "" {
		c.entries = slices.Delete(slices.Clone(c.entries), req.Item, req.Item+1)
	} else if n := c.entries[req.Item].Get("name"); n != nil {
		n.IsStr, n.Str, n.Kind = true, req.To, yamlx.ScalarNode
	} else {
		return failed(errors.New("This change has no name to replace. Drop it, or edit the sensitivity as text.")), nil
	}
	lists[req.Key] = c
	raw, ok, err := readDoc(s.files(), req.Path)
	if err != nil || !ok {
		return failed(errors.Join(err, errors.New("The sensitivity's file cannot be read."))), nil
	}
	if err := s.writeLists(req.Path, raw, lists, map[string]bool{req.Key: true}); err != nil {
		return failed(err), nil
	}
	return map[string]any{"ok": true}, nil
}
