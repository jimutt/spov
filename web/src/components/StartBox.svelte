<script lang="ts">
  // Start a session by typing its task: the repository is taken from the
  // words or the newest session, and shown. Enter never starts; the button
  // and Ctrl or Cmd with Enter do.
  //
  // @decision(DL-314) @decision(DL-061)
  import { api, nav } from '../lib/api/client';
  import type { Session } from '../lib/format';
  import { Committed, repoKey } from '../lib/jobform';
  import { dropFirst, nameFirst, stashFirst } from '../lib/kept';
  import { repoListing } from '../lib/repolisting.svelte';
  import { startAndGo } from '../lib/sessionform';
  import { namedIn, offered } from '../lib/startbox';
  import { newMessageID } from '../lib/steer';
  import Problem from './Problem.svelte';
  import { link, primary } from './ui';

  let { sessions, ready }: { sessions: Session[]; /** Whether somebody is known to be signed in. */ ready: boolean } = $props();

  let text = $state('');
  let within = $state(false);
  // The forges are asked once the box is used, not on every visit.
  let used = $state(false);
  const listing = repoListing(() => ready && used);
  let picked = $state('');
  let busy = $state(false);
  let failure = $state<unknown>(undefined);

  const offer = $derived(offered(sessions, listing.data?.repos, listing.data?.platforms));
  const all = $derived([...offer.recent, ...offer.others]);
  const named = $derived(namedIn(text, all));
  const repo = $derived(all.find((r) => repoKey(r) === picked) ?? named ?? offer.recent[0]);
  const fromText = $derived(repo !== undefined && repo === named && picked === '');
  // Open for good once used: folding as the focus leaves would move the
  // list under a pointer on its way to a button there. @decision(DL-306)
  const open = $derived(used);

  // Before the repositories are known, the text may name one that is not
  // on the list yet, so only one chosen by hand is sure.
  const known = $derived(listing.loaded || listing.error !== undefined);
  const can = $derived(ready && repo !== undefined && text.trim() !== '' && (known || picked !== ''));

  async function start(): Promise<void> {
    if (!can || !repo || busy) return;
    failure = undefined;
    if (!stashFirst({ key: newMessageID(), text: text.trim(), at: Date.now() })) {
      failure = new Error('This browser does not let the page hand the text over. Start the session with “More options” and write it there.');
      return;
    }
    busy = true;
    try {
      await startAndGo([repo], (body) => api.POST('/api/v1/sessions', { body }), nav.go, '', '', '', nameFirst);
    } catch (err) {
      dropFirst();
      failure = err;
      // A Committed session exists: a second press would buy another.
      if (!(err instanceof Committed)) busy = false;
    }
  }
</script>

<form
  class="mb-7 rounded-2xl border bg-raised transition-colors duration-[var(--t-small)] max-md:mb-5 {within ? 'border-olive' : 'border-rule-2'}"
  data-testid="start-box"
  onsubmit={(e) => {
    e.preventDefault();
    void start();
  }}
  onfocusin={() => (within = used = true)}
  onfocusout={(e) => (within = e.currentTarget.contains(e.relatedTarget as Node | null))}
>
  <textarea
    class="block max-h-[40dvh] w-full resize-none border-0 bg-transparent px-4 py-3 text-read text-ink outline-none [field-sizing:content] placeholder:text-faint"
    rows="1"
    placeholder="What should an agent work on?"
    aria-label="What should an agent work on?"
    autocomplete="off"
    bind:value={text}
    onkeydown={(e) => {
      if (e.key !== 'Enter' || !(e.metaKey || e.ctrlKey) || e.isComposing) return;
      e.preventDefault();
      void start();
    }}
    data-testid="start-text"
  ></textarea>
  <div
    class="grid transition-[grid-template-rows] duration-[var(--t-grow)] ease-[var(--ease-settle)] {open ? 'grid-rows-[1fr]' : 'grid-rows-[0fr]'}"
    inert={!open}
  >
    <div class="min-h-0 overflow-hidden">
      <div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-4 pt-1 pb-3 text-md text-soft">
        <label class="flex min-w-0 items-center gap-1.5"
          >in
          <select
            class="h-8 max-w-[min(18rem,60vw)] cursor-pointer truncate rounded-ctl border border-rule-2 bg-raised px-2 font-medium text-ink focus-visible:outline-2 focus-visible:outline-olive"
            value={repo ? repoKey(repo) : ''}
            onchange={(e) => (picked = e.currentTarget.value)}
            aria-label="Repository"
            data-testid="start-repo"
          >
            {#if !repo}<option value="">{listing.loaded || listing.error ? 'Choose a repository' : 'Loading repositories…'}</option>{/if}
            {#if offer.recent.length}
              <optgroup label="Recent">
                {#each offer.recent as r (repoKey(r))}<option value={repoKey(r)}>{r.owner}/{r.name}</option>{/each}
              </optgroup>
            {/if}
            {#if offer.others.length}
              <optgroup label={offer.recent.length ? 'Others' : 'Repositories'}>
                {#each offer.others as r (repoKey(r))}<option value={repoKey(r)}>{r.owner}/{r.name}</option>{/each}
              </optgroup>
            {/if}
          </select></label
        >
        {#if fromText}<span class="text-sm text-olive-b" data-testid="start-named">from your text</span>{/if}
        <a class={link} href="/sessions/new/">More options</a>
        <a class={link} href="/jobs/new/">Start a job instead</a>
        <span class="flex-1"></span>
        <button type="submit" class={primary} disabled={busy || !can} title="Ctrl or ⌘ and Enter" data-testid="start-go"
          >{busy ? 'Starting…' : used && !known && picked === '' ? 'Reading repositories…' : 'Start'}</button
        >
      </div>
    </div>
  </div>
</form>
{#if failure}<div class="mb-6"><Problem error={failure} what="that session" /></div>{/if}
