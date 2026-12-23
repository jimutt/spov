<script lang="ts">
  // The composer's "+", which grows into its own menu: one bordered
  // surface that is a 32 px circle when shut and holds the choices above
  // the button when open. Nothing around it moves.
  //
  // @decision(DL-207)
  import Icon from '/workspace/spov/web/src/components/Icon.svelte';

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

<span class="relative block size-8 shrink-0" bind:this={root}>
  <span
    class="absolute bottom-0 left-0 z-20 flex flex-col-reverse rounded-2xl border border-rule-2 bg-raised transition-[width,box-shadow] duration-200 ease-out motion-reduce:transition-none {open
      ? 'w-36 shadow-md'
      : 'w-8 dark:bg-paper'}"
  >
    <button
      type="button"
      bind:this={plus}
      class="relative grid size-[30px] shrink-0 cursor-pointer place-items-center rounded-full border-0 bg-transparent p-0 text-soft after:absolute after:content-[''] hover:text-ink focus-visible:outline-2 focus-visible:outline-olive {open
        ? 'after:inset-0'
        : 'after:-inset-[7px]'}"
      aria-label="Attach"
      aria-expanded={open}
      aria-controls="composer-attach-menu"
      data-testid="composer-attach"
      onmousedown={keepFocus}
      onclick={() => (open ? close() : (open = true))}
      ><Icon
        name="plus"
        class="size-4 transition-transform duration-200 ease-out motion-reduce:transition-none {open ? 'rotate-45' : ''}"
      /></button
    >
    <span
      id="composer-attach-menu"
      bind:this={menu}
      role="group"
      aria-label="Attach"
      inert={!open}
      class="grid transition-[grid-template-rows,opacity] duration-200 ease-out motion-reduce:transition-none {open
        ? 'grid-rows-[1fr] opacity-100'
        : 'grid-rows-[0fr] opacity-0'}"
      data-testid="composer-attach-menu"
    >
      <span class="block min-h-0 overflow-hidden">
        <span class="block p-1 pb-0">
          <button
            type="button"
            class="flex h-10 w-full cursor-pointer items-center gap-2.5 rounded-xl border-0 bg-transparent px-2 text-left text-md whitespace-nowrap text-ink hover:bg-sunk focus-visible:outline-2 focus-visible:-outline-offset-2 focus-visible:outline-olive"
            data-testid="composer-attach-image"
            onmousedown={keepFocus}
            onclick={() => choose(onimage)}><Icon name="image" class="size-4 shrink-0 text-soft" /> Image</button
          >
        </span>
      </span>
    </span>
  </span>
</span>
