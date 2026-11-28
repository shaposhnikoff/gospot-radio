import test from 'node:test';
import assert from 'node:assert/strict';
import {
  changePlace, changeValue, copyName, diffLines, filterProfiles, formatMHz, frequencyLine, frequencyView, isProfileExport, isTypingTarget,
  modeFilters, modeLabel, modeTone, oneHzSplit, parseHz, profileDescriptionError, profileNameError, quickKey, sortedModes,
} from './profiles';
import { pinnedProfiles, profileLabel, type Dashboard } from './classic';

test('profile names follow the server rule', () => {
  assert.equal(profileNameError('YSF 433.450'), '');
  assert.equal(profileNameError('Я'.repeat(40)), '');
  assert.match(profileNameError(''), /Enter/);
  assert.match(profileNameError('   '), /Enter/);
  assert.match(profileNameError(' lead'), /space/);
  assert.match(profileNameError('x'.repeat(41)), /40/);
  assert.match(profileNameError('tab\there'), /printable/);
  assert.match(profileNameError('zero​width'), /printable/);
  assert.match(profileNameError('bm dmr', ['BM DMR']), /exists/);
  assert.equal(profileNameError('bm dmr', ['BM DMR'], 'BM DMR'), '', 'renaming a profile to its own name');
  assert.equal(profileDescriptionError(''), '');
  assert.match(profileDescriptionError('x'.repeat(201)), /200/);
});

test('the difference reads "was → will be"', () => {
  const changes = [
    { file: 'mmdvmhost', section: 'DMR', key: 'ColorCode', from: '1', to: '7' },
    { file: 'mmdvmhost', section: 'System Fusion', key: 'Enable', from: null, to: '1' },
    { file: 'ysfgateway', section: 'Network', key: 'Startup', from: '00001', to: null },
    { file: 'dmrgateway', section: 'DMR Network 1', key: 'Password', from: '••••', to: '••••', masked: true },
    { file: 'ircddbgateway', section: '', key: 'reflector1', from: '', to: 'REF001 C' },
  ];
  assert.deepEqual(diffLines({ changes }), [
    'mmdvmhost [DMR] ColorCode: 1 → 7',
    'mmdvmhost [System Fusion] Enable: (not set) → 1',
    'ysfgateway [Network] Startup: 00001 → (removed)',
    'dmrgateway [DMR Network 1] Password: •••• → ••••',
    'ircddbgateway reflector1: (empty) → REF001 C',
  ]);
  assert.equal(changePlace(changes[4]), 'ircddbgateway reflector1');
  assert.equal(changeValue(null, 'to'), '(removed)');
});

test('imports must be GoSpot profile files', () => {
  assert.ok(isProfileExport({ gospotProfile: 1, name: 'A', values: { MMDVMModeDMR: 'ON' } }));
  assert.ok(!isProfileExport({ gospotProfile: 2, name: 'A', values: {} }));
  assert.ok(!isProfileExport({ gospotProfile: 1, name: 'A', values: { x: 1 } }));
  assert.ok(!isProfileExport({ gospotProfile: 1, name: 'A', values: [] }));
  assert.ok(!isProfileExport(null));
});

test('the dashboard shows the active profile', () => {
  const d = (Profile?: Dashboard['Profile']) => ({ Profile } as Dashboard);
  assert.equal(profileLabel(d()), '');
  assert.equal(profileLabel(null), '');
  assert.equal(profileLabel(d({ Name: 'YSF 433.450', AppliedAt: '2026-11-28T12:00:00Z', Modified: false })), 'Profile: YSF 433.450');
  assert.equal(profileLabel(d({ Name: 'YSF 433.450', AppliedAt: '2026-11-28T12:00:00Z', Modified: true })), 'Profile: YSF 433.450 (modified)');
  assert.equal(profileLabel(d({ Name: '', AppliedAt: '', Modified: false })), '');
});

test('frequencies read as MHz with the Hz grouped', () => {
  assert.equal(parseHz('433.900000'), 433_900_000);
  assert.equal(parseHz('433.9'), 433_900_000);
  assert.equal(parseHz('145'), 145_000_000);
  assert.equal(parseHz('433.799999'), 433_799_999);
  assert.equal(parseHz('433.1234567'), null);
  assert.equal(parseHz('abc'), null);
  assert.equal(parseHz(undefined), null);
  assert.equal(formatMHz(433_900_000), '433.900 000');
  assert.equal(formatMHz(1_296_000_001), '1296.000 001');
  assert.equal(formatMHz(28_000_500), '28.000 500');
  const simplex = { rx: '433.900000', tx: '433.900000', frequency: '433.900000 MHz' };
  const duplex = { rx: '433.799999', tx: '433.800000', frequency: 'RX 433.799999 / TX 433.800000 MHz' };
  assert.deepEqual(frequencyView(simplex), { kind: 'simplex', freq: '433.900 000' });
  assert.deepEqual(frequencyView(duplex), { kind: 'duplex', rx: '433.799 999', tx: '433.800 000', splitHz: 1 });
  assert.equal(frequencyView({}), null);
  assert.equal(frequencyLine(simplex), '433.900 000 MHz simplex');
  assert.equal(frequencyLine(duplex), 'RX 433.799 999 · TX 433.800 000 MHz duplex');
  assert.equal(frequencyLine({}), '');
});

test('RX and TX 1 Hz apart is flagged, a real split is not', () => {
  assert.equal(oneHzSplit({ rx: '433.799999', tx: '433.800000', frequency: 'RX …' }), true);
  assert.equal(oneHzSplit({ rx: '433.800001', tx: '433.800000', frequency: 'RX …' }), true);
  assert.equal(oneHzSplit({ rx: '430.800000', tx: '438.400000', frequency: 'RX …' }), false);
  assert.equal(oneHzSplit({ rx: '433.800000', tx: '433.800000', frequency: 'RX …' }), false);
  assert.equal(oneHzSplit({ rx: '433.900000', tx: '433.900000', frequency: '433.900000 MHz' }), false);
});

test('modes have one name and colour each; filters count profiles', () => {
  assert.equal(modeLabel('FUSION'), 'YSF');
  assert.equal(modeLabel('DSTAR'), 'D-Star');
  assert.equal(modeLabel('YSF2DMR'), 'YSF2DMR');
  assert.equal(modeTone('FUSION'), 'fusion');
  assert.equal(modeTone('YSF2DMR'), 'cross');
  assert.deepEqual(sortedModes(['NXDN', 'YSF2DMR', 'FUSION', 'DMR', 'DSTAR']), ['DMR', 'DSTAR', 'FUSION', 'NXDN', 'YSF2DMR']);
  const list = [{ modes: ['FUSION'] }, { modes: ['DMR'] }, { modes: ['DMR'] }, { modes: ['DMR', 'DSTAR', 'FUSION', 'NXDN'] }, { modes: [] }];
  assert.deepEqual(modeFilters(list).map(f => `${f.label} · ${f.count}`), ['All · 5', 'DMR · 3', 'D-Star · 1', 'YSF · 2', 'NXDN · 1']);
  assert.equal(modeFilters([]).length, 1);
  assert.equal(filterProfiles(list, '').length, 5);
  assert.equal(filterProfiles(list, 'FUSION').length, 2);
  assert.equal(filterProfiles(list, 'P25').length, 0);
});

test('quick keys: plain 1-9, never while typing or with modifiers', () => {
  const button = { tagName: 'BUTTON' };
  assert.equal(quickKey({ key: '1', target: button }), 1);
  assert.equal(quickKey({ key: '9', target: { tagName: 'BODY' } }), 9);
  assert.equal(quickKey({ key: '0', target: button }), 0);
  assert.equal(quickKey({ key: 'a', target: button }), 0);
  assert.equal(quickKey({ key: '2', ctrlKey: true, target: button }), 0);
  assert.equal(quickKey({ key: '2', altKey: true, target: button }), 0);
  assert.equal(quickKey({ key: '2', metaKey: true, target: button }), 0);
  assert.equal(quickKey({ key: '2', repeat: true, target: button }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'INPUT', type: 'text' } }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'INPUT' } }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'TEXTAREA' } }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'SELECT' } }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'DIV', isContentEditable: true } }), 0);
  assert.equal(quickKey({ key: '2', target: { tagName: 'INPUT', type: 'checkbox' } }), 2);
  assert.equal(isTypingTarget(null), false);
});

test('a copy gets a free name within 40 characters', () => {
  assert.equal(copyName('YSF', []), 'YSF copy');
  assert.equal(copyName('YSF', ['ysf COPY']), 'YSF copy 2');
  assert.equal(copyName('YSF', ['YSF copy', 'YSF copy 2']), 'YSF copy 3');
  const long = 'x'.repeat(40);
  assert.equal([...copyName(long, [])].length, 40);
  assert.equal(profileNameError(copyName(long, []), []), '');
});

test('the kiosk lists the pinned profiles next to the active one', () => {
  const d = (x: Partial<Dashboard>) => x as Dashboard;
  assert.deepEqual(pinnedProfiles(null), []);
  assert.deepEqual(pinnedProfiles(d({})), []);
  assert.deepEqual(pinnedProfiles(d({ PinnedProfiles: ['A', 'B'] })), ['A', 'B']);
  assert.deepEqual(pinnedProfiles(d({ PinnedProfiles: ['A', 'B'], Profile: { Name: 'B', AppliedAt: '', Modified: false } })), ['A']);
  assert.deepEqual(pinnedProfiles(d({ PinnedProfiles: ['A', '', 3 as unknown as string] })), ['A']);
});
