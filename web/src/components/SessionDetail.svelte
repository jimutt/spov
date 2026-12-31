<script lang="ts">
  // One session: its state, what it was asked for, and its conversation.
  // Reads from the store, not the sandbox. This page connects parts that
  // each hold one concern. @decision(DL-315)
  //
  // @decision(DL-058) @decision(DL-018) @decision(DL-057) @decision(DL-106) @decision(DL-113)
  import { tick } from 'svelte';
  import { api, ApiError, unwrap } from '../lib/api/client';
  import { Arrivals } from '../lib/arrivals';
  import { askStates, pendingAsks } from '../lib/asks';
  import { SentImages } from '../lib/attachments';
  import { pullRequests } from '../lib/deliverables';
  import { isDetailsKey, slideFrom } from '../lib/details.svelte';
  import { DetailsSheet } from '../lib/detailssheet.svelte';
  import { Dock } from '../lib/dock.svelte';
  import { clockBar, documentTitle, jobRunning, sessionMark, sessionSettling, stateWord } from '../lib/format';
  import { JobActs } from '../lib/jobacts.svelte';
  import { endable, ended, endQuestion } from '../lib/jobcontrols';
  import {
    activated,
    dropSession,
    keepOpened,
    keepSession,
    keptSession,
    onOtherUser,
    prerendering,
  } from '../lib/kept';
  import { Media } from '../lib/media.svelte';
  import { currentModel } from '../lib/modelpick';
  import { dim } from '../lib/motion';
  import { OutlineView } from '../lib/outlineview.svelte';
  import { ReadingPlace } from '../lib/readingplace.svelte';
  import { resource } from '../lib/resource.svelte';
  import {
    followsAResume,
    resumed,
    resumeOffered,
    resumeQuestion,
    ResumeWatchEvery,
    watchesForAResume,
  } from '../lib/resume';
  import { Cancelling, Echoes, HeldMessage } from '../lib/sending.svelte';
  import { SessionLog } from '../lib/sessionlog.svelte';
  import { isSessionsKey, Panels } from '../lib/sessionspanel.svelte';
  import { SessionVariants } from '../lib/sessionvariants.svelte';
  import { SinceLeft } from '../lib/sinceleft.svelte';
  import {
    compacting,
    composerInteractive,
    composerShown,
    inboxClosed,
    turnInFlight,
    turnsEnded,
    showsWorking,
  } from '../lib/steer';
  import { subagentsWord, subagentsWorking } from '../lib/subagent';
  import {
    agentOf,
    askingSessions,
    isPlainClick,
    scopeOf,
    siblingsOf,
    sidebarList,
    subagentTree,
    trailTo,
    viewHref,
    workingSubagents,
  } from '../lib/subagentview';
  import {
    blocksOf,
    buildTimelines,
    childIds,
    condense,
    messageKey,
    openingAsk,
    pendingAskIds,
    recordingStopped,
    shownWarnings,
    withLoggedChildren,
  } from '../lib/timeline';
  import { TranscriptView } from '../lib/transcriptview';
  import { asked, turnsOf } from '../lib/turns';
  import CatchUp from './CatchUp.svelte';
  import ClockStrip from './ClockStrip.svelte';
  import Composer from './Composer.svelte';
  import ConfirmAct from './ConfirmAct.svelte';
  import Icon from './Icon.svelte';
  import JobSummary from './JobSummary.svelte';
  import OtherSessions from './OtherSessions.svelte';
  import Outline from './Outline.svelte';
  import Problem from './Problem.svelte';
  import ReportPreview from './ReportPreview.svelte';
  import SessionBar from './SessionBar.svelte';
  import SessionBarPhone from './SessionBarPhone.svelte';
  import SessionFacts from './SessionFacts.svelte';
  import StateMark from './StateMark.svelte';
  import SubagentBar from './SubagentBar.svelte';
  import SubagentList from './SubagentList.svelte';
  import Transcript from './Transcript.svelte';
  import { row, secondary, secondarySmall } from './ui';

  // The session is named by the query string rather than the path.
  // Read at initialisation, not in an $effect: location is not
  // reactive, and there is no location while Astro renders the static
  // HTML — hydration runs this again in the browser.
  const search = typeof location === 'undefined' ? null : location.search;
  const resolved = search !== null;
  const named = search === null ? '' : (new URLSearchParams(search).get('id') ?? '');
  // A reference of `..` survives encodeURIComponent and would resolve a
  // segment away, sending this credentialed request to a path the
  // caller never named.
  const ref = /^\.+$/.test(named) ? '' : named;
  // What this tab already holds of the session, drawn until it is read
  // again. @decision(DL-302)
  const kept = ref ? keptSession(ref) : undefined;
  // The subagent whose view is open, "" for the main conversation. Read
  // here for the same reason, and again on navigation (below).
  //
  // @decision(DL-113)
  let agent = $state(search === null ? '' : agentOf(search));

  const arrivals = new Arrivals(
    () => viewing,
    () => place.landing,
  );
  // The images this page sent, by message id, for the page's life.
  // @decision(DL-206)
  const sent = new SentImages();
  let sentVersion = $state(0);
  $effect(() => sent.subscribe(() => sentVersion++));
  const keptImages = (id: string | undefined) => {
    void sentVersion;
    return sent.get(id);
  };

  let now = $state(new Date());
  $effect(() => {
    const t = setInterval(() => (now = new Date()), 30_000);
    return () => clearInterval(t);
  });

  // Polls while the session is still starting, stops once it settles. A
  // store read, so DL-018's idle-clock rule is not engaged.
  //
  // @decision(DL-017) @decision(DL-018) @decision(DL-229)
  const session = resource(
    async (signal) =>
      unwrap(await api.GET('/api/v1/sessions/{ref}', { params: { path: { ref } }, signal })),
    { every: 2_000, when: () => stillStarting },
  );
  if (kept?.session) session.data = kept.session;
  // A $derived boolean, not the session object read directly: an object
  // freshly parsed on every answer would tear the resource's effect
  // down and reload on every round trip.
  //
  // @decision(DL-017) @decision(DL-057)
  const stillStarting = $derived(sessionSettling(session.data?.state, session.error !== undefined));

  const log = new SessionLog(ref, kept, () => void session.refresh());
  // The conversations read, and any subagent the log has named since.
  //
  // @decision(DL-144)
  const conversations = $derived(withLoggedChildren(log.read, log.activity));
  const activity = $derived(log.activity);

  const echoes = new Echoes(() => conversations, () => activity, () => s?.state, (e) => {
    held.failure = undefined;
    outline.open = false;
    since.caughtUp = true;
    // One held until the sandbox is up stays where it is. @decision(DL-229)
    arrivals.leaves(e.waiting ? undefined : messageKey(e.key));
    void place.backToEnd();
  });
  const cancelling = new Cancelling(ref);

  // Nothing kept for one user is shown to the next. The log is opened again
  // from its start, not from where the kept one ended. @decision(DL-302)
  $effect(() =>
    onOtherUser(() => {
      session.data = undefined;
      jobs.data = undefined;
      previewOpen = false;
      log.startOver();
      void session.refresh();
      void jobs.refresh();
    }),
  );

  /**
   * The conversation and the live stream laid on one timeline, with
   * consecutive structural events grouped into folded runs. Plumbing is
   * dropped and each tool call joined into one line first.
   *
   * @decision(DL-058)
   */
  const timelines = $derived(buildTimelines(conversations, activity, echoes.drawn, inboxEnded));
  // The subagents the page holds, and the view the address names: a
  // subagent's own list when it is one of them, else the main
  // conversation. An id that is none of them is a note, never an error,
  // and only once the conversations are read, or a direct link would
  // flash it.
  //
  // @decision(DL-113)
  const tree = $derived(subagentTree(timelines));
  const viewing = $derived(agent && tree.byId.has(agent) ? agent : '');
  // The sidebar's list: the live ones, the open view and its ancestors,
  // and the finished ones apart. @decision(DL-113)
  const sidebarSubagents = $derived(sidebarList(tree, viewing, askingSessions(timelines.entries, asks)));
  const unknownAgent = $derived(agent !== '' && log.hasRead && viewing === '');
  const blocks = $derived(blocksOf(condense(viewing ? (timelines.children.get(viewing) ?? []) : timelines.entries)));

  // A queued message can no longer be read once the session has ended or
  // its job's run is over: it is then drawn as not processed.
  //
  // @decision(DL-048) @decision(DL-019)
  const inboxEnded = $derived(inboxClosed(s?.state, log.ended, job?.state));

  // Every ask's status, from the log; a pending one on a session that has
  // ended reads as not answered.
  //
  // @decision(DL-020)
  const asks = $derived(askStates(activity, inboxEnded));
  const asking = $derived(pendingAsks(asks) > 0);
  // The asks a subagent's card counts: the ones raised in its own
  // conversation or any under it, which stay in this list so they can be
  // answered.
  //
  // @decision(DL-112) @decision(DL-020)
  const askingIn = (scope: string[]) => pendingAskIds(timelines.entries, asks, scope);
  // The subagents' conversations, whose frames are not the root's.
  // @decision(DL-111)
  const children = $derived(childIds(conversations));
  // The model the session is on: the log's newest selection, else its
  // launch's. @decision(DL-014)
  const model = $derived(currentModel(activity, s?.model, children));

  // Whether a turn is running, read out of the log already held rather
  // than asked of anything. Decides whether Interrupt is drawn.
  //
  // @decision(DL-059)
  //
  // Only the root's turns: a subagent ends turns of its own mid-way.
  // @decision(DL-111)
  const inFlight = $derived(turnInFlight(activity, children));
  const turnsSeenEnded = $derived(turnsEnded(activity, children));
  // @decision(DL-262)
  const compactingNow = $derived(compacting(activity, children));
  // Subagents still working, from the cards already drawn, said while
  // the agent's own turn is over.
  //
  // @decision(DL-144)
  const working = $derived(subagentsWorking(timelines, recordingStopped(activity)));
  // The working subagents the composer's status line opens. @decision(DL-265)
  const workingList = $derived(workingSubagents(tree));
  const subagentsShown = $derived(!inFlight && working > 0 ? ` · ${subagentsWord(working)}` : '');

  // Whether the conversation shows that the agent works. Not while it waits
  // for the reader or for its sandbox, nor for what the composer names.
  //
  // @decision(DL-317)
  const workingNow = $derived(
    viewing || asking || compactingNow || held.message || s?.state !== 'running' || tailClosed
      ? ''
      : showsWorking(blocks.at(-1), inFlight, now.getTime()),
  );

  // What the reader opened in the transcript. Held here, since the
  // outline takes the transcript's place for a while.
  const transcript = new TranscriptView();
  // The report open over the page. @decision(DL-063)
  let preview = $state<ReturnType<typeof ReportPreview>>();
  let previewOpen = $state(false);

  // The page runs edge to edge from `lg`, so what is drawn without a
  // session brings the page's own margins. @decision(DL-299)
  const margins =
    'lg:mx-auto lg:max-w-[var(--page-w)] lg:px-[var(--page-pad-x)] lg:py-[var(--main-pad-y)]';
  // The listing's word on who waits is as old as the row it came with, and
  // this page reads its own log. @decision(DL-307)
  const s = $derived(session.data?.attention ? { ...session.data, attention: undefined } : session.data);
  // spov sends synthetic messages only into a job's session, so in any
  // other one a synthetic is OpenCode's or a plugin's; in a job's, the
  // server names those that are. @decision(DL-173) @decision(DL-180)
  const jobSession = $derived(Boolean(s?.job));
  // The document title leads with the session's title when it has one.
  //
  // @decision(DL-151)
  const pageTitle = $derived(documentTitle(s));
  $effect(() => {
    document.title = pageTitle;
  });

  const variants = new SessionVariants(ref, () => (s?.state === 'running' ? (s.sandbox_id ?? '') : ''));

  // The job this session is running, if it is running one. A store
  // read, so polling it does not reset the idle clock.
  //
  // @decision(DL-057) @decision(DL-018)
  // Declared before the resource that sets it, so the `when` gate below
  // does not read a binding in its own initialiser.
  //
  // True only for DL-046's 501 (no supervisor on this deployment): any
  // other non-OK status must not set it, or a transient 502 would stop
  // the resource polling for good.
  let jobsUnsupported = $state(false);
  const jobs = resource(
    async (signal) =>
      unwrap(
        await api
          .GET('/api/v1/jobs', { params: { query: { session: ref } }, signal })
          .then((r) => {
            if (r.response.status === 501) jobsUnsupported = true;
            return r;
          }),
      ),
    { every: 10_000, when: () => askAgain },
  );
  if (kept?.jobs) jobs.data = kept.jobs as typeof jobs.data;
  // What was drawn from this tab's own store is read again as soon as the
  // page is seen, whatever the two resources' gates say, and so is what a
  // page read while it was being prepared.
  //
  // @decision(DL-302) @decision(DL-304)
  if (kept?.session || prerendering()) {
    $effect(() => {
      let here = true;
      void activated().then(() => {
        if (!here) return;
        void session.refresh();
        void jobs.refresh();
      });
      return () => (here = false);
    });
  }
  // Left for the next visit in this tab, unless the session is not the
  // reader's to see. @decision(DL-302)
  $effect(() => {
    const err = session.error;
    if (err instanceof ApiError && (err.status === 403 || err.status === 404)) dropSession(ref);
  });
  // This session's row is the one its title goes back to, however the page
  // was reached. @decision(DL-303)
  const openedId = $derived(session.data?.id);
  $effect(() => {
    const id = openedId;
    if (id) void activated().then(() => keepOpened(id));
  });
  $effect(() => {
    const leave = () => {
      if (session.data && !session.error) keepSession(session.data.id, { session: session.data, read: log.read, activity, jobs: jobs.data });
    };
    window.addEventListener('pagehide', leave);
    return () => window.removeEventListener('pagehide', leave);
  });
  // At most one: the filter is on a session, and a session has at most
  // one job.
  const job = $derived(jobs.data?.jobs?.[0]);
  let sawStopped = $state(false);
  // Treat the stream as already reopening on the render pass where a stopped
  // session moves to starting/running so `<Composer>` does not unmount across
  // `stopped` -> `starting`. @decision(DL-229)
  const tailClosed = $derived(log.ended && !followsAResume(log.ended, sawStopped, s?.state));

  // Where a new session is: booting, or live with the composer drawn
  // for the main conversation. @decision(DL-154) @decision(DL-229)
  const phase = $derived(
    viewing || tailClosed ? 'other' : s?.state === 'starting' ? 'starting' : composerShown(s?.state, tailClosed) ? 'live' : 'other',
  );
  const interactiveComposer = $derived(s ? composerInteractive(s.state, tailClosed, s.job != null) : false);
  const resumeComposer = $derived(
    Boolean(s && !interactiveComposer && s.resume && resumeOffered(s.state, s.resume) && !job),
  );
  const held = new HeldMessage(ref, echoes, () => ({
    state: s?.state,
    closed: tailClosed,
    job: s?.job != null,
    known: session.loaded,
    box: interactiveComposer || resumeComposer,
  }));
  const hasHistory = $derived(
    conversations.some((c) => (c.messages?.length ?? 0) > 0) || activity.length > 0,
  );
  const openWarnings = $derived(shownWarnings(log.warnings, blocks.length, phase !== 'other'));
  // Starting needs no transcript read: there is nothing to say yet either way.
  const ask = $derived(
    phase === 'starting' || log.hasRead ? openingAsk(blocks.length, phase, s?.job != null, hasHistory) : null,
  );

  // Whether asking again could learn anything. `jobs.loaded` covers the
  // ordinary session: a job's session is created with the job in one
  // transaction, so one that answered once with no job will never gain
  // one.
  //
  // @decision(DL-057) @decision(DL-045)
  const askAgain = $derived(
    !jobsUnsupported && (job !== undefined ? jobRunning(job) : !jobs.loaded),
  );

  // @decision(DL-057)
  const bar = $derived(s ? clockBar(s, job, now) : null);
  // End session. Its failure is held here, not in the control: a refusal
  // re-reads the page, which can withdraw the control, and the message has
  // to outlive it. The re-read is awaited, so the control stays pending
  // until the page shows the act's outcome.
  //
  // @decision(DL-057)
  let endFailure = $state<unknown>(undefined);
  async function reread(): Promise<void> {
    await Promise.all([session.refresh(), jobs.refresh()]);
  }
  const jobActs = new JobActs(() => job?.id ?? '', reread);
  // Resume, from this page or from anywhere else. A stopped session that
  // can resume is read again every 30 s, a store read; once it is
  // starting or running again the transcript and the log are reopened.
  //
  // @decision(DL-090) @decision(DL-018)
  let resumeFailure = $state<unknown>(undefined);
  async function resumeSession(): Promise<void> {
    resumeFailure = undefined;
    try {
      await resumed((body) => api.POST('/api/v1/sessions/{ref}/resume', { params: { path: { ref } }, body }));
    } catch (err) {
      resumeFailure = err;
    } finally {
      await reread();
    }
  }
  const watching = $derived(watchesForAResume(s?.state, s?.resume));
  $effect(() => {
    if (!watching) return;
    const t = setInterval(() => void session.refresh(), ResumeWatchEvery);
    return () => clearInterval(t);
  });
  $effect(() => {
    if (s?.state === 'stopped' || s?.state === 'failed') sawStopped = true;
  });
  $effect(() => {
    if (!followsAResume(log.ended, sawStopped, s?.state)) return;
    sawStopped = false;
    log.reopen();
  });
  async function endSession(): Promise<void> {
    endFailure = undefined;
    try {
      await ended(() => api.DELETE('/api/v1/sessions/{ref}', { params: { path: { ref } } }));
    } catch (err) {
      endFailure = err;
    } finally {
      await reread();
    }
  }

  // Where the reader is, and the conversation as its outline: the main
  // one's, one row for each message of theirs that the agent has read.
  //
  // @decision(DL-057) @decision(DL-313)
  const place: ReadingPlace = new ReadingPlace(
    () => blocks,
    () => outline.open,
  );
  const outline = new OutlineView(place, () => blocks, () => {
    if (sheet.open || sessionsSheet || previewOpen) return true;
    // Something open in the composer or over the page.
    const on = document.activeElement;
    return Boolean(
      dock.el?.querySelector('[aria-expanded="true"], [role="listbox"]') || on?.closest('[popover], [role="dialog"], dialog'),
    );
  });
  const outlined = $derived(!viewing && asked(activity, children) > 1);
  const turns = $derived(outline.open ? turnsOf(activity, children, inFlight && !tailClosed && s?.state === 'running') : []);
  // @decision(DL-312)
  const since = new SinceLeft(() => session.data?.id, () => activity, () => (viewing ? [] : blocks));

  // Switching view: the address is pushed (or read back on Back and
  // Forward) and the page changes what it draws from what it already
  // holds. The log is not reopened and nothing is requested. The window
  // and the tail latch start again, as for a page just opened.
  //
  // @decision(DL-113) @decision(DL-070) @decision(DL-057)
  function show(next: string): void {
    outline.open = false;
    if (next === agent) return;
    agent = next;
    sheet.open = false;
    void place.backToEnd();
  }
  function go(ev: MouseEvent, next: string): void {
    if (!isPlainClick(ev)) return;
    ev.preventDefault();
    if (next !== agent) history.pushState(null, '', viewHref(ref, next));
    show(next);
  }
  $effect(() => {
    const onPop = () => show(agentOf(location.search));
    window.addEventListener('popstate', onPop);
    return () => window.removeEventListener('popstate', onPop);
  });
  const dock = new Dock();
  const sheet = new DetailsSheet(() => wide);
  // From `lg` the page has a bar of its own and the details are a panel
  // that opens and closes. Whether it is that wide decides which of the
  // two places holds End session; the rest is CSS.
  //
  // @decision(DL-299)
  const wideWindow = new Media('(min-width: 64rem)', (matches) => {
    // The sheet is a panel there, and its page scrolls.
    if (matches) sheet.open = sessionsSheet = false;
  });
  const wide = $derived(wideWindow.matches);
  async function dismissEndFailure(): Promise<void> {
    endFailure = undefined;
    await tick();
    document.querySelector<HTMLElement>('[data-testid="end-session"]')?.focus();
  }
  // Whether both panels fit beside the reading column. @decision(DL-307)
  const roomy = new Media('(min-width: 80rem)');
  const panels = new Panels(() => roomy.matches);
  const detailsKind = $derived(s?.job ? 'job' : 'chat');
  const detailsOpen = $derived(panels.details(detailsKind));
  const sessionsOpen = $derived(panels.sessions(detailsKind));
  let sessionsSheet = $state(false);
  let othersWait = $state(0);
  let sessionsButton = $state<HTMLElement | null>(null);
  let column = $state<HTMLElement | null>(null);
  let panelButton = $state<HTMLElement | null>(null);
  // The layout changes once, and the column slides from where it was; the
  // panel's own slide is a CSS transition. Focus never stays in a panel
  // that has closed.
  async function togglePanel(which: 'sessions' | 'details'): Promise<void> {
    const left = column?.getBoundingClientRect().left;
    const holds = (id: string) => document.getElementById(id)?.contains(document.activeElement) ?? false;
    const [inDetails, inSessions] = [holds('session-details'), holds('other-sessions')];
    if (which === 'details') panels.toggleDetails(detailsKind);
    else panels.toggleSessions(detailsKind);
    await tick();
    if (column && left !== undefined) slideFrom(column, left);
    if (inDetails && !detailsOpen) panelButton?.focus();
    if (inSessions && !sessionsOpen) sessionsButton?.focus();
  }
  $effect(() => {
    if (!wide) return;
    const onKey = (e: KeyboardEvent) => {
      const which = isDetailsKey(e) ? 'details' : isSessionsKey(e) ? 'sessions' : undefined;
      if (!which || previewOpen || !s) return;
      e.preventDefault();
      if (!e.repeat) void togglePanel(which);
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });
</script>

{#if !resolved}
  <p class="m-0 text-soft {margins}">Loading…</p>
{:else if !ref}
  <p class="m-0 text-soft {margins}">No session was named. <a class="underline" href="/">Back to the list</a>.</p>
{:else if session.error}
  <div class={margins}><Problem error={session.error} what="this session" /></div>
{:else if s}
  <!-- Below `lg` the docked composer is the last thing on the page, so
       the main column's own bottom padding is taken back. From `lg` the
       page is edge to edge: the bar, then the reading column in what the
       details panel leaves. @decision(DL-106) @decision(DL-299) -->
  <div class="max-lg:-mb-[var(--main-pad-y)]">
    <!-- One End session, in the bar from `lg` and in the details below it.
         @decision(DL-057) @decision(DL-203) @decision(DL-299) -->
    {#snippet endControl()}
      {#if s && endable(s.state, jobs.loaded, job?.state, job?.sync?.held)}
        <ConfirmAct
          label="End session"
          question={endQuestion(s.ending)}
          yes="Yes, end it"
          run={endSession}
          testid="end-session"
          onask={() => (endFailure = undefined)}
        />
      {/if}
    {/snippet}

    <!-- From `lg`: the title, the state, End session and the details'
         button, in one bar that stays. @decision(DL-299) @decision(DL-151) -->
    <SessionBar
      {s}
      {now}
      {bar}
      change={detailsOpen ? undefined : pullRequests(job).find((d) => d.status === 'verified' && d.url)}
      {sessionsOpen}
      {detailsOpen}
      {othersWait}
      outline={outlined ? outline : undefined}
      end={wide ? endControl : undefined}
      {endFailure}
      ondismiss={dismissEndFailure}
      ontoggle={togglePanel}
      bind:sessionsButton
      bind:detailsButton={panelButton}
    />

    <!-- The reading column: as tall as the window below what is sticky
         above it, so the dock stands at its foot however little it holds,
         and one width whatever the details do. Its rows fill it.
         @decision(DL-154) @decision(DL-298) @decision(DL-299) -->
    <div class="{detailsOpen ? 'lg:pr-[var(--side-w)]' : ''} {sessionsOpen ? 'lg:pl-[var(--side-w)]' : ''}">
    <div
      bind:this={column}
      class="flex min-h-[calc(100dvh-var(--header-h)-var(--main-pad-y))] min-w-0 flex-col lg:mx-auto lg:min-h-[calc(100dvh-var(--stick-top))] lg:max-w-[calc(var(--read-w)+2rem)] lg:px-4 lg:pt-[var(--main-pad-y)] lg:[--log-w:100%]"
    >
      <!-- One block, so the transcript's margins collapse as they always
           have, while the column around it is a flex column.
           @decision(DL-154) -->
      <div class="transcript" style:--dock-h="{dock.height}px">
        <!-- Below `lg`: one slim bar that stays on screen, with the way back,
             the title, the state and the button for everything else. The
             page's own header has scrolled away by then.
             @decision(DL-106) -->
        <SessionBarPhone
          {s}
          {now}
          outline={outlined ? outline : undefined}
          sheet={sessionsSheet}
          onsheet={() => (sessionsSheet = true)}
          details={sheet.open}
          ondetails={sheet.toggle}
          bind:detailsButton={sheet.opener}
        />

        <!-- A subagent's view: the way back, its heading and its siblings.
             An id this session does not have is a quiet note over the main
             conversation. @decision(DL-113) -->
        {#if viewing}
          <SubagentBar
            session={s.name || s.id}
            trail={trailTo(tree, viewing)}
            siblings={siblingsOf(tree, viewing)}
            waiting={askingIn(scopeOf(tree, viewing)).length}
            href={(id) => viewHref(ref, id)}
            onview={go}
          />
        {:else if unknownAgent}
          <p class="{row} mb-6 text-md text-soft" data-testid="subagent-unknown">
            This session has no subagent with that id, so this is the main conversation.
          </p>
        {/if}

        {#if s.error}
          <div class="mb-6"><Problem error={new Error(s.error)} what="this session" /></div>
        {/if}

        {#if log.readError}
          <div class="mb-6"><Problem error={log.readError} what="the conversation" /></div>
        {/if}

        <!-- Dropped as soon as anything is on screen: a warning here
             describes the one-off transcript read, not the live stream,
             and must not outlive it. Derived rather than cleared, so it
             returns if a re-read on a gap finds the same thing again.
             @decision(DL-017) -->
        {#each openWarnings as warning (warning)}
          <div class="{row} mb-3">
            <p class="m-0 text-md text-gold-t">{warning}</p>
          </div>
        {/each}

        <!-- @decision(DL-070) -->
        {#if outline.open}
          <Outline {turns} {now} here={outline.here} morph={outline.morph} onopen={outline.leave} />
        {:else}
          <Transcript
            {ref}
            view={transcript}
            blocks={place.drawn.shown}
            hidden={place.drawn.hidden}
            onearlier={place.showEarlier}
            left={since.key && since.left ? { key: since.key, at: since.left.at } : undefined}
            {now}
            {arrivals}
            morph={outline.morph}
            {jobSession}
            working={workingNow}
            open={composerShown(s.state, log.ended)}
            {asks}
            held={held.message ? { key: messageKey(held.message.key), cancel: held.withdraw } : undefined}
            cancelling={cancelling.ids}
            oncancel={cancelling.cancel}
            images={keptImages}
            kids={timelines.children}
            {askingIn}
            href={(id) => viewHref(ref, id)}
            onview={go}
            onjump={place.toAsk}
            oninplace={place.inPlace}
          />
        {/if}

        <!-- The warnings above already say when nothing was recorded and
             why, so this is only for a session that was recorded and had
             nothing to say. -->
        {#if log.hasRead && blocks.length === 0 && openWarnings.length === 0 && !ask}
          <div class={row}>
            <p class="m-0 text-soft">
              {viewing ? 'Nothing has been recorded from this subagent yet.' : 'Nothing has been said in this session yet.'}
            </p>
          </div>
        {/if}

        {#if since.left && since.untold && !viewing && !outline.open}
          <CatchUp
            since={since.events}
            left={since.left.at}
            {now}
            state={s.state === 'starting' ? 'starts' : s.state !== 'running' || tailClosed ? 'over' : asking ? 'asks' : inFlight ? 'works' : 'waits'}
            onread={since.key ? () => since.read(place) : undefined}
            onclose={() => (since.caughtUp = true)}
          />
        {/if}

        {#if !log.connected}
          <div class="{row} mt-4">
            <StateMark class="text-md" mark={log.ended ? 'stop' : 'wait'} word={log.ended ? 'Recording ended' : 'Not live, reconnecting'} />
          </div>
        {/if}

        {#if log.tailError}
          <div class="mt-4 max-w-[var(--log-w)]"><Problem error={log.tailError} what="the activity tail" /></div>
        {/if}

        {#if cancelling.failure}
          <div class="mt-4"><Problem error={cancelling.failure} what="cancelling that message" /></div>
        {/if}
        {#if held.failure}
          <div class="mt-4"><Problem error={held.failure} what="that message" /></div>
        {/if}
        <!-- @decision(DL-314) -->
        {#if held.neverSent}
          <div class="mt-4 max-w-[var(--log-w)] text-md" data-testid="never-sent">
            <p class="m-0 text-soft">The session ended before this was sent:</p>
            <p class="m-0 mt-1 whitespace-pre-wrap [overflow-wrap:anywhere]">{held.neverSent}</p>
          </div>
        {/if}

      </div>

      <!-- A live session with nothing in it yet asks what to work on,
           in the space above the dock. @decision(DL-154) -->
      {#if ask}
        <div class="{row} flex flex-col justify-center flex-1 py-10 text-center" data-testid="opening-ask" role="status">
          <p class="m-0 inline-flex items-center gap-2.5 self-center text-lg font-medium text-ink">
            {#if ask.busy}
              <span
                class="size-4 shrink-0 animate-spin rounded-full border-2 border-rule-2 border-t-olive motion-reduce:animate-none"
                aria-hidden="true"
              ></span>
            {/if}
            {ask.ask}
          </p>
          <p class="m-0 mt-1.5 text-md text-soft">{ask.hint}</p>
        </div>
      {/if}

      <!-- The composer is docked to the foot of the window, as in any chat,
           and rides above a phone's keyboard. A rule above it says that
           there is text beneath: always on a phone, and from `lg` while
           the page is not at its end. Its z-index sits over the bar's and
           below the header menu (z-20) and the full-screen sheets (z-30),
           so popovers that open upward from it are whole.
           @decision(DL-106) @decision(DL-229) @decision(DL-231) @decision(DL-298) -->
      <div
        class="sticky bottom-0 z-[15] mt-auto {viewing || interactiveComposer || resumeComposer
          ? `border-t pt-2 max-lg:-mx-[var(--page-pad-x)] max-lg:border-rule max-lg:bg-raised max-lg:px-[var(--page-pad-x)] max-lg:pb-[calc(0.5rem+env(safe-area-inset-bottom))] lg:-mx-2 lg:bg-paper lg:px-2 lg:pb-4 ${place.atEnd ? 'lg:border-transparent' : 'lg:border-rule'}`
          : ''}"
        bind:this={dock.el}
        data-testid="dock"
      >
      <!-- Shown whenever the reader is not AT the end, measured fresh, not
           whenever the latch is released, since content growth moves the
           end without a scroll event, and never while the page follows,
           which is already on its way there (DL-163). It rides on the dock,
           before the composer, whose popovers paint over it. A press takes
           no focus from the composer, so a phone's keyboard stays up while
           the page jumps.
           @decision(DL-057) @decision(DL-155) @decision(DL-298) -->
      {#if !place.atEnd && !outline.open}
        <div class="pointer-events-none absolute inset-x-0 bottom-full pb-3 text-center">
          <button
            type="button"
            onmousedown={(e) => e.preventDefault()}
            onclick={place.toEnd}
            class="{secondarySmall} pointer-events-auto shadow-sm"
          >
            <Icon name="down" class="size-3.5" />
            Jump to latest
          </button>
        </div>
      {/if}
      {#if viewing}
        <!-- No composer, no Interrupt and no Resume: a message goes to the
             main conversation (DL-109), and a send that appeared here
             would read as one to the subagent. @decision(DL-113) -->
        <p class="{row} m-0 py-1 text-md text-soft" data-testid="subagent-readonly">
          You are reading a subagent. Messages go to
          <a class="underline" href={viewHref(ref)} onclick={(ev) => go(ev, '')}>the main conversation</a>.
        </p>
      {:else if interactiveComposer || resumeComposer}
        <!-- One composer across stopped (resumable), starting and running so
             typed text and focus survive the transition. @decision(DL-229) @decision(DL-165) -->
        <Composer
          {ref}
          starting={interactiveComposer && s.state === 'starting'}
          queued={held.message !== null}
          onQueueStart={held.hold}
          restored={held.restored}
          onRestoredConsumed={() => (held.restored = null)}
          inFlight={interactiveComposer ? inFlight : false}
          working={interactiveComposer ? working : 0}
          workingSubagents={interactiveComposer ? workingList : []}
          onview={go}
          compacting={interactiveComposer ? compactingNow : false}
          turnsEnded={interactiveComposer ? turnsSeenEnded : 0}
          asking={interactiveComposer ? asking : false}
          model={interactiveComposer ? model : undefined}
          variants={interactiveComposer ? variants.list : undefined}
          onVariantsStale={interactiveComposer ? variants.read : undefined}
          jobKnown={jobs.loaded}
          jobState={interactiveComposer ? job?.state : undefined}
          jobId={interactiveComposer ? job?.id : undefined}
          onEcho={echoes.track}
          onJobChanged={() => void jobs.refresh()}
          resume={resumeComposer ? (s.resume ?? undefined) : undefined}
          onResumed={reread}
          sandbox={interactiveComposer && s.state === 'running' ? (s.sandbox_id ?? '') : ''}
          {sent}
        />
      {/if}
      </div>
    </div>

    </div>

    <!-- @decision(DL-307) -->
    <OtherSessions
      here={s.id}
      {now}
      {wide}
      open={sessionsOpen}
      sheet={sessionsSheet}
      onclose={() => (sessionsSheet = false)}
      bind:waiting={othersWait}
    />

    <!-- Below `lg` it is the sheet the title bar opens, full screen over
         the page; from `lg` it is a panel at the window's edge, which
         slides out of it by a transform and scrolls by itself. One element,
         so the page holds a single copy of every control in it. Groups are
         set apart by space, not rules.
         @decision(DL-057) @decision(DL-106) @decision(DL-299) -->
    {#if sheet.open && !sheet.leaving}<div class="fixed inset-0 z-[29] bg-black/35 lg:hidden" aria-hidden="true" transition:dim></div>{/if}
    <aside
      id="session-details"
      class="{sheet.open
        ? 'max-lg:fixed max-lg:inset-0 max-lg:z-30 max-lg:flex max-lg:overflow-y-auto max-lg:bg-paper max-lg:px-4 max-lg:pb-10'
        : 'max-lg:hidden'} flex-col gap-7 text-md lg:fixed lg:top-[var(--stick-top)] lg:right-0 lg:bottom-0 lg:z-[11] lg:flex lg:w-[var(--side-w)] lg:overflow-y-auto lg:border-l lg:border-rule lg:bg-paper lg:p-4 lg:motion-safe:transition-[translate,visibility] lg:motion-safe:duration-[var(--t-grow)] lg:motion-safe:ease-[var(--ease-settle)] {detailsOpen
        ? ''
        : 'lg:invisible lg:translate-x-full'}"
      aria-label="About this session"
    >
      <div
        class="sticky top-0 z-10 -mx-4 -mb-3 flex items-center justify-between gap-3 border-b border-rule bg-raised px-4 py-2 lg:hidden"
      >
        <span class="text-base font-semibold">Session details</span>
        <button type="button" bind:this={sheet.closer} class={secondary} onclick={sheet.close}>Close</button>
      </div>
      {#if bar}<ClockStrip {bar} />{/if}
      <!-- The session by its name, which the bar has only when there is no
           title. @decision(DL-151) -->
      <section>
        <h2 class="m-0 mb-1 text-base font-semibold [overflow-wrap:anywhere]">
          {s.name || s.id}
        </h2>
        <StateMark mark={sessionMark(s.state)} word={stateWord(s.state)} />
        {#if !wide}
          <div class="mt-3 empty:hidden">{@render endControl()}</div>
          {#if endFailure}
            <div class="mt-3"><Problem error={endFailure} what="ending the session" /></div>
          {/if}
        {/if}
        <!-- @decision(DL-090) -->
        {#if s.resume && resumeOffered(s.state, s.resume)}
          <div class="mt-3">
            <ConfirmAct
              label="Resume"
              question={resumeQuestion(s.resume)}
              yes="Resume"
              no="Not now"
              tone="safe"
              run={resumeSession}
              testid="resume-session"
            />
          </div>
        {/if}
        {#if resumeFailure}
          <div class="mt-3"><Problem error={resumeFailure} what="resuming the session" /></div>
        {/if}
      </section>

      {#if tree.order.length > 0}
        <SubagentList list={sidebarSubagents} {viewing} href={(id) => viewHref(ref, id)} onview={go} />
      {/if}

      {#if job}
        <JobSummary {job} working={subagentsShown} onread={(report, from) => void preview?.open(report, from)} acts={jobActs} />
      {/if}

      <SessionFacts {s} {now} />
    </aside>
  </div>

{:else}
  <p class="text-soft">Loading…</p>
{/if}

<!-- Outside the branches above, so that an open report is still there when
     the session could not be read for a moment. -->
<ReportPreview
  bind:this={preview}
  bind:showing={previewOpen}
  drawn={s !== undefined && !session.error}
  {job}
  onexpired={() => void jobs.refresh()}
/>
