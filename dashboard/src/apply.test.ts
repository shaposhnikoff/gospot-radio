import test from 'node:test';
import assert from 'node:assert/strict';
import {
  applyActive, applyResult, dirtyNames, failureResult, formNames, keepOtherEdits, keyLines, needsFullReload, progressText, shownValues,
} from './apply';

// A page as the board sends it: a toggle, a select, a radio, text and a
// password in the main form; the Remote Access Password form apart.
const page = [
  { rows: [{ cells: [{ controls: [
    { kind: 'toggle', name: 'MMDVMModeFUSION', value: 'OFF' }, { kind: 'select', name: 'dmrColorCode', value: '1' },
    { kind: 'radio', name: 'trxMode', value: 'SIMPLEX' }, { kind: 'text', name: 'confFREQ', value: '438.800000' },
    { kind: 'password', name: 'bmHSSecurity', value: '' }, { kind: 'static', text: 'x' }, { kind: 'button', name: 'b', value: 'Apply' },
  ] }] }] },
  { form: 'adminPassForm', rows: [{ cells: [{ controls: [{ kind: 'password', name: 'adminPassword' }, { kind: 'password', name: 'adminPasswordConfirm' }] }] }] },
];

test('shown values and form names come from the page', () => {
  assert.deepEqual(shownValues(page), {
    MMDVMModeFUSION: 'OFF', dmrColorCode: '1', trxMode: 'SIMPLEX', confFREQ: '438.800000', bmHSSecurity: '', adminPassword: '', adminPasswordConfirm: '',
  });
  assert.deepEqual([...formNames(page, 'config')], ['MMDVMModeFUSION', 'dmrColorCode', 'trxMode', 'confFREQ', 'bmHSSecurity']);
  assert.deepEqual([...formNames(page, 'adminPassForm')], ['adminPassword', 'adminPasswordConfirm']);
});

test('every kind of field makes its form dirty, and reverting it cleans it', () => {
  const shown = shownValues(page);
  const config = formNames(page, 'config');
  const edits: [string, string][] = [
    ['MMDVMModeFUSION', 'ON'], ['dmrColorCode', '7'], ['trxMode', 'DUPLEX'], ['confFREQ', '433.450000'], ['bmHSSecurity', 'x'],
  ];
  assert.equal(applyActive({ ...shown }, shown, config), false, 'untouched');
  for (const [name, value] of edits) {
    const form = { ...shown, [name]: value };
    assert.deepEqual(dirtyNames(form, shown, config), [name]);
    assert.equal(applyActive(form, shown, config), true, name);
    form[name] = shown[name];
    assert.equal(applyActive(form, shown, config), false, name + ' reverted');
  }
  // Per form: a typed admin password does not activate the main form's Apply.
  const typed = { ...shown, adminPassword: 'secret' };
  assert.equal(applyActive(typed, shown, config), false);
  assert.equal(applyActive(typed, shown, formNames(page, 'adminPassForm')), true);
  // The board can ask for an Apply of an untouched form (no controller marker).
  assert.equal(applyActive({ ...shown }, shown, config, true), true);
});

test('a revealed section counts through its fields and is gone once the switch is back', () => {
  const shown = shownValues(page);
  const revealed = [...page, { rows: [{ cells: [{ controls: [{ kind: 'select', name: 'ysfStartupHost', value: 'YSF00001' }] }] }] }];
  // The preview adds the revealed fields with the board's values.
  const shownAfterPreview = { ...shown, ysfStartupHost: 'YSF00001' };
  const form = { ...shownAfterPreview, MMDVMModeFUSION: 'ON' };
  assert.deepEqual(dirtyNames(form, shownAfterPreview, formNames(revealed, 'config')), ['MMDVMModeFUSION']);
  form.ysfStartupHost = 'YSF00002';
  assert.deepEqual(dirtyNames(form, shownAfterPreview, formNames(revealed, 'config')), ['MMDVMModeFUSION', 'ysfStartupHost']);
  // Switch off: the preview hides the section, its typed value no longer counts.
  form.MMDVMModeFUSION = 'OFF';
  assert.equal(applyActive(form, shownAfterPreview, formNames(page, 'config')), false);
  // A field the board never showed counts as empty.
  assert.deepEqual(dirtyNames({ fresh: '' }, {}, ['fresh']), []);
  assert.deepEqual(dirtyNames({ fresh: 'x' }, {}, ['fresh']), ['fresh']);
});

test('after an Apply the other forms keep their unsaved edits', () => {
  const shown = shownValues(page);
  const form = { ...shown, dmrColorCode: '7', adminPassword: 'typed' };
  assert.deepEqual(keepOtherEdits(form, shown, formNames(page, 'config')), { adminPassword: 'typed' });
  assert.deepEqual(keepOtherEdits(form, shown, formNames(page, 'adminPassForm')), { dmrColorCode: '7' });
});

test('only a controller switch reloads the whole page', () => {
  assert.equal(needsFullReload({ controllerSoft: 'DSTAR' }, { controllerSoft: 'MMDVM' }), true);
  assert.equal(needsFullReload({ controllerSoft: 'MMDVM', dmrColorCode: '7' }, { controllerSoft: 'MMDVM', dmrColorCode: '1' }), false);
  assert.equal(needsFullReload({ adminPassword: 'x' }, { controllerSoft: 'MMDVM' }), false);
});

test('progress line and summary card', () => {
  assert.equal(progressText(['Writing files…', 'Restarting radio services…'], 3999), 'Writing files… Restarting radio services… 3 s');
  assert.equal(progressText(['Writing files…'], -5), 'Writing files… 0 s');
  const r = applyResult('Your configuration has been applied.', {
    ok: true, changed: ['mmdvmhost'], restarted: ['dmrgateway.service', 'mmdvmhost.service'], enabled: ['mmdvmhost.service'],
    system: ['modem_ini'],
    changes: [{ file: 'mmdvmhost', section: 'DMR', key: 'ColorCode', from: '1', to: '7' },
      { file: 'mmdvmhost', section: 'DMR Network', key: 'Password', from: null, to: '••••', masked: true }],
  });
  assert.deepEqual(r.lines, [['Changed', 'mmdvmhost'], ['Settings', 'controller marker (modem, Hotspot Security)'],
    ['Restarted', 'dmrgateway, mmdvmhost'], ['Enabled at boot', 'mmdvmhost']]);
  assert.deepEqual(r.keys, ['mmdvmhost [DMR] ColorCode: 1 → 7', 'mmdvmhost [DMR Network] Password: (not set) → ••••']);
  assert.deepEqual(applyResult('t', { ok: true, changed: [] }).lines, [['Changed', 'nothing: the board already had these values']]);
  assert.deepEqual(keyLines([{ file: 'cron', section: '', key: 'x', from: '', to: null }]), ['cron x: (empty) → (removed)']);
});

test('failure card says what happened to the files', () => {
  assert.match(failureResult('operation failed; previous settings restored', 422).note!, /put back/);
  assert.equal(failureResult('DMR Colour Code: must be a number from 0 to 15', 422).note, 'Nothing was written.');
  assert.match(failureResult('The configuration changed since this page was loaded; reload it', 409).note!, /reload the page/);
  assert.equal(failureResult('No response from the board', 0).ok, false);
});
