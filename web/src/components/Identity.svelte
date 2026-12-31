<script lang="ts">
  // The signed-in address in the header. It uses `probe`, not `api`:
  // every page carries this, so a 401 here would redirect the landing
  // page before it could render its signed-out state.
  //
  // @decision(DL-055) @decision(DL-056)
  import { probe } from '../lib/api/client';
  import { clearKept, keepMe, keptMe } from '../lib/kept';

  let email = $state<string | null>(null);
  // Known from the page before, so that it does not come and go with each
  // page. In an effect: Astro renders the other pages' header without it.
  // @decision(DL-302)
  $effect(() => {
    const kept = keptMe();
    email ??= kept?.email ?? kept?.user_id ?? null;
  });

  $effect(() => {
    const ctl = new AbortController();
    void (async () => {
      const { data, response } = await probe.GET('/api/v1/me', { signal: ctl.signal });
      if (ctl.signal.aborted) return;
      if (response.status === 401) {
        clearKept();
        email = null;
      }
      if (!response.ok) return;
      if (data) keepMe(data);
      email = data?.email ?? data?.user_id ?? null;
    })().catch(() => {
      // The header is decoration; a page that failed to load says so
      // itself.
    });
    return () => ctl.abort();
  });
</script>

{#if email}
  <span class="text-md text-soft">{email}</span>
{/if}
