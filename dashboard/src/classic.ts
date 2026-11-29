// Formatting rules ported from Pi-Star_DV_Dash mmdvmhost/lh.php, localtx.php
// and functions.php (revision 10bf34c9).

import type { DStarInfo } from './dstar';

export type Cell = { label: string; state: 'on' | 'fail' | 'warn' | 'off' };
export type Row = {
  time: string; clock: string; mode: string; callsign: string; target: string; source: string;
  duration: number | null; loss: number | null; ber: number | null; rssi: number | null; live: boolean;
  suffix?: string; note?: string;
  // DMRIds.dat / TGList names from the Go backend ("" when unknown).
  name?: string; targetName?: string;
};
export type Dashboard = {
  Hostname: string; Callsign: string; Version: string; Release: string; Controller: string;
  Modes: Cell[] | null; Networks: Cell[] | null;
  TRX: { kind: string; mode: string; label: string };
  TX: string; RX: string; Firmware: string; TCXO: string;
  DStar: { RPT1: string; RPT2: string; APRS: string; IRC: string } | null;
  DMR: { ID: string; CC: string; TS1: boolean; TS2: boolean; Network: boolean; Masters: string[] | null } | null;
  YSF: { Code: string; Link: string } | null;
  P25: { Code: string; Link: string } | null;
  NXDN: { Code: string; Link: string } | null;
  M17: { Code: string; Link: string } | null;
  POCSAG: { TX: string; Master: string } | null;
  DStarInfo?: DStarInfo | null;
  Heard: Row[] | null; Local: Row[] | null; HeardReady: boolean; TimeZone: string; Now: string;
  Theme?: Theme;
  // The network status monitor (MON-01), when it runs: the modes it reports down.
  Monitor?: { Action: string; Paused: boolean; Down: MonitorMode[] | null } | null;
  Profile?: { Name: string; AppliedAt: string; Modified: boolean } | null;
  // The names of the pinned profiles, pinned order (PROF-01).
  PinnedProfiles?: string[] | null;
  // The controller marker names no Radio/Modem Type yet (issue #31).
  NoModem?: boolean;
  // The last successful check of the GoSpot apt repository (absent before one,
  // after a failure or with UPDATE_CHECK_ENABLE=0); Version only when newer.
  Update?: UpdateInfo | null;
};

export type UpdateInfo = {
  Version?: string;
  Packages: { Name: string; Installed: string; Available: string; Newer: boolean }[] | null;
};

/** The version the "Update available" notice names, or '' when up to date or unknown. */
export function updateVersion(u: UpdateInfo | null | undefined): string {
  return typeof u?.Version === 'string' && /^[0-9A-Za-z.+~:-]{1,128}$/.test(u.Version) ? u.Version : '';
}

/** "Profile: <name>" of the configuration profile applied last, "(modified)" after a manual change. */
export function profileLabel(d: Dashboard | null | undefined): string {
  const p = d?.Profile;
  if (!p || typeof p.Name !== 'string' || p.Name === '') return '';
  return `Profile: ${p.Name}${p.Modified ? ' (modified)' : ''}`;
}

/** The pinned profiles to show next to the active one (the active one left out). */
export function pinnedProfiles(d: Dashboard | null | undefined): string[] {
  const list = Array.isArray(d?.PinnedProfiles) ? d!.PinnedProfiles!.filter(n => typeof n === 'string' && n !== '') : [];
  const active = d?.Profile?.Name;
  return list.filter(n => n !== active);
}

export type MonitorMode = {
  mode: string; state: string; down: boolean; since?: string; process?: string;
  restarts: number; lastAction?: string; lastAt?: string;
  // The controller entry ("MMDVMHost", issue #30): its last error line.
  lastError?: string;
};

const hhmm = (iso: string) => {
  const t = new Date(iso);
  return Number.isNaN(t.getTime()) ? '' : `${String(t.getHours()).padStart(2, '0')}:${String(t.getMinutes()).padStart(2, '0')}`;
};

// One line per mode the monitor reports down, e.g. "YSF Net down since 12:03,
// restarted 2×" or "... operator needed" once the restart budget is spent;
// the controller as "MMDVMHost not running since 12:03, ...: <last error>".
export function monitorAlerts(d: Dashboard | null | undefined, clock: (iso: string) => string = hhmm): string[] {
  const down = d?.Monitor?.Down;
  if (!Array.isArray(down)) return [];
  return down.filter(m => m && typeof m.mode === 'string' && m.down).map(m => {
    const controller = m.mode === 'MMDVMHost';
    let line = controller ? 'MMDVMHost not running' : `${m.mode} Net down`;
    if (m.since && clock(m.since)) line += ` since ${clock(m.since)}`;
    if (m.restarts > 0) line += `, restarted ${m.restarts}×`;
    if (m.lastAction?.includes('operator needed')) line += ', operator needed';
    if (controller && typeof m.lastError === 'string' && m.lastError) line += `: ${m.lastError}`;
    return line;
  });
}

// /etc/gospot-css.ini as css/pistar-css.php applies it (colours are validated
// hex values from the server); BannerH1/BannerExt are shown as plain text.
export type Theme = {
  Page: string; Content: string; Banners: string; BannerText: string; BannerDrop: string; HeadDrop: string;
  Text: string; Even: string; Odd: string; BannerH1: string; BannerExt: string; Lookup: string;
};

const themeVars: [keyof Theme, string][] = [
  ['Page', 'page'], ['Content', 'content'], ['Banners', 'banners'], ['BannerText', 'banner-text'], ['BannerDrop', 'banner-drop'],
  ['HeadDrop', 'head-drop'], ['Text', 'text'], ['Even', 'even'], ['Odd', 'odd'],
];

export function themeStyle(t: Theme | undefined): [string, string][] {
  if (!t) return [];
  return themeVars.filter(([k]) => /^[0-9a-f]{3}([0-9a-f]{3})?$/.test(t[k])).map(([k, v]) => ['--ps-' + v, '#' + t[k]]);
}

export function applyTheme(t: Theme | undefined, root: HTMLElement = document.documentElement): void {
  for (const [name, value] of themeStyle(t)) root.style.setProperty(name, value);
}

export const red = 'background:#f33;';
export const green = 'background:#1d1;';
export const amber = 'background:#fa0;';

export function cellStyle(state: Cell['state']): string {
  switch (state) {
    case 'on': return 'background:#0b0; color:#030; width:50%;';
    case 'fail': return 'background:#b00; color:#500; width:50%;';
    case 'warn': return 'background:#ff9; color:#030; width:50%;';
    default: return 'background:#606060; color:#b0b0b0;';
  }
}

const hangColour: Record<string, string> = { 'D-Star': '#ade', DMR: '#f93', YSF: '#ff9', P25: '#f9f', NXDN: '#c9f', M17: '#f9f', FM: '#f9f' };

export function trxStyle(kind: string, mode: string): string {
  switch (kind) {
    case 'tx': return red;
    case 'rx': case 'pocsag': return 'background:#4aa361;';
    case 'hang': return `background:${hangColour[mode] ?? '#0b0'};`;
    case 'listening': return 'background:#0b0; color:#030;';
    case 'offline': return 'background:#606060; color:#b0b0b0;';
    default: return '';
  }
}

export const modeLabel = (mode: string) => mode.replace('Slot ', 'TS');

export function target(raw: string): string {
  const padded = raw.length === 1 ? raw.padStart(8, ' ') : raw;
  return raw.startsWith('CQCQCQ') ? padded : padded.replaceAll(' ', ' ');
}

export type CallsignView =
  | { kind: 'text'; text: string }
  | { kind: 'id'; text: string; href: string }
  | { kind: 'call'; text: string; href: string; gps: string };

export function callsign(raw: string, lookup = 'RadioID'): CallsignView {
  if (/^[0-9]+(\.[0-9]+)?$/.test(raw)) {
    return Number(raw) > 9999
      ? { kind: 'id', text: raw, href: 'https://database.radioid.net/database/view?id=' + encodeURIComponent(raw) }
      : { kind: 'text', text: raw };
  }
  if (!/[A-Za-z].*[0-9]|[0-9].*[A-Za-z]/.test(raw)) return { kind: 'text', text: raw };
  const dash = raw.indexOf('-');
  const trimmed = dash > 0 ? raw.slice(0, dash) : raw;
  const url = encodeURIComponent(trimmed);
  // lh.php: RadioID or QRZ, chosen in Expert > CSS Tool > Lookup Service.
  const href = (lookup === 'QRZ' ? 'https://www.qrz.com/db/' : 'https://database.radioid.net/database/view?callsign=') + url;
  return { kind: 'call', text: trimmed, href, gps: 'https://aprs.fi/#!call=' + url + '*' };
}

export function liveSeconds(row: Row, now: string): string {
  const seconds = (Date.parse(now) - Date.parse(row.time)) / 1000;
  return seconds < 999 ? `${Math.max(0, Math.round(seconds))}+` : '∞';
}

export const duration = (row: Row) => row.note === 'TOut' && row.duration == null ? 'TOut' : row.duration == null ? '' : row.duration.toFixed(1);
export const loss = (row: Row) => row.loss == null ? (row.source === 'RF' ? '0%' : '') : `${row.loss}%`;
export const ber = (row: Row) => row.ber == null ? (row.note === 'TOut' ? '??%' : '') : `${row.ber.toFixed(1)}%`;
// lh.php shows data transfers as one green cell instead of the metrics.
export const dataNote = (row: Row) => row.note === 'DMR Data' || row.note === 'POCSAG Data';

export function lossStyle(row: Row): string {
  const v = row.loss ?? 0;
  if (v < 1) return '';
  if (v === 1) return green;
  if (v <= 3) return amber;
  return red;
}

export function berStyle(row: Row): string {
  const v = row.ber ?? 0;
  if (v === 0) return '';
  if (v <= 1.9) return green;
  if (v >= 2.0 && v <= 4.9) return amber;
  return red;
}

// functions.php: S-meter from the average dBm.
export function rssi(row: Row): string {
  if (row.rssi == null) return '';
  const raw = Math.trunc(row.rssi);
  const rel = raw + 93;
  const signal = Math.min(9, Math.max(0, Math.round(rel / 6 + 9)));
  return rel > 0 ? `S${signal}+${rel}dB (${raw})` : `S${signal} (${raw})`;
}
