<script lang="ts">
  // admin/expert/fulledit_*.php: the whole file in a textarea.
  // Issue #33: Apply is active only while the text differs from the file;
  // it shows progress, reads the file again in place and a summary card.
  import { onMount } from 'svelte';
  import ApplyStatus from './ApplyStatus.svelte';
  import { applyResult, failureResult, type ApplyResult } from './apply';

  let { file }: { file: string } = $props();
  let csrf = '';
  let revision = '';
  let text = $state('');
  let stored = $state('');
  let loaded = $state(false);
  let exists = $state(true);
  let blocked = $state<string[]>([]);
  let error = $state('');
  let applying = $state<{ started: number; phases: string[] } | null>(null);
  let result = $state<ApplyResult | null>(null);
  const dirty = $derived(loaded && text !== stored);
  // Files whose service restarts after a save (the helper's Full Edit list).
  const restarts = $derived(file === 'dmrgateway' || file === 'gospot-remote');

  async function load(): Promise<boolean> {
    const r = await fetch(`/manage/api/expert/full/${file}`, { cache: 'no-store' }).catch(() => null);
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return false; }
    const d: { csrf: string; revision: string; text: string; exists: boolean } = await r.json();
    csrf = d.csrf; revision = d.revision; text = d.text; stored = d.text; exists = d.exists; loaded = true;
    return true;
  }
  onMount(() => { void load(); });

  async function save(e: SubmitEvent) {
    e.preventDefault();
    if (applying || !dirty) return;
    blocked = []; error = ''; result = null;
    applying = { started: Date.now(), phases: restarts ? ['Writing the file…', 'Restarting its services…'] : ['Writing the file…'] };
    const keep = text;
    const r = await fetch(`/manage/api/expert/full/${file}`, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf },
      body: JSON.stringify({ revision, text }),
    }).catch(() => null);
    if (!r || !r.ok) {
      const msg = r ? (await r.text()).trim() : 'No response from the board';
      applying = null;
      result = failureResult(msg, r ? r.status : 0);
      return;
    }
    const d: { ok: boolean; blocked?: string[]; restarted?: string[] } = await r.json();
    if (!d.ok) { applying = null; blocked = d.blocked ?? []; return; }
    await load();
    applying = null;
    result = applyResult(file === 'cron' ? 'Crontab saved.' : 'Changes applied.', { changed: [file], restarted: d.restarted ?? [] });
    if (text !== keep) error = 'The saved file differs from what was submitted.';
  }
</script>

{#if blocked.length}
  <div style="background-color: #ff9090; color: #f01010; padding: 10px; margin: 0 0 10px 0; text-align: left;">
    <b>Crontab not saved &mdash; blocked line(s):</b>
    <ul>{#each blocked as b}<li>{b}</li>{/each}</ul>
    <p style="margin: 8px 0 0 0;">Edit the offending line(s) and re-submit, or revert your changes.
    If you have a legitimate need to schedule one of these patterns, use SSH and edit
    <code>/etc/crontab</code> directly &mdash; the dashboard editor enforces these checks
    to limit the damage of stolen dashboard credentials.</p>
  </div>
{/if}
{#if error}
  <div style="background-color: #ff9090; color: #f01010; padding: 10px; margin: 0 0 10px 0;"><b>{error}</b></div>
{/if}
{#if loaded}
  {#if !exists}<p>This file does not exist yet; saving will create it.</p>{/if}
  <form onsubmit={save}>
    <textarea cols="80" rows="45" bind:value={text} aria-label="File contents"></textarea><br />
    <input type="submit" value={applying ? 'Applying…' : 'Apply Changes'} disabled={!!applying || !dirty} title={dirty ? undefined : 'Nothing changed yet'} />
    <ApplyStatus busy={applying} {result} ondismiss={() => { result = null; }} />
  </form>
{/if}
