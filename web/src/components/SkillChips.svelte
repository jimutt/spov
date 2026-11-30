<script lang="ts">
  // The skills a person's message attached: one quiet chip each, whose
  // instructions are read from the store only when it is opened, and
  // drawn as plain text, never as HTML.
  //
  // @decision(DL-212)
  import { api, unwrap } from '../lib/api/client';
  import type { SkillRef } from '../lib/timeline';

  interface Props {
    /** The session, as the API's path takes it. */
    ref: string;
    /** The message's id; an echo not yet answered has none. */
    message?: string;
    skills: SkillRef[];
  }
  const { ref, message, skills }: Props = $props();

  type Read = { state: 'loading' } | { state: 'read'; text: string; truncated: boolean } | { state: 'failed' };
  let reads = $state<Record<string, Read>>({});

  async function open(event: Event, id: string) {
    const opened = (event.currentTarget as HTMLDetailsElement).open;
    if (!opened || !message || reads[id]?.state === 'read' || reads[id]?.state === 'loading') return;
    reads[id] = { state: 'loading' };
    try {
      const got = await unwrap(
        await api.GET('/api/v1/sessions/{ref}/messages/{message}/skills/{skill}', {
          params: { path: { ref, message, skill: id } },
        }),
      );
      reads[id] = { state: 'read', text: got.text, truncated: got.truncated ?? false };
    } catch {
      reads[id] = { state: 'failed' };
    }
  }
</script>

<!-- A press here is the chip's, not the bubble's details toggle. -->
<!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
<div class="mt-1.5 flex flex-col items-start gap-1" data-testid="message-skills" onclick={(e) => e.stopPropagation()}>
  {#each skills as skill (skill.id)}
    {#if message}
      <details class="group/skill max-w-full text-sm" ontoggle={(e) => open(e, skill.id)} data-testid="message-skill">
        <summary
          class="inline-flex cursor-pointer list-none items-center gap-1 rounded-full border border-rule-2 px-2 py-0.5 text-xs text-soft hover:bg-sunk focus-visible:outline-2 focus-visible:outline-olive [&::-webkit-details-marker]:hidden"
          >Skill: {skill.name}<span aria-hidden="true" class="transition-transform group-open/skill:rotate-90">›</span></summary
        >
        <div class="mt-1.5 max-h-80 overflow-auto rounded-ctl border border-rule bg-paper px-3 py-2">
          {#if reads[skill.id]?.state === 'read'}
            {@const r = reads[skill.id] as { text: string; truncated: boolean }}
            <pre class="m-0 font-sans text-sm whitespace-pre-wrap text-soft [overflow-wrap:anywhere]" data-testid="skill-text">{r.text}</pre>
            {#if r.truncated}<p class="mt-1 mb-0 text-xs text-faint">Shortened to its first 64 KiB.</p>{/if}
          {:else if reads[skill.id]?.state === 'failed'}
            <p class="m-0 text-xs text-faint">Its instructions could not be read.</p>
          {:else}
            <p class="m-0 text-xs text-faint">Loading…</p>
          {/if}
        </div>
      </details>
    {:else}
      <span class="inline-flex items-center rounded-full border border-rule-2 px-2 py-0.5 text-xs text-soft" data-testid="message-skill"
        >Skill: {skill.name}</span
      >
    {/if}
  {/each}
</div>
