package rungraph

import "time"

// ProgressEvent is unsigned observer data from the executor's actual state
// transitions. It is independent of human-readable logging.
type ProgressEvent struct {
	ID      string    `yaml:"id" json:"id"`
	Aliases []string  `yaml:"aliases,omitempty" json:"aliases,omitempty"`
	State   string    `yaml:"state" json:"state"`
	Start   time.Time `yaml:"start,omitempty" json:"start,omitempty"`
	End     time.Time `yaml:"end,omitempty" json:"end,omitempty"`
	Reason  string    `yaml:"reason,omitempty" json:"reason,omitempty"`
}

// ProgressObserver is optional on the existing Logger seam. The scheduler
// invokes it serially; observers should return promptly.
type ProgressObserver interface{ Progress(ProgressEvent) }

// ObservingLogger adds typed observation without replacing textual logging.
type ObservingLogger struct {
	Logger
	Observe func(ProgressEvent)
}

func (l ObservingLogger) Printf(format string, args ...any) {
	if l.Logger != nil {
		l.Logger.Printf(format, args...)
	}
}
func (l ObservingLogger) Progress(event ProgressEvent) {
	if l.Observe != nil {
		l.Observe(event)
	}
}

func (e *execution) observe(i int, state, reason string) {
	if e.observer == nil {
		return
	}
	r := e.rep.Nodes[i]
	e.observer.Progress(ProgressEvent{ID: r.ID, Aliases: append([]string(nil), r.Aliases...), State: state, Start: r.Start, End: r.End, Reason: reason})
}

// Progress reports the final actual runtime states, including undecided gates.
func (r *Report) Progress() []ProgressEvent {
	out := make([]ProgressEvent, 0, len(r.Nodes))
	for _, n := range r.Nodes {
		state := string(n.State)
		if n.notRun {
			state = "not run"
		}
		out = append(out, ProgressEvent{ID: n.ID, Aliases: append([]string(nil), n.Aliases...), State: state, Start: n.Start, End: n.End, Reason: n.Error})
	}
	return out
}
