<script lang="ts">
  // A state as a shape, a colour and a word, so it never rests on colour
  // alone. Sessions, jobs and gates all draw through this; `format.ts`
  // decides which mark a state gets. While a state holds the
  // mark is still; when it changes, the mark and the word redraw once.
  //
  // @decision(DL-056) @decision(DL-309)
  import { Grow, Small, Travel, moving, roll } from '../lib/motion';
  import type { Mark } from '../lib/format';

  let {
    mark,
    word,
    class: klass = '',
  }: { mark: Mark; word: string; class?: string } = $props();

  const ink: Record<Mark, string> = {
    run: 'text-olive-b',
    done: 'text-olive-b',
    part: 'text-gold-t',
    wait: 'text-gold-t',
    fail: 'text-rust',
    stop: 'text-stone',
  };
  const gone = (_: Element) => moving(Small, (t) => `transform:scale(${t})`);
  // The ring opens from the middle of the dot.
  const hollow = (_: Element) => moving(Travel, (t) => `border-width:${4 - 2 * t}px`);
  // The stroke is drawn, once the dot has mostly gone.
  const drawn = (_: Element) => moving(Travel, (t) => `stroke-dasharray:12;stroke-dashoffset:${12 * (1 - t)}`, 80);
  const turned = (_: Element) => moving(Grow, (t) => `transform:rotate(${45 * t}deg) scale(${0.3 + 0.7 * t})`);
</script>

<!-- Every mark in a box of one size, so the words of a list line up. -->
<span class="inline-flex items-center gap-1.5 whitespace-nowrap {ink[mark]} {klass}" data-mark={mark}>
  <span class="grid size-3 shrink-0 place-items-center *:[grid-area:1/1]" aria-hidden="true">
    {#if mark === 'run'}
      <span class="size-2 rounded-full bg-olive" data-dot in:gone out:gone></span>
    {:else if mark === 'wait'}
      <span class="size-2 rounded-full border-2 border-gold" in:hollow></span>
    {:else if mark === 'stop'}
      <span class="size-2 rounded-full border-2 border-stone" in:hollow></span>
    {:else if mark === 'fail'}
      <span class="size-[7px] rotate-45 rounded-[1px] bg-rust" in:turned></span>
    {:else}
      <svg class="size-3 {mark === 'part' ? 'text-gold' : 'text-olive'}" viewBox="0 0 12 12" fill="none" stroke="currentColor" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round" in:drawn>
        <path d="M2.2 6.4l2.6 2.5 5-5.8" />
      </svg>
    {/if}
  </span>
  <span class="grid *:[grid-area:1/1]">
    {#key word}<span in:roll out:roll={{ out: true }}>{word}</span>{/key}
  </span>
</span>
