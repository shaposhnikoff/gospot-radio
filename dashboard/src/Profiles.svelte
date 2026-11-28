<script lang="ts">
  // Configuration profiles (PROF-01): named sets of Configuration values
  // (modes, frequencies, masters, reflectors) switched in one action.
  // The page body follows docs/design/profiles-mockup.png; the classic
  // GoSpot header and footer stay as on every admin page.
  import { onMount, tick } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import ProfileSwitch from './ProfileSwitch.svelte';
  import Sheet from './Sheet.svelte';
  import './profiles.css';
  import {
    copyName, filterProfiles, frequencyLine, frequencyView, isProfileExport, loadProfiles, modeFilters, modeLabel, modeTone,
    oneHzSplit, postProfiles, profileDescriptionError, profileNameError, quickKey, quickKeyCount, sortedModes,
    type ActiveProfile, type ProfileCapture, type ProfileSummary, type SwitchTarget,
  } from './profiles';

  let csrf = $state('');
  let profiles = $state<ProfileSummary[] | null>(null);
  let active = $state<ActiveProfile>(null);
  let limit = $state(32);
  let busy = $state(false);
  let message = $state('');
  let error = $state('');
  let filter = $state('');

  let newName = $state('');
  let newDescription = $state('');
  let importName = $state('');
  let importFile = $state<File | null>(null);
  let dragOver = $state(false);
  let nameInput: HTMLInputElement | undefined = $state();
  let fileInput: HTMLInputElement | undefined = $state();
  let saveCard: HTMLElement | undefined = $state();
  let importCard: HTMLElement | undefined = $state();

  let menuFor = $state('');
  let switchTarget = $state<SwitchTarget | null>(null);
  let editing = $state<{ id: string; name: string; description: string } | null>(null);
  let duplicating = $state<{ id: string; from: string; name: string } | null>(null);
  let deleting = $state<ProfileSummary | null>(null);
  let updating = $state<{ id: string; name: string; capture: ProfileCapture | null; failure: string } | null>(null);

  const list = $derived(profiles ?? []);
  const names = $derived(list.map(p => p.name));
  const shown = $derived(filterProfiles(list, filter));
  const filters = $derived(modeFilters(list));
  const current = $derived(active ? list.find(p => p.id === active!.id) ?? null : null);
  const dialogOpen = $derived(!!(switchTarget || editing || duplicating || deleting || updating));

  async function load() {
    const r = await loadProfiles();
    if (!r.ok) { error = r.error; return; }
    csrf = r.data.csrf; profiles = r.data.profiles; active = r.data.active; limit = r.data.limit;
    if (filter && !filterProfiles(list, filter).length) filter = '';
  }

  onMount(() => {
    void load();
    const keys = (e: KeyboardEvent) => {
      if (e.key === 'Escape' && menuFor) { menuFor = ''; return; }
      const n = quickKey(e);
      if (!n || dialogOpen || busy || !profiles) return;
      const p = list[n - 1];
      if (!p) return;
      e.preventDefault();
      menuFor = '';
      openSwitch(p);
    };
    const outside = (e: MouseEvent) => {
      if (menuFor && !(e.target as Element | null)?.closest?.('.menu-wrap')) menuFor = '';
    };
    window.addEventListener('keydown', keys);
    window.addEventListener('click', outside);
    return () => { window.removeEventListener('keydown', keys); window.removeEventListener('click', outside); };
  });

  // post returns the parsed reply, or null after showing the server's reason.
  async function post<T>(body: Record<string, unknown>): Promise<T | null> {
    const r = await postProfiles<T>(csrf, body);
    if (!r.ok) { error = r.error; return null; }
    return r.data;
  }

  async function run(work: () => Promise<void>) {
    if (busy) return;
    busy = true; message = ''; error = '';
    try { await work(); } finally { busy = false; }
  }

  function openSwitch(p: { id: string; name: string }, verb?: SwitchTarget['verb']) {
    message = ''; error = '';
    switchTarget = { id: p.id, name: p.name, verb: verb ?? (active?.id === p.id ? 'reapply' : 'switch') };
  }

  // The dialog stays open with its summary until closed (issue #33).
  async function switched(r: { message?: string; error?: string }) {
    message = r.message ?? ''; error = r.error ?? '';
    await load();
  }

  async function focusSave(prefill: string) {
    newName = prefill;
    saveCard?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    await tick();
    nameInput?.focus();
    nameInput?.select();
  }

  const save = () => run(async () => {
    const bad = profileNameError(newName, names) || profileDescriptionError(newDescription);
    if (bad) { error = bad; return; }
    const d = await post<{ profile: ProfileSummary }>({ action: 'save', name: newName, description: newDescription });
    if (!d) return;
    newName = ''; newDescription = '';
    await load();
    message = `Profile ${d.profile.name} saved (${d.profile.controls} settings).`;
  });

  const rename = () => run(async () => {
    if (!editing) return;
    const self = list.find(p => p.id === editing!.id)?.name ?? '';
    const bad = profileNameError(editing.name, names, self) || profileDescriptionError(editing.description);
    if (bad) { error = bad; return; }
    const d = await post<{ profile: ProfileSummary }>({ action: 'rename', id: editing.id, name: editing.name, description: editing.description });
    if (!d) return;
    editing = null;
    await load();
    message = `Profile renamed to ${d.profile.name}.`;
  });

  const duplicate = () => run(async () => {
    if (!duplicating) return;
    const bad = profileNameError(duplicating.name, names);
    if (bad) { error = bad; return; }
    const d = await post<{ profile: ProfileSummary }>({ action: 'duplicate', id: duplicating.id, name: duplicating.name });
    if (!d) return;
    const from = duplicating.from;
    duplicating = null;
    await load();
    message = `Profile ${d.profile.name} created from ${from}.`;
  });

  const remove = () => run(async () => {
    if (!deleting) return;
    const p = deleting;
    deleting = null;
    if (!await post({ action: 'delete', id: p.id })) return;
    await load();
    message = `Profile ${p.name} deleted.`;
  });

  const pin = (p: ProfileSummary) => run(async () => {
    const d = await post<{ profile: ProfileSummary }>({ action: 'pin', id: p.id, pinned: !p.pinned });
    if (!d) return;
    await load();
    message = d.profile.pinned ? `Profile ${p.name} pinned.` : `Profile ${p.name} unpinned.`;
  });

  async function startUpdate() {
    if (!active) return;
    message = ''; error = '';
    updating = { id: active.id, name: active.name, capture: null, failure: '' };
    const r = await postProfiles<ProfileCapture>(csrf, { action: 'capture', id: active.id });
    if (!updating) return;
    if (r.ok) updating.capture = r.data; else updating.failure = r.error;
  }

  const update = () => run(async () => {
    if (!updating?.capture) return;
    const u = updating;
    const d = await post<{ profile: ProfileSummary; changed: number }>({ action: 'update', id: u.id, revision: u.capture!.revision });
    updating = null;
    if (!d) return;
    await load();
    message = `Profile ${d.profile.name} updated with the current settings` + (d.changed ? ` (${d.changed} changed).` : '.');
  });

  function chooseFile(f: File | null | undefined) {
    importFile = f ?? null;
    message = ''; error = '';
  }

  const importProfile = () => run(async () => {
    if (!importFile) { error = 'Choose a profile file (.json) to import.'; return; }
    let parsed: unknown;
    try { parsed = JSON.parse(await importFile.text()); } catch { error = 'The file is not JSON.'; return; }
    if (!isProfileExport(parsed)) { error = 'The file is not a GoSpot profile.'; return; }
    const name = importName.trim() === '' ? parsed.name : importName;
    const bad = profileNameError(name, names);
    if (bad) { error = bad; return; }
    const d = await post<{ profile: ProfileSummary }>({
      action: 'import', profile: { gospotProfile: 1, name, description: parsed.description ?? '', values: parsed.values },
    });
    if (!d) return;
    importName = ''; importFile = null;
    if (fileInput) fileInput.value = '';
    await load();
    message = `Profile ${d.profile.name} imported (${d.profile.controls} settings).`;
  });

  function browse() {
    importCard?.scrollIntoView({ behavior: 'smooth', block: 'center' });
    fileInput?.click();
  }

  async function toggleMenu(id: string) {
    menuFor = menuFor === id ? '' : id;
    if (menuFor) {
      await tick();
      (document.querySelector(`[data-menu="${id}"] [role=menuitem]`) as HTMLElement | null)?.focus();
    }
  }

  function menuKeys(e: KeyboardEvent) {
    if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return;
    const items = [...(e.currentTarget as HTMLElement).querySelectorAll<HTMLElement>('[role=menuitem]')];
    const i = items.indexOf(document.activeElement as HTMLElement);
    items[(i + (e.key === 'ArrowDown' ? 1 : items.length - 1)) % items.length]?.focus();
    e.preventDefault();
  }

  const when = (iso: string) => {
    const t = new Date(iso);
    return Number.isNaN(t.getTime()) ? '' : t.toLocaleString(undefined, { year: 'numeric', month: 'numeric', day: 'numeric', hour: 'numeric', minute: '2-digit' });
  };
</script>

{#snippet modeChips(modes: string[])}
  {#each sortedModes(modes) as m}<span class="pf-chip mode-{modeTone(m)}">{modeLabel(m)}</span>{:else}<span class="pf-chip">no mode</span>{/each}
{/snippet}

{#snippet warnIcon()}
  <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 3 2 20h20L12 3z"/><path d="M12 10v4"/><path d="M12 17.5v.01"/></svg>
{/snippet}

<GoSpotFrame title="Profiles" links={['Dashboard', 'Admin', 'Configuration', 'Expert', 'Backup/Restore']} wide>
  <div class="pf pf-scope">
    {#if message || error}
      <div class="toasts">
        {#if message}<div class="pf-alert pf-ok" role="status" data-testid="profile-message"><span>{message}</span><button type="button" class="x" aria-label="Dismiss" onclick={() => { message = ''; }}>×</button></div>{/if}
        {#if error}<div class="pf-alert" data-testid="profile-error"><span role="alert">{error}</span><button type="button" class="x" aria-label="Dismiss" onclick={() => { error = ''; }}>×</button></div>{/if}
      </div>
    {/if}

    <!-- ON AIR: the active profile -->
    <section class="card hero" aria-label="Active profile" data-testid="profile-active">
      {#if !profiles}
        <p class="pf-note">{error ? 'The profiles could not be read.' : 'Loading profiles…'}</p>
      {:else if active}
        <div class="hero-top">
          <div class="hero-main">
            <div class="onair"><span class="dot" aria-hidden="true"></span>ON AIR</div>
            <div class="hero-title">
              <h2>{active.name}</h2>
              {#if current}{@render modeChips(current.modes)}{/if}
              {#if active.modified}<span class="pf-chip modified">modified</span>{/if}
            </div>
            <p class="hero-meta">{#if current && frequencyLine(current)}{frequencyLine(current)}{' · '}{/if}applied {when(active.appliedAt)}</p>
          </div>
          {#if active.previous}
            <button type="button" class="pf-btn back" data-action="back" disabled={busy}
              onclick={() => openSwitch(active!.previous!, 'back')}>
              <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M9 14 4 9l5-5"/><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11"/></svg>
              <span>Back to <b>{active.previous.name}</b></span>
            </button>
          {/if}
        </div>
        {#if active.modified}
          <div class="unsaved" data-testid="profile-unsaved">
            <span class="unsaved-icon">{@render warnIcon()}</span>
            <p><b>Unsaved changes.</b> Settings were edited on the Configuration page after this profile was applied. Keep them in the profile, save them as a new one, or go back.</p>
            <div class="unsaved-actions">
              <button type="button" class="pf-btn primary" data-action="update" disabled={busy} onclick={startUpdate}>Update profile</button>
              <button type="button" class="pf-btn" data-action="save-as" disabled={busy} onclick={() => focusSave(copyName(active!.name, names))}>Save as new…</button>
              <button type="button" class="pf-btn ghost" data-action="revert" disabled={busy || !current}
                onclick={() => current && openSwitch(current, 'revert')}>Revert</button>
            </div>
          </div>
        {/if}
      {:else}
        <div class="onair off"><span class="dot" aria-hidden="true"></span>NO PROFILE ACTIVE</div>
        <p class="hero-meta plain">Switch to a profile below{list.length ? '' : ' — or save the current settings as the first one'}. The board keeps its current settings until you do.</p>
      {/if}
    </section>

    <!-- The list: heading, mode filters, Import, New from current -->
    <div class="list-head">
      <h2 id="profiles-heading">Profiles {#if profiles}<span class="used" data-testid="profile-count">{list.length} of {limit} used</span>{/if}</h2>
      <div class="list-tools">
        {#if list.length}
          <div class="filters" role="group" aria-label="Show profiles by mode">
            {#each filters as f (f.mode)}
              <button type="button" class="filter" class:on={filter === f.mode} aria-pressed={filter === f.mode}
                onclick={() => { filter = f.mode; }}>{f.label} · {f.count}</button>
            {/each}
          </div>
        {/if}
        <div class="head-actions">
          <button type="button" class="pf-btn" onclick={browse}>
            <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M12 4v11"/><path d="m7 10 5 5 5-5"/><path d="M5 20h14"/></svg>
            Import
          </button>
          <a class="pf-btn" href="/manage/#setup-profile" data-testid="profile-quick-setup">
            <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><path d="M4 6h10M4 12h7M4 18h10"/><path d="m16 9 4 3-4 3"/></svg>
            New with Quick Setup
          </a>
          <button type="button" class="pf-btn primary" onclick={() => focusSave('')}>
            <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round"><path d="M12 5v14M5 12h14"/></svg>
            New from current
          </button>
        </div>
      </div>
    </div>

    {#if profiles}
      {#if list.length === 0}
        <div class="card empty">No profiles yet. Save the current settings as the first profile below.</div>
      {:else}
        <ul class="grid" data-testid="profile-list" aria-labelledby="profiles-heading">
          {#each shown as p (p.id)}
            {@const index = list.indexOf(p)}
            {@const isActive = active?.id === p.id}
            {@const fv = frequencyView(p)}
            <li>
              <article class="pcard" class:active={isActive} data-profile={p.name} aria-labelledby={'pc-' + p.id}>
                <div class="ptop">
                  <h3 id={'pc-' + p.id}>{p.name}</h3>
                  <button type="button" class="icon star" class:on={p.pinned} aria-pressed={!!p.pinned} data-action="pin"
                    aria-label={(p.pinned ? 'Unpin ' : 'Pin ') + p.name} title={p.pinned ? 'Pinned: shown first. Click to unpin' : 'Pin: show first here, in the dashboard header menu and on the kiosk'}
                    disabled={busy} onclick={() => pin(p)}>
                    <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true" fill={p.pinned ? 'currentColor' : 'none'} stroke="currentColor" stroke-width="1.8" stroke-linejoin="round"><path d="m12 3 2.7 5.6 6.1.8-4.5 4.2 1.1 6.1L12 16.8l-5.4 2.9 1.1-6.1-4.5-4.2 6.1-.8L12 3z"/></svg>
                  </button>
                  <div class="menu-wrap" data-menu={p.id}>
                    <button type="button" class="icon" aria-haspopup="menu" aria-expanded={menuFor === p.id} aria-label={'More actions for ' + p.name}
                      data-action="menu" onclick={() => toggleMenu(p.id)}>
                      <svg width="22" height="22" viewBox="0 0 24 24" aria-hidden="true" fill="currentColor"><circle cx="5" cy="12" r="1.8"/><circle cx="12" cy="12" r="1.8"/><circle cx="19" cy="12" r="1.8"/></svg>
                    </button>
                    {#if menuFor === p.id}
                      <div class="menu" role="menu" tabindex="-1" aria-label={'Actions for ' + p.name} onkeydown={menuKeys}>
                        {#if isActive}<button type="button" role="menuitem" data-action="reapply" onclick={() => { menuFor = ''; openSwitch(p, 'reapply'); }}>Re-apply</button>{/if}
                        <button type="button" role="menuitem" data-action="rename" onclick={() => { menuFor = ''; editing = { id: p.id, name: p.name, description: p.description }; }}>Rename</button>
                        <button type="button" role="menuitem" data-action="duplicate" onclick={() => { menuFor = ''; duplicating = { id: p.id, from: p.name, name: copyName(p.name, names) }; }}>Duplicate</button>
                        <a role="menuitem" class="export" href={'/manage/api/profiles/export?id=' + encodeURIComponent(p.id)} onclick={() => { menuFor = ''; }}>Export</a>
                        <button type="button" role="menuitem" class="danger" data-action="delete" onclick={() => { menuFor = ''; deleting = p; }}>Delete…</button>
                      </div>
                    {/if}
                  </div>
                </div>
                <p class="pdesc">{#if p.description}{p.description}{:else}<i>No description</i>{/if}</p>
                <div class="chips">{@render modeChips(p.modes)}</div>
                {#if fv?.kind === 'simplex'}
                  <p class="freq"><span>{fv.freq} MHz</span><span>Simplex</span></p>
                {:else if fv}
                  <p class="freq"><span>RX {fv.rx}</span><span>TX {fv.tx} MHz</span></p>
                {:else}
                  <p class="freq none">No frequency stored</p>
                {/if}
                {#if oneHzSplit(p)}
                  <div class="warn" role="note">
                    <svg width="18" height="18" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round"><circle cx="12" cy="12" r="9"/><path d="M12 7.5v5.5"/><path d="M12 16.5v.01"/></svg>
                    <p>RX and TX differ by 1 Hz. Probably a typo: check the frequencies.
                      <small>GoSpot's Controller Mode sets RX = TX − 1 Hz when it switches a node to duplex.</small></p>
                  </div>
                {/if}
                <div class="pfoot">
                  {#if index < quickKeyCount}<span class="qk" title={'Press ' + (index + 1) + ' on this page to switch to ' + p.name}>Quick key <kbd>{index + 1}</kbd></span>{:else}<span></span>{/if}
                  {#if isActive}
                    <span class="is-active" data-testid="profile-is-active">
                      <svg width="20" height="20" viewBox="0 0 24 24" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="2.4" stroke-linecap="round" stroke-linejoin="round"><path d="m5 12.5 4.5 4.5L19 7.5"/></svg>
                      Active
                    </span>
                  {:else}
                    <button type="button" class="pf-btn primary" data-action="activate" disabled={busy} onclick={() => openSwitch(p)}
                      aria-label={'Switch to ' + p.name}>Switch</button>
                  {/if}
                </div>
              </article>
            </li>
          {:else}
            <li class="card empty">No profile switches {modeLabel(filter)} on.</li>
          {/each}
        </ul>
      {/if}
      <p class="grid-note">Pinned profiles appear first here, in the dashboard header menu and on the kiosk screen.</p>
      <p class="grid-note keys">Quick keys <kbd>1</kbd>–<kbd>9</kbd> open the switch for that card: the change is shown first and needs your confirmation. They are ignored while you type in a field.</p>
    {/if}

    <div class="bottom">
      <section class="card form" bind:this={saveCard} aria-labelledby="save-heading">
        <h2 id="save-heading">Save current settings as a new profile</h2>
        <form onsubmit={e => { e.preventDefault(); void save(); }}>
          <div class="two">
            <label>Name
              <input type="text" bind:this={nameInput} bind:value={newName} maxlength="40" aria-label="Profile name" placeholder="YSF 433.450" autocomplete="off" />
            </label>
            <label>Description
              <input type="text" bind:value={newDescription} maxlength="200" aria-label="Profile description" placeholder="Optional" autocomplete="off" />
            </label>
          </div>
          <p class="help">Stores the modes, frequencies, masters and startup reflectors the <a href="/manage/#configuration">Configuration</a> page shows now. Callsign, IDs, location, modem, calibration, passwords and Wi-Fi are never part of a profile.</p>
          <button type="submit" class="pf-btn primary" data-action="save" disabled={busy}>Save profile</button>
        </form>
      </section>

      <section class="card form" bind:this={importCard} aria-labelledby="import-heading">
        <h2 id="import-heading">Import profile</h2>
        <div class="drop" class:over={dragOver} role="group" aria-label="Profile file"
          ondragover={e => { e.preventDefault(); dragOver = true; }} ondragleave={() => { dragOver = false; }}
          ondrop={e => { e.preventDefault(); dragOver = false; chooseFile(e.dataTransfer?.files?.[0]); }}>
          <input id="profile-import-file" class="file" type="file" accept=".json,application/json" bind:this={fileInput} tabindex="-1" aria-hidden="true"
            onchange={e => chooseFile((e.currentTarget as HTMLInputElement).files?.[0])} />
          {#if importFile}
            <p class="chosen"><b>{importFile.name}</b></p>
            <label class="import-name">Name (optional)
              <input type="text" bind:value={importName} maxlength="40" aria-label="Import name" placeholder="(name from the file)" autocomplete="off" />
            </label>
            <div class="drop-actions">
              <button type="button" class="pf-btn" onclick={() => fileInput?.click()}>Choose another…</button>
              <button type="button" class="pf-btn primary" data-action="import" disabled={busy} onclick={importProfile}>Import profile</button>
            </div>
          {:else}
            <p>Drop an exported profile file here</p>
            <button type="button" class="pf-btn" onclick={() => fileInput?.click()}>Browse…</button>
          {/if}
        </div>
      </section>
    </div>
  </div>

  <ProfileSwitch target={switchTarget} {csrf} onclose={() => { switchTarget = null; }} ondone={switched} />

  <Sheet open={!!editing} title={editing ? 'Rename ' + (list.find(p => p.id === editing!.id)?.name ?? '') : ''} onclose={() => { editing = null; }}>
    {#if editing}
      <form id="rename-form" class="sheet-form" onsubmit={e => { e.preventDefault(); void rename(); }}>
        <label>Name <input type="text" bind:value={editing.name} maxlength="40" aria-label="New name" autocomplete="off" /></label>
        <label>Description <input type="text" bind:value={editing.description} maxlength="200" aria-label="New description" autocomplete="off" /></label>
        {#if error}<div class="pf-alert" role="alert">{error}</div>{/if}
      </form>
    {/if}
    {#snippet actions()}
      <button type="button" class="pf-btn" onclick={() => { editing = null; }}>Cancel</button>
      <button type="submit" form="rename-form" class="pf-btn primary" data-action="rename-save" disabled={busy}>Save</button>
    {/snippet}
  </Sheet>

  <Sheet open={!!duplicating} title={duplicating ? 'Duplicate ' + duplicating.from : ''} onclose={() => { duplicating = null; }}>
    {#if duplicating}
      <form id="duplicate-form" class="sheet-form" onsubmit={e => { e.preventDefault(); void duplicate(); }}>
        <label>Name of the copy <input type="text" bind:value={duplicating.name} maxlength="40" aria-label="Copy name" autocomplete="off" /></label>
        <p class="pf-note">The copy holds the same settings and description; nothing on the radio changes.</p>
        {#if error}<div class="pf-alert" role="alert">{error}</div>{/if}
      </form>
    {/if}
    {#snippet actions()}
      <button type="button" class="pf-btn" onclick={() => { duplicating = null; }}>Cancel</button>
      <button type="submit" form="duplicate-form" class="pf-btn primary" disabled={busy}>Duplicate</button>
    {/snippet}
  </Sheet>

  <Sheet open={!!deleting} title={deleting ? 'Delete ' + deleting.name + '?' : ''} onclose={() => { deleting = null; }}>
    {#if deleting}
      <p>The profile is removed from this board. The radio settings are not changed{active?.id === deleting.id ? ': the board keeps running with them, without an active profile' : ''}.</p>
      <p class="pf-note">Export it first if you may need it again.</p>
    {/if}
    {#snippet actions()}
      <button type="button" class="pf-btn" onclick={() => { deleting = null; }}>Cancel</button>
      <button type="button" class="pf-btn danger" data-action="confirm-delete" disabled={busy} onclick={remove}>Delete</button>
    {/snippet}
  </Sheet>

  <Sheet open={!!updating} title={updating ? 'Update ' + updating.name + '?' : ''} wide onclose={() => { if (!busy) updating = null; }}
    testid={updating?.capture ? 'profile-update' : undefined}>
    {#if updating}
      {#if updating.failure}
        <div class="pf-alert" role="alert">{updating.failure}</div>
      {:else if !updating.capture}
        <p class="pf-note" aria-live="polite">Reading the current settings…</p>
      {:else if updating.capture.controls.length === 0}
        <p>The profile already holds the current Configuration values; updating only marks it as matching the board again (the change was outside the profile's settings).</p>
      {:else}
        <p>The profile's values are replaced with the ones the Configuration page shows now. The radio is not changed.</p>
        <table class="pf-table">
          <tbody>
            <tr><th scope="col">Setting</th><th scope="col">In the profile</th><th scope="col">Current</th></tr>
            {#each updating.capture.controls as c}<tr><td>{c.control}</td><td>{c.from}</td><td>{c.to}</td></tr>{/each}
          </tbody>
        </table>
      {/if}
    {/if}
    {#snippet actions()}
      <button type="button" class="pf-btn" disabled={busy} onclick={() => { updating = null; }}>Cancel</button>
      <button type="button" class="pf-btn primary" data-action="confirm-update" disabled={busy || !updating?.capture} onclick={update}>Update profile</button>
    {/snippet}
  </Sheet>
</GoSpotFrame>

<style>
  .pf {
    margin: -5px; padding: 24px 32px 32px; background: var(--pf-bg); color: var(--pf-ink); text-align: left;
    font: 15px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
  }
  .pf :global(a:link), .pf :global(a:visited) { color: var(--pf-red); text-decoration: underline; }
  .pf h2, .pf h3 { text-shadow: none; text-align: left; color: var(--pf-ink); }
  .pf :global(button:focus-visible), .pf :global(a:focus-visible), .pf input:focus-visible { outline: 3px solid var(--pf-focus); outline-offset: 2px; }
  .card { background: var(--pf-card); border: 1px solid var(--pf-line); border-radius: 16px; }

  /* Messages float at the bottom, readable wherever the action was. */
  .toasts { position: fixed; z-index: 20; left: 50%; bottom: 20px; transform: translateX(-50%); width: min(640px, calc(100vw - 32px)); display: grid; gap: 8px; }
  .toasts .pf-alert { margin: 0; box-shadow: 0 10px 30px rgba(0, 0, 0, .18); align-items: center; }
  .toasts .pf-alert span { flex: 1; }
  .x { border: 0; background: transparent; font-size: 20px; line-height: 1; color: inherit; padding: 2px 6px; border-radius: 6px; }

  /* ON AIR */
  .hero { padding: 24px 24px 24px; }
  .hero-top { display: flex; align-items: flex-start; gap: 16px; }
  .hero-main { flex: 1; min-width: 0; }
  .onair { display: flex; align-items: center; gap: 8px; color: var(--pf-green); font-weight: 700; font-size: 12px; letter-spacing: .12em; }
  .onair .dot { width: 8px; height: 8px; border-radius: 50%; background: currentColor; }
  .onair.off { color: var(--pf-muted); }
  .hero-title { display: flex; flex-wrap: wrap; align-items: center; gap: 10px; margin: 8px 0 6px; }
  .hero-title h2 { margin: 0 6px 0 0; font-size: 32px; line-height: 1.15; font-weight: 750; overflow-wrap: anywhere; }
  .hero-meta { margin: 0; font: 15px/1.4 var(--pf-mono); color: #3d3935; }
  .hero-meta.plain { font-family: inherit; margin-top: 8px; }
  .back { flex: none; min-height: 44px; font-weight: 500; }
  .back b { font-weight: 650; }
  .unsaved {
    display: flex; align-items: center; gap: 14px; margin-top: 20px; padding: 14px 16px; border-radius: 12px;
    background: var(--pf-amber-bg); border: 1px solid var(--pf-amber-line); color: var(--pf-amber-ink);
  }
  .unsaved-icon { flex: none; color: #b07800; display: flex; }
  .unsaved p { flex: 1; margin: 0; color: #4a3b1c; }
  .unsaved p b { color: #3a2c0c; }
  .unsaved-actions { display: flex; flex-wrap: wrap; gap: 10px; flex: none; }
  .unsaved-actions .pf-btn { min-height: 44px; padding: 0 18px; }

  /* List head */
  .list-head { display: flex; align-items: center; flex-wrap: wrap; gap: 12px 16px; margin: 28px 0 14px; }
  .list-head h2 { margin: 0; font-size: 22px; font-weight: 700; display: flex; align-items: baseline; gap: 10px; }
  .used { font-size: 15px; font-weight: 400; color: var(--pf-muted); }
  .list-tools { margin-left: auto; display: flex; align-items: center; flex-wrap: wrap; gap: 10px 14px; justify-content: flex-end; }
  .filters { display: flex; flex-wrap: wrap; gap: 6px; }
  .filter {
    height: 36px; padding: 0 14px; border-radius: 999px; border: 1px solid var(--pf-line-strong); background: var(--pf-card);
    color: var(--pf-ink); font-weight: 550; font-size: 14px;
  }
  .filter:hover { background: #f6f5f3; }
  .filter.on { background: #1d1b19; border-color: #1d1b19; color: #fff; }
  .head-actions { display: flex; gap: 10px; }
  .head-actions .pf-btn { min-height: 44px; }

  /* Cards */
  .grid { list-style: none; margin: 0; padding: 0; display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 16px; }
  .grid > li { display: flex; min-width: 0; }
  .pcard {
    flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 10px; padding: 18px 18px 16px;
    background: var(--pf-card); border: 2px solid var(--pf-line); border-radius: 16px; min-height: 260px; box-sizing: border-box;
  }
  .pcard.active { border-color: var(--pf-red); box-shadow: 0 0 0 1px var(--pf-red) inset; }
  .ptop { display: flex; align-items: center; gap: 4px; }
  .ptop h3 { flex: 1; min-width: 0; margin: 0; font-size: 18px; font-weight: 700; overflow-wrap: anywhere; }
  .icon { width: 36px; height: 36px; flex: none; display: inline-flex; align-items: center; justify-content: center; border: 0; border-radius: 8px; background: transparent; color: #57524c; padding: 0; }
  .icon:hover { background: #f1efec; }
  .star.on { color: #d99a00; }
  .pdesc { margin: -6px 0 0; color: var(--pf-muted); font-size: 14px; overflow-wrap: anywhere; }
  .chips { display: flex; flex-wrap: wrap; gap: 6px; }
  .freq { margin: 2px 0 0; display: flex; flex-direction: column; font: 15px/1.5 var(--pf-mono); color: #2b2824; }
  .freq.none { font-family: inherit; color: var(--pf-muted); font-size: 14px; }
  .warn { display: flex; gap: 8px; align-items: flex-start; padding: 8px 10px; border-radius: 10px; background: var(--pf-amber-bg); color: #6f4c00; font-size: 13px; }
  .warn svg { flex: none; margin-top: 1px; color: #b07800; }
  .warn p { margin: 0; }
  .warn small { display: block; margin-top: 4px; color: #7c6230; font-size: 12px; }
  .pfoot { margin-top: auto; padding-top: 6px; display: flex; align-items: center; justify-content: space-between; gap: 8px; }
  .qk { color: var(--pf-muted); font-size: 13px; display: inline-flex; align-items: center; gap: 6px; }
  kbd { display: inline-block; min-width: 18px; padding: 1px 5px; border: 1px solid var(--pf-line-strong); border-bottom-width: 2px; border-radius: 5px; background: #fff; font: 12px/1.3 var(--pf-mono); color: var(--pf-ink); text-align: center; }
  .is-active { display: inline-flex; align-items: center; gap: 6px; color: var(--pf-red); font-weight: 650; font-size: 16px; min-height: 44px; padding: 0 4px; }
  .pfoot .pf-btn { min-height: 44px; padding: 0 22px; }
  .empty { padding: 24px; color: var(--pf-muted); text-align: center; grid-column: 1 / -1; }
  .grid-note { margin: 14px 0 0; color: var(--pf-muted); font-size: 14px; }
  .grid-note.keys { margin-top: 4px; font-size: 13px; }

  /* "…" menu */
  .menu-wrap { position: relative; }
  .menu {
    position: absolute; right: 0; top: calc(100% + 4px); z-index: 10; min-width: 170px; padding: 6px; display: grid;
    background: var(--pf-card); border: 1px solid var(--pf-line); border-radius: 12px; box-shadow: 0 12px 30px rgba(0, 0, 0, .14);
  }
  .menu > button, .menu > a {
    display: block; text-align: left; padding: 9px 12px; border: 0; border-radius: 8px; background: transparent;
    font: 500 14px/1.2 system-ui, -apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif; color: var(--pf-ink);
  }
  .pf .menu > a.export:link, .pf .menu > a.export:visited { color: var(--pf-ink); text-decoration: none; }
  .menu > button:hover, .menu > a:hover, .menu > button:focus-visible, .menu > a:focus-visible { background: #f3f1ee; }
  .menu > .danger { color: #b42318; }

  /* Save and import */
  .bottom { display: grid; grid-template-columns: 1fr 1fr; gap: 20px; margin-top: 28px; }
  .form { padding: 22px 24px 24px; display: flex; flex-direction: column; }
  .form h2 { margin: 0 0 14px; font-size: 19px; font-weight: 700; }
  .two { display: grid; grid-template-columns: 1fr 1fr; gap: 14px; }
  label { display: grid; gap: 6px; font-weight: 600; font-size: 14px; color: var(--pf-ink); }
  input[type=text] {
    box-sizing: border-box; width: 100%; min-height: 44px; padding: 0 12px; border: 1px solid var(--pf-line-strong); border-radius: 10px;
    background: #fff; color: var(--pf-ink); font: 400 15px/1.2 system-ui, -apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
  }
  input[type=text]::placeholder { color: #9a948d; }
  .help { margin: 14px 0 16px; color: var(--pf-muted); font-size: 14px; }
  .form form .pf-btn { align-self: flex-start; min-height: 44px; padding: 0 18px; }
  .drop {
    flex: 1; display: flex; flex-direction: column; align-items: center; justify-content: center; gap: 12px; min-height: 160px;
    padding: 20px; border: 2px dashed var(--pf-line-strong); border-radius: 12px; text-align: center; color: #3d3935; position: relative;
  }
  .drop.over { border-color: var(--pf-red); background: #fff7f5; }
  .drop p { margin: 0; }
  .drop .pf-btn { min-height: 44px; }
  .file { position: absolute; width: 1px; height: 1px; opacity: 0; pointer-events: none; }
  .import-name { width: min(320px, 100%); text-align: left; }
  .drop-actions { display: flex; flex-wrap: wrap; gap: 10px; justify-content: center; }
  .sheet-form { display: grid; gap: 14px; padding: 4px 0 8px; }

  /* Tablet: two cards per row; phone: one, everything stacked. */
  @media (max-width: 1100px) {
    .grid { grid-template-columns: repeat(2, minmax(0, 1fr)); }
    .list-tools { margin-left: 0; justify-content: flex-start; width: 100%; }
  }
  @media (max-width: 760px) {
    .unsaved { flex-direction: column; align-items: stretch; }
    .unsaved-icon { display: none; }
    .unsaved p { padding-left: 0; }
    .bottom { grid-template-columns: 1fr; }
  }
  @media (max-width: 600px) {
    .pf { padding: 14px 12px 20px; font-size: 15px; }
    .hero { padding: 18px 16px; }
    .hero-top { flex-direction: column; }
    .hero-title h2 { font-size: 26px; }
    .hero-meta { font-size: 14px; }
    .back { width: 100%; }
    .unsaved-actions .pf-btn { flex: 1 1 auto; }
    .grid { grid-template-columns: 1fr; }
    .pcard { min-height: 0; }
    .head-actions { width: 100%; }
    .head-actions .pf-btn { flex: 1; }
    .two { grid-template-columns: 1fr; }
    .form { padding: 18px 16px; }
    .grid-note.keys, .qk { display: none; }
    .pfoot { justify-content: flex-end; }
  }
</style>
