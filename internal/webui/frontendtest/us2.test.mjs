import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkView } from './view_linker.mjs';

class Node {
  constructor(tag, doc) { this.tagName=tag; this.doc=doc; this.children=[]; this.listeners=new Map(); this.attrs={}; this.dataset={}; this.hidden=false; this.value=''; }
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent=this; this.children.push(child); } }
  replaceChildren(...children) { for(const child of this.children)if(typeof child!=='string')child.parent=null; this.children=[]; this.append(...children); }
  set textContent(text) { this.text=String(text); this.children=[]; }
  get textContent() { return (this.text??'')+this.children.map(c=>typeof c==='string'?c:c.textContent).join(''); }
  setAttribute(k,v) { this.attrs[k]=String(v); if(k==='id')this.id=v; if(k==='value')this.value=String(v); if(k==='class')this.className=v; }
  addEventListener(k,fn) { this.listeners.set(k,fn); }
  dispatch(k) { this.listeners.get(k)?.({target:this,preventDefault(){}}); }
  focus() { this.doc.activeElement=this; }
  showModal() { this.open=true; }
  close() { this.open=false; this.dispatch('close'); }
  get isConnected() { return this===this.doc || Boolean(this.parent?.isConnected); }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  querySelectorAll(selector) { const match=n=>selector[0]==='#'?n.id===selector.slice(1):selector[0]==='.'?n.className?.split(' ').includes(selector.slice(1)):n.tagName===selector; return this.children.filter(c=>typeof c!=='string').flatMap(c=>[...(match(c)?[c]:[]),...c.querySelectorAll(selector)]); }
}
const flush=()=>new Promise(resolve=>setImmediate(resolve));
async function setup(view) {
 const document=new Node('document'); document.doc=document; document.createElement=tag=>new Node(tag,document); document.createElementNS=(_ns,tag)=>new Node(tag,document);
 const context=vm.createContext({document,AbortController,URLSearchParams,console,setTimeout,clearTimeout});
 const app=new vm.SyntheticModule(['el'],function(){this.setExport('el',(tag,attrs={},...children)=>{const node=document.createElement(tag);for(const [k,v]of Object.entries(attrs)){if(k==='text')node.textContent=v;else if(k==='class')node.className=v;else if(k==='dataset')Object.assign(node.dataset,v);else node.setAttribute(k,v);}node.append(...children.flat());return node;});},{context});await app.link(()=>{});await app.evaluate();
 const mod=new vm.SourceTextModule(await readFile(new URL(`../static/views/${view}.js`,import.meta.url),'utf8'),{context});await linkView(mod,app,context,view);await mod.evaluate();
 const calls=[];const api={post(path,body,options){return request(path,body,options);},get(path,options){return request(path,null,options);}};
 function request(path,body,options){let resolve,reject;const promise=new Promise((yes,no)=>{resolve=yes;reject=no;});calls.push({path,body,options,resolve,reject});return promise;}
 const listeners=new Map();const stream={on(name,fn){listeners.set(name,fn);return()=>listeners.delete(name);}};
 const container=document.createElement('div');document.append(container);const mounted=mod.namespace.mount(container,{api,stream});
 return{container,calls,mounted,document,emit:(name,data)=>listeners.get(name)?.(data)};
}
const costPage=text=>({rows:[{id:text,type:'aws:ec2:Instance',costDisplay:'$12.34',currency:'USD',trendPoints:'0,28 12,0',canDetail:true}],results:[],totalDisplay:'$12.34',summary:{currency:'USD'},page:1,totalPages:1});
const recPage=text=>({items:[{id:text,resourceId:text,type:'Resize',description:'Smaller',status:'Active'}],itemSavings:['12.34 USD'],summary:{total_count:1},savingsDisplay:'12.34 USD',actions:[],page:1,totalPages:1});

test('cost grouping and tag changes refetch; date alias is absent',async()=>{
 const t=await setup('cost');assert.equal(t.calls[0].path,'/api/cost/actual/query');
 const group=t.container.querySelector('#cost-group');assert.deepEqual(group.children.map(n=>n.attrs.value),['','resource','type','provider','daily','monthly']);
 group.value='provider';group.dispatch('change');assert.equal(t.calls.at(-1).body.groupBy,'provider');
 const tag=t.container.querySelector('#cost-tag');tag.value='env=prod';t.container.querySelector('form').dispatch('submit');assert.equal(t.calls.at(-1).body.tag,'env=prod');
 t.mounted.unmount();assert.equal(t.calls.at(-1).options.signal.aborted,true);
});

test('cost stale results cannot replace newer query and loading retries on ready',async()=>{
 const t=await setup('cost');
 assert.equal(t.calls[0].path,'/api/cost/actual/query');
 assert.match(t.calls[1].path,/^\/api\/history\/view/);
 t.calls[0].reject(Object.assign(new Error('loading'),{status:503}));await flush();t.emit('ready',{});
 const retry=t.calls.at(-1);
 assert.equal(retry.path,'/api/cost/actual/query');
 const group=t.container.querySelector('#cost-group');group.value='type';group.dispatch('change');
 const newest=t.calls.at(-1);
 newest.resolve(costPage('newest'));await flush();
 retry.resolve(costPage('stale'));await flush();
 assert.match(t.container.textContent,/newest/);assert.doesNotMatch(t.container.textContent,/stale/);t.mounted.unmount();
});

test('recommendations include dismissed refetches and renders server summary',async()=>{
 const t=await setup('recommendations');const toggle=t.container.querySelector('#recommendations-dismissed');toggle.checked=true;toggle.dispatch('change');assert.equal(t.calls.at(-1).body.includeDismissed,true);
 t.calls.at(-1).resolve(recPage('active'));await flush();assert.match(t.container.textContent,/12.34 USD/);assert.equal(t.container.querySelectorAll('button').some(n=>/^(Dismiss|Undismiss)$/.test(n.textContent)),false);t.mounted.unmount();
});

test('recommendation detail restores focus and ignores late results after close',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('rec'));await flush();
 const launcher=t.container.querySelector('.detail-button');launcher.focus();launcher.dispatch('click');assert.match(t.calls.at(-1).path,/item\?id=rec/);
 const dialog=t.container.querySelector('dialog');dialog.close();assert.equal(t.document.activeElement,launcher);
 t.calls.at(-1).resolve({item:{description:'late'},savingsDisplay:'10.00 USD'});await flush();assert.doesNotMatch(dialog.textContent,/late/);t.mounted.unmount();
});

test('recommendation detail shows Declared at after Resource, or the server note',async()=>{
 const help='Where this resource is declared in the program.';
 const openDetail=async(detail)=>{
  const t=await setup('recommendations');t.calls[0].resolve(recPage('rec'));await flush();
  t.container.querySelector('.detail-button').dispatch('click');
  t.calls.at(-1).resolve({item:{id:'rec',resourceId:'i-1',description:'Smaller',status:'Active'},savingsDisplay:'1.00 USD',actionDisplay:'Rightsize',...detail});await flush();
  const list=t.container.querySelector('dialog').querySelectorAll('dl').at(-1);
  return{t,list,labels:list.querySelectorAll('dt').map(dt=>dt.querySelector('.declared-at-label')?.textContent??dt.textContent)};
 };
 const located=await openDetail({declaredAt:'infra/<b>web/index.ts:12'});
 assert.deepEqual(located.labels.slice(0,2),['Resource','Declared at']);
 const term=located.list.querySelectorAll('dt')[1];
 assert.equal(term.attrs.title,help);assert.match(term.querySelector('.visually-hidden').textContent,/Where this resource is declared/);
 const path=located.list.querySelector('.declared-at');
 assert.equal(path.textContent,'infra/<b>web/index.ts:12');
 assert.deepEqual(path.children.map(c=>typeof c==='string'?c:c.tagName),['infra','/','wbr','<b>web','/','wbr','index.ts:12']);
 assert.equal(path.querySelector('b'),undefined);
 located.t.mounted.unmount();

 const missing=await openDetail({declaredAtNote:'No recorded location.'});
 assert.deepEqual(missing.labels.slice(0,2),['Resource','Declared at']);
 assert.equal(missing.list.querySelector('.declared-at-note').textContent,'No recorded location.');
 missing.t.mounted.unmount();

 const bare=await openDetail({});
 assert.equal(bare.labels.includes('Declared at'),false);
 bare.t.mounted.unmount();
});

for (const view of ['cost','recommendations']) {
 test(`${view} detail close does not steal focus the user already moved`,async()=>{
  const t=await setup(view);const makePage=view==='cost'?costPage:recPage;
  t.calls[0].resolve(makePage('same'));await flush();const launcher=t.container.querySelector('.detail-button');launcher.focus();launcher.dispatch('click');
  const elsewhere=t.document.createElement('a');t.document.append(elsewhere);elsewhere.focus();
  t.container.querySelector('dialog').close();assert.equal(t.document.activeElement,elsewhere);t.mounted.unmount();
 });
}
for (const view of ['cost','recommendations']) {
 test(`${view} detail close focuses the replacement launcher or filter`,async()=>{
  const t=await setup(view);const makePage=view==='cost'?costPage:recPage;
  t.calls[0].resolve(makePage('same'));await flush();const launcher=t.container.querySelector('.detail-button');launcher.dispatch('click');
  t.emit('ready',{});t.calls.at(-1).resolve(makePage('same'));await flush();const replacement=t.container.querySelector('.detail-button');t.container.querySelector('dialog').close();assert.equal(t.document.activeElement,replacement);
  replacement.dispatch('click');t.emit('ready',{});t.calls.at(-1).resolve(view==='cost'?{...costPage('x'),rows:[]}:{...recPage('x'),items:[]});await flush();t.container.querySelector('dialog').close();assert.equal(t.document.activeElement,t.container.querySelector(`#${view}-filter`));t.mounted.unmount();
 });
}

test('cost detail keeps successful rendered group and tag during pending edits',async()=>{
 const t=await setup('cost');t.calls[0].resolve(costPage('initial'));await flush();
 const group=t.container.querySelector('#cost-group');const tag=t.container.querySelector('#cost-tag');const filter=t.container.querySelector('#cost-filter');group.value='provider';tag.value='env=prod';filter.value='web';group.dispatch('change');t.calls.at(-1).resolve(costPage('grouped'));await flush();
 group.value='type';tag.value='env=next';filter.value='next';group.dispatch('change');const launcher=t.container.querySelector('.detail-button');launcher.dispatch('click');
 let path=new URL(t.calls.at(-1).path,'http://localhost');assert.equal(path.searchParams.get('groupBy'),'provider');assert.equal(path.searchParams.get('tag'),'env=prod');assert.equal(path.searchParams.get('filter'),'web');
 t.container.querySelector('dialog').close();tag.value='env=uncommitted';launcher.dispatch('click');path=new URL(t.calls.at(-1).path,'http://localhost');assert.equal(path.searchParams.get('tag'),'env=prod');t.mounted.unmount();
});

test('time aggregates offer cost and period sorts only',async()=>{
 const t=await setup('cost');const sort=t.container.querySelector('#cost-sort');sort.value='delta';const group=t.container.querySelector('#cost-group');group.value='daily';group.dispatch('change');assert.equal(t.calls.at(-1).body.sort,'cost');assert.equal(sort.children.find(n=>n.attrs.value==='type').disabled,true);assert.equal(sort.children.find(n=>n.attrs.value==='delta').disabled,true);assert.equal(sort.children.find(n=>n.attrs.value==='name').disabled,false);t.mounted.unmount();
});

test('cost basis is sent with the query and the detail, and the server warning is shown',async()=>{
 const t=await setup('cost');
 const basis=t.container.querySelector('#cost-basis');
 assert.deepEqual(basis.children.map(n=>[n.attrs.value,n.textContent]),[['', 'Calculated'],['billed','Billed']]);
 assert.equal(t.calls[0].body.basis,'');
 basis.value='billed';basis.dispatch('change');
 assert.equal(t.calls.at(-1).body.basis,'billed');
 t.calls.at(-1).resolve({...costPage('vm'),warnings:['Warning: costs after 2026-12-14 are calculated, not a bill.']});await flush();
 assert.match(t.container.textContent,/Warning: costs after 2026-12-14 are calculated, not a bill\./);
 t.container.querySelector('.detail-button').dispatch('click');
 const path=new URL(t.calls.at(-1).path,'http://localhost');
 assert.equal(path.searchParams.get('basis'),'billed');
 t.calls.at(-1).resolve({result:{resourceId:'vm',resourceType:'aws:ec2:Instance'},billedDisplay:'$2.75 USD',calculatedDisplay:'$0.52 USD',billedThrough:'2026-12-14',calculatedNote:'Billed through 2026-12-14; the rest is calculated, not a bill.'});await flush();
 const dialog=t.container.querySelector('dialog').textContent;
 for (const text of ['$2.75 USD','$0.52 USD','2026-12-14','Billed through 2026-12-14; the rest is calculated, not a bill.']) assert.ok(dialog.includes(text),text);
 t.mounted.unmount();
});

test('cost renders shared summary, provider subtotals and complete formatted detail',async()=>{
 const t=await setup('cost');t.calls[0].resolve({...costPage('vm'),summaryDisplay:{totalDisplay:'$12.35',resourceCount:2,recommendationCount:3,providers:[{name:'aws',costDisplay:'$12.35',shareDisplay:'100.0%'}],carbonEquivalency:'Equivalent to 2 miles'},rows:[{...costPage('vm').rows[0],providersDisplay:'aws:$12'}]});await flush();
 for(const text of ['Resources: 2','Recommendations: 3','aws: $12.35 (100.0%)','Equivalent to 2 miles','aws:$12'])assert.ok(t.container.textContent.includes(text),text);
 t.container.querySelector('.detail-button').dispatch('click');t.calls.at(-1).resolve({result:{resourceId:'vm',resourceType:'aws:ec2:Instance'},provider:'aws',periodDisplay:'2026-10-01 - 2026-10-03',monthlyDisplay:'$12.35 USD',hourlyDisplay:'$0.0169 USD',deltaDisplay:'+$2.00 ↑',breakdown:[{name:'compute',costDisplay:'$12.3456'}],sustainabilityDisplay:[{name:'carbon',value:'0.23 kgCO2e'}],recommendations:[{actionDisplay:'Rightsize',recommendation:{type:'RIGHTSIZE',description:'Smaller',reasoning:['Verify memory']},savingsDisplay:'$2.00 USD'}],notesDisplay:'Provider detail error'});await flush();
 for(const text of ['aws:ec2:Instance','Provider: aws','2026-10-01 - 2026-10-03','$0.0169 USD','+$2.00 ↑','$12.3456','0.23 kgCO2e','[Rightsize] Smaller','Verify memory','Provider detail error'])assert.ok(t.container.querySelector('dialog').textContent.includes(text),text);t.mounted.unmount();
});

test('recommendations show the server anomaly overspend only when present',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve({...recPage('rec'),overspendDisplay:'$120.00 USD'});await flush();assert.match(t.container.textContent,/Anomaly overspend: \$120\.00 USD/);t.mounted.unmount();
 const u=await setup('recommendations');u.calls[0].resolve(recPage('rec'));await flush();assert.doesNotMatch(u.container.textContent,/Anomaly overspend/);u.mounted.unmount();
});
test('recommendations render shared action labels and exact scorer strings',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve({...recPage('rec'),itemActions:['Rightsize'],actions:[{action:'RAW_ENUM',actionDisplay:'Rightsize',count:1,savingsDisplay:'$2.00 USD'}]});await flush();assert.match(t.container.textContent,/Rightsize/);assert.doesNotMatch(t.container.textContent,/RAW_ENUM/);
 t.container.querySelector('.detail-button').dispatch('click');t.calls.at(-1).resolve({item:{description:'Smaller',scores:{risk:0.2}},actionDisplay:'Rightsize',savingsDisplay:'$2.00 USD',scoreDisplay:[{name:'Risk',value:'0.20'},{name:'False positive',value:'-'}]});await flush();assert.match(t.container.querySelector('dialog').textContent,/Risk0.20False positive-/);t.mounted.unmount();
});

async function openRecommendation(){
 const t=await setup('recommendations');t.calls[0].resolve(recPage('rec'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');t.calls.at(-1).resolve({item:{description:'Smaller'},actionDisplay:'Rightsize',savingsDisplay:'$2.00 USD'});await flush();
 return t;
}

test('recommendation lifecycle renders events in returned order with warnings',async()=>{
 const t=await openRecommendation();const call=t.calls.at(-1);
 assert.match(call.path,/^\/api\/recommendations\/history\?id=rec&/);
 call.resolve({events:[{timestamp:'2026-10-02T00:00:00Z',action:'snoozed',reason:'later',custom_reason:'after launch',expires_at:'2026-11-01T00:00:00Z',actor:'ana'},{timestamp:'2026-10-01T00:00:00Z',action:'dismissed',reason:'n/a'}],warnings:['aws: recommendation history unavailable']});await flush();
 const dialog=t.container.querySelector('dialog');
 const rows=dialog.querySelectorAll('tbody')[0].children.map(r=>r.children.map(c=>c.textContent));
 assert.deepEqual(rows,[['2026-10-02T00:00:00Z','snoozed','ana','later: after launch','2026-11-01T00:00:00Z'],['2026-10-01T00:00:00Z','dismissed','','n/a','']]);
 assert.match(dialog.textContent,/Recommendation lifecycle/);
 const alert=dialog.querySelectorAll('.error-banner')[0];assert.equal(alert.hidden,false);assert.equal(alert.textContent,'aws: recommendation history unavailable');
 assert.equal(dialog.querySelector('section').attrs['aria-labelledby'],'recommendation-lifecycle-title');
 assert.equal(dialog.querySelectorAll('.table-wrap')[0].attrs.tabindex,'0');
 assert.equal(dialog.querySelectorAll('.table-wrap')[0].attrs.role,'region');
 t.mounted.unmount();
});

test('recommendation lifecycle shows a plain empty state',async()=>{
 const t=await openRecommendation();t.calls.at(-1).resolve({events:[],warnings:[]});await flush();
 const dialog=t.container.querySelector('dialog');
 assert.match(dialog.textContent,/No lifecycle has been recorded/);assert.equal(dialog.querySelectorAll('table').length,0);assert.equal(dialog.querySelectorAll('.error-banner')[0].hidden,true);
 t.mounted.unmount();
});

test('a recommendation without an id shows the empty lifecycle without a history request',async()=>{
 const t=await setup('recommendations');const page=recPage('res');page.items[0].id='';t.calls[0].resolve(page);await flush();
 t.container.querySelector('.detail-button').dispatch('click');t.calls.at(-1).resolve({item:{description:'Smaller'},actionDisplay:'Rightsize',savingsDisplay:'$2.00 USD'});await flush();
 assert.equal(t.calls.some(c=>c.path.startsWith('/api/recommendations/history')),false);
 const dialog=t.container.querySelector('dialog');
 assert.match(dialog.textContent,/No lifecycle has been recorded/);assert.equal(dialog.querySelectorAll('.error-banner')[0].hidden,true);
 t.mounted.unmount();
});

for (const [status,message] of [[404,'recommendation not found'],[502,'recommendation history unavailable']]) {
 test(`recommendation lifecycle ${status} shows the fixed error and no rows`,async()=>{
  const t=await openRecommendation();t.calls.at(-1).reject(Object.assign(new Error(message),{status}));await flush();
  const dialog=t.container.querySelector('dialog');
  assert.equal(dialog.querySelectorAll('.error-banner')[0].textContent,message);assert.equal(dialog.querySelectorAll('table').length,0);
  t.mounted.unmount();
 });
}

test('closing the detail returns focus to the launcher and drops a late lifecycle reply',async()=>{
 const t=await openRecommendation();const call=t.calls.at(-1);const launcher=t.container.querySelector('.detail-button');
 t.container.querySelector('dialog').close();assert.ok(t.document.activeElement===launcher);
 call.resolve({events:[{timestamp:'x',action:'dismissed',reason:'r'}],warnings:[]});await flush();
 assert.equal(t.container.querySelector('dialog').querySelectorAll('table').length,0);t.mounted.unmount();
});

test('a spot recommendation shows the server-built badge in the action cell and the detail',async()=>{
 const t=await setup('recommendations');const page=recPage('spot');page.items.push({id:'plain',resourceId:'plain',type:'Resize',description:'Smaller',status:'Active'});
 page.itemSavings.push('1.00 USD');page.itemActions=['Modify','Resize'];page.itemSpot=['SPOT · risk 0.12',''];t.calls[0].resolve(page);await flush();
 const badges=t.container.querySelectorAll('.spot-badge');assert.equal(badges.length,1);assert.equal(badges[0].textContent,'SPOT · risk 0.12');
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({item:{id:'spot',description:'Move to spot'},actionDisplay:'Modify',savingsDisplay:'$62.00 USD',spotDisplay:'SPOT · risk unknown'});await flush();
 const dialog=t.container.querySelector('dialog');const detailBadge=dialog.querySelector('.spot-badge');
 assert.equal(detailBadge.textContent,'SPOT · risk unknown');assert.match(dialog.textContent,/Pricing:/);t.mounted.unmount();
});

test('the recommendation detail shows the server-built impact only when there is one',async()=>{
 for(const impactDisplay of ['carbon -400 gCO2e (billed->estimated)',undefined]){
  const t=await setup('recommendations');t.calls[0].resolve(recPage('vm'));await flush();
  t.container.querySelector('.detail-button').dispatch('click');
  t.calls.at(-1).resolve({item:{id:'vm',description:'Resize'},actionDisplay:'Resize',savingsDisplay:'$1.00 USD',impactDisplay});await flush();
  const text=t.container.querySelector('dialog').textContent;
  if(impactDisplay)assert.ok(text.includes(`Impact: ${impactDisplay}`));else assert.doesNotMatch(text,/Impact:/);
  t.mounted.unmount();
 }
});

test('a commitment that outlasts support warns in its row and its detail',async()=>{
 const t=await setup('recommendations');const page=recPage('sp');page.items[0].supportWarning='ends 2027-06-01';
 page.items.push({id:'plain',resourceId:'plain',type:'Resize',description:'Smaller',status:'Active'});page.itemSavings.push('1.00 USD');
 t.calls[0].resolve(page);await flush();
 assert.equal(t.container.textContent.match(/Warning: ends 2027-06-01/g).length,1);
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({item:{id:'sp',description:'Buy',supportWarning:'ends 2027-06-01'},actionDisplay:'Purchase',savingsDisplay:'$1.00 USD'});await flush();
 assert.match(t.container.querySelector('dialog').textContent,/Warning: ends 2027-06-01/);t.mounted.unmount();
});

test('the action cell keeps the badge with its label and the resource shows the server-built name',async()=>{
 const t=await setup('recommendations');const page=recPage('urn:pulumi:dev::p::aws:ec2/instance:Instance::web');
 page.itemNames=['web'];page.itemActions=['Modify'];page.itemSpot=['SPOT · risk 0.12'];t.calls[0].resolve(page);await flush();
 const button=t.container.querySelector('.detail-button');assert.equal(button.textContent,'web');assert.equal(button.attrs.title,'urn:pulumi:dev::p::aws:ec2/instance:Instance::web');
 const cell=t.container.querySelector('.rec-action');assert.equal(cell.textContent,'Modify SPOT · risk 0.12');assert.equal(cell.querySelectorAll('.spot-badge').length,1);t.mounted.unmount();
});

test('the resource falls back to the raw id when the page has no itemNames',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('i-0abc'));await flush();
 assert.equal(t.container.querySelector('.detail-button').textContent,'i-0abc');t.mounted.unmount();
});

test('the detail separates the spot risk from the scorer risk',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('spot'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({item:{id:'spot',description:'Move to spot'},actionDisplay:'Modify',savingsDisplay:'$62.00 USD',spotDisplay:'SPOT · risk 0.12',scoreDisplay:[{name:'Risk',value:'0.20'}]});await flush();
 const dialog=t.container.querySelector('dialog');const note=dialog.querySelector('.detail-note');
 assert.match(note.textContent,/chance the spot capacity is interrupted/);assert.match(note.textContent,/scorer's Risk signal/);
 assert.match(dialog.textContent,/Pricing: SPOT · risk 0\.12/);t.mounted.unmount();
});

test('the spot risk note leaves out the scorer when no scores exist',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('spot'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({item:{id:'spot',description:'Move to spot'},actionDisplay:'Modify',savingsDisplay:'$62.00 USD',spotDisplay:'SPOT · risk unknown'});await flush();
 const note=t.container.querySelector('dialog').querySelector('.detail-note');
 assert.match(note.textContent,/chance the spot capacity is interrupted/);assert.doesNotMatch(note.textContent,/scorer/);t.mounted.unmount();
});

test('a plain recommendation detail has no spot risk note',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('plain'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({item:{id:'plain',description:'Smaller'},actionDisplay:'Rightsize',savingsDisplay:'$2.00 USD'});await flush();
 assert.equal(t.container.querySelector('dialog').querySelectorAll('.detail-note').length,0);t.mounted.unmount();
});

test('a recommendation page without itemSpot renders no badge',async()=>{
 const t=await setup('recommendations');t.calls[0].resolve(recPage('rec'));await flush();
 assert.equal(t.container.querySelectorAll('.spot-badge').length,0);t.mounted.unmount();
});

test('a linked spot recommendation in the cost detail shows the server-built badge',async()=>{
 const t=await setup('cost');t.calls[0].resolve(costPage('vm'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({result:{resourceId:'vm'},breakdown:[],sustainabilityDisplay:[],recommendations:[{recommendation:{type:'MODIFY',description:'Move to spot'},savingsDisplay:'$62.00 USD',spotDisplay:'SPOT · risk 0.12'},{recommendation:{type:'RIGHTSIZE',description:'Smaller'},savingsDisplay:'$2.00 USD'}]});await flush();
 const badges=t.container.querySelectorAll('.spot-badge');assert.equal(badges.length,1);assert.equal(badges[0].textContent,'SPOT · risk 0.12');t.mounted.unmount();
});

test('a linked cost recommendation shows the action display string, never the raw enum',async()=>{
 const t=await setup('cost');t.calls[0].resolve(costPage('vm'));await flush();
 t.container.querySelector('.detail-button').dispatch('click');
 t.calls.at(-1).resolve({result:{resourceId:'vm'},breakdown:[],sustainabilityDisplay:[],recommendations:[{recommendation:{type:'RECOMMENDATION_ACTION_TYPE_MODIFY',description:'Move to spot'},actionDisplay:'Modify',savingsDisplay:'$62.00 USD',spotDisplay:'SPOT · risk 0.12'},{recommendation:{type:'RECOMMENDATION_ACTION_TYPE_RIGHTSIZE',description:'Smaller'}}]});await flush();
 const text=t.container.querySelector('dialog').textContent;
 assert.match(text,/\[Modify\] Move to spot \(\$62\.00 USD\/mo savings\) SPOT · risk 0\.12/);
 assert.doesNotMatch(text,/RECOMMENDATION_ACTION_TYPE/);assert.match(text,/Smaller/);t.mounted.unmount();
});

const pieces=node=>node.children.map(c=>typeof c==='string'?c:`<${c.tagName}>`);
test('a cost row keeps the full URN and type as text with breaks after separators',async()=>{
 const urn='urn:pulumi:dev::app::my:component:Service$aws:ec2/instance:Instance::web-server';
 const t=await setup('cost');const page=costPage(urn);page.rows[0].type='aws:ec2/instance:Instance';t.calls[0].resolve(page);await flush();
 const button=t.container.querySelector('.detail-button');
 assert.equal(button.textContent,urn);assert.equal(button.dataset.id,urn);
 assert.deepEqual(pieces(button).slice(-3),['Instance::','<wbr>','web-server']);
 const type=t.container.querySelector('tbody').querySelectorAll('td')[1];
 assert.equal(type.textContent,'aws:ec2/instance:Instance');
 assert.deepEqual(pieces(type),['aws:','<wbr>','ec2/','<wbr>','instance:','<wbr>','Instance']);
 t.mounted.unmount();
});
for (const [view,label] of [['cost','Scrollable actual costs'],['recommendations','Scrollable recommendations']]) {
 test(`${view} table scroller is a named region the keyboard can reach`,async()=>{
  const t=await setup(view);const wrap=t.container.querySelector('.table-wrap');
  assert.equal(wrap.attrs.tabindex,'0');assert.equal(wrap.attrs.role,'region');assert.equal(wrap.attrs['aria-label'],label);t.mounted.unmount();
 });
}
