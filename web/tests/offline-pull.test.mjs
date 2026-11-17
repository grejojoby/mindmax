import test from 'node:test';
import assert from 'node:assert/strict';
import { pullChanges, validatePullPage, resolveChanges } from '../src/offline/pull.ts';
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
