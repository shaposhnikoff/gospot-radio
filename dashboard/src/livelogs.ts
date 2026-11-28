// Live Logs (admin/live_modem_log.php) with a source selector: the sources
// come from /manage/api/livelog/sources (LOG_SOURCES in gospot.conf); the page
// sends only a source id, a day and its position in that log.

export type LogSource = {
  id: string; label: string; kind: 'file' | 'unit' | 'path';
  available: boolean; hasToday: boolean; reason?: string; days?: string[]; running?: boolean;
  /** Why the program writes no log GoSpot reads ([Log] FileLevel 0, ...). */
  logging?: string;
};
export type SourceList = { default: string; today: string; sources: LogSource[] };
/** source null is the classic page (no source sent); day null follows today. */
export type Selection = { source: string | null; day: string | null };
export type Position = { offset: number | null; cursor: string | null };

const idPattern = /^[a-z0-9][a-z0-9_-]{0,31}$/;
const dayPattern = /^\d{4}-\d{2}-\d{2}$/;

export function isSourceId(v: unknown): v is string {
  return typeof v === 'string' && idPattern.test(v);
}

function isSource(v: unknown): v is LogSource {
  if (!v || typeof v !== 'object') return false;
  const s = v as Partial<LogSource>;
  return isSourceId(s.id) && typeof s.label === 'string' && s.label.length <= 32 &&
    (s.kind === 'file' || s.kind === 'unit' || s.kind === 'path') &&
    typeof s.available === 'boolean' && typeof s.hasToday === 'boolean' &&
    (s.reason === undefined || typeof s.reason === 'string') &&
    (s.running === undefined || typeof s.running === 'boolean') &&
    (s.logging === undefined || (typeof s.logging === 'string' && s.logging.length <= 128)) &&
    (s.days === undefined || (Array.isArray(s.days) && s.days.every(d => typeof d === 'string' && dayPattern.test(d))));
}

/** parseSources checks the shape of the sources reply. */
export function parseSources(v: unknown): SourceList | null {
  if (!v || typeof v !== 'object') return null;
  const r = v as Partial<SourceList>;
  if (typeof r.default !== 'string' || typeof r.today !== 'string' || !dayPattern.test(r.today) ||
    !Array.isArray(r.sources) || r.sources.length > 64 || !r.sources.every(isSource)) return null;
  return { default: r.default, today: r.today, sources: r.sources };
}

/** #logs is the classic page; #logs-<id> opens that source. */
export function sourceFromHash(hash: string): string | null {
  const id = hash.replace(/^#/, '').match(/^logs-(.+)$/)?.[1] ?? null;
  return isSourceId(id) ? id : null;
}

export function hashFor(source: string | null): string {
  return source ? `#logs-${source}` : '#logs';
}

function query(sel: Selection, pos?: Position): string {
  const q = new URLSearchParams();
  if (sel.source) q.set('source', sel.source);
  if (sel.source && sel.day) q.set('day', sel.day);
  if (pos?.cursor != null) q.set('cursor', pos.cursor);
  else if (pos?.offset != null) q.set('offset', String(pos.offset));
  const s = q.toString();
  return s ? '?' + s : '';
}

export function pollURL(sel: Selection, pos: Position): string {
  return '/manage/api/livelog' + query(sel, pos);
}

export function downloadURL(sel: Selection): string {
  return '/manage/api/livelog/download' + query(sel);
}

/** optionLabel is the selector text: the label and why it has nothing to show. */
export function optionLabel(s: LogSource): string {
  const notes = [s.reason, s.running === false ? 'stopped' : ''].filter(Boolean);
  return notes.length ? `${s.label} (${notes.join(', ')})` : s.label;
}

/** loggingNote: the line under the controls when the program writes no log. */
export function loggingNote(s: LogSource | undefined): string {
  if (!s?.logging) return '';
  return `${s.label}: ${s.logging}, so it writes no log here. Set [Log] FileLevel=1 and FilePath to the GoSpot ` +
    'log directory in Expert > Quick Edit, then restart it.';
}

/** initialDay: today's log, or the newest day when there is none today. */
export function initialDay(s: LogSource | undefined, today: string): string | null {
  if (!s || s.kind !== 'file' || s.hasToday || !s.days?.length) return null;
  return s.days[0] === today ? null : s.days[0];
}

/** dayOptions: today (followed live) first, then the other days with a log. */
export function dayOptions(s: LogSource | undefined, today: string): { value: string; label: string }[] {
  if (!s || s.kind !== 'file') return [];
  return [{ value: '', label: `${today} (today)` },
    ...(s.days ?? []).filter(d => d !== today).map(d => ({ value: d, label: d }))];
}

/** filterLines keeps the lines containing needle, ignoring case. */
export function filterLines(text: string, needle: string): string {
  const n = needle.trim().toLowerCase();
  if (!n) return text;
  return text.split('\n').filter(l => l.toLowerCase().includes(n)).join('\n');
}

/** The window keeps at most this many characters, dropping whole old lines. */
export const windowLimit = 1 << 20;

export function appendCapped(text: string, add: string, limit = windowLimit): string {
  const all = text + add;
  if (all.length <= limit) return all;
  const cut = all.indexOf('\n', all.length - limit);
  return cut < 0 ? all.slice(all.length - limit) : all.slice(cut + 1);
}
