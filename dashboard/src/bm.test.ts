import test from 'node:test';
import assert from 'node:assert/strict';
import { findMasters, findTalkgroups, masterLabel, masterParts, slotLabel, slotOptions, sortSubs, type Master } from './bm';

const masters: Master[] = [
  { value: '2341.master.brandmeister.network,passw0rd,62031,BM_2341_United_Kingdom', name: 'BM_2341_United_Kingdom', address: '2341.master.brandmeister.network' },
  { value: '2621.master.brandmeister.network,passw0rd,62031,BM_2621_Germany', name: 'BM_2621_Germany', address: '2621.master.brandmeister.network' },
  { value: '44.1.2.3,passw0rd,62031,BM_2551_Ukraine', name: 'BM_2551_Ukraine', address: '44.1.2.3' },
  { value: 'x,p,62031,BM_Odd', name: 'BM_Odd', address: '' },
];

test('master names split into ID and country', () => {
  assert.deepEqual(masterParts('BM_2341_United_Kingdom'), { id: '2341', country: 'United Kingdom' });
  assert.deepEqual(masterParts('BM_3102'), { id: '3102', country: '' });
  assert.deepEqual(masterParts('BM_Odd'), { id: '', country: 'Odd' });
  assert.equal(masterLabel(masters[0]), '2341 United Kingdom (2341.master.brandmeister.network)');
  assert.equal(masterLabel(masters[3]), 'Odd');
});

test('masters are found by ID, country or address', () => {
  const names = (q: string) => findMasters(masters, q).map(m => m.name);
  assert.deepEqual(names(''), masters.map(m => m.name));
  assert.deepEqual(names('2621'), ['BM_2621_Germany']);
  assert.deepEqual(names('united KINGDOM'), ['BM_2341_United_Kingdom']);
  assert.deepEqual(names('44.1.2'), ['BM_2551_Ukraine']);
  assert.deepEqual(names('master 23'), ['BM_2341_United_Kingdom']);
  assert.deepEqual(names('ukraine 2341'), []);
  assert.deepEqual(names('  '), masters.map(m => m.name));
});

test('talkgroups are found by number or name words', () => {
  const catalog: [number, string][] = [[9, 'Local'], [91, 'World-wide'], [235, 'UK Wide'], [2341, 'UK Call'], [25501, 'Ukraine Kyiv']];
  assert.deepEqual(findTalkgroups(catalog, '23').map(([id]) => id), [235, 2341]);
  assert.deepEqual(findTalkgroups(catalog, 'uk wide').map(([id]) => id), [235]);
  assert.deepEqual(findTalkgroups(catalog, 'ukraine kyiv').map(([id]) => id), [25501]);
  assert.deepEqual(findTalkgroups(catalog, '').length, 5);
});

test('slot options: 0 for a simplex peer, TS1/TS2 for a duplex one', () => {
  assert.deepEqual(slotOptions(true), [{ value: 0, label: '0 (simplex)' }]);
  assert.deepEqual(slotOptions(false), [{ value: 1, label: 'TS1' }, { value: 2, label: 'TS2' }]);
  assert.equal(slotLabel(0), '0');
  assert.equal(slotLabel(2), 'TS2');
});

test('subscriptions sort by slot then talkgroup', () => {
  assert.deepEqual(sortSubs([{ slot: 2, talkgroup: 91 }, { slot: 1, talkgroup: 2341 }, { slot: 1, talkgroup: 91 }]),
    [{ slot: 1, talkgroup: 91 }, { slot: 1, talkgroup: 2341 }, { slot: 2, talkgroup: 91 }]);
  assert.deepEqual(sortSubs(null), []);
});
