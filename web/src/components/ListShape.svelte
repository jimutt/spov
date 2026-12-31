<script lang="ts">
  // The place of a list's rows while the first are on their way: faint
  // bars that do not move, and one sentence for a screen reader.
  //
  // @decision(DL-300)
  let { label, testid }: { label: string; testid: string } = $props();
  // How long each row's title is, in percent, and how clearly it is drawn.
  const rows = [43, 34, 39, 28, 41, 31];
</script>

<div data-testid={testid}>
  <p class="sr-only" role="status">{label}</p>
  <div class="border-t border-rule" aria-hidden="true">
    <div class="border-b border-rule px-2 py-2 text-sm max-md:hidden">&nbsp;</div>
    {#each rows as width, i (i)}
      <div
        class="grid h-[102px] grid-cols-[124px_minmax(0,1fr)] gap-x-5 border-b border-rule px-2 pt-[18px] max-md:h-[135px] max-md:grid-cols-1"
        style:opacity={1 - i * 0.14}
      >
        <i class="h-2.5 w-16 rounded-full bg-rule max-md:hidden"></i>
        <span class="flex flex-col gap-3">
          <i class="h-3 rounded-full bg-rule" style:width="{width}%"></i>
          <i class="h-2.5 rounded-full bg-sunk" style:width="{width * 0.8}%"></i>
          <i class="h-2.5 rounded-full bg-sunk" style:width="{width * 1.4}%"></i>
        </span>
      </div>
    {/each}
  </div>
</div>
