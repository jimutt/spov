<script lang="ts">
  // The Credentials settings page: OpenCode sign-in and stored forge/provider
  // credentials mounted together so a sign-in change refreshes the target
  // picker's `provided_by` notes.
  //
  // @decision(DL-219) @decision(DL-015) @decision(DL-228)
  import Credentials from './Credentials.svelte';
  import OpenCodeConnect from './OpenCodeConnect.svelte';

  let refreshKey = $state(0);
</script>

<section class="mb-12"><OpenCodeConnect onChanged={() => refreshKey++} /></section>
<section class="mb-12"><Credentials {refreshKey} /></section>
