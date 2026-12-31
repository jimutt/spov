<script lang="ts">
  // Draws its content once it has been wanted for `ms`, so something that
  // is over sooner never appears. @decision(DL-301)
  import type { Snippet } from 'svelte';
  let { ms, children }: { ms: number; children: Snippet } = $props();
  let due = $state(false);
  $effect(() => {
    const t = setTimeout(() => (due = true), ms);
    return () => clearTimeout(t);
  });
</script>

{#if due}{@render children()}{/if}
