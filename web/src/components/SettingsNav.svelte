<script lang="ts">
  // The navigation between the settings pages: a column beside the page
  // from lg, one row of the same items above it below lg. The
  // organisation's group waits for /me, so it never shows for a member.
  // It reads /me through `probe`: the page itself says when it cannot be
  // read.
  //
  // @decision(DL-219)
  import { tick } from 'svelte';
  import { probe } from '../lib/api/client';
  import { settingsGroups } from '../lib/settingsnav';

  let { current }: { current: string } = $props();

  let me = $state<{ admin: boolean; local?: boolean } | undefined>(undefined);
  let row = $state<HTMLElement | undefined>(undefined);

  $effect(() => {
    const ctl = new AbortController();
    void (async () => {
      const { data, response } = await probe.GET('/api/v1/me', { signal: ctl.signal });
      if (ctl.signal.aborted || !response.ok || !data) return;
      me = { admin: data.admin, local: data.local };
    })().catch(() => {});
    return () => ctl.abort();
  });

  const groups = $derived(settingsGroups(me));

  // Below lg the row scrolls sideways: bring the current item into view
  // by moving the row alone, never the page. Again once /me has drawn
  // the organisation's items, where an admin page's item is.
  $effect(() => {
    void groups;
    const nav = row;
    if (!nav) return;
    void tick().then(() => {
      const here = nav.querySelector<HTMLElement>('[aria-current="page"]');
      if (!here || nav.scrollWidth <= nav.clientWidth) return;
      nav.scrollLeft = here.offsetLeft - nav.offsetLeft - 16;
    });
  });
</script>

<nav
  bind:this={row}
  aria-label="Settings"
  data-testid="settings-nav"
  class="mb-6 flex gap-1.5 overflow-x-auto [scrollbar-width:none] lg:sticky lg:top-[calc(var(--header-h)+var(--main-pad-y))] lg:mb-0 lg:block lg:overflow-visible"
>
  {#each groups as { group, pages } (group)}
    <!-- A group of its own for a screen reader at every width; its label
         is drawn from lg. -->
    <div role="group" aria-labelledby="settings-group-{group}" class="flex shrink-0 gap-1.5 lg:mt-5 lg:block lg:first:mt-0">
      <p id="settings-group-{group}" class="mb-1.5 hidden px-3 text-sm font-semibold text-faint lg:block">
        {group}{#if group === 'Organisation'}<span
            class="ml-1.5 rounded-sm border border-rule-2 px-1 text-xs font-normal">admin</span
          >{/if}
      </p>
      {#each pages as p (p.id)}
        <a
          href={p.href}
          aria-current={p.id === current ? 'page' : undefined}
          class="block shrink-0 rounded-ctl px-3 py-1.5 text-md whitespace-nowrap no-underline max-lg:border max-lg:border-rule focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 {p.id ===
          current
            ? 'bg-sunk font-semibold text-ink lg:shadow-[inset_2px_0_0_var(--olive)]'
            : 'text-soft hover:bg-sunk hover:text-ink'}">{p.label}</a
        >
      {/each}
    </div>
  {/each}
</nav>
