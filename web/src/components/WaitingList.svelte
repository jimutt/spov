<script lang="ts">
  // The sessions that wait for the reader, answered where they stand.
  // Rows keep their places once drawn, and a press that comes just after
  // anything in the list moved is not taken.
  //
  // @decision(DL-306)
  import { join, travel } from '../lib/motion';
  import { Settling, answerable } from '../lib/attention';
  import type { Session } from '../lib/format';
  import { link } from './ui';
  import WaitingRow from './WaitingRow.svelte';

  let { waiting, now, opened, onopen }: { waiting: Session[]; now: Date; opened?: string; onopen: (id: string) => void } = $props();

  const settling = new Settling();
  let drawn: string | undefined;
  $effect.pre(() => {
    const next = answerable(waiting);
    if (drawn !== undefined && next !== drawn) settling.moved();
    drawn = next;
  });
  // A row that grew moved the ones below it, and so does anything that
  // comes or goes above the list, which changes the height of the page's
  // own column.
  let rows = $state<HTMLElement | null>(null);
  $effect(() => {
    if (!rows || typeof ResizeObserver === 'undefined') return;
    const watch = new ResizeObserver(() => settling.moved());
    watch.observe(rows);
    watch.observe(rows.closest('main') ?? document.body);
    return () => watch.disconnect();
  });
</script>

<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
<section class="mb-9" aria-labelledby="waiting-title" data-testid="waiting" onclickcapture={settling.guard}>
  <div class="flex items-baseline justify-between gap-4 pb-2.5">
    <h2 id="waiting-title" class="m-0 text-base font-semibold">
      Waiting for you <span class="ml-1 font-normal text-gold-t tabular-nums">{waiting.length}</span>
    </h2>
    <!-- @decision(DL-308) -->
    {#if waiting.length > 1}<a class="{link} text-md" href="/waiting/" data-testid="waiting-through">Go through them</a>{/if}
  </div>
  <ul bind:this={rows} class="m-0 list-none border-t border-rule p-0">
    {#each waiting as session (session.id)}
      <!-- @decision(DL-309) -->
      <li animate:travel in:join>
        <WaitingRow {session} {now} opened={session.id === opened} {onopen} />
      </li>
    {/each}
  </ul>
</section>
