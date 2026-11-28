// Configuration profiles (PROF-01): pure helpers of the Profiles page.

export type ProfileSummary = {
  id: string; name: string; description: string; created: string; updated: string;
  controls: number; modes: string[]; frequency?: string;
  rx?: string; tx?: string; // MHz as stored; equal on a simplex profile
  pinned?: boolean;
};

export type ActiveProfile = {
  id: string; name: string; appliedAt: string; modified: boolean;
  previous?: { id: string; name: string };
} | null;

export type ProfileCapture = { revision: string; controls: ProfileControlChange[] };

export type ProfileKeyChange = {
  file: string; section: string; key: string; from: string | null; to: string | null; masked?: boolean;
};

export type ProfileControlChange = { control: string; from: string; to: string };

export type ProfilePreview = {
  revision: string; controls: ProfileControlChange[]; changes: ProfileKeyChange[];
  system: string[]; skipped: string[]; restart: boolean;
};

export const profileNameMax = 40;
export const profileDescriptionMax = 200;

const chars = (s: string) => [...s].length;
// The server's rule: printable characters only (no control or format codes).
const unprintable = /[\p{Cc}\p{Cf}\p{Zl}\p{Zp}]/u;

/** The reason a profile name is refused, or '' when it is valid. */
export function profileNameError(name: string, taken: string[] = [], self = ''): string {
  if (name.trim() === '') return 'Enter a profile name.';
  if (name !== name.trim()) return 'The name must not start or end with a space.';
  if (chars(name) > profileNameMax) return `Use at most ${profileNameMax} characters.`;
  if (unprintable.test(name)) return 'Use printable characters only.';
  if (taken.some(t => t.toLowerCase() === name.toLowerCase() && t.toLowerCase() !== self.toLowerCase())) {
    return `A profile named ${name} already exists.`;
  }
  return '';
}

export function profileDescriptionError(text: string): string {
  if (text !== text.trim()) return 'The description must not start or end with a space.';
  if (chars(text) > profileDescriptionMax) return `Use at most ${profileDescriptionMax} characters.`;
  if (unprintable.test(text)) return 'Use printable characters only.';
  return '';
}

/** "file [Section] Key" of a planned change; keys before any section have none. */
export function changePlace(c: ProfileKeyChange): string {
  return c.section ? `${c.file} [${c.section}] ${c.key}` : `${c.file} ${c.key}`;
}

export function changeValue(v: string | null, side: 'from' | 'to'): string {
  if (v === null) return side === 'from' ? '(not set)' : '(removed)';
  return v === '' ? '(empty)' : v;
}

/** One line per planned key change: "mmdvmhost [DMR] ColorCode: 1 → 7". */
export function diffLines(p: Pick<ProfilePreview, 'changes'>): string[] {
  return p.changes.map(c => `${changePlace(c)}: ${changeValue(c.from, 'from')} → ${changeValue(c.to, 'to')}`);
}

export function profileModes(p: ProfileSummary): string {
  return p.modes.length ? p.modes.join(', ') : 'no mode';
}

/** Whether a parsed file looks like a GoSpot profile export. */
export function isProfileExport(v: unknown): v is { gospotProfile: 1; name: string; description?: string; values: Record<string, string> } {
  if (!v || typeof v !== 'object') return false;
  const o = v as Record<string, unknown>;
  return o.gospotProfile === 1 && typeof o.name === 'string' && !!o.values && typeof o.values === 'object' && !Array.isArray(o.values)
    && Object.values(o.values as object).every(x => typeof x === 'string')
    && (o.description === undefined || typeof o.description === 'string');
}

// --- the Profiles page: modes, frequencies, filters, quick keys -------------

const modeNames: Record<string, string> = { DSTAR: 'D-Star', FUSION: 'YSF' };
/** Display order of the mode chips and filters; cross-modes follow. */
export const modeOrder = ['DMR', 'DSTAR', 'FUSION', 'NXDN', 'P25', 'M17', 'POCSAG'];

/** The operator's name of a mode switch: FUSION → YSF, DSTAR → D-Star. */
export function modeLabel(mode: string): string {
  return modeNames[mode] ?? mode;
}

/** The colour family of a mode chip (one per mode, the same everywhere). */
export function modeTone(mode: string): string {
  const i = modeOrder.indexOf(mode);
  return i < 0 ? 'cross' : mode.toLowerCase();
}

/** The modes of a profile in display order. */
export function sortedModes(modes: string[]): string[] {
  const rank = (m: string) => (modeOrder.indexOf(m) < 0 ? modeOrder.length : modeOrder.indexOf(m));
  return [...modes].sort((a, b) => rank(a) - rank(b) || a.localeCompare(b));
}

export type ModeFilter = { mode: string; label: string; count: number };

/** "All · n" and one filter per mode some profile switches on, with counts. */
export function modeFilters(profiles: Pick<ProfileSummary, 'modes'>[]): ModeFilter[] {
  const counts = new Map<string, number>();
  for (const p of profiles) for (const m of new Set(p.modes)) counts.set(m, (counts.get(m) ?? 0) + 1);
  return [{ mode: '', label: 'All', count: profiles.length },
    ...sortedModes([...counts.keys()]).map(m => ({ mode: m, label: modeLabel(m), count: counts.get(m)! }))];
}

export function filterProfiles<T extends Pick<ProfileSummary, 'modes'>>(profiles: T[], mode: string): T[] {
  return mode === '' ? profiles : profiles.filter(p => p.modes.includes(mode));
}

/** Hz of a stored MHz value ("433.900000" → 433900000), or null. */
export function parseHz(mhz: string | undefined): number | null {
  const m = /^(\d{1,4})(?:\.(\d{1,6}))?$/.exec((mhz ?? '').trim());
  if (!m) return null;
  return Number(m[1]) * 1_000_000 + Number((m[2] ?? '').padEnd(6, '0'));
}

/** 433900000 → "433.900 000" (MHz, the Hz digits grouped by three). */
export function formatMHz(hz: number): string {
  const mhz = Math.floor(hz / 1_000_000);
  const rest = String(hz % 1_000_000).padStart(6, '0');
  return `${mhz}.${rest.slice(0, 3)} ${rest.slice(3)}`;
}

export type FrequencyView =
  | { kind: 'simplex'; freq: string }
  | { kind: 'duplex'; rx: string; tx: string; splitHz: number };

/** How a profile's frequency reads: one simplex line or RX and TX lines. */
export function frequencyView(p: Pick<ProfileSummary, 'rx' | 'tx' | 'frequency'>): FrequencyView | null {
  const rx = parseHz(p.rx), tx = parseHz(p.tx);
  if (rx === null || tx === null) return null;
  if (!(p.frequency ?? '').startsWith('RX ')) return { kind: 'simplex', freq: formatMHz(rx) };
  return { kind: 'duplex', rx: formatMHz(rx), tx: formatMHz(tx), splitHz: Math.abs(rx - tx) };
}

/** RX and TX 1 Hz apart: almost always a typo (or GoSpot's own duplex switch, which sets RX = TX - 1 Hz). */
export function oneHzSplit(p: Pick<ProfileSummary, 'rx' | 'tx' | 'frequency'>): boolean {
  const v = frequencyView(p);
  return v?.kind === 'duplex' && v.splitHz === 1;
}

/** "433.900 000 MHz simplex" or "RX 433.799 999 · TX 433.800 000 MHz duplex". */
export function frequencyLine(p: Pick<ProfileSummary, 'rx' | 'tx' | 'frequency'>): string {
  const v = frequencyView(p);
  if (!v) return '';
  return v.kind === 'simplex' ? `${v.freq} MHz simplex` : `RX ${v.rx} · TX ${v.tx} MHz duplex`;
}

/** Whether a key press belongs to a text field (quick keys are ignored there). */
export function isTypingTarget(el: unknown): boolean {
  if (!el || typeof el !== 'object') return false;
  const e = el as { tagName?: string; isContentEditable?: boolean; type?: string };
  const tag = (e.tagName ?? '').toUpperCase();
  if (tag === 'TEXTAREA' || tag === 'SELECT' || e.isContentEditable) return true;
  return tag === 'INPUT' && !['button', 'submit', 'reset', 'checkbox', 'radio'].includes((e.type ?? 'text').toLowerCase());
}

export const quickKeyCount = 9;

/** The quick key (1–9) a key press asks for, or 0: plain digit keys only, never while typing. */
export function quickKey(e: { key: string; ctrlKey?: boolean; metaKey?: boolean; altKey?: boolean; target?: unknown; repeat?: boolean }): number {
  if (e.ctrlKey || e.metaKey || e.altKey || e.repeat || isTypingTarget(e.target)) return 0;
  return /^[1-9]$/.test(e.key) ? Number(e.key) : 0;
}

/** A free name for a copy: "<name> copy", "<name> copy 2", … within 40 characters. */
export function copyName(name: string, taken: string[]): string {
  const used = new Set(taken.map(t => t.toLowerCase()));
  for (let i = 1; i < 100; i++) {
    const suffix = i === 1 ? ' copy' : ` copy ${i}`;
    const base = [...name].slice(0, profileNameMax - suffix.length).join('').trimEnd();
    const n = base + suffix;
    if (!used.has(n.toLowerCase())) return n;
  }
  return '';
}

// --- requests -----------------------------------------------------------------

export type ProfileList = { csrf: string; profiles: ProfileSummary[]; active: ActiveProfile; limit: number };
export type Reply<T> = { ok: true; data: T } | { ok: false; error: string; status: number };

export async function loadProfiles(): Promise<Reply<ProfileList>> {
  const r = await fetch('/manage/api/profiles', { cache: 'no-store' }).catch(() => null);
  if (!r) return { ok: false, error: 'No response from the board', status: 0 };
  if (!r.ok) return { ok: false, error: (await r.text()).trim() || `Request failed (${r.status})`, status: r.status };
  return { ok: true, data: await r.json() as ProfileList };
}

/** One POST action on /manage/api/profiles with the page's CSRF token. */
export async function postProfiles<T>(csrf: string, body: Record<string, unknown>): Promise<Reply<T>> {
  const r = await fetch('/manage/api/profiles', {
    method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf }, body: JSON.stringify(body),
  }).catch(() => null);
  if (!r) return { ok: false, error: 'No response from the board', status: 0 };
  if (!r.ok) return { ok: false, error: (await r.text()).trim() || `Request failed (${r.status})`, status: r.status };
  return { ok: true, data: await r.json() as T };
}

/** The profile a switch dialog is open for; verb sets its wording. */
export type SwitchTarget = { id: string; name: string; verb?: 'switch' | 'reapply' | 'revert' | 'back' };

export type ApplyReply = { changed: string[]; restarted: string[]; warning?: string };

/** The operator's message after a switch. */
export function appliedMessage(name: string, d: ApplyReply): string {
  return `Profile ${name} applied. ` + (d.changed.length
    ? `Changed: ${d.changed.join(', ')}.` + (d.restarted.length ? ` Restarted: ${d.restarted.join(', ')}.` : '')
    : 'The settings already matched; nothing was written.');
}
