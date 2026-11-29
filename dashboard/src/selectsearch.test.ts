import test from 'node:test';
import assert from 'node:assert/strict';
import { filterOptions, searchable, searchMin, type Option } from './selectsearch';

const hosts: Option[] = [
  { value: 'none', label: 'None' },
  { value: '00001,ZZ Parrot', label: 'YSF00001 - Parrot' },
  { value: '10014,UA-Kyiv', label: 'YSF10014 - UA-Kyiv - Kyiv Ukraine' },
  { value: '27500,America-Link', label: 'YSF27500 - America-Link - USA' },
  { value: 'FCS00290,FCS00290', label: 'FCS00290 - Germany' },
];

test('only long lists get a search box', () => {
  assert.equal(searchable(hosts), false);
  const long = Array.from({ length: searchMin }, (_, i) => ({ value: String(i), label: 'Host ' + i }));
  assert.equal(searchable(long), true);
  assert.equal(searchable(long.slice(1)), false);
  const essid = [{ value: '', label: 'None' }, ...Array.from({ length: 99 }, (_, i) => ({ value: String(i + 1), label: String(i + 1).padStart(2, '0') }))];
  assert.equal(searchable(essid), false);
});

test('an empty query shows every option', () => {
  for (const q of ['', '   ']) {
    const r = filterOptions(hosts, q, 'none');
    assert.equal(r.options, hosts);
    assert.equal(r.matches, hosts);
  }
});

test('every word matches the label or the value, in any case and order', () => {
  assert.deepEqual(filterOptions(hosts, 'kyiv', '10014,UA-Kyiv').options.map(o => o.value), ['10014,UA-Kyiv']);
  assert.deepEqual(filterOptions(hosts, 'UKRAINE 100', 'none').matches.map(o => o.value), ['10014,UA-Kyiv']);
  assert.deepEqual(filterOptions(hosts, '27500', 'none').matches.map(o => o.value), ['27500,America-Link']);
  assert.deepEqual(filterOptions(hosts, 'fcs', 'none').matches.map(o => o.value), ['FCS00290,FCS00290']);
  assert.deepEqual(filterOptions(hosts, 'ysf', 'none').matches.map(o => o.value), ['00001,ZZ Parrot', '10014,UA-Kyiv', '27500,America-Link']);
});

test('the selected option stays first when it does not match', () => {
  const r = filterOptions(hosts, 'america', '10014,UA-Kyiv');
  assert.deepEqual(r.options.map(o => o.value), ['10014,UA-Kyiv', '27500,America-Link']);
  assert.deepEqual(r.matches.map(o => o.value), ['27500,America-Link']);
  const none = filterOptions(hosts, 'zzzz', 'none');
  assert.deepEqual(none.options.map(o => o.value), ['none']);
  assert.deepEqual(none.matches, []);
});

test('an unmatched stored value keeps nothing extra', () => {
  // dsyYSFHosts selects "" for a stored host the lists do not have.
  const r = filterOptions(hosts, 'parrot', '');
  assert.deepEqual(r.options.map(o => o.value), ['00001,ZZ Parrot']);
});
