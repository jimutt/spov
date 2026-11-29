<script lang="ts">
  // A message's attachments, under its bubble: the images this page sent
  // as thumbnails, from the data: URLs it kept, and every other file as
  // a chip naming it, since spov keeps no attachment's bytes. Drawn as
  // markup of their own, never through the Markdown renderer.
  //
  // @decision(DL-206) @decision(DL-063)
  import { lockScroll } from '../lib/scrolllock';
  import { type AttachmentRef, type SentImage, sizeLabel } from '../lib/attachments';
  import Icon from './Icon.svelte';
  import { secondary } from './ui';

  interface Props {
    images: SentImage[];
    chips: AttachmentRef[];
    /** Aligned to the right, under a person's bubble. */
    end?: boolean;
  }
  const { images, chips, end = false }: Props = $props();

  // The image opened whole, by its index in images.
  let opened = $state<number | null>(null);
  let closeButton = $state<HTMLButtonElement | null>(null);
  let dialog = $state<HTMLDialogElement | null>(null);
  let opener: HTMLElement | null = null;

  // A native modal dialog: it is drawn above everything on the page,
  // whatever wrapper holds it, and the page behind is inert. Escape,
  // Close and Back close it: opening pushes an entry for the same
  // address, so Back pops that rather than leaving the page.
  //
  // @decision(DL-206) @decision(DL-167)
  let pushed = false;
  let closing = false;
  $effect(() => {
    if (opened === null || !dialog) return;
    const d = dialog;
    if (typeof d.showModal === 'function') d.showModal();
    else d.setAttribute('open', '');
    history.pushState({ spovImage: true }, '', location.href);
    pushed = true;
    closing = false;
    const onPop = () => {
      if (!pushed) return;
      pushed = false;
      closing = false;
      opened = null;
    };
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') close();
    };
    // The dialog's own Escape is taken through the same history entry.
    const onCancel = (e: Event) => {
      e.preventDefault();
      close();
    };
    d.addEventListener('cancel', onCancel);
    window.addEventListener('popstate', onPop);
    window.addEventListener('keydown', onKey);
    const release = lockScroll();
    const frame = requestAnimationFrame(() => closeButton?.focus({ preventScroll: true }));
    return () => {
      window.removeEventListener('popstate', onPop);
      window.removeEventListener('keydown', onKey);
      d.removeEventListener('cancel', onCancel);
      if (typeof d.close === 'function' && d.open) d.close();
      release();
      cancelAnimationFrame(frame);
      // Gone while open (the block left the window): its entry goes too.
      if (pushed && !closing) {
        pushed = false;
        history.back();
      }
      opener?.focus({ preventScroll: true });
    };
  });

  function open(event: MouseEvent, i: number) {
    event.stopPropagation();
    opener = event.currentTarget as HTMLElement;
    opened = i;
  }

  // Once: a second Close before the first one's popstate would go back
  // past the dialog's entry and leave the page.
  function close() {
    if (closing) return;
    if (pushed) {
      closing = true;
      history.back();
    } else {
      opened = null;
    }
  }
</script>

{#if images.length > 0 || chips.length > 0}
  <div class="mt-1.5 flex max-w-full flex-wrap gap-1.5 {end ? 'justify-end' : ''}" data-testid="message-attachments">
    {#each images as image, i (i)}
      <button
        type="button"
        class="block cursor-zoom-in overflow-hidden rounded-ctl border border-rule-2 bg-sunk p-0 focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
        aria-label="Open {image.name}"
        data-testid="attachment-thumbnail"
        onclick={(e) => open(e, i)}
      >
        <img src={image.url} alt={image.name} loading="lazy" class="block max-h-40 max-w-60 object-contain" />
      </button>
    {/each}
    {#each chips as chip, i (i)}
      <span
        class="inline-flex max-w-full items-center gap-1.5 rounded-full border border-rule-2 px-2.5 py-1 text-xs text-soft"
        data-testid="attachment-chip"
        title="Sent with the message; spov keeps no copy of it"
      >
        <Icon name={chip.mime.startsWith('image/') ? 'image' : 'file'} class="size-3.5 shrink-0" />
        <span class="truncate">{chip.name || 'a file'}</span>
        <span class="shrink-0 text-faint">{sizeLabel(chip.size)}</span>
        <span class="sr-only">, sent with the message; spov keeps no copy of it</span>
      </span>
    {/each}
  </div>
{/if}

{#if opened !== null && images[opened]}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <dialog
    bind:this={dialog}
    class="m-0 h-dvh max-h-none w-screen max-w-none flex-col border-0 bg-paper p-0 text-ink open:flex backdrop:bg-paper"
    aria-label={images[opened].name}
    data-testid="attachment-dialog"
    onclick={(e) => e.stopPropagation()}
  >
    <div class="flex items-center justify-between gap-3 border-b border-rule bg-raised px-4 py-2">
      <span class="min-w-0 truncate text-base font-semibold">{images[opened].name}</span>
      <span class="flex shrink-0 items-center gap-2">
        <!-- A browser opens no new tab on a data: URL, so the link saves it. -->
        <a class="text-sm text-soft underline" href={images[opened].url} download={images[opened].name}>Save</a>
        <button type="button" bind:this={closeButton} class={secondary} onclick={close} data-testid="attachment-close">Close</button>
      </span>
    </div>
    <div class="flex min-h-0 flex-1 items-center justify-center overflow-auto p-4">
      <img src={images[opened].url} alt={images[opened].name} class="max-h-full max-w-full object-contain" />
    </div>
  </dialog>
{/if}
