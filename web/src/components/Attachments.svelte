<script lang="ts">
  // A message's attachments, under its bubble: the images this page sent
  // as thumbnails, from the data: URLs it kept, and every other file as
  // a chip naming it, since spov keeps no attachment's bytes. Drawn as
  // markup of their own, never through the Markdown renderer.
  //
  // @decision(DL-206) @decision(DL-063)
  import { type AttachmentRef, type SentImage, sizeLabel } from '../lib/attachments';
  import Icon from './Icon.svelte';
  import ImageDialog from './ImageDialog.svelte';

  interface Props {
    images: SentImage[];
    chips: AttachmentRef[];
    /** Aligned to the right, under a person's bubble. */
    end?: boolean;
  }
  const { images, chips, end = false }: Props = $props();

  // The image opened whole, by its index in images.
  let opened = $state<number | null>(null);
  let opener = $state<HTMLElement | null>(null);

  function open(event: MouseEvent, i: number) {
    event.stopPropagation();
    opener = event.currentTarget as HTMLElement;
    opened = i;
  }
</script>

{#if images.length > 0 || chips.length > 0}
  <div class="mt-1.5 flex max-w-full flex-wrap gap-1.5 {end ? 'justify-end' : ''}" data-testid="message-attachments">
    {#each images as image, i (i)}
      <button
        type="button"
        class="block cursor-zoom-in overflow-hidden rounded-ctl border border-rule-2 bg-sunk p-0 focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
        aria-label="Open {image.name || 'image'}"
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

<ImageDialog {images} {opened} {opener} onClose={() => (opened = null)} />
