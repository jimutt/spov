<script lang="ts">
  // The sessions that wait for the reader, one per screen, side by side in
  // a strip that scrolls and snaps. Moving never answers.
  //
  // @decision(DL-308) @decision(DL-306)
  import { untrack } from 'svelte';
  import { SvelteMap } from 'svelte/reactivity';
  import { Settling, answerable, badge, inPlace, lastExchange, stopsAt, waitWord, waited, waits, wordsBeside } from '../lib/attention';
  import { sessionsStream } from '../lib/api/live';
  import { clock, repoLine, type Session } from '../lib/format';
  import { activated, keptList, onOtherUser } from '../lib/kept';
  import { readConversations } from '../lib/warm';
  import Icon from './Icon.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import WaitingAnswer from './WaitingAnswer.svelte';
  import { link, secondary, textButton } from './ui';

  /** How long an answered screen says so before the next comes in. */
  const NextAfter = 900;

  let sessions = $state.raw<Session[]>([]);
  let seen = $state(false);
  let failure = $state<unknown>(undefined);
  // Every session shown since the page opened, in the order of the strip.
  let order = $state.raw<string[]>([]);
  const last = new SvelteMap<string, Session>();

  let now = $state(new Date());
  $effect(() => {
    const t = setInterval(() => (now = new Date()), 30_000);
    return () => clearInterval(t);
  });

  const settling = new Settling();
  let drawn = '';
  function take(list: Session[]): void {
    const rows = inPlace(untrack(() => order), list);
    const next = answerable(rows);
    if (next !== drawn) settling.moved();
    drawn = next;
    for (const s of rows) last.set(s.id, s);
    const shown = untrack(() => order[at]);
    const was = shown !== undefined && untrack(() => waiting(shown));
    const known = new Set(untrack(() => order));
    order = [...untrack(() => order), ...rows.map((s) => s.id).filter((id) => !known.has(id))];
    sessions = list;
    seen = true;
    if (was && !rows.some((s) => s.id === shown)) wentOn(shown);
  }
  // Kept rows are drawn before anybody knows whose they are, so they go when
  // `/me` names another user, or the reader's own list lacks them.
  // @decision(DL-302)
  let heard = false;
  function forget(): void {
    if (heard) return;
    order = [];
    last.clear();
    said.clear();
    sessions = [];
    seen = false;
    drawn = '';
  }
  $effect(() => onOtherUser(forget));
  $effect(() => {
    const kept = keptList();
    if (kept) take(kept);
    const ctl = new AbortController();
    void (async () => {
      await activated();
      for await (const ev of sessionsStream({ signal: ctl.signal })) {
        const list = ev.sessions ?? [];
        if (!heard && untrack(() => order).some((id) => !list.some((s) => s.id === id))) forget();
        heard = true;
        take(list);
        failure = undefined;
      }
    })().catch((err) => {
      if (!ctl.signal.aborted) failure = err;
    });
    return () => ctl.abort();
  });

  const byId = $derived(new Map(sessions.map((s) => [s.id, s])));
  const waiting = (id: string) => {
    const s = byId.get(id);
    return s !== undefined && waits(s);
  };
  const left = $derived(order.filter(waiting).length);
  $effect(() => void badge(left, 'Waiting for you — spov'));

  let strip = $state<HTMLElement | null>(null);
  let at = $state(0);
  function onscroll(): void {
    // What a finger is over changes for as long as the strip moves.
    settling.moved();
    if (strip) at = Math.round(strip.scrollLeft / Math.max(1, strip.clientWidth));
  }
  function to(i: number): void {
    const still = window.matchMedia?.('(prefers-reduced-motion: reduce)').matches;
    strip?.scrollTo?.({ left: i * strip.clientWidth, behavior: still ? 'instant' : 'smooth' });
  }
  /** The next that waits after this one, else one before it, else the end. */
  function nextOf(i: number): number {
    const after = order.findIndex((id, k) => k > i && waiting(id));
    if (after >= 0) return after;
    const before = order.findIndex((id) => waiting(id));
    return before >= 0 && before !== i ? before : order.length;
  }

  // The one on screen went on while it was looked at: it says so for a
  // moment, then the next. One gone back to stays.
  let advance: ReturnType<typeof setTimeout> | undefined;
  function wentOn(id: string): void {
    clearTimeout(advance);
    advance = setTimeout(() => {
      if (order[at] === id && !waiting(id)) to(nextOf(at));
    }, NextAfter);
  }
  $effect(() => () => clearTimeout(advance));

  // What was said before a turn ended, for the one on screen and the one
  // after it, read again whenever it waits anew or says more.
  const said = new SvelteMap<string, { asked: string; said: string }>();
  const saying = (s: Session) => `${s.id} ${s.attention?.since} ${s.last_message?.at}`;
  const words = (s: Session) => (s.attention?.state === 'asking' ? undefined : said.get(saying(s))) ?? wordsBeside(s);
  $effect(() => {
    for (const id of order.slice(at, at + 2)) {
      const s = last.get(id);
      if (!s || s.attention?.state === 'asking') continue;
      const key = saying(s);
      if (untrack(() => said.has(key))) continue;
      void readConversations(id).then((read) => read && said.set(key, lastExchange(read)));
    }
  });

  function onkeydown(e: KeyboardEvent): void {
    if (e.altKey || e.ctrlKey || e.metaKey || (e.target as HTMLElement).matches('input, textarea, select')) return;
    if (e.key === 'ArrowRight') to(Math.min(order.length, at + 1));
    else if (e.key === 'ArrowLeft') to(Math.max(0, at - 1));
    else return;
    e.preventDefault();
  }
</script>

<svelte:window {onkeydown} />

<div class="flex items-center gap-2 border-b border-rule bg-raised px-1.5 py-1.5 lg:px-[var(--page-pad-x)]">
  <a
    href="/"
    aria-label="Back to the sessions"
    class="grid size-10 shrink-0 place-items-center rounded-ctl text-ink no-underline focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
    ><Icon name="back" class="size-5" /></a
  >
  <h1 class="m-0 flex-1 text-base font-semibold">Waiting for you</h1>
  {#if order.length}<span class="pr-3 text-md text-soft tabular-nums" role="status" data-testid="waiting-place"
      >{at < order.length ? `${at + 1} of ${order.length}` : left ? `${left} left` : 'All done'}</span
    >{/if}
</div>

{#if failure}
  <div class="p-4"><Problem error={failure} what="your sessions" /></div>
{:else if seen}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
  <div
    bind:this={strip}
    {onscroll}
    onclickcapture={settling.guard}
    class="flex min-h-0 flex-1 snap-x snap-mandatory overflow-x-auto overflow-y-hidden overscroll-x-contain [scrollbar-width:none]"
    data-testid="waiting-strip"
  >
    {#each order as id, i (id)}
      {@const s = waiting(id) ? byId.get(id)! : last.get(id)!}
      {@const a = s.attention!}
      {@const w = words(s)}
      {@const stops = stopsAt(s)}
      <article
        class="flex w-full shrink-0 snap-start snap-always flex-col"
        aria-label={s.title || s.name}
        inert={i !== at}
        data-testid="waiting-screen"
      >
        <div class="min-h-0 flex-1 overflow-y-auto px-[var(--page-pad-x)] py-5">
          <div class="mx-auto max-w-[72ch]">
            <h2 class="m-0 text-lg font-semibold [overflow-wrap:anywhere]">{s.title || s.name || s.id}</h2>
            <p class="m-0 mt-1 flex flex-wrap items-baseline gap-x-3 text-md text-soft">
              {#if waiting(id)}<StateMark mark="wait" word={waitWord(a)} /><span class="tabular-nums">{waited(a.since, now)}</span>{/if}
              <span class="truncate">{repoLine(s)}</span>
            </p>
            {#if w.asked}
              <p class="m-0 mt-5 ml-auto w-fit max-w-[80%] rounded-[4px] bg-raised px-3.5 py-2.5 text-md whitespace-pre-line text-soft [overflow-wrap:anywhere]">{w.asked}</p>
            {/if}
            {#if w.said}
              <p class="m-0 mt-5 text-read whitespace-pre-line [overflow-wrap:anywhere]">{w.said}</p>
            {/if}
            <p class="m-0 mt-5"><a class="{link} text-md" href={`/session/?id=${encodeURIComponent(id)}`}>Open the conversation</a></p>
          </div>
        </div>
        <div class="max-h-[60dvh] overflow-y-auto border-t border-rule bg-paper px-[var(--page-pad-x)] pt-3 pb-[max(0.75rem,env(safe-area-inset-bottom))]">
          <div class="mx-auto max-w-[72ch]">
            {#if waiting(id)}
              <WaitingAnswer session={s} />
              <div class="mt-3 flex items-center justify-between gap-4 text-sm text-soft">
                <span>{#if stops}Its sandbox stops at {clock(stops)}{/if}</span>
                <button type="button" class={textButton} onclick={() => to(nextOf(i))} data-testid="waiting-later">Later</button>
              </div>
            {:else}
              <p class="m-0 py-2 text-md text-soft" role="status" data-testid="waiting-went-on">It has gone on.</p>
            {/if}
          </div>
        </div>
      </article>
    {/each}
    <div class="grid w-full shrink-0 snap-start place-content-center gap-4 px-6 text-center" inert={at !== order.length} data-testid="waiting-none">
      <p class="m-0 text-base text-soft">{left === 0 ? 'Nobody waits for you.' : left === 1 ? 'One still waits for you.' : `${left} still wait for you.`}</p>
      <div class="flex justify-center gap-2">
        {#if left > 0}<button type="button" class={secondary} onclick={() => to(nextOf(order.length))}>Go back to {left === 1 ? 'it' : 'them'}</button>{/if}
        <a class={secondary} href="/">All sessions</a>
      </div>
    </div>
  </div>
{/if}
