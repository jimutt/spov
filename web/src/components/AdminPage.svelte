<script lang="ts">
  // One of the organisation's settings pages. Only an admin on a server
  // with an organisation gets the section; anyone else is told in one
  // line, and the section's own reads are never made for them.
  //
  // @decision(DL-219) @decision(DL-062) @decision(DL-129) @decision(DL-142)
  import { api, unwrap } from '../lib/api/client';
  import { resource } from '../lib/resource.svelte';
  import { mayOrganise } from '../lib/settingsnav';
  import Allowlist from './Allowlist.svelte';
  import OrgSettings from './OrgSettings.svelte';
  import Problem from './Problem.svelte';
  import ServiceAccounts from './ServiceAccounts.svelte';

  let { page }: { page: 'organisation' | 'people' | 'service-accounts' } = $props();

  const me = resource(async (signal) => unwrap(await api.GET('/api/v1/me', { signal })));
</script>

{#if me.error}
  <Problem error={me.error} what="your account" />
{:else if !me.loaded}
  <!-- @decision(DL-232) -->
  <p class="m-0 text-soft">Loading…</p>
{:else if me.data && !mayOrganise(me.data)}
  <p class="m-0 text-soft" data-testid="admin-page-refused">
    {me.data.local ? 'A local server has no organisation settings.' : 'Only an admin can see this page.'}
  </p>
{:else if me.data}
  {#if page === 'organisation'}
    <OrgSettings />
  {:else if page === 'people'}
    <Allowlist />
  {:else}
    <ServiceAccounts />
  {/if}
{/if}
