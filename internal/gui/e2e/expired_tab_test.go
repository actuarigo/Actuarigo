//go:build e2e

package e2e

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/chromedp/chromedp"
)

// An env whose lifetime is over, its tab not closed yet (a test's first env,
// held to the test's end), leaves its Chrome answering: chromedp goes on
// reading the tab's messages (openTab). Unread, 1,024 of them stop every
// tab on that Chrome, open or new: how TestMoreThanOneFieldSweep and
// TestSN4WalkProducts hung on the hosted runner (ACT-257).
func TestExpiredTabLeavesItsChromeAnswering(t *testing.T) {
	const lifetime = 20 * time.Second
	e := newEnvSetUpFor(t, e2eProjection, nil, nil, lifetime)
	e.open("/home")
	// Messages come faster than a page's own (a tab hears of every other
	// tab's address too): the queue would fill in a second.
	e.js(`setInterval(() => { for (let i = 0; i < 20; i++) console.log(i); }, 10); true`, nil)
	unread := reflect.ValueOf(chromedp.FromContext(e.ctx).Target).Elem().FieldByName("messageQueue")
	select {
	case <-e.ctx.Done():
	case <-time.After(2 * lifetime):
		t.Fatal("the env's lifetime did not end")
	}
	// Another tab on the same Chrome, while the expired one is still open
	// and for more messages than its queue holds.
	other, closeOther := chromedp.NewContext(e.browser.ctx, chromedp.WithNewBrowserContext())
	late := time.AfterFunc(30*time.Second, closeOther)
	defer func() { late.Stop(); closeOther() }()
	for end := time.Now().Add(3 * time.Second); time.Now().Before(end); {
		var n int
		if err := chromedp.Run(other, chromedp.Evaluate(`1+1`, &n)); err != nil || n != 2 {
			t.Fatalf("a tab on the Chrome of an expired one: %v (the expired tab: %d messages unread, room for %d)", err, unread.Len(), unread.Cap())
		}
	}
	if n := unread.Len(); n >= unread.Cap()/2 {
		t.Errorf("the expired tab: %d messages unread, room for %d: nobody reads them", n, unread.Cap())
	}
	// Its own steps have ended all the same.
	if err := chromedp.Run(e.ctx, chromedp.Evaluate(`1`, nil)); err != context.DeadlineExceeded {
		t.Errorf("a step past the env's lifetime: %v (want %v)", err, context.DeadlineExceeded)
	}
}
