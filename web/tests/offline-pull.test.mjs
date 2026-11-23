import test from 'node:test';
import assert from 'node:assert/strict';
import { pullChanges, validatePullPage, resolveChanges, resyncFrom, resyncCachedChanges, ResyncRequired } from '../src/offline/pull.ts';
const profile={scope:'["u","w"]',user:{id:'u',name:'User'},workspace:{id:'w',name:'Workspace'},enabled:true,locked:false};
const change={cursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1',noteId:'aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa',kind:'upsert',revision:1};
const session=async()=>({user:profile.user,workspace:profile.workspace});
const page={changes:[change],nextCursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1',hasMore:false};
test('validates pages and refuses mismatched checkpoints',()=>{
 assert.throws(()=>validatePullPage({...page,nextCursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.2'}));
 assert.throws(()=>validatePullPage({...page,changes:[{...change,kind:'delete'}]}));
 assert.throws(()=>validatePullPage({changes:[],nextCursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.1',hasMore:true}));
});
test('checks identity and passes the scoped request and checkpoint to an atomic applier',async()=>{
 let applied=0;
 const result=await pullChanges({profile,after:null,active:()=>true,session,get:async(path,init)=>{assert.equal(path,'/api/v1/sync/changes?limit=100');assert.equal(init.headers['X-Mindmax-User'],'u');return page;},apply:async(value,expected)=>{assert.equal(expected,null);assert.deepEqual(value,page);applied++;}});
 assert.equal(result,'complete');assert.equal(applied,1);
});
test('does not request or apply data for another identity or lost writer lock',async()=>{
 let called=false;
 const result=await pullChanges({profile,after:null,active:()=>true,session:async()=>({user:{id:'other'},workspace:profile.workspace}),get:async()=>{called=true;},apply:async()=>{called=true;}});
 assert.equal(result,'identity');assert.equal(called,false);
 let active=true;
 assert.equal(await pullChanges({profile,after:null,active:()=>active,session,get:async()=>{active=false;return page;},apply:async()=>{called=true;}}),'stopped');assert.equal(called,false);
});
test('failed application is propagated without declaring a checkpoint',async()=>{
 await assert.rejects(pullChanges({profile,after:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.0',active:()=>true,session,get:async()=>page,apply:async()=>{throw new Error('disk failed');}}),/disk failed/);
});
test('rejects noncanonical, cross-scope and out-of-order cursors',()=>{
 const second={...change,cursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.2'};
 assert.throws(()=>validatePullPage({changes:[second,change],nextCursor:change.cursor,hasMore:false}));
 assert.throws(()=>validatePullPage({...page,nextCursor:'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.1'}));
 assert.throws(()=>validatePullPage({...page,changes:[{...change,cursor:'aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa.01'}]}));
 assert.throws(()=>validatePullPage(page,'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.0'));
});

const cached={note:{id:change.noteId,title:'old',revision:1,updatedAt:'2026-11-17T00:00:00Z',schemaVersion:1,content:{type:'doc',content:[]}},dirty:false,pending:null,conflict:null};
test('resolves stale upsert to current trash and stale trash to current restore',async()=>{
 const deleted=await resolveChanges([change],[cached],()=>null,()=>true,async()=>({kind:'trash',noteId:change.noteId,revision:2}));
 assert.deepEqual(deleted,[{kind:'trash',noteId:change.noteId,revision:2,cursor:change.cursor}]);
 const current={...cached.note,title:'restored',revision:3};
 const restored=await resolveChanges([{...change,kind:'trash',revision:2}],[cached],()=>null,()=>true,async()=>({kind:'upsert',note:current}));
 assert.equal(restored[0].kind,'upsert');assert.deepEqual(restored[0].note,current);
});
test('never advances past unavailable, mismatched or stale current state',async()=>{
 for(const state of [{kind:'trash',noteId:change.noteId,revision:0},{kind:'trash',noteId:'other',revision:2},{kind:'upsert',note:{...cached.note,revision:0}}])
  await assert.rejects(resolveChanges([change],[cached],()=>null,()=>true,async()=>state));
 await assert.rejects(resolveChanges([change],[cached],()=>null,()=>true,async()=>{throw new Error('404');}),/404/);
});
test('preserves dirty notes without a state fetch and defers selected notes',async()=>{
 let calls=0;const get=async()=>{calls++;return {kind:'trash',noteId:change.noteId,revision:2}};
 const result=await resolveChanges([change],[{...cached,dirty:true}],()=>null,()=>true,get);
 assert.equal(calls,0);assert.equal(result.length,1);
 const selected=await resolveChanges([change],[cached],()=>change.noteId,()=>true,get);assert.deepEqual(selected,[change]);assert.equal(calls,0);
});

const A='aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa';
const gone=(over={})=>Object.assign(new Error('Request failed'),{status:410,data:{error:'x',code:'resync-required',reason:'ahead',resumeCursor:A+'.3',...over}});
test('a 410 resync-required in this scope becomes a typed ResyncRequired; anything else is untouched',async()=>{
 const run=(error,after=A+'.9')=>pullChanges({profile,after,active:()=>true,session,get:async()=>{throw error;},apply:async()=>{}});
 await assert.rejects(run(gone()),e=>e instanceof ResyncRequired&&e.resumeCursor===A+'.3');
 for(const bad of [gone({code:'other'}),gone({resumeCursor:'bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.3'}),gone({resumeCursor:'junk'}),gone({resumeCursor:undefined}),Object.assign(new Error('x'),{status:500,data:{}})])
  await assert.rejects(run(bad),e=>!(e instanceof ResyncRequired));
 assert.equal(resyncFrom(gone(),null),null,'a device with no cursor has nothing to resynchronize');
});
const rec=(id,rev,extra={})=>({note:{...cached.note,id,revision:rev,title:'local'+rev},dirty:false,pending:null,conflict:null,...extra});
const N1='11111111-1111-4111-8111-111111111111',N2='22222222-2222-4222-8222-222222222222',N3='33333333-3333-4333-8333-333333333333',N4='44444444-4444-4444-8444-444444444444';
test('resync refreshes clean notes, defers unsent work, keeps notes the server lost, then adopts the cursor',async()=>{
 const records=[rec(N1,1),rec(N2,4,{dirty:true}),rec(N3,2),rec(N4,2,{pending:{mutationId:N4,expectedRevision:2}})];
 const asked=[];let applied=null;
 await resyncCachedChanges(profile,A+'.9',A+'.3',()=>true,()=>null,{
  list:async()=>records,
  getState:async id=>{asked.push(id);if(id===N3){throw Object.assign(new Error('Request failed'),{status:404,data:{}});}return {kind:'upsert',note:{...cached.note,id,revision:2,title:'server'}};},
  apply:async(...args)=>{applied=args;}});
 assert.deepEqual(asked.sort(),[N1,N3],'dirty and pending notes are not looked up or overwritten');
 const [scope,expected,next,updates,,,options]=applied;
 assert.equal(scope,profile.scope);assert.equal(expected,A+'.9');assert.equal(next,A+'.3');assert.deepEqual(options,{reset:true});
 const by=Object.fromEntries(updates.map(u=>[u.noteId,u]));
 assert.equal(by[N1].note.title,'server');assert.equal(by[N1].revision,2);
 assert.equal(by[N3].note.title,'local2','a note the server no longer has keeps its local copy');
 assert.equal(by[N2].revision,1,'unsent notes become markers at the minimum revision');assert.equal(by[N2].note,undefined);
 assert.ok(updates.every(u=>u.cursor===A+'.3'));
});
test('a failed state lookup during resync never applies or moves the cursor',async()=>{
 let applied=false;
 await assert.rejects(resyncCachedChanges(profile,A+'.9',A+'.3',()=>true,()=>null,{list:async()=>[rec(N1,1)],getState:async()=>{throw Object.assign(new Error('x'),{status:503,data:{}});},apply:async()=>{applied=true;}}),/x/);
 assert.equal(applied,false);
});
test('resync accepts a restored server that is older than the cached note and keeps the newer local copy',async()=>{
 let applied=null;
 await resyncCachedChanges(profile,A+'.9',A+'.3',()=>true,()=>null,{list:async()=>[rec(N1,5)],getState:async id=>({kind:'upsert',note:{...cached.note,id,revision:1,title:'older server'}}),apply:async(...args)=>{applied=args;}});
 assert.equal(applied[3][0].note.revision,1,'the update is passed on; the store ignores it because the local copy is newer');
});
