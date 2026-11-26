//go:build e2e

package e2e

import "testing"

// The gallery exists only in this browser test: it registers no production
// route and adds no reporting UI to a model whose reporting flag is absent.
func TestKitReportingComponents(t *testing.T) {
	e := newEnv(t)
	e.open("/home")
	e.js(`(async () => {
		const k = await import('/kit.js'), {h} = await import('/ui.js'), {pages} = await import('/shell.js');
		const card = (id,title,body) => h('section',{id,class:'kgroup'},h('div',{class:'gh',text:title}),h('div',{class:'group'},body));
		pages.register('kit-gallery', () => {
			const main = document.getElementById('main');
			main.replaceChildren(h('h1',{text:'Reporting kit'}),
			card('gallery-waterfall','Technical provisions',k.waterfall({columns:['prior','current','change'],rows:[
				{label:'BEL',prior:95,current:100,change:5,href:'#/node/bel'},
				{label:'LapC',prior:2,current:3,change:1,href:'#/node/lapc',note:'Lapse up'},
				{label:'RM',prior:4,current:5,change:1,href:'#/node/rm',note:'Unvetted'},
				{label:'TP',prior:101,current:108,change:7,total:true,href:'#/node/tp'}]})),
			card('gallery-lanes','Progress',k.lanes({onNode:id=>main.dataset.clickedNode=id,lanes:[
				{label:'Shared',nodes:[{id:'snapshot',label:'Inputs',stage:'Snapshot',state:'done',shared:true}]},
				{label:'EBS',nodes:[{id:'blocks',label:'Blocks',stage:'Runs',state:'running',members:[
					{id:'block1',label:'Trust 1',stage:'Runs',state:'cached',notes:'asset side · 5 iterations · binding 4'},
					{id:'block2',label:'Trust 2',stage:'Runs',state:'not computed'}]}]},
				{label:'Block 2',sublane:true,nodes:[{id:'gated',label:'SBA',stage:'Derived',state:'skipped',gated:true,notes:'standard approach'}]}]})),
			card('gallery-timeline','Periods',k.timeline({archiveHref:'#/periods',periods:Array.from({length:12},(_,i)=>({date:String(i),label:'Period '+(i+1),state:i<10?'signed':i===10?'open':'draft',href:'#/period/'+i}))})),
			card('gallery-ok','Results',k.requirementsNote({})),
			card('gallery-warn','Unavailable results',k.requirementsNote({sentence:'Risk margin is unavailable with the current inputs.'})),
			card('gallery-scenarios','Scenarios',k.scenarioTable({summary:'binding: 4 · down then up',rows:Array.from({length:9},(_,i)=>({number:i+1,name:i===3?'Down then up':'Scenario '+(i+1),value:100+i,binding:i===3}))})),
			card('gallery-movements','Analysis of change',k.movementsTable({components:['BEL','LapC','RM','TP'],rows:[
				{label:'Opening',name:'Opening TP',opening:true,values:{BEL:95,LapC:2,RM:4,TP:101}},
				{label:'Economics',name:'Economic changes',note:'Binding switched from 2 to 4',values:{BEL:5,LapC:1,RM:1,TP:7}},
				{label:'Closing',name:'Closing TP',closing:true,residual:0,values:{BEL:100,LapC:3,RM:5,TP:108}}]})));
		});
		location.hash='#/kit-gallery'; return true;
	})()`, nil)
	e.wait(`!!document.getElementById('gallery-movements')`)
	var got struct {
		Rows, Links, Timeline, ScenarioRows int
		Operators, Total, Binding, Residual string
		OK, Warn, Hidden, Shared, Gated     bool
	}
	e.js(`(() => ({Rows:document.querySelectorAll('.kr-waterfall tbody tr').length,
		Links:document.querySelectorAll('.kr-waterfall a[href^="#/node/"]').length,
		Operators:[...document.querySelectorAll('.kr-waterfall .kr-operator')].map(e=>e.textContent).join('|'),
		Total:document.querySelector('.kr-waterfall .kr-total th').textContent,
		Timeline:document.querySelectorAll('.kr-period').length,
		ScenarioRows:document.querySelectorAll('.kr-scenario-table tbody tr').length,
		Binding:document.querySelector('.kr-binding').dataset.scenario,
		Residual:document.querySelector('.kr-movements .kr-total .kr-note').textContent,
		OK:!document.querySelector('#gallery-ok .note'),Warn:!!document.querySelector('#gallery-warn .note.muted'),
		Hidden:document.querySelector('.kr-members').hidden,
		Shared:!!document.querySelector('.kr-node.shared[data-node=snapshot]'),Gated:!!document.querySelector('.kr-node.gated[data-state=skipped]')
	}))()`, &got)
	if got.Rows != 4 || got.Links != 12 || got.Operators != "|+|+|=" || got.Total != "TP" {
		t.Errorf("waterfall: %+v", got)
	}
	if got.Timeline != 5 || got.ScenarioRows != 9 || got.Binding != "4" || got.Residual != "residual 0.0" || !got.OK || !got.Warn || !got.Hidden || !got.Shared || !got.Gated {
		t.Errorf("reporting components: %+v", got)
	}
	var fidelity bool
	e.js(`(async()=>{
	 const k=await import('/kit.js');
	 const table=k.waterfall({rows:[{label:'Exact',current:1.2345678901234567},{label:'Missing',current:null},{label:'Zero',current:0}]});
	 const cells=table.querySelectorAll('td.kr-number');
	 const quiet=k.requirementsNote({sentence:'Some results are unavailable.'});
	 const movement=k.movementsTable({showBasisName:false,components:['TP'],rows:[{label:'model_setup',name:'Model and methodology changes',values:{TP:1.2345678901234567}}]});
	 return cells[0].textContent==='1.23456789012' && cells[0].dataset.value==='1.2345678901234567' && cells[0].title==='1.2345678901234567'
	  && !cells[1].hasAttribute('data-value') && !cells[1].hasAttribute('title') && cells[2].dataset.value==='0'
	  && !quiet.querySelector('a,table,.tag') && quiet.textContent==='Some results are unavailable.'
	  && movement.querySelectorAll('thead th').length===2 && movement.querySelector('tbody th').textContent==='Model and methodology changes'
	  && movement.querySelector('tbody tr').dataset.movement==='model_setup' && movement.querySelector('td').dataset.value==='1.2345678901234567';
	})()`, &fidelity)
	if !fidelity {
		t.Error("reporting values lost exact readback or an unlinked requirement rendered an action")
	}
	e.clickSel(".kr-fanout")
	e.wait(`!document.querySelector('.kr-members').hidden && document.querySelector('.kr-fanout').getAttribute('aria-expanded') === 'true'`)
	e.clickSel("[data-node=block1] .kr-node-link")
	e.wait(`document.getElementById('main').dataset.clickedNode === 'block1'`)
	e.clickSel(".kr-fanout")
	e.wait(`document.querySelector('.kr-members').hidden`)
	// Presentation never silently drops a nonzero reconciliation residual.
	e.js(`(async()=>{const {movementsTable}=await import('/kit.js');document.getElementById('gallery-movements').append(movementsTable({rows:[{label:'Closing',closing:true,residual:0.1}]}));})()`, nil)
	e.wait(`[...document.querySelectorAll('.kr-movements .kr-total .kr-note')].some(n=>n.textContent==='residual 0.1')`)
	e.kitShot("VB02_1a_reporting_gallery")
	e.noErrors("reporting kit")
}
