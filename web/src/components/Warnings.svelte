<script lang="ts">
  // A server's warnings, one line each, with the commands they quote
  // drawn as code.
  import { codeSpans } from '../lib/format';

  let { warnings, class: extra = '' }: { warnings: string[]; class?: string } = $props();
</script>

{#if warnings.length}
  <ul class="m-0 max-w-[64ch] list-none p-0 text-md text-gold-t {extra}" data-testid="warnings">
    {#each warnings as w, i (i)}
      <li>
        {#each codeSpans(w) as part, j (j)}{#if part.code}<code class="font-mono text-ink">{part.text}</code
            >{:else}{part.text}{/if}{/each}
      </li>
    {/each}
  </ul>
{/if}
