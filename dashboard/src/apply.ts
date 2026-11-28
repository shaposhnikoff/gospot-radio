// Apply UX shared by Configuration, Expert Quick/Full Edit and the profile
// switch (issue #33): a form is "dirty" while any value differs from the one
// the board showed, the pressed button shows progress with the elapsed time,
// and the result is a summary card built from the board's reply.

/** A key the Apply changed, values of secret keys masked by the board. */
export type KeyChange = { file: string; section: string; key: string; from: string | null; to: string | null; masked?: boolean };

/** The board's reply to a successful Apply (fields it does not send are absent). */
export type ApplyReply = {
  ok?: boolean; changed?: string[]; restarted?: string[]; enabled?: string[];
  changes?: KeyChange[]; system?: string[]; warning?: string;
};

/** The summary card: ok, a title, labelled lines and the changed keys. */
export type ApplyResult = {
  ok: boolean; title: string; lines: [string, string][]; keys: string[]; note?: string;
};

type Ctl = { kind: string; name?: string; value?: string };
type Sec = { form?: string; rows: { cells: { controls?: Ctl[] }[] }[] };

const valueless = new Set(['static', 'button', 'link']);

/** The value every named control shows, the first one of a name winning
 * (what Configure.svelte keeps in its form). */
export function shownValues(sections: Sec[]): Record<string, string> {
  const out: Record<string, string> = {};
  for (const s of sections) for (const row of s.rows) for (const c of row.cells) for (const ctl of c.controls ?? []) {
    if (ctl.name && !valueless.has(ctl.kind) && !(ctl.name in out)) out[ctl.name] = ctl.value ?? '';
  }
  return out;
}

/** The control names of one form (sections without a form are "config"). */
export function formNames(sections: Sec[], formName: string): Set<string> {
  const names = new Set<string>();
  for (const s of sections) if ((s.form ?? 'config') === formName) {
    for (const row of s.rows) for (const c of row.cells) for (const ctl of c.controls ?? []) {
      if (ctl.name && !valueless.has(ctl.kind)) names.add(ctl.name);
    }
  }
  return names;
}

/** The names among `names` whose value differs from the shown one. A field
 * the page has not shown yet counts as shown empty. Toggles (ON/OFF), selects,
 * radios, text and password fields are all plain strings here; a section a
 * switch revealed counts through its own fields, and is gone from `names`
 * again once the switch is back. */
export function dirtyNames(current: Record<string, string>, shown: Record<string, string>, names: Iterable<string>): string[] {
  const out: string[] = [];
  for (const n of names) if ((current[n] ?? '') !== (shown[n] ?? '')) out.push(n);
  return out;
}

/** Whether a form's Apply is active: something changed, or the board says
 * the untouched form still writes something (a board without a controller
 * marker, issue #28). */
export function applyActive(current: Record<string, string>, shown: Record<string, string>, names: Iterable<string>, pending = false): boolean {
  return pending || dirtyNames(current, shown, names).length > 0;
}

/** After an Apply of one form: the values to keep from what the operator had
 * typed in the other forms (their unsaved edits survive the rebuild). */
export function keepOtherEdits(current: Record<string, string>, shown: Record<string, string>, applied: Set<string>): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [k, v] of Object.entries(current)) if (!applied.has(k) && v !== (shown[k] ?? '')) out[k] = v;
  return out;
}

/** A controller switch changes the whole admin (menus, pages), so that Apply
 * reloads the page instead of rebuilding the sections in place. */
export function needsFullReload(posted: Record<string, string>, shown: Record<string, string>): boolean {
  return 'controllerSoft' in posted && 'controllerSoft' in shown && posted.controllerSoft !== shown.controllerSoft;
}

/** The status line while an Apply runs: what the board does, and the seconds. */
export function progressText(phases: string[], elapsedMs: number): string {
  return `${phases.join(' ')} ${Math.max(0, Math.floor(elapsedMs / 1000))} s`;
}

export const radioPhases = ['Writing files…', 'Restarting radio services…'];

function keyPlace(c: KeyChange): string {
  return c.section ? `${c.file} [${c.section}] ${c.key}` : `${c.file} ${c.key}`;
}

function keyValue(v: string | null, side: 'from' | 'to'): string {
  if (v === null) return side === 'from' ? '(not set)' : '(removed)';
  return v === '' ? '(empty)' : v;
}

/** One line per changed key, "file [section] key: was → now". */
export function keyLines(changes: KeyChange[] | undefined): string[] {
  return (changes ?? []).map(c => `${keyPlace(c)}: ${keyValue(c.from, 'from')} → ${keyValue(c.to, 'to')}`);
}

const systemNames: Record<string, string> = {
  modem_ini: 'controller marker (modem, Hotspot Security)', controller: 'controller software', modem: 'Radio/Modem Type',
  hostname: 'hostname', timezone: 'time zone', password: 'Remote Access Password', autoap_psk: 'Auto AP PSK',
};

/** The operator's name of a system setting an Apply changes (never its value). */
export function systemLabel(op: string): string {
  return systemNames[op] ?? op;
}

/** The summary card of a successful Apply. */
export function applyResult(title: string, r: ApplyReply): ApplyResult {
  const lines: [string, string][] = [];
  const changed = r.changed ?? [];
  const system = (r.system ?? []).map(systemLabel);
  if (!changed.length && !system.length) {
    return { ok: true, title, lines: [['Changed', 'nothing: the board already had these values']], keys: [] };
  }
  lines.push(['Changed', changed.length ? changed.join(', ') : '-']);
  if (system.length) lines.push(['Settings', system.join(', ')]);
  lines.push(['Restarted', (r.restarted ?? []).length ? r.restarted!.map(u => u.replace(/\.service$/, '')).join(', ') : 'nothing']);
  if ((r.enabled ?? []).length) lines.push(['Enabled at boot', r.enabled!.map(u => u.replace(/\.service$/, '')).join(', ')]);
  return { ok: true, title, lines, keys: keyLines(r.changes), note: r.warning };
}

/** The card of a refused or failed Apply: the board's message and what it
 * means for the files. */
export function failureResult(message: string, status: number): ApplyResult {
  let note = 'Nothing was written.';
  if (/restored/i.test(message)) note = 'A step failed: the previous files were put back and the services restarted with them.';
  else if (status === 409) note = 'Nothing was written: reload the page and make the change again.';
  else if (status === 0) note = 'The board did not answer; reload the page to see what it has now.';
  return { ok: false, title: message || 'Apply failed', lines: [], keys: [], note };
}
