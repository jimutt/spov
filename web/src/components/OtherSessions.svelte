<script lang="ts">
  // The other sessions beside a session's page: a panel at the left edge
  // from `lg`, a sheet from below under it. It draws what the tab kept and
  // holds the sessions stream only while the tab is looked at, and below
  // `lg` only while the sheet is open.
  //
  // @decision(DL-307) @decision(DL-302)
  import { sessionsStream } from '../lib/api/live';
  import type { Session } from '../lib/format';
  import { activated, keepList, keptList, onOtherUser } from '../lib/kept';
  import { PanelRows, othersWaiting, refreshed } from '../lib/othersessions';
  import { Grow, dim, fromBelow } from '../lib/motion';
  import { lockScroll } from '../lib/scrolllock';
  import SessionNav from './SessionNav.svelte';
  import { secondarySmall } from './ui';

  interface Props {
    /** The session being looked at. */
    here: string | undefined;
    now: Date;
    wide: boolean;
    /** Whether the panel shows. */
    open: boolean;
    /** Whether the sheet shows. */
    sheet: boolean;
    onclose: () => void;
    /** How many others wait for the reader. */
    waiting?: number;
  }
  let { here, now, wide, open, sheet, onclose, waiting = $bindable(0) }: Props = $props();

  let sessions = $state.raw<Session[]>(keptList() ?? []);
  let behind = $state(false);
  // Nothing kept for one user is shown to the next. @decision(DL-302)
  let heard = false;
  $effect(() =>
    onOtherUser(() => {
      if (!heard) sessions = [];
    }),
  );
  $effect(() => {
    waiting = othersWaiting(sessions, here);
  });

  let looking = $state(typeof document === 'undefined' || document.visibilityState !== 'hidden');
  $effect(() => {
    const on = () => (looking = document.visibilityState !== 'hidden');
    document.addEventListener('visibilitychange', on);
    return () => document.removeEventListener('visibilitychange', on);
  });
  const streaming = $derived(looking && (wide || sheet));
  $effect(() => {
    if (!streaming) return;
    const ctl = new AbortController();
    void (async () => {
      await activated();
      if (ctl.signal.aborted) return;
      for await (const ev of sessionsStream({ signal: ctl.signal }, PanelRows)) {
        heard = true;
        sessions = ev.sessions ?? [];
        behind = false;
        // The list's own page keeps more of them.
        keepList(refreshed(sessions, keptList() ?? []));
      }
    })().catch(() => {
      if (!ctl.signal.aborted) behind = true;
    });
    return () => ctl.abort();
  });

  let closer = $state<HTMLElement | null>(null);
  let box = $state<HTMLElement | null>(null);
  $effect(() => {
    if (!sheet || wide) return;
    const back = document.activeElement as HTMLElement | null;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onclose();
      if (e.key !== 'Tab' || !box) return;
      // Tab goes round within the sheet.
      const stops = box.querySelectorAll<HTMLElement>('a[href], button');
      const [first, last] = [stops[0], stops[stops.length - 1]];
      const on = document.activeElement;
      if (!box.contains(on) || on === (e.shiftKey ? first : last)) {
        e.preventDefault();
        (e.shiftKey ? last : first).focus();
      }
    };
    window.addEventListener('keydown', onKey);
    const release = lockScroll();
    const frame = requestAnimationFrame(() => closer?.focus({ preventScroll: true }));
    return () => {
      window.removeEventListener('keydown', onKey);
      release();
      cancelAnimationFrame(frame);
      back?.focus({ preventScroll: true });
    };
  });
</script>

{#if wide}
  <nav
    id="other-sessions"
    class="other-sessions fixed top-[var(--stick-top)] bottom-0 left-0 z-[11] w-[var(--side-w)] overflow-y-auto border-r border-rule bg-paper p-3 motion-safe:transition-[translate,visibility] motion-safe:duration-[var(--t-grow)] motion-safe:ease-[var(--ease-settle)] {open
      ? ''
      : 'invisible -translate-x-full'}"
    aria-label="Other sessions"
  >
    <SessionNav {sessions} {here} {now} {behind} />
  </nav>
{:else if sheet}
  <button type="button" class="fixed inset-0 z-30 cursor-default border-0 bg-black/35 p-0" tabindex="-1" aria-label="Close" onclick={onclose} transition:dim></button>
  <div
    in:fromBelow
    out:fromBelow={{ duration: Grow }}
    bind:this={box}
    class="fixed inset-x-0 bottom-0 z-30 max-h-[82dvh] overflow-y-auto overscroll-contain rounded-t-[14px] border-t border-rule-2 bg-paper px-4 pb-6"
    role="dialog"
    aria-modal="true"
    aria-label="Other sessions"
    data-testid="sessions-sheet"
  >
    <div class="sticky top-0 z-10 -mx-4 mb-3 flex items-center justify-between border-b border-rule bg-paper px-4 py-2.5">
      <span class="text-base font-semibold">Sessions</span>
      <button type="button" bind:this={closer} class={secondarySmall} onclick={onclose}>Close</button>
    </div>
    <SessionNav {sessions} {here} {now} {behind} />
  </div>
{/if}
