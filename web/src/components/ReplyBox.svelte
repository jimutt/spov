<script module lang="ts">
  // What was written and not sent, by session, for as long as the page:
  // a session can go on by itself while a reply to it is being written.
  const drafts = new Map<string, string>();
</script>

<script lang="ts">
  // A reply to a session whose turn is over, from outside its page: a line
  // that grows with what is written, and Send. Sent as the composer sends,
  // with an id of its own, so trying again cannot send it twice.
  //
  // @decision(DL-306) @decision(DL-059)
  import { api } from '../lib/api/client';
  import { Failed, send, sendsOnEnter, touchFirst } from '../lib/steer';
  import Problem from './Problem.svelte';
  import { fieldBase, primary } from './ui';

  let { ref, name, since }: { ref: string; name: string; since: string } = $props();

  // svelte-ignore state_referenced_locally
  let text = $state(drafts.get(ref) ?? '');
  $effect(() => {
    if (text) drafts.set(ref, text);
    else drafts.delete(ref);
  });
  let sending = $state(false);
  // When the wait began that the reply was sent into.
  let sentInto = $state('');
  const sent = $derived(sentInto === since);
  let failure = $state<unknown>(undefined);
  let replay = '';
  const track = { open: () => {}, sent: () => {}, failed: () => {} };

  async function reply(): Promise<void> {
    if (sending || sent || !text.trim()) return;
    sending = true;
    failure = undefined;
    const into = since;
    try {
      await send(text, 'steer', (body) => api.POST('/api/v1/sessions/{ref}/messages', { params: { path: { ref } }, body }), track, replay);
      replay = '';
      text = '';
      sentInto = into;
    } catch (err) {
      failure = err instanceof Failed ? err.cause : err;
      replay = err instanceof Failed ? err.replay : '';
    }
    sending = false;
  }
</script>

{#if sent}
  <p class="m-0 text-md text-soft" role="status" data-testid="reply-sent">Sent. Waiting for the agent to continue.</p>
{:else}
  <form
    class="flex items-end gap-2"
    onsubmit={(e) => {
      e.preventDefault();
      void reply();
    }}
  >
    <textarea
      class="{fieldBase} max-h-40 min-h-10 flex-1 resize-none px-3 py-2 text-base [field-sizing:content]"
      rows="1"
      placeholder="Reply"
      aria-label="Reply to {name}"
      bind:value={text}
      oninput={() => (replay = '')}
      onkeydown={(e) => {
        if (!sendsOnEnter(e, touchFirst())) return;
        e.preventDefault();
        void reply();
      }}
      data-testid="reply-text"
    ></textarea>
    <button type="submit" class="{primary} h-10" disabled={sending || !text.trim()} data-testid="reply-send">{sending ? 'Sending…' : 'Send'}</button>
  </form>
  {#if failure}<div class="mt-2"><Problem error={failure} what="that reply" /></div>{/if}
{/if}
