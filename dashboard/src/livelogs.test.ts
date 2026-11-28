import test from 'node:test';
import assert from 'node:assert/strict';
import {
  appendCapped, dayOptions, downloadURL, filterLines, hashFor, initialDay, loggingNote, optionLabel, parseSources, pollURL,
  sourceFromHash, type LogSource,
} from './livelogs';

const mmdvm: LogSource = { id: 'mmdvmhost', label: 'MMDVMHost', kind: 'file', available: true, hasToday: true,
  days: ['2026-11-27', '2026-11-26'], running: true };
const ysf: LogSource = { id: 'ysfgateway', label: 'YSFGateway', kind: 'file', available: true, hasToday: false,
  reason: 'no log today', days: ['2026-11-25'], running: false };
const panel: LogSource = { id: 'gospot-panel', label: 'gospot-panel', kind: 'unit', available: true, hasToday: true, running: true };

test('the hash names the source; #logs is the classic page', () => {
  assert.equal(sourceFromHash('#logs'), null);
  assert.equal(sourceFromHash('#logs-dmrgateway'), 'dmrgateway');
  assert.equal(sourceFromHash('#logs-gospot-panel'), 'gospot-panel');
  assert.equal(sourceFromHash('#logs-../../etc/shadow'), null);
  assert.equal(sourceFromHash('#logs-MMDVM'), null);
  assert.equal(sourceFromHash('#power'), null);
  assert.equal(hashFor(null), '#logs');
  assert.equal(hashFor('ysfgateway'), '#logs-ysfgateway');
});

test('requests carry only the id, the day and the position', () => {
  assert.equal(pollURL({ source: null, day: null }, { offset: null, cursor: null }), '/manage/api/livelog');
  assert.equal(pollURL({ source: null, day: null }, { offset: 42, cursor: null }), '/manage/api/livelog?offset=42');
  assert.equal(pollURL({ source: 'mmdvmhost', day: '2026-11-26' }, { offset: 0, cursor: null }),
    '/manage/api/livelog?source=mmdvmhost&day=2026-11-26&offset=0');
  assert.equal(pollURL({ source: 'gospot-panel', day: null }, { offset: null, cursor: 's=1;i=2' }),
    '/manage/api/livelog?source=gospot-panel&cursor=s%3D1%3Bi%3D2');
  assert.equal(downloadURL({ source: null, day: null }), '/manage/api/livelog/download');
  assert.equal(downloadURL({ source: 'mmdvmhost', day: '2026-11-26' }), '/manage/api/livelog/download?source=mmdvmhost&day=2026-11-26');
  assert.equal(downloadURL({ source: 'dmrgateway', day: null }), '/manage/api/livelog/download?source=dmrgateway');
});

test('the sources reply is shape-checked', () => {
  const good = { default: 'mmdvmhost', today: '2026-11-27', sources: [mmdvm, ysf, panel] };
  assert.deepEqual(parseSources(good), good);
  assert.equal(parseSources(null), null);
  assert.equal(parseSources({ ...good, today: 'today' }), null);
  assert.equal(parseSources({ ...good, sources: [{ ...mmdvm, id: '../x' }] }), null);
  assert.equal(parseSources({ ...good, sources: [{ ...mmdvm, kind: 'socket' }] }), null);
  assert.equal(parseSources({ ...good, sources: [{ ...mmdvm, days: ['yesterday'] }] }), null);
});

test('options explain an unavailable or stopped source', () => {
  assert.equal(optionLabel(mmdvm), 'MMDVMHost');
  assert.equal(optionLabel(ysf), 'YSFGateway (no log today, stopped)');
  assert.equal(optionLabel({ ...ysf, available: false, reason: 'no log files', running: undefined }), 'YSFGateway (no log files)');
});

test('days: today is followed, other days are fixed', () => {
  assert.equal(initialDay(mmdvm, '2026-11-27'), null);
  assert.equal(initialDay(ysf, '2026-11-27'), '2026-11-25');
  assert.equal(initialDay(panel, '2026-11-27'), null);
  assert.deepEqual(dayOptions(mmdvm, '2026-11-27'), [{ value: '', label: '2026-11-27 (today)' }, { value: '2026-11-26', label: '2026-11-26' }]);
  assert.deepEqual(dayOptions(ysf, '2026-11-27').map(o => o.value), ['', '2026-11-25']);
  assert.deepEqual(dayOptions(panel, '2026-11-27'), []);
});

test('the filter keeps matching lines', () => {
  const text = 'M: DMR Slot 2 voice\nM: YSF network\nE: DMR error\n';
  assert.equal(filterLines(text, ''), text);
  assert.equal(filterLines(text, ' dmr '), 'M: DMR Slot 2 voice\nE: DMR error');
  assert.equal(filterLines(text, 'nothing'), '');
});

test('the window drops whole old lines past its limit', () => {
  assert.equal(appendCapped('a\n', 'b\n', 10), 'a\nb\n');
  assert.equal(appendCapped('one\ntwo\n', 'three\n', 10), 'three\n');
  assert.equal(appendCapped('', 'x'.repeat(12), 10), 'x'.repeat(10));
});

test('a program that does not log is named under the controls', () => {
  assert.equal(loggingNote(mmdvm), '');
  assert.equal(loggingNote(undefined), '');
  const off: LogSource = { ...ysf, logging: 'file logging is off ([Log] FileLevel=0)' };
  assert.equal(loggingNote(off), 'YSFGateway: file logging is off ([Log] FileLevel=0), so it writes no log here. ' +
    'Set [Log] FileLevel=1 and FilePath to the GoSpot log directory in Expert > Quick Edit, then restart it.');
  const good = { default: 'mmdvmhost', today: '2026-11-27', sources: [mmdvm, off] };
  assert.deepEqual(parseSources(good), good);
  assert.equal(parseSources({ ...good, sources: [{ ...off, logging: 1 }] }), null);
  assert.equal(parseSources({ ...good, sources: [{ ...off, logging: 'x'.repeat(129) }] }), null);
});
