<script lang="ts">
  // The routed credentials page: the section, told whether the caller
  // may manage the organisation's.
  //
  // @decision(DL-219) @decision(DL-077) @decision(DL-118)
  import { api, unwrap } from '../lib/api/client';
  import { resource } from '../lib/resource.svelte';
  import Problem from './Problem.svelte';
  import RoutedCredentials from './RoutedCredentials.svelte';

  const me = resource(async (signal) => unwrap(await api.GET('/api/v1/me', { signal })));
</script>

{#if me.error}
  <div class="mb-5"><Problem error={me.error} what="your account" /></div>
{/if}
<RoutedCredentials admin={me.data?.admin ?? false} />
