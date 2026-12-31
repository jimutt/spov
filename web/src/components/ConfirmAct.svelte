<script lang="ts">
  // A destructive control that acts only on a second press. The first
  // press grows the button into its question, over what is around it, and
  // "Keep it" takes focus so a stray Enter or Space backs out. The caller owns the request and its failure, since
  // a refused act re-reads the page and may unmount this.
  //
  // @decision(DL-057) @decision(DL-056) @decision(DL-311)
  import { tick } from 'svelte';
  import { cubicOut } from 'svelte/easing';
  import { Tween } from 'svelte/motion';
  import { SettleMs } from '../lib/attention';
  import { Grow, Small, ms } from '../lib/motion';
  import { danger, dangerConfirm, primary, secondary } from './ui';

  // `tone` is "safe" for an act that costs money but destroys nothing,
  // such as Resume, which is drawn as a primary button and backs out
  // with `no`. @decision(DL-090)
  // `disabled` keeps the control from being opened or confirmed while
  // its caller is busy, and `name` is the buttons' accessible name when
  // the label alone is ambiguous. @decision(DL-142)
  let {
    label,
    question,
    yes,
    run,
    testid,
    tone = 'danger',
    no = 'Keep it',
    disabled = false,
    name = undefined,
    onask = undefined,
  }: {
    label: string;
    question: string;
    yes: string;
    run: () => Promise<void>;
    testid: string;
    tone?: 'danger' | 'safe';
    no?: string;
    disabled?: boolean;
    name?: string;
    /** Called as the question opens. */
    onask?: () => void;
  } = $props();

  let asking = $state(false);
  let pending = $state(false);
  let keep = $state<HTMLButtonElement | undefined>(undefined);
  let opener = $state<HTMLButtonElement | undefined>(undefined);

  // How far open it is, from the button (0) to the question (1), and the
  // two boxes it goes between, in the window.
  const t = Tween.of(() => (asking ? 1 : 0), { duration: () => ms(asking ? Grow : Small), easing: cubicOut });
  interface Box {
    left: number;
    top: number;
    width: number;
    height: number;
  }
  const none: Box = { left: 0, top: 0, width: 0, height: 0 };
  let from = $state<Box>(none);
  let to = $state<Box>(none);
  let layer = $state<HTMLElement | undefined>(undefined);
  let panel = $state<HTMLElement | undefined>(undefined);
  const box = $derived({
    left: from.left + (to.left - from.left) * t.current,
    top: from.top + (to.top - from.top) * t.current,
    width: from.width + (to.width - from.width) * t.current,
    height: from.height + (to.height - from.height) * t.current,
  });
  const shown = $derived(asking || t.current > 0);
  const Edge = 8;
  const Widest = 280;

  // From the button to the side that has room: right and down, else left
  // and up, never past the window.
  function place(): void {
    if (!opener) return;
    const r = opener.getBoundingClientRect();
    set((v) => (from = v), from, { left: r.left, top: r.top, width: r.width, height: r.height });
    const width = Math.min(Math.max(Widest, r.width), window.innerWidth - 2 * Edge);
    const height = (panel?.offsetHeight ?? r.height) + 2;
    const left = r.left + width <= window.innerWidth - Edge ? r.left : Math.max(Edge, r.right - width);
    const top = r.top + height <= window.innerHeight - Edge ? r.top : Math.max(Edge, r.bottom - height);
    set((v) => (to = v), to, { left, top, width, height });
  }
  function set(write: (v: Box) => void, now: Box, next: Box): void {
    if (now.left !== next.left || now.top !== next.top || now.width !== next.width || now.height !== next.height) write(next);
  }
  // Over its button for as long as it is open, whatever moves that: a
  // scroll, the window, a line that appears above it.
  $effect(() => {
    if (!shown) return;
    let frame = requestAnimationFrame(function follow() {
      place();
      frame = requestAnimationFrame(follow);
    });
    return () => cancelAnimationFrame(frame);
  });
  // The top layer, so that no box around it clips it, where there is one.
  const topLayer = typeof HTMLElement !== 'undefined' && typeof HTMLElement.prototype.showPopover === 'function';
  $effect(() => {
    if (shown && topLayer) layer?.showPopover();
  });

  let openedAt = 0;
  async function ask() {
    if (disabled) return;
    place();
    asking = true;
    openedAt = performance.now();
    onask?.();
    await tick();
    place();
    keep?.focus({ preventScroll: true });
  }
  // A pointer's second press belongs to the first: a double click, or two
  // quick taps, never confirm.
  function press(e: MouseEvent): void {
    if (e.detail > 1 || (e.detail === 1 && performance.now() - openedAt < SettleMs)) return;
    void confirm();
  }

  async function back() {
    asking = false;
    await tick();
    opener?.focus({ preventScroll: true });
  }

  async function confirm() {
    if (pending || disabled) return;
    pending = true;
    try {
      await run();
    } finally {
      pending = false;
      asking = false;
      // The disabled buttons dropped focus. If the act left this
      // control on the page, focus returns to it; if not, `opener` is
      // unbound and nothing happens.
      await tick();
      opener?.focus({ preventScroll: true });
    }
  }

  // On both buttons rather than the group, which is not interactive;
  // focus is on one of them while the question is open.
  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && !pending) {
      e.preventDefault();
      void back();
    }
  }
</script>

<!-- The button keeps its place while the question lies over it. -->
<button
  type="button"
  data-testid={testid}
  class="{tone === 'safe' ? secondary : danger} {asking ? 'invisible' : ''}"
  {disabled}
  aria-label={name}
  aria-hidden={asking ? 'true' : undefined}
  bind:this={opener}
  onclick={ask}>{label}</button
>
{#if shown}
  <!-- svelte-ignore a11y_no_static_element_interactions -->
  <div
    bind:this={layer}
    popover={topLayer ? 'manual' : undefined}
    class="fixed inset-auto z-40 m-0 overflow-clip border border-rule-2 bg-raised p-0 text-ink"
    onmousedown={(e) => {
      // A press beside the buttons, the second of a double click too,
      // leaves the focus where Escape and Enter are heard.
      if (!(e.target as Element).closest('button')) e.preventDefault();
    }}
    style="left:{box.left}px;top:{box.top}px;width:{box.width}px;height:{box.height}px;border-radius:{4 + 8 * t.current}px;box-shadow:0 3px 8px rgb(0 0 0 / {0.13 * t.current})"
  >
    <span
      class="absolute -top-px -left-px grid place-items-center text-md leading-tight font-medium whitespace-nowrap {tone === 'safe' ? 'text-ink' : 'text-rust'}"
      style="width:{from.width}px;height:{from.height}px;opacity:{Math.max(0, 1 - t.current * 2.5)}"
      aria-hidden="true">{label}</span
    >
    <div
      bind:this={panel}
      role="group"
      aria-label={label}
      inert={!asking}
      class="absolute top-0 left-0 p-3 whitespace-normal"
      style="width:{to.width - 2}px;opacity:{Math.max(0, t.current * 1.8 - 0.8)}"
      data-testid={asking ? `${testid}-ask` : undefined}
    >
      <p class="m-0 mb-2.5 text-sm text-soft">{question}</p>
      <div class="flex flex-wrap gap-2">
        <button
          type="button"
          data-testid={asking ? `${testid}-yes` : undefined}
          class={tone === 'safe' ? primary : dangerConfirm}
          disabled={pending || disabled}
          aria-label={name}
          onkeydown={onKeydown}
          onclick={press}>{pending ? 'Working…' : yes}</button
        >
        <button
          type="button"
          data-testid={asking ? `${testid}-keep` : undefined}
          class={secondary}
          disabled={pending}
          bind:this={keep}
          onkeydown={onKeydown}
          onclick={back}>{no}</button
        >
      </div>
    </div>
  </div>
{/if}
