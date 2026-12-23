<script lang="ts">
  // The composer's "+", which grows into its own menu: one bordered
  // surface that is a 32 px circle when shut and a pill holding the
  // choices beside the button when open. The chip after it gives way.
  //
  // @decision(DL-207)
  import Icon from './Icon.svelte';

  let { open = $bindable(false), onimage }: { open?: boolean; onimage: () => void } = $props();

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

<span
  bind:this={root}
  class="flex h-8 shrink-0 items-center rounded-full border border-rule-2 transition-colors duration-200 motion-reduce:transition-none {open ? 'bg-raised' : 'bg-transparent'}"
>
  <button
    type="button"
    bind:this={plus}
    class="relative grid size-[30px] shrink-0 cursor-pointer place-items-center rounded-full border-0 bg-transparent p-0 text-soft after:absolute after:content-[''] hover:text-ink focus-visible:outline-2 focus-visible:outline-olive {open ? 'after:-inset-y-[7px] after:inset-x-0' : 'after:-inset-[7px]'}"
    aria-label="Attach"
    aria-expanded={open}
    aria-controls="composer-attach-menu"
    data-testid="composer-attach"
    onmousedown={keepFocus}
    onclick={() => (open ? close() : (open = true))}
    ><Icon name="plus" class="size-4 transition-transform duration-200 ease-out motion-reduce:transition-none {open ? 'rotate-45' : ''}" /></button
  >
  <span
    id="composer-attach-menu"
    bind:this={menu}
    role="group"
    aria-label="Attach"
    inert={!open}
    class="grid transition-[grid-template-columns,opacity] duration-200 ease-out motion-reduce:transition-none {open ? 'grid-cols-[1fr] opacity-100' : 'grid-cols-[0fr] opacity-0'}"
    data-testid="composer-attach-menu"
  >
    <!-- Clipped sideways only, so a choice's tap area may be taller than
         the pill. -->
    <span class="flex min-w-0 items-center overflow-x-clip">
      <span class="h-4 w-px shrink-0 bg-rule-2"></span>
      <button
        type="button"
        class="relative mx-0.5 flex h-[26px] cursor-pointer items-center gap-1.5 rounded-full border-0 bg-transparent px-2.5 text-sm whitespace-nowrap text-ink after:absolute after:-inset-y-[9px] after:inset-x-0 after:content-[''] hover:bg-sunk focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-olive"
        data-testid="composer-attach-image"
        onmousedown={keepFocus}
        onclick={() => choose(onimage)}><Icon name="image" class="size-4 shrink-0 text-soft" /> Image</button
      >
    </span>
  </span>
</span>
