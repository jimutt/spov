<script lang="ts">
  // The Defaults settings page: what a launch gets when it does not say.
  // The default model, git access and the jobs' time limit, each its
  // own form with its own Save.
  //
  // The logic is in ../lib/settings.ts so a test can reach it.
  //
  // @decision(DL-219) @decision(DL-062) @decision(DL-043) @decision(DL-049) @decision(DL-221)
  import { api, unwrap } from '../lib/api/client';
  import { resource } from '../lib/resource.svelte';
  import {
    NO_DEFAULT,
    accessValue,
    changed,
    emptyField,
    builtInDurationLabel,
    jobDurationOptions,
    jobDurationValue,
    keyNote,
    modelGroups,
    saveDefaultModel,
    saveGitAccess,
    saveJobDuration,
    savedAccessNote,
    savedJobDurationNote,
    savedNote,
    seedField,
    type Field,
  } from '../lib/settings';
  import ModelPicker from './ModelPicker.svelte';
  import ReasoningPicker from './ReasoningPicker.svelte';
  import { formModes, keptMode, modeOf } from '../lib/reasoning';
  import { withModeOf, withoutVariant } from '../lib/jobform';
  import Done from './Done.svelte';
  import Problem from './Problem.svelte';
  import { field, help, label as fieldLabel, primary, sectionTitle } from './ui';

  const me = resource(async (signal) => unwrap(await api.GET('/api/v1/me', { signal })));
  const models = resource(async (signal) => unwrap(await api.GET('/api/v1/models', { signal })));

  // Each field holds what the server last reported and what the control
  // edits, separately, so a note can report what the SERVER now holds
  // rather than what was typed at it.
  let model = $state<Field>(emptyField());
  let saving = $state(false);
  let failure = $state<unknown>(undefined);
  let note = $state('');
  // @decision(DL-043)
  let sessionAccess = $state<Field>(emptyField());
  let jobAccess = $state<Field>(emptyField());
  let savingAccess = $state(false);
  let accessFailure = $state<unknown>(undefined);
  let accessNote = $state('');
  // @decision(DL-049)
  let jobDuration = $state<Field>(emptyField());
  let savingDuration = $state(false);
  let durationFailure = $state<unknown>(undefined);
  let durationNote = $state('');

  // The folding rule lives in settings.ts; this only feeds it, once per
  // field. A seam a component holds is a seam nothing can watch, and
  // both of its guards look like one-liners.
  $effect(() => {
    model = seedField(me.loaded, me.data?.default_model ?? NO_DEFAULT, model);
  });
  // @decision(DL-043)
  $effect(() => {
    sessionAccess = seedField(me.loaded, accessValue(me.data?.default_git_access), sessionAccess);
  });
  $effect(() => {
    jobAccess = seedField(me.loaded, accessValue(me.data?.default_job_git_access), jobAccess);
  });
  // @decision(DL-049)
  $effect(() => {
    jobDuration = seedField(me.loaded, jobDurationValue(me.data?.default_job_duration), jobDuration);
  });

  const groups = $derived(modelGroups(models.data?.providers));
  // Both notes are statements about the account, so neither may be made
  // from a list that failed to arrive: with no providers, keyNote says
  // "no provider has a key", which is a claim about the caller caused
  // by a transport error — sitting beside a Problem block saying the
  // list could not be read.
  const keys = $derived(models.loaded ? keyNote(groups) : '');
  const dirty = $derived(changed(model));
  // @decision(DL-043)
  const accessDirty = $derived(changed(sessionAccess, jobAccess));
  // @decision(DL-049)
  const durationDirty = $derived(changed(jobDuration));
  const durations = $derived(jobDurationOptions(me.data?.quota?.max_job_duration, jobDuration.value));
  // Any save on the page blocks every Save, not just its own; see
  // DL-062.
  //
  // @decision(DL-062) @decision(DL-014)
  const pending = $derived(saving || savingAccess || savingDuration);

  // A stale note is worse than none: "will run on X" beside a select
  // showing Y, or a refusal of a model no longer chosen.
  // The stored default with another model chosen: the same model keeps
  // its mode, another keeps it only where the read list offers it, and
  // nothing is judged before the list is read. @decision(DL-189)
  function chosenModel(next: string): string {
    if (next === withoutVariant(model.value) || !models.loaded) {
      return next ? withModeOf(next, modeOf(model.value)) : next;
    }
    return withModeOf(next, keptMode(modeOf(model.value), formModes(models.data?.providers, next)));
  }

  function reconsider() {
    note = '';
    failure = undefined;
  }

  // @decision(DL-043)
  async function saveTheAccess(event: SubmitEvent) {
    event.preventDefault();
    if (pending) return;
    savingAccess = true;
    accessFailure = undefined;
    accessNote = '';
    try {
      const saved = await saveGitAccess(sessionAccess.value, jobAccess.value, (body) =>
        api.PATCH('/api/v1/me', { body }),
      );
      const s = accessValue(saved.default_git_access);
      const j = accessValue(saved.default_job_git_access);
      sessionAccess = { stored: s, value: s };
      jobAccess = { stored: j, value: j };
      accessNote = savedAccessNote(saved);
      void me.refresh();
    } catch (err) {
      accessFailure = err;
    } finally {
      savingAccess = false;
    }
  }

  // @decision(DL-049)
  async function saveTheDuration(event: SubmitEvent) {
    event.preventDefault();
    if (pending) return;
    savingDuration = true;
    durationFailure = undefined;
    durationNote = '';
    try {
      const saved = await saveJobDuration(jobDuration.value, (body) =>
        api.PATCH('/api/v1/me', { body }),
      );
      const d = jobDurationValue(saved.default_job_duration);
      jobDuration = { stored: d, value: d };
      durationNote = savedJobDurationNote(saved);
      void me.refresh();
    } catch (err) {
      durationFailure = err;
    } finally {
      savingDuration = false;
    }
  }

  function reconsiderDuration() {
    durationNote = '';
    durationFailure = undefined;
  }

  function reconsiderAccess() {
    accessNote = '';
    accessFailure = undefined;
  }

  async function save(event: SubmitEvent) {
    event.preventDefault();
    if (pending) return;
    saving = true;
    failure = undefined;
    note = '';
    try {
      const saved = await saveDefaultModel(model.value, (body) =>
        api.PATCH('/api/v1/me', { body }),
      );
      const stored = saved.default_model ?? NO_DEFAULT;
      model = { stored, value: stored };
      note = savedNote(saved);
      // The profile this page holds is now behind the one it just
      // wrote. A /me already in flight would otherwise land with the
      // OLD default and, since the draft is no longer diverged, seed it
      // straight back over the save. refresh() abandons that request.
      void me.refresh();
    } catch (err) {
      failure = err;
    } finally {
      saving = false;
    }
  }
</script>

<!-- @decision(DL-221) -->
<section class="mb-12">
  <h2 class="{sectionTitle} mb-1.5">Default model</h2>
  <p class="mt-0 mb-5 max-w-[64ch] text-soft">Used when a session or job names no model.</p>

  {#if me.error}
    <div class="mb-5"><Problem error={me.error} what="your settings" /></div>
  {/if}
  {#if models.error}
    <div class="mb-5"><Problem error={models.error} what="the model list" /></div>
  {/if}
  {#if failure}
    <div class="mb-5"><Problem error={failure} what="that model" /></div>
  {/if}

  <form id="model-form" class="max-w-[46ch]" onsubmit={save}>
    <label class={fieldLabel} for="settings-model">Model</label>
    <div class="mb-5">
      <!-- @decision(DL-061) -->
      <!-- The stored default is provider/model#mode; the pickers show
           its two halves. @decision(DL-189) -->
      <ModelPicker
        id="settings-model"
        bind:value={() => withoutVariant(model.value), (v) => (model.value = chosenModel(v))}
        {groups}
        defaultLabel="No default: OpenCode chooses"
        onchange={reconsider}
      />
      <!-- Prose beside the select, not only an attribute on it: a
           disabled option is commonly skipped by a screen reader. -->
      {#if keys}
        <p class={help}>{keys}</p>
      {/if}
    </div>
    {#if withoutVariant(model.value)}
      <ReasoningPicker
        id="settings-reasoning"
        bind:value={() => modeOf(model.value), (m) => (model.value = withModeOf(withoutVariant(model.value), m))}
        modes={formModes(models.data?.providers, model.value)}
        known={models.loaded}
        note="Not offered for this model now: a launch on your default runs on the model's own default instead."
        onchange={reconsider}
      />
    {/if}

    <!-- role="status": it reports the server's answer, and nothing
         went wrong, so it is announced politely. -->
    {#if note}
      <Done status class="mb-4">{note}</Done>
    {/if}

    <!-- Explains why Save is disabled until the profile arrives. -->
    {#if !me.loaded && me.error}
      <p class="mb-4 max-w-[64ch] text-md text-gold-t">
        Your current settings could not be read, so there is nothing here to change yet.
      </p>
    {/if}

    <button type="submit" class={primary} disabled={pending || !dirty}>{saving ? 'Saving…' : 'Save'}</button>
  </form>
</section>

<!-- @decision(DL-043) -->
<section class="mb-12">
  <h2 class="{sectionTitle} mb-1.5">Git access</h2>
  <p class="mt-0 mb-5 max-w-[64ch] text-soft">Which repositories a sandbox's git credentials are used on.</p>

  {#if accessFailure}
    <div class="mb-5"><Problem error={accessFailure} what="your git access" /></div>
  {/if}

  <form id="access-form" class="max-w-[46ch]" onsubmit={saveTheAccess}>
    <label class={fieldLabel} for="session-access">Sessions</label>
    <select id="session-access" class="{field} mb-4" bind:value={sessionAccess.value} onchange={reconsiderAccess}>
      <option value="repos">The session's repositories</option>
      <option value="all">Every repository they reach</option>
    </select>

    <label class={fieldLabel} for="job-access">Jobs</label>
    <select id="job-access" class="{field} mb-4" bind:value={jobAccess.value} onchange={reconsiderAccess}>
      <option value="repos">The job's repositories</option>
      <option value="all">Every repository they reach</option>
    </select>

    {#if accessNote}
      <Done status class="mb-4">{accessNote}</Done>
    {/if}

    <button type="submit" class={primary} disabled={pending || !accessDirty}
      >{savingAccess ? 'Saving…' : 'Save'}</button
    >
  </form>
</section>

<!-- @decision(DL-049) -->
<section>
  <h2 class="{sectionTitle} mb-1.5">Job time limit</h2>
  <p class="mt-0 mb-5 max-w-[64ch] text-soft">How long a job may run. Time spent steering it does not count.</p>

  {#if durationFailure}
    <div class="mb-5"><Problem error={durationFailure} what="your job time limit" /></div>
  {/if}

  <form id="duration-form" class="max-w-[46ch]" onsubmit={saveTheDuration}>
    <label class={fieldLabel} for="job-duration">Jobs</label>
    <select id="job-duration" class="{field} mb-4" bind:value={jobDuration.value} onchange={reconsiderDuration}>
      <option value="">{builtInDurationLabel(me.data?.quota?.max_job_duration)}</option>
      {#each durations as d (d)}
        <option value={d}>{d}</option>
      {/each}
    </select>

    {#if durationNote}
      <Done status class="mb-4">{durationNote}</Done>
    {/if}

    <button type="submit" class={primary} disabled={pending || !durationDirty}
      >{savingDuration ? 'Saving…' : 'Save'}</button
    >
  </form>
</section>
