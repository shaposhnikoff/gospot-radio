<script lang="ts">
  // BrandMeister Hoseline, listen only: one talkgroup relayed by this board
  // (panel/hoseline.go), μ-law decoded here and played through an AudioWorklet
  // (secure contexts) or scheduled buffer sources (the operator page over HTTP).
  import { onMount } from 'svelte';
  import workletURL from './hoseline-worklet.ts?worker&url';
  import { callsign } from './classic';
  import { apiBase, decodeMulaw, findGroups, parseEvent, parseGroups, refusal, socketURL, startAt, RATE } from './hoseline';

  let { admin = false, lookup = 'RadioID' }: { admin?: boolean; lookup?: string } = $props();

  let groups = $state<number[] | null>(null); // favourites
  let catalog = $state<[number, string][]>([]); // every BrandMeister talkgroup of the host files
  let query = $state('');
  let tg = $state('');
  let phase = $state<'idle' | 'connecting' | 'listening' | 'error'>('idle');
  let listening = $state(0);
  let caller = $state<number | null>(null);
  let message = $state('');
  let socket: WebSocket | null = null;
  let audio: AudioContext | null = null;
  let node: AudioWorkletNode | null = null;
  let session = 0;

  async function readGroups() {
    const r = await fetch(apiBase(admin) + '/groups', { cache: 'no-store', mode: 'same-origin', signal: AbortSignal.timeout(8000) });
    if (!r.ok) throw new Error(String(r.status));
    return parseGroups(await r.json());
  }

  onMount(() => {
    readGroups().then(g => {
      groups = g?.groups ?? [];
      catalog = g?.catalog ?? [];
      const first = groups.length ? (groups.includes(91) ? 91 : groups[0]) : catalog[0]?.[0];
      if (first !== undefined) tg = String(first);
    }).catch(() => { groups = []; });
    return () => stop();
  });

  function release() {
    socket?.close(1000);
    socket = null;
    node?.port.postMessage({ type: 'reset' });
    node?.disconnect();
    node = null;
    void audio?.close().catch(() => {});
    audio = null;
  }

  function fail(mine: number, text: string) {
    if (mine !== session) return;
    release();
    phase = 'error';
    caller = null;
    message = text;
  }

  // Play must come from a click: the AudioContext is created and resumed
  // before the first await, inside the user gesture.
  async function play() {
    const group = Number(tg);
    if (!Number.isInteger(group) || group <= 0) return;
    release();
    const mine = ++session;
    phase = 'connecting';
    listening = group;
    caller = null;
    try {
      audio = new AudioContext({ sampleRate: 8000 });
    } catch {
      audio = new AudioContext(); // the worklet resamples
    }
    const ctx = audio;
    void ctx.resume().catch(() => {});
    // AudioWorklet exists only in secure contexts (HTTPS or localhost); over
    // plain HTTP frames are scheduled as buffer sources instead.
    let worklet: AudioWorkletNode | null = null;
    if (ctx.audioWorklet) {
      try {
        await ctx.audioWorklet.addModule(workletURL);
        if (mine !== session) return;
        worklet = new AudioWorkletNode(ctx, 'hoseline-audio', { numberOfInputs: 0, outputChannelCount: [1] });
        worklet.connect(ctx.destination);
      } catch {
        worklet = null;
      }
    }
    if (mine !== session) return;
    node = worklet;
    let next = 0;
    const out = {
      audio(samples: Float32Array) {
        if (worklet) { worklet.port.postMessage({ type: 'audio', samples }, [samples.buffer]); return; }
        const buf = ctx.createBuffer(1, samples.length, RATE);
        buf.copyToChannel(samples as Float32Array<ArrayBuffer>, 0);
        const src = ctx.createBufferSource();
        src.buffer = buf;
        src.connect(ctx.destination);
        const at = startAt(ctx.currentTime, next);
        src.start(at);
        next = at + buf.duration;
      },
      flush() {
        if (worklet) worklet.port.postMessage({ type: 'flush' });
        else next = 0;
      },
    };
    const ws = new WebSocket(socketURL(location, admin, group));
    ws.binaryType = 'arraybuffer';
    socket = ws;
    let opened = false;
    ws.onopen = () => { opened = true; };
    ws.onmessage = (e: MessageEvent) => {
      if (mine !== session) return;
      if (e.data instanceof ArrayBuffer) {
        out.audio(decodeMulaw(new Uint8Array(e.data)));
        return;
      }
      const ev = typeof e.data === 'string' ? parseEvent(e.data) : null;
      if (!ev) return;
      if (ev.type === 'listening') { phase = 'listening'; listening = ev.tg; }
      else if (ev.type === 'start') caller = ev.source;
      else if (ev.type === 'end') { caller = null; out.flush(); }
      else fail(mine, ev.message);
    };
    ws.onclose = () => {
      if (mine !== session || phase === 'error') return;
      if (opened) { fail(mine, 'Hoseline disconnected'); return; }
      readGroups().then(g => fail(mine, refusal(g))).catch(() => fail(mine, refusal(null)));
    };
  }

  function stop() {
    session++;
    release();
    phase = 'idle';
    caller = null;
  }

  function change() {
    if (phase === 'connecting' || phase === 'listening') void play();
  }

  const names = $derived(new Map(catalog));
  const label = (g: number) => names.has(g) ? `TG ${g} ${names.get(g)}` : `TG ${g}`;
  // The BrandMeister list without the favourites, narrowed by the search.
  const others = $derived(findGroups(catalog.filter(([id]) => !groups?.includes(id)), query));
  const any = $derived(!!groups?.length || catalog.length > 0);
  // A search selects its first match unless the selection is among them.
  function search(e: Event) {
    query = (e.currentTarget as HTMLInputElement).value;
    const found = findGroups(catalog.filter(([id]) => !groups?.includes(id)), query);
    if (query.trim() && found.length && !found.some(([id]) => String(id) === tg)) { tg = String(found[0][0]); change(); }
  }

  const who = $derived(caller ? callsign(String(caller), lookup) : null);
</script>

<div id="hoseline">
  <b>BrandMeister Hoseline</b>
  <!-- Fixed layout: long talkgroup names are cut inside the drop-down instead
       of widening the column over Action and Status. -->
  <table style="table-layout: fixed; width: 100%;">
    <tbody>
      <tr>
        <th style="width:40%;"><a class="tooltip" href="#top">Talkgroup<span><b>BrandMeister talkgroup to listen to</b></span></a></th>
        <th style="width:20%;"><a class="tooltip" href="#top">Action<span><b>Listen in this browser (receive only)</b></span></a></th>
        <th style="width:40%;"><a class="tooltip" href="#top">Status<span><b>Relay status and current caller</b></span></a></th>
      </tr>
      <tr>
        <td>
          {#if catalog.length}
            <input type="search" name="hoselineFind" aria-label="Find a talkgroup" placeholder="Find TG or name"
              value={query} oninput={search} style="display: block; width: 100%; box-sizing: border-box;" />
          {/if}
          <select aria-label="Hoseline talkgroup" name="hoselineTalkgroup" bind:value={tg} onchange={change} disabled={!any}
            style="display: block; width: 100%; box-sizing: border-box;">
            {#if catalog.length}
              {#if groups?.length}<optgroup label="Favourites">{#each groups as g (g)}<option value={String(g)}>{label(g)}</option>{/each}</optgroup>{/if}
              <optgroup label={query.trim() ? `BrandMeister: ${others.length} found` : 'All BrandMeister talkgroups'}>
                {#each others as [g, name] (g)}<option value={String(g)}>TG {g} {name}</option>{/each}
              </optgroup>
            {:else}
              {#each groups ?? [] as g (g)}<option value={String(g)}>TG {g}</option>{/each}
            {/if}
          </select>
        </td>
        <td>
          <input type="button" name="hoselinePlay" value="Play" onclick={play} disabled={!any} />
          <input type="button" name="hoselineStop" value="Stop" onclick={stop} disabled={phase === 'idle'} />
        </td>
        <td id="hoselineStatus"><span role="status">
          {#if groups === null}
            Loading…
          {:else if !any}
            Talkgroups unavailable
          {:else if phase === 'connecting'}
            Connecting to TG {listening}…
          {:else if phase === 'listening'}
            Listening to TG {listening}{#if who}: {#if who.kind === 'text'}{who.text}{:else}<a href={who.href} target="_blank" rel="noopener noreferrer">{who.text}</a>{/if}{/if}
          {:else if phase === 'error'}
            {message}
          {:else}
            Stopped
          {/if}
        </span></td>
      </tr>
    </tbody>
  </table>
</div>
