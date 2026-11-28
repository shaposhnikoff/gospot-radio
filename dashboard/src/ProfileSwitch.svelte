<script lang="ts">
  // Switching to a profile (PROF-01): the "was -> will be" difference first,
  // then an explicit confirm. Used by the Profiles page (Switch, quick keys,
  // Back to, Revert) and the admin dashboard's header menu.
  // Issue #33: while the switch applies, the dialog shows progress with the
  // elapsed seconds; then it stays open with the summary card (keys changed,
  // services restarted) or the error with the rollback note, until closed.
  import { untrack } from 'svelte';
  import Sheet from './Sheet.svelte';
  import ApplyStatus from './ApplyStatus.svelte';
  import './profiles.css';
  import {
    appliedMessage, changePlace, changeValue, postProfiles, type ApplyReply, type ProfilePreview, type SwitchTarget,
  } from './profiles';
  import { applyResult, failureResult, radioPhases, type ApplyResult } from './apply';

  let { target, csrf, onclose, ondone }: {
    target: SwitchTarget | null; csrf: string; onclose: () => void;
    ondone: (r: { message?: string; error?: string }) => void;
  } = $props();

  let preview = $state<ProfilePreview | null>(null);
  let failure = $state('');
  let busy = $state(false);
  let applying = $state<{ started: number; phases: string[] } | null>(null);
  let outcome = $state<ApplyResult | null>(null);
  let seq = 0;

  async function load(t: SwitchTarget) {
    const mine = ++seq;
    preview = null; failure = ''; outcome = null;
    const r = await postProfiles<ProfilePreview>(csrf, { action: 'preview', id: t.id });
    if (mine !== seq) return;
    if (r.ok) preview = r.data; else failure = r.error;
  }

  $effect(() => {
    const t = target;
    if (t) untrack(() => { void load(t); });
    else { seq++; preview = null; failure = ''; outcome = null; }
  });

  async function confirm() {
    if (!target || !preview || busy || outcome) return;
    const t = target, pv = preview;
    busy = true;
    applying = { started: Date.now(), phases: pv.restart ? radioPhases : ['Writing files…'] };
    try {
      const r = await postProfiles<ApplyReply>(csrf, { action: 'apply', id: t.id, revision: pv.revision });
      if (!r.ok) {
        outcome = failureResult(r.error, r.status);
        ondone({ error: r.error });
        return;
      }
      outcome = applyResult(`Profile ${t.name} applied.`, r.data);
      ondone({ message: appliedMessage(t.name, r.data), error: r.data.warning });
    } finally { busy = false; applying = null; }
  }

  const title = $derived(!target ? '' : target.verb === 'reapply' ? `Re-apply ${target.name}?`
    : target.verb === 'revert' ? `Revert to ${target.name}?` : `Switch to ${target.name}?`);
  const same = $derived(!!preview && preview.changes.length === 0 && preview.system.length === 0);
</script>

<Sheet open={!!target} {title} onclose={() => { if (!busy) onclose(); }} wide testid={preview ? 'profile-preview' : undefined}>
  {#if failure}
    <div class="pf-alert" role="alert">{failure}</div>
  {:else if !preview}
    <p class="pf-note" aria-live="polite">Reading the current settings…</p>
  {:else if applying || outcome}
    <ApplyStatus busy={applying} result={outcome} />
  {:else}
    {@const pv = preview}
    {#if same}
      <p>The current settings already match this profile: switching writes nothing and restarts nothing; it only marks the profile active.</p>
    {:else}
      {#if pv.controls.length}
        <table class="pf-table">
          <caption class="sr">Settings</caption>
          <tbody>
            <tr><th scope="col">Setting</th><th scope="col">Was</th><th scope="col">Will be</th></tr>
            {#each pv.controls as c}<tr><td>{c.control}</td><td>{c.from}</td><td>{c.to}</td></tr>{/each}
          </tbody>
        </table>
      {/if}
      <table class="pf-table" data-testid="profile-diff">
        <caption class="sr">Configuration file keys</caption>
        <tbody>
          <tr><th scope="col">File [Section] Key</th><th scope="col">Was</th><th scope="col">Will be</th></tr>
          {#each pv.changes as c}
            <tr><td>{changePlace(c)}</td><td>{changeValue(c.from, 'from')}</td><td>{changeValue(c.to, 'to')}</td></tr>
          {/each}
          {#each pv.system as op}<tr><td colspan="3">System setting: {op}</td></tr>{/each}
        </tbody>
      </table>
      {#if pv.restart}<p class="pf-note">The radio services restart after the files are written. If a step fails, the previous files are restored.</p>{/if}
    {/if}
    {#if pv.skipped.length}<p class="pf-note">Not applied (not shown on the Configuration page with this profile): {pv.skipped.join(', ')}</p>{/if}
  {/if}
  {#snippet actions()}
    {#if outcome}
      <button type="button" class="pf-btn primary" data-action="close" onclick={onclose}>Close</button>
    {:else}
      <button type="button" class="pf-btn" disabled={busy} onclick={onclose}>Cancel</button>
      <button type="button" class="pf-btn primary" data-action="confirm" disabled={busy || !preview} onclick={confirm}>
        {busy ? 'Switching…' : target?.verb === 'reapply' ? 'Confirm re-apply' : target?.verb === 'revert' ? 'Confirm revert' : 'Confirm switch'}
      </button>
    {/if}
  {/snippet}
</Sheet>

<style>
  .sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
</style>
