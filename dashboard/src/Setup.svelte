<script lang="ts">
  // Quick Setup (WIZ-01, /manage/#setup and #setup-profile): a short
  // step-by-step path through the Configuration page's own controls. Every
  // value goes to the board exactly as Configuration posts it (the same
  // controls, preview, plan and Apply); the board's rules decide what is
  // written. Secrets live only in this page's memory.
  import { onMount, tick } from 'svelte';
  import GoSpotFrame from './GoSpotFrame.svelte';
  import ApplyStatus from './ApplyStatus.svelte';
  import { applyResult, failureResult, radioPhases, shownValues, type ApplyReply, type ApplyResult } from './apply';
  import { loadProfiles, postProfiles, profileNameError } from './profiles';
  import {
    callsignError, controlNames, dmrIdError, fieldsFor, findControl, frequencyWarnings, modemGroups, modesOn, needsAttention,
    needsDmrId, planLines, postedForm, setupModes, skipKey, stepList, stepOfError, stepTitle, suggestedName,
    type Control, type Field, type ModemCheck, type Plan, type Section, type SetupKind, type SetupStatus, type StepId,
  } from './setup';

  let { kind = 'first' }: { kind?: SetupKind } = $props();

  type Wifi = { csrf: string; revision: string; country: string; countries: string[]; networks: { id: string; ssid: string }[] };
  type Reply<T> = { ok: true; data: T } | { ok: false; error: string; status: number };

  let csrf = '';
  let revision = '';
  let sections = $state<Section[] | null>(null);
  let form = $state<Record<string, string>>({});
  let shown: Record<string, string> = {};
  let status = $state<SetupStatus | null>(null);
  let loadError = $state('');
  let stepIndex = $state(0);
  let stepError = $state('');
  let touched = $state<Record<string, boolean>>({});
  // The Station step's DMR ID: the page shows its row only while DMR, YSF or
  // P25 is on, so it goes into the form once that row is there.
  let dmrId = $state('');
  let dmrName = $state<{ id: string; name: string; found: boolean; ready: boolean } | null>(null);
  let modemQuery = $state('');
  let modemCheck = $state<ModemCheck | 'error' | null>(null);
  let checking = $state(false);
  let password = $state('');
  let password2 = $state('');
  let wifi = $state<Wifi | null>(null);
  let wifiCountry = $state('');
  let plan = $state<Plan | null>(null);
  let planError = $state('');
  let planning = $state(false);
  let saveProfile = $state(true);
  let applyNow = $state(false);
  let profileName = $state('');
  let nameEdited = false;
  let profileNames = $state<string[]>([]);
  let applying = $state<{ started: number; phases: string[] } | null>(null);
  let result = $state<ApplyResult | null>(null);
  let done = $state<{ ok: boolean; text: string }[] | null>(null);
  let previewing = 0;

  const names = $derived(sections ? controlNames(sections) : new Set<string>());
  const modes = $derived(modesOn(form, names));
  const steps = $derived(stepList(kind, modes));
  const step = $derived(steps[Math.min(stepIndex, steps.length - 1)]);
  const factory = $derived(status?.factoryCallsigns ?? ['M1ABC']);
  const passwordRequired = $derived(kind === 'first' && !!status?.factoryPassword);
  const duplex = $derived(form.trxMode === 'DUPLEX' && names.has('confFREQrx'));
  const freqWarnings = $derived(sections ? (duplex ? frequencyWarnings(true, form.confFREQrx ?? '', form.confFREQtx ?? '')
    : frequencyWarnings(false, form.confFREQ ?? '', '')) : []);
  const hardware = $derived(sections ? findControl(sections, 'confHardware') : null);
  const callsignCtl = $derived(sections ? findControl(sections, 'confCallsign') : null);
  const callError = $derived(callsignError(form.confCallsign ?? '', factory, Number(callsignCtl?.attrs?.maxlength ?? 7)));
  const idError = $derived(dmrIdError(dmrId));
  const pwError = $derived(passwordProblem());
  const nameError = $derived(kind === 'profile' || saveProfile ? profileNameError(profileName, profileNames) : '');
  const doApply = $derived(kind === 'first' || applyNow);

  function passwordProblem(): string {
    if (password === '' && password2 === '') return passwordRequired ? 'This board still uses the factory password raspberry: set a new one.' : '';
    if (password !== password2) return 'The two passwords do not match.';
    if (password === 'raspberry') return 'Choose a password other than the factory one.';
    return '';
  }

  async function getJSON<T>(url: string): Promise<Reply<T>> {
    const r = await fetch(url, { cache: 'no-store' }).catch(() => null);
    if (!r) return { ok: false, error: 'No response from the board', status: 0 };
    if (!r.ok) return { ok: false, error: (await r.text()).trim() || `Request failed (${r.status})`, status: r.status };
    return { ok: true, data: await r.json() as T };
  }

  async function postJSON<T>(url: string, token: string, body: unknown): Promise<Reply<T>> {
    const r = await fetch(url, {
      method: 'POST', headers: { 'Content-Type': 'application/json', 'X-GoSpot-CSRF': token }, body: JSON.stringify(body),
    }).catch(() => null);
    if (!r) return { ok: false, error: 'No response from the board', status: 0 };
    if (!r.ok) return { ok: false, error: (await r.text()).trim() || `Request failed (${r.status})`, status: r.status };
    return { ok: true, data: await r.json() as T };
  }

  async function load() {
    const [st, cfg] = await Promise.all([getJSON<SetupStatus>('/manage/api/setup'),
      getJSON<{ csrf: string; revision: string; sections: Section[] }>('/manage/api/configure')]);
    if (!cfg.ok) { loadError = cfg.error; return; }
    if (st.ok) status = st.data;
    csrf = cfg.data.csrf; revision = cfg.data.revision;
    shown = shownValues(cfg.data.sections);
    const f = { ...shown };
    // A factory callsign is not the operator's: start with an empty field.
    if (kind === 'first' && f.confCallsign !== undefined && factory.includes(f.confCallsign.toUpperCase())) f.confCallsign = '';
    form = f;
    sections = cfg.data.sections;
    if ('dmrId' in shown) dmrId = shown.dmrId;
    if (kind === 'first') {
      const w = await getJSON<Wifi>('/manage/api/wifi');
      if (w.ok) { wifi = w.data; wifiCountry = w.data.country; }
    }
    const p = await loadProfiles();
    if (p.ok) profileNames = p.data.profiles.map(x => x.name);
    if (dmrId) void lookupId();
  }

  onMount(() => { void load(); });

  // --- the board's preview: the sections the switches now show (CFG-01) -----
  function syncDmrId() {
    if (sections && findControl(sections, 'dmrId') && dmrId.trim() !== '' && !idError) form.dmrId = dmrId.trim();
  }

  async function preview() {
    if (!sections) return;
    const mine = ++previewing;
    const r = await postJSON<{ sections: Section[] }>('/manage/api/configure', csrf, { revision, form: postedForm(sections, form), preview: true });
    if (mine !== previewing) return; // a later change answers instead
    if (!r.ok) { stepError = r.error; return; }
    for (const [k, v] of Object.entries(shownValues(r.data.sections))) {
      if (!(k in form)) form[k] = v;
      if (!(k in shown)) shown[k] = v;
    }
    sections = r.data.sections;
    syncDmrId();
  }

  function changed(ctl: Control, value: string) {
    form[ctl.name!] = value;
    if (ctl.attrs?.reveal === '1') void preview();
    if (kind === 'profile' || !nameEdited) suggest();
  }

  function suggest() {
    if (nameEdited) return;
    profileName = suggestedName(modes, form.trxMode === 'DUPLEX' ? (form.confFREQtx ?? '') : (form.confFREQ ?? ''), profileNames);
  }

  // --- the steps ----------------------------------------------------------------
  let lookupTimer: ReturnType<typeof setTimeout> | undefined;
  function idTyped(v: string) {
    dmrId = v;
    dmrName = null;
    clearTimeout(lookupTimer);
    if (v.trim() !== '' && !dmrIdError(v)) lookupTimer = setTimeout(() => { void lookupId(); }, 350);
  }

  async function lookupId() {
    const id = dmrId.trim();
    const r = await getJSON<{ id: string; name: string; found: boolean; ready: boolean }>('/manage/api/setup/radioid?id=' + encodeURIComponent(id));
    if (r.ok && r.data.id === dmrId.trim()) dmrName = r.data;
  }

  async function checkModem() {
    checking = true;
    const r = await getJSON<ModemCheck>('/manage/api/setup/modem');
    checking = false;
    modemCheck = r.ok ? r.data : 'error';
  }

  async function validate(s: StepId): Promise<string> {
    if (s === 'station') {
      touched.confCallsign = true;
      return callError || idError;
    }
    if (s === 'modem' && hardware && (form.confHardware ?? '') === '') {
      return 'Choose your Radio/Modem Type: MMDVMHost cannot start with a mode on until it is set.';
    }
    if (s === 'frequency' && freqWarnings.some(w => w.startsWith('Enter the frequency'))) return freqWarnings[0];
    if (s === 'security') {
      if (pwError) return pwError;
      if (password !== '') {
        // The board's own password rules, without writing anything.
        const r = await postJSON<Plan>('/manage/api/configure', csrf,
          { revision, form: { adminPassword: password, adminPasswordConfirm: password2 }, plan: true });
        if (!r.ok) return r.error;
      }
    }
    return '';
  }

  async function focusStep() {
    await tick();
    document.getElementById('setup-step-title')?.focus();
  }

  async function next(e?: Event) {
    e?.preventDefault();
    if (step === 'summary') { void finish(); return; }
    stepError = '';
    const problem = await validate(step);
    if (problem) { stepError = problem; return; }
    syncDmrId();
    stepIndex = Math.min(stepIndex + 1, steps.length - 1);
    if (steps[stepIndex] === 'summary') { suggest(); void makePlan(); }
    await focusStep();
  }

  async function back() {
    stepError = '';
    stepIndex = Math.max(0, stepIndex - 1);
    await focusStep();
  }

  async function goTo(s: StepId) {
    const i = steps.indexOf(s);
    if (i < 0) return;
    stepError = ''; result = null;
    stepIndex = i;
    await focusStep();
  }

  async function makePlan() {
    if (!sections) return;
    planning = true; plan = null; planError = '';
    syncDmrId();
    const r = await postJSON<Plan>('/manage/api/configure', csrf, { revision, form: postedForm(sections, form), plan: true });
    planning = false;
    if (r.ok) plan = r.data;
    else planError = r.error;
  }

  // --- Apply: the configuration, then the profile, Wi-Fi and the password -------
  async function finish() {
    if (!sections || applying || done) return;
    if (nameError) { stepError = nameError; return; }
    stepError = ''; result = null; modemCheck = null;
    syncDmrId();
    const body = postedForm(sections, form);
    const lines: { ok: boolean; text: string }[] = [];
    applying = { started: Date.now(), phases: doApply ? radioPhases : ['Saving the profile…'] };
    if (doApply) {
      const r = await postJSON<ApplyReply>('/manage/api/configure', csrf, { revision, form: body });
      if (!r.ok) {
        applying = null;
        result = failureResult(r.error, r.status);
        return;
      }
      result = applyResult('Your configuration has been applied.', r.data);
    }
    if (kind === 'profile' || saveProfile) {
      const list = await loadProfiles();
      const saved = list.ok
        ? await postProfiles<{ profile: { name: string } }>(list.data.csrf, doApply ? { action: 'save', name: profileName } : { action: 'save', name: profileName, form: body })
        : list;
      lines.push(saved.ok ? { ok: true, text: `Profile “${profileName}” saved.` } : { ok: false, text: `The profile was not saved: ${saved.error}` });
    }
    if (kind === 'first' && wifi && wifiCountry && wifiCountry !== wifi.country) {
      const r = await postJSON<{ message: string }>('/manage/api/wifi', wifi.csrf, { action: 'save', revision: wifi.revision, country: wifiCountry,
        networks: wifi.networks.map(n => ({ id: n.id, ssid: n.ssid, psk: '' })) });
      lines.push(r.ok ? { ok: true, text: `Wi-Fi country set to ${wifiCountry}.` } : { ok: false, text: `The Wi-Fi country was not changed: ${r.error}` });
    }
    if (kind === 'first' && password !== '') {
      // The Apply above changed the files: the password form needs their new
      // revision (the setup status has it, without the page's password fields).
      const fresh = await getJSON<SetupStatus>('/manage/api/setup');
      const r = fresh.ok
        ? await postJSON<ApplyReply>('/manage/api/configure', csrf, { revision: fresh.data.revision,
          form: { adminPassword: password, adminPasswordConfirm: password2 } })
        : fresh;
      lines.push(r.ok ? { ok: true, text: 'Remote Access Password changed. In a few seconds the admin service restarts and your browser asks for the new password (user gospot).' }
        : { ok: false, text: `The password was not changed: ${r.error}` });
      if (r.ok) { password = ''; password2 = ''; }
    }
    const st = await getJSON<SetupStatus>('/manage/api/setup');
    if (st.ok) status = st.data;
    applying = null;
    done = lines;
    await tick();
    document.getElementById('setup-done')?.focus();
  }

  function skipSetup(e: Event) {
    e.preventDefault();
    try { localStorage.setItem(skipKey, '1'); } catch { /* private mode: the wizard opens again next time */ }
    location.hash = '#configuration';
  }

  const modeOf = (s: StepId) => setupModes.find(m => s === `mode-${m.id}`);
  const valueControls = (f: Field) => f.controls.filter(c => c.name && !['static', 'link'].includes(c.kind));
  const ariaFor = (f: Field, c: Control) => valueControls(f).length > 1 ? `${f.label}: ${c.attrs?.label ?? c.name}` : f.label;
</script>

{#snippet control(c: Control, f: Field)}
  {#if c.kind === 'text' || c.kind === 'password'}
    <input type={c.kind} data-name={c.name} value={form[c.name!] ?? ''} aria-label={ariaFor(f, c)} autocomplete="off"
      maxlength={c.attrs?.maxlength ? Number(c.attrs.maxlength) : undefined} placeholder={c.attrs?.placeholder}
      aria-invalid={needsAttention(c, form[c.name!]) || undefined}
      aria-describedby={needsAttention(c, form[c.name!]) ? 'hint-' + c.name : undefined}
      oninput={e => { form[c.name!] = (e.currentTarget as HTMLInputElement).value; }}
      onchange={e => changed(c, (e.currentTarget as HTMLInputElement).value)} />
    {#if needsAttention(c, form[c.name!])}<span class="hint" id={'hint-' + c.name}><span aria-hidden="true">&#9888;</span> {c.attrs?.hint}</span>{/if}
  {:else if c.kind === 'select'}
    <select data-name={c.name} value={form[c.name!] ?? ''} aria-label={ariaFor(f, c)} onchange={e => changed(c, (e.currentTarget as HTMLSelectElement).value)}>
      {#each c.options ?? [] as o (o.value)}<option value={o.value}>{o.label}</option>{/each}
    </select>
  {:else if c.kind === 'radio'}
    <span class="radios" role="radiogroup" aria-label={ariaFor(f, c)}>
      {#each c.options ?? [] as o (o.value)}
        <label><input type="radio" name={'setup-' + c.name} data-name={c.name} value={o.value} checked={form[c.name!] === o.value}
          onchange={() => changed(c, o.value)} /> {o.label.trim()}</label>
      {/each}
    </span>
  {:else if c.kind === 'toggle'}
    <label class="check"><input type="checkbox" data-name={c.name} checked={form[c.name!] === 'ON'} aria-label={c.attrs?.label ?? f.label}
      onchange={e => changed(c, (e.currentTarget as HTMLInputElement).checked ? 'ON' : 'OFF')} /> {c.text ?? 'On'}</label>
  {:else if c.kind === 'static' && c.text?.trim()}
    <span class="static">{c.text}</span>
  {:else if c.kind === 'link'}
    <a href={c.attrs?.href} target={c.attrs?.target} rel={c.attrs?.target ? 'noopener noreferrer' : undefined}>{c.text}</a>
  {/if}
{/snippet}

{#snippet field(f: Field)}
  <div class="field" class:attention={f.controls.some(c => needsAttention(c, form[c.name ?? '']))} data-field={f.key}>
    <span class="label">{f.label}</span>
    <div class="controls">{#each f.controls as c, i (i)}{@render control(c, f)}{/each}</div>
    {#if f.help}<p class="help">{f.help}</p>{/if}
  </div>
{/snippet}

<GoSpotFrame title="Quick Setup" links={['Dashboard', 'Admin', 'Configuration', 'Profiles']}>
  <div class="setup" data-testid="setup">
    {#if loadError}
      <p class="error" role="alert">{loadError}</p>
    {:else if !sections}
      <p>Loading the configuration…</p>
    {:else}
      <div class="intro">
        <h2>{kind === 'first' ? 'Quick Setup' : 'New profile with Quick Setup'}</h2>
        {#if kind === 'first' && stepIndex === 0}
          <p>A few short steps to a working hotspot: your station, the modem, the frequency and the modes. The settings go
            through the same Apply as <a href="/manage/#configuration">Configuration</a>, which stays there for everything else.</p>
        {/if}
        {#if kind === 'first'}
          {#if status && !status.configured}
            <p class="skip"><a href="#configuration" data-testid="setup-skip" onclick={skipSetup}>Skip, I'll use Configuration</a></p>
          {/if}
        {:else}
          <p>The frequency and modes of a new profile, starting from the current settings. Save it, and apply it now if you want.
            <a href="/manage/#profiles">Back to Profiles</a></p>
        {/if}
      </div>

      <ol class="progress" aria-label="Quick Setup steps" data-testid="setup-progress">
        {#each steps as s, i (s)}
          <li class:done={i < stepIndex || !!done} class:current={i === stepIndex && !done} aria-current={i === stepIndex && !done ? 'step' : undefined}>
            <span class="n" aria-hidden="true">{i < stepIndex || done ? '✓' : i + 1}</span><span class="t">{stepTitle(s)}</span>
          </li>
        {/each}
      </ol>

      <form class="step" onsubmit={next} oninput={() => { stepError = ''; }} data-testid={'setup-step-' + step}
        aria-labelledby="setup-step-title" novalidate>
        <h3 id="setup-step-title" tabindex="-1"><span class="count">Step {stepIndex + 1} of {steps.length}:</span> {stepTitle(step)}</h3>

        {#if step === 'station'}
          <p class="lead">Who is on the air: your licensed callsign and the IDs the networks know you by.</p>
          {#each fieldsFor(sections, ['confCallsign'], 'general') as f (f.key)}
            <div class="field" class:invalid={touched.confCallsign && !!callError}>
              <span class="label">{f.label}</span>
              <div class="controls">
                <input type="text" data-name="confCallsign" value={form.confCallsign ?? ''} aria-label="Node Callsign" autocomplete="off"
                  maxlength={Number(callsignCtl?.attrs?.maxlength ?? 7)} placeholder="e.g. G4ABC" autocapitalize="characters"
                  aria-invalid={touched.confCallsign && !!callError} aria-describedby="callsign-error"
                  oninput={e => { form.confCallsign = (e.currentTarget as HTMLInputElement).value; }}
                  onblur={() => { touched.confCallsign = true; }} />
              </div>
              <p class="help" id="callsign-error">{#if touched.confCallsign && callError}<span class="bad">{callError}</span>{:else}Your licensed callsign, without suffix.{/if}</p>
            </div>
          {/each}
          <div class="field" class:invalid={!!idError}>
            <span class="label">CCS7/DMR ID</span>
            <div class="controls">
              <input type="text" inputmode="numeric" data-name="dmrId" value={dmrId} aria-label="CCS7/DMR ID" autocomplete="off" maxlength="9"
                placeholder="from radioid.net" aria-describedby="dmrid-info" oninput={e => idTyped((e.currentTarget as HTMLInputElement).value)} />
            </div>
            <p class="help" id="dmrid-info" aria-live="polite" data-testid="setup-dmr-name">
              {#if idError}<span class="bad">{idError}</span>
              {:else if dmrName?.found}<span class="good">✓ RadioID lists {dmrName.id} as <b>{dmrName.name}</b>.</span>
              {:else if dmrName && !dmrName.ready}The ID list (DMRIds.dat) is not downloaded yet, so the name cannot be shown.
              {:else if dmrName}<span class="warn">{dmrName.id} is not in the RadioID list (DMRIds.dat): check the number.</span>
              {:else}Used by DMR, YSF and P25. Leave it empty if you do not have one.{/if}
            </p>
          </div>
          {#each fieldsFor(sections, ['systemTimezone'], 'general') as f (f.key)}{@render field(f)}{/each}
          <details class="optional">
            <summary>Location and description (optional)</summary>
            {#each fieldsFor(sections, ['confLatitude', 'confLongitude', 'confDesc1', 'confDesc2'], 'general') as f (f.key)}{@render field(f)}{/each}
          </details>

        {:else if step === 'modem'}
          <p class="lead">The radio board or USB stick MMDVMHost talks to. Its serial port follows the type.</p>
          {#if hardware}
            <div class="field" class:attention={(form.confHardware ?? '') === ''}>
              <label class="label" for="modem-search">Find your modem</label>
              <div class="controls">
                <input id="modem-search" type="search" bind:value={modemQuery} placeholder="e.g. ZUMspot, HS_Hat, USB" autocomplete="off" />
              </div>
            </div>
            <div class="field" class:attention={(form.confHardware ?? '') === ''}>
              <label class="label" for="modem-type">Radio/Modem Type</label>
              <div class="controls">
                <select id="modem-type" data-name="confHardware" value={form.confHardware ?? ''} size="8" class="modems"
                  aria-describedby="modem-port" onchange={e => changed(hardware, (e.currentTarget as HTMLSelectElement).value)}>
                  <option value="">-- choose your modem --</option>
                  {#each modemGroups(hardware.options ?? [], modemQuery, form.confHardware ?? '') as g (g.label)}
                    <optgroup label={g.label}>{#each g.options as o (o.value)}<option value={o.value}>{o.label}</option>{/each}</optgroup>
                  {/each}
                </select>
              </div>
              <p class="help" id="modem-port" aria-live="polite">
                {#if (form.confHardware ?? '') === ''}<span class="warn">&#9888; Choose your modem first.</span>
                {:else if status?.modemPorts?.[form.confHardware ?? '']}Port: <b>{status.modemPorts[form.confHardware ?? '']}</b> (set by the modem type).
                {:else}The port follows the modem type.{/if}
              </p>
            </div>
          {:else}
            <p class="note">This board has no controller marker yet, so the modem list is not shown. Apply creates it (MMDVMHost);
              choose the modem afterwards in Configuration or run Quick Setup again.</p>
          {/if}
          <div class="check-modem">
            <button type="button" class="secondary" onclick={checkModem} disabled={checking} data-testid="setup-check-modem">
              {checking ? 'Checking…' : 'Check modem'}</button>
            <div aria-live="polite" data-testid="setup-modem-result">
              {#if modemCheck === 'error'}<p class="warn">The status panel did not answer.</p>
              {:else if modemCheck && !modemCheck.running}
                <p class="note">MMDVMHost is not running yet, so the modem cannot answer. The check works after Apply (the last
                  step), which starts MMDVMHost with this modem; nothing is started from here.</p>
              {:else if modemCheck}
                <p class:good={modemCheck.state === 'up'} class:warn={modemCheck.state !== 'up'}>
                  Modem {modemCheck.state}{modemCheck.firmware ? `: firmware ${modemCheck.firmware}` : ''}{modemCheck.tcxo ? `, TCXO ${modemCheck.tcxo}` : ''}.
                  {modemCheck.detail}</p>
              {/if}
            </div>
          </div>

        {:else if step === 'frequency'}
          <p class="lead">Simplex for a hotspot on one frequency, duplex for a repeater (or a duplex hat) with separate RX and TX.</p>
          {#each fieldsFor(sections, ['trxMode'], 'control-software') as f (f.key)}{@render field(f)}{/each}
          {#each fieldsFor(sections, ['confFREQ', 'confFREQrx', 'confFREQtx'], 'general') as f (f.key)}{@render field(f)}{/each}
          <div aria-live="polite" data-testid="setup-frequency-warnings">
            {#each freqWarnings as w (w)}<p class="warn"><span aria-hidden="true">&#9888;</span> {w}</p>{/each}
          </div>
          <p class="help">Pick a frequency free in your area (no other hotspot or repeater nearby) and allowed by your band plan
            for digital voice.</p>

        {:else if step === 'modes'}
          <p class="lead">The digital modes this hotspot handles. Each one you switch on gets a short step of its own.</p>
          {#if setupModes.some(m => names.has(m.toggle))}
            <fieldset class="modes">
              <legend>Modes</legend>
              {#each setupModes.filter(m => names.has(m.toggle)) as m (m.id)}
                <label class="check"><input type="checkbox" data-name={m.toggle} checked={form[m.toggle] === 'ON'}
                  onchange={e => changed(findControl(sections!, m.toggle)!, (e.currentTarget as HTMLInputElement).checked ? 'ON' : 'OFF')} /> {m.label}</label>
              {/each}
            </fieldset>
          {:else}
            <p class="note">The MMDVMHost mode switches are not shown on this board (no MMDVMHost controller): use Configuration.</p>
          {/if}
          {#if modes.length === 0}<p class="warn">No mode is on: the radio stays idle until you switch one on.</p>{/if}
          {#if kind === 'first' && needsDmrId(modes) && dmrId.trim() === ''}
            <p class="warn">DMR, YSF and P25 use your DMR ID: enter it on the <a href="#setup" onclick={e => { e.preventDefault(); void goTo('station'); }}>Station</a> step.</p>
          {/if}

        {:else if modeOf(step)}
          {@const m = modeOf(step)!}
          <p class="lead">{m.help}</p>
          {#if sections.some(s => s.id === m.section)}
            {#each fieldsFor(sections, m.controls, m.section) as f (f.key)}{@render field(f)}{/each}
            <p class="help">More {m.label} settings are on the <a href="/manage/#configuration">Configuration</a> page.</p>
          {:else}
            <p class="note">This board has no {m.label} configuration file yet, so there is nothing to choose here: set it later in Configuration.</p>
          {/if}

        {:else if step === 'security'}
          <p class="lead">The admin page and the <b>gospot</b> SSH account share one password.
            {passwordRequired ? 'This board still uses the factory password: set your own now.' : 'Leave it empty to keep the current password.'}</p>
          <div class="field" class:attention={passwordRequired && password === ''}>
            <label class="label" for="setup-password">New password</label>
            <div class="controls"><input id="setup-password" type="password" bind:value={password} autocomplete="new-password" maxlength="128" data-name="adminPassword" /></div>
          </div>
          <div class="field">
            <label class="label" for="setup-password2">Confirm password</label>
            <div class="controls"><input id="setup-password2" type="password" bind:value={password2} autocomplete="new-password" maxlength="128" data-name="adminPasswordConfirm" /></div>
            {#if pwError && (password !== '' || password2 !== '')}<p class="help"><span class="bad">{pwError}</span></p>{/if}
          </div>
          {#if wifi}
            <div class="field">
              <label class="label" for="setup-country">Wi-Fi country</label>
              <div class="controls">
                <select id="setup-country" bind:value={wifiCountry} data-name="wifiCountry">
                  {#each wifi.countries as cc (cc)}<option value={cc}>{cc}</option>{/each}
                </select>
              </div>
              <p class="help">The regulatory domain of the Wi-Fi adapter: the channels and power allowed where the board is.</p>
            </div>
          {/if}

        {:else if step === 'summary'}
          {#if !done}
          <p class="lead">{kind === 'first' ? 'What Apply will write. Nothing is changed until you press Apply.'
            : 'What this profile changes compared to the current settings.'}</p>
          <div aria-live="polite" data-testid="setup-plan">
            {#if planning}<p>Asking the board what will change…</p>
            {:else if planError}
              <p class="error" role="alert">{planError}</p>
              {#if stepOfError(planError) && steps.includes(stepOfError(planError)!)}
                <p><button type="button" class="secondary" onclick={() => goTo(stepOfError(planError)!)}>Go to {stepTitle(stepOfError(planError)!)}</button></p>
              {/if}
            {:else if plan}
              {@const pl = planLines(plan)}
              <dl class="summary">
                <dt>Configuration</dt><dd>{pl.keys.length ? `${pl.keys.length} setting${pl.keys.length === 1 ? '' : 's'} change` : 'nothing changes'}{pl.settings.length ? `; also ${pl.settings.join(', ')}` : ''}</dd>
                {#if doApply}<dt>Radio</dt><dd>{plan.restart ? 'the radio services restart' : 'no restart'}{plan.enable.length ? `; ${plan.enable.map(u => u.replace(/\.service$/, '')).join(' and ')} start at boot` : ''}</dd>{/if}
                {#if kind === 'first' && password !== ''}<dt>Password</dt><dd>changed (applied last)</dd>{/if}
                {#if kind === 'first' && wifi && wifiCountry !== wifi.country}<dt>Wi-Fi country</dt><dd>{wifi.country} → {wifiCountry}</dd>{/if}
              </dl>
              {#if pl.keys.length}
                <details open={pl.keys.length <= 14}>
                  <summary>Settings ({pl.keys.length})</summary>
                  <ul class="keys" data-testid="setup-plan-keys">{#each pl.keys as k (k)}<li>{k}</li>{/each}</ul>
                </details>
              {/if}
            {/if}
          </div>
          <fieldset class="profile" disabled={!!applying}>
            <legend>Profile</legend>
            {#if kind === 'first'}
              <label class="check"><input type="checkbox" bind:checked={saveProfile} data-name="saveProfile" /> Save these modes and frequency as a profile</label>
            {:else}
              <label class="check"><input type="checkbox" bind:checked={applyNow} data-name="applyNow" /> Apply it now too (restarts the radio services)</label>
            {/if}
            {#if kind === 'profile' || saveProfile}
              <label class="name">Profile name
                <input type="text" bind:value={profileName} maxlength="40" data-name="profileName" autocomplete="off"
                  oninput={() => { nameEdited = true; }} aria-invalid={!!nameError} aria-describedby="profile-name-error" />
              </label>
              {#if nameError}<p class="help" id="profile-name-error"><span class="bad">{nameError}</span></p>{/if}
            {/if}
          </fieldset>
          {/if}
          <ApplyStatus busy={applying} result={result} />
          {#if result && !result.ok && stepOfError(result.title) && steps.includes(stepOfError(result.title)!)}
            <p><button type="button" class="secondary" onclick={() => goTo(stepOfError(result!.title)!)}>Go to {stepTitle(stepOfError(result.title)!)}</button></p>
          {/if}
          {#if done}
            <div class="done" id="setup-done" tabindex="-1" role="status" data-testid="setup-done">
              <p class="title">{kind === 'first' ? (status?.configured ? 'The board is set up.' : 'Done.') : 'Done.'}</p>
              <ul>{#each done as l (l.text)}<li class:bad={!l.ok}>{l.text}</li>{/each}</ul>
              <p>
                <a href="/manage/">Admin page</a> · <a href="/manage/#configuration">Configuration</a> · <a href="/manage/#profiles">Profiles</a>
                {#if doApply} · <button type="button" class="link" onclick={checkModem}>Check modem</button>{/if}
              </p>
              {#if doApply && modemCheck && modemCheck !== 'error'}
                <p data-testid="setup-done-modem">{modemCheck.running ? `Modem ${modemCheck.state}${modemCheck.firmware ? `: ${modemCheck.firmware}` : ''}${modemCheck.tcxo ? `, TCXO ${modemCheck.tcxo}` : ''}.`
                  : 'MMDVMHost is not running yet; give it a few seconds, or see Admin > Live Logs.'}</p>
              {/if}
            </div>
          {/if}
        {/if}

        {#if stepError}<p class="error" role="alert" data-testid="setup-error">{stepError}</p>{/if}

        {#if !done}
          <div class="nav">
            <button type="button" class="secondary" onclick={back} disabled={stepIndex === 0 || !!applying} data-testid="setup-back">Back</button>
            {#if step === 'security' && !passwordRequired}
              <button type="button" class="secondary" data-testid="setup-skip-step"
                onclick={() => { password = ''; password2 = ''; void next(); }}>Skip</button>
            {/if}
            <button type="submit" class="primary" disabled={!!applying || (step === 'summary' && (planning || !!planError || !!nameError))} data-testid="setup-next">
              {#if step !== 'summary'}Next{:else if applying}{doApply ? 'Applying…' : 'Saving…'}{:else if kind === 'first'}Apply{:else}{applyNow ? 'Apply and save profile' : 'Save profile'}{/if}
            </button>
          </div>
        {/if}
      </form>
    {/if}
  </div>
</GoSpotFrame>

<style>
  .setup { max-width: 720px; margin: 0 auto; padding: 4px 4px 12px; text-align: left; color: #000000; font: 13px verdana, arial, sans-serif; }
  .intro h2 { margin: 6px 0 4px; font-size: 1.35em; }
  .intro p { margin: 4px 0; line-height: 1.45; }
  .skip { font-size: 0.95em; }
  .progress { display: flex; flex-wrap: wrap; align-items: center; gap: 4px 6px; list-style: none; margin: 12px 0 10px; padding: 0; }
  .progress li { display: flex; align-items: center; gap: 5px; padding: 3px 9px 3px 3px; border: 1px solid #b0b0b0; border-radius: 14px; background: #f2f2f2; color: #444444; font-size: 0.92em; }
  .progress .n { display: inline-grid; place-items: center; width: 20px; height: 20px; border-radius: 50%; background: #d0d0d0; color: #000000; font-weight: bold; font-size: 0.9em; }
  .progress li.done { background: #e3f9e3; border-color: #11bb11; color: #000000; }
  .progress li.done .n { background: #11bb11; color: #ffffff; }
  .progress li.current { background: #ffffff; border: 2px solid var(--ps-banners, #dd4b39); color: #000000; font-weight: bold; }
  .progress li.current .n { background: var(--ps-banners, #dd4b39); color: var(--ps-banner-text, #ffffff); }
  .step { border: 1px solid #b0b0b0; border-radius: 6px; padding: 10px 14px 12px; background: #ffffff; }
  .step h3 { margin: 0 0 6px; font-size: 1.2em; outline: none; }
  .step h3 .count { font-weight: normal; color: #555555; font-size: 0.85em; }
  .lead { margin: 0 0 10px; line-height: 1.45; }
  .field { display: grid; grid-template-columns: 190px 1fr; gap: 3px 12px; align-items: center; padding: 7px 8px; border-radius: 4px; }
  .field + .field { border-top: 1px solid #eeeeee; }
  .field .label { font-weight: bold; }
  .field .controls { display: flex; flex-wrap: wrap; gap: 6px; align-items: center; min-width: 0; }
  .field .help { grid-column: 2; margin: 0; color: #444444; font-size: 0.92em; line-height: 1.4; }
  .field.attention { background: #fff3a0; box-shadow: inset 0 0 0 2px #e0b000; }
  .field.invalid { background: #ffecec; }
  input[type=text], input[type=password], input[type=search], select { font: 13px verdana, arial, sans-serif; padding: 4px 6px; border: 1px solid #8a8a8a; border-radius: 3px; max-width: 100%; box-sizing: border-box; }
  input[type=text], input[type=password], input[type=search] { width: 240px; }
  select { max-width: 100%; }
  select.modems { width: 100%; }
  .radios { display: flex; flex-wrap: wrap; gap: 4px 14px; }
  .radios label, .check { display: inline-flex; align-items: center; gap: 5px; cursor: pointer; }
  .static { color: #333333; }
  .hint { display: inline-block; padding: 1px 6px; background: #ffd800; border: 1px solid #b38f00; border-radius: 3px; font-weight: bold; }
  details.optional { margin: 8px 0 0; border-top: 1px solid #eeeeee; padding-top: 6px; }
  details summary { cursor: pointer; font-weight: bold; padding: 4px 0; }
  fieldset { border: 1px solid #d0d0d0; border-radius: 4px; margin: 8px 0; padding: 6px 10px 10px; }
  legend { font-weight: bold; padding: 0 4px; }
  .modes { display: grid; grid-template-columns: repeat(auto-fill, minmax(170px, 1fr)); gap: 8px 12px; }
  .modes legend { grid-column: 1 / -1; }
  .profile .name { display: flex; flex-wrap: wrap; align-items: center; gap: 8px; margin-top: 8px; font-weight: bold; }
  .check-modem { margin-top: 10px; padding: 8px; border-top: 1px solid #eeeeee; }
  .check-modem p { margin: 6px 0 0; }
  .summary { display: grid; grid-template-columns: max-content 1fr; gap: 3px 10px; margin: 0 0 6px; }
  .summary dt { font-weight: bold; }
  .summary dd { margin: 0; }
  .keys { margin: 4px 0 0; padding-left: 18px; font-family: monospace; font-size: 12px; overflow-wrap: anywhere; }
  .note { background: #eef3ff; border: 1px solid #9db3e0; border-radius: 3px; padding: 5px 8px; }
  .warn { color: #6b4e00; background: #fff3a0; border: 1px solid #e0b000; border-radius: 3px; padding: 4px 8px; margin: 6px 0 0; }
  .help .warn { padding: 1px 4px; }
  .good { color: #0a6b0a; }
  .bad { color: #b00000; font-weight: bold; }
  .error { color: #000000; background: #ffe0e0; border: 2px solid #ff3333; border-radius: 3px; padding: 5px 8px; margin: 8px 0 0; }
  .done { margin-top: 10px; padding: 8px 12px; background: #e3f9e3; border: 2px solid #11bb11; border-radius: 4px; outline: none; }
  .done .title { margin: 0 0 4px; font-weight: bold; font-size: 1.1em; }
  .done ul { margin: 0 0 6px; padding-left: 18px; }
  .nav { display: flex; gap: 8px; justify-content: flex-end; margin-top: 14px; padding-top: 10px; border-top: 1px solid #eeeeee; }
  .nav .primary { margin-left: auto; }
  .nav button:first-child { margin-right: auto; }
  button { font: 13px verdana, arial, sans-serif; padding: 6px 16px; border-radius: 4px; cursor: pointer; }
  button.primary { background: var(--ps-banners, #dd4b39); color: var(--ps-banner-text, #ffffff); border: 1px solid #8b0000; font-weight: bold; min-width: 110px; }
  button.secondary { background: #f2f2f2; color: #000000; border: 1px solid #8a8a8a; }
  button.link { border: 0; background: none; padding: 0; color: #0000e0; font-size: inherit; text-decoration: none; }
  button:disabled { opacity: 0.55; cursor: not-allowed; }
  button:focus-visible, input:focus-visible, select:focus-visible, a:focus-visible, summary:focus-visible { outline: 3px solid #1a5fb4; outline-offset: 2px; }
  @media (max-width: 600px) {
    .setup { font-size: 15px; padding: 2px 0 10px; }
    .progress li .t { display: none; }
    .progress li.current .t { display: inline; }
    .step { padding: 8px 8px 10px; }
    .field { grid-template-columns: 1fr; padding: 7px 4px; }
    .field .help { grid-column: 1; }
    input[type=text], input[type=password], input[type=search], select { width: 100%; font-size: 15px; padding: 7px 8px; }
    .radios { flex-direction: column; }
    .nav { flex-wrap: wrap; }
    .nav button { flex: 1 1 auto; padding: 10px 12px; font-size: 15px; }
  }
</style>
