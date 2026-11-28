import test from 'node:test';
import assert from 'node:assert/strict';
import { changePlace, changeValue, diffLines, isProfileExport, profileDescriptionError, profileNameError } from './profiles';
import { profileLabel, type Dashboard } from './classic';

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
