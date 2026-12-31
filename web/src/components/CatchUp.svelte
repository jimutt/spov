<script lang="ts">
  // What the log holds since the reader left, counted.
  //
  // @decision(DL-312)
  import type { LogEvent } from '../lib/api/live';
  import { waited } from '../lib/attention';
  import { clock } from '../lib/format';
  import { fileNames, tally } from '../lib/turns';
  import Icon from './Icon.svelte';
  import { textButton } from './ui';

  let {
    since,
    left,
    now,
    state,
    onread,
    onclose,
  }: {
    since: LogEvent[];
    /** When the reader left, in ms. */
    left: number;
    now: Date;
    /** What is the case now. */
    state: 'starts' | 'asks' | 'works' | 'waits' | 'over';
    /** Go to where they left, when there is such a place. */
    onread?: () => void;
    onclose: () => void;
  } = $props();
  const did = $derived(tally(since));
  const at = $derived(new Date(left).toISOString());
  const words = { starts: 'The sandbox is starting', asks: 'It asks you something', works: 'Working', waits: 'Your turn', over: 'The session has ended' };
</script>

<section class="mt-6 max-w-[var(--log-w)] rounded-ctl border border-rule-2 bg-raised px-4 py-3" aria-label="Since you left" data-testid="catch-up">
  <div class="flex items-start justify-between gap-3">
    <h2 class="m-0 text-base font-semibold">
      Since you left at {clock(at)} <span class="ml-1.5 text-md font-normal text-soft tabular-nums">{waited(at, now)} ago</span>
    </h2>
    <button
      type="button"
      class="-mt-1 -mr-2 grid size-8 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-soft hover:text-ink focus-visible:outline-2 focus-visible:outline-olive"
      aria-label="Close"
      onclick={onclose}><Icon name="cross" class="size-4" /></button
    >
  </div>
  <dl class="m-0 mt-1.5 grid grid-cols-[max-content_minmax(0,1fr)] gap-x-5 gap-y-1 text-md">
    {#if did.files.length}
      <dt class="text-soft">Changed</dt>
      <dd class="m-0 font-mono text-sm leading-[1.6] [overflow-wrap:anywhere]" title={did.files.join('\n')}>{fileNames(did.files, 5)}</dd>
    {/if}
    {#if did.commands}<dt class="text-soft">Ran</dt><dd class="m-0">{did.commands} {did.commands === 1 ? 'command' : 'commands'}</dd>{/if}
    {#if did.messages}<dt class="text-soft">Wrote</dt><dd class="m-0">{did.messages} {did.messages === 1 ? 'message' : 'messages'}</dd>{/if}
    <dt class="text-soft">Now</dt>
    <dd class="m-0 flex min-w-0 gap-2">
      <span class={state === 'asks' || state === 'waits' ? 'text-gold-t' : ''}>{words[state]}</span>
      {#if state === 'works' && did.doing}<span class="min-w-0 truncate font-mono text-sm leading-[1.6] text-soft">{did.doing}</span>{/if}
    </dd>
  </dl>
  {#if onread}<button type="button" class="{textButton} mt-2.5" onclick={onread} data-testid="catch-up-read">Read from where you left</button>{/if}
</section>
