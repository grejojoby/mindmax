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
