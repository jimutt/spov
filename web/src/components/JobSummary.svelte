<script lang="ts">
  // The job a session runs, in the session's details: what it was asked
  // for, what it delivered, its verdict, and the acts on it.
  //
  // @decision(DL-057) @decision(DL-051) @decision(DL-050) @decision(DL-101)
  import { api } from '../lib/api/client';
  import {
    STATUS_WORDS,
    changeNounOf,
    deliverableMark,
    expiredLine,
    fileURL,
    pullRequestName,
    pullRequests,
    reports,
    reportsExpired,
    sizeText,
    syncState,
    type Deliverable,
  } from '../lib/deliverables';
  import {
    GoalLimit,
    clip,
    clock,
    gateMark,
    gateName,
    jobMark,
    jobWord,
    kindName,
    stateWord,
    verdictSummary,
    wallClock,
    type Job,
  } from '../lib/format';
  import { CancelQuestion, DiscardQuestion, cancellable, discardable, ended } from '../lib/jobcontrols';
  import { schedulePage } from '../lib/schedule';
  import ConfirmAct from './ConfirmAct.svelte';
  import Icon from './Icon.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import { link, secondarySmall, textButton } from './ui';

  let {
    job,
    working,
    onread,
    onchanged,
  }: {
    job: Job;
    /** Said after its state: the subagents still at work, "" for none. */
    working: string;
    /** Reads a report over the page; focus returns to the element. */
    onread: (report: Deliverable, from: HTMLElement) => void;
    /** Reads the session and the job again. */
    onchanged: () => Promise<void>;
  } = $props();

  const jobGates = $derived(job.gates ?? []);

  // The goal folded to its first lines, and whether the reader
  // opened it. Not remembered across a reload.
  //
  // @decision(DL-057)
  const goalClip = $derived(clip(job.goal ?? '', GoalLimit));
  let goalOpen = $state(false);

  // The job's inventory, by kind. Bodies are never in it.
  //
  // @decision(DL-051)
  const jobPRs = $derived(pullRequests(job));
  const jobReports = $derived(reports(job));
  // @decision(DL-101)
  const jobSync = $derived(syncState(job));
  // @decision(DL-049)
  const jobClock = $derived(wallClock(job));

  // Cancel job and Discard held work. Each failure is held here, not in
  // the control, which the re-read after it can withdraw. The re-read is
  // awaited, so the control stays pending until the page shows the
  // outcome.
  //
  // @decision(DL-057)
  let cancelFailure = $state<unknown>(undefined);
  async function cancelJob(): Promise<void> {
    cancelFailure = undefined;
    try {
      await ended(() => api.DELETE('/api/v1/jobs/{id}', { params: { path: { id: job.id ?? '' } } }));
    } catch (err) {
      cancelFailure = err;
    } finally {
      await onchanged();
    }
  }
  // Discard held work ends a held sync job's sandbox without applying.
  //
  // @decision(DL-101) @decision(DL-102)
  let discardFailure = $state<unknown>(undefined);
  async function discardHeld(): Promise<void> {
    discardFailure = undefined;
    try {
      await ended(() => api.POST('/api/v1/jobs/{id}/release', { params: { path: { id: job.id ?? '' } } }));
    } catch (err) {
      discardFailure = err;
    } finally {
      await onchanged();
    }
  }
</script>

<!-- Shown here rather than on a page of its own — see
     AGENTS.md, "A job is shown on its session's page". Headed by
     its kind, with its state on the same line.
     @decision(DL-057) -->
<section>
  <h2 class="m-0 mb-2 flex flex-wrap items-baseline justify-between gap-x-2 text-base font-semibold">
    <span>{kindName(job.kind)} job</span>
    <!-- @decision(DL-144) -->
    <span data-testid="job-state"
      ><StateMark class="text-md font-normal" mark={jobMark(job.state, job.partial)} word={jobWord(job.state, job.partial, job.sync?.held) + working} /></span
    >
  </h2>
  <!-- @decision(DL-195) -->
  {#if job.schedule}
    <p class="m-0 mb-2 text-md text-soft [overflow-wrap:anywhere]" data-testid="job-schedule">
      From schedule {#if job.schedule.name}<a class={link} href={schedulePage(job.schedule.id)}>{job.schedule.name}</a
        >{:else}(deleted){/if}
    </p>
  {/if}
  <!-- @decision(DL-049) -->
  {#if jobClock?.endsAt}
    <dl class="m-0 grid grid-cols-[auto_1fr] gap-x-3 gap-y-1">
      <dt
        class="text-soft"
        title="How long the job may run unattended. When it runs out, spov stops the job, keeps what it produced and judges it."
      >
        Stops at
      </dt>
      <dd class="m-0 text-right tabular-nums">
        {clock(jobClock.endsAt)}
        <span class="text-soft">({jobClock.length} limit)</span>
      </dd>
    </dl>
  {:else if jobClock}
    <p class="m-0 text-soft tabular-nums">{jobClock.note} ({jobClock.length} limit)</p>
  {/if}

  <!-- Folded to its first lines: a goal can be pages long, and
       it is in the transcript whole. @decision(DL-057) -->
  <p class="mt-2.5 mb-0 leading-snug text-soft [overflow-wrap:anywhere]" data-testid="job-goal">
    {goalOpen || !goalClip.clipped ? job.goal : goalClip.head}
  </p>
  {#if goalClip.clipped}
    <button type="button" class="{textButton} mt-1" aria-expanded={goalOpen} onclick={() => (goalOpen = !goalOpen)}>
      {goalOpen ? 'Show less' : 'Show all'}
    </button>
  {/if}

  {#if job.sync?.held}
    <!-- @decision(DL-101) -->
    <p class="mt-2.5 mb-0 text-sm leading-snug" data-testid="job-held">
      Held{job.sync.held_until ? ` until ${clock(job.sync.held_until)}` : ''} for its work to be taken:
      run <code class="[overflow-wrap:anywhere]">spov jobs apply {job.id}</code> in its checkout.
    </p>
  {/if}

  {#if jobSync}
    <!-- What a sync job's repository measured at delivery. @decision(DL-101) -->
    <h3 class="mt-4 mb-1.5 text-md font-semibold">Repository</h3>
    <div class="grid grid-cols-[1fr_auto] gap-x-2" data-testid="job-sync">
      <span class="font-medium [overflow-wrap:anywhere]">{jobSync.repository}{jobSync.branch ? ` on ${jobSync.branch}` : ''}</span>
      <StateMark mark={deliverableMark(jobSync.status)} word={STATUS_WORDS[jobSync.status]} />
      {#if jobSync.detail}
        <span class="col-span-2 text-sm leading-snug text-soft [overflow-wrap:anywhere]">{jobSync.detail}</span>
      {/if}
    </div>
  {/if}

  {#if jobPRs.length || jobReports.length}
    <!-- Each deliverable on its own line, with what was found
         about it. A report is offered to read or save rather
         than rendered in a sidebar column.
         @decision(DL-051) @decision(DL-057) -->
    <h3 class="mt-4 mb-1.5 text-md font-semibold">
      <!-- @decision(DL-051) -->
      {job.kind === 'pr' ? (changeNounOf(jobPRs) === 'merge request' ? 'Merge requests' : 'Pull requests') : 'Reports'}
    </h3>
    <ul class="m-0 list-none p-0" data-testid="deliverables">
      {#each jobPRs as d ([d.platform, d.repository, d.branch].join('\u0000'))}
        <li class="grid grid-cols-[1fr_auto] gap-x-2 py-1">
          {#if d.status === 'verified' && d.url && /^https?:\/\//.test(d.url)}
            <a class="font-medium" href={d.url} target="_blank" rel="noreferrer noopener">
              {pullRequestName(d)}
              <Icon name="external" class="inline size-3.5" />
            </a>
          {:else}
            <span class="font-medium">{pullRequestName(d)}</span>
          {/if}
          <StateMark mark={deliverableMark(d.status)} word={STATUS_WORDS[d.status]} />
          <span class="col-span-2 text-sm leading-snug text-soft [overflow-wrap:anywhere]">
            {d.repository}{d.title ? ` · ${d.title}` : ''}{d.detail ? ` · ${d.detail}` : ''}
          </span>
        </li>
      {/each}
      {#each jobReports as d (d.path)}
        <li class="py-1.5">
          <div class="grid grid-cols-[1fr_auto] gap-x-2">
            <span class="font-medium [overflow-wrap:anywhere]">{d.title || d.path}</span>
            <StateMark mark={deliverableMark(d.status)} word={STATUS_WORDS[d.status]} />
          </div>
          <p class="m-0 text-sm text-soft [overflow-wrap:anywhere]">
            <span class="font-mono">{d.path}</span>{d.size ? ` · ${sizeText(d.size)}` : ''}{d.detail
              ? ` · ${d.detail}`
              : ''}
          </p>
          {#if d.status === 'verified' && d.path && reportsExpired(job)}
            <!-- @decision(DL-236) -->
            <p class="m-0 mt-1 text-sm text-soft" data-testid="report-expired">{expiredLine(job)}</p>
          {:else if d.status === 'verified' && d.path}
            <!-- Preview for skimming without leaving the app;
                 download for keeping. @decision(DL-063) -->
            <div class="mt-1.5 flex flex-wrap gap-2">
              <button
                type="button"
                class={secondarySmall}
                onclick={(e) => onread(d, e.currentTarget as HTMLElement)}
              >
                Read
              </button>
              <a class={secondarySmall} href={fileURL(job.id, d.path, true)}>Download</a>
            </div>
          {/if}
        </li>
      {/each}
    </ul>
  {/if}

  {#if job.unfinished}
    <!-- @decision(DL-050) -->
    <h3 class="mt-4 mb-1.5 text-md font-semibold">Left unfinished</h3>
    <p class="m-0 text-sm leading-snug whitespace-pre-wrap text-soft [overflow-wrap:anywhere]">
      {job.unfinished}
    </p>
  {/if}

  {#if job.error}
    <p class="mt-2.5 mb-0 text-sm leading-snug {job.state === 'failed' ? 'text-rust' : 'text-soft'}">
      {job.error}
    </p>
  {/if}

  {#if jobGates.length}
    {@const summary = verdictSummary(jobGates)}
    <!-- Folded to one mark and word, gate by gate when opened, and
         never as the stored blob (DL-050). Opens by itself when a
         gate failed or the deliverable was partial, the cases a
         reader needs the detail for. A succeeded job has a verdict
         too, so this is not drawn as an error.
         @decision(DL-057) @decision(DL-050) -->
    <details class="mt-4" open={summary.open} data-testid="verdict">
      <summary
        class="flex cursor-pointer list-none items-center justify-between gap-x-2 text-md font-semibold select-none focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
      >
        <span class="flex items-center gap-1.5">
          <Icon name="chevron" class="chevron size-3 text-faint" />
          Verdict
        </span>
        <StateMark class="font-normal" mark={summary.mark} word={summary.word} />
      </summary>
      <ul class="m-0 mt-1.5 list-none p-0">
        {#each jobGates as gate (gate.gate)}
          <li class="grid grid-cols-[1fr_auto] gap-x-2 py-1">
            <span class="font-medium">{gateName(gate.gate)}</span>
            <StateMark mark={gateMark(gate.outcome)} word={stateWord(gate.outcome)} />
            {#if gate.detail}
              <span class="col-span-2 text-sm leading-snug text-soft [overflow-wrap:anywhere]">{gate.detail}</span>
            {/if}
          </li>
        {/each}
      </ul>
    </details>
  {:else if job.verdict}
    <!-- A verdict this build's parser could not turn into
         gates; shown so a reader sees the reasoning rather than
         nothing. -->
    <h3 class="mt-4 mb-1.5 text-md font-semibold">Verdict</h3>
    <p class="m-0 text-sm whitespace-pre-wrap text-soft">{job.verdict}</p>
  {/if}

  <!-- @decision(DL-057) -->
  {#if job.id && cancellable(job.state)}
    <div class="mt-3">
      <ConfirmAct
        label="Cancel job"
        question={CancelQuestion}
        yes="Yes, cancel"
        run={cancelJob}
        testid="cancel-job"
      />
    </div>
  {/if}
  {#if cancelFailure}
    <div class="mt-3"><Problem error={cancelFailure} what="cancelling the job" /></div>
  {/if}
  <!-- @decision(DL-101) -->
  {#if discardable(job)}
    <div class="mt-3">
      <ConfirmAct
        label="Discard held work"
        question={DiscardQuestion}
        yes="Yes, discard it"
        run={discardHeld}
        testid="discard-held"
      />
    </div>
  {/if}
  {#if discardFailure}
    <div class="mt-3"><Problem error={discardFailure} what="discarding the held work" /></div>
  {/if}
</section>
