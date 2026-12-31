<script lang="ts">
  // What a session runs in and works on, at the foot of its details: the
  // sandbox, and the workspace with what it holds for each platform.
  //
  // @decision(DL-057) @decision(DL-043) @decision(DL-077)
  import { SvelteSet } from 'svelte/reactivity';
  import {
    age,
    credentialLine,
    credentialTag,
    duration,
    envRows,
    lifetime,
    money,
    repoNames,
    routedCredentialLine,
    routedCredentialTag,
    sentence,
    sessionMark,
    stateWord,
    type Session,
  } from '../lib/format';
  import Icon from './Icon.svelte';
  import InfoToggle from './InfoToggle.svelte';
  import StateMark from './StateMark.svelte';

  let { s, now }: { s: Session; now: Date } = $props();

  const life = $derived(lifetime(s, now));
  // The explanations the reader opened. Not remembered across a reload.
  const credentialNotes = new SvelteSet<string>();
</script>

<!-- Collapsed by default (DL-057). A native <details> rather than
     a $state flag: keyboard accessible and findable in-page with
     nothing to manage. @decision(DL-057) -->
<details data-testid="sandbox-details">
  <summary
    class="flex cursor-pointer list-none items-center gap-1.5 text-base font-semibold select-none focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
  >
    <Icon name="chevron" class="chevron size-3 text-faint" />
    Sandbox
  </summary>
  <dl class="m-0 mt-2 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
    <dt class="text-soft">State</dt>
    <dd class="m-0 text-right"><StateMark mark={sessionMark(s.state)} word={stateWord(s.state)} /></dd>
    <dt class="text-soft">Age</dt>
    <dd class="m-0 text-right tabular-nums">{duration(age(s, now))}</dd>
    {#if life}
      <dt class="text-soft">Limit</dt>
      <dd class="m-0 text-right tabular-nums {life.warn ? 'font-semibold text-gold-t' : ''}">
        {life.note.replace(/^of /, '')}
      </dd>
    {/if}
    {#if s.sandbox_id}
      <dt class="text-soft">Name</dt>
      <dd class="m-0 text-right font-mono [overflow-wrap:anywhere]" data-testid="sandbox-id">{s.sandbox_id}</dd>
    {/if}
    {#if s.sandbox?.cpu}
      <dt class="text-soft">CPU</dt>
      <dd class="m-0 text-right tabular-nums">{s.sandbox.cpu}</dd>
    {/if}
    {#if s.sandbox?.memory_mib}
      <dt class="text-soft">Memory</dt>
      <dd class="m-0 text-right tabular-nums">{s.sandbox.memory_mib} MiB</dd>
    {/if}
    {#if s.egress}
      <dt class="text-soft">Egress</dt>
      <dd class="m-0 text-right">{sentence(s.egress)}</dd>
    {/if}
    <!-- The sandbox template the launch took settings from; the
         settings themselves are drawn as any session's.
         @decision(DL-121) -->
    {#if s.template}
      <dt class="text-soft">Template</dt>
      <dd class="m-0 text-right font-mono [overflow-wrap:anywhere]" data-testid="session-template">{s.template}</dd>
    {/if}
    <!-- A floor, and sandbox compute only: model tokens are not
         metered. @decision(DL-116) @decision(DL-221) -->
    <dt class="text-soft">Sandbox cost</dt>
    <dd class="m-0 text-right text-rust tabular-nums">at least {money(s.estimated_cost)}</dd>
  </dl>
  <p class="mt-2 mb-0 text-sm leading-snug text-soft">
    An estimate from requested resources and run time. Excludes model tokens.
  </p>
  <!-- The session's own variables, beside spov's; not secret, so
       shown as they are. @decision(DL-096) @decision(DL-057) -->
  {#if envRows(s.env).length}
    <h3 class="m-0 mt-3 mb-1 text-sm font-semibold">Environment</h3>
    <dl class="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1" data-testid="session-env">
      {#each envRows(s.env) as row (row.name)}
        <dt class="font-mono text-soft [overflow-wrap:anywhere]">{row.name}</dt>
        <dd class="m-0 text-right font-mono whitespace-pre-wrap [overflow-wrap:anywhere]">{row.value}</dd>
      {/each}
    </dl>
  {/if}
</details>

{#if repoNames(s).length || s.landing || s.plugins?.length || s.credentials?.length || s.routed_credentials?.length}
  <section>
    <h2 class="m-0 mb-2 text-base font-semibold">Workspace</h2>
    <dl class="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      {#each repoNames(s) as repo (repo)}
        <dt class="text-soft">Repository</dt>
        <dd class="m-0 text-right font-mono [overflow-wrap:anywhere]">{repo}</dd>
      {/each}
      {#if s.landing}
        <dt class="text-soft">Landed in</dt>
        <dd class="m-0 text-right font-mono [overflow-wrap:anywhere]">{s.landing}</dd>
      {/if}
      <!-- The plugins the launch added to OpenCode's config; a
           repository's own opencode.json may add more. @decision(DL-171) -->
      {#each s.plugins ?? [] as plugin (plugin)}
        <dt class="text-soft">Plugin</dt>
        <dd class="m-0 text-right font-mono [overflow-wrap:anywhere]" data-testid="session-plugin">{plugin}</dd>
      {/each}
    </dl>
    <!-- What the sandbox holds for each platform, never the secret:
         the kind, and anything unusual about where it is kept or how
         far it reaches, with the full sentence on demand.
         @decision(DL-043) @decision(DL-034) @decision(DL-057) -->
    {#each s.credentials ?? [] as cred (cred.platform)}
      {@const line = credentialLine(cred.kind, cred.holder, cred.forge, cred.access, s.git_access)}
      {@const noteID = `credential-note-${cred.platform}`}
      <div class="mt-1" data-testid="sandbox-credential">
        <div class="grid grid-cols-[auto_1fr] items-center gap-x-3">
          <span class="font-mono">{cred.platform}</span>
          <span class="flex items-center justify-end gap-1 text-right text-soft">
            {credentialTag(cred.kind, cred.holder, cred.access, cred.tier)}
            <InfoToggle
              label={`About the ${cred.platform} credential`}
              controls={noteID}
              bind:open={
                () => credentialNotes.has(cred.platform),
                (v) => (v ? credentialNotes.add(cred.platform) : credentialNotes.delete(cred.platform))
              }
            />
          </span>
        </div>
        {#if credentialNotes.has(cred.platform)}
          <p id={noteID} class="mt-1 mb-1 text-sm leading-snug text-soft">{line.note}</p>
        {/if}
      </div>
    {/each}
    <!-- Each routed credential the proxy holds, with its hosts written
         out, never the secret. @decision(DL-077) -->
    {#each s.routed_credentials ?? [] as rc (rc.name)}
      <div class="mt-1" data-testid="routed-credential">
        <div class="grid grid-cols-[auto_1fr] items-center gap-x-3">
          <span class="font-mono">{rc.name}</span>
          <span class="text-right text-soft">{routedCredentialTag(rc.tier, rc.preset)}</span>
        </div>
        <p class="mt-0.5 mb-1 text-right text-sm text-soft [overflow-wrap:anywhere]">{routedCredentialLine(rc)}</p>
      </div>
    {/each}
  </section>
{/if}
