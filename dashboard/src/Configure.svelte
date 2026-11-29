<script lang="ts">
  // admin/configure.php: the server sends every visible section as rows of
  // cells and controls (panel/configure_*.go); this page renders them in the
  // classic markup and posts the whole form on any "Apply Changes". Switching
  // a mode previews its sections at once (CFG-01).
  import { onMount, tick } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import ApplyStatus from './ApplyStatus.svelte';
  import {
    applyActive, applyResult, failureResult, formNames, keepOtherEdits, needsFullReload, radioPhases, shownValues,
    type ApplyReply, type ApplyResult,
  } from './apply';
  import { setupReasonText, type SetupStatus } from './setup';
  import { filterOptions, searchable } from './selectsearch';

  type Option = { value: string; label: string };
  type Control = { kind: string; name?: string; value?: string; text?: string; options?: Option[]; attrs?: Record<string, string> };
  type Cell = { header?: boolean; colspan?: number; align?: string; style?: string; label?: string; tooltip?: { title?: string; body?: string }; controls?: Control[] };
  type Section = { id: string; title: string; rows: { id?: string; cells: Cell[] }[]; apply: boolean; form?: string };

  let csrf = '';
  let revision = '';
  let sections = $state<Section[] | null>(null);
  let form = $state<Record<string, string>>({});
  // Issue #33: the values the board showed (the last GET, plus the fields a
  // preview revealed); a form is dirty while its values differ from these.
  let shown = $state<Record<string, string>>({});
  // Forms the board says write something although untouched (no marker yet).
  let pending = $state<string[]>([]);
  let busy = $state(false);
  let message = $state('');
  let error = $state('');
  let applying = $state<{ form: string; section: string; started: number; phases: string[] } | null>(null);
  let result = $state<{ section: string; r: ApplyResult } | null>(null);
  // Quick Setup (WIZ-01): a banner while the board is not set up.
  let setup = $state<SetupStatus | null>(null);

  // keep: values typed in other forms that survive an in-place rebuild.
  async function load(keep: Record<string, string> = {}): Promise<boolean> {
    const r = await fetch('/manage/api/configure', { cache: 'no-store' }).catch(() => null);
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return false; }
    const d: { csrf: string; revision: string; sections: Section[]; pending?: string[] } = await r.json();
    csrf = d.csrf; revision = d.revision; sections = d.sections; pending = d.pending ?? [];
    shown = shownValues(d.sections);
    const f = { ...shown };
    for (const [k, v] of Object.entries(keep)) if (k in f) f[k] = v;
    form = f;
    return true;
  }
  // A controller switch reloads the page; what to show after it.
  const appliedKey = 'gospot-configure-applied';
  onMount(() => {
    let after: { section: string; scrollY: number; result: ApplyResult } | null = null;
    try { after = JSON.parse(sessionStorage.getItem(appliedKey) ?? 'null'); } catch { after = null; }
    sessionStorage.removeItem(appliedKey);
    void fetch('/manage/api/setup', { cache: 'no-store' }).then(r => r.ok ? r.json() : null).then(d => { setup = d; }).catch(() => {});
    void load().then(async ok => {
      if (!ok || !after) return;
      result = { section: placed(after.section, 'config'), r: after.result };
      await tick();
      window.scrollTo(0, after.scrollY);
    });
  });

  const active = (formName: string) => !!sections && applyActive(form, shown, formNames(sections, formName), pending.includes(formName));

  // The section that shows a result: the applied one, or, when the Apply hid
  // it, the first section of the same form.
  function placed(id: string, formName: string): string {
    if (sections?.some(s => s.id === id)) return id;
    return sections?.find(s => (s.form ?? 'config') === formName && s.apply)?.id ?? sections?.[0]?.id ?? id;
  }
  const sectionTop = (id: string) => document.getElementById('cfg-' + id)?.getBoundingClientRect().top ?? null;

  // Issue #33: Apply is active only for a changed form. While it runs the
  // pressed button and a status line under it show progress; then the
  // sections are rebuilt in place from a fresh GET (the classic page reloaded
  // and jumped to the top), the applied section stays where it was on the
  // screen, and a summary card under it lists what changed and restarted.
  async function apply(formName: string, sectionId: string) {
    if (applying || busy || !active(formName)) return;
    const body = posted(formName);
    const top = sectionTop(sectionId);
    message = ''; error = ''; result = null;
    previewing++; // a preview still on its way must not replace the rebuilt sections
    applying = { form: formName, section: sectionId, started: Date.now(), phases: formName === 'config' ? radioPhases : ['Writing files…'] };
    const r = await fetch('/manage/api/configure', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf },
      body: JSON.stringify({ revision, form: body }),
    }).catch(() => null);
    if (!r || !r.ok) {
      const msg = r ? (await r.text()).trim() : 'No response from the board';
      applying = null;
      result = { section: sectionId, r: failureResult(msg, r ? r.status : 0) };
      return;
    }
    const summary = applyResult('Your configuration has been applied.', await r.json() as ApplyReply);
    if (needsFullReload(body, shown)) {
      sessionStorage.setItem(appliedKey, JSON.stringify({ section: sectionId, scrollY: window.scrollY, result: summary }));
      location.reload();
      return;
    }
    await load(keepOtherEdits(form, shown, formNames(sections ?? [], formName)));
    applying = null;
    const at = placed(sectionId, formName);
    result = { section: at, r: summary };
    await tick();
    const now = sectionTop(at);
    if (at === sectionId && top !== null && now !== null) window.scrollBy(0, now - top);
    else document.getElementById('cfg-' + at)?.scrollIntoView({ block: 'start' });
  }

  // configure.php factoryReset(): confirm, then pistar-factory-reset; Wi-Fi is kept.
  async function factoryReset() {
    if (!confirm('WARNING: This will set all your settings back to factory defaults. WiFi setup will be retained to maintain network access to this Pi.\n\nAre you SURE you want to do this?\n\nPress OK to restore the factory configuration\nPress Cancel to go back.')) return;
    busy = true; message = ''; error = '';
    const r = await fetch('/manage/api/configure/factory-reset', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf }, body: JSON.stringify({ confirm: 'RESET' }),
    }).catch(() => null);
    busy = false;
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return; }
    const d: { output: string[] } = await r.json();
    message = d.output.join('\n');
    sections = null;
    setTimeout(() => { void load(); }, 5000);
  }

  function toggled(ctl: Control, e: Event) {
    form[ctl.name!] = (e.currentTarget as HTMLInputElement).checked ? 'ON' : 'OFF';
    if (ctl.attrs?.reveal === '1') void preview();
  }

  // CFG-01: a mode switch asks the board which sections the page shows with
  // the switches as they are now; nothing is saved. Values already typed are
  // kept; the fields a mode reveals start with the values the board shows.
  let previewing = 0;
  async function preview() {
    const mine = ++previewing;
    const r = await fetch('/manage/api/configure', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf },
      body: JSON.stringify({ revision, form: posted('config'), preview: true }),
    }).catch(() => null);
    if (mine !== previewing) return; // a later switch answers instead
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return; }
    const d: { sections: Section[] } = await r.json();
    for (const [k, v] of Object.entries(shownValues(d.sections))) {
      if (!(k in form)) form[k] = v;
      if (!(k in shown)) shown[k] = v;
    }
    sections = d.sections;
  }

  // Issue #31: while the controller marker names no modem (Radio/Modem Type
  // "--"), the row is highlighted and a banner at the top says so; both go
  // as soon as a modem is selected (before Apply) and stay gone after it.
  const noModem = $derived(!!sections && sections.some(s => s.rows.some(r => r.id === 'confHardware')) && form.confHardware === '');
  // Issue #32: a field the board marks "required" (Hotspot Security for a
  // BrandMeister master) is highlighted while it is empty or still the host
  // file's default the board names; the rule and the default come from the
  // board, the page only compares the typed value.
  function attention(ctl: Control): boolean {
    if (ctl.attrs?.required !== '1' || !ctl.name) return false;
    const v = form[ctl.name] ?? '';
    return v === '' || v === (ctl.attrs.defaultValue ?? '');
  }
  const attentionRow = (row: { cells: Cell[] }) => row.cells.some(c => (c.controls ?? []).some(attention));

  function selected(ctl: Control, e: Event) {
    choose(ctl, (e.currentTarget as HTMLSelectElement).value);
  }
  function choose(ctl: Control, value: string) {
    form[ctl.name!] = value;
    if (ctl.attrs?.reveal === '1') void preview();
  }

  // A long host list (YSF Startup Host...) gets a search box that narrows
  // the options; Enter picks the first match.
  let queries = $state<Record<string, string>>({});
  const filtered = (ctl: Control) => filterOptions(ctl.options ?? [], queries[ctl.name!] ?? '', form[ctl.name!] ?? '');
  function searchKey(ctl: Control, e: KeyboardEvent) {
    if (e.key !== 'Enter') return;
    e.preventDefault();
    const first = filtered(ctl).matches[0];
    if (first) choose(ctl, first.value);
  }

  function showModemRow(e: Event) {
    e.preventDefault();
    const row = document.getElementById('confHardware');
    row?.scrollIntoView({ block: 'center', behavior: 'smooth' });
    row?.querySelector('select')?.focus({ preventScroll: true });
  }

  // The values of the controls the page shows in one form (Apply posts these).
  function posted(formName: string): Record<string, string> {
    const names = new Set<string>();
    for (const s of sections ?? []) if ((s.form ?? 'config') === formName) for (const row of s.rows) for (const c of row.cells) for (const ctl of c.controls ?? []) if (ctl.name) names.add(ctl.name);
    return Object.fromEntries(Object.entries(form).filter(([k]) => names.has(k)));
  }
</script>

{#snippet tooltip(cell: Cell)}
  {#if cell.tooltip}
    <a class="tooltip2" href="#top" onclick={e => e.preventDefault()}>{cell.label}<span>{#if cell.tooltip.title}<b>{cell.tooltip.title}</b>{/if}{#each (cell.tooltip.body ?? '').split('\n') as line, i}{#if i}<br />{/if}{line}{/each}</span></a>
  {:else}{cell.label ?? ''}{/if}
{/snippet}

{#snippet control(ctl: Control, s: Section)}
  {#if ctl.kind === 'text' || ctl.kind === 'password'}
    <input type={ctl.kind} bind:value={form[ctl.name!]} size={ctl.attrs?.size ? Number(ctl.attrs.size) : undefined}
      maxlength={ctl.attrs?.maxlength ? Number(ctl.attrs.maxlength) : undefined} placeholder={ctl.attrs?.placeholder}
      style={ctl.attrs?.style} id={ctl.attrs?.id} aria-label={ctl.attrs?.label ?? ctl.name} autocomplete="off"
      aria-describedby={attention(ctl) ? 'hint-' + ctl.name : undefined} />
    {#if attention(ctl)}<span class="modem-hint field-hint" id={'hint-' + ctl.name}><span aria-hidden="true">&#9888;</span> {ctl.attrs?.hint}</span>{/if}
  {:else if ctl.kind === 'select'}
    {@const search = !!ctl.name && searchable(ctl.options ?? [])}
    {@const f = search ? filtered(ctl) : null}
    {#if search}
      <input type="search" class="opt-search" bind:value={queries[ctl.name!]} onkeydown={e => searchKey(ctl, e)}
        placeholder="Search…" aria-label={'Search ' + (ctl.attrs?.label ?? ctl.name)} autocomplete="off"
        title="Type a number, a name or a country; Enter picks the first match" />
    {/if}
    <select bind:value={form[ctl.name!]} onchange={e => selected(ctl, e)} style={ctl.attrs?.style} aria-label={ctl.attrs?.label ?? ctl.name}
      aria-describedby={ctl.name === 'confHardware' && noModem ? 'modem-hint' : undefined}>
      {#each f ? f.options : ctl.options ?? [] as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
    </select>
    {#if f && (queries[ctl.name!] ?? '').trim()}<span class="opt-found" role="status">{f.matches.length ? f.matches.length + ' found' : 'No match'}</span>{/if}
    {#if ctl.name === 'confHardware' && noModem}<span class="modem-hint" id="modem-hint"><span aria-hidden="true">&#9888;</span> Choose your modem first</span>{/if}
  {:else if ctl.kind === 'radio'}
    {#each ctl.options ?? [] as o (o.value)}
      <label><input type="radio" name={ctl.name} value={o.value} bind:group={form[ctl.name!]}
        onchange={() => { if (ctl.attrs?.alert && o.value === ctl.attrs.alertValue) alert(ctl.attrs.alert); if (ctl.attrs?.reveal === '1') void preview(); }} />{o.label}</label>
    {/each}
  {:else if ctl.kind === 'toggle'}
    <div class="switch">
      <input id={'toggle-' + ctl.name} class="toggle toggle-round-flat" type="checkbox" checked={form[ctl.name!] === 'ON'} onchange={e => toggled(ctl, e)} aria-label={ctl.attrs?.label ?? ctl.name} />
      <label for={'toggle-' + ctl.name}></label>
    </div>
    {#if ctl.text}{ctl.text}{/if}
  {:else if ctl.kind === 'link' || (ctl.kind === 'static' && ctl.attrs?.href)}
    <a href={ctl.attrs?.href} target={ctl.attrs?.target} rel={ctl.attrs?.target ? 'noopener noreferrer' : undefined} style={ctl.attrs?.style}>{ctl.text}</a>
  {:else if ctl.kind === 'static'}
    <span class="static">{ctl.text}</span>
  {:else if ctl.kind === 'button'}
    <input type="button" value={applying?.section === s.id ? 'Applying…' : ctl.text} disabled={busy || !!applying || !active(s.form ?? 'config')}
      class:applying={applying?.section === s.id} title={active(s.form ?? 'config') ? undefined : 'Nothing changed yet'}
      onclick={() => apply(s.form ?? 'config', s.id)} />
  {/if}
{/snippet}

<GoSpotFrame title="Configuration" links={['Dashboard', 'Admin', 'Expert', 'Calibrate', 'Power', 'Update', 'Backup/Restore', 'Profiles', 'Factory Reset']} actions={{ 'Factory Reset': () => { void factoryReset(); } }}>
  {#if message}<table><tbody><tr><td style="background:#1d1; white-space: pre-line;">{message}</td></tr></tbody></table><br />{/if}
  {#if error}<table><tbody><tr><td style="background:#f33;">{error}</td></tr></tbody></table><br />{/if}
  {#if setup && !setup.configured}
    <table class="setup-banner" data-testid="setup-banner" role="status"><tbody><tr><td>
      This board is not set up yet ({setupReasonText(setup)}). <a href="/manage/#setup">Quick Setup</a> walks you through
      the station, modem, frequency and modes in a few steps.
    </td></tr></tbody></table><br />
  {/if}
  {#if noModem}
    <table class="no-modem" data-testid="no-modem-banner" role="status"><tbody><tr><td>
      <span aria-hidden="true">&#9888;</span> <b>No modem selected.</b> Choose your
      <a href="#confHardware" onclick={showModemRow}>Radio/Modem Type</a> in General Configuration first:
      MMDVMHost cannot start with a mode on until it is set.
    </td></tr></tbody></table><br />
  {/if}
  {#if !sections}
    {#if !error}Loading configuration...{/if}
  {:else}
    {#each sections as s (s.id)}
      <div class="section" id={'cfg-' + s.id}>
        <h2>{s.title}</h2>
        <table>
          <tbody>
            {#each s.rows as row, ri (row.id ?? ri)}
              <tr id={row.id} class:no-modem-row={(row.id === 'confHardware' && noModem) || attentionRow(row)}>
                {#each row.cells as cell}
                  {#if cell.header}
                    <th colspan={cell.colspan} style={cell.style}>{@render tooltip(cell)}</th>
                  {:else}
                    <td colspan={cell.colspan} align={(cell.align ?? 'left') as 'left'} style={cell.style}>
                      {#if cell.label}{@render tooltip(cell)}{/if}
                      {#each cell.controls ?? [] as ctl}{@render control(ctl, s)}{' '}{/each}
                    </td>
                  {/if}
                {/each}
              </tr>
            {/each}
          </tbody>
        </table>
        {#if s.apply}
          <div><input type="button" value={applying?.section === s.id ? 'Applying…' : 'Apply Changes'} disabled={busy || !!applying || !active(s.form ?? 'config')}
            class:applying={applying?.section === s.id} title={active(s.form ?? 'config') ? undefined : 'Nothing changed yet'}
            onclick={() => apply(s.form ?? 'config', s.id)} /></div>
        {/if}
        <ApplyStatus busy={applying?.section === s.id ? applying : null} result={result?.section === s.id ? result.r : null}
          ondismiss={() => { result = null; }} />
      </div>
    {/each}
  {/if}
</GoSpotFrame>

<style>
  .section :global(h2) { color: var(--ps-text, #000000); font: 1em verdana, arial, sans-serif; text-align: center; font-weight: bold; padding: 0; margin: 8px 0 0 0; }
  .static { white-space: pre-line; }
  .opt-search { width: 11em; margin-right: 4px; }
  .opt-found { margin-left: 6px; white-space: nowrap; }
  /* A phone: the search box on its own line above the list. */
  @media (max-width: 600px) { .opt-search { display: block; width: 100%; box-sizing: border-box; margin: 0 0 4px 0; } }
  input.applying { font-weight: bold; cursor: progress; }
  /* Issue #31: no Radio/Modem Type yet. Yellow with text and an icon, not colour alone. */
  .no-modem td { background: #ffd800; color: #000000; border: 2px solid #b38f00; text-align: left; white-space: normal; }
  .no-modem a { color: #000000; font-weight: bold; text-decoration: underline; }
  .setup-banner td { background: #eef3ff; color: #000000; border: 2px solid #5b7fc7; text-align: left; white-space: normal; }
  .setup-banner a { color: #0000e0 !important; font-weight: bold; text-decoration: underline !important; }
  tr.no-modem-row > td { background: #fff3a0 !important; color: #000000; box-shadow: inset 0 0 0 2px #e0b000; }
  .modem-hint { display: inline-block; margin-left: 6px; padding: 1px 6px; background: #ffd800; color: #000000; border: 1px solid #b38f00; border-radius: 3px; font-weight: bold; white-space: nowrap; }
  /* A phone: the hint on its own line, at the start of the cell, so it stays on screen. */
  @media (max-width: 600px) { .modem-hint { display: table; margin: 4px 0 0 0; white-space: normal; } }
  /* pistar-css.php "CSS Toggle Code" */
  .toggle { position: absolute; margin-left: -9999px; visibility: hidden; }
  .toggle + label { display: block; position: relative; cursor: pointer; outline: none; }
  input.toggle-round-flat + label { padding: 1px; width: 33px; height: 18px; background-color: #dddddd; border-radius: 10px; transition: background 0.4s; }
  input.toggle-round-flat + label:before, input.toggle-round-flat + label:after { display: block; position: absolute; content: ""; }
  input.toggle-round-flat + label:before { top: 1px; left: 1px; bottom: 1px; right: 1px; background-color: #fff; border-radius: 10px; transition: background 0.4s; }
  input.toggle-round-flat + label:after { top: 2px; left: 2px; bottom: 2px; width: 16px; background-color: #dddddd; border-radius: 12px; transition: margin 0.4s, background 0.4s; }
  input.toggle-round-flat:checked + label { background-color: var(--ps-banners, #dd4b39); }
  input.toggle-round-flat:checked + label:after { margin-left: 14px; background-color: var(--ps-banners, #dd4b39); }
  .switch { display: inline-block; vertical-align: middle; }
  :global(a.tooltip2) { position: relative; font-weight: bold; color: #000000 !important; text-decoration: none; }
  :global(a.tooltip2 span) { display: none; }
  :global(a.tooltip2:hover span) { display: block; position: absolute; top: 20px; left: 0; width: 202px; z-index: 100; color: #000000; border: 1px solid #000000; background: #f7f7f7; font: 12px Verdana, sans-serif; text-align: left; white-space: normal; }
  :global(a.tooltip2 span b) { display: block; margin: 0; padding: 0; font-size: 12px; font-weight: bold; border-bottom: 1px solid black; background: #d0d0d0; }
</style>
