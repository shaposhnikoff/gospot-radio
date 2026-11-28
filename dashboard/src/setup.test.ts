import test from 'node:test';
import assert from 'node:assert/strict';
import {
  bandOf, callsignError, controlNames, dmrIdError, fieldsFor, findControl, frequencyWarnings, mhzText, modemConnection, modemGroups,
  modesOn, needsAttention, needsDmrId, planLines, postedForm, setupModes, setupReasonText, shouldOpenSetup, stepList,
  stepOfError, stepTitle, suggestedName, typedHz, type Section,
} from './setup';

const sections: Section[] = [
  { id: 'mmdvmhost', title: 'MMDVMHost Configuration', apply: true, rows: [
    { id: 'MMDVMModeDMR', cells: [{ label: 'DMR Mode:' }, { controls: [{ kind: 'toggle', name: 'MMDVMModeDMR', value: 'OFF', attrs: { reveal: '1' } }] },
      { controls: [{ kind: 'static', text: 'RF Hangtime: ' }, { kind: 'text', name: 'dmrRfHangTime', value: '20' }] }] },
    { id: 'MMDVMModeFUSION', cells: [{ label: 'YSF Mode:' }, { controls: [{ kind: 'toggle', name: 'MMDVMModeFUSION', value: 'OFF' }] }] },
  ] },
  { id: 'general', title: 'General Configuration', apply: true, rows: [
    { id: 'confCallsign', cells: [{ label: 'Node Callsign:', tooltip: { title: 'Gateway Callsign', body: 'This is your licenced callsign' } },
      { controls: [{ kind: 'text', name: 'confCallsign', value: 'M1ABC', attrs: { maxlength: '7' } }] }] },
    { id: 'confHardware', cells: [{ label: 'Radio/Modem Type:' }, { controls: [{ kind: 'select', name: 'confHardware', value: '', options: [
      { value: '', label: '--' }, { value: 'zumspotusb', label: 'ZUMspot - USB Stick' },
      { value: 'zumspotgpio', label: 'ZUMspot - Single Band Raspberry Pi Hat (GPIO)' },
      { value: 'mmdvmhshat', label: 'MMDVM_HS_Hat (DB9MAT & DF2ET) for Pi (GPIO)' },
      { value: 'dvap', label: 'DVAP (USB)' }, { value: 'idrp2c', label: 'Icom Repeater Controller ID-RP2C (DStarRepeater Only)' },
    ] }] }] },
  ] },
  { id: 'dmr', title: 'DMR Configuration', apply: true, rows: [
    { cells: [{ header: true, label: 'Setting' }, { header: true, label: 'Value' }] },
    { id: 'dmrMasterHost', cells: [{ label: 'DMR Master:' }, { controls: [{ kind: 'select', name: 'dmrMasterHost', value: '' }] }] },
    { id: 'bmHSSecurity', cells: [{ label: 'Hotspot Security:', tooltip: { body: 'Override the Password' } },
      { controls: [{ kind: 'password', name: 'bmHSSecurity', value: '', attrs: { required: '1', defaultValue: 'passw0rd', hint: 'Set it' } }] }] },
    { id: 'dmrEmbeddedLCOnly', cells: [{ label: 'DMR EmbeddedLCOnly:' }, { controls: [{ kind: 'toggle', name: 'dmrEmbeddedLCOnly', value: 'OFF' }] }] },
  ] },
  { id: 'adminpass', title: 'Remote Access Password', apply: false, form: 'adminPassForm', rows: [
    { cells: [{ controls: [{ kind: 'password', name: 'adminPassword' }, { kind: 'button', text: 'Set Password' }] }] },
  ] },
];

test('steps: a first start covers station to summary, a new profile starts at the frequency', () => {
  assert.deepEqual(stepList('first', []), ['station', 'modem', 'frequency', 'modes', 'security', 'summary']);
  assert.deepEqual(stepList('first', ['ysf', 'dmr']), ['station', 'modem', 'frequency', 'modes', 'mode-dmr', 'mode-ysf', 'security', 'summary']);
  assert.deepEqual(stepList('profile', ['pocsag', 'dstar']), ['frequency', 'modes', 'mode-dstar', 'mode-pocsag', 'summary']);
  assert.equal(stepTitle('mode-ysf'), 'YSF (System Fusion)');
  assert.equal(stepTitle('summary'), 'Summary');
  assert.deepEqual(setupModes.map(m => m.label.split(' ')[0]), ['DMR', 'YSF', 'D-Star', 'P25', 'NXDN', 'M17', 'POCSAG']);
});

test('modes on: only switches the page shows count', () => {
  const names = controlNames(sections);
  assert.deepEqual(modesOn({ MMDVMModeDMR: 'ON', MMDVMModeFUSION: 'ON', MMDVMModeP25: 'ON' }, names), ['dmr', 'ysf']);
  assert.deepEqual(modesOn({ MMDVMModeDMR: 'OFF' }, names), []);
  assert.equal(needsDmrId(['ysf']), true);
  assert.equal(needsDmrId(['dstar', 'nxdn']), false);
});

test('value mapping: the wizard posts the shown controls of one form, as Configuration does', () => {
  const form = { confCallsign: 'G4ABC', MMDVMModeDMR: 'ON', dmrRfHangTime: '20', confFREQrx: '431.2', adminPassword: 'x', gone: '1' };
  assert.deepEqual(postedForm(sections, form), { confCallsign: 'G4ABC', MMDVMModeDMR: 'ON', dmrRfHangTime: '20' });
  assert.deepEqual(postedForm(sections, form, 'adminPassForm'), { adminPassword: 'x' });
  assert.equal(controlNames(sections).has('dmrMasterHost'), true);
  assert.equal(controlNames(sections).has('adminPassword'), false);
  assert.equal(findControl(sections, 'confCallsign')?.attrs?.maxlength, '7');
  assert.equal(findControl(sections, 'nope'), null);
});

test('fields: the rows of the essential controls, with label and help, never a button', () => {
  const f = fieldsFor(sections, ['dmrMasterHost', 'bmHSSecurity'], 'dmr');
  assert.deepEqual(f.map(x => [x.key, x.label, x.help, x.controls.map(c => c.name)]), [
    ['dmr:dmrMasterHost', 'DMR Master', '', ['dmrMasterHost']],
    ['dmr:bmHSSecurity', 'Hotspot Security', 'Override the Password', ['bmHSSecurity']],
  ]);
  assert.deepEqual(fieldsFor(sections, ['dmrMasterHost'], 'general'), []);
  assert.deepEqual(fieldsFor(sections, ['confCallsign']).map(x => x.help), ['This is your licenced callsign']);
  assert.deepEqual(fieldsFor(sections, ['adminPassword'])[0].controls.map(c => c.kind), ['password']);
  assert.deepEqual(fieldsFor(sections, ['MMDVMModeDMR'])[0].controls.map(c => c.kind), ['toggle', 'static', 'text']);
});

test('issue #32 highlight: required fields while empty or the host default', () => {
  const hs = findControl(sections, 'bmHSSecurity')!;
  assert.equal(needsAttention(hs, ''), true);
  assert.equal(needsAttention(hs, 'passw0rd'), true);
  assert.equal(needsAttention(hs, 'Own-Pass-1'), false);
  assert.equal(needsAttention(findControl(sections, 'confCallsign')!, ''), false);
});

test('station validation: callsign and DMR ID feedback', () => {
  const factory = ['M1ABC', 'NOCALL'];
  assert.equal(callsignError('', factory), 'Enter your licensed callsign.');
  assert.equal(callsignError('m1abc', factory), 'M1ABC is the factory callsign: enter your own.');
  assert.match(callsignError('G4ABC/P', factory), /letters and digits/);
  assert.match(callsignError('G4ABCDEF', factory), /up to 7/);
  assert.equal(callsignError(' g4abc ', factory), '');
  assert.equal(dmrIdError(''), '');
  assert.equal(dmrIdError('2345678'), '');
  assert.equal(dmrIdError('234567801'), '');
  assert.match(dmrIdError('2345678011'), /9 digits/);
  assert.match(dmrIdError('12a'), /digits/);
});

test('modem list: grouped by connection, searchable, the choice kept', () => {
  const options = findControl(sections, 'confHardware')!.options!;
  assert.equal(modemConnection('ZUMspot - Single Band Raspberry Pi Hat (GPIO)'), 'gpio');
  assert.equal(modemConnection('ZUMspot - USB Stick'), 'usb');
  assert.equal(modemConnection('Icom Repeater Controller ID-RP2C (DStarRepeater Only)'), 'other');
  assert.deepEqual(modemGroups(options, '').map(g => [g.label, g.options.map(o => o.value)]), [
    ['Raspberry Pi hats (GPIO)', ['zumspotgpio', 'mmdvmhshat']],
    ['USB modems', ['zumspotusb', 'dvap']],
    ['Other modems and radios', ['idrp2c']],
  ]);
  assert.deepEqual(modemGroups(options, 'zum usb').map(g => g.options.map(o => o.value)), [['zumspotusb']]);
  assert.deepEqual(modemGroups(options, 'nothing like it', 'dvap').map(g => g.options.map(o => o.value)), [['dvap']]);
});

test('frequency: bands, MHz text and warnings', () => {
  assert.equal(bandOf(433_450_000), '70 cm');
  assert.equal(bandOf(145_500_000), '2 m');
  assert.equal(bandOf(500_000_000), '');
  assert.equal(mhzText(433_450_000), '433.450000');
  assert.equal(mhzText(438_799_999), '438.799999');
  assert.equal(typedHz('433.45'), 433_450_000);
  assert.equal(typedHz('433.450 000 MHz'), 433_450_000);
  assert.equal(typedHz('abc'), null);
  assert.deepEqual(frequencyWarnings(false, '433.450', ''), []);
  assert.match(frequencyWarnings(false, '500.0', '')[0], /outside the amateur bands/);
  assert.match(frequencyWarnings(false, '', '')[0], /in MHz/);
  assert.match(frequencyWarnings(true, '438.799999', '438.800000')[0], /1 Hz away/);
  assert.match(frequencyWarnings(true, '438.8', '438.8')[0], /choose Simplex/);
  assert.deepEqual(frequencyWarnings(true, '431.200', '438.800'), []);
});

test('summary: plan lines masked by the board, a suggested profile name', () => {
  const lines = planLines({ revision: 'r', restart: true, enable: [], system: ['modem', 'modem_ini'], changes: [
    { file: 'mmdvmhost', section: 'General', key: 'Callsign', from: 'M1ABC', to: 'G4ABC' },
    { file: 'mmdvmhost', section: 'DMR Network', key: 'Password', from: '••••', to: '••••', masked: true },
  ] });
  assert.deepEqual(lines.keys, ['mmdvmhost [General] Callsign: M1ABC → G4ABC', 'mmdvmhost [DMR Network] Password: •••• → ••••']);
  assert.deepEqual(lines.settings, ['Radio/Modem Type', 'controller marker (modem, Hotspot Security)']);
  assert.equal(suggestedName(['dmr', 'ysf'], '433.450000'), 'DMR+YSF 433.450');
  assert.equal(suggestedName([], '438.8'), 'No mode 438.800');
  assert.equal(suggestedName(['dstar'], '438.8', ['d-star 438.800']), 'D-Star 438.800 (2)');
  assert.equal(suggestedName(['dstar'], '438.8', ['D-Star 438.800', 'D-Star 438.800 (2)']), 'D-Star 438.800 (3)');
  assert.ok(suggestedName(['dmr', 'ysf', 'dstar', 'p25', 'nxdn', 'm17', 'pocsag'], '438.8').length <= 40);
});

test('a refusal goes back to the step of the field it names', () => {
  assert.equal(stepOfError('Node Callsign: use up to 7 letters and digits'), 'station');
  assert.equal(stepOfError('CCS7/DMR ID: use up to 9 digits'), 'station');
  assert.equal(stepOfError('Radio/Modem Type: choose your modem first (General Configuration).'), 'modem');
  assert.equal(stepOfError('Radio Frequency: "x" is not a frequency in MHz'), 'frequency');
  assert.equal(stepOfError('Invalid DMR Master'), 'mode-dmr');
  assert.equal(stepOfError('The password must not be the factory default'), 'security');
  assert.equal(stepOfError('Something else'), null);
});

test('auto-start: open the wizard while the board is not set up, unless skipped', () => {
  assert.equal(shouldOpenSetup({ configured: false }, false), true);
  assert.equal(shouldOpenSetup({ configured: false }, true), false);
  assert.equal(shouldOpenSetup({ configured: true }, false), false);
  assert.equal(shouldOpenSetup(null, false), false);
  assert.equal(setupReasonText({ reasons: ['callsign', 'modem'] }), 'no callsign of your own and no modem chosen');
});
