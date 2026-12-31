<script lang="ts">
  // The session page's bar below `lg`: the way back, the title, the state
  // and the buttons for everything else.
  //
  // @decision(DL-106) @decision(DL-151) @decision(DL-307) @decision(DL-313)
  import { age, duration, listState, repoLine, sessionHeadline, type Session } from '../lib/format';
  import { isPlainClick } from '../lib/subagentview';
  import { goBack, type NavigationLike } from '../lib/wayback';
  import Icon from './Icon.svelte';
  import StateMark from './StateMark.svelte';

  let {
    s,
    now,
    outline,
    sheet,
    onsheet,
    details,
    ondetails,
    detailsButton = $bindable(null),
  }: {
    s: Session;
    now: Date;
    /** Undefined for a conversation too short to have one. */
    outline: { open: boolean; toggle: () => void } | undefined;
    /** Whether the other sessions are open over the page. */
    sheet: boolean;
    onsheet: () => void;
    /** Whether the details are. */
    details: boolean;
    ondetails: () => void;
    detailsButton?: HTMLElement | null;
  } = $props();

  const st = $derived(listState(s));
  const lead = $derived(sessionHeadline(s));

  // Back to the list as it was left, when the tab came from it.
  // @decision(DL-303)
  function back(ev: MouseEvent): void {
    if (!isPlainClick(ev)) return;
    if (goBack((window as Window & { navigation?: NavigationLike }).navigation)) ev.preventDefault();
  }
</script>

<div
  class="sticky top-0 z-10 -mx-[var(--page-pad-x)] -mt-[var(--main-pad-y)] mb-4 flex items-center gap-1 border-b border-rule bg-raised px-1.5 py-1.5 lg:hidden"
  data-testid="session-bar"
>
  <a
    href="/"
    onclick={back}
    aria-label="Back to the sessions"
    class="grid size-10 shrink-0 place-items-center rounded-ctl text-ink no-underline focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
  >
    <Icon name="back" class="size-5" />
  </a>
  <!-- The title is the way to the other sessions. @decision(DL-307) -->
  <button
    type="button"
    class="min-w-0 flex-1 cursor-pointer rounded-ctl border-0 bg-transparent px-1 py-0.5 text-left text-ink active:bg-sunk focus-visible:outline-2 focus-visible:outline-olive"
    aria-haspopup="dialog"
    aria-expanded={sheet}
    data-testid="sessions-sheet-open"
    onclick={onsheet}
  >
    <!-- The title leads when there is one, and the repository joins
         the line below it. @decision(DL-151) -->
    <span class="vt-title block m-0 w-fit max-w-full truncate text-base leading-tight font-semibold" title={lead.kind === 'title' ? lead.title : undefined}>
      {#if lead.kind === 'title'}{lead.title}{:else if lead.kind === 'repo'}<span class="font-normal text-soft"
          >{lead.repo.owner}</span
        >{lead.repo.name}{#if lead.repo.more > 0}<span class="ml-1.5 text-sm font-normal text-soft">+{lead.repo.more}</span
          >{/if}{:else}{lead.name}{/if}
    </span>
    <!-- Under a title the repository stands in for the name, which
         is in the details, and gives way before the reason does.
         @decision(DL-151) -->
    <span class="flex min-w-0 items-center gap-x-2 overflow-hidden text-sm whitespace-nowrap text-soft">
      <StateMark mark={st.mark} word={st.word} />
      {#if st.why}<span class="min-w-0 truncate">{st.why}</span>
      {:else}<span class="tabular-nums">{duration(age(s, now))}</span>{/if}
      {#if lead.kind === 'title'}{#if repoLine(s)}<span class="min-w-0 shrink-[1000] truncate">{repoLine(s)}</span>{/if}
      {:else if lead.kind === 'repo'}<span class="min-w-0 truncate">{s.name || s.id}</span>{/if}
    </span>
  </button>
  {#if outline}
    <button
      type="button"
      class="grid size-10 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-ink transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-pressed:bg-sunk aria-pressed:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
      aria-label="Outline"
      title={outline.open ? 'Back to the conversation' : 'Outline of the conversation'}
      aria-pressed={outline.open}
      data-testid="outline-toggle-phone"
      onclick={outline.toggle}
    >
      <Icon name="outline" class="size-5" />
    </button>
  {/if}
  <button
    type="button"
    bind:this={detailsButton}
    class="grid size-10 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
    aria-label="Session details"
    aria-expanded={details}
    aria-controls="session-details"
    data-testid="session-details-open"
    onclick={ondetails}
  >
    <Icon name="info" class="size-5" />
  </button>
</div>
