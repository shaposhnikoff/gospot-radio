// Configuration profiles (PROF-01): pure helpers of the Profiles page.

export type ProfileSummary = {
  id: string; name: string; description: string; created: string; updated: string;
  controls: number; modes: string[]; frequency?: string;
};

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
