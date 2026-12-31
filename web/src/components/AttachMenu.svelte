<script lang="ts">
  // The composer's "+", which grows into its own menu: one bordered
  // outline that is a 32 px circle when shut and a speech bubble when
  // open, the button its stem. Nothing in the toolbar moves or is covered.
  //
  // @decision(DL-207) @decision(DL-278)
  import { cubicOut } from 'svelte/easing';
  import { Tween, prefersReducedMotion } from 'svelte/motion';
  import Icon from './Icon.svelte';

  let { open = $bindable(false), onimage }: { open?: boolean; onimage: () => void } = $props();

  // How far open it is, from the circle (0) to the bubble (1).
  const t = Tween.of(() => (open ? 1 : 0), { duration: () => (prefersReducedMotion.current ? 0 : 220), easing: cubicOut });

  const Plus = 32; // the circle, and the toolbar row's height
  // How far the open stem passes the circle: as much on the left as on the
  // right, where the model chip is, so the cross stays in its middle.
  const Swell = 3;
  const Stem = Plus + Swell;
  const Drop = 2; // how far it passes the circle below
  const Foot = 35; // the bubble's lower edge, short of the model chip
  const Width = 104;
  const Height = 71;
  const Lift = 3; // how far the cross rises towards the choices

  // One closed outline in a box whose foot is at y = Height: the stem,
  // the inner curve where it meets the bubble, and the bubble.
  function outline(t: number): string {
    const y = (up: number) => Height - up;
    const mix = (shut: number, open: number) => shut + (open - shut) * t;
    const left = mix(0.5, 0.5 - Swell);
    const stem = mix(Plus - 0.5, Stem - 0.5);
    const right = mix(Plus - 0.5, Width - 0.5);
    const top = y(mix(Plus - 0.5, Height - 0.5));
    const base = y(mix(0.5, 0.5 - Drop));
    const r = (stem - left) / 2;
    // Clears the toolbar row early, so it hardly passes over the chip.
    const foot = y(16 + (Foot - 16) * Math.min(1, t * 1.6));
    const extra = right - stem;
    const inner = Math.min(16, extra / 2);
    // The bubble's right corners share its height while it is low.
    const lower = Math.min(r, extra - inner, (foot - top) / 2);
    const upper = Math.min(r, foot - top - lower);
    return [
      `M${left} ${base - r}V${top + r}A${r} ${r} 0 0 1 ${left + r} ${top}`,
      `H${right - upper}A${upper} ${upper} 0 0 1 ${right} ${top + upper}`,
      `V${foot - lower}A${lower} ${lower} 0 0 1 ${right - lower} ${foot}`,
      `H${stem + inner}A${inner} ${inner} 0 0 0 ${stem} ${foot + inner}`,
      `V${base - r}A${r} ${r} 0 0 1 ${left} ${base - r}Z`,
    ].join('');
  }

  let root = $state<HTMLElement | null>(null);
  let plus = $state<HTMLButtonElement | null>(null);
  let menu = $state<HTMLElement | null>(null);

  // A press takes no focus from the message box. @decision(DL-117)
  const keepFocus = (event: Event) => event.preventDefault();

  // Focus inside the menu goes back to the "+" before the menu is inert.
  function close() {
    if (menu?.contains(document.activeElement)) plus?.focus();
    open = false;
  }

  function choose(act: () => void) {
    close();
    act();
  }

  // The menu closes on Escape, a press outside it, or a choice.
  $effect(() => {
    if (!open) return;
    const away = (e: PointerEvent) => {
      if (e.target instanceof Node && !root?.contains(e.target)) close();
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    window.addEventListener('pointerdown', away);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('pointerdown', away);
      window.removeEventListener('keydown', key);
    };
  });
</script>

<span class="relative block size-8 shrink-0" bind:this={root}>
  <svg
    class="pointer-events-none absolute bottom-0 left-0 z-20 overflow-visible stroke-rule-2 {t.current > 0 ? 'fill-raised' : 'fill-none'}"
    style="filter: drop-shadow(0 2px 3px rgb(0 0 0 / {0.14 * t.current}))"
    width={Width}
    height={Height}
    aria-hidden="true"><path d={outline(t.current)} /></svg
  >
  <button
    type="button"
    bind:this={plus}
    class="relative z-20 grid size-8 cursor-pointer place-items-center rounded-full border-0 bg-transparent p-0 text-soft transition-[scale] duration-[var(--t-press)] active:scale-[0.97] after:absolute after:-inset-x-1.5 after:-bottom-1.5 after:content-[''] hover:text-ink focus-visible:outline-2 focus-visible:outline-olive {open
      ? 'after:top-0'
      : 'after:-top-1.5'}"
    aria-label="Attach"
    aria-expanded={open}
    aria-controls="composer-attach-menu"
    data-testid="composer-attach"
    onmousedown={keepFocus}
    onclick={() => (open ? close() : (open = true))}
    ><span class="grid" style="transform: translateY({-Lift * t.current}px) rotate({45 * t.current}deg)"><Icon name="plus" class="size-4" /></span></button
  >
  <span
    id="composer-attach-menu"
    bind:this={menu}
    role="group"
    aria-label="Attach"
    inert={!open}
    class="absolute z-20 block p-[3px]"
    style="left: {-Swell}px; bottom: {Foot}px; width: {Width + Swell}px; opacity: {Math.max(0, t.current * 2 - 1)}; transform: translateY({(1 - t.current) * (Height - Plus)}px); visibility: {t.current > 0 ? 'visible' : 'hidden'}"
    data-testid="composer-attach-menu"
  >
    <button
      type="button"
      class="relative flex h-[30px] w-full cursor-pointer items-center gap-2 rounded-full border-0 bg-transparent px-2 text-left text-md whitespace-nowrap text-ink after:absolute after:-inset-x-[3px] after:-top-[11px] after:-bottom-[3px] after:content-[''] hover:bg-sunk focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-olive"
      data-testid="composer-attach-image"
      onmousedown={keepFocus}
      onclick={() => choose(onimage)}><Icon name="image" class="size-4 shrink-0 text-soft" /> Image</button
    >
  </span>
</span>
