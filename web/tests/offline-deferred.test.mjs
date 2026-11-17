import test from 'node:test';
import assert from 'node:assert/strict';
import { mergeDeferred, validateDeferred } from '../src/offline/deferred.ts';
const noteId='aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa';
const prefix='bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb.';
const item=(n,kind='upsert')=>({noteId,kind,revision:n,cursor:prefix+n});
test('coalesces selected note updates by cursor without dropping a newer trash or restore',()=>{
 const newer=mergeDeferred([item(2,'trash')],item(3));
 assert.deepEqual(newer,[item(3)]);
 assert.deepEqual(mergeDeferred(newer,item(1)),newer);
});
test('fails closed for duplicate, corrupted, foreign or excessive markers',()=>{
 assert.throws(()=>validateDeferred([item(1),item(2)]));
 assert.throws(()=>validateDeferred([{...item(1),cursor:prefix+'01'}]));
 assert.throws(()=>mergeDeferred([item(1)],{...item(2),cursor:'cccccccccccccccccccccccccccccccc.2'}));
 assert.throws(()=>validateDeferred(Array.from({length:201},(_,i)=>({...item(1),noteId:`${i.toString(16).padStart(8,'0')}-aaaa-4aaa-8aaa-aaaaaaaaaaaa`}))));
});
