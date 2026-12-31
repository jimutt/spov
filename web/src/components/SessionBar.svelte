<script lang="ts">
  // The session page's bar from `lg` up, which stays in view.
  //
  // @decision(DL-299) @decision(DL-151) @decision(DL-307) @decision(DL-313)
  import type { Snippet } from 'svelte';
  import { pullRequestName, type Deliverable } from '../lib/deliverables';
  import { age, duration, listState, repoLine, type Session, type clockBar } from '../lib/format';
  import Icon from './Icon.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import { link, textButton } from './ui';

  let {
    s,
    now,
    bar,
    change,
    sessionsOpen,
    detailsOpen,
    othersWait,
    outline,
    end,
    endFailure,
    ondismiss,
    ontoggle,
    sessionsButton = $bindable(null),
    detailsButton = $bindable(null),
  }: {
    s: Session;
    now: Date;
    bar: ReturnType<typeof clockBar> | null;
    /** The job's pull request, while the details do not show it. */
    change: Deliverable | undefined;
    sessionsOpen: boolean;
    detailsOpen: boolean;
    /** How many other sessions wait for the reader. */
    othersWait: number;
    /** Undefined for a conversation too short to have one. */
    outline: { open: boolean; toggle: () => void } | undefined;
    /** End session, where this bar holds it. */
    end: Snippet | undefined;
    endFailure: unknown;
    ondismiss: () => void;
    ontoggle: (panel: 'sessions' | 'details') => void;
    sessionsButton?: HTMLElement | null;
    detailsButton?: HTMLElement | null;
  } = $props();

  const st = $derived(listState(s));
</script>

<!-- The shadow reaches a pixel up behind the page's header, so that no
     rounding of the two edges leaves a slit. -->
<div
  class="sticky top-[var(--header-h)] z-[12] flex h-[var(--bar-h)] items-center gap-4 border-b border-rule bg-paper px-2 shadow-[0_-1px_0_var(--paper)] text-md whitespace-nowrap text-soft max-lg:hidden"
  data-testid="session-bar-wide"
>
  <!-- Closed, it says how many others wait. @decision(DL-307) -->
  <button
    type="button"
    bind:this={sessionsButton}
    class="-mr-1 inline-flex h-8 min-w-8 shrink-0 cursor-pointer items-center justify-center gap-2 rounded-ctl border-0 bg-transparent px-1.5 text-md text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-expanded:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
    aria-label="Other sessions{othersWait ? `, ${othersWait} waiting for you` : ''}"
    title="{sessionsOpen ? 'Hide' : 'Show'} the other sessions (Ctrl or ⌘ and B)"
    aria-expanded={sessionsOpen}
    aria-controls="other-sessions"
    data-testid="sessions-toggle"
    onclick={() => ontoggle('sessions')}
  >
    <Icon name="panel-left" class="size-[18px]" />
    {#if othersWait && !sessionsOpen}<span class="font-medium text-gold-t">{othersWait} waiting</span>{/if}
  </button>
  <h1 class="vt-title m-0 min-w-0 truncate text-base font-semibold text-ink" title={s.title?.trim() || undefined}>
    {s.title?.trim() || s.name || s.id}
  </h1>
  <StateMark mark={st.mark} word={st.word} />
  {#if st.why}<span class="truncate">{st.why}</span>{/if}
  <span class="tabular-nums">{duration(age(s, now))}</span>
  {#if bar?.warn}<span class="font-semibold text-gold-t tabular-nums">{bar.endLabel} {bar.endValue}</span>{/if}
  {#if repoLine(s)}<span class="min-w-0 shrink-[1000] truncate font-mono max-xl:hidden">{repoLine(s)}</span>{/if}
  <span class="flex-1"></span>
  {#if change}
    <a class="{link} font-medium text-ink" href={change.url} target="_blank" rel="noreferrer noopener" data-testid="session-bar-pr"
      >{pullRequestName(change)} <Icon name="external" class="inline size-3.5" /></a
    >
  {/if}
  {#if end}
    <div class="relative [&>button]:py-1">
      {@render end()}
      {#if endFailure}
        <div
          class="absolute top-full right-0 mt-3 w-80 rounded-ctl border border-rule-2 bg-raised p-3 whitespace-normal shadow-sm"
          data-testid="end-failure"
        >
          <Problem error={endFailure} what="ending the session" />
          <button type="button" class="{textButton} mt-2" onclick={ondismiss}>Dismiss</button>
        </div>
      {/if}
    </div>
  {/if}
  {#if outline}
    <button
      type="button"
      class="grid size-8 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-pressed:bg-sunk aria-pressed:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
      aria-label="Outline"
      title={outline.open ? 'Back to the conversation' : 'Outline of the conversation'}
      aria-pressed={outline.open}
      data-testid="outline-toggle"
      onclick={outline.toggle}
    >
      <Icon name="outline" class="size-[18px]" />
    </button>
  {/if}
  <button
    type="button"
    bind:this={detailsButton}
    class="grid size-8 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-expanded:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
    aria-label="Session details"
    title="{detailsOpen ? 'Hide' : 'Show'} the details (Ctrl or ⌘ and .)"
    aria-expanded={detailsOpen}
    aria-controls="session-details"
    data-testid="details-toggle"
    onclick={() => ontoggle('details')}
  >
    <Icon name="panel-right" class="size-[18px]" />
  </button>
</div>
