<script lang="ts">
  // Issue #33: the status line while an Apply runs (what the board does, the
  // seconds so far) and the summary card of its result. Used under the
  // pressed button of Configuration and Expert, and in the profile switch.
  import { progressText, type ApplyResult } from './apply';

  let { busy = null, result = null, ondismiss }: {
    busy?: { started: number; phases: string[] } | null; result?: ApplyResult | null; ondismiss?: () => void;
  } = $props();

  let now = $state(Date.now());
  $effect(() => {
    if (!busy) return;
    now = Date.now();
    const timer = setInterval(() => { now = Date.now(); }, 250);
    return () => clearInterval(timer);
  });
</script>

{#if busy}
  <div class="apply-progress" role="status" aria-live="polite" data-testid="apply-progress">
    <span class="spin" aria-hidden="true"></span>{progressText(busy.phases, now - busy.started)}
  </div>
{/if}
{#if result}
  <div class="apply-result" class:error={!result.ok} role={result.ok ? 'status' : 'alert'} data-testid="apply-result" data-state={result.ok ? 'ok' : 'error'}>
    <p class="title"><span aria-hidden="true">{result.ok ? '✔' : '✖'}</span> {result.title}</p>
    {#if result.lines.length}
      <dl>{#each result.lines as [label, value]}<dt>{label}:</dt><dd>{value}</dd>{/each}</dl>
    {/if}
    {#if result.keys.length}
      <details open={result.keys.length <= 8}>
        <summary>Keys ({result.keys.length})</summary>
        <ul>{#each result.keys as k}<li>{k}</li>{/each}</ul>
      </details>
    {/if}
    {#if result.note}<p class="note">{result.note}</p>{/if}
    {#if ondismiss}<button type="button" class="x" aria-label="Dismiss" onclick={ondismiss}>&times;</button>{/if}
  </div>
{/if}

<style>
  .apply-progress, .apply-result { position: relative; box-sizing: border-box; max-width: 100%; margin: 6px auto; padding: 6px 10px; text-align: left;
    font: 13px verdana, arial, sans-serif; color: #000000; border-radius: 3px; overflow-wrap: anywhere; }
  .apply-progress { background: #fff3a0; border: 2px solid #e0b000; font-weight: bold; }
  .spin { display: inline-block; width: 11px; height: 11px; margin-right: 7px; vertical-align: -1px; border: 2px solid #b38f00;
    border-right-color: transparent; border-radius: 50%; animation: spin 0.8s linear infinite; }
  @keyframes spin { to { transform: rotate(360deg); } }
  @media (prefers-reduced-motion: reduce) { .spin { animation: none; } }
  .apply-result { background: #e3f9e3; border: 2px solid #11bb11; }
  .apply-result.error { background: #ffe0e0; border-color: #ff3333; }
  .title { margin: 0 24px 4px 0; font-weight: bold; }
  dl { display: grid; grid-template-columns: max-content 1fr; gap: 2px 8px; margin: 0; }
  dt { font-weight: bold; }
  dd { margin: 0; }
  details { margin-top: 4px; }
  summary { cursor: pointer; font-weight: bold; }
  ul { margin: 2px 0 0 0; padding-left: 18px; font-family: monospace; font-size: 12px; }
  .note { margin: 4px 0 0 0; }
  .x { position: absolute; top: 2px; right: 4px; border: 0; background: none; font-size: 16px; cursor: pointer; color: #000000; }
</style>
