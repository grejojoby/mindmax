import test from 'node:test';
import assert from 'node:assert/strict';
import { SessionError } from '../src/session.ts';
import { canOfferOffline, enableForSession, verifyDeviceSession, clearForSignOut } from '../src/offline/device-session.ts';
const session={setupRequired:false,user:{id:'owner',name:'Owner',email:'ignored@example.invalid'},workspace:{id:'space',name:'Space'}};
const profile={scope:'["owner","space"]',user:{id:'owner',name:'Owner'},workspace:{id:'space',name:'Space'},enabled:true,locked:false};
test('only account/network unavailability offers offline entry; known auth failures do not',()=>{
 assert.equal(canOfferOffline(new Error('Network failure')),true);
 assert.equal(canOfferOffline(new SessionError('Unavailable',503)),true);
 for(const code of [400,401,403,404,409])assert.equal(canOfferOffline(new SessionError('Rejected',code)),false);
});
test('offline enable rechecks exact account/workspace and never enables from cached identity',async()=>{
 const events=[];const storage={lockLastProfile:async()=>events.push('lock'),enableProfile:async(u,w)=>{events.push([u,w]);return profile}};
 const fetcher=async()=>({...session,workspace:{id:'other-space',name:'Other'}});
 await assert.rejects(enableForSession('owner','space',fetcher,storage),/account/);
 assert.deepEqual(events,['lock']);events.length=0;
 assert.deepEqual(await enableForSession('owner','space',async()=>session,storage),profile);
 assert.deepEqual(events,[[session.user,session.workspace]]);
});
test('successful signed-out session locks offline entry without erasing records',async()=>{
 const events=[];const storage={lockLastProfile:async()=>events.push('lock'),verifyProfile:async(...ids)=>{events.push(ids);return profile}};
 assert.equal(await verifyDeviceSession({...session,user:null,workspace:null},storage),null);
 assert.deepEqual(events,['lock']);events.length=0;
 assert.deepEqual(await verifyDeviceSession(session,storage),profile);
 assert.deepEqual(events,[['owner','space']]);
});
test('sign-out refuses every kind of unsent record and clears only clean matching scope',async()=>{
 const events=[];let records=[];
 const storage={profileFor:async()=>profile,listRecords:async scope=>{events.push(['list',scope]);return records},clearProfile:async scope=>events.push(['clear',scope])};
 for(const record of [{dirty:true,pending:null,conflict:null},{dirty:false,pending:{},conflict:null},{dirty:false,pending:null,conflict:{}}]){
  records=[record];await assert.rejects(clearForSignOut('owner','space',storage),/unsent/);assert.ok(!events.some(e=>e[0]==='clear'));events.length=0;
 }
 records=[];await clearForSignOut('owner','space',storage);assert.deepEqual(events,[['list',profile.scope],['clear',profile.scope]]);
});
