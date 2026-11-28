<script lang="ts">
  // A modal dialog in the Profiles style (native <dialog>: focus stays
  // inside, Escape closes it, the page behind is inert).
  import type { Snippet } from 'svelte';

  let { open, title, onclose, children, actions, testid, wide = false }: {
    open: boolean; title: string; onclose: () => void; children: Snippet; actions?: Snippet;
    testid?: string; wide?: boolean;
  } = $props();
  const id = $props.id();
  let dialog: HTMLDialogElement | undefined = $state();

  $effect(() => {
    if (!dialog) return;
    if (open && !dialog.open) dialog.showModal();
    else if (!open && dialog.open) dialog.close();
  });
</script>

<dialog bind:this={dialog} class="sheet" class:wide aria-labelledby={id + '-title'}
  onclose={() => { if (open) onclose(); }}>
  <div class="head">
    <h2 id={id + '-title'}>{title}</h2>
    <button type="button" class="x" aria-label="Close" onclick={onclose}>×</button>
  </div>
  <div class="body" data-testid={testid}>{@render children()}</div>
  {#if actions}<div class="actions">{@render actions()}</div>{/if}
</dialog>

<style>
  .sheet {
    width: min(560px, calc(100vw - 32px)); max-height: calc(100vh - 48px); box-sizing: border-box;
    padding: 0; border: 1px solid var(--pf-line, #e4e1dc); border-radius: 14px; background: var(--pf-card, #fff);
    color: var(--pf-ink, #1d1b19); box-shadow: 0 24px 60px rgba(0, 0, 0, .25);
    font: 14px/1.45 system-ui, -apple-system, "Segoe UI", Roboto, Helvetica, Arial, sans-serif; text-align: left;
  }
  .sheet.wide { width: min(760px, calc(100vw - 32px)); }
  .sheet[open] { display: flex; flex-direction: column; }
  .sheet::backdrop { background: rgba(20, 18, 16, .45); }
  .head { display: flex; align-items: center; gap: 12px; padding: 18px 20px 6px; }
  h2 { flex: 1; margin: 0; font-size: 18px; font-weight: 650; color: inherit; text-align: left; text-shadow: none; }
  .x { width: 32px; height: 32px; border: 0; border-radius: 8px; background: transparent; font-size: 22px; line-height: 1; color: #6b6661; }
  .x:hover { background: #f1efec; }
  .body { padding: 6px 20px 8px; overflow: auto; }
  .actions { display: flex; flex-wrap: wrap; justify-content: flex-end; gap: 10px; padding: 12px 20px 18px; border-top: 1px solid var(--pf-line, #e4e1dc); }
  .sheet :global(button:focus-visible), .sheet :global(a:focus-visible), .sheet :global(input:focus-visible) {
    outline: 3px solid var(--pf-focus, #2f6fdb); outline-offset: 2px;
  }
</style>
