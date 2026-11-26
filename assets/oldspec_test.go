package assets

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/yamlx"
)

// oldPortfolio is a portfolio as the tests wrote it before asset classes
// (AC1): its holdings and companion files in one list, its cash flow files,
// and one assumptions file holding every key.
type oldPortfolio struct {
	Name        string
	Tags        []string
	Holdings    []FileRef
	Cashflows   []FileRef
	Assumptions string
	Layers      []yamlx.Layer
}

// splitFiles are the assumptions files oldSpec has split: each file's
// class file (its per-holding keys), the file itself rewritten with its
// portfolio-wide keys. A file written again with per-holding keys is split
// again.
var splitFiles = struct {
	sync.Mutex
	class map[string]string
}{class: map[string]string{}}

// splitAssumptions splits an old portfolio assumptions file (and the
// chain it extends) in place: the file keeps its portfolio-wide keys, and
// its per-holding keys go to <name>.class.yaml beside it, which extends its
// base's class file. It returns the class file.
func splitAssumptions(path string) string {
	splitFiles.Lock()
	defer splitFiles.Unlock()
	return splitLocked(path)
}

func splitLocked(path string) string {
	doc, _, err := yamlx.ParseFile(path)
	if err != nil {
		panic(err)
	}
	abs, _ := filepath.Abs(path)
	probe := clone(doc)
	splitKeys(probe, true)
	if c, ok := splitFiles.class[abs]; ok && len(slices.DeleteFunc(probe.Keys, func(k string) bool { return k == yamlx.FormatVersionKey || k == yamlx.ExtendsKey })) == 0 {
		return c // split already
	}
	cls := strings.TrimSuffix(path, filepath.Ext(path)) + ".class.yaml"
	port, class := clone(doc), clone(doc)
	splitKeys(port, false)
	splitKeys(class, true)
	if base, _ := yamlx.Extends(doc); base != "" {
		bc := splitLocked(yamlx.Rel(path, base))
		rel, _ := filepath.Rel(filepath.Dir(cls), bc)
		class.Delete(yamlx.ExtendsKey)
		class.Keys = append([]string{yamlx.ExtendsKey}, class.Keys...)
		class.Values = append([]*yamlx.Node{{Kind: yamlx.ScalarNode, Str: rel, IsStr: true}}, class.Values...)
		class.KeyPos = append([]yamlx.Pos{{}}, class.KeyPos...)
	}
	write := func(p string, n *yamlx.Node) {
		text, _ := n.Canonical()
		if err := os.WriteFile(p, text, 0o644); err != nil {
			panic(err)
		}
	}
	write(path, port)
	write(cls, class)
	splitFiles.class[abs] = cls
	return cls
}

// clone copies a tree.
func clone(n *yamlx.Node) *yamlx.Node {
	if n == nil {
		return nil
	}
	c := *n
	c.Keys, c.KeyPos = slices.Clone(n.Keys), slices.Clone(n.KeyPos)
	c.Values, c.Items = nil, nil
	for _, v := range n.Values {
		c.Values = append(c.Values, clone(v))
	}
	for _, v := range n.Items {
		c.Items = append(c.Items, clone(v))
	}
	return &c
}

// oldSpec is o as a portfolio of classes: each holdings file a class (its
// type read from its format), each companion file with the class before it
// whose type takes it, the cash flow files with the first external class
// (or the first class when there is none), every class on one class file
// split from o's assumptions file.
func oldSpec(o oldPortfolio) PortfolioSpec {
	p := PortfolioSpec{Name: o.Name, Tags: o.Tags, Assumptions: o.Assumptions, Layers: o.Layers}
	cls := ""
	if o.Assumptions != "" {
		if _, err := os.Stat(o.Assumptions); err == nil {
			cls = splitAssumptions(o.Assumptions)
		}
	}
	for _, f := range o.Holdings {
		typ, rec := "", ""
		if f.Layout == BuiltinLegacyHoldings {
			typ = ClassBonds
		} else if l, err := LoadLayout(f.Layout); err == nil {
			typ, rec = ClassTypeOf(l), l.Catalogue().RecordName()
		}
		if typ == "" && rec != "" {
			attached := false
			for i := len(p.Classes) - 1; i >= 0 && !attached; i-- {
				k := &p.Classes[i]
				t := k.Type
				if t == "" {
					if l, err := LoadLayout(k.Holdings.Layout); err == nil {
						t = ClassTypeOf(l)
					}
				}
				if slices.Contains(ClassCompanions(t), rec) {
					k.Companions = append(k.Companions, f)
					attached = true
				}
			}
			if attached {
				continue
			}
		}
		p.Classes = append(p.Classes, ClassSpec{Holdings: f, Assumptions: cls})
	}
	if len(o.Cashflows) > 0 && len(p.Classes) > 0 {
		k := 0
		for i, c := range p.Classes {
			if c.Holdings.Layout == BuiltinLegacyHoldings {
				k = i
				break
			}
			if l, err := LoadLayout(c.Holdings.Layout); err == nil && ClassTypeOf(l) == ClassExternal {
				k = i
				break
			}
		}
		p.Classes[k].Cashflows = o.Cashflows
	}
	return p
}

// oldAssumptions are an old portfolio assumptions file loaded as the
// portfolio's file and its class file.
type oldAssumptions struct {
	*PortfolioAssumptions
	Class *ClassAssumptions
}

// loadOldAssumptions splits an old portfolio assumptions file
// (splitAssumptions) and loads both parts, the class's rules checked in the
// portfolio's scheme.
func loadOldAssumptions(path string, layers []yamlx.Layer) (*oldAssumptions, error) {
	cls := splitAssumptions(path)
	a, err := LoadPortfolioAssumptions(path, layers)
	if err != nil {
		return nil, err
	}
	c, err := LoadClassAssumptions(cls, layers)
	if err == nil {
		err = c.checkRules(a.RatingScheme)
	}
	if err != nil {
		return nil, err
	}
	return &oldAssumptions{a, c}, nil
}
