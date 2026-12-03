<script lang="ts">
  // Platform credentials: what is stored, and how to store or remove
  // one.
  //
  // The secret is held in a field that is cleared the moment the request
  // returns, is never written to storage, and travels in the request
  // body — never in the path or a query string, where it would reach the
  // server's logs and the browser's history.
  //
  // What it can be stored for is the listing's targets, offered in a
  // picker, and every line the form says follows the chosen one.
  //
  // @decision(DL-055) @decision(DL-042) @decision(DL-062) @decision(DL-056) @decision(DL-225)
  import { api, unwrap, ApiError } from '../lib/api/client';
  import { resource } from '../lib/resource.svelte';
  import {
    credentialFacts,
    forgeTokenAdvice,
    secretLabel,
    storedName,
    storedNote,
    targetGroups,
    targetLabel,
    targetNotes,
  } from '../lib/settings';
  import ConfirmAct from './ConfirmAct.svelte';
  import Done from './Done.svelte';
  import Problem from './Problem.svelte';
  import { field, fieldMono, label, more, moreSummary, primary, sectionTitle } from './ui';

  // onChanged fires whenever the stored set moves; refreshKey asks this
  // section to re-read its targets when the sibling OpenCode sign-in
  // changes on the same page.
  //
  // @decision(DL-062) @decision(DL-228)
  let { onChanged, refreshKey = 0 }: { onChanged?: () => void; refreshKey?: number } = $props();

  const creds = resource(async (signal) =>
    unwrap(await api.GET('/api/v1/me/credentials', { signal })),
  );

  let lastRefresh = 0;
  $effect(() => {
    if (refreshKey === lastRefresh) return;
    lastRefresh = refreshKey;
    void creds.refresh();
  });

  let platform = $state('');
  const targets = $derived(creds.data?.targets ?? []);
  const chosen = $derived(targets.find((t) => t.platform === platform));
  const advice = $derived(chosen?.kind === 'forge' ? forgeTokenAdvice(platform) : null);
  let token = $state('');
  let saving = $state(false);
  let removing = $state(false);
  const busy = $derived(saving || removing);
  let failure = $state<unknown>(undefined);
  let saved = $state<string | null>(null);

  async function save(event: SubmitEvent) {
    event.preventDefault();
    const name = platform.trim();
    if (busy || !name || !token) return;
    // A name of `..` survives encodeURIComponent and resolves a segment
    // away, so this credentialed PUT would go to a path nobody named.
    // The server's own validation never gets the chance, because the
    // request no longer arrives at the credentials endpoint.
    if (/^\.+$/.test(name)) {
      failure = new Error(`${JSON.stringify(name)} is not a platform`);
      return;
    }
    saving = true;
    failure = undefined;
    saved = null;
    try {
      const r = await api.PUT('/api/v1/me/credentials/{platform}', {
        params: { path: { platform: name } },
        body: { token },
      });
      if (!r.response.ok) throw new ApiError(r.response.status, r.error);
      saved = storedNote(chosen, name);
      // Cleared on the way out, whatever happened next: the value has
      // no reason to outlive the request.
      platform = '';
      await creds.refresh();
      onChanged?.();
    } catch (err) {
      failure = err;
    } finally {
      token = '';
      saving = false;
    }
  }

  // @decision(DL-230)
  async function remove(name: string) {
    if (busy) return;
    removing = true;
    failure = undefined;
    try {
      const r = await api.DELETE('/api/v1/me/credentials/{platform}', {
        params: { path: { platform: name } },
      });
      if (!r.response.ok) throw new ApiError(r.response.status, r.error);
      await creds.refresh();
      onChanged?.();
    } catch (err) {
      failure = err;
    } finally {
      removing = false;
    }
  }

  const enabled = $derived(creds.data?.enabled ?? false);
</script>

<h2 id="credentials" class="{sectionTitle} mb-1.5">Credentials</h2>
<!-- @decision(DL-157) -->
<p class="mt-0 mb-5 max-w-[64ch] text-soft">
  Tokens and keys your sessions use for git forges and model providers.
</p>

{#if creds.error}
  <Problem error={creds.error} what="your credentials" />
{/if}
{#if failure}
  <div class="mb-5"><Problem error={failure} what="that credential" /></div>
{/if}

{#if creds.data && !enabled}
  <div class="max-w-[70ch] border border-rule-2 bg-raised px-4 py-3">
    <p class="m-0 font-semibold">This server cannot store credentials</p>
    <p class="mt-1 mb-0 text-md text-soft">
      No encryption key is configured. Sessions use the server's own credentials.
    </p>
  </div>
{:else if creds.data}
  {#if saved}
    <Done class="mb-5">{saved}</Done>
  {/if}

  {#if creds.data.credentials.length === 0}
    <p class="max-w-[62ch] text-soft">Nothing stored yet.</p>
  {:else}
    <div class="mb-8 max-w-[70ch] border-t border-rule">
      {#each creds.data.credentials as cred (cred.platform)}
        <!-- @decision(DL-041) @decision(DL-225) -->
        {@const facts = credentialFacts(cred, Date.now())}
        {@const name = storedName(cred.platform, targets)}
        <div class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-rule py-2.5" data-testid="credential-row">
          <span class="text-md text-ink">{name ?? 'Not used on this server'}</span>
          <span class="font-mono text-sm text-soft">{cred.platform}</span>
          {#if facts}
            <span class="text-md text-soft">{facts}</span>
          {/if}
          <!-- @decision(DL-230) -->
          <div class="ml-auto">
            <ConfirmAct
              label="Delete"
              question={`Delete the credential for ${name ?? cred.platform}?`}
              yes="Delete"
              disabled={busy}
              name={`Delete ${name ?? cred.platform}`}
              run={() => remove(cred.platform)}
              testid={`credential-delete-${cred.platform}`}
            />
          </div>
        </div>
      {/each}
    </div>
  {/if}

  <h3 class="mt-8 mb-3 text-base font-semibold">Store a credential</h3>
  {#if targets.length === 0}
    <p class="max-w-[62ch] text-soft" data-testid="credential-no-targets">Nothing can be stored on this server.</p>
  {:else}
    <form class="max-w-[46ch]" onsubmit={save}>
      <label class={label} for="cred-platform">For</label>
      <select id="cred-platform" class="{field} mb-4" bind:value={platform} required data-testid="credential-target">
        <option value="">Choose…</option>
        {#each targetGroups(targets) as group (group.label)}
          <optgroup label={group.label}>
            {#each group.targets as t (t.platform)}
              <option value={t.platform}>{targetLabel(t)}</option>
            {/each}
          </optgroup>
        {/each}
      </select>

      {#if chosen}
        {#each targetNotes(chosen) as line (line)}
          <p class="-mt-2 mb-4 max-w-[64ch] text-md text-soft" data-testid="credential-target-note">{line}</p>
        {/each}
      {/if}

      <label class={label} for="cred-token">{secretLabel(chosen)}</label>
      <input
        id="cred-token"
        type="password"
        class="{fieldMono} mb-4"
        bind:value={token}
        autocomplete="off"
        spellcheck="false"
        required
      />
      <!-- How to scope a forge token, always; why, behind a disclosure.
           @decision(DL-043) @decision(DL-221) -->
      {#if advice}
        <div class="-mt-2 mb-4" data-testid="forge-token-advice">
          {#if advice.scope}<p class="mt-0 mb-1 max-w-[64ch] text-md text-soft">{advice.scope}</p>{/if}
          <details class={more}>
            <summary class={moreSummary}>Why a narrow token</summary>
            <p class="mt-1.5 mb-0">{advice.why}</p>
          </details>
        </div>
      {/if}

      <button type="submit" class={primary} disabled={busy || !chosen}
        >{saving ? (chosen?.checked ? 'Verifying…' : 'Storing…') : chosen?.stored ? 'Replace' : 'Store'}</button
      >
    </form>
  {/if}
{:else if !creds.error}
  <p class="text-soft">Loading…</p>
{/if}
