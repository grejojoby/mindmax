import test from 'node:test';
import assert from 'node:assert/strict';
import {validHistory, validTrash, prepareRecovery, sendRecovery, historyPreview, trashPage} from '../src/notes/recovery-api.ts';
const id = '00000000-0000-4000-8000-000000000001';
const other = '00000000-0000-4000-8000-000000000002';
const summary = (revision=1,noteID=id) => ({id:noteID,title:'Note',revision,updatedAt:'2026-11-17T00:00:00Z'});
const note = {...summary(5),schemaVersion:1,content:{type:'doc',content:[]}};
test('history is bounded, same note and strictly descending',()=>{
 assert.ok(validHistory({versions:[summary(4),summary(2)],limit:20},id));
 for(const versions of [[summary(2),summary(4)],[summary(2),summary(2)],[summary(4,other)],Array.from({length:21},(_,i)=>summary(30-i))]) assert.ok(!validHistory({versions,limit:20},id));
 assert.ok(!validHistory({versions:[],limit:21},id));
});
test('trash validates deletion timestamps, UUID ordering, bounds and cursor',()=>{
 const a={...summary(),deletedAt:'2026-11-17T00:00:00Z'},b={...a,id:other};
 assert.ok(validTrash({notes:[a,b],nextCursor:other}));
 for(const page of [{notes:[b,a],nextCursor:null},{notes:[a,a],nextCursor:null},{notes:[a],nextCursor:other},{notes:[{...a,deletedAt:'bad'}],nextCursor:null},{notes:Array(51).fill(a),nextCursor:null}]) assert.ok(!validTrash(page));
 assert.ok(!validTrash({notes:[a],nextCursor:null},other));
});
test('recovery intent keeps exact immutable action and body across unknown outcomes',async()=>{
 const intent=prepareRecovery('restore-version',note,3);
 assert.ok(Object.isFrozen(intent));
 const requests=[]; const original=globalThis.fetch;
 globalThis.fetch=async(path,options)=>{requests.push([path,options.body]); if(requests.length===1) throw Error('lost acknowledgement'); return new Response(JSON.stringify({note:{...note,revision:6}}));};
 try {await assert.rejects(sendRecovery(intent));const result=await sendRecovery(intent);assert.equal(result.revision,6);assert.deepEqual(requests[0],requests[1]);assert.equal(JSON.parse(requests[0][1]).revision,3);}finally{globalThis.fetch=original;}
});
test('acknowledgements require matching ID and exact new revision',async()=>{
 const intent=prepareRecovery('trash',note);const original=globalThis.fetch;
 try {for(const returned of [{...note,id:other,revision:6},{...note,revision:7},{...note,revision:6,schemaVersion:2}]){globalThis.fetch=async()=>new Response(JSON.stringify({note:returned,deletedAt:'2026-11-17T00:00:00Z'}));await assert.rejects(sendRecovery(intent));}
 globalThis.fetch=async()=>new Response(JSON.stringify({note:{...note,revision:6},deletedAt:'bad'}));await assert.rejects(sendRecovery(intent));}finally{globalThis.fetch=original;}
});
test('preview rejects another note or revision and trash pagination cannot rewind',async()=>{
 const original=globalThis.fetch;
 try{globalThis.fetch=async()=>new Response(JSON.stringify({note}));await assert.rejects(historyPreview(id,3));globalThis.fetch=async()=>new Response(JSON.stringify({notes:[{...summary(),deletedAt:'2026-11-17T00:00:00Z'}],nextCursor:null}));await assert.rejects(trashPage(other));}finally{globalThis.fetch=original;}
});

test('reads an accepted note whose safe JSON response expands HTML characters',async()=>{
 const {request}=await import('../src/notes/api.ts');
 const original=globalThis.fetch;
 const dense={...note,content:{type:'doc',content:[{type:'paragraph',attrs:{id},content:[{type:'text',text:'<'.repeat(200000)}]}]}};
 const response=JSON.stringify({note:dense}).replaceAll('<','\\u003c');
 assert.ok(Buffer.byteLength(JSON.stringify(dense))<1048576);
 assert.ok(Buffer.byteLength(response)>1200000);
 try{globalThis.fetch=async()=>new Response(response);assert.deepEqual((await request('/api/v1/recovery/'+id+'/history/1')).note,dense);}finally{globalThis.fetch=original;}
});

test('note responses still reject bodies above the bounded escape allowance',async()=>{
 const {request}=await import('../src/notes/api.ts');
 const original=globalThis.fetch;
 try{globalThis.fetch=async()=>new Response('x'.repeat((32<<20)+1));await assert.rejects(request('/api/v1/recovery/'+id+'/history/1'),/Response too large/);}finally{globalThis.fetch=original;}
});

// Permanent deletion (R1.1)
test('purge previews are counts only and the trash preview pairs asOf with a non-empty trash',async()=>{
 const {notePurgePreview,trashPurgePreview,validPurgePreview}=await import('../src/notes/recovery-api.ts');
 const preview={versions:2,files:1,fileBytes:5,meetings:0,audioBytes:0,shares:1};
 assert.ok(validPurgePreview(preview));
 for(const bad of [{...preview,files:-1},{...preview,shares:1.5},{...preview,versions:undefined}]) assert.ok(!validPurgePreview(bad));
 const original=globalThis.fetch;const trashed={...summary(3),deletedAt:'2026-11-17T00:00:00Z'};
 try{
  globalThis.fetch=async()=>new Response(JSON.stringify({note:trashed,preview}));assert.equal((await notePurgePreview(id)).preview.shares,1);await assert.rejects(notePurgePreview(other));
  globalThis.fetch=async()=>new Response(JSON.stringify({notes:2,preview,asOf:'2026-11-17T00:00:00.123456Z'}));assert.equal((await trashPurgePreview()).asOf,'2026-11-17T00:00:00.123456Z');
  for(const body of [{notes:2,preview,asOf:null},{notes:0,preview,asOf:'2026-11-17T00:00:00Z'},{notes:1,preview,asOf:'yesterday'}]){globalThis.fetch=async()=>new Response(JSON.stringify(body));await assert.rejects(trashPurgePreview());}
 }finally{globalThis.fetch=original;}
});
test('purge intents are immutable and an unknown outcome retries the exact same body',async()=>{
 const {preparePurge,prepareEmpty,sendPurge}=await import('../src/notes/recovery-api.ts');
 const intent=preparePurge(summary(4));assert.ok(Object.isFrozen(intent));assert.equal(JSON.parse(intent.body).expectedRevision,4);
 assert.throws(()=>prepareEmpty('soon'));
 const requests=[];const original=globalThis.fetch;
 globalThis.fetch=async(path,options)=>{requests.push([path,options.body]);if(requests.length===1) throw Error('lost acknowledgement');return new Response(JSON.stringify({noteId:id,freedBytes:12}));};
 try{await assert.rejects(sendPurge(intent));assert.deepEqual(await sendPurge(intent),{deleted:1,freedBytes:12,remaining:false});assert.deepEqual(requests[0],requests[1]);assert.equal(requests[0][0],`/api/v1/recovery/${id}/purge`);
  globalThis.fetch=async()=>new Response(JSON.stringify({noteId:other,freedBytes:12}));await assert.rejects(sendPurge(intent));
  const empty=prepareEmpty('2026-11-17T00:00:00Z');assert.equal(JSON.parse(empty.body).asOf,'2026-11-17T00:00:00Z');
  globalThis.fetch=async(path)=>{assert.equal(path,'/api/v1/recovery/trash/empty');return new Response(JSON.stringify({deleted:50,freedBytes:0,remaining:true}));};assert.equal((await sendPurge(empty)).remaining,true);
  globalThis.fetch=async()=>new Response(JSON.stringify({deleted:-1,freedBytes:0,remaining:false}));await assert.rejects(sendPurge(empty));
 }finally{globalThis.fetch=original;}
});
test('the confirmation lists only what will actually be removed',async()=>{
 const {purgeFacts}=await import('../src/notes/recovery-api.ts');
 assert.deepEqual(purgeFacts({versions:0,files:0,fileBytes:0,meetings:0,audioBytes:0,shares:0}),['The note']);
 const facts=purgeFacts({versions:6,files:3,fileBytes:13002342,meetings:1,audioBytes:9,shares:2});
 assert.equal(facts.length,4);assert.match(facts[0],/6 kept versions/);assert.match(facts[1],/3 files \(12\.4 MiB\)/);assert.match(facts[2],/1 meeting:/);assert.match(facts[3],/2 people or links/);
 assert.match(purgeFacts({versions:9,files:0,fileBytes:0,meetings:0,audioBytes:0,shares:1},14)[0],/^14 notes/);
});
test('deleting a note forever names its sub-notes', async () => {
  const { purgeFacts } = await import('../src/notes/recovery-api.ts');
  assert.match(purgeFacts({ versions: 2, files: 0, fileBytes: 0, meetings: 0, audioBytes: 0, shares: 0 }, undefined, 3)[0], /its 3 sub-notes/);
});

test('folder history pages preserve strict ordering and the outside edit source', () => {
 const versions = Array.from({length:20}, (_,i) => ({...summary(40-i),source:'outside'}));
 assert.ok(validHistory({versions,limit:20,nextCursor:21},id,41));
 assert.ok(!validHistory({versions,limit:20,nextCursor:22},id,41));
 assert.ok(!validHistory({versions,limit:20,nextCursor:21},id,40));
});

test('version comparisons ignore regenerated IDs and distinguish replacement from reinsertion',async()=>{
 const {historyChanges} = await import('../src/notes/history-diff.ts');
 const paragraph = (id,text) => ({type:'paragraph',attrs:{id},content:[{type:'text',text}]});
 const version = content => ({content:{type:'doc',content}});
 const old = version([paragraph('intro','Introduction'),paragraph('changed','Review Friday'),
  paragraph('anchor','Anchor'),paragraph('lost','Deleted paragraph'),paragraph('end','End')]);
 const current = version([paragraph('new01','Introduction'),paragraph('new02','Review Thursday'),
  paragraph('new03','Anchor'),paragraph('new04','End')]);
 const changes = historyChanges(old,current);
 assert.equal(changes.length,2);
 assert.deepEqual(changes[0].removed[0].restore,{from:1,at:1,replace:true});
 assert.deepEqual(changes[1].removed[0].restore,{from:3,at:3,replace:false});
 assert.deepEqual(historyChanges(old,old),[]);
 const block = changes[0].removed[0].restore;
 assert.deepEqual(JSON.parse(prepareRecovery('restore-version',summary(5),2,block).body).block,block);
});
