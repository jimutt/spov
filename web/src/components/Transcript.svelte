<script lang="ts">
  // The drawn part of a conversation, block by block.
  //
  // @decision(DL-058) @decision(DL-070) @decision(DL-057)
  import { tick, untrack } from 'svelte';
  import type { SvelteSet } from 'svelte/reactivity';
  import type { Arrivals } from '../lib/arrivals';
  import type { askStates } from '../lib/asks';
  import type { SentImages } from '../lib/attachments';
  import { clock, sentence } from '../lib/format';
  import {
    compactionFailure,
    compactionLabel,
    dividerLabel,
    dividerTimes,
    noteText,
    seamText,
    timeDividers,
    trimBlankLines,
    type Block,
    type Timelines,
  } from '../lib/timeline';
  import { earlierLabel } from '../lib/transcriptwindow';
  import type { TranscriptView } from '../lib/transcriptview';
  import { glide } from '../lib/motion';
  import { WorkingDelay, type showsWorking } from '../lib/steer';
  import After from './After.svelte';
  import AskCard from './AskCard.svelte';
  import EventRun from './EventRun.svelte';
  import InjectedMessage from './InjectedMessage.svelte';
  import Message from './Message.svelte';
  import SubagentCard from './SubagentCard.svelte';
  import SubagentPrompt from './SubagentPrompt.svelte';
  import Working from './Working.svelte';
  import { row, secondary } from './ui';

  let {
    ref,
    view,
    blocks,
    hidden,
    onearlier,
    left,
    now,
    arrivals,
    morph,
    jobSession,
    working,
    open,
    asks,
    held,
    cancelling,
    oncancel,
    images,
    kids,
    askingIn,
    href,
    onview,
    onjump,
    oninplace,
  }: {
    ref: string;
    view: TranscriptView;
    blocks: Block[];
    /** How many blocks above these are not drawn. */
    hidden: number;
    onearlier: (ev: MouseEvent) => void;
    /** The first block from after the reader left, and when that was. */
    left: { key: string; at: number } | undefined;
    now: Date;
    arrivals: Arrivals;
    /** The message on its way to or from its row in the outline. */
    morph: string;
    /** Whether this is a job's session, which spov writes into. @decision(DL-180) */
    jobSession: boolean;
    /** Whether it shows that the agent works. @decision(DL-317) */
    working: ReturnType<typeof showsWorking>;
    /** Whether the session can still be answered and cancelled in. */
    open: boolean;
    asks: ReturnType<typeof askStates>;
    /** The message held until the sandbox runs. @decision(DL-229) */
    held: { key: string; cancel: () => void } | undefined;
    cancelling: SvelteSet<string>;
    oncancel: (id: string) => void;
    images: (id: string | undefined) => ReturnType<SentImages['get']>;
    kids: Timelines['children'];
    askingIn: (scope: string[]) => string[];
    href: (id: string) => string;
    onview: (ev: MouseEvent, id: string) => void;
    /** Scrolls to an ask. */
    onjump: (id: string) => void;
    oninplace: (opening: boolean) => void;
  } = $props();

  // Over the drawn window, so its first block has its quiet time.
  // @decision(DL-058) @decision(DL-070)
  const dividers = $derived(timeDividers(blocks, now));
  const sessionDividerTimes = $derived(dividerTimes(blocks, now));

  // The dots glide to their new place when what is above them changed.
  // @decision(DL-318)
  let dots = $state<HTMLElement | null>(null);
  let gliding: Animation | undefined;
  $effect.pre(() => {
    void blocks;
    const top = untrack(() => dots?.getBoundingClientRect().top);
    if (top === undefined) return;
    void tick().then(() => {
      gliding?.cancel();
      gliding = dots ? glide(dots, top) : undefined;
    });
  });
</script>

<!-- Words an agent wrote, in the transcript and in a subagent's card:
     the one place either is drawn. Blank lines at either end of plain
     text are dropped, since pre-wrap would draw them as an empty band.
     @decision(DL-058) @decision(DL-112) -->
{#snippet markdown(text: string, klass: string)}
  {#if view.markdown(text)}
    <!-- The HTML is sanitised (lib/markdown.ts) — one of two places
         on the page where Svelte's escaping is deliberately bypassed.
         @decision(DL-063) -->
    <!-- eslint-disable-next-line svelte/no-at-html-tags -->
    <div class="md-body md-message {klass}">{@html view.markdown(text)}</div>
  {:else}
    <p class="m-0 whitespace-pre-wrap {klass}">{trimBlankLines(text)}</p>
  {/if}
{/snippet}

{#if hidden > 0}
  <div class="{row} mb-6">
    <button type="button" class={secondary} onclick={onearlier} data-testid="transcript-earlier">
      {earlierLabel(hidden)}
    </button>
  </div>
{/if}
{#each blocks as block, at (block.key)}
  {@const entry = { key: block.key, last: at >= blocks.length - 2 }}
  <!-- @decision(DL-312) -->
  {#if block.key === left?.key}
    <div class="{row} my-6 flex scroll-mt-[calc(var(--stick-top)+1rem)] items-center gap-3 text-sm font-medium text-olive-b outline-none" tabindex="-1" data-testid="left-here">
      <span class="h-px flex-1 bg-olive" aria-hidden="true"></span>
      <span>You left here at {clock(new Date(left.at).toISOString())}</span>
      <span class="h-px flex-1 bg-olive" aria-hidden="true"></span>
    </div>
  {/if}
  <!-- A quiet time before the first entry and after a pause.
       @decision(DL-058) -->
  {#if dividers.has(block.key)}
    <div class="{row} my-6 flex items-center gap-3 text-xs text-faint tabular-nums" data-testid="time-divider">
      <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
      <span>{dividers.get(block.key)}</span>
      <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
    </div>
  {/if}
  {#if block.kind === 'message' && block.entry.role === 'prompt'}
    <!-- What the parent agent asked this subagent: in its view
         only. @decision(DL-111) @decision(DL-113) -->
    <div class="{row} mb-5"><SubagentPrompt text={block.entry.text} /></div>
  {:else if block.kind === 'message' && block.entry.role === 'synthetic' && (!jobSession || block.entry.injected)}
    <!-- Context OpenCode or a plugin added, never spov's words.
         In a job's session only what the server names as
         injected is; spov's own stays tagged.
         @decision(DL-173) @decision(DL-180) -->
    <InjectedMessage entry={block.entry} {markdown} class="{row} mb-5" />
  {:else if block.kind === 'message'}
    <Message
      {ref}
      key={block.key}
      entry={block.entry}
      last={at >= blocks.length - 2}
      {view}
      {arrivals}
      {markdown}
      morphing={morph === block.key}
      {images}
      held={held?.key === block.entry.key ? held.cancel : undefined}
      cancelling={block.entry.id !== undefined && cancelling.has(block.entry.id)}
      oncancel={open ? oncancel : undefined}
    />
  {:else if block.kind === 'divider'}
    {@const dividerAt = sessionDividerTimes.get(block.key)}
    <!-- A normal turn in the session's life (a resume): a quiet
         rule with a short label, like a time divider; its whole
         sentence on hover, focus or a tap. @decision(DL-227) -->
    <div class="group relative {row} my-6" data-testid="session-divider">
      <button
        type="button"
        class="flex w-full cursor-pointer items-center gap-3 border-0 bg-transparent p-0 text-xs text-faint tabular-nums focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
        aria-expanded={view.revealed.has(block.key)}
        onclick={() => view.toggleDetails(block.key)}
      >
        <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
        <span
          >{dividerLabel(block.entry)}{#if dividerAt}{' · '}{dividerAt}{/if}</span
        >
        <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
      </button>
      <!-- Over what follows rather than holding a line of its own,
           so the folded divider is one rule tall. -->
      <p
        class="{view.detailsClass(block.key)} pointer-events-none absolute inset-x-0 top-full z-10 m-0 bg-paper py-1 text-center"
        data-testid="session-divider-text"
      >
        {sentence(seamText(block.entry))}.
      </p>
    </div>
  {:else if block.kind === 'compaction'}
    {#if block.entry.compaction.status === 'completed'}
      <!-- Where the context was compacted: a quiet rule with a
           label, its summary as plain text behind a disclosure
           in the flow. @decision(DL-262) -->
      <details class="group/compaction {row} my-6" data-testid="compaction">
        <summary
          class="flex cursor-pointer list-none items-center gap-3 text-xs text-faint tabular-nums focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 [&::-webkit-details-marker]:hidden"
        >
          <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
          <span
            >{compactionLabel(block.entry.compaction)}{#if block.entry.at}{' · '}{clock(new Date(block.entry.at).toISOString())}{/if}</span
          >
          <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
        </summary>
        {#if block.entry.text.trim()}
          <p class="m-0 mt-3 rounded-ctl bg-sunk px-3 py-2 text-sm whitespace-pre-wrap text-soft" data-testid="compaction-summary">{block.entry.text.trim()}</p>
        {/if}
      </details>
    {:else}
      <!-- A compaction that failed says so, as OpenCode's own line
           rather than spov's. @decision(DL-262) -->
      <div class="{row} mb-5" data-testid="compaction-failed">
        <p class="m-0 min-w-0 text-md text-gold-t">{compactionFailure(block.entry.compaction)}</p>
      </div>
    {/if}
  {:else if block.kind === 'seam'}
    <!-- Where the recorder was not listening. Drawn across the
         column rather than folded into a run, so an incomplete
         transcript is never mistaken for a quiet one. A broken
         rule for a broken record. @decision(DL-058) @decision(DL-057) -->
    <div use:arrivals.arriving={entry} class="{row} mt-1 mb-6">
      <p class="m-0 min-w-0 border-y border-dashed border-rust py-1.5 text-md text-rust">
        {#if block.entry.at}<span class="mr-2 tabular-nums">{clock(new Date(block.entry.at).toISOString())}</span>{/if}{seamText(
          block.entry,
        )}
      </p>
    </div>
  {:else if block.kind === 'ask'}
    <!-- Where the agent asked, beside the call it holds up.
         @decision(DL-020) -->
    <div class="{row} mb-5" data-testid="ask" data-ask-id={block.entry.ask.id}>
      <AskCard
        {ref}
        ask={block.entry.ask}
        from={block.entry.from}
        askState={asks.get(block.entry.ask.id) ?? { status: 'pending' }}
        {open}
      />
    </div>
  {:else if block.kind === 'note'}
    <!-- What spov did with the job: one of spov's quiet lines, like
         the stop marker, not a rule across the column.
         @decision(DL-058) -->
    <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
    <div class="group {row} mb-5" onclick={() => view.toggleDetails(block.key)}>
      <span class="mb-0.5 block text-xs font-medium tracking-wide text-faint">spov</span>
      <p class="m-0 min-w-0 text-md text-soft">{sentence(noteText(block.entry))}</p>
      {#if block.entry.at}
        <div class={view.detailsClass(block.key)}>spov · {clock(new Date(block.entry.at).toISOString())}</div>
      {/if}
    </div>
  {:else if block.kind === 'subagent'}
    <!-- A subagent: one card at the call that started it, its child
         opened inline. @decision(DL-112) -->
    <div use:arrivals.arriving={entry} class="{row} -mt-1.5 mb-5">
      <SubagentCard
        entry={block.entry}
        {kids}
        {askingIn}
        {onjump}
        {markdown}
        {href}
        {onview}
        {oninplace}
      />
    </div>
  {:else}
    {@const showAll = view.expanded.has(block.key)}
    <!-- Machine output, so mono, one line each. A folded run is its
         summary alone; a tool call is one line however many events
         OpenCode sent about it. @decision(DL-057) @decision(DL-058) -->
    <div use:arrivals.arriving={entry} class="{row} -mt-1.5 mb-5">
      <!-- @decision(DL-168) -->
      <EventRun
        events={block.events}
        open={showAll}
        live={working === 'now' && block === blocks[blocks.length - 1]}
        ontoggle={() => view.toggleRun(block.key)}
        {oninplace}
      />
    </div>
  {/if}
{/each}

<!-- At once under a person's message or a tool call; after the agent's own words only if
     it goes on, so it never flashes as a turn ends. @decision(DL-317) -->
{#if working === 'now'}
  <div class="{row} mb-5 flex h-6 items-center" bind:this={dots}><Working /></div>
{:else if working === 'soon'}
  {#key blocks[blocks.length - 1]?.key}
    <After ms={WorkingDelay}><div class="{row} mb-5 flex h-6 items-center" bind:this={dots}><Working /></div></After>
  {/key}
{/if}
