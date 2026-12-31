<script lang="ts">
  // What a waiting session is answered with, wherever it is listed: the
  // conversation's own ask card, or a reply. An ask the listing left the
  // content out of is answered on the session's page.
  //
  // @decision(DL-306) @decision(DL-020)
  import type { Session } from '../lib/format';
  import AskCard from './AskCard.svelte';
  import ReplyBox from './ReplyBox.svelte';
  import { secondary } from './ui';

  let { session }: { session: Session } = $props();
  const a = $derived(session.attention);
  const href = $derived(`/session/?id=${encodeURIComponent(session.id)}`);
</script>

{#if a?.state === 'asking'}
  {#if a.ask && !a.ask_truncated}
    {#key a.ask.id}
      <AskCard ref={session.id} ask={a.ask} askState={{ status: 'pending' }} open from={a.from_subagent ? '' : undefined} />
    {/key}
  {:else}
    <a class={secondary} {href} data-testid="waiting-open">Too long to show here: open the session to answer</a>
  {/if}
  {#if (a.asks ?? 1) > 1}<p class="m-0 mt-2 text-sm text-faint">{(a.asks ?? 1) - 1} more after this one.</p>{/if}
{:else if a}
  <ReplyBox ref={session.id} name={session.title || session.name} since={a.since} />
{/if}
