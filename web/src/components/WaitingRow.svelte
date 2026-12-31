<script lang="ts">
  // One session that waits for the reader: what for, since when, what was
  // last said, and the answer. The title is the link, not the row, since
  // the row holds controls.
  //
  // @decision(DL-306) @decision(DL-303)
  import { flushSync } from 'svelte';
  import { stopsAt, waitWord, waited, wordsBeside } from '../lib/attention';
  import { clip, clock, repoLine, type Session } from '../lib/format';
  import { keepOpened } from '../lib/kept';
  import { about } from '../lib/warm';
  import StateMark from './StateMark.svelte';
  import WaitingAnswer from './WaitingAnswer.svelte';

  let { session, now, opened = false, onopen }: { session: Session; now: Date; opened?: boolean; onopen?: (id: string) => void } = $props();
  const a = $derived(session.attention!);
  const said = $derived(clip(wordsBeside(session).said, 280));
  const stops = $derived(stopsAt(session));

  function open(): void {
    keepOpened(session.id);
    flushSync(() => onopen?.(session.id));
  }
</script>

<div
  class="grid gap-x-5 gap-y-1.5 border-b border-rule bg-raised px-3 py-4 md:grid-cols-[140px_minmax(0,1fr)_132px]"
  data-testid="waiting-row"
  data-session={session.id}
>
  <span class="flex items-baseline justify-between gap-3 text-md md:block md:pt-0.5">
    <StateMark mark="wait" word={waitWord(a)} />
    <span class="text-sm text-soft tabular-nums md:hidden">{waited(a.since, now)}</span>
  </span>
  <div class="min-w-0">
    <p class="m-0 flex min-w-0 flex-wrap items-baseline gap-x-2.5">
      <a
        class="w-fit max-w-full truncate text-base font-semibold text-ink no-underline hover:underline focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 {opened
          ? 'vt-title'
          : ''}"
        {...about(session.id)}
        onclick={open}
        href={`/session/?id=${encodeURIComponent(session.id)}`}>{session.title || session.name || session.id}</a
      >
      <span class="truncate text-md text-soft">{repoLine(session)}</span>
    </p>
    {#if said.head}<p class="m-0 mt-1 max-w-[72ch] text-md whitespace-pre-line text-soft [overflow-wrap:anywhere]">{said.head}{said.clipped ? '…' : ''}</p>{/if}
    <div class="mt-3 max-w-[72ch]"><WaitingAnswer {session} /></div>
  </div>
  <div class="text-sm text-soft md:text-right">
    <span class="text-md text-ink tabular-nums max-md:hidden">{waited(a.since, now)}</span>
    {#if stops}<span class="block" title="Unless something happens in the session before then"
        >Sandbox stops at {clock(stops)}</span
      >{/if}
  </div>
</div>
