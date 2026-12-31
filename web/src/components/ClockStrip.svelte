<script lang="ts">
  // How far a session is through its time, at the top of its details.
  //
  // @decision(DL-057) @decision(DL-299)
  import type { clockBar } from '../lib/format';

  let { bar }: { bar: NonNullable<ReturnType<typeof clockBar>> } = $props();
</script>

<div role="img" aria-label={bar.label}>
  <div class="relative h-1 bg-sunk">
    <span
      class="absolute inset-y-0 left-0 {bar.warn || !bar.now ? 'bg-gold' : 'bg-olive'}"
      style={`width:${(bar.fraction * 100).toFixed(1)}%`}
    ></span>
    {#if bar.now}
      <span
        class="absolute -top-1 -bottom-1 w-0.5 -translate-x-1/2 bg-ink"
        style={`left:${(bar.fraction * 100).toFixed(1)}%`}
      ></span>
    {/if}
  </div>
  <div class="relative mt-1.5 flex justify-between gap-4 text-sm text-soft tabular-nums" aria-hidden="true">
    <span>{bar.start}</span>
    <!-- Hidden near either end, where it would sit on top of
         the end captions. -->
    {#if bar.now && bar.fraction > 0.15 && bar.fraction < 0.75}
      <span
        class="absolute -translate-x-1/2 text-ink max-sm:hidden"
        style={`left:${(bar.fraction * 100).toFixed(1)}%`}>{bar.now}</span
      >
    {/if}
    <span class={bar.warn ? 'font-semibold text-gold-t' : ''}
      >{bar.endLabel} <b class="font-semibold {bar.warn ? 'text-gold-t' : 'text-ink'}">{bar.endValue}</b></span
    >
  </div>
</div>
