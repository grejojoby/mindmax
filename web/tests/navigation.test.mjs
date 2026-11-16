import test from 'node:test';
import assert from 'node:assert/strict';
import {validItem,validPage,validDetail} from '../src/notes/navigation-api.ts';
const item = id => ({id, title:'Note',revision:1,updatedAt:'2026-11-16T00:00:00Z',parentId:null,favorite:false});
const a=item('00000000-0000-4000-8000-000000000001'), b=item('00000000-0000-4000-8000-000000000002');
test('validates hierarchy pages and pagination boundaries',()=>{assert.ok(validPage({items:[a,b],nextCursor:b.id}));assert.ok(!validPage({items:[b,a],nextCursor:null}));assert.ok(!validPage({items:[a,a],nextCursor:null}));assert.ok(!validPage({items:[a],nextCursor:b.id}));assert.ok(validPage({items:[b,a],nextCursor:null},false));});
test('validates metadata separately from content',()=>{assert.ok(validItem(a));assert.ok(!validItem({...a,parentId:'bad'}));assert.ok(!validItem({...a,favorite:'yes'}));assert.ok(validDetail({item:b,ancestors:[a]}));assert.ok(!validDetail({item:b,ancestors:Array(32).fill(a)}));});
