package period

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/rungraph"
	"github.com/actuarigo/actuarigo/internal/store"
	"github.com/actuarigo/actuarigo/reporting/compile"
)

// nodeEntries are a key's node cache entries under every identity's folder.
func nodeEntries(storeDir, key string) []string {
	matches, _ := filepath.Glob(filepath.Join(storeDir, "nodes", "*", key[:2], key+".gob.gz"))
	return matches
}

// Two binaries (the CLI and the GUI) sharing a store keep their node cache
// entries side by side, each under its identity's folder: neither evicts
// the other's, and each reads only its own.
func TestNodeCacheIdentitiesCoexist(t *testing.T) {
	dir := t.TempDir()
	key := store.Hash(strings.Repeat("c", 64))
	put := func(engine, snapshot string) nodeCache {
		t.Helper()
		nc := nodeCache{dir: dir, engine: engine}
		g := &rungraph.Graph{}
		if _, err := g.Add(rungraph.Node{ID: "n", Key: key, Run: func(context.Context, rungraph.Inputs) (rungraph.Output, error) {
			return &compile.Result{Snapshot: store.Hash(snapshot)}, nil
		}}); err != nil {
			t.Fatal(err)
		}
		rep, err := g.Execute(context.Background(), rungraph.Budget{Workers: 1}, nil)
		if err != nil {
			t.Fatal(err)
		}
		if err := nc.put(rep); err != nil {
			t.Fatal(err)
		}
		return nc
	}
	cli, gui := put("cli binary", "from cli"), put("gui binary", "from gui")
	if cli.path(key) == gui.path(key) || filepath.Base(filepath.Dir(filepath.Dir(cli.path(key)))) != identityDir("cli binary") || len(identityDir("cli binary")) != identityDirLen {
		t.Fatalf("one entry path for two identities: %s %s", cli.path(key), gui.path(key))
	}
	for _, c := range []struct {
		nc   nodeCache
		want string
	}{{cli, "from cli"}, {gui, "from gui"}} {
		if r, ok := c.nc.Get(key); !ok || string(r.Snapshot) != c.want {
			t.Errorf("%s: %+v %v, want its own entry %q", c.nc.engine, r, ok, c.want)
		}
	}
	if other := (nodeCache{dir: dir, engine: "third binary"}); other.path(key) == cli.path(key) {
		t.Fatal("a third identity shares an entry")
	} else if _, ok := other.Get(key); ok {
		t.Error("a third identity read another's entry")
	}
	// Retention sweeps a key under every identity.
	if removed, _, err := cli.sweep(func(store.Hash) bool { return false }); err != nil || removed != 2 {
		t.Fatalf("swept %d (%v), want both identities' entries", removed, err)
	}
	if _, ok := gui.Get(key); ok {
		t.Error("an entry survived the sweep")
	}
}
