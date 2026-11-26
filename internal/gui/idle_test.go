package gui

import (
	"testing"
	"time"
)

// idleSim drives the quit rules one second at a time on a fake clock.
type idleSim struct {
	t    *testing.T
	tabs tabs
	now  time.Time
	prev time.Time
	busy bool
}

func newIdleSim(t *testing.T) *idleSim {
	return &idleSim{t: t, now: time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)}
}

func (s *idleSim) ping(id string) { s.tabs.ping(id, s.now) }
func (s *idleSim) bye(id string)  { s.tabs.bye(id, s.now) }

// run ticks every second for d and returns why the app quit, or "".
func (s *idleSim) run(d time.Duration) string {
	for end := s.now.Add(d); s.now.Before(end); {
		s.now = s.now.Add(time.Second)
		why := s.tabs.check(s.now, s.prev, s.busy)
		s.prev = s.now
		if why != "" {
			return why
		}
	}
	return ""
}

func TestIdleTwoTabsOneCloses(t *testing.T) {
	s := newIdleSim(t)
	s.ping("a")
	s.ping("b")
	s.run(3 * time.Second)
	s.bye("a")
	for range 4 { // the other tab keeps pinging
		if why := s.run(20 * time.Second); why != "" {
			t.Fatalf("quit (%s) with a tab still open", why)
		}
		s.ping("b")
	}
}

func TestIdleBothTabsClose(t *testing.T) {
	s := newIdleSim(t)
	s.ping("a")
	s.ping("b")
	s.run(3 * time.Second)
	s.bye("a")
	s.run(2 * time.Second)
	s.bye("b")
	if why := s.run(5 * time.Second); why != "" {
		t.Fatalf("quit (%s) within 5 s of the last bye", why)
	}
	if why := s.run(2 * time.Second); why != "every browser tab closed" {
		t.Fatalf("quit %q after the last bye, want every browser tab closed", why)
	}
}

func TestIdleReload(t *testing.T) {
	s := newIdleSim(t)
	s.ping("a")
	s.run(3 * time.Second)
	s.bye("a")
	s.run(2 * time.Second)
	s.ping("a2") // the reloaded page, with a new id
	if why := s.run(time.Minute); why != "" {
		t.Fatalf("quit (%s) after a reload", why)
	}
}

func TestIdleSilence(t *testing.T) {
	s := newIdleSim(t)
	s.ping("a") // a browser killed without a bye
	if why := s.run(10 * time.Minute); why != "" {
		t.Fatalf("quit (%s) before 10 minutes of silence", why)
	}
	if why := s.run(2 * time.Second); why == "" {
		t.Fatal("no quit after 10 minutes of silence")
	}
}

func TestIdleNotWhileBusy(t *testing.T) {
	for _, what := range []string{"run", "save"} {
		s := newIdleSim(t)
		s.ping("a")
		s.bye("a")
		s.busy = true // Server.busy: a run, or savesInProgress
		if why := s.run(time.Hour); why != "" {
			t.Fatalf("quit (%s) during a %s", why, what)
		}
		s.busy = false
		if why := s.run(2 * time.Second); why == "" {
			t.Fatalf("no quit after the %s ended", what)
		}
	}
}

func TestIdleSleep(t *testing.T) {
	s := newIdleSim(t)
	s.ping("a")
	s.run(10 * time.Second)
	s.now = s.now.Add(2 * time.Hour) // the computer slept
	if why := s.run(time.Second); why != "" {
		t.Fatalf("quit (%s) on waking", why)
	}
	if got := s.tabs.last["a"]; !got.Equal(s.now) {
		t.Fatalf("tab a's last ping is %v after the wake, want the wake %v", got, s.now)
	}
	if why := s.run(9 * time.Minute); why != "" {
		t.Fatalf("quit (%s) less than 10 minutes after waking", why)
	}
}

// ExitWhenIdle runs the rules on its ticks and calls exit with the reason.
func TestExitWhenIdle(t *testing.T) {
	s := &Server{}
	start := time.Date(2026, 10, 17, 9, 0, 0, 0, time.UTC)
	s.tabs.ping("a", start)
	s.tabs.bye("a", start.Add(time.Second))
	ticks := make(chan time.Time, 20)
	for i := 1; i <= 20; i++ {
		ticks <- start.Add(time.Duration(i) * time.Second)
	}
	close(ticks)
	var why []string
	s.ExitWhenIdle(ticks, func(w string) { why = append(why, w) })
	if len(why) != 1 || why[0] != "every browser tab closed" || len(ticks) != 13 {
		t.Fatalf("exit %q with %d ticks left; want one exit 6 s after the bye", why, len(ticks))
	}
}
