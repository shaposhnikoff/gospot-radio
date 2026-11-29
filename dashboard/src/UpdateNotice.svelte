<script lang="ts">
  // "Update available: <version>" in the page headers when the GoSpot apt
  // repository has a newer gospot or gospot-radio (panel/updatecheck.go);
  // nothing otherwise. The link opens the Update page (admin login as usual).
  import { type UpdateInfo, updateVersion } from './classic';

  let { update, href }: { update?: UpdateInfo | null; href: string } = $props();
  const version = $derived(updateVersion(update));
</script>

{#if version}
  <p class="update-notice"><a {href} data-testid="update-notice" title="A newer GoSpot package is in the GoSpot apt repository: open the Update page">Update available: {version}</a></p>
{/if}

<style>
  .update-notice { margin: 4px 8px 0; text-align: right; font-size: 11px; }
  .update-notice a { display: inline-block; padding: 2px 8px; border-radius: 9px; background: #ffd75e; color: #000000 !important; font-weight: bold; text-decoration: none; text-shadow: none; }
  .update-notice a:hover, .update-notice a:focus-visible { background: #ffe89a; text-decoration: underline; }
  @media screen and (max-width: 829px) {
    .update-notice { text-align: center; font-size: 13px; }
  }
</style>
