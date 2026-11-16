import test from 'node:test';
import assert from 'node:assert/strict';
import {validAttachment, validAttachmentList, validateFile, createUploadIntent, acknowledgeUpload, retainUploadIntent, attachmentDownloadURL, uploadAttachment, listAttachments} from '../src/notes/attachments-api.ts';
const noteId = '00000000-0000-4000-8000-000000000001';
const id = '00000000-0000-4000-8000-000000000002';
const attachment = {id,noteId,name:'Research.md',mediaType:'text/markdown',size:5,createdAt:'2026-11-16T00:00:00Z'};
const limits = {maxFileBytes:26214400,maxNoteFiles:100,maxAccountFiles:1000,maxAccountBytes:1073741824};
const list = {attachments:[attachment],limits,usage:{bytes:5,files:1}};
test('attachment metadata rejects paths, forged IDs, invalid times and unbounded names', () => {
  assert.ok(validAttachment(attachment, noteId));
  for (const change of [{id:'https://evil.test/file'},{noteId:id},{name:'../file.md'},{name:'a'.repeat(181)},{name:'x\u0000.md'},{size:0},{createdAt:'yesterday'},{mediaType:'text/html'}]) assert.equal(validAttachment({...attachment,...change},noteId),false);
  assert.equal(validAttachment({...attachment,noteId:'bad'}, 'bad'),false);
  assert.equal(attachmentDownloadURL(id), '/api/v1/attachments/'+id);
  assert.throws(()=>attachmentDownloadURL('../anything'));
});
test('list validates note boundary, sorted unique IDs, safe counters and maximum count',()=>{
  assert.ok(validAttachmentList(list,noteId));
  for (const change of [{attachments:[attachment,attachment]},{attachments:[{...attachment,noteId:id}]},{usage:{bytes:-1,files:1}},{limits:{...limits,maxNoteFiles:1.5}},{attachments:Array(101).fill(attachment)}]) assert.equal(validAttachmentList({...list,...change},noteId),false);
});
test('file preflight rejects empty, oversized and unsupported files without trusting browser MIME',()=>{
  assert.match(validateFile(new File([], 'empty.md'),limits),/empty/i);
  assert.match(validateFile({name:'large.pdf',size:limits.maxFileBytes+1},limits),/large/i);
  assert.match(validateFile(new File(['test'],'page.svg'),limits),/supported/i);
  assert.equal(validateFile(new File(['hello'],'Research.MD',{type:'application/octet-stream'}),limits),'');
  assert.equal(validateFile(new File(['hello'],'😀'.repeat(177)+'.md'),limits),'');
  assert.match(validateFile(new File(['hello'],'😀'.repeat(178)+'.md'),limits),/name/i);
});
test('an upload intent preserves the exact File and UUID until a matching acknowledgement',()=>{
  const file = new File(['hello'],'Research.md');
  const intent = createUploadIntent(noteId,file,()=>id);
  assert.equal(intent.file,file);
  assert.equal(intent.id,id);
  assert.ok(Object.isFrozen(intent));
  assert.equal(acknowledgeUpload({attachment},intent),attachment);
  for (const change of [{id:noteId},{noteId:id},{name:'Other.md'},{size:4}]) assert.throws(()=>acknowledgeUpload({attachment:{...attachment,...change}},intent));
  for (const status of [undefined,401,403,404,409,429,500,503]) assert.equal(retainUploadIntent(status),true);
  for (const status of [400,413,415,422]) assert.equal(retainUploadIntent(status),false);
});
test('explicit upload retries reuse the intent URL, encoded original name and exact File',async()=>{
  const file = new File(['hello'],'Research.md');
  const intent = createUploadIntent(noteId,file,()=>id);
  const previous = globalThis.fetch;
  const requests=[];
  globalThis.fetch=async(path,init)=>{ requests.push({path,init}); if(requests.length===1) throw new TypeError('Lost connection'); return Response.json({attachment}); };
  try {
    await assert.rejects(uploadAttachment(intent,new AbortController().signal));
    assert.equal(requests.length,1);
    await uploadAttachment(intent,new AbortController().signal);
    assert.equal(requests[0].path,requests[1].path);
    assert.equal(requests[1].init.body,file);
    assert.equal(requests[1].init.headers['X-Filename'],encodeURIComponent(file.name));
    assert.equal(requests[1].init.credentials,'same-origin');
  } finally {globalThis.fetch=previous;}
});
test('metadata response is bounded while retaining an unknown upload outcome',async()=>{
  const previous = globalThis.fetch;
  globalThis.fetch=async()=>new Response(' '.repeat(262145));
  try { await assert.rejects(listAttachments(noteId,new AbortController().signal),/large/i); } finally {globalThis.fetch=previous;}
});
test('caller cancellation aborts attachment transfer and preserves its retry inputs',async()=>{
  const previous=globalThis.fetch;
  const file=new File(['hello'],'Research.md');
  const intent=createUploadIntent(noteId,file,()=>id);
  const controller=new AbortController();
  globalThis.fetch=async(_path,init)=>new Promise((_resolve,reject)=>{
    init.signal.addEventListener('abort',()=>reject(new DOMException('Aborted','AbortError')),{once:true});
  });
  try {
    const upload=uploadAttachment(intent,controller.signal);
    controller.abort();
    await assert.rejects(upload,{name:'AbortError'});
    assert.equal(intent.file,file);
    assert.equal(intent.id,id);
  } finally {globalThis.fetch=previous;}
});
test('a successful status with mismatched metadata does not acknowledge an upload',async()=>{
  const previous=globalThis.fetch;
  const intent=createUploadIntent(noteId,new File(['hello'],'Research.md'),()=>id);
  globalThis.fetch=async()=>Response.json({attachment:{...attachment,noteId:id}});
  try {await assert.rejects(uploadAttachment(intent,new AbortController().signal),/acknowledgement/);} finally {globalThis.fetch=previous;}
});
test('matching listed ID, name and size cannot turn a conflicting exact-byte retry into success',async()=>{
  const previous=globalThis.fetch;
  const file=new File(['other'],'Research.md');
  const intent=createUploadIntent(noteId,file,()=>id);
  globalThis.fetch=async(_path,init)=>init.method==='PUT'
    ? Response.json({error:'Attachment ID conflict'},{status:409})
    : Response.json(list);
  try {
    const metadata=await listAttachments(noteId,new AbortController().signal);
    assert.equal(metadata.attachments[0].id,intent.id);
    assert.equal(metadata.attachments[0].name,file.name);
    assert.equal(metadata.attachments[0].size,file.size);
    await assert.rejects(uploadAttachment(intent,new AbortController().signal),{status:409});
    assert.equal(intent.file,file);
    assert.equal(retainUploadIntent(409),true);
  } finally {globalThis.fetch=previous;}
});
test('accepts the server UTF-8 text metadata for both list and upload acknowledgements',()=>{
  const textAttachment={...attachment,mediaType:'text/plain; charset=utf-8'};
  const intent=createUploadIntent(noteId,new File(['hello'],'Research.md'),()=>id);
  assert.equal(validAttachmentList({...list,attachments:[textAttachment]},noteId),true);
  assert.equal(acknowledgeUpload({attachment:textAttachment},intent),textAttachment);
  assert.equal(validAttachment({...attachment,mediaType:'text/plain; charset=other'},noteId),false);
});
