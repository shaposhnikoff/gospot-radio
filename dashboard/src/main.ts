import { mount } from 'svelte';
import { unmount } from 'svelte';
import { shouldOpenSetup, skipKey } from './setup';
const settings = /^\/manage(?:\/|$)/.test(location.pathname);
if (settings) {
  // /manage/ with no section is the classic /admin/ page; other sections are
  // still the native workspace pages until they are ported.
  const target = document.getElementById('app')!;
  const pages = {
    admin: () => import('./ClassicDashboard.svelte'), logs: () => import('./LiveLogs.svelte'),
    power: () => import('./Power.svelte'), update: () => import('./Update.svelte'),
    expert: () => import('./Expert.svelte'),
    configuration: () => import('./Configure.svelte'),
    profiles: () => import('./Profiles.svelte'),
    backup: () => import('./BackupRestore.svelte'),
    wifi: () => import('./Wifi.svelte'),
    calibration: () => import('./Calibration.svelte'),
    brandmeister: () => import('./BrandMeister.svelte'),
    setup: () => import('./Setup.svelte'),
    workspace: () => import('./AdminWorkspace.svelte'),
  };
  const page = (): keyof typeof pages => {
    const h = location.hash.replace(/^#/, '');
    if (h === 'expert' || h.startsWith('expert-')) return 'expert';
    // #wifi and #wifi-conf: Wifi.svelte follows the hash itself.
    if (h === 'wifi-conf') return 'wifi';
    if (h === 'calibration-debug') return 'calibration';
    if (h === 'setup-profile') return 'setup';
    // #logs-<id>: LiveLogs.svelte follows the hash itself.
    if (h.startsWith('logs-')) return 'logs';
    return h === '' ? 'admin' : h in pages && h !== 'workspace' ? h as keyof typeof pages : 'workspace';
  };
  let shown: string | null = null;
  let app: ReturnType<typeof mount> | null = null;
  let generation = 0;
  // Quick Setup (WIZ-01): the admin page opens the wizard while the board is
  // not set up, unless this browser chose "Skip, I'll use Configuration".
  const openSetup = async (): Promise<boolean> => {
    let skipped = false;
    try { skipped = localStorage.getItem(skipKey) === '1'; } catch { skipped = false; }
    if (skipped) return false;
    const r = await fetch('/manage/api/setup', { cache: 'no-store' }).catch(() => null);
    const status = r && r.ok ? await r.json().catch(() => null) : null;
    if (!shouldOpenSetup(status, skipped) || page() !== 'admin') return false;
    location.replace('#setup');
    return true;
  };
  const route = async () => {
    const next = page();
    if (next === 'admin' && shown !== 'admin' && await openSetup()) return;
    if (shown === next && next !== 'expert' && next !== 'calibration' && next !== 'setup') return;
    // Only the latest navigation may mount: earlier imports can resolve later.
    const mine = ++generation;
    shown = next;
    const component = (await pages[next]()).default;
    if (mine !== generation) return;
    const props = next === 'admin' ? { admin: true } : next === 'expert' ? { page: location.hash.replace(/^#expert-?/, '') }
      : next === 'calibration' ? { debug: location.hash === '#calibration-debug' }
      : next === 'setup' ? { kind: location.hash === '#setup-profile' ? 'profile' : 'first' } : {};
    if (app) void unmount(app);
    target.replaceChildren();
    app = mount(component as never, { target, props });
  };
  window.addEventListener('hashchange', () => void route());
  void route();
} else if (location.pathname === '/kiosk') {
  // Wall-screen view of incoming calls (operator listener only).
  mount((await import('./Kiosk.svelte')).default, {target: document.getElementById('app')!});
} else if (location.hash === '#console') {
  // Catalog of every classic function; the classic dashboard is the default view.
  mount((await import('./App.svelte')).default, {target: document.getElementById('app')!});
} else {
  mount((await import('./ClassicDashboard.svelte')).default, {target: document.getElementById('app')!});
}
