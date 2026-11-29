import test from 'node:test';
import assert from 'node:assert/strict';
import { callsign, target, rssi, lossStyle, berStyle, loss, ber, duration, liveSeconds, modeLabel, cellStyle, themeStyle, monitorAlerts, updateVersion, type Dashboard, type Row } from './classic';

const row = (x: Partial<Row>): Row => ({ time: '2026-11-27T06:00:00Z', clock: '', mode: 'DMR Slot 2', callsign: 'UT3UDX', target: 'TG 91', source: 'Net', duration: 1.2, loss: 0, ber: 0, rssi: null, live: false, ...x });

test('callsign links follow lh.php', () => {
  assert.deepEqual(callsign('2550430'), { kind: 'id', text: '2550430', href: 'https://database.radioid.net/database/view?id=2550430' });
  assert.deepEqual(callsign('1234'), { kind: 'text', text: '1234' });
  assert.deepEqual(callsign('CQCQCQ'), { kind: 'text', text: 'CQCQCQ' });
  const c = callsign('UT3UDX-1');
  assert.equal(c.kind, 'call');
  assert.equal(c.text, 'UT3UDX');
  assert.ok(c.kind === 'call' && c.gps === 'https://aprs.fi/#!call=UT3UDX*');
  assert.equal(callsign('<b>X1').kind, 'call'); // rendered as text by Svelte, never as HTML
});

test('target, mode and number formats', () => {
  assert.equal(target('9'), ' '.repeat(7) + '9');
  assert.equal(target('TG 91'), 'TG 91');
  assert.equal(target('CQCQCQ  '), 'CQCQCQ  ');
  assert.equal(modeLabel('DMR Slot 2'), 'DMR TS2');
  assert.equal(duration(row({ duration: 3 })), '3.0');
  assert.equal(loss(row({ loss: 3 })), '3%');
  assert.equal(loss(row({ source: 'RF', loss: null })), '0%');
  assert.equal(ber(row({ ber: 0.25 })), '0.3%');
  assert.equal(liveSeconds(row({}), '2026-11-27T06:00:05Z'), '5+');
  assert.equal(liveSeconds(row({}), '2026-11-27T07:00:00Z'), '∞');
});

test('loss/BER colours and S-meter follow functions.php', () => {
  assert.equal(lossStyle(row({ loss: 0 })), '');
  assert.equal(lossStyle(row({ loss: 1 })), 'background:#1d1;');
  assert.equal(lossStyle(row({ loss: 3 })), 'background:#fa0;');
  assert.equal(lossStyle(row({ loss: 4 })), 'background:#f33;');
  assert.equal(berStyle(row({ ber: 1.5 })), 'background:#1d1;');
  assert.equal(berStyle(row({ ber: 2 })), 'background:#fa0;');
  assert.equal(berStyle(row({ ber: 5 })), 'background:#f33;');
  assert.equal(rssi(row({ rssi: -83 })), 'S9+10dB (-83)');
  assert.equal(rssi(row({ rssi: -99 })), 'S8 (-99)');
  assert.equal(rssi(row({ rssi: -140 })), 'S1 (-140)');
  assert.equal(cellStyle('warn'), 'background:#ff9; color:#030; width:50%;');
});

test('timeouts and data transfers follow lh.php', () => {
  assert.equal(duration(row({ duration: null, note: 'TOut' })), 'TOut');
  assert.equal(ber(row({ ber: null, note: 'TOut' })), '??%');
  assert.equal(ber(row({ ber: null })), '');
});

test('CSS Tool theme and lookup service follow pistar-css.php and lh.php', () => {
  const t = { Page: 'edf0f5', Content: 'ffffff', Banners: '0000ff', BannerText: 'fff', BannerDrop: '303030', HeadDrop: 'bad;}x{', Text: '000000',
    Even: 'f7f7f7', Odd: 'd0d0d0', BannerH1: '', BannerExt: '', Lookup: 'QRZ' };
  const vars = new Map(themeStyle(t));
  assert.equal(vars.get('--ps-banners'), '#0000ff');
  assert.equal(vars.get('--ps-banner-text'), '#fff');
  assert.equal(vars.has('--ps-head-drop'), false); // never emit an unchecked value
  assert.equal(themeStyle(undefined).length, 0);
  const q = callsign('UT3UDX', 'QRZ');
  assert.ok(q.kind === 'call' && q.href === 'https://www.qrz.com/db/UT3UDX');
  const r = callsign('UT3UDX');
  assert.ok(r.kind === 'call' && r.href === 'https://database.radioid.net/database/view?callsign=UT3UDX');
});

test('monitor alerts name the modes reported down', () => {
  const clock = (iso: string) => iso.slice(11, 16);
  const d = (Down: unknown) => ({ Monitor: { Action: 'restart', Paused: false, Down } }) as unknown as Dashboard;
  assert.deepEqual(monitorAlerts(null, clock), []);
  assert.deepEqual(monitorAlerts({} as Dashboard, clock), []);
  assert.deepEqual(monitorAlerts(d([]), clock), []);
  assert.deepEqual(monitorAlerts(d([
    { mode: 'YSF', state: 'fail', down: true, since: '2026-11-27T12:03:00Z', process: 'YSFGateway', restarts: 2, lastAction: 'restarted YSFGateway' },
    { mode: 'DMR', state: 'warn', down: true, since: '2026-11-27T12:05:00Z', restarts: 3, lastAction: 'restart limit reached (3 per 1h0m0s): operator needed' },
    { mode: 'P25', state: 'on', down: false, restarts: 0 },
  ]), clock), ['YSF Net down since 12:03, restarted 2×', 'DMR Net down since 12:05, restarted 3×, operator needed']);
  assert.deepEqual(monitorAlerts(d([{ mode: 'NXDN', state: 'fail', down: true, restarts: 0 }]), clock), ['NXDN Net down']);
  // Issue #30: the controller itself, with its last error.
  assert.deepEqual(monitorAlerts(d([{ mode: 'MMDVMHost', state: 'fail', down: true, since: '2026-11-27T12:01:00Z', process: 'MMDVMHost',
    restarts: 1, lastAction: 'restarted MMDVMHost', lastError: "MMDVMHost: UARTController.cpp:237: Assertion `!device.empty()' failed." }]), clock),
  ["MMDVMHost not running since 12:01, restarted 1×: MMDVMHost: UARTController.cpp:237: Assertion `!device.empty()' failed."]);
  assert.deepEqual(monitorAlerts(d([{ mode: 'MMDVMHost', state: 'fail', down: true, restarts: 0 }]), clock), ['MMDVMHost not running']);
  assert.deepEqual(monitorAlerts(d('nonsense'), clock), []);
});

test('updateVersion names only a newer, well-formed version', () => {
  assert.equal(updateVersion(null), '');
  assert.equal(updateVersion({ Packages: [{ Name: 'gospot', Installed: '0.12.8-1', Available: '0.12.8-1', Newer: false }] }), '');
  assert.equal(updateVersion({ Version: '0.12.9-1+ci.50', Packages: [] }), '0.12.9-1+ci.50');
  assert.equal(updateVersion({ Version: '<b>x</b>', Packages: [] }), '');
});
