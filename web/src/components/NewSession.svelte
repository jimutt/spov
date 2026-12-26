<script lang="ts">
  // Start an interactive session from the browser: repositories, then
  // Start. Everything else is the account's interactive default. POSTs
  // /api/v1/sessions and leaves for the session's page, which shows the
  // launch. The logic is in ../lib/sessionform.ts.
  //
  // @decision(DL-061) @decision(DL-121)
  import { api, nav, unwrap } from '../lib/api/client';
  import { repoListing } from '../lib/repolisting.svelte';
  import { resource } from '../lib/resource.svelte';
  import { Committed, defaultModelNote, defaultOptionLabel, keyNote, modelGroups, type RepoRef } from '../lib/jobform';
  import { sessionProblems, startAndGo } from '../lib/sessionform';
  import { sentence } from '../lib/format';
  import { listTemplates } from '../lib/templates';
  import ModelPicker from './ModelPicker.svelte';
  import ReasoningPicker from './ReasoningPicker.svelte';
  import { formModes, keptMode } from '../lib/reasoning';
  import Problem from './Problem.svelte';
  import RepoPicker from './RepoPicker.svelte';
  import TemplatePicker from './TemplatePicker.svelte';
  import { help, label, pageTitle, primaryLarge } from './ui';
  import Warnings from './Warnings.svelte';

  const repos = repoListing();
  // @decision(DL-061)
  const models = resource(async (signal) => unwrap(await api.GET('/api/v1/models', { signal })));
  const me = resource(async (signal) => unwrap(await api.GET('/api/v1/me', { signal })));

  // A failed read draws no picker and stops no launch. @decision(DL-121)
  const templates = resource(listTemplates);

  let selected = $state<RepoRef[]>([]);
  // None on every load, and never remembered. @decision(DL-121)
  let template = $state('');
  let model = $state('');
  // @decision(DL-189)
  let mode = $state('');
  const modes = $derived(formModes(models.data?.providers, model));
  const groups = $derived(modelGroups(models.data?.providers));
  const keys = $derived(keyNote(groups));
  const accountDefault = $derived(me.data?.default_model ?? '');
  const inheritLabel = $derived(defaultOptionLabel(accountDefault, me.loaded));
  // @decision(DL-232)
  const defaultNote = $derived(defaultModelNote(accountDefault, me.loaded, groups));
  let starting = $state(false);
  let failure = $state<unknown>(undefined);
  const problems = $derived(sessionProblems(selected));

  async function start(event: SubmitEvent) {
    event.preventDefault();
    if (problems.length > 0 || starting) return;
    starting = true;
    failure = undefined;
    try {
      // The new session's page takes the form's place in the history.
      // @decision(DL-156)
      await startAndGo(selected, (body) => api.POST('/api/v1/sessions', { body }), nav.replace, model, template, mode);
    } catch (err) {
      failure = err;
      // Re-enabled only for a refusal: a Committed session exists, and a
      // second press would buy a second sandbox. @decision(DL-061)
      if (!(err instanceof Committed)) starting = false;
    }
  }
</script>

<div class="max-w-[720px]">
  <!-- @decision(DL-221) -->
  <h1 class="{pageTitle} mb-8">New session</h1>

  {#if failure}
    <div class="mb-6"><Problem error={failure} what="that session" /></div>
  {/if}
  {#if repos.error}
    <div class="mb-6"><Problem error={repos.error} what="your repositories" /></div>
  {/if}

  <form onsubmit={start}>
    <fieldset class="mb-7 min-w-0 border-0 p-0">
      <legend class={label}>Repositories</legend>
      <Warnings warnings={repos.data?.warnings ?? []} class="mb-3" />
      <RepoPicker bind:selected repos={repos.data?.repos ?? []} loaded={repos.loaded} refreshing={repos.refreshing} platforms={repos.data?.platforms} />
      <p class={help}>
        Each one is cloned into <code class="font-mono text-ink">/workspace</code>.
      </p>
    </fieldset>

    <!-- @decision(DL-121) -->
    <TemplatePicker id="session-template" bind:value={template} templates={templates.data} />

    <!-- Optional: left alone, the session runs on your default.
         @decision(DL-061) -->
    <div class="mb-7 max-w-[46ch]">
      <label class={label} for="session-model">Model <span class="font-normal text-soft">(optional)</span></label>
      <ModelPicker
        id="session-model"
        bind:value={model}
        {groups}
        defaultLabel={inheritLabel}
        describedby="session-model-note"
        onchange={() => (mode = keptMode(mode, formModes(models.data?.providers, model)))}
      />
      <!-- @decision(DL-232) -->
      <div id="session-model-note">
        {#if defaultNote}<p class={help}>{defaultNote}</p>{/if}
        {#if keys}<p class={help}>{keys}</p>{/if}
      </div>
      {#if models.error}<div class="mt-2"><Problem error={models.error} what="the model list" /></div>{/if}
    </div>
    <!-- @decision(DL-189) -->
    <div class="max-w-[46ch]"><ReasoningPicker id="session-reasoning" bind:value={mode} {modes} known={models.loaded} /></div>

    <div class="mt-9 flex flex-wrap items-center justify-between gap-x-5 gap-y-2.5 border-t border-rule pt-3.5 pb-4">
      <p class="m-0 max-w-[52ch] text-md text-soft">
        {#if problems.length > 0}{sentence(problems.join('; '))}.{/if}
      </p>
      <button type="submit" class={primaryLarge} disabled={starting || problems.length > 0}
        >{starting ? 'Starting…' : 'Start session'}</button
      >
    </div>
  </form>
</div>
