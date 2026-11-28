<script lang="ts">
  // admin/expert/edit_<file>.php: one table per section, Apply per table.
  // Issue #33: Apply is active only while a value differs from the file;
  // the pressed button shows progress, the tables are read again in place
  // and a summary card under that button lists the keys and the restart.
  import { onMount, tick } from 'svelte';
  import ApplyStatus from './ApplyStatus.svelte';
  import { applyResult, failureResult, type ApplyReply, type ApplyResult } from './apply';

  let { file }: { file: string } = $props();
  type Section = { name: string; keys: [string, string][] };
  let csrf = '';
  let revision = '';
  let sections = $state<Section[] | null>(null);
  let values = $state<Record<string, Record<string, string>>>({});
  let shown = $state<Record<string, Record<string, string>>>({});
  let error = $state('');
  let applying = $state<{ at: number; started: number; phases: string[] } | null>(null);
  let result = $state<{ at: number; r: ApplyResult } | null>(null);
  const button = $derived(file === 'timeserver' ? 'Save Changes' : 'Apply Changes');
  const dirty = $derived(!!sections && sections.some(s => s.keys.some(([k]) => (values[s.name]?.[k] ?? '') !== (shown[s.name]?.[k] ?? ''))));

  async function load(): Promise<boolean> {
    const r = await fetch(`/manage/api/expert/${file}`, { cache: 'no-store' }).catch(() => null);
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return false; }
    const d: { csrf: string; revision: string; sections: Section[] } = await r.json();
    csrf = d.csrf; revision = d.revision; sections = d.sections;
    shown = Object.fromEntries(d.sections.map(s => [s.name, Object.fromEntries(s.keys)]));
    values = Object.fromEntries(d.sections.map(s => [s.name, Object.fromEntries(s.keys)]));
    return true;
  }
  onMount(() => { void load(); });

  const buttonTop = (at: number) => document.querySelector(`input[data-at="${at}"]`)?.getBoundingClientRect().top ?? null;

  async function apply(e: SubmitEvent) {
    e.preventDefault();
    if (applying || !dirty) return;
    const at = Number((e.submitter as HTMLElement | null)?.dataset.at ?? 0);
    const top = buttonTop(at);
    error = ''; result = null;
    applying = { at, started: Date.now(), phases: ['Writing the file…', 'Restarting its service…'] };
    const r = await fetch(`/manage/api/expert/${file}`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf },
      body: JSON.stringify({ revision, values }),
    }).catch(() => null);
    if (!r || !r.ok) {
      const msg = r ? (await r.text()).trim() : 'No response from the board';
      applying = null;
      result = { at, r: failureResult(msg, r ? r.status : 0) };
      return;
    }
    const summary = applyResult('Changes applied.', await r.json() as ApplyReply);
    await load();
    applying = null;
    result = { at, r: summary };
    await tick();
    const now = buttonTop(at);
    if (top !== null && now !== null) window.scrollBy(0, now - top);
  }
</script>

{#if error}<table><tbody><tr><td style="background:#f33;">{error}</td></tr></tbody></table><br />{/if}
{#if sections}
  <form onsubmit={apply}>
    {#each sections as s, i (s.name)}
      <table>
        <tbody>
          <tr><th colspan="2">{s.name}</th></tr>
          {#each s.keys as [key]}
            <tr><td align="right" style="width:30%">{key}</td><td align="left"><input type="text" bind:value={values[s.name][key]} aria-label={s.name + ' ' + key} /></td></tr>
          {/each}
        </tbody>
      </table>
      <input type="submit" data-at={i} value={applying?.at === i ? 'Applying…' : button} disabled={!!applying || !dirty}
        title={dirty ? undefined : 'Nothing changed yet'} />
      <ApplyStatus busy={applying?.at === i ? applying : null} result={result?.at === i ? result.r : null} ondismiss={() => { result = null; }} />
      <br />
    {/each}
  </form>
{/if}
