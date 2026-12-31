<script lang="ts">
  // The conversation from further away: one row for each thing the reader
  // asked, with what came of it.
  //
  // @decision(DL-313)
  import { clock } from '../lib/format';
  import { fileNames, gist, took, type Turn } from '../lib/turns';

  let {
    turns,
    now,
    here,
    morph,
    onopen,
  }: {
    turns: Turn[];
    now: Date;
    /** The turn the reader was at. */
    here: string;
    /** The one whose message becomes its row. */
    morph: string;
    onopen: (key: string) => void;
  } = $props();
</script>

<ol class="m-0 max-w-[var(--log-w)] list-none border-t border-rule p-0" aria-label="Outline of the conversation" data-testid="outline">
  {#each turns as t (t.key)}
    <li>
      <button
        type="button"
        class="grid w-full cursor-pointer scroll-mt-[calc(var(--stick-top)+1rem)] grid-cols-[3.25rem_minmax(0,1fr)] gap-x-3 border-0 border-b border-rule bg-transparent px-1.5 py-3.5 text-left hover:bg-sunk active:bg-sunk focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
        aria-current={t.key === here ? 'true' : undefined}
        onclick={() => onopen(t.key)}
        data-outline={t.key}
      >
        <span class="pt-0.5 text-sm text-soft tabular-nums">{clock(new Date(t.from).toISOString())}</span>
        <span class="min-w-0">
          <span
            class="line-clamp-3 w-fit max-w-full text-base font-semibold text-ink [overflow-wrap:anywhere]"
            style:view-transition-name={morph === t.key ? 'turn' : undefined}>{t.ask || 'A message without words'}</span
          >
          {#if t.answer}<span class="mt-1 line-clamp-2 text-md text-soft [overflow-wrap:anywhere]">{gist(t.answer)}</span>{/if}
          <span class="mt-1 flex flex-wrap gap-x-3 text-sm text-faint tabular-nums">
            {#if t.to === undefined}<span class="text-olive-b">Working for {took(now.getTime() - t.from)}</span>
            {:else}<span class={t.failed ? 'text-rust' : ''}>{t.failed ? 'Failed after ' : t.cut ? 'Cut off after ' : ''}{took(t.to - t.from)}</span>{/if}
            {#if t.calls}<span>{t.calls} {t.calls === 1 ? 'tool call' : 'tool calls'}</span>{/if}
            {#if t.files.length}<span class="min-w-0 truncate font-mono text-xs leading-[1.7]" title={t.files.join('\n')}>{fileNames(t.files)}</span>{/if}
          </span>
        </span>
      </button>
    </li>
  {/each}
</ol>
