//go:build e2e && sweep

package e2e

// walkRoute leaves the last page's edits without saving and waits for the
// requested page to render with no requests pending. Clean navigation returns
// immediately when ready; after Discard appeared, retain the old bounded wait
// to catch a dialog or redraw following the discard. The product and asset
// walks use the same navigation, but keep their independent page observations.
func (e *env) walkRoute(route string) {
	e.t.Helper()
	h := jsString(route)
	e.js(`(async () => {
  const target = `+h+`;
  location.hash = target;
  let discarded = false;
  for (let waited = 0; waited < 2000;) {
   const pause = Math.min(discarded ? 100 : 20, 2000 - waited);
   await new Promise(r => setTimeout(r, pause));
   waited += pause;
   const d = [...document.querySelectorAll("dialog button")].find(b => b.textContent === "Discard");
   if (d) {
    discarded = true;
    d.click();
    await new Promise(r => setTimeout(r, 300));
    location.hash = target;
   }
   const main = document.getElementById("main");
   if (!discarded && waited >= 100 && location.hash === "#" + target && main && main.children.length > 0 &&
       !/^Opening/.test(main.textContent) && `+quiet+`) return true;
  }
  return true;
 })()`, nil)
}
