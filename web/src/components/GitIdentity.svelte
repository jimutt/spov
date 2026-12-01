<script lang="ts">
  // The Git identity settings page: who commits from the browser's
  // launches are authored as. Relies on DL-014's PATCH creating a
  // missing profile row.
  //
  // @decision(DL-219) @decision(DL-062) @decision(DL-044) @decision(DL-221)
  import { api, unwrap } from '../lib/api/client';
  import { resource } from '../lib/resource.svelte';
  import { changed, emptyField, saveIdentity, savedIdentityNote, seedField, type Field } from '../lib/settings';
  import Done from './Done.svelte';
  import Problem from './Problem.svelte';
  import { field, label as fieldLabel, primary, sectionTitle } from './ui';

  const me = resource(async (signal) => unwrap(await api.GET('/api/v1/me', { signal })));

  // What the server last reported and what the field edits, separately,
  // so the note reports what the server now holds.
  let gitName = $state<Field>(emptyField());
  let gitEmail = $state<Field>(emptyField());
  let saving = $state(false);
  let failure = $state<unknown>(undefined);
  let note = $state('');

  $effect(() => {
    gitName = seedField(me.loaded, me.data?.git_name ?? '', gitName);
  });
  $effect(() => {
    gitEmail = seedField(me.loaded, me.data?.git_email ?? '', gitEmail);
  });

  const dirty = $derived(changed(gitName, gitEmail));

  function reconsider() {
    note = '';
    failure = undefined;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (saving) return;
    saving = true;
    failure = undefined;
    note = '';
    try {
      const saved = await saveIdentity(gitName.value, gitEmail.value, (body) => api.PATCH('/api/v1/me', { body }));
      const name = saved.git_name ?? '';
      const email = saved.git_email ?? '';
      gitName = { stored: name, value: name };
      gitEmail = { stored: email, value: email };
      note = savedIdentityNote(saved);
      // A /me already in flight would land with the old profile and,
      // the fields no longer being diverged, seed it straight back.
      void me.refresh();
    } catch (err) {
      failure = err;
    } finally {
      saving = false;
    }
  }
</script>

<section>
  <h2 class="{sectionTitle} mb-1.5">Git identity</h2>
  <p class="mt-0 mb-5 max-w-[64ch] text-soft">
    Who commits from sessions and jobs started here are authored as; left empty, the server's own. The CLI sends your
    local git config instead.
  </p>

  {#if me.error}
    <div class="mb-5"><Problem error={me.error} what="your git identity" /></div>
  {/if}
  {#if failure}
    <div class="mb-5"><Problem error={failure} what="your git identity" /></div>
  {/if}

  <!-- novalidate: type="email" is for the keyboard only. The server
       accepts any author, so the browser must not add a rule. -->
  <form id="identity-form" class="max-w-[46ch]" onsubmit={save} novalidate>
    <label class={fieldLabel} for="git-name">Name</label>
    <input
      id="git-name"
      class="{field} mb-4"
      bind:value={gitName.value}
      oninput={reconsider}
      placeholder="Ada Lovelace"
      autocomplete="name"
      aria-describedby="git-identity-notes"
    />

    <label class={fieldLabel} for="git-email">E-mail</label>
    <input
      id="git-email"
      type="email"
      class="{field} mb-4"
      bind:value={gitEmail.value}
      oninput={reconsider}
      placeholder="ada@example.com"
      autocomplete="email"
      spellcheck="false"
      aria-describedby="git-identity-notes"
    />

    <!-- Pointed at by both inputs. A half-identity warning nobody hears
         is a warning that did not run. -->
    <div id="git-identity-notes">
      {#if note}
        <Done status class="mb-4">{note}</Done>
      {/if}
      {#if !me.loaded && me.error}
        <p class="mb-4 max-w-[64ch] text-md text-gold-t">
          Your current identity could not be read, so there is nothing here to change yet.
        </p>
      {/if}
    </div>

    <button type="submit" class={primary} disabled={saving || !dirty}>{saving ? 'Saving…' : 'Save'}</button>
  </form>
</section>
