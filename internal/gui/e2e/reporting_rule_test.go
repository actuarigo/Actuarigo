//go:build e2e

package e2e

// reportingRuleCheck is the UI02 rule (ruleCheck) on a reporting page, plus
// what only a reporting page can show: an amber or green status tag, a
// hash or cache key, a node id, an engine setting's name. Text inside a
// closed "Technical details" (or any <code>) is not read: it is the
// record, not the page's words. The checks hook into the reporting tests
// where each page is already drawn, so the rule costs no extra period.
func reportingRuleCheck(e *env, where string) {
	e.t.Helper()
	e.ruleCheck(where)
	reportingRuleCheckIn(e, where, "")
}

// reportingRuleCheckIn is the reporting part of the check on the elements
// scope selects (a reporting section drawn on another page: the required
// stresses on Sensitivities, the Block column of the holdings table), with
// at most one note among them; "" is the whole page, whose notes ruleCheck
// counts.
func reportingRuleCheckIn(e *env, where, scope string) {
	e.t.Helper()
	var found struct {
		Tags     []string
		Hashes   []string
		NodeIDs  []string
		Settings []string
		Words    []string
		Notes    []string
	}
	e.js(`(async()=>{
	// A quiet read (no banner when the model has no setup).
	let names=[];
	try{const res=await fetch('/api/reporting/setup',{headers:{'X-Token':new URLSearchParams(location.search).get('t')||''}});const setup=res.ok?await res.json():{};names=[...(setup.catalog||[]),...(setup.bases||[])].flatMap(b=>(b.settings||[]).map(s=>s.name)).filter(n=>/_/.test(n));}catch(e){}
	const scope=` + jsString(scope) + `;
	const roots=scope?[...document.querySelectorAll(scope)]:[document.getElementById('main'),...document.querySelectorAll('dialog[open]')].filter(Boolean);
	const out={Tags:[],Hashes:[],NodeIDs:[],Settings:[],Words:[],Notes:[]};
	if(scope){if(!roots.length)out.Words.push('nothing matches '+scope);out.Notes.push(...roots.flatMap(r=>[...r.querySelectorAll('.note,.banner')]).filter(n=>n.checkVisibility()).map(n=>n.textContent.trim().slice(0,120)));if(out.Notes.length<2)out.Notes=[];}
	for(const root of roots){
		for(const t of root.querySelectorAll('.tag.warn,.tag.ok,.tag.kwarn,.chip.warn'))if(t.checkVisibility())out.Tags.push(t.textContent.trim());
		const walker=document.createTreeWalker(root,NodeFilter.SHOW_TEXT);
		const texts=[];
		for(let n=walker.nextNode();n;n=walker.nextNode()){
			const el=n.parentElement;
			if(!el||!el.checkVisibility()||el.closest('code,input,select,textarea,script,style,[data-user]'))continue;
			const s=n.textContent.trim();if(s)texts.push(s);
		}
		const text=texts.join(' \n ').replace(/[\w\-./\\]+\.(csv|ya?ml|parquet|txt)\b/gi,' ');
		for(const m of text.matchAll(/\b(?=[0-9a-f]*[a-f])(?=[0-9a-f]*[0-9])[0-9a-f]{16,}\b/g))out.Hashes.push(m[0]);
		for(const m of text.matchAll(/\b[A-Za-z0-9_.\-]+(?:\/[A-Za-z0-9_.\-]+)*\/[A-Za-z0-9_.\-]*=[A-Za-z0-9_.\-]+/g))out.NodeIDs.push(m[0]);
		for(const n of names){const re=new RegExp('(^|[^A-Za-z0-9_.])'+n+'(?![A-Za-z0-9_])');if(re.test(text))out.Settings.push(n);}
		for(const w of ['Requested alias','Key ','Scalar','is false for','overlay ','setting.']) if(text.includes(w))out.Words.push(w);
	}
	return out;})()`, &found)
	for _, x := range found.Tags {
		e.t.Errorf("%s: a status tag: %s", where, x)
	}
	for _, x := range found.Hashes {
		e.t.Errorf("%s: a hash or key on screen: %s", where, x)
	}
	for _, x := range found.NodeIDs {
		e.t.Errorf("%s: a node id on screen: %s", where, x)
	}
	for _, x := range found.Settings {
		e.t.Errorf("%s: a setting's engine name on screen: %s", where, x)
	}
	if len(found.Notes) > 0 {
		e.t.Errorf("%s: %d notes in %s: %q", where, len(found.Notes), scope, found.Notes)
	}
	for _, x := range found.Words {
		e.t.Errorf("%s: engine words on screen: %q", where, x)
	}
}
