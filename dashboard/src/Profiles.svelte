<script lang="ts">
  // Configuration profiles (PROF-01): named sets of Configuration values
  // (modes, frequencies, masters, reflectors) switched in one action.
  import { onMount } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import {
    changePlace, changeValue, isProfileExport, profileDescriptionError, profileModes, profileNameError,
    type ProfilePreview, type ProfileSummary,
  } from './profiles';

  type Active = { id: string; name: string; appliedAt: string; modified: boolean } | null;

  let csrf = '';
  let profiles = $state<ProfileSummary[] | null>(null);
  let active = $state<Active>(null);
  let limit = $state(32);
  let busy = $state(false);
  let message = $state('');
  let error = $state('');
  let newName = $state('');
  let newDescription = $state('');
  let importName = $state('');
  let importFile = $state<File | null>(null);
  let editing = $state<{ id: string; name: string; description: string } | null>(null);
  let pending = $state<{ profile: ProfileSummary; preview: ProfilePreview } | null>(null);

  const names = $derived((profiles ?? []).map(p => p.name));

  async function load() {
    const r = await fetch('/manage/api/profiles', { cache: 'no-store' }).catch(() => null);
    if (!r || !r.ok) { error = r ? (await r.text()).trim() : 'No response from the board'; return; }
    const d: { csrf: string; profiles: ProfileSummary[]; active: Active; limit: number } = await r.json();
    csrf = d.csrf; profiles = d.profiles; active = d.active; limit = d.limit;
  }
  onMount(() => { void load(); });

  // post returns the parsed reply, or null after showing the server's reason.
  async function post<T>(body: Record<string, unknown>): Promise<T | null> {
    const r = await fetch('/manage/api/profiles', {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': csrf }, body: JSON.stringify(body),
    }).catch(() => null);
    if (!r) { error = 'No response from the board'; return null; }
    if (!r.ok) { error = (await r.text()).trim() || `Request failed (${r.status})`; return null; }
    return await r.json() as T;
  }

  async function run(work: () => Promise<void>) {
    if (busy) return;
    busy = true; message = ''; error = '';
    try { await work(); } finally { busy = false; }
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
    const self = profiles?.find(p => p.id === editing!.id)?.name ?? '';
    const bad = profileNameError(editing.name, names, self) || profileDescriptionError(editing.description);
    if (bad) { error = bad; return; }
    const d = await post<{ profile: ProfileSummary }>({ action: 'rename', id: editing.id, name: editing.name, description: editing.description });
    if (!d) return;
    editing = null;
    await load();
    message = `Profile renamed to ${d.profile.name}.`;
  });

  const remove = (p: ProfileSummary) => run(async () => {
    if (!confirm(`Delete the profile ${p.name}?\n\nThe radio settings are not changed.`)) return;
    if (!await post({ action: 'delete', id: p.id })) return;
    if (pending?.profile.id === p.id) pending = null;
    await load();
    message = `Profile ${p.name} deleted.`;
  });

  const preview = (p: ProfileSummary) => run(async () => {
    pending = null;
    const d = await post<ProfilePreview>({ action: 'preview', id: p.id });
    if (d) pending = { profile: p, preview: d };
  });

  const apply = () => run(async () => {
    if (!pending) return;
    const { profile, preview: pv } = pending;
    const d = await post<{ changed: string[]; restarted: string[]; warning?: string }>({ action: 'apply', id: profile.id, revision: pv.revision });
    pending = null;
    if (!d) return;
    await load();
    message = `Profile ${profile.name} applied. ` + (d.changed.length
      ? `Changed: ${d.changed.join(', ')}.` + (d.restarted.length ? ` Restarted: ${d.restarted.join(', ')}.` : '')
      : 'The settings already matched; nothing was written.');
    if (d.warning) error = d.warning;
  });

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
    const input = document.getElementById('profile-import-file') as HTMLInputElement | null;
    if (input) input.value = '';
    await load();
    message = `Profile ${d.profile.name} imported (${d.profile.controls} settings).`;
  });

  const when = (iso: string) => {
    const t = new Date(iso);
    return Number.isNaN(t.getTime()) ? '' : t.toLocaleString();
  };
</script>

<GoSpotFrame title="Profiles" links={['Dashboard', 'Admin', 'Configuration', 'Expert', 'Backup/Restore']}>
  {#if message}<table><tbody><tr><td class="wrap" style="background:#1d1;" data-testid="profile-message">{message}</td></tr></tbody></table><br />{/if}
  {#if error}<table><tbody><tr><td class="wrap" style="background:#f33;" data-testid="profile-error"><span role="alert">{error}</span></td></tr></tbody></table><br />{/if}

  <div class="section">
    <h2>Configuration Profiles</h2>
    {#if active}
      <p data-testid="profile-active">Active: <b>{active.name}</b>{#if active.modified} (modified){/if}, applied {when(active.appliedAt)}</p>
    {/if}
    {#if !profiles}
      {#if !error}Loading profiles...{/if}
    {:else}
      <div class="scroll">
        <table data-testid="profile-list">
          <tbody>
            <tr><th>Name</th><th class="desc">Description</th><th>Modes</th><th>Frequency</th><th>Actions</th></tr>
            {#each profiles as p (p.id)}
              <tr data-profile={p.name} class:active={active?.id === p.id}>
                {#if editing?.id === p.id}
                  <td><input type="text" bind:value={editing.name} maxlength="40" aria-label="New name" /></td>
                  <td class="desc"><input type="text" bind:value={editing.description} maxlength="200" aria-label="New description" /></td>
                  <td class="wrap">{profileModes(p)}</td>
                  <td class="wrap">{p.frequency ?? ''}</td>
                  <td class="wrap">
                    <input type="button" value="Save" disabled={busy} onclick={rename} />
                    <input type="button" value="Cancel" disabled={busy} onclick={() => { editing = null; }} />
                  </td>
                {:else}
                  <td class="wrap"><b>{p.name}</b>{#if active?.id === p.id} (active){/if}</td>
                  <td class="wrap desc">{p.description}</td>
                  <td class="wrap">{profileModes(p)}</td>
                  <td class="wrap">{p.frequency ?? ''}</td>
                  <td class="wrap actions">
                    <!-- Activate = switch the board to this profile (preview, then confirm). -->
                    <input type="button" class="activate" data-action="activate" value={active?.id === p.id ? 'Re-apply' : 'Activate'}
                      title={active?.id === p.id ? 'Write this profile again over the current settings' : 'Switch the board to this profile'}
                      disabled={busy} onclick={() => preview(p)} />
                    <input type="button" value="Rename" disabled={busy} onclick={() => { editing = { id: p.id, name: p.name, description: p.description }; }} />
                    <input type="button" value="Delete" disabled={busy} onclick={() => remove(p)} />
                    <a class="export" href={'/manage/api/profiles/export?id=' + encodeURIComponent(p.id)}>Export</a>
                  </td>
                {/if}
              </tr>
            {:else}
              <tr><td colspan="5" class="wrap">No profiles yet. Save the current settings as the first profile below.</td></tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </div>

  {#if pending}
    {@const pv = pending.preview}
    <div class="section" data-testid="profile-preview">
      <h2>Activate profile {pending.profile.name}</h2>
      {#if pv.changes.length === 0 && pv.system.length === 0}
        <p class="wrap">The current settings already match this profile: applying writes nothing and restarts nothing; it only marks the profile active.</p>
      {:else}
        {#if pv.controls.length}
          <div class="scroll">
            <table>
              <tbody>
                <tr><th>Setting</th><th>Was</th><th>Will be</th></tr>
                {#each pv.controls as c}<tr><td>{c.control}</td><td class="wrap">{c.from}</td><td class="wrap">{c.to}</td></tr>{/each}
              </tbody>
            </table>
          </div>
          <br />
        {/if}
        <div class="scroll">
          <table data-testid="profile-diff">
            <tbody>
              <tr><th>File [Section] Key</th><th>Was</th><th>Will be</th></tr>
              {#each pv.changes as c}
                <tr><td class="wrap">{changePlace(c)}</td><td class="wrap">{changeValue(c.from, 'from')}</td><td class="wrap">{changeValue(c.to, 'to')}</td></tr>
              {/each}
              {#each pv.system as op}<tr><td colspan="3" class="wrap">System setting: {op}</td></tr>{/each}
            </tbody>
          </table>
        </div>
        {#if pv.restart}<p class="wrap">The radio services restart after the files are written. If a step fails, the previous files are restored.</p>{/if}
      {/if}
      {#if pv.skipped.length}<p class="wrap">Not applied (not shown on the Configuration page with this profile): {pv.skipped.join(', ')}</p>{/if}
      <div>
        <input type="button" class="activate" data-action="confirm" value="Confirm Activate" disabled={busy} onclick={apply} />
        <input type="button" value="Cancel" disabled={busy} onclick={() => { pending = null; }} />
      </div>
    </div>
  {/if}

  <div class="section">
    <h2>Save current settings as profile</h2>
    <table>
      <tbody>
        <tr><th style="width: 30%;">Name</th><td align="left"><input type="text" bind:value={newName} maxlength="40" aria-label="Profile name" placeholder="YSF 433.450" /></td></tr>
        <tr><th>Description</th><td align="left"><input type="text" bind:value={newDescription} maxlength="200" aria-label="Profile description" /></td></tr>
        <tr><td colspan="2" class="wrap">Stores the modes, frequencies, masters and startup reflectors the <a href="/manage/#configuration">Configuration</a> page shows now. Callsign, IDs, location, modem, calibration, passwords and Wi-Fi are never part of a profile.{#if profiles} {profiles.length} of {limit} profiles used.{/if}</td></tr>
      </tbody>
    </table>
    <div><input type="button" value="Save Profile" disabled={busy} onclick={save} /></div>
  </div>

  <div class="section">
    <h2>Import profile</h2>
    <table>
      <tbody>
        <tr><th style="width: 30%;">File</th><td align="left"><input id="profile-import-file" type="file" accept=".json,application/json" aria-label="Profile file"
          onchange={e => { importFile = (e.currentTarget as HTMLInputElement).files?.[0] ?? null; }} /></td></tr>
        <tr><th>Name</th><td align="left"><input type="text" bind:value={importName} maxlength="40" aria-label="Import name" placeholder="(name from the file)" /></td></tr>
      </tbody>
    </table>
    <div><input type="button" value="Import Profile" disabled={busy} onclick={importProfile} /></div>
  </div>
</GoSpotFrame>

<style>
  .section :global(h2) { color: var(--ps-text, #000000); font: 1em verdana, arial, sans-serif; text-align: center; font-weight: bold; padding: 0; margin: 8px 0 0 0; }
  .scroll { max-width: 100%; overflow-x: auto; }
  .wrap { white-space: normal; overflow-wrap: anywhere; }
  .section > div { margin-top: 4px; }
  input[type=text] { max-width: 100%; box-sizing: border-box; }
  a.export { margin-left: 4px; }
  input.activate { font-weight: bold; }
  tr.active td { background: var(--ps-highlight, #fff6cc); }
  /* Phones: no Description column, the actions stacked full width, so the
     Activate button is never cut off at the right edge. */
  @media (max-width: 600px) {
    .desc { display: none; }
    td.actions input[type=button], td.actions a.export { display: block; width: 100%; margin: 2px 0; box-sizing: border-box; text-align: center; }
  }
</style>
