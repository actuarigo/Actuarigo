//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/actuarigo/actuarigo/internal/gui"
)

// Home left while it is still loading draws nothing over the page opened
// instead (ACT-355), and that page keeps its own sections: an edit there
// moves between them without a question. The start screen, Home with no
// model, is the same.
func TestHomeLeftWhileLoading(t *testing.T) {
	// hold keeps the answers from url until window.letGo().
	hold := func(e *env, url string) {
		e.js(`(() => {
			const send = window.fetch, gate = new Promise((r) => { window.letGo = r; });
			window.held = 0; window.heldDone = 0;
			window.fetch = async function (...args) {
				const answer = await send.apply(this, args);
				if (String(args[0]).split("?")[0] !== `+jsString(url)+`) return answer;
				window.held++;
				await gate;
				setTimeout(() => window.heldDone++, 300); // the page has read it and drawn
				return answer;
			};
		})()`, nil)
	}
	left := func(e *env, to, drawn string) {
		e.t.Helper()
		e.wait(`window.held > 0`)
		e.js(`(location.hash = `+jsString(to)+`, true)`, nil)
		e.wait(drawn)
		e.js(`(window.letGo(), true)`, nil)
		e.wait(`window.heldDone === window.held`)
		if e.has("#home-summary, #home-start") {
			e.t.Errorf("Home is drawn over %s", to)
		}
	}
	t.Run("Home", func(t *testing.T) {
		e := newEnv(t)
		e.open("/help")
		hold(e, "/api/home")
		e.js(`(location.hash = "#/home", true)`, nil)
		const rate = `[data-crediting="account_value.crediting"] [data-part="floor"] input`
		left(e, "#/product/fda/crediting", `!!document.querySelector('`+rate+`')`)
		e.quietPage()
		e.typeIn(rate, "0.012")
		e.js(`(location.hash = "#/product/fda/lapse", true)`, nil)
		e.wait(`!!document.querySelector("dialog[open]") || document.querySelector("[data-section][aria-current=page]")?.dataset.section === "lapse"`)
		if e.has("dialog[open]") {
			t.Errorf("a section of the page asks: %s", e.dialogText())
		}
		e.noErrors("Home left while loading")
	})
	t.Run("start screen", func(t *testing.T) {
		parallel(t)
		bin, dir := needChrome(t), t.TempDir()
		e := startServer(t, bin, filepath.Join(dir, "nothing"), userDirs{config: filepath.Join(dir, "prefs"), home: dir}, nil, func(s *gui.Server) { s.OpenAtStart("", "", []string{dir}) })
		e.open("/help")
		hold(e, "/api/models/start")
		e.js(`(location.hash = "#/home", true)`, nil)
		left(e, "#/help", `document.getElementById("main").children.length > 0`)
		e.noErrors("the start screen left while loading")
	})
	// All runs left for Home while both load: Home is what is shown,
	// whichever is answered first.
	for _, last := range []string{"/api/runs", "/api/home"} {
		t.Run("All runs to Home, "+last+" last", func(t *testing.T) {
			e := newEnv(t)
			e.open("/help")
			e.js(`(() => {
				const send = window.fetch;
				window.held = {}; window.go = {};
				window.fetch = async function (...args) {
					const answer = await send.apply(this, args), url = String(args[0]).split("?")[0];
					if (url === "/api/runs" || url === "/api/home") { window.held[url] = true; await new Promise((r) => { window.go[url] = r; }); }
					return answer;
				};
				location.hash = "#/outputs/runs";
			})()`, nil)
			e.wait(`!!window.held["/api/runs"]`)
			e.js(`(location.hash = "#/home", true)`, nil)
			e.wait(`!!window.held["/api/home"]`)
			first := map[string]string{"/api/runs": "/api/home", "/api/home": "/api/runs"}[last]
			e.js(`(async () => { window.go[`+jsString(first)+`](); await new Promise((r) => setTimeout(r, 500)); window.go[`+jsString(last)+`](); await new Promise((r) => setTimeout(r, 500)); return true; })()`, nil)
			e.wait(`!!document.getElementById("home-summary")`)
			var heads string
			e.js(`[...document.querySelectorAll("#main h1")].map((x) => x.textContent).join("|")`, &heads)
			if strings.Contains(heads, "All runs") {
				t.Errorf("#/home shows %q", heads)
			}
			e.noErrors("All runs to Home")
		})
	}
}

// A page's leave takes away its own field router and keeps a newer page's.
func TestFieldRouterLeave(t *testing.T) {
	e := newEnv(t)
	e.open("/help")
	var got []string
	e.js(`import("./pages/doc.js").then(async (d) => {
		const asked = [], router = (name) => d.setFieldRouter(async () => { asked.push(name); });
		const older = router("older"), newer = router("newer");
		older();
		await d.scrollToField("no_such_field");
		newer();
		await d.scrollToField("no_such_field");
		return asked;
	})`, &got)
	if strings.Join(got, " ") != "newer" {
		t.Errorf("the routers asked: %q, want newer, once", got)
	}
}
