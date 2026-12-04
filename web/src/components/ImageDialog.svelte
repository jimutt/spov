<script lang="ts">
  // A full-size modal dialog for viewing an image attachment (in the
  // transcript or in the composer draft before sending). Escape, Close
  // and Back close it; opening pushes an entry for the same address so
  // Back pops the modal rather than leaving the page.
  //
  // @decision(DL-206) @decision(DL-167) @decision(DL-233)
  import { lockScroll } from '../lib/scrolllock';
  import { secondary } from './ui';

  interface ImageItem {
    name: string;
    url: string;
  }

  interface Props {
    images: readonly ImageItem[];
    opened: number | null;
    opener?: HTMLElement | null;
    onClose: () => void;
  }
  const { images, opened, opener = null, onClose }: Props = $props();

  let closeButton = $state<HTMLButtonElement | null>(null);
  let dialog = $state<HTMLDialogElement | null>(null);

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
      onClose();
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

  // Once: a second Close before the first one's popstate would go back
  // past the dialog's entry and leave the page.
  function close() {
    if (closing) return;
    if (pushed) {
      closing = true;
      history.back();
    } else {
      onClose();
    }
  }
</script>

{#if opened !== null && images[opened]}
  <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_noninteractive_element_interactions -->
  <dialog
    bind:this={dialog}
    class="m-0 h-dvh max-h-none w-screen max-w-none flex-col border-0 bg-paper p-0 text-ink open:flex backdrop:bg-paper"
    aria-label={images[opened].name || 'Image'}
    data-testid="attachment-dialog"
    onclick={(e) => e.stopPropagation()}
  >
    <div class="flex items-center justify-between gap-3 border-b border-rule bg-raised px-4 py-2">
      <span class="min-w-0 truncate text-base font-semibold">{images[opened].name || 'Image'}</span>
      <span class="flex shrink-0 items-center gap-2">
        <!-- A browser opens no new tab on a data: URL, so the link saves it. -->
        <a class="text-sm text-soft underline" href={images[opened].url} download={images[opened].name || 'image'}>Save</a>
        <button type="button" bind:this={closeButton} class={secondary} onclick={close} data-testid="attachment-close">Close</button>
      </span>
    </div>
    <div class="flex min-h-0 flex-1 items-center justify-center overflow-auto p-4">
      <img src={images[opened].url} alt={images[opened].name || 'Image'} class="max-h-full max-w-full object-contain" />
    </div>
  </dialog>
{/if}
