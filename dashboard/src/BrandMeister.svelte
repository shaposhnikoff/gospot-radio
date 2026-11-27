<script lang="ts">
  // BrandMeister page of the HTTPS admin (#brandmeister): the hotspot peer,
  // its master (saved through the Configuration apply path) and its static
  // talkgroup subscriptions (BrandMeister API through the board). Every
  // command is one fetch POST, so reloading the page never repeats it; after
  // each command the peer and the profile are read again.
  import { onMount } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import {
    findMasters, findTalkgroups, masterLabel, slotLabel, slotOptions, sortSubs, talkgroupNames,
    type Master, type Peer, type Profile,
  } from './bm';

  const SHOWN = 200; // options listed at once; the search narrows the rest

  let csrf = '';
  let revision = '';
  let peer = $state<Peer | null>(null);
  let peerError = $state('');
  let hasKey = $state(false);
  let profile = $state<Profile | null>(null);
  let profileError = $state('');
  let catalog = $state<[number, string][]>([]);
  const names = $derived(talkgroupNames(catalog));
  let status = $state('');
  let failure = $state('');
  let busy = $state(false);
  let key = $state('');
  let masterQuery = $state('');
  let master = $state('');
  let tgQuery = $state('');
  let tg = $state<number | null>(null);
  let slot = $state(2);
  const masters = $derived(peer ? findMasters(peer.masters, masterQuery) : []);
  const groups = $derived(findTalkgroups(catalog, tgQuery));

  async function reason(r: Response | null): Promise<string> {
    if (!r) return 'No response from the board.';
    const text = (await r.text().catch(() => '')).trim();
    return text || `HTTP ${r.status}`;
  }

  async function load() {
    const r = await fetch('/manage/api/bm/peer', { cache: 'no-store' }).catch(() => null);
    if (!r?.ok) { peer = null; peerError = await reason(r); return; }
    const d: { csrf: string; revision: string; peer: Peer | null; hasKey: boolean; error?: string } = await r.json();
    csrf = d.csrf; revision = d.revision; hasKey = d.hasKey;
    peer = d.peer; peerError = d.error ?? '';
    if (peer) {
      if (!peer.masters.some(m => m.value === master)) master = peer.selected || peer.masters[0]?.value || '';
      if (!slotOptions(peer.simplex).some(o => o.value === slot)) slot = slotOptions(peer.simplex).at(-1)!.value;
    }
    await loadProfile();
  }

  async function loadProfile() {
    profile = null; profileError = '';
    if (!peer?.bm) return;
    const r = await fetch('/manage/api/bm/profile', { cache: 'no-store' }).catch(() => null);
    if (r?.ok) profile = await r.json();
    else profileError = await reason(r);
  }

  onMount(() => {
    void load();
    void fetch('/manage/api/bm/talkgroup', { cache: 'no-store' }).then(r => r.ok ? r.json() : []).then(c => {
      catalog = c;
      if (tg === null && catalog.length) tg = catalog[0][0];
    }).catch(() => {});
  });

  function post(url: string, body: object) {
    return fetch(url, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf }, body: JSON.stringify(body),
    }).catch(() => null);
  }

  // Runs one command; success is reported only for the expected status.
  async function command(run: () => Promise<Response | null>, ok: number, done: string, what: string) {
    if (busy) return;
    busy = true; status = ''; failure = '';
    try {
      const r = await run();
      if (r?.status === ok) status = done;
      else failure = `${what}: ${await reason(r)}`;
    } finally {
      await load();
      busy = false;
    }
  }

  function saveKey(e: SubmitEvent) {
    e.preventDefault();
    const value = key;
    key = ''; // never kept in the page
    void command(() => post('/manage/api/bm/key', { key: value }), 204, 'BrandMeister API key saved.', 'The API key was not saved');
  }

  function saveMaster(e: SubmitEvent) {
    e.preventDefault();
    const m = peer?.masters.find(x => x.value === master);
    if (!peer || !m) return;
    const target = peer.field === 'dmrMasterHost1' ? 'DMRGateway' : 'MMDVMHost';
    if (!confirm(`Change the BrandMeister master to ${masterLabel(m)}? ${target} settings are changed and the radio services restart.`)) return;
    void command(() => post('/manage/api/configure', { revision, form: { [peer!.field]: m.value } }), 200,
      `BrandMeister master saved: ${m.name.replace(/_/g, ' ')}.`, 'The master was not saved');
  }

  function subscription(action: 'add' | 'delete', s: number, group: number) {
    if (!peer) return;
    const done = action === 'add' ? `Talkgroup ${group} added on slot ${slotLabel(s)}.` : `Talkgroup ${group} removed from slot ${slotLabel(s)}.`;
    void command(() => post('/manage/api/bm/subscription', { peer: peer!.id, slot: s, group, action }), 204, done,
      action === 'add' ? `Talkgroup ${group} was not added` : `Talkgroup ${group} was not removed`);
  }

  function addStatic(e: SubmitEvent) {
    e.preventDefault();
    if (tg !== null) subscription('add', slot, tg);
  }

  function searchTG() {
    if (!groups.some(([id]) => id === tg)) tg = groups[0]?.[0] ?? null;
  }

  function searchMaster() {
    if (!masters.some(m => m.value === master)) master = masters[0]?.value ?? '';
  }
</script>

{#snippet masterOption(m: Master)}
  <option value={m.value}>{masterLabel(m)}{m.value === peer?.selected ? ' (current)' : ''}</option>
{/snippet}

<GoSpotFrame title="BrandMeister" links={['Dashboard', 'Admin', 'Configuration', 'Expert', 'Power', 'Update', 'Backup/Restore']}>
  {#if status}<table><tbody><tr><td><b role="status">{status}</b></td></tr></tbody></table><br />{/if}
  {#if failure}<table><tbody><tr><td style="background:#f33;"><b role="alert">{failure}</b></td></tr></tbody></table><br />{/if}

  <table id="bmPeer">
    <tbody>
      <tr><th colspan="2">BrandMeister Peer</th></tr>
      {#if peer}
        <tr><td align="right" style="width:30%">Peer ID</td><td align="left" data-testid="bm-peer-id">{peer.id}</td></tr>
        <tr><td align="right">Mode</td><td align="left" data-testid="bm-peer-mode">{peer.simplex ? 'Simplex (slot 0)' : 'Duplex (TS1 / TS2)'}</td></tr>
        <tr><td align="right">Master</td><td align="left" data-testid="bm-peer-master">{peer.master || 'None'}{peer.bm ? '' : ' (not a BrandMeister master)'}</td></tr>
      {:else}
        <tr><td colspan="2" data-testid="bm-peer-error">{peerError || 'Loading…'}</td></tr>
      {/if}
      <tr>
        <td align="right">API Key</td>
        <td align="left">
          <form onsubmit={saveKey}>
            <span data-testid="bm-key-state">{hasKey ? 'set' : 'not set'}</span> &nbsp;
            <input type="password" size="40" autocomplete="off" aria-label="BrandMeister API key" bind:value={key} placeholder="paste a new BrandMeister API v2 key" />
            <input type="submit" value="Save Key" disabled={busy || !key} />
          </form>
        </td>
      </tr>
    </tbody>
  </table>
  <br />

  {#if peer}
    <form onsubmit={saveMaster}>
      <table id="bmMaster">
        <tbody>
          <tr><th colspan="2">BrandMeister Master</th></tr>
          {#if peer.masters.length}
            <tr><td align="right" style="width:30%">Find master</td><td align="left">
              <input type="search" size="30" aria-label="Find master" placeholder="ID, country or address" value={masterQuery}
                oninput={e => { masterQuery = e.currentTarget.value; searchMaster(); }} />
              {masters.length} of {peer.masters.length}</td></tr>
            <tr><td align="right">Master</td><td align="left">
              <select aria-label="BrandMeister master" bind:value={master}>
                {#each masters.slice(0, SHOWN) as m (m.value)}{@render masterOption(m)}{/each}
              </select>
              <input type="submit" value="Save Master" disabled={busy || !master || master === peer.selected} /></td></tr>
          {:else}
            <tr><td colspan="2">No BrandMeister masters in DMR_Hosts.txt; update the host files.</td></tr>
          {/if}
        </tbody>
      </table>
    </form>
    <br />

    {#if peer.bm}
      <table id="bmStatic">
        <tbody>
          <tr><th colspan="4">Static Talkgroups</th></tr>
          <tr><th>Slot</th><th>Talkgroup</th><th>Name</th><th>Action</th></tr>
          {#if profile}
            {#each sortSubs(profile.static) as s (s.slot + ':' + s.talkgroup)}
              <tr data-testid="bm-static-row">
                <td>{slotLabel(s.slot)}</td><td>{s.talkgroup}</td><td align="left">{names.get(s.talkgroup) ?? ''}</td>
                <td><input type="button" value="Remove" disabled={busy} aria-label={`Remove ${s.talkgroup} from slot ${slotLabel(s.slot)}`}
                  onclick={() => subscription('delete', s.slot, s.talkgroup)} /></td>
              </tr>
            {:else}
              <tr><td colspan="4">None</td></tr>
            {/each}
          {:else}
            <tr><td colspan="4" data-testid="bm-profile-error">{profileError || 'Loading…'}</td></tr>
          {/if}
        </tbody>
      </table>
      <br />
      <table id="bmDynamic">
        <tbody>
          <tr><th colspan="3">Dynamic Talkgroups</th></tr>
          <tr><th>Slot</th><th>Talkgroup</th><th>Name</th></tr>
          {#if profile}
            {#each sortSubs(profile.dynamic) as s (s.slot + ':' + s.talkgroup)}
              <tr data-testid="bm-dynamic-row"><td>{slotLabel(s.slot)}</td><td>{s.talkgroup}</td><td align="left">{names.get(s.talkgroup) ?? ''}</td></tr>
            {:else}
              <tr><td colspan="3">None</td></tr>
            {/each}
          {:else}
            <tr><td colspan="3">{profileError || 'Loading…'}</td></tr>
          {/if}
        </tbody>
      </table>
      <br />
      <form onsubmit={addStatic}>
        <table id="bmAdd">
          <tbody>
            <tr><th colspan="2">Add Static Talkgroup</th></tr>
            <tr><td align="right" style="width:30%">Find TG or name</td><td align="left">
              <input type="search" size="30" aria-label="Find TG or name" value={tgQuery}
                oninput={e => { tgQuery = e.currentTarget.value; searchTG(); }} />
              {groups.length} of {catalog.length}</td></tr>
            <tr><td align="right">Talkgroup</td><td align="left">
              <select aria-label="Talkgroup" bind:value={tg}>
                {#each groups.slice(0, SHOWN) as [id, name] (id)}<option value={id}>{id} {name}</option>{/each}
              </select></td></tr>
            <tr><td align="right">Slot</td><td align="left">
              <select aria-label="Slot" bind:value={slot}>
                {#each slotOptions(peer.simplex) as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
              </select>
              <input type="submit" value="Add Static" disabled={busy || tg === null} /></td></tr>
          </tbody>
        </table>
      </form>
      {#if !hasKey}<p>Changing subscriptions needs the BrandMeister API key above.</p>{/if}
    {/if}
  {/if}
</GoSpotFrame>
