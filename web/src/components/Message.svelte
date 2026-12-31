<script lang="ts">
  // One message of the transcript: a person's, the agent's, or spov's own.
  //
  // @decision(DL-058) @decision(DL-057) @decision(DL-059)
  import type { Snippet } from 'svelte';
  import type { Arrivals } from '../lib/arrivals';
  import { shown, type SentImages } from '../lib/attachments';
  import { clock, sentence, speaker } from '../lib/format';
  import { unroll } from '../lib/motion';
  import { WaitingNoteDelay, queuedNote } from '../lib/steer';
  import { stopNote, type MessageEntry } from '../lib/timeline';
  import type { TranscriptView } from '../lib/transcriptview';
  import After from './After.svelte';
  import Attachments from './Attachments.svelte';
  import SkillChips from './SkillChips.svelte';
  import { row, textButton } from './ui';

  let {
    ref,
    key,
    entry,
    last,
    view,
    arrivals,
    markdown,
    morphing,
    images,
    held,
    cancelling,
    oncancel,
  }: {
    ref: string;
    /** Its block's stable key. */
    key: string;
    entry: MessageEntry;
    /** Whether it stands at the end, where what is new rises into place. */
    last: boolean;
    view: TranscriptView;
    arrivals: Arrivals;
    markdown: Snippet<[string, string]>;
    /** Whether it is on its way to or from its row in the outline. */
    morphing: boolean;
    images: (id: string | undefined) => ReturnType<SentImages['get']>;
    /** Takes it back, while it is held until the sandbox runs. */
    held: (() => void) | undefined;
    cancelling: boolean;
    /** Cancels it while it is queued; undefined when that is too late. */
    oncancel: ((id: string) => void) | undefined;
  } = $props();

  const synthetic = $derived(entry.role === 'synthetic');
  const mine = $derived(entry.role === 'user');
  // Only a SYNTHETIC's text is read as the stop marker, or a human typing
  // it or the agent quoting it would end a run that never ended.
  // @decision(DL-058) @decision(DL-048)
  const stopped = $derived(synthetic ? stopNote(entry.text) : null);
  // A person's files, and whether there are words to put in a bubble at
  // all. @decision(DL-206)
  const files = $derived(mine ? shown(entry.attachments, images(entry.id ?? entry.imageKey)) : null);
  const bare = $derived(mine && entry.text.trim() === '' && !entry.skills?.length);
</script>

<!-- Who spoke is the layout: yours on the right, the agent's
     plain, spov's tagged and quieter, never mistaken for the
     agent's. Who and when sit under it, shown on hover, focus
     or tap; a tap is a pointer's stand-in for hover, and the
     text stays in the document for a screen reader.
     @decision(DL-058) @decision(DL-057) -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div
  use:arrivals.arriving={{ key, last, words: entry.role === 'assistant' }}
  data-turn={mine ? key : undefined}
  tabindex={mine ? -1 : undefined}
  class="group {row} mb-5 flex outline-none scroll-mt-[calc(var(--stick-top)+1rem)] flex-col {mine ? 'items-end' : 'items-start'}"
  data-testid="message"
  onclick={() => view.toggleDetails(key)}
>
  <!-- A message on its way is the same bubble, faded; it comes
       into full view as the transcript records it, keyed as
       one element. @decision(DL-059) -->
  <div
    use:arrivals.landing={key}
    style:view-transition-name={mine && morphing ? 'turn' : undefined}
    class="min-w-0 transition-opacity duration-500 ease-out motion-reduce:transition-none {mine
      ? bare
        ? 'max-w-[85%]'
        : 'max-w-[85%] rounded-ctl bg-raised px-3.5 py-2.5'
      : 'w-full'} {entry.pending
      ? 'opacity-55'
      : 'opacity-100'}"
    title={entry.pending || undefined}
  >
    {#if synthetic}
      <span class="mb-0.5 block text-xs font-medium tracking-wide text-faint" data-testid="spov-tag">spov</span>
    {/if}
    {#if stopped}
      <!-- The marker's text must not be reworded to read better
           — the supervisor matches on it. An unparseable payload
           falls through to the raw line rather than being
           hidden. @decision(DL-058) @decision(DL-048) -->
      <p class="m-0 text-md text-soft">{sentence(stopped)}</p>
    {:else if !bare}
      {@render markdown(entry.text, synthetic ? 'text-md text-soft' : 'text-read')}
    {/if}
    <!-- @decision(DL-212) -->
    {#if mine && entry.skills?.length}
      <SkillChips {ref} message={entry.pending ? undefined : entry.id} skills={entry.skills} />
    {/if}
    {#if entry.pending && !held}
      <!-- An accepted message the recorder hasn't stored yet
           stays on screen rather than vanishing on answer — a
           recorder that attached late (DL-017) stores nothing.
           Said to a screen reader only; the fade says it to the
           eye. @decision(DL-059) -->
      <span class="sr-only" data-testid="echo-note">{entry.pending}</span>
    {/if}
    <!-- A message held in the browser while a starting sandbox
         boots, or a queued message waiting below the log until the
         agent reads it. @decision(DL-019) @decision(DL-048) @decision(DL-229) -->
    {#if held}
      <span class="mt-1 flex flex-wrap items-center gap-x-3 text-sm text-faint" data-testid="message-starting-wait">
        Waiting for sandbox
        <button
          type="button"
          class={textButton}
          data-testid="message-starting-cancel"
          onclick={(e) => {
            e.stopPropagation();
            held();
          }}>Cancel</button
        >
      </span>
    {:else if entry.status === 'queued' && entry.id}
      {@const id = entry.id}
      <!-- Only once it has waited a moment: most are read at
           once, and a line that comes and goes moves the page.
           @decision(DL-301) -->
      <After ms={WaitingNoteDelay}>
      <span class="flex flex-wrap items-center gap-x-3 pt-1 text-sm text-faint" data-testid="message-queued" in:unroll|global>
        {#if cancelling}
          Cancelling…
        {:else}
          {queuedNote(entry.delivery)}
          {#if oncancel}
            <button type="button" class={textButton} data-testid="message-cancel" onclick={() => oncancel(id)}
              >Cancel</button
            >
          {/if}
        {/if}
      </span>
      </After>
    {:else if entry.status === 'cancelled'}
      <span class="mt-1 block text-sm text-faint" data-testid="message-cancelled">Cancelled before the agent read it.</span>
    {:else if entry.status === 'unprocessed'}
      <span class="mt-1 block text-sm text-gold-t" data-testid="message-unprocessed"
        >Not processed: the run ended before the agent read it.</span
      >
    {/if}
  </div>
  {#if files}
    <div class="max-w-[85%] transition-opacity duration-500 motion-reduce:transition-none {entry.pending ? 'opacity-55' : 'opacity-100'}">
      <Attachments images={files.images} chips={files.chips} end />
    </div>
  {/if}
  <div class={view.detailsClass(key)} data-testid="message-details">
    {speaker(entry.role)}{#if entry.at}{' · '}{clock(new Date(entry.at).toISOString())}{/if}
  </div>
</div>
