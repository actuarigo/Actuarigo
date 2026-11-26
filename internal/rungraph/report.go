package rungraph

import (
	"fmt"
	"io"
	"strings"
	"time"
)

// TreeNode is a group of node IDs sharing a path prefix, or a node itself:
// "ebs/base/block=deal7/scenario=3" is ebs › base › deal7 › scenario 3.
// An internal node sums its children's state counts and times.
type TreeNode struct {
	Name     string // the segment, as read: "block=deal7" is "deal7", "scenario=3" "scenario 3"
	Path     string // the segments joined with "/", up to this node
	ID       string // the graph node this is, if one has exactly this path
	State    State  // a graph node's state; "" for a group
	Counts   map[State]int
	Seconds  float64 // a node's run time; a group's sum of its nodes'
	Children []TreeNode
}

// Tree groups the report's node IDs by their path segments, in ID order.
func (r *Report) Tree() []TreeNode {
	var roots []TreeNode
	for _, n := range r.Nodes {
		segs := strings.Split(n.ID, "/")
		level := &roots
		for i, seg := range segs {
			path := strings.Join(segs[:i+1], "/")
			j := -1
			for k := range *level {
				if (*level)[k].Path == path {
					j = k
				}
			}
			if j < 0 {
				*level = append(*level, TreeNode{Name: segmentName(seg), Path: path, Counts: map[State]int{}})
				j = len(*level) - 1
			}
			t := &(*level)[j]
			if i == len(segs)-1 {
				t.ID, t.State = n.ID, n.State
			}
			level = &t.Children
		}
	}
	for i := range roots {
		sumTree(&roots[i], r)
	}
	return roots
}

// segmentName reads "key=value" as the value, and "scenario=3" as
// "scenario 3" (a number after a name keeps the name).
func segmentName(seg string) string {
	k, v, ok := strings.Cut(seg, "=")
	if !ok {
		return seg
	}
	if v != "" && strings.Trim(v, "0123456789") == "" {
		return k + " " + v
	}
	return v
}

func sumTree(t *TreeNode, r *Report) {
	if t.ID != "" {
		t.Counts[t.State]++
		if n, ok := r.Node(t.ID); ok && !n.Start.IsZero() {
			t.Seconds += n.End.Sub(n.Start).Seconds()
		}
	}
	for i := range t.Children {
		c := &t.Children[i]
		sumTree(c, r)
		for s, k := range c.Counts {
			t.Counts[s] += k
		}
		t.Seconds += c.Seconds
	}
}

// Text prints the tree indented, one node per line: the name, its state
// (a group: the counts of each state), and the time right-aligned.
func (r *Report) Text(w io.Writer) error {
	tree := r.Tree()
	width := 0
	var measure func(ts []TreeNode, depth int)
	measure = func(ts []TreeNode, depth int) {
		for _, t := range ts {
			width = max(width, 2*depth+len([]rune(t.Name))+1+len(t.summary()))
			measure(t.Children, depth+1)
		}
	}
	measure(tree, 0)
	var err error
	var emit func(ts []TreeNode, depth int)
	emit = func(ts []TreeNode, depth int) {
		for _, t := range ts {
			left := strings.Repeat("  ", depth) + t.Name + " " + t.summary()
			pad := width - len([]rune(left))
			_, e := fmt.Fprintf(w, "%s%s  %s\n", left, strings.Repeat(" ", pad), fmtSeconds(t.Seconds))
			if err == nil {
				err = e
			}
			emit(t.Children, depth+1)
		}
	}
	emit(tree, 0)
	return err
}

// summary is a node's state, or a group's counts ("3 done, 1 failed").
func (t TreeNode) summary() string {
	if t.ID != "" && len(t.Children) == 0 {
		return string(t.State)
	}
	var parts []string
	for _, s := range []State{Done, Cached, Pruned, Failed, Skipped} {
		if k := t.Counts[s]; k > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", k, s))
		}
	}
	return strings.Join(parts, ", ")
}

func fmtSeconds(s float64) string {
	return fmt.Sprintf("%8s", (time.Duration(s * float64(time.Second))).Round(time.Millisecond).String())
}
