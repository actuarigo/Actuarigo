package compile

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"

	"github.com/actuarigo/actuarigo/internal/rungraph"
)

// A present input that is refused (IV1a, D1): a file the close names that
// does not load (the market snapshot, a GOES file), or a
// value in it the loader refuses. It is a failure, never an open
// requirement: a blank stays an open requirement (the no-nag rule).
//
// The compile records each refusal's message once, where the input is read
// (refuse). Every node it leaves not computed fails with that message
// instead (failRefused: the node's run returns it as an error, so the
// nodes reading it are skipped), and no requirement carries it (dropRefused).

// refusedInputs are a compile's refusal messages, as the compiler wrote
// them, and each refusal as the user meets it (Refused). Readers built at
// run time (an expansion's units) record them too, hence the lock.
type refusedInputs struct {
	mu      sync.Mutex
	list    []string
	refused []Refused
	// input is each refusal's input as its loader said it ("<file>:
	// <message>"), by the refusal's text: two readers' texts of one input
	// share it.
	input map[string]string
}

// Refused is a present input refused, as the user meets it: the file the
// close read (its copy in the close's work folder; the period maps it back
// to the user's file) and the loader's own message, without the file.
type Refused struct {
	File, Message string
}

// refuse records why, the compiler's text of a present input's refusal,
// and the refusal itself: file, the file the loader read, and err, its
// error. It returns why.
func (c *compiler) refuse(why, file string, err error) string {
	c.refusedIn.mu.Lock()
	defer c.refusedIn.mu.Unlock()
	if why != "" && !slices.Contains(c.refusedIn.list, why) {
		c.refusedIn.list = append(c.refusedIn.list, why)
		if c.refusedIn.input == nil {
			c.refusedIn.input = map[string]string{}
		}
		c.refusedIn.input[why] = err.Error()
		if msg := loaderMessage(file, err); file != "" && msg != err.Error() {
			c.refusedIn.input[why] = file + ": " + msg
		}
		if r := (Refused{File: file, Message: loaderMessage(file, err)}); !slices.Contains(c.refusedIn.refused, r) {
			c.refusedIn.refused = append(c.refusedIn.refused, r)
		}
	}
	return why
}

// loaderMessage is err's text less the file it starts with (the loader's
// "<file>: " prefix); the text as it is when it names no file.
func loaderMessage(file string, err error) string {
	msg := err.Error()
	if file == "" {
		return msg
	}
	if i := strings.Index(msg, file+": "); i >= 0 {
		return msg[i+len(file)+2:]
	}
	return msg
}

// isRefusal reports whether text says one of the compile's refusals.
func (c *compiler) isRefusal(text string) bool { return c.refusalIn(text) != "" }

// refusalIn is the compile's refusal text says, "" for none.
func (c *compiler) refusalIn(text string) string {
	if text == "" {
		return ""
	}
	c.refusedIn.mu.Lock()
	defer c.refusedIn.mu.Unlock()
	for _, why := range c.refusedIn.list {
		if strings.Contains(text, why) {
			return why
		}
	}
	return ""
}

// RefusedInput is a requirement a refused input caused, set aside from
// the open requirements: Why is the refused input as its loader said it,
// which the message of each calculation it fails contains, whichever
// reader's text that calculation says.
type RefusedInput struct {
	Input MissingInput
	Why   string
	// Index is its place among the compile's requirements (Inputs), so a
	// requirement put back is where it was; -1 appends it.
	Index int
}

// KeepRefusedInputs puts back into req's open requirements each refused
// input that failed no calculation of rep (no node that reads it, by any
// reader, ran):
// the refusal stays said as it was before IV1a, an open requirement
// naming the file and the value.
func KeepRefusedInputs(req *Requirements, rep *rungraph.Report) {
	dropped := 0 // set aside before the next one's place, and still set aside
	var tail []MissingInput
	for _, r := range req.RefusedInputs {
		failed := false
		for _, n := range rep.Nodes {
			if n.State == rungraph.Failed && strings.Contains(n.Error, r.Why) {
				failed = true
				break
			}
		}
		switch {
		case failed && r.Index >= 0:
			dropped++
		case failed:
		case r.Index < 0:
			tail = append(tail, r.Input)
		default:
			at := min(r.Index-dropped, len(req.Inputs))
			req.Inputs = slices.Insert(req.Inputs, at, r.Input)
		}
	}
	req.Inputs = append(req.Inputs, tail...)
	req.RefusedInputs = nil
}

// failRefused is n with its run failing where its result is not computed
// for a refused input: the error is the result's reason.
func (c *compiler) failRefused(n rungraph.Node) rungraph.Node {
	run := n.Run
	if run == nil {
		return n
	}
	n.Run = func(ctx context.Context, in rungraph.Inputs) (rungraph.Output, error) {
		out, err := run(ctx, in)
		if err != nil {
			return out, err
		}
		if r, ok := out.(*Result); ok && c.isRefusal(r.NotComputed) {
			return nil, errors.New(strings.TrimPrefix(r.NotComputed, "not computed: "))
		}
		return out, nil
	}
	return n
}

// dropRefused sets aside the requirements a refusal caused: their nodes
// fail; one whose nodes do not run is put back after the run
// (KeepRefusedInputs).
func (c *compiler) dropRefused() {
	c.refusedIn.mu.Lock()
	c.req.Refused = slices.Clone(c.refusedIn.refused)
	c.refusedIn.mu.Unlock()
	kept := c.req.Inputs[:0]
	for i, in := range c.req.Inputs {
		if why := c.refusalIn(in.What); why != "" {
			c.refusedIn.mu.Lock()
			said := c.refusedIn.input[why]
			c.refusedIn.mu.Unlock()
			c.req.RefusedInputs = append(c.req.RefusedInputs, RefusedInput{Input: in, Why: said, Index: i})
			continue
		}
		kept = append(kept, in)
	}
	c.req.Inputs = kept
}
