// Quick Setup (WIZ-01): pure helpers of the wizard at /manage/#setup. The
// wizard edits the Configuration page's own controls (the board's sections,
// their names and options) and posts them through the same Apply; nothing
// here decides what gets written. The checks below only give feedback while
// typing: the board's plan and Apply stay the judges.

import { keyLines, systemLabel, type KeyChange } from './apply';
import { parseHz } from './profiles';

export type Option = { value: string; label: string };
export type Control = { kind: string; name?: string; value?: string; text?: string; options?: Option[]; attrs?: Record<string, string> };
export type Cell = { header?: boolean; colspan?: number; label?: string; tooltip?: { title?: string; body?: string }; controls?: Control[] };
export type Row = { id?: string; cells: Cell[] };
export type Section = { id: string; title: string; rows: Row[]; apply: boolean; form?: string };

/** GET /manage/api/setup. */
export type SetupStatus = {
  configured: boolean; reasons: string[]; callsign: string; modem: string; controller: string;
  factoryPassword: boolean; factoryCallsigns: string[]; revision: string;
  /** The serial port each Radio/Modem Type sets. */
  modemPorts?: Record<string, string>;
};

/** GET /manage/api/setup/modem. */
export type ModemCheck = { running: boolean; state: string; detail: string; firmware: string; tcxo: string; controller: string };

/** POST /manage/api/configure with "plan": true. */
export type Plan = { revision: string; changes: KeyChange[]; system: string[]; restart: boolean; enable: string[] };

/** "Skip, I'll use Configuration": remembered per browser. */
export const skipKey = 'gospot-setup-skip';

export type ModeId = 'dmr' | 'ysf' | 'dstar' | 'p25' | 'nxdn' | 'm17' | 'pocsag';

export type SetupMode = {
  id: ModeId; label: string; toggle: string; section: string;
  /** The essential controls of the mode's Configuration section. */
  controls: string[]; help: string;
};

/** The modes the wizard offers, in its order, with the Configuration
 * switch and the controls of their short sub-step. */
export const setupModes: SetupMode[] = [
  { id: 'dmr', label: 'DMR', toggle: 'MMDVMModeDMR', section: 'dmr',
    controls: ['dmrMasterHost', 'dmrMasterHost1', 'bmHSSecurity', 'dmrGatewayNet1En', 'tgifHSSecurity', 'dmrColorCode'],
    help: 'Choose the DMR master this hotspot logs into. BrandMeister needs the Hotspot Security password you set in BrandMeister SelfCare.' },
  { id: 'ysf', label: 'YSF (System Fusion)', toggle: 'MMDVMModeFUSION', section: 'ysf', controls: ['ysfStartupHost'],
    help: 'The reflector YSFGateway links to when it starts.' },
  { id: 'dstar', label: 'D-Star', toggle: 'MMDVMModeDSTAR', section: 'dstar', controls: ['confDefRef'],
    help: 'The reflector and module ircDDBGateway links to (Startup) or offers (Manual).' },
  { id: 'p25', label: 'P25', toggle: 'MMDVMModeP25', section: 'p25', controls: ['p25StartupHost'],
    help: 'The talkgroup P25Gateway links to when it starts.' },
  { id: 'nxdn', label: 'NXDN', toggle: 'MMDVMModeNXDN', section: 'nxdn', controls: ['nxdnStartupHost'],
    help: 'The talkgroup NXDNGateway links to when it starts.' },
  { id: 'm17', label: 'M17', toggle: 'MMDVMModeM17', section: 'm17', controls: ['m17StartupHost'],
    help: 'The reflector and module M17Gateway links to when it starts.' },
  { id: 'pocsag', label: 'POCSAG (paging)', toggle: 'MMDVMModePOCSAG', section: 'pocsag',
    controls: ['pocsagServer', 'pocsagCallsign', 'pocsagAuthKey'],
    help: 'DAPNET pager messages: your DAPNET callsign and the AuthKey from your DAPNET account.' },
];

export type StepId = 'station' | 'modem' | 'frequency' | 'modes' | `mode-${ModeId}` | 'security' | 'summary';
export type SetupKind = 'first' | 'profile';

/** The wizard's steps: a first start covers the station, the modem and the
 * password; a new profile starts at the frequency. Every mode switched on
 * gets its own short step after the mode list. */
export function stepList(kind: SetupKind, modesOn: ModeId[]): StepId[] {
  const modes = setupModes.filter(m => modesOn.includes(m.id)).map(m => `mode-${m.id}` as StepId);
  return kind === 'first'
    ? ['station', 'modem', 'frequency', 'modes', ...modes, 'security', 'summary']
    : ['frequency', 'modes', ...modes, 'summary'];
}

export function stepTitle(step: StepId): string {
  const mode = setupModes.find(m => step === `mode-${m.id}`);
  if (mode) return mode.label;
  return ({ station: 'Station', modem: 'Modem', frequency: 'Frequency', modes: 'Modes', security: 'Security', summary: 'Summary' } as Record<string, string>)[step] ?? step;
}

/** The modes switched on in a form, in wizard order (only switches the page shows). */
export function modesOn(form: Record<string, string>, names: Set<string>): ModeId[] {
  return setupModes.filter(m => names.has(m.toggle) && form[m.toggle] === 'ON').map(m => m.id);
}

/** The names of every value control the sections show (the form's names). */
export function controlNames(sections: Section[], formName = 'config'): Set<string> {
  const out = new Set<string>();
  for (const s of sections) if ((s.form ?? 'config') === formName) {
    for (const r of s.rows) for (const c of r.cells) for (const ctl of c.controls ?? []) {
      if (ctl.name && !['static', 'button', 'link'].includes(ctl.kind)) out.add(ctl.name);
    }
  }
  return out;
}

/** The values the page posts for one form: the shown controls only, as
 * Configure.svelte posts them. */
export function postedForm(sections: Section[], form: Record<string, string>, formName = 'config'): Record<string, string> {
  const names = controlNames(sections, formName);
  return Object.fromEntries(Object.entries(form).filter(([k]) => names.has(k)));
}

export function findControl(sections: Section[], name: string): Control | null {
  for (const s of sections) for (const r of s.rows) for (const c of r.cells) for (const ctl of c.controls ?? []) {
    if (ctl.name === name) return ctl;
  }
  return null;
}

/** One row of the board's Configuration page, as a wizard field: the row's
 * label, its tooltip text and its controls (statics and links included). */
export type Field = { key: string; label: string; help: string; controls: Control[] };

/** The rows holding any of `names` (in page order), from one section or from all. */
export function fieldsFor(sections: Section[], names: string[], sectionId?: string): Field[] {
  const out: Field[] = [];
  for (const s of sections) {
    if (sectionId && s.id !== sectionId) continue;
    s.rows.forEach((r, i) => {
      const controls = r.cells.flatMap(c => c.controls ?? []).filter(c => c.kind !== 'button');
      if (!controls.some(c => c.name && names.includes(c.name))) return;
      const head = r.cells.find(c => c.label && !(c.controls ?? []).length) ?? r.cells.find(c => c.label);
      const label = (head?.label ?? '').replace(/:\s*$/, '');
      out.push({ key: `${s.id}:${r.id ?? i}`, label, help: head?.tooltip?.body ?? '', controls });
    });
  }
  return out;
}

/** Issue #32: a field the page highlights while it is empty or the host
 * file's default (Hotspot Security of a BrandMeister master). */
export function needsAttention(ctl: Control, value: string | undefined): boolean {
  if (ctl.attrs?.required !== '1' || !ctl.name) return false;
  const v = value ?? '';
  return v === '' || v === (ctl.attrs.defaultValue ?? '');
}

// --- Station -------------------------------------------------------------------

/** Feedback on the callsign while typing (the board checks it again). */
export function callsignError(value: string, factory: string[], maxLength = 7): string {
  const v = value.trim();
  if (v === '') return 'Enter your licensed callsign.';
  if (!new RegExp(`^[A-Za-z0-9]{1,${maxLength}}$`).test(v)) return `Use up to ${maxLength} letters and digits, without suffix.`;
  if (factory.includes(v.toUpperCase())) return `${v.toUpperCase()} is the factory callsign: enter your own.`;
  return '';
}

/** Feedback on the DMR ID: empty (kept as it is) or digits. */
export function dmrIdError(value: string, maxLength = 9): string {
  const v = value.trim();
  if (v === '') return '';
  if (!new RegExp(`^[0-9]{1,${maxLength}}$`).test(v)) return `Use up to ${maxLength} digits.`;
  return '';
}

/** Whether a mode that needs the DMR ID (DMR, YSF, P25: the page's DMR ID row) is on. */
export function needsDmrId(modes: ModeId[]): boolean {
  return modes.some(m => m === 'dmr' || m === 'ysf' || m === 'p25');
}

// --- Modem ---------------------------------------------------------------------

export type ModemGroup = { label: string; options: Option[] };

/** How a modem connects, read from its label (the page lists it in one long list). */
export function modemConnection(label: string): 'gpio' | 'usb' | 'other' {
  if (/GPIO|Raspberry Pi Hat|\bHat\b/i.test(label)) return 'gpio';
  if (/USB/i.test(label)) return 'usb';
  return 'other';
}

const groupLabels = { gpio: 'Raspberry Pi hats (GPIO)', usb: 'USB modems', other: 'Other modems and radios' } as const;

/** The Radio/Modem Type options grouped by connection and filtered by the
 * search words; the selected value is always kept, "--" never listed. */
export function modemGroups(options: Option[], query: string, selected = ''): ModemGroup[] {
  const words = query.toLowerCase().split(/\s+/).filter(Boolean);
  const groups: Record<'gpio' | 'usb' | 'other', Option[]> = { gpio: [], usb: [], other: [] };
  for (const o of options) {
    if (o.value === '') continue;
    const text = `${o.label} ${o.value}`.toLowerCase();
    if (o.value !== selected && !words.every(w => text.includes(w))) continue;
    groups[modemConnection(o.label)].push(o);
  }
  return (['gpio', 'usb', 'other'] as const).filter(k => groups[k].length).map(k => ({ label: groupLabels[k], options: groups[k] }));
}

// --- Frequency -----------------------------------------------------------------

/** The amateur bands MMDVM hotspot modems cover. */
export const hotspotBands: { name: string; low: number; high: number }[] = [
  { name: '2 m', low: 144_000_000, high: 148_000_000 },
  { name: '1.25 m', low: 219_000_000, high: 225_000_000 },
  { name: '70 cm', low: 420_000_000, high: 450_000_000 },
  { name: '33 cm', low: 902_000_000, high: 928_000_000 },
  { name: '23 cm', low: 1_240_000_000, high: 1_300_000_000 },
];

export function bandOf(hz: number): string {
  return hotspotBands.find(b => hz >= b.low && hz <= b.high)?.name ?? '';
}

/** Hz as the page shows MHz (six decimals): 433450000 → "433.450000". */
export function mhzText(hz: number): string {
  return `${Math.floor(hz / 1_000_000)}.${String(hz % 1_000_000).padStart(6, '0')}`;
}

/** Hz of a typed MHz value ("433.45", "433.450 000"), or null. */
export function typedHz(text: string): number | null {
  return parseHz(text.replace(/\s+/g, '').replace(/mhz$/i, ''));
}

/** Warnings for the frequency step (never a refusal: the board decides). */
export function frequencyWarnings(duplex: boolean, rxText: string, txText: string): string[] {
  const out: string[] = [];
  const rx = typedHz(rxText), tx = typedHz(duplex ? txText : rxText);
  if (rx === null || tx === null) {
    out.push('Enter the frequency in MHz, for example 433.450.');
    return out;
  }
  for (const [what, hz] of (duplex ? [['RX', rx], ['TX', tx]] : [['The frequency', tx]]) as [string, number][]) {
    if (!bandOf(hz)) out.push(`${what} ${mhzText(hz)} MHz is outside the amateur bands hotspot modems use (2 m, 70 cm, …).`);
  }
  if (duplex && Math.abs(rx - tx) === 1) {
    out.push('RX is 1 Hz away from TX: that is only the board\'s placeholder when you switch to Duplex. Enter your repeater\'s real RX and TX frequencies.');
  } else if (duplex && rx === tx) {
    out.push('RX and TX are the same: choose Simplex for a hotspot on one frequency.');
  }
  return out;
}

// --- Summary -------------------------------------------------------------------

/** The plan as the summary lists it: "file [section] key: was → will be"
 * (secrets masked by the board) and the names of the system settings. */
export function planLines(plan: Plan): { keys: string[]; settings: string[] } {
  return { keys: keyLines(plan.changes), settings: plan.system.map(systemLabel) };
}

/** A profile name from the modes and the frequency: "DMR+YSF 433.450". */
export function suggestedName(modes: ModeId[], freqText: string, taken: string[] = []): string {
  const labels: Record<ModeId, string> = { dmr: 'DMR', ysf: 'YSF', dstar: 'D-Star', p25: 'P25', nxdn: 'NXDN', m17: 'M17', pocsag: 'POCSAG' };
  const hz = typedHz(freqText);
  const base = [modes.length ? modes.map(m => labels[m]).join('+') : 'No mode', hz === null ? '' : (hz / 1_000_000).toFixed(3)]
    .filter(Boolean).join(' ').slice(0, 40).trimEnd();
  const used = new Set(taken.map(t => t.toLowerCase()));
  if (!used.has(base.toLowerCase())) return base;
  for (let i = 2; i < 100; i++) {
    const suffix = ` (${i})`;
    const n = base.slice(0, 40 - suffix.length).trimEnd() + suffix;
    if (!used.has(n.toLowerCase())) return n;
  }
  return '';
}

/** The step a refusal of the board belongs to, from the field its message names. */
export function stepOfError(message: string): StepId | null {
  const rules: [RegExp, StepId][] = [
    [/^(Node Callsign|CCS7\/DMR ID|NXDN ID|System Time ?Zone|Latitude|Longitude|Town|Country|Hostname)/i, 'station'],
    [/^Radio\/Modem Type/i, 'modem'],
    [/^(Radio Frequency|Controller Mode)/i, 'frequency'],
    [/(DMR Master|BrandMeister|Hotspot Security|DMR Colou?r Code|TGIF)/i, 'mode-dmr'],
    [/YSF/i, 'mode-ysf'],
    [/(D-Star|Reflector)/i, 'mode-dstar'],
    [/P25/i, 'mode-p25'],
    [/NXDN/i, 'mode-nxdn'],
    [/M17/i, 'mode-m17'],
    [/(POCSAG|DAPNET)/i, 'mode-pocsag'],
    [/password/i, 'security'],
  ];
  return rules.find(([re]) => re.test(message))?.[1] ?? null;
}

/** Whether the admin page should open the wizard: the board is not set up
 * and this browser did not choose "Skip, I'll use Configuration". */
export function shouldOpenSetup(status: Pick<SetupStatus, 'configured'> | null, skipped: boolean): boolean {
  return !!status && !status.configured && !skipped;
}

/** Why the board is not set up, for the banners. */
export function setupReasonText(status: Pick<SetupStatus, 'reasons'>): string {
  const parts = status.reasons.map(r => r === 'callsign' ? 'no callsign of your own' : r === 'modem' ? 'no modem chosen' : r);
  return parts.join(' and ');
}
