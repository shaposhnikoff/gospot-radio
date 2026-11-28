<script lang="ts">
  // admin/live_modem_log.php: today's MMDVMHost log, new lines every second.
  // The "Log:" selector adds the other logs of LOG_SOURCES (gospot.conf);
  // #logs-<id> opens one, #logs is the classic page.
  import { onMount } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import {
    appendCapped, dayOptions, downloadURL, filterLines, hashFor, initialDay, loggingNote, optionLabel, parseSources, pollURL,
    sourceFromHash, type SourceList,
  } from './livelogs';

  const startText = 'Starting logging, please wait...\n';
  let text = $state(startText);
  let tail: HTMLDivElement;
  let list = $state<SourceList | null>(null);
  // null: the classic page, which sends no source.
  let source = $state<string | null>(sourceFromHash(location.hash));
  let day = $state<string | null>(null);
  let paused = $state(false);
  let filter = $state('');
  let notice = $state('');
  const chosen = $derived(list?.sources.find(s => s.id === (source ?? list?.default)));
  const days = $derived(list ? dayOptions(chosen, list.today) : []);
  const shown = $derived(filterLines(text, filter));
  const download = $derived(downloadURL({ source, day }));

  // Position in the shown log; a new generation drops replies for the old one.
  let offset: number | null = null;
  let cursor: string | null = null;
  let generation = 0;

  function reset() {
    generation++;
    offset = null;
    cursor = null;
    text = startText;
    notice = '';
  }

  function select(next: string | null) {
    if (next === source) return;
    source = next;
    day = list ? initialDay(list.sources.find(s => s.id === next), list.today) : null;
    reset();
  }

  function chooseDay(value: string) {
    if (!source && list) {
      // Another day of the classic page's log: name the source in the address.
      history.replaceState(null, '', hashFor(list.default));
      source = list.default;
    }
    day = value || null;
    reset();
  }

  async function poll() {
    if (paused || (source && !list)) return;
    const mine = generation;
    const unit = !!source && chosen?.kind === 'unit';
    const r = await fetch(pollURL({ source, day }, { offset, cursor }), { cache: 'no-store' });
    if (mine !== generation) return;
    if (r.status === 410) { reset(); return; } // the journal moved on: start over
    if (!r.ok) {
      notice = r.status === 404 ? 'No log for this day.' : r.status === 400 ? 'This log is not available.' : '';
      return;
    }
    const reply: { offset?: number; cursor?: string; data?: string } = await r.json();
    if (mine !== generation) return;
    if (unit) { if (reply.cursor) cursor = reply.cursor; } else if (typeof reply.offset === 'number') offset = reply.offset;
    notice = '';
    if (reply.data) {
      const atBottom = tail.scrollHeight - tail.clientHeight <= tail.scrollTop + 1;
      text = appendCapped(text, reply.data);
      if (atBottom) queueMicrotask(() => { tail.scrollTop = tail.scrollHeight; });
    }
  }

  onMount(() => {
    let stop = false;
    let timer: ReturnType<typeof setTimeout>;
    const loop = async () => {
      try { await poll(); } catch { /* retry on the next tick, like $.repeat */ }
      if (!stop) timer = setTimeout(loop, 1000);
    };
    void fetch('/manage/api/livelog/sources', { cache: 'no-store' }).then(r => r.ok ? r.json() : null).then(v => {
      const sources = parseSources(v);
      if (!sources) return;
      list = sources;
      if (source && !sources.sources.some(s => s.id === source)) {
        history.replaceState(null, '', hashFor(null));
        select(null);
        notice = 'Unknown log; showing the default one.';
      } else if (source) {
        day = initialDay(sources.sources.find(s => s.id === source), sources.today);
      }
    }).catch(() => {});
    const follow = () => {
      const next = sourceFromHash(location.hash);
      if (next || location.hash === '#logs') select(next);
    };
    window.addEventListener('hashchange', follow);
    void loop();
    return () => { stop = true; clearTimeout(timer); window.removeEventListener('hashchange', follow); };
  });
</script>

<GoSpotFrame title="Live Logs" links={['Dashboard', 'Admin', 'Power', 'Backup/Restore', 'Configuration']}>
  <table width="100%" class="livelog">
    <tbody>
      <tr><th>Live Logs</th></tr>
      <tr><td align="left" class="logctl">
        <label>Log:
          <select data-testid="log-select" disabled={!list} value={chosen?.id ?? ''}
            onchange={e => { location.hash = hashFor(e.currentTarget.value); }}>
            {#if list}
              {#each list.sources as s (s.id)}<option value={s.id} disabled={!s.available}>{optionLabel(s)}</option>{/each}
            {:else}<option value="">MMDVMHost</option>{/if}
          </select>
        </label>
        {#if days.length}
          <label>Day:
            <select data-testid="log-day" value={day ?? ''} onchange={e => chooseDay(e.currentTarget.value)}>
              {#each days as d (d.value)}<option value={d.value}>{d.label}</option>{/each}
            </select>
          </label>
        {/if}
        <button type="button" data-testid="log-pause" aria-pressed={paused} onclick={() => { paused = !paused; }}>{paused ? 'Resume' : 'Pause'}</button>
        <label>Filter: <input type="search" data-testid="log-filter" bind:value={filter} maxlength="128" size="16" /></label>
        {#if notice}<span data-testid="log-notice">{notice}</span>{/if}
        {#if loggingNote(chosen)}<div data-testid="log-logging">{loggingNote(chosen)}</div>{/if}
      </td></tr>
      <tr><td align="left"><div id="tail" bind:this={tail}>{shown}</div></td></tr>
      <tr><th>Download the log: <a href={download} data-testid="log-download" style="color: #ffffff;">here</a></th></tr>
    </tbody>
  </table>
</GoSpotFrame>

<style>
  /* The cells take the table's width, so #tail (805px, max-width 100%) fits a phone. */
  .livelog { table-layout: fixed; }
  .logctl { white-space: normal; padding: 4px; }
  .logctl label { display: inline-block; margin: 2px 10px 2px 0; }
  .logctl select, .logctl input { max-width: 100%; }
</style>
