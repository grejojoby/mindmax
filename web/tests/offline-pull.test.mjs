import test from 'node:test';
import assert from 'node:assert/strict';
import { pullChanges, validatePullPage } from '../src/offline/pull.ts';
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
