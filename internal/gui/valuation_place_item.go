package gui

// A switch per member for one value of a list setting (vinSetting, Kind
// vkItemSwitch, its value Item): on when the member's list holds Item
// (its own list, else the setting's default). Read here (UP1a); saved per
// member (UP2a): a switch turned on adds Item to that member's list, off
// takes it out, every other value of the list left as it is (a VM-22
// election the file already gives stays). A member whose list comes back
// to the setting's default gives none of its own, so Off on a blank file
// writes nothing. A place of valuationPlaces.

import (
	"fmt"
	"slices"
)

var itemSwitchPlace = valuationPlace{
	Read: func(p *plainReader, h valuationHome, member string) any {
		raw, _ := settingValue(p.vc, h)
		if member == "" {
			return raw
		}
		return slices.Contains(itemList(memberList(raw, member)), h.Item)
	},
	// Row: a setting's row has its value from Row (plainReader.row): the
	// member's switch, on or off.
	Row: func(p *plainReader, h valuationHome, member string, raw any, r *valuationRow) {
		if member != "" {
			r.Value = raw
			r.Words = plainWords(h, raw) // its value in words, as a plain row says it
		}
	},
	SaveMembers: saveItemSwitch,
}

// memberList is member's own list of a per-entity list setting, else the
// setting's default.
func memberList(raw any, member string) any {
	def, own := memberValues(raw, "entity")
	if list, ok := own[member]; ok {
		return list
	}
	return def
}

// itemList is a list setting's value as its values' names.
func itemList(v any) []string {
	out := []string{}
	for _, x := range asList(v) {
		out = append(out, fmt.Sprint(x))
	}
	return out
}

// itemOn reads a switch's value as sent: on only for true.
func itemOn(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case string:
		return x == "true"
	}
	return false
}

// saveItemSwitch writes each member's switch into its list of the
// setting: Item added or taken out, the rest of the list kept; a list
// equal to the default given as none of the member's own; nothing written
// when no member's list changes.
func saveItemSwitch(sv *valuationSaving, h valuationHome, in string, byMember map[string]any) error {
	raw, from := settingValue(sv.vc, h)
	def, own := memberValues(raw, "entity")
	defList := itemList(def)
	changed := false
	for m, v := range byMember {
		was, had := own[m]
		list := slices.DeleteFunc(itemList(memberList(raw, m)), func(x string) bool { return x == h.Item })
		if itemOn(v) {
			list = append(list, h.Item)
		}
		if sameItems(list, defList) {
			if had {
				delete(own, m)
				changed = true
			}
			continue
		}
		if !had || !sameItems(itemList(was), list) {
			changed = true
		}
		own[m] = list
	}
	if !changed {
		return nil
	}
	next := map[string]any{}
	if def != nil {
		next["default"] = def
	}
	if len(own) > 0 {
		next["entities"] = own
	}
	switch {
	case len(next) == 0:
		sv.setting(h, nil) // no member's own list left: the key is gone
	case from != "" && from != sv.vc.date:
		sv.setting(h, wholeValue{next}) // a carried value: the close's own entry, whole
	default:
		if _, wasMap := raw.(map[string]any); !wasMap {
			// None, or one plain list for every member: written whole.
			sv.setting(h, wholeValue{next})
			return nil
		}
		// A member given none of its own any longer is removed.
		_, before := memberValues(raw, "entity")
		for m := range before {
			if _, kept := own[m]; !kept {
				mm, _ := next["entities"].(map[string]any)
				if mm == nil {
					mm = map[string]any{}
					next["entities"] = mm
				}
				mm[m] = nil
			}
		}
		sv.setting(h, next)
	}
	return nil
}

// sameItems: a and b hold the same values, in any order.
func sameItems(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}
