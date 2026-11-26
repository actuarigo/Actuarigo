package gui

import (
	"testing"

	"github.com/actuarigo/actuarigo/assets"
)

// SN1b §2.4: the class types a class file key is drawn for (assetHomes'
// Types) are the types the engine applies a stress's key to
// (assets.ClassTakes): one declaration, the page's checked against it.
func TestClassKeyTypesMatchEngine(t *testing.T) {
	keys := map[string]bool{}
	for _, h := range assetHomes {
		if len(h.Records) == 0 {
			keys[h.Key] = true
		}
	}
	if len(keys) == 0 {
		t.Fatal("no class file key in assetHomes")
	}
	for key := range keys {
		for _, typ := range assets.ClassTypes {
			drawn := false
			for _, h := range assetHomes {
				drawn = drawn || len(h.Records) == 0 && h.Key == key && h.homeFor(typ)
			}
			if engine := assets.ClassTakes(typ, key); drawn != engine {
				t.Errorf("%s on a %s class: drawn %v, the engine applies a stress's %v", key, typ, drawn, engine)
			}
		}
	}
}
