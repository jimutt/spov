<script lang="ts">
  // One session: its state, what it was asked for, and its conversation.
  // Reads from the store, not the sandbox.
  //
  // @decision(DL-058) @decision(DL-018) @decision(DL-057) @decision(DL-106) @decision(DL-113)
  import { schedulePage } from '../lib/schedule';
  import { tick, untrack } from 'svelte';
  import { SvelteSet } from 'svelte/reactivity';
  import { ApiError, api, unwrap } from '../lib/api/client';
  import { logStream, steadyConnection, type LogEvent } from '../lib/api/live';
  import { resource } from '../lib/resource.svelte';
  import {
    GoalLimit,
    clip,
    clock,
    clockBar,
    credentialLine,
    routedCredentialLine,
    routedCredentialTag,
    credentialTag,
    duration,
    age,
    gateMark,
    gateName,
    jobMark,
    jobWord,
    jobRunning,
    kindName,
    lifetime,
    listState,
    money,
    documentTitle,
    repoLine,
    repoNames,
    sessionHeadline,
    sentence,
    sessionMark,
    sessionSettling,
    speaker,
    stateWord,
    verdictSummary,
    wallClock,
    envRows,
  } from '../lib/format';
  import {
    blocksOf,
    buildTimelines,
    condense,
    messageKey,
    noteText,
    pendingAskIds,
    seamText,
    dividerLabel,
    dividerTimes,
    childIds,
    renamesMain,
    shownWarnings,
    openingAsk,
    stopNote,
    timeDividers,
    trimBlankLines,
    withLoggedChildren,
    recordingStopped,
    compactionLabel,
    compactionFailure,
  } from '../lib/timeline';
  import type { Conversation } from '../lib/timeline';
  import { Tail, atBottom } from '../lib/tail';
  import { earlier, earlierLabel, held, windowOf, type Start } from '../lib/transcriptwindow';
  import { hasMarkup, render } from '../lib/markdown';
  import {
    STATUS_WORDS,
    changeNounOf,
    deliverableMark,
    expiredLine,
    fileURL,
    imageSource,
    missingImage,
    pullRequestName,
    pullRequests,
    reports,
    reportsExpired,
    syncState,
    sizeText,
    type Deliverable,
  } from '../lib/deliverables';
  import {
    WaitingNoteDelay,
    type Echo,
    type EchoTrack,
    Failed,
    cancel,
    composerInteractive,
    composerShown,
    dragDismisses,
    inboxClosed,
    queuedNote,
    echoNote,
    send,
    touchFirst,
    turnInFlight,
    turnsEnded,
    unseen,
    compacting,
  } from '../lib/steer';
  import {
    CancelQuestion,
    DiscardQuestion,
    endQuestion,
    cancellable,
    discardable,
    endable,
    ended,
  } from '../lib/jobcontrols';
  import { askStates, pendingAsks } from '../lib/asks';
  import {
    ResumeWatchEvery,
    followsAResume,
    resumed,
    resumeOffered,
    resumeQuestion,
    watchesForAResume,
  } from '../lib/resume';
  import { currentModel } from '../lib/modelpick';
  import { VariantsRetries, VariantsRetryMs, type ModelVariants } from '../lib/reasoning';
  import { stateMark, stateWord as subagentWord, subagentsWord, subagentsWorking } from '../lib/subagent';
  import {
    agentOf,
    askingSessions,
    isPlainClick,
    scopeOf,
    siblingsOf,
    sidebarList,
    subagentTree,
    type SubagentNode,
    trailTo,
    viewHref,
    workingSubagents,
  } from '../lib/subagentview';
  import { isDetailsKey, slideFrom } from '../lib/details.svelte';
  import { Panels, isSessionsKey } from '../lib/sessionspanel.svelte';
  import { Glance, leave, leftOff, type LeftOff } from '../lib/leftoff';
  import { asked, happened, turnsOf } from '../lib/turns';
  import CatchUp from './CatchUp.svelte';
  import OtherSessions from './OtherSessions.svelte';
  import Outline from './Outline.svelte';
  import { Grow, Settle, Travel, type Lift, arrive, dim, land, liftFrom, ms, sheetFrom, unroll } from '../lib/motion';
  import After from './After.svelte';
  import { FirstFor, activated, dropFirst, dropSession, keepOpened, keepSession, keptBy, keptFirst, keptSession, onOtherUser, prerendering } from '../lib/kept';
  import { goBack, type NavigationLike } from '../lib/wayback';
  import AskCard from './AskCard.svelte';
  import EventRun from './EventRun.svelte';
  import { lockScroll } from '../lib/scrolllock';
  import SubagentBar from './SubagentBar.svelte';
  import SubagentCard from './SubagentCard.svelte';
  import SubagentPrompt from './SubagentPrompt.svelte';
  import Composer from './Composer.svelte';
  import ConfirmAct from './ConfirmAct.svelte';
  import Icon from './Icon.svelte';
  import InjectedMessage from './InjectedMessage.svelte';
  import SkillChips from './SkillChips.svelte';
  import Attachments from './Attachments.svelte';
  import { SentImages, shown } from '../lib/attachments';
  import InfoToggle from './InfoToggle.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import { link, primary, secondary, secondarySmall, textButton } from './ui';
  import { copyText } from '../lib/serviceaccounts';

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

  // Raw, not proxied: both are only ever replaced whole, and a deep
  // proxy over a long conversation makes every read of it a trap.
  //
  // @decision(DL-070)
  let read = $state.raw<Conversation[]>(kept?.read ?? []);
  let warnings = $state<string[]>([]);
  let transcriptError = $state<unknown>(undefined);
  let readTranscript = $state(kept?.read !== undefined);
  // @decision(DL-058) @decision(DL-070)
  let activity = $state.raw<LogEvent[]>(kept?.activity ?? []);
  // The conversations read, and any subagent the log has named since.
  //
  // @decision(DL-144)
  const conversations = $derived(withLoggedChildren(read, activity));
  let connected = $state(true);
  // @decision(DL-018)
  let tailEnded = $state(false);
  let tailError = $state<unknown>(undefined);

  // Messages this browser has sent and the session has not said back.
  // Held here, not in the composer: an echo sorts, keys and renders as
  // the message it is about to become, on this transcript.
  //
  // @decision(DL-059)
  let echoes = $state<Echo[]>([]);
  // The message on its way out of the composer, for its bubble to pick up.
  // @decision(DL-310)
  let lift: Lift | undefined;
  let flying: string | undefined;
  function landingAt(node: HTMLElement, key: string): void {
    if (lift?.key !== key) return;
    const from = lift;
    lift = undefined;
    land(node, from);
  }
  // Blocks that arrive at the end of an open page rise into place. Those
  // read with the page, drawn by "Show earlier", of another view or drawn
  // again are just there.
  // @decision(DL-309)
  const drawnBefore = new Set<string>();
  let drawnView: string | undefined;
  let stillUntil = 0;
  function arriving(node: HTMLElement, { key, last }: { key: string; last: boolean }): void {
    if (viewing !== drawnView) {
      drawnView = viewing;
      stillUntil = performance.now() + 400;
    }
    if (drawnBefore.has(key)) return;
    drawnBefore.add(key);
    if (last && !landing && performance.now() > stillUntil && flying !== key) arrive(node);
  }
  const track: EchoTrack = {
    open: (e: Echo) => {
      startSendFailure = undefined;
      outline = false;
      caughtUp = true;
      // One held until the sandbox is up stays where it is. @decision(DL-229)
      lift = e.waiting ? undefined : liftFrom(messageKey(e.key));
      flying = lift?.key;
      echoes = [...echoes, e];
      void followSend();
    },
    sent: (key: string, id: string) =>
      (echoes = echoes.map((e) => (e.key === key ? { ...e, id, sending: false } : e))),
    failed: (key: string) => (echoes = echoes.filter((e) => e.key !== key)),
  };
  // Reconciled by filtering on every render, never removed on arrival:
  // pruning it in an effect would re-dirty its own dependency.
  //
  // @decision(DL-059)
  // The images this page sent, by message id, for the page's life.
  // @decision(DL-206)
  const sent = new SentImages();
  let sentVersion = $state(0);
  $effect(() => sent.subscribe(() => sentVersion++));
  const keptImages = (id: string | undefined) => (sentVersion, sent.get(id));

  const echoing = $derived(
    unseen(echoes, conversations, activity).map((e) => ({
      key: e.key,
      id: e.id,
      at: e.at,
      text: e.text,
      note: echoNote(e),
      // @decision(DL-212)
      ...(e.skills?.length ? { skills: e.skills } : {}),
      // @decision(DL-206)
      ...(e.images ? { images: e.images } : {}),
    })),
  );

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

  // Reads can overlap — mount, a break, and the end of the stream all
  // trigger one — and they finish in whatever order the network gives
  // them. Only the newest may write, or a slow earlier answer overwrites
  // a newer one.
  let reading = 0;

  /** loadTranscript reads the conversation. Called on mount, after a
   *  break, and once when the stream ends — never on a timer. */
  async function loadTranscript(signal: AbortSignal): Promise<void> {
    const mine = ++reading;
    try {
      const body = await unwrap(
        await api.GET('/api/v1/sessions/{ref}/messages', { params: { path: { ref } }, signal }),
      );
      if (signal.aborted || mine !== reading) return;
      read = (body?.conversations ?? []) as Conversation[];
      warnings = body?.warnings ?? [];
      transcriptError = undefined;
      readTranscript = true;
    } catch (err) {
      if (!signal.aborted && mine === reading) transcriptError = err;
    }
  }

  $effect(() => {
    if (!ref) return;
    const ctl = new AbortController();
    void loadTranscript(ctl.signal);
    return () => ctl.abort();
  });

  // Batches a burst of replayed frames into one update on the following
  // macrotask, rather than re-sorting and re-grouping per frame.
  //
  // @decision(DL-058)
  let pending: LogEvent[] = [];
  let flush = 0;
  function absorb(ev: LogEvent): void {
    pending.push(ev);
    if (flush) return;
    flush = setTimeout(() => {
      flush = 0;
      // A rename of the main conversation re-reads the session once per
      // batch, for its title. @decision(DL-151)
      const renamed = renamesMain(pending);
      activity = [...activity, ...pending];
      pending = [];
      if (renamed) void session.refresh();
    }, 0) as unknown as number;
  }

  // Bumped when a resumed session's log is reopened; the stream starts
  // again after the last position the page holds. @decision(DL-090)
  let streamEpoch = $state(0);
  $effect(() => {
    if (!ref) return;
    void streamEpoch;
    const after = untrack(() => activity.at(-1)?.pos);
    const ctl = new AbortController();
    void (async () => {
      // A page nobody sees yet holds no stream. @decision(DL-304)
      await activated();
      if (ctl.signal.aborted) return;
      for await (const ev of logStream(ref, {
        signal: ctl.signal,
        after,
        onConnected: steadyConnection((c) => (connected = c), ctl.signal),
        onGap: () => {
          // @decision(DL-058)
          void loadTranscript(ctl.signal);
        },
        onEnded: () => {
          // @decision(DL-018)
          tailEnded = true;
          void loadTranscript(ctl.signal);
          // The row is polled only while it is starting, so without
          // this the header keeps saying `running` after the sandbox
          // has gone. @decision(DL-017)
          void session.refresh();
        },
      })) {
        absorb(ev);
      }
    })().catch((err) => {
      // The page keeps whatever it already read, but a tail that broke
      // for good must say so: silence there reads as "still live".
      if (!ctl.signal.aborted) tailError = err;
    });
    return () => {
      ctl.abort();
      clearTimeout(flush);
      flush = 0;
      pending = [];
    };
  });

  // Nothing kept for one user is shown to the next. The log is opened again
  // from its start, not from where the kept one ended. @decision(DL-302)
  $effect(() =>
    onOtherUser(() => {
      session.data = undefined;
      jobs.data = undefined;
      read = [];
      activity = [];
      streamEpoch++;
      void session.refresh();
      void jobs.refresh();
      void loadTranscript(new AbortController().signal);
    }),
  );

  /**
   * The conversation and the live stream laid on one timeline, with
   * consecutive structural events grouped into folded runs. Plumbing is
   * dropped and each tool call joined into one line first.
   *
   * @decision(DL-058)
   */
  const timelines = $derived(buildTimelines(conversations, activity, echoing, inboxEnded));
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
  const unknownAgent =$derived(agent !== '' && readTranscript && viewing === '');
  const blocks = $derived(blocksOf(condense(viewing ? (timelines.children.get(viewing) ?? []) : timelines.entries)));

  // Only a window of the newest blocks is drawn. It slides while the
  // page follows the tail and is held once the reader leaves the end.
  //
  // @decision(DL-070)
  let start = $state<Start>(undefined);
  const windowed = $derived(windowOf(blocks, start));

  // A queued message can no longer be read once the session has ended or
  // its job's run is over: it is then drawn as not processed.
  //
  // @decision(DL-048) @decision(DL-019)
  const inboxEnded = $derived(inboxClosed(s?.state, tailEnded, job?.state));

  // Every ask's status, from the log; a pending one on a session that has
  // ended reads as not answered.
  //
  // @decision(DL-020)
  const asks = $derived(askStates(activity, inboxEnded));
  const asking = $derived(pendingAsks(asks) > 0);
  // The asks a subagent's card counts: the ones raised in its own
  // conversation or any under it, which stay in this list so they can be
  // answered. A press on the badge scrolls to the first.
  //
  // @decision(DL-112) @decision(DL-020)
  const askingIn = (scope: string[]) => pendingAskIds(timelines.entries, asks, scope);
  function jumpToAsk(id: string) {
    const el = Array.from(document.querySelectorAll<HTMLElement>('[data-ask-id]')).find((e) => e.dataset.askId === id);
    el?.scrollIntoView?.({ block: 'center', behavior: 'smooth' });
  }
  // The subagents' conversations, whose frames are not the root's.
  // @decision(DL-111)
  const children = $derived(childIds(conversations));
  // The model the session is on: the log's newest selection, else its
  // launch's. @decision(DL-014)
  const model = $derived(currentModel(activity, s?.model, children));

  // Cancelling a queued message. Whether it was still waiting is read from
  // the log, so the row says "Cancelling…" until the log says either way.
  //
  // @decision(DL-019)
  const cancelling = new SvelteSet<string>();
  let messageCancelFailure = $state<unknown>(undefined);
  async function cancelQueued(id: string) {
    if (cancelling.has(id)) return;
    cancelling.add(id);
    messageCancelFailure = undefined;
    try {
      await cancel(id, (msg) =>
        api.DELETE('/api/v1/sessions/{ref}/messages/{id}', { params: { path: { ref, id: msg } } }),
      );
    } catch (err) {
      cancelling.delete(id);
      messageCancelFailure = err;
    }
  }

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

  // Runs the reader opened, by the run's stable key. Expanding reads
  // only from what the page already holds: no request, and nothing that
  // touches a sandbox.
  const expanded = new SvelteSet<string>();
  // Opening a run or a subagent's card in place stops the page following
  // its end, or the page would carry the pressed line away as the new
  // lines open below it. Folding it takes the follow up again if that
  // leaves the page at its end.
  //
  // @decision(DL-301) @decision(DL-070)
  function inPlace(opening: boolean): void {
    const el = scroller();
    if (opening) {
      tail.release();
      start = held(blocks, start);
    } else if (el && atBottom(el)) {
      tail.following = true;
      start = undefined;
    }
    anchoring();
    measure();
  }

  /**
   * markdownFor renders one message's text, or null when it has no
   * markup and the plain text will do. Memoised on the source text: the
   * template asks twice per message and the timeline re-renders on
   * every arriving frame.
   *
   * @decision(DL-063)
   */
  let previewOpen = $state(false);
  // Whether the pointer went down on the backdrop rather than inside
  // the panel. See the click handler.
  let backdropPress = false;
  // The element focus returns to when the preview closes, so a reader
  // who opened it from the keyboard is put back where they were rather
  // than at the top of the document.
  let previewOpener: HTMLElement | null = null;
  let previewPanel = $state<HTMLElement | null>(null);
  // The report being read, its body once fetched, and why it could not
  // be. A body is fetched only when its preview opens, from the file
  // endpoint: no job view carries one.
  //
  // @decision(DL-051)
  let previewing = $state<Deliverable | undefined>(undefined);
  let previewBody = $state('');
  let previewFailed = $state('');
  // The report's files expired while the page was open. @decision(DL-236)
  let previewExpired = $state(false);
  // What the last press of the preview's Copy came to. @decision(DL-288)
  let previewCopied = $state<'' | 'copied' | 'failed'>('');
  // Counts report opens, so a fetch can tell it is no longer the latest.
  let previewSeq = 0;
  // The report as sanitised HTML, rendered only while the preview is
  // open. Its images resolve to the job's own collected files.
  //
  // @decision(DL-063)
  // Keyed on the job's id, a string: the job object is re-parsed on
  // every poll, and a 10 MiB report must not re-render every 10 s.
  const previewJobID = $derived(job?.id ?? '');
  const reportHTML = $derived(
    previewOpen && previewBody && previewJobID
      ? render(previewBody, imageSource(previewJobID, window.location.origin))
      : null,
  );

  // openReport fetches one report's body and opens the preview on it.
  //
  // @decision(DL-051)
  async function openReport(d: Deliverable, opener: HTMLElement) {
    if (!job || !d.path) return;
    previewing = d;
    previewBody = '';
    previewFailed = '';
    previewExpired = false;
    previewCopied = '';
    previewOpener = opener;
    previewOpen = true;
    // A body that arrives after another report was opened, or after the
    // preview closed, is dropped.
    const seq = ++previewSeq;
    const current = () => previewOpen && seq === previewSeq;
    try {
      const r = await fetch(new URL(fileURL(job.id, d.path), window.location.origin), { credentials: 'same-origin' });
      // @decision(DL-236)
      if (r.status === 410) {
        if (current()) previewExpired = true;
        void jobs.refresh();
        return;
      }
      if (!r.ok) throw new Error(`the report could not be read (${r.status})`);
      const body = await r.text();
      if (current()) previewBody = body;
    } catch (e) {
      if (current()) previewFailed = e instanceof Error ? e.message : String(e);
    }
  }

  // copyReport copies the open report's Markdown as the agent wrote it,
  // not the rendered text.
  //
  // @decision(DL-288)
  async function copyReport() {
    const seq = previewSeq;
    const ok = await copyText(previewBody, navigator.clipboard);
    if (seq === previewSeq) previewCopied = ok ? 'copied' : 'failed';
  }

  const rendered = new Map<string, string | null>();
  function markdownFor(text: string | undefined): string | null {
    const source = text ?? '';
    if (!source) return null;
    if (rendered.has(source)) return rendered.get(source) ?? null;
    const html = hasMarkup(source) ? render(source) : null;
    rendered.set(source, html);
    return html;
  }

  // One row of the transcript: a single column, so every kind of row
  // caps at the same --log-w. Who spoke is in the layout, and who and
  // when are under each message, shown on hover, focus or tap.
  //
  // @decision(DL-058) @decision(DL-057)
  const row = 'max-w-[var(--log-w)]';
  // The page runs edge to edge from `lg`, so what is drawn without a
  // session brings the page's own margins. @decision(DL-299)
  const margins =
    'lg:mx-auto lg:max-w-[var(--page-w)] lg:px-[var(--page-pad-x)] lg:py-[var(--main-pad-y)]';
  const revealed = new SvelteSet<string>();
  function toggleDetails(key: string) {
    // A tap that ends a text selection is not a request for details.
    if (typeof window !== 'undefined' && window.getSelection()?.toString()) return;
    if (revealed.has(key)) revealed.delete(key);
    else revealed.add(key);
  }
  const details = (key: string) =>
    `mt-1 text-xs text-faint tabular-nums transition-opacity duration-150 ${
      revealed.has(key) ? 'opacity-100' : 'opacity-0 group-hover:opacity-100 group-focus-within:opacity-100'
    }`;
  // @decision(DL-058)
  // Over the drawn window, so its first block has its quiet time.
  // @decision(DL-058) @decision(DL-070)
  const dividers = $derived(timeDividers(windowed.shown, now));
  const sessionDividerTimes = $derived(dividerTimes(windowed.shown, now));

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
  const life = $derived(s ? lifetime(s, now) : undefined);

  // The reasoning modes the running session's sandbox lists: read once
  // per sandbox, at the page's level so a composer drawn again asks for
  // nothing, and while none are read again now and then, a bounded
  // number of times. A store read.
  //
  // @decision(DL-161) @decision(DL-018)
  const variantsSandbox = $derived(s?.state === 'running' ? (s.sandbox_id ?? '') : '');
  let variants = $state<ModelVariants | undefined>(undefined);
  // Reads are numbered, so an older answer never replaces a newer one.
  let variantReads = 0;
  async function readVariants() {
    const n = ++variantReads;
    try {
      const body = await unwrap(await api.GET('/api/v1/sessions/{ref}/model-variants', { params: { path: { ref } } }));
      if (n === variantReads && body) variants = body;
    } catch {
      // No list, no reasoning choice.
    }
  }
  $effect(() => {
    if (!variantsSandbox) return;
    variants = undefined;
    void readVariants();
    // Only a read made counts: a hidden tab's ticks ask for nothing.
    let tries = 0;
    const timer = setInterval(() => {
      if (untrack(() => variants?.read) || tries >= VariantsRetries) {
        clearInterval(timer);
        return;
      }
      if (document.visibilityState !== 'visible') return;
      tries++;
      void readVariants();
    }, VariantsRetryMs);
    return () => clearInterval(timer);
  });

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
      if (session.data && !session.error) keepSession(session.data.id, { session: session.data, read, activity, jobs: jobs.data });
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
  const tailClosed = $derived(tailEnded && !followsAResume(tailEnded, sawStopped, s?.state));

  // One message held in browser memory while an interactive session's
  // sandbox is starting, dispatched automatically once it runs.
  //
  // @decision(DL-229)
  let queuedStart = $state<{ key: string; text: string } | null>(null);
  let restored = $state<{ seq: number; text: string; key?: string } | null>(null);
  let restoreSeq = 0;
  let startSendFailure = $state<unknown>(undefined);

  function queueStart(words: string, key: string): void {
    startSendFailure = undefined;
    queuedStart = { key, text: words };
    track.open({ key, id: key, text: words.trim(), at: Date.now(), sending: false, waiting: true });
  }

  // What the page that started this session was told to say first. Kept
  // until the sandbox has it, so a reload tries again under one id. It is
  // sent by itself only into the run it was written for: a session that
  // ended meanwhile, or one found long after, gives it back as a draft.
  //
  // @decision(DL-314)
  const first = ref ? keptFirst(ref) : undefined;
  let handedOver = false;
  let neverSent = $state('');
  $effect(() => {
    const state = s?.state;
    // What the server says now, not what the tab kept.
    if (!first || handedOver || !session.loaded || !state || s?.job) return;
    handedOver = true;
    if ((state === 'starting' || state === 'running') && Date.now() - first.at < FirstFor) {
      void activated().then(() => queuedStart ?? queueStart(first.text, first.key));
      return;
    }
    dropFirst(ref);
    untrack(() => giveBack(first.text));
  });
  /** Into the box, or onto the page where there is none. */
  function giveBack(text: string): void {
    if (interactiveComposer || resumeComposer) restored = { seq: ++restoreSeq, text };
    else neverSent = text;
  }

  function cancelQueuedStart(): void {
    dropFirst(ref);
    if (!queuedStart) return;
    const { key, text } = queuedStart;
    queuedStart = null;
    track.failed(key);
    restored = { seq: ++restoreSeq, text };
  }

  $effect(() => {
    const item = queuedStart;
    if (!item) return;
    const state = s?.state;
    if (state === 'running' && !tailClosed) {
      queuedStart = null;
      untrack(() => {
        const dispatchTrack: EchoTrack = {
          open: (e) => {
            echoes = echoes.some((x) => x.key === e.key)
              ? echoes.map((x) => (x.key === e.key ? e : x))
              : [...echoes, e];
          },
          sent: track.sent,
          failed: track.failed,
        };
        void send(
          item.text,
          'steer',
          (body) => api.POST('/api/v1/sessions/{ref}/messages', { params: { path: { ref } }, body }),
          dispatchTrack,
          item.key,
          () => item.key,
        ).then(() => dropFirst(ref), (err) => {
          // Kept unless it was refused for good: a page that is left in
          // the middle of this ends up here too.
          const again = err instanceof Failed && err.replay !== '';
          if (!again) dropFirst(ref);
          startSendFailure = err instanceof Failed ? err.cause : err;
          restored = { seq: ++restoreSeq, text: item.text, ...(again ? { key: item.key } : {}) };
        });
      });
      return;
    }
    if (state === 'stopped' || state === 'failed' || tailClosed) {
      dropFirst(ref);
      queuedStart = null;
      untrack(() => {
        track.failed(item.key);
        giveBack(item.text);
      });
    }
  });

  // Withdraw a resume-message echo if the resumed boot fails or its first
  // message could not be delivered. @decision(DL-229)
  let sawResumeBoot = false;
  $effect(() => {
    const state = s?.state;
    const failedDelivery = activity.some((ev) => ev.name === 'spov.session.resume.message_failed');
    untrack(() => {
      const hasResumeEcho = echoes.some((e) => e.resuming && !e.sending);
      if (!hasResumeEcho) {
        sawResumeBoot = false;
        return;
      }
      if (state === 'starting') sawResumeBoot = true;
      if (failedDelivery || (sawResumeBoot && (state === 'failed' || state === 'stopped'))) {
        echoes = echoes.filter((e) => !e.resuming);
        sawResumeBoot = false;
      }
    });
  });

  // Where a new session is: booting, or live with the composer drawn
  // for the main conversation. @decision(DL-154) @decision(DL-229)
  const phase = $derived(
    viewing || tailClosed ? 'other' : s?.state === 'starting' ? 'starting' : composerShown(s?.state, tailClosed) ? 'live' : 'other',
  );
  const interactiveComposer = $derived(s ? composerInteractive(s.state, tailClosed, s.job != null) : false);
  const resumeComposer = $derived(
    Boolean(s && !interactiveComposer && s.resume && resumeOffered(s.state, s.resume) && !job),
  );
  $effect(() => {
    if (!interactiveComposer && !resumeComposer) restored = null;
  });
  const hasHistory = $derived(
    conversations.some((c) => (c.messages?.length ?? 0) > 0) || activity.length > 0,
  );
  const openWarnings = $derived(shownWarnings(warnings, blocks.length, phase !== 'other'));
  // Starting needs no transcript read: there is nothing to say yet either way.
  const ask = $derived(
    phase === 'starting' || readTranscript ? openingAsk(blocks.length, phase, s?.job != null, hasHistory) : null,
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

  const jobGates = $derived(job?.gates ?? []);

  // The goal folded to its first lines, the explanations the sidebar
  // keeps behind a control, and which of them the reader opened. Not
  // remembered across a reload.
  //
  // @decision(DL-057)
  const goalClip = $derived(clip(job?.goal ?? '', GoalLimit));
  let goalOpen = $state(false);
  const credentialNotes = new SvelteSet<string>();

  // The job's inventory, by kind. Bodies are never in it.
  //
  // @decision(DL-051)
  const jobPRs = $derived(pullRequests(job));
  const jobReports = $derived(reports(job));
  // @decision(DL-101)
  const jobSync = $derived(syncState(job));
  // @decision(DL-049)
  const jobClock = $derived(wallClock(job));
  // @decision(DL-057)
  const bar = $derived(s ? clockBar(s, job, now) : null);
  // Cancel job and End session. Each failure is held here, not in the
  // control: a refusal re-reads the page, which can withdraw the control,
  // and the message has to outlive it. The re-read is awaited, so the
  // control stays pending until the page shows the act's outcome.
  //
  // @decision(DL-057)
  let cancelFailure = $state<unknown>(undefined);
  let endFailure = $state<unknown>(undefined);
  async function reread(): Promise<void> {
    await Promise.all([session.refresh(), jobs.refresh()]);
  }
  async function cancelJob(): Promise<void> {
    cancelFailure = undefined;
    try {
      await ended(() => api.DELETE('/api/v1/jobs/{id}', { params: { path: { id: job?.id ?? '' } } }));
    } catch (err) {
      cancelFailure = err;
    } finally {
      await reread();
    }
  }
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
    if (!followsAResume(tailEnded, sawStopped, s?.state)) return;
    tailEnded = false;
    sawStopped = false;
    tailError = undefined;
    untrack(() => {
      streamEpoch++;
      const ctl = new AbortController();
      void loadTranscript(ctl.signal);
    });
  });
  // Discard held work ends a held sync job's sandbox without applying.
  //
  // @decision(DL-101) @decision(DL-102)
  let discardFailure = $state<unknown>(undefined);
  async function discardHeld(): Promise<void> {
    discardFailure = undefined;
    try {
      await ended(() => api.POST('/api/v1/jobs/{id}/release', { params: { path: { id: job?.id ?? '' } } }));
    } catch (err) {
      discardFailure = err;
    } finally {
      await reread();
    }
  }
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

  // The page scrolls in the document rather than in a container, so the
  // scrolling element is the document's.
  //
  // @decision(DL-057)
  const tail = new Tail();
  function scroller(): HTMLElement | null {
    if (typeof document === 'undefined') return null;
    return (document.scrollingElement as HTMLElement | null) ?? document.documentElement;
  }

  // Whether the reader is at the end right now, as measured — not
  // `tail.following`. Content growth moves the end without a scroll
  // event, so a control keyed on the latch alone would go stale until
  // the reader next moved; both the scroll handler and the growth
  // effect below re-measure it.
  //
  // @decision(DL-057)
  let atEnd = $state(true);
  // A page that follows is at its end or on its way there by a smooth
  // scroll (`followTo`), so "Jump to latest" stays away meanwhile.
  //
  // @decision(DL-163)
  function endReached(el: HTMLElement): boolean {
    return tail.following || atBottom(el);
  }
  function measure(): void {
    const el = scroller();
    if (el) atEnd = endReached(el);
  }
  // A scroll the page makes to keep up with the end as it moves: smooth,
  // never instant, since Firefox for Android stops drawing the top bar
  // after an instant one until the reader's next touch.
  //
  // @decision(DL-163)
  //
  // Except while the page is landing: until what it reads first has
  // settled it is put at its end, never seen travelling there. That ends a
  // moment after the last addition, or as the reader touches the page, and
  // a page prepared unseen has not begun to land. In
  // Firefox on a touch screen, where the fault is, it never applies.
  //
  // @decision(DL-302)
  const LandedAfter = 300;
  const LandingMax = 1_500;
  const scrollsOnly = touchFirst() && typeof CSS !== 'undefined' && CSS.supports?.('-moz-appearance', 'none');
  let landing = !scrollsOnly;
  let landed: ReturnType<typeof setTimeout> | undefined;
  $effect(() => {
    const over = () => {
      landing = false;
      clearTimeout(landed);
    };
    let longest: ReturnType<typeof setTimeout> | undefined;
    let here = true;
    const unseen = prerendering();
    void activated().then(() => {
      if (!here) return;
      longest = setTimeout(over, LandingMax);
      const el = scroller();
      if (unseen && el && tail.following) followTo(el, el.scrollHeight);
    });
    const touches = ['wheel', 'touchstart', 'pointerdown', 'keydown'] as const;
    touches.forEach((t) => window.addEventListener(t, over, { passive: true }));
    return () => {
      here = false;
      clearTimeout(longest);
      clearTimeout(landed);
      touches.forEach((t) => window.removeEventListener(t, over));
    };
  });
  function followTo(el: HTMLElement, to: number): void {
    if (landing && !prerendering()) {
      clearTimeout(landed);
      landed = setTimeout(() => (landing = false), LandedAfter);
    }
    el.scrollTo({ top: to, behavior: landing ? 'instant' : 'smooth' });
  }
  function onScroll(): void {
    const el = scroller();
    // The outline has an end of its own, which is not the conversation's.
    if (!el || outline) return;
    tail.onScroll(el);
    atEnd = endReached(el);
    // @decision(DL-070)
    start = tail.following ? undefined : held(blocks, start);
    anchoring();
  }

  // Scroll anchoring is off while the page follows the tail: a sliding
  // window drops blocks above the reader, and anchoring would move them
  // up by that height in the same frame the page moved them to the end.
  //
  // @decision(DL-070)
  function anchoring(): void {
    if (typeof document !== 'undefined') document.documentElement.style.overflowAnchor = tail.following ? 'none' : '';
  }
  $effect(() => {
    anchoring();
    return () => {
      document.documentElement.style.overflowAnchor = '';
    };
  });

  // Draws one more window above the first block, then scrolls by what
  // that added, so the block the reader was looking at stays put.
  //
  // @decision(DL-070)
  // Anchoring is off meanwhile, so only this correction moves the page.
  async function showEarlier(ev: MouseEvent): Promise<void> {
    // The first block's own row, not its time divider, which goes once
    // the block is no longer first.
    let first = (ev.currentTarget as HTMLElement).parentElement?.nextElementSibling ?? null;
    while (first?.matches('[data-testid="time-divider"]')) first = first.nextElementSibling;
    const before = first?.getBoundingClientRect().top;
    tail.release();
    document.documentElement.style.overflowAnchor = 'none';
    start = earlier(blocks, start);
    await tick();
    const after = first?.getBoundingClientRect().top;
    if (before !== undefined && after !== undefined && after !== before) scroller()?.scrollBy(0, after - before);
    anchoring();
  }
  // Sending is a request to see the answer: the page returns to the end
  // and follows again, wherever the reader had scrolled to.
  //
  // @decision(DL-106) @decision(DL-057)
  async function followSend(): Promise<void> {
    start = undefined;
    await tick();
    requestAnimationFrame(toEnd);
  }
  function toEnd(): void {
    const el = scroller();
    if (!el) return;
    // Smooth, as every scroll the page makes: an instant one leaves Firefox
    // for Android's top bar undrawn. The latch is re-armed first and only
    // a move up releases it, so the frames of the way down keep it.
    // @decision(DL-163)
    landing = false; // the reader asked to be taken there
    followTo(el, tail.resume(el));
    anchoring();
    measure();
  }
  // Switching view: the address is pushed (or read back on Back and
  // Forward) and the page changes what it draws from what it already
  // holds. The log is not reopened and nothing is requested. The window
  // and the tail latch start again, as for a page just opened.
  //
  // @decision(DL-113) @decision(DL-070) @decision(DL-057)
  function show(next: string): void {
    outline = false;
    if (next === agent) return;
    agent = next;
    infoOpen = false;
    void followSend();
  }
  // The conversation as its outline: the main one's, one row for each
  // message a person wrote.
  //
  // @decision(DL-313)
  let outline = $state(false);
  const outlined = $derived(!viewing && asked(activity, children) > 1);
  const turns = $derived(outline ? turnsOf(activity, children, inFlight && !tailClosed && s?.state === 'running') : []);
  // The turn the reader was at, and the message on its way to or from its
  // row.
  let turnHere = $state('');
  let morph = $state('');
  let before = { following: false, start: undefined as Start, top: 0 };
  function turnInView(): string {
    const rows = [...document.querySelectorAll<HTMLElement>('[data-turn]')];
    const line = window.innerHeight * 0.4;
    const at = atEnd ? rows.at(-1) : rows.findLast((r) => r.getBoundingClientRect().top <= line);
    if (at) return at.dataset.turn ?? '';
    // The reader is in a turn that began before what is drawn.
    const mine = blocks.slice(0, windowed.hidden).findLast((b) => b.kind === 'message' && b.entry.role === 'user');
    return mine?.key ?? rows[0]?.dataset.turn ?? '';
  }
  // A place is stood at, not travelled to, but for the browser where that
  // has a fault. @decision(DL-313) @decision(DL-163)
  function standAt(el: Element | null | undefined, block: ScrollLogicalPosition = 'start'): void {
    el?.scrollIntoView?.({ block, behavior: scrollsOnly ? 'smooth' : 'instant' });
  }
  // The drawn window begins at this block if it was not drawn before.
  async function drawFrom(key: string): Promise<void> {
    tail.release();
    start = held(blocks, start);
    const index = blocks.findIndex((b) => b.key === key);
    if (index >= 0 && index < windowed.hidden) start = { key, index };
    anchoring();
    await tick();
  }
  async function toOutline(): Promise<void> {
    before = { following: tail.following, start: held(blocks, start), top: scroller()?.scrollTop ?? 0 };
    turnHere = turnInView();
    await within(turnHere, async () => {
      outline = true;
      tail.release();
      await tick();
      standAt(document.querySelector('[data-outline][aria-current]'), 'center');
      measure();
    });
  }
  /** Back to the conversation, at a turn or where the reader was. */
  async function toConversation(key = ''): Promise<void> {
    const el = scroller();
    if (!outline || !el) return;
    await within(key || turnHere, async () => {
      outline = false;
      if (key) {
        await drawFrom(key);
        const row = document.querySelector<HTMLElement>(`[data-turn="${CSS.escape(key)}"]`);
        standAt(row);
        row?.focus({ preventScroll: true });
      } else {
        // The same blocks above, so the same distance from the top.
        start = before.following ? undefined : before.start;
        await tick();
        if (before.following) el.scrollTo({ top: tail.resume(el), behavior: 'instant' });
        else el.scrollTo({ top: before.top, behavior: 'instant' });
        anchoring();
      }
      measure();
    });
  }
  // A view transition within the page, where the browser has them. A newer
  // one takes over from one still running.
  let changing = 0;
  async function within(key: string, change: () => Promise<void>): Promise<void> {
    const doc = document as Document & {
      startViewTransition?: (f: () => Promise<void>) => { ready: Promise<void>; finished: Promise<void> };
    };
    if (!doc.startViewTransition || ms(Grow) === 0) return change();
    const mine = ++changing;
    morph = key;
    document.documentElement.dataset.way = 'within';
    await tick();
    const run = doc.startViewTransition(change);
    run.ready.catch(() => {});
    await run.finished.catch(() => {});
    if (mine !== changing) return;
    morph = '';
    delete document.documentElement.dataset.way;
  }
  $effect(() => {
    if (!outline) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key !== 'Escape' || infoOpen || sessionsSheet || previewOpen) return;
      // Something open in the composer or over the page has it first.
      const on = document.activeElement;
      if (dock?.querySelector('[aria-expanded="true"], [role="listbox"]') || on?.closest('[popover], [role="dialog"], dialog')) return;
      void toConversation();
    };
    // Heard before those close and are gone.
    window.addEventListener('keydown', onKey, { capture: true });
    return () => window.removeEventListener('keydown', onKey, { capture: true });
  });

  // Where the reader left this session, and what has happened since.
  //
  // @decision(DL-312)
  let left = $state.raw<LeftOff | undefined>(undefined);
  let caughtUp = $state(true);
  const sessionId = $derived(session.data?.id);
  $effect(() => {
    const id = sessionId;
    if (!id) return;
    let away = true;
    let cameAt = 0;
    const back = () => {
      if (!away || document.visibilityState === 'hidden') return;
      away = false;
      cameAt = Date.now();
      const was = leftOff(id);
      if (!was) return;
      left = was;
      caughtUp = false;
    };
    const gone = () => {
      if (away) return;
      away = true;
      const last = activity.at(-1);
      const user = keptBy();
      if (last && user && Date.now() - cameAt >= Glance) leave(user, id, last.pos, Date.parse(last.at));
    };
    const onLook = () => (document.visibilityState === 'hidden' ? gone() : back());
    void activated().then(() => untrack(back));
    document.addEventListener('visibilitychange', onLook);
    window.addEventListener('pagehide', gone);
    window.addEventListener('pageshow', back);
    return () => {
      document.removeEventListener('visibilitychange', onLook);
      window.removeEventListener('pagehide', gone);
      window.removeEventListener('pageshow', back);
    };
  });
  const since = $derived(left ? activity.filter((e) => e.pos > left!.pos) : []);
  const missed = $derived(!viewing && since.some(happened));
  // The first block that is wholly from after the reader left.
  const leftKey = $derived(
    left && missed
      ? blocks.find((b) => {
          const at = b.kind === 'events' ? b.events[0]?.at : b.entry.at;
          return at !== undefined && new Date(at).getTime() > left!.seen;
        })?.key
      : undefined,
  );
  async function readFromLeft(): Promise<void> {
    if (!leftKey) return;
    caughtUp = true;
    await drawFrom(leftKey);
    const line = document.querySelector<HTMLElement>('[data-testid="left-here"]');
    standAt(line);
    line?.focus({ preventScroll: true });
    measure();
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
  $effect(() => {
    window.addEventListener('scroll', onScroll, { passive: true });
    return () => window.removeEventListener('scroll', onScroll);
  });
  // A finger dragging the conversation while the composer's box has
  // focus takes the focus away, which closes a phone's keyboard, as a
  // chat app does. Touch only, and never for a drag inside the dock; a
  // scroll the page makes itself is not a touch.
  //
  // @decision(DL-155)
  $effect(() => {
    let start: { y: number; inDock: boolean; focused: boolean } | undefined;
    const box = () => document.getElementById('composer-text');
    const onStart = (e: TouchEvent) => {
      const t = e.touches[0];
      start = t && e.touches.length === 1
        ? { y: t.clientY, inDock: dock?.contains(e.target as Node) ?? false, focused: document.activeElement === box() }
        : undefined;
    };
    const onMove = (e: TouchEvent) => {
      const t = e.touches[0];
      if (!t || !dragDismisses(start, t.clientY)) return;
      start = undefined;
      box()?.blur();
    };
    window.addEventListener('touchstart', onStart, { passive: true });
    window.addEventListener('touchmove', onMove, { passive: true });
    return () => {
      window.removeEventListener('touchstart', onStart);
      window.removeEventListener('touchmove', onMove);
    };
  });
  // The page also follows growth no event announces: a font arriving, an
  // image, the dock changing height. Only while the latch is armed, as
  // with a new block, so a reader up the page is left where they are.
  //
  // @decision(DL-106) @decision(DL-057)
  //
  // So does the screen shrinking under it: a phone's keyboard opening
  // resizes the viewport (`interactive-widget=resizes-content`), which
  // changes no element's size on a long page, and the end would slip
  // behind the dock. @decision(DL-154)
  $effect(() => {
    const follow = () => {
      const el = scroller();
      if (!el) return;
      const to = tail.onGrow(el);
      if (to !== undefined) followTo(el, to);
      measure();
    };
    window.addEventListener('resize', follow);
    const watch = typeof ResizeObserver === 'undefined' ? undefined : new ResizeObserver(follow);
    watch?.observe(document.body);
    return () => {
      window.removeEventListener('resize', follow);
      watch?.disconnect();
    };
  });
  // Below `lg` the sidebar is a sheet over the page, opened from the
  // title bar. Escape closes it, focus moves in on open and back to the
  // button on close, and the page behind does not scroll.
  //
  // @decision(DL-106)
  let infoOpen = $state(false);
  let infoLeaving = $state(false);
  // It unfolds out of its button and folds back into it. The sheet is the
  // same element as the wide page's panel, so this is no transition.
  // @decision(DL-311)
  function infoMotion(leaving: boolean): Animation | undefined {
    const el = document.getElementById('session-details');
    if (!el || !infoButton || wide || ms(Travel) === 0) return undefined;
    const at = sheetFrom(el, infoButton.getBoundingClientRect());
    const frames = [at(0), at(1)];
    return el.animate(leaving ? frames.reverse() : frames, {
      duration: leaving ? Grow : Travel,
      easing: Settle,
      fill: leaving ? 'forwards' : 'none',
    });
  }
  async function openInfo(): Promise<void> {
    infoOpen = true;
    await tick();
    infoMotion(false);
  }
  async function closeInfo(): Promise<void> {
    if (!infoOpen || infoLeaving) return;
    const run = infoMotion(true);
    if (run) {
      infoLeaving = true;
      await run.finished.catch(() => {});
    }
    infoOpen = infoLeaving = false;
    await tick();
    run?.cancel();
  }
  let infoButton = $state<HTMLElement | null>(null);
  let infoClose = $state<HTMLElement | null>(null);
  let dock = $state<HTMLElement | null>(null);
  // The dock's height, which the transcript's controls keep clear of when
  // focus scrolls to them. @decision(DL-298)
  let dockH = $state(0);
  $effect(() => {
    if (!dock || typeof ResizeObserver === 'undefined') return;
    const el = dock;
    const watch = new ResizeObserver(() => (dockH = el.offsetHeight));
    watch.observe(el);
    return () => watch.disconnect();
  });
  // From `lg` the page has a bar of its own and the details are a panel
  // that opens and closes. Whether it is that wide decides which of the
  // two places holds End session; the rest is CSS. No `matchMedia`
  // (jsdom) is the narrow page.
  //
  // @decision(DL-299)
  const Wide = '(min-width: 64rem)';
  let wide = $state(typeof window !== 'undefined' && window.matchMedia?.(Wide).matches === true);
  $effect(() => {
    const mq = window.matchMedia?.(Wide);
    if (!mq) return;
    // The sheet is a panel there, and its page scrolls.
    const on = () => {
      wide = mq.matches;
      if (wide) infoOpen = sessionsSheet = false;
    };
    on();
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  });
  // Back to the list as it was left, when the tab came from it.
  // @decision(DL-303)
  function back(ev: MouseEvent): void {
    if (!isPlainClick(ev)) return;
    if (goBack((window as Window & { navigation?: NavigationLike }).navigation)) ev.preventDefault();
  }
  async function dismissEndFailure(): Promise<void> {
    endFailure = undefined;
    await tick();
    document.querySelector<HTMLElement>('[data-testid="end-session"]')?.focus();
  }
  // Whether both panels fit beside the reading column. @decision(DL-307)
  const Roomy = '(min-width: 80rem)';
  let roomy = $state(typeof window !== 'undefined' && window.matchMedia?.(Roomy).matches === true);
  $effect(() => {
    const mq = window.matchMedia?.(Roomy);
    if (!mq) return;
    const on = () => (roomy = mq.matches);
    on();
    mq.addEventListener('change', on);
    return () => mq.removeEventListener('change', on);
  });
  const panels = new Panels(() => roomy);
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
  $effect(() => {
    if (!infoOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') void closeInfo();
    };
    window.addEventListener('keydown', onKey);
    const release = lockScroll();
    const frame = requestAnimationFrame(() => infoClose?.focus());
    return () => {
      window.removeEventListener('keydown', onKey);
      release();
      cancelAnimationFrame(frame);
      infoButton?.focus();
    };
  });
  // The preview's keyboard and focus behaviour, in one effect. Escape
  // is bound on the window so it works without a click inside first;
  // focus moves into the panel on open and returns to the opening
  // control on close; the page behind is stopped from scrolling.
  //
  // @decision(DL-063)
  $effect(() => {
    if (!previewOpen) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') previewOpen = false;
    };
    window.addEventListener('keydown', onKey);
    const release = lockScroll();
    // After the panel is in the DOM.
    const frame = requestAnimationFrame(() => previewPanel?.focus());
    return () => {
      window.removeEventListener('keydown', onKey);
      release();
      cancelAnimationFrame(frame);
      previewOpener?.focus();
      previewOpener = null;
    };
  });
  // Re-runs whenever the rendered timeline changes, which is what
  // "grew" means here. Reading blocks.length is what registers the
  // dependency; the scroll itself waits a frame so it measures the
  // layout that includes the new rows rather than the one before them.
  //
  // It follows only while the latch is armed — an event arriving while
  // the reader is up the page must not yank them back down.
  $effect(() => {
    void blocks.length;
    const el = scroller();
    if (!el) return;
    const frame = requestAnimationFrame(() => {
      const to = tail.onGrow(el);
      if (to !== undefined) followTo(el, to);
      // Growing moved the end away from a reader who is not following,
      // and that fires no scroll event — so the control's visibility is
      // re-measured here or it goes stale until the reader moves.
      measure();
    });
    return () => cancelAnimationFrame(frame);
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
    <!-- Words an agent wrote, in the transcript and in a subagent's card:
         the one place either is drawn. Blank lines at either end of plain
         text are dropped, since pre-wrap would draw them as an empty band.
         @decision(DL-058) @decision(DL-112) -->
    {#snippet markdown(text: string, klass: string)}
      {#if markdownFor(text)}
        <!-- The HTML is sanitised (lib/markdown.ts) — one of two places
             on the page where Svelte's escaping is deliberately bypassed.
             @decision(DL-063) -->
        <!-- eslint-disable-next-line svelte/no-at-html-tags -->
        <div class="md-body md-message {klass}">{@html markdownFor(text)}</div>
      {:else}
        <p class="m-0 whitespace-pre-wrap {klass}">{trimBlankLines(text)}</p>
      {/if}
    {/snippet}

    <!-- The clock bar, at the top of the details. @decision(DL-057) @decision(DL-299) -->
    {#snippet clockStrip()}
      {#if bar}
        <div role="img" aria-label={bar.label}>
          <div class="relative h-1 bg-sunk">
            <span
              class="absolute inset-y-0 left-0 {bar.warn || !bar.now ? 'bg-gold' : 'bg-olive'}"
              style={`width:${(bar.fraction * 100).toFixed(1)}%`}
            ></span>
            {#if bar.now}
              <span
                class="absolute -top-1 -bottom-1 w-0.5 -translate-x-1/2 bg-ink"
                style={`left:${(bar.fraction * 100).toFixed(1)}%`}
              ></span>
            {/if}
          </div>
          <div class="relative mt-1.5 flex justify-between gap-4 text-sm text-soft tabular-nums" aria-hidden="true">
            <span>{bar.start}</span>
            <!-- Hidden near either end, where it would sit on top of
                 the end captions. -->
            {#if bar.now && bar.fraction > 0.15 && bar.fraction < 0.75}
              <span
                class="absolute -translate-x-1/2 text-ink max-sm:hidden"
                style={`left:${(bar.fraction * 100).toFixed(1)}%`}>{bar.now}</span
              >
            {/if}
            <span class={bar.warn ? 'font-semibold text-gold-t' : ''}
              >{bar.endLabel} <b class="font-semibold {bar.warn ? 'text-gold-t' : 'text-ink'}">{bar.endValue}</b></span
            >
          </div>
        </div>
      {/if}
    {/snippet}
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
    {#if true}
      {@const st = listState(s)}
      {@const pr = jobPRs.find((d) => d.status === 'verified' && d.url)}
      <div
        class="sticky top-[var(--header-h)] z-[12] flex h-[var(--bar-h)] items-center gap-4 border-b border-rule bg-paper px-2 text-md whitespace-nowrap text-soft max-lg:hidden"
        data-testid="session-bar-wide"
      >
        <!-- Closed, it says how many others wait. @decision(DL-307) -->
        <button
          type="button"
          bind:this={sessionsButton}
          class="-mr-1 inline-flex h-8 min-w-8 shrink-0 cursor-pointer items-center justify-center gap-2 rounded-ctl border-0 bg-transparent px-1.5 text-md text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-expanded:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
          aria-label="Other sessions{othersWait ? `, ${othersWait} waiting for you` : ''}"
          title="{sessionsOpen ? 'Hide' : 'Show'} the other sessions (Ctrl or ⌘ and B)"
          aria-expanded={sessionsOpen}
          aria-controls="other-sessions"
          data-testid="sessions-toggle"
          onclick={() => togglePanel('sessions')}
        >
          <Icon name="panel-left" class="size-[18px]" />
          {#if othersWait && !sessionsOpen}<span class="font-medium text-gold-t">{othersWait} waiting</span>{/if}
        </button>
        <h1 class="vt-title m-0 min-w-0 truncate text-base font-semibold text-ink" title={s.title?.trim() || undefined}>
          {s.title?.trim() || s.name || s.id}
        </h1>
        <StateMark mark={st.mark} word={st.word} />
        {#if st.why}<span class="truncate">{st.why}</span>{/if}
        <span class="tabular-nums">{duration(age(s, now))}</span>
        {#if bar?.warn}<span class="font-semibold text-gold-t tabular-nums">{bar.endLabel} {bar.endValue}</span>{/if}
        {#if repoLine(s)}<span class="min-w-0 shrink-[1000] truncate font-mono max-xl:hidden">{repoLine(s)}</span>{/if}
        <span class="flex-1"></span>
        {#if pr && !detailsOpen}
          <a class="{link} font-medium text-ink" href={pr.url} target="_blank" rel="noreferrer noopener" data-testid="session-bar-pr"
            >{pullRequestName(pr)} <Icon name="external" class="inline size-3.5" /></a
          >
        {/if}
        {#if wide}
          <div class="relative [&>button]:py-1">
            {@render endControl()}
            {#if endFailure}
              <div
                class="absolute top-full right-0 mt-3 w-80 rounded-ctl border border-rule-2 bg-raised p-3 whitespace-normal shadow-sm"
                data-testid="end-failure"
              >
                <Problem error={endFailure} what="ending the session" />
                <button type="button" class="{textButton} mt-2" onclick={dismissEndFailure}>Dismiss</button>
              </div>
            {/if}
          </div>
        {/if}
        {#if outlined}
          <button
            type="button"
            class="grid size-8 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-pressed:bg-sunk aria-pressed:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
            aria-label="Outline"
            title={outline ? 'Back to the conversation' : 'Outline of the conversation'}
            aria-pressed={outline}
            data-testid="outline-toggle"
            onclick={() => (outline ? toConversation() : toOutline())}
          >
            <Icon name="outline" class="size-[18px]" />
          </button>
        {/if}
        <button
          type="button"
          bind:this={panelButton}
          class="grid size-8 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-soft transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-expanded:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
          aria-label="Session details"
          title="{detailsOpen ? 'Hide' : 'Show'} the details (Ctrl or ⌘ and .)"
          aria-expanded={detailsOpen}
          aria-controls="session-details"
          data-testid="details-toggle"
          onclick={() => togglePanel('details')}
        >
          <Icon name="panel-right" class="size-[18px]" />
        </button>
      </div>
    {/if}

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
      <div class="transcript" style:--dock-h="{dockH}px">
        <!-- Below `lg`: one slim bar that stays on screen, with the way back,
             the title, the state and the button for everything else. The
             page's own header has scrolled away by then.
             @decision(DL-106) -->
        {#if true}
          {@const st = listState(s)}
          {@const lead = sessionHeadline(s)}
          <div
            class="sticky top-0 z-10 -mx-[var(--page-pad-x)] -mt-[var(--main-pad-y)] mb-4 flex items-center gap-1 border-b border-rule bg-raised px-1.5 py-1.5 lg:hidden"
            data-testid="session-bar"
          >
            <a
              href="/"
              onclick={back}
              aria-label="Back to the sessions"
              class="grid size-10 shrink-0 place-items-center rounded-ctl text-ink no-underline focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
            >
              <Icon name="back" class="size-5" />
            </a>
            <!-- The title is the way to the other sessions. @decision(DL-307) -->
            <button
              type="button"
              class="min-w-0 flex-1 cursor-pointer rounded-ctl border-0 bg-transparent px-1 py-0.5 text-left text-ink active:bg-sunk focus-visible:outline-2 focus-visible:outline-olive"
              aria-haspopup="dialog"
              aria-expanded={sessionsSheet}
              data-testid="sessions-sheet-open"
              onclick={() => (sessionsSheet = true)}
            >
              <!-- The title leads when there is one, and the repository joins
                   the line below it. @decision(DL-151) -->
              <span class="vt-title block m-0 w-fit max-w-full truncate text-base leading-tight font-semibold" title={lead.kind === 'title' ? lead.title : undefined}>
                {#if lead.kind === 'title'}{lead.title}{:else if lead.kind === 'repo'}<span class="font-normal text-soft"
                    >{lead.repo.owner}</span
                  >{lead.repo.name}{#if lead.repo.more > 0}<span class="ml-1.5 text-sm font-normal text-soft">+{lead.repo.more}</span
                    >{/if}{:else}{lead.name}{/if}
              </span>
              <!-- Under a title the repository stands in for the name, which
                   is in the details, and gives way before the reason does.
                   @decision(DL-151) -->
              <span class="flex min-w-0 items-center gap-x-2 overflow-hidden text-sm whitespace-nowrap text-soft">
                <StateMark mark={st.mark} word={st.word} />
                {#if st.why}<span class="min-w-0 truncate">{st.why}</span>
                {:else}<span class="tabular-nums">{duration(age(s, now))}</span>{/if}
                {#if lead.kind === 'title'}{#if repoLine(s)}<span class="min-w-0 shrink-[1000] truncate">{repoLine(s)}</span>{/if}
                {:else if lead.kind === 'repo'}<span class="min-w-0 truncate">{s.name || s.id}</span>{/if}
              </span>
            </button>
            {#if outlined}
              <button
                type="button"
                class="grid size-10 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-ink transition-[scale] duration-[var(--t-press)] hover:bg-sunk hover:text-ink active:scale-[0.97] aria-pressed:bg-sunk aria-pressed:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
                aria-label="Outline"
                title={outline ? 'Back to the conversation' : 'Outline of the conversation'}
                aria-pressed={outline}
                data-testid="outline-toggle-phone"
                onclick={() => (outline ? toConversation() : toOutline())}
              >
                <Icon name="outline" class="size-5" />
              </button>
            {/if}
            <button
              type="button"
              bind:this={infoButton}
              class="grid size-10 shrink-0 cursor-pointer place-items-center rounded-ctl border-0 bg-transparent text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
              aria-label="Session details"
              aria-expanded={infoOpen}
              aria-controls="session-details"
              data-testid="session-details-open"
              onclick={() => (infoOpen ? closeInfo() : openInfo())}
            >
              <Icon name="info" class="size-5" />
            </button>
          </div>
        {/if}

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

        {#if transcriptError}
          <div class="mb-6"><Problem error={transcriptError} what="the conversation" /></div>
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
        {#if outline}
          <Outline {turns} {now} here={turnHere} {morph} onopen={(key) => toConversation(key)} />
        {:else}
        {#if windowed.hidden > 0}
          <div class="{row} mb-6">
            <button type="button" class={secondary} onclick={showEarlier} data-testid="transcript-earlier">
              {earlierLabel(windowed.hidden)}
            </button>
          </div>
        {/if}
        {#each windowed.shown as block, at (block.key)}
          {@const entry = { key: block.key, last: at >= windowed.shown.length - 2 }}
          <!-- @decision(DL-312) -->
          {#if block.key === leftKey && left}
            <div class="{row} my-6 flex scroll-mt-[calc(var(--stick-top)+1rem)] items-center gap-3 text-sm font-medium text-olive-b outline-none" tabindex="-1" data-testid="left-here">
              <span class="h-px flex-1 bg-olive" aria-hidden="true"></span>
              <span>You left here at {clock(new Date(left.at).toISOString())}</span>
              <span class="h-px flex-1 bg-olive" aria-hidden="true"></span>
            </div>
          {/if}
          <!-- A quiet time before the first entry and after a pause.
               @decision(DL-058) -->
          {#if dividers.has(block.key)}
            <div class="{row} my-6 flex items-center gap-3 text-xs text-faint tabular-nums" data-testid="time-divider">
              <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
              <span>{dividers.get(block.key)}</span>
              <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
            </div>
          {/if}
          {#if block.kind === 'message' && block.entry.role === 'prompt'}
            <!-- What the parent agent asked this subagent: in its view
                 only. @decision(DL-111) @decision(DL-113) -->
            <div class="{row} mb-5"><SubagentPrompt text={block.entry.text} /></div>
          {:else if block.kind === 'message' && block.entry.role === 'synthetic' && (!jobSession || block.entry.injected)}
            <!-- Context OpenCode or a plugin added, never spov's words.
                 In a job's session only what the server names as
                 injected is; spov's own stays tagged.
                 @decision(DL-173) @decision(DL-180) -->
            <InjectedMessage entry={block.entry} {markdown} class="{row} mb-5" />
          {:else if block.kind === 'message'}
            {@const synthetic = block.entry.role === 'synthetic'}
            {@const mine = block.entry.role === 'user'}
            <!-- Only a SYNTHETIC's text is read as the stop marker, or a
                 human typing it or the agent quoting it would end a run
                 that never ended. @decision(DL-058) @decision(DL-048) -->
            {@const stopped = synthetic ? stopNote(block.entry.text) : null}
            <!-- A person's files, and whether there are words to put in a
                 bubble at all. @decision(DL-206) -->
            {@const files = mine ? shown(block.entry.attachments, keptImages(block.entry.id ?? block.entry.imageKey)) : null}
            {@const bare = mine && block.entry.text.trim() === '' && !block.entry.skills?.length}
            <!-- Who spoke is the layout: yours on the right, the agent's
                 plain, spov's tagged and quieter, never mistaken for the
                 agent's. Who and when sit under it, shown on hover, focus
                 or tap; a tap is a pointer's stand-in for hover, and the
                 text stays in the document for a screen reader.
                 @decision(DL-058) @decision(DL-057) -->
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div
              use:arriving={entry}
              data-turn={mine ? block.key : undefined}
              tabindex={mine ? -1 : undefined}
              class="group {row} mb-5 flex outline-none scroll-mt-[calc(var(--stick-top)+1rem)] flex-col {mine ? 'items-end' : 'items-start'}"
              data-testid="message"
              onclick={() => toggleDetails(block.key)}
            >
              <!-- A message on its way is the same bubble, faded; it comes
                   into full view as the transcript records it, keyed as
                   one element. @decision(DL-059) -->
              <div
                use:landingAt={block.key}
                style:view-transition-name={mine && morph === block.key ? 'turn' : undefined}
                class="min-w-0 transition-opacity duration-500 ease-out motion-reduce:transition-none {mine
                  ? bare
                    ? 'max-w-[85%]'
                    : 'max-w-[85%] rounded-ctl bg-raised px-3.5 py-2.5'
                  : 'w-full'} {block
                  .entry.pending
                  ? 'opacity-55'
                  : 'opacity-100'}"
                title={block.entry.pending || undefined}
              >
                {#if synthetic}
                  <span class="mb-0.5 block text-xs font-medium tracking-wide text-faint" data-testid="spov-tag">spov</span>
                {/if}
                {#if stopped}
                  <!-- The marker's text must not be reworded to read better
                       — the supervisor matches on it. An unparseable payload
                       falls through to the raw line rather than being
                       hidden. @decision(DL-058) @decision(DL-048) -->
                  <p class="m-0 text-md text-soft">{sentence(stopped)}</p>
                {:else if !bare}
                  {@render markdown(block.entry.text, synthetic ? 'text-md text-soft' : 'text-read')}
                {/if}
                <!-- @decision(DL-212) -->
                {#if mine && block.entry.skills?.length}
                  <SkillChips {ref} message={block.entry.pending ? undefined : block.entry.id} skills={block.entry.skills} />
                {/if}
                {#if block.entry.pending && !(queuedStart && block.entry.key === messageKey(queuedStart.key))}
                  <!-- An accepted message the recorder hasn't stored yet
                       stays on screen rather than vanishing on answer — a
                       recorder that attached late (DL-017) stores nothing.
                       Said to a screen reader only; the fade says it to the
                       eye. @decision(DL-059) -->
                  <span class="sr-only" data-testid="echo-note">{block.entry.pending}</span>
                {/if}
                <!-- A message held in the browser while a starting sandbox
                     boots, or a queued message waiting below the log until the
                     agent reads it. @decision(DL-019) @decision(DL-048) @decision(DL-229) -->
                {#if queuedStart && block.entry.key === messageKey(queuedStart.key)}
                  <span class="mt-1 flex flex-wrap items-center gap-x-3 text-sm text-faint" data-testid="message-starting-wait">
                    Waiting for sandbox
                    <button
                      type="button"
                      class={textButton}
                      data-testid="message-starting-cancel"
                      onclick={(e) => {
                        e.stopPropagation();
                        cancelQueuedStart();
                      }}>Cancel</button
                    >
                  </span>
                {:else if block.entry.status === 'queued' && block.entry.id}
                  {@const id = block.entry.id}
                  <!-- Only once it has waited a moment: most are read at
                       once, and a line that comes and goes moves the page.
                       @decision(DL-301) -->
                  <After ms={WaitingNoteDelay}>
                  <span class="flex flex-wrap items-center gap-x-3 pt-1 text-sm text-faint" data-testid="message-queued" in:unroll|global>
                    {#if cancelling.has(id)}
                      Cancelling…
                    {:else}
                      {queuedNote(block.entry.delivery)}
                      {#if composerShown(s.state, tailEnded)}
                        <button type="button" class={textButton} data-testid="message-cancel" onclick={() => cancelQueued(id)}
                          >Cancel</button
                        >
                      {/if}
                    {/if}
                  </span>
                  </After>
                {:else if block.entry.status === 'cancelled'}
                  <span class="mt-1 block text-sm text-faint" data-testid="message-cancelled">Cancelled before the agent read it.</span>
                {:else if block.entry.status === 'unprocessed'}
                  <span class="mt-1 block text-sm text-gold-t" data-testid="message-unprocessed"
                    >Not processed: the run ended before the agent read it.</span
                  >
                {/if}
              </div>
              {#if files}
                <div class="max-w-[85%] transition-opacity duration-500 motion-reduce:transition-none {block.entry.pending ? 'opacity-55' : 'opacity-100'}">
                  <Attachments images={files.images} chips={files.chips} end />
                </div>
              {/if}
              <div class={details(block.key)} data-testid="message-details">
                {speaker(block.entry.role)}{#if block.entry.at}{' · '}{clock(new Date(block.entry.at).toISOString())}{/if}
              </div>
            </div>
          {:else if block.kind === 'divider'}
            {@const dividerAt = sessionDividerTimes.get(block.key)}
            <!-- A normal turn in the session's life (a resume): a quiet
                 rule with a short label, like a time divider; its whole
                 sentence on hover, focus or a tap. @decision(DL-227) -->
            <div class="group relative {row} my-6" data-testid="session-divider">
              <button
                type="button"
                class="flex w-full cursor-pointer items-center gap-3 border-0 bg-transparent p-0 text-xs text-faint tabular-nums focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
                aria-expanded={revealed.has(block.key)}
                onclick={() => toggleDetails(block.key)}
              >
                <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
                <span
                  >{dividerLabel(block.entry)}{#if dividerAt}{' · '}{dividerAt}{/if}</span
                >
                <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
              </button>
              <!-- Over what follows rather than holding a line of its own,
                   so the folded divider is one rule tall. -->
              <p
                class="{details(block.key)} pointer-events-none absolute inset-x-0 top-full z-10 m-0 bg-paper py-1 text-center"
                data-testid="session-divider-text"
              >
                {sentence(seamText(block.entry))}.
              </p>
            </div>
          {:else if block.kind === 'compaction'}
            {#if block.entry.compaction.status === 'completed'}
              <!-- Where the context was compacted: a quiet rule with a
                   label, its summary as plain text behind a disclosure
                   in the flow. @decision(DL-262) -->
              <details class="group/compaction {row} my-6" data-testid="compaction">
                <summary
                  class="flex cursor-pointer list-none items-center gap-3 text-xs text-faint tabular-nums focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 [&::-webkit-details-marker]:hidden"
                >
                  <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
                  <span
                    >{compactionLabel(block.entry.compaction)}{#if block.entry.at}{' · '}{clock(new Date(block.entry.at).toISOString())}{/if}</span
                  >
                  <span class="h-px flex-1 bg-rule" aria-hidden="true"></span>
                </summary>
                {#if block.entry.text.trim()}
                  <p class="m-0 mt-3 rounded-ctl bg-sunk px-3 py-2 text-sm whitespace-pre-wrap text-soft" data-testid="compaction-summary">{block.entry.text.trim()}</p>
                {/if}
              </details>
            {:else}
              <!-- A compaction that failed says so, as OpenCode's own line
                   rather than spov's. @decision(DL-262) -->
              <div class="{row} mb-5" data-testid="compaction-failed">
                <p class="m-0 min-w-0 text-md text-gold-t">{compactionFailure(block.entry.compaction)}</p>
              </div>
            {/if}
          {:else if block.kind === 'seam'}
            <!-- Where the recorder was not listening. Drawn across the
                 column rather than folded into a run, so an incomplete
                 transcript is never mistaken for a quiet one. A broken
                 rule for a broken record. @decision(DL-058) @decision(DL-057) -->
            <div use:arriving={entry} class="{row} mt-1 mb-6">
              <p class="m-0 min-w-0 border-y border-dashed border-rust py-1.5 text-md text-rust">
                {#if block.entry.at}<span class="mr-2 tabular-nums">{clock(new Date(block.entry.at).toISOString())}</span>{/if}{seamText(
                  block.entry,
                )}
              </p>
            </div>
          {:else if block.kind === 'ask'}
            <!-- Where the agent asked, beside the call it holds up.
                 @decision(DL-020) -->
            <div class="{row} mb-5" data-testid="ask" data-ask-id={block.entry.ask.id}>
              <AskCard
                {ref}
                ask={block.entry.ask}
                from={block.entry.from}
                askState={asks.get(block.entry.ask.id) ?? { status: 'pending' }}
                open={composerShown(s.state, tailEnded)}
              />
            </div>
          {:else if block.kind === 'note'}
            <!-- What spov did with the job: one of spov's quiet lines, like
                 the stop marker, not a rule across the column.
                 @decision(DL-058) -->
            <!-- svelte-ignore a11y_click_events_have_key_events, a11y_no_static_element_interactions -->
            <div class="group {row} mb-5" onclick={() => toggleDetails(block.key)}>
              <span class="mb-0.5 block text-xs font-medium tracking-wide text-faint">spov</span>
              <p class="m-0 min-w-0 text-md text-soft">{sentence(noteText(block.entry))}</p>
              {#if block.entry.at}
                <div class={details(block.key)}>spov · {clock(new Date(block.entry.at).toISOString())}</div>
              {/if}
            </div>
          {:else if block.kind === 'subagent'}
            <!-- A subagent: one card at the call that started it, its child
                 opened inline. @decision(DL-112) -->
            <div use:arriving={entry} class="{row} -mt-1.5 mb-5">
              <SubagentCard
                entry={block.entry}
                kids={timelines.children}
                {askingIn}
                onjump={jumpToAsk}
                {markdown}
                href={(id) => viewHref(ref, id)}
                onview={go}
                oninplace={inPlace}
              />
            </div>
          {:else}
            {@const showAll = expanded.has(block.key)}
            <!-- Machine output, so mono, one line each. A folded run is its
                 summary alone; a tool call is one line however many events
                 OpenCode sent about it. @decision(DL-057) @decision(DL-058) -->
            <div use:arriving={entry} class="{row} -mt-1.5 mb-5">
              <!-- @decision(DL-168) -->
              <EventRun
                events={block.events}
                open={showAll}
                live={!viewing && inFlight && block === windowed.shown[windowed.shown.length - 1]}
                ontoggle={() => (showAll ? expanded.delete(block.key) : expanded.add(block.key))}
                oninplace={inPlace}
              />
            </div>
          {/if}
        {/each}
        {/if}

        <!-- The warnings above already say when nothing was recorded and
             why, so this is only for a session that was recorded and had
             nothing to say. -->
        {#if readTranscript && blocks.length === 0 && openWarnings.length === 0 && !ask}
          <div class={row}>
            <p class="m-0 text-soft">
              {viewing ? 'Nothing has been recorded from this subagent yet.' : 'Nothing has been said in this session yet.'}
            </p>
          </div>
        {/if}

        {#if left && missed && !caughtUp && !outline}
          <CatchUp
            {since}
            left={left.at}
            {now}
            state={s.state === 'starting' ? 'starts' : s.state !== 'running' || tailClosed ? 'over' : asking ? 'asks' : inFlight ? 'works' : 'waits'}
            onread={leftKey ? readFromLeft : undefined}
            onclose={() => (caughtUp = true)}
          />
        {/if}

        {#if !connected}
          <div class="{row} mt-4">
            <StateMark class="text-md" mark={tailEnded ? 'stop' : 'wait'} word={tailEnded ? 'Recording ended' : 'Not live, reconnecting'} />
          </div>
        {/if}

        {#if tailError}
          <div class="mt-4 max-w-[var(--log-w)]"><Problem error={tailError} what="the activity tail" /></div>
        {/if}

        {#if messageCancelFailure}
          <div class="mt-4"><Problem error={messageCancelFailure} what="cancelling that message" /></div>
        {/if}
        {#if startSendFailure}
          <div class="mt-4"><Problem error={startSendFailure} what="that message" /></div>
        {/if}
        <!-- @decision(DL-314) -->
        {#if neverSent}
          <div class="mt-4 max-w-[var(--log-w)] text-md" data-testid="never-sent">
            <p class="m-0 text-soft">The session ended before this was sent:</p>
            <p class="m-0 mt-1 whitespace-pre-wrap [overflow-wrap:anywhere]">{neverSent}</p>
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
          ? `border-t pt-2 max-lg:-mx-[var(--page-pad-x)] max-lg:border-rule max-lg:bg-raised max-lg:px-[var(--page-pad-x)] max-lg:pb-[calc(0.5rem+env(safe-area-inset-bottom))] lg:-mx-2 lg:bg-paper lg:px-2 lg:pb-4 ${atEnd ? 'lg:border-transparent' : 'lg:border-rule'}`
          : ''}"
        bind:this={dock}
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
      {#if !atEnd && !outline}
        <div class="pointer-events-none absolute inset-x-0 bottom-full pb-3 text-center">
          <button
            type="button"
            onmousedown={(e) => e.preventDefault()}
            onclick={toEnd}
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
          queued={queuedStart !== null}
          onQueueStart={queueStart}
          {restored}
          onRestoredConsumed={() => (restored = null)}
          inFlight={interactiveComposer ? inFlight : false}
          working={interactiveComposer ? working : 0}
          workingSubagents={interactiveComposer ? workingList : []}
          onview={go}
          compacting={interactiveComposer ? compactingNow : false}
          turnsEnded={interactiveComposer ? turnsSeenEnded : 0}
          asking={interactiveComposer ? asking : false}
          model={interactiveComposer ? model : undefined}
          variants={interactiveComposer ? variants : undefined}
          onVariantsStale={interactiveComposer ? readVariants : undefined}
          jobKnown={jobs.loaded}
          jobState={interactiveComposer ? job?.state : undefined}
          jobId={interactiveComposer ? job?.id : undefined}
          onEcho={track}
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
    {#if infoOpen && !infoLeaving}<div class="fixed inset-0 z-[29] bg-black/35 lg:hidden" aria-hidden="true" transition:dim></div>{/if}
    <aside
      id="session-details"
      class="{infoOpen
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
        <button type="button" bind:this={infoClose} class={secondary} onclick={closeInfo}>Close</button>
      </div>
      {@render clockStrip()}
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
        <!-- The session's subagents, nested under their parents, each a
             link to its view. Facts only. In this one sidebar, which is
             the sheet below `lg`. @decision(DL-113) @decision(DL-106) -->
        <!-- Only the live ones, and the open view with its ancestors, are
             listed; the finished ones are behind one disclosure, newest
             first, so a long session's sidebar stays short. -->
        {#snippet subagentRow(node: SubagentNode, indent: number)}
              <li style:padding-left="{indent * 0.875}rem">
                <a
                  class="flex min-w-0 flex-wrap items-baseline justify-between gap-x-2 text-ink no-underline hover:underline focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 {node.id === viewing ? 'font-semibold' : ''}"
                  href={viewHref(ref, node.id)}
                  aria-current={node.id === viewing ? 'page' : undefined}
                  data-testid="subagent-link"
                  onclick={(ev) => go(ev, node.id)}
                >
                  <span class="min-w-0 truncate" title={node.label}>{node.label}</span>
                  <span class="inline-flex items-center gap-2 text-sm font-normal text-soft">
                    <StateMark mark={stateMark(node.state)} word={subagentWord(node.state)} />
                    <span class="tabular-nums">{node.calls === 1 ? '1 call' : `${node.calls} calls`}</span>
                  </span>
                </a>
              </li>
        {/snippet}
        <section data-testid="subagents">
          <h2 class="m-0 mb-2 text-base font-semibold" data-testid="subagents-heading">
            Subagents{#if sidebarSubagents.counts}{' '}<span class="font-normal text-soft"
                >·
                {#each sidebarSubagents.counts.split(', ') as part, i (part)}<span class="whitespace-nowrap">{part}{i < sidebarSubagents.counts.split(', ').length - 1 ? ',' : ''}</span>{' '}{/each}</span
              >{/if}
          </h2>
          {#if sidebarSubagents.live.length}
            <ul class="m-0 flex list-none flex-col gap-1.5 p-0" data-testid="subagents-live">
              {#each sidebarSubagents.live as node (node.id)}
                {@render subagentRow(node, node.depth)}
              {/each}
            </ul>
          {/if}
          {#if sidebarSubagents.finished.length}
            <!-- Closed by default, as the Sandbox section is. A link in it
                 closes the sheet like any other. @decision(DL-113) -->
            <details class={sidebarSubagents.live.length ? 'mt-3' : ''} data-testid="subagents-finished">
              <summary
                class="flex cursor-pointer list-none items-center gap-1.5 text-md font-semibold select-none focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
              >
                <Icon name="chevron" class="chevron size-3 text-faint" />
                {sidebarSubagents.finished.length} finished
              </summary>
              <ul class="m-0 mt-2 flex list-none flex-col gap-1.5 p-0">
                {#each sidebarSubagents.finished as node (node.id)}
                  {@render subagentRow(node, 0)}
                {/each}
              </ul>
            </details>
          {/if}
        </section>
      {/if}

      {#if job}
        <!-- Shown here rather than on a page of its own — see
             AGENTS.md, "A job is shown on its session's page". Headed by
             its kind, with its state on the same line.
             @decision(DL-057) -->
        <section>
          <h2 class="m-0 mb-2 flex flex-wrap items-baseline justify-between gap-x-2 text-base font-semibold">
            <span>{kindName(job.kind)} job</span>
            <!-- @decision(DL-144) -->
            <span data-testid="job-state"
              ><StateMark class="text-md font-normal" mark={jobMark(job.state, job.partial)} word={jobWord(job.state, job.partial, job.sync?.held) + subagentsShown} /></span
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
                        onclick={(e) => openReport(d, e.currentTarget as HTMLElement)}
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
      {/if}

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

    </aside>
  </div>

  <!-- The report, read without leaving the page. A modal rather than a
       section on the page, since the sidebar is not where a document is
       read. Dismissed by Escape, the backdrop and its own control.
       Content is sanitised (lib/markdown.ts) — the second of the two
       places Svelte's escaping is bypassed. @decision(DL-063) -->
  {#if previewOpen}
    <!-- bg-ink/40 is wrong here: --ink is near-white in dark mode, so
         it would brighten the page instead of dimming it. A fixed black
         is the one colour that dims either palette. @decision(DL-056) -->
    <div
      class="fixed inset-0 z-30 flex items-start justify-center overflow-y-auto bg-black/50 p-4 sm:p-8"
      role="presentation"
      onpointerdown={(e) => (backdropPress = e.target === e.currentTarget)}
      onclick={(e) => {
        // The backdrop only, and the press has to have STARTED there.
        // A click's target is the common ancestor of press and release,
        // so a drag-select that begins on the report's text and ends
        // outside the panel fires this handler with the backdrop as its
        // target — dismissing the modal as the reader finishes
        // selecting a word.
        if (e.target === e.currentTarget && backdropPress) previewOpen = false;
        backdropPress = false;
      }}
    >
      <div
        class="w-full max-w-[min(112ch,calc(100vw-2rem))] border border-rule bg-paper shadow-sm"
        bind:this={previewPanel}
        tabindex="-1"
        role="dialog"
        aria-modal="true"
        aria-label="The report this job produced"
      >
        <div
          class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-rule bg-raised px-5 py-3"
        >
          <h2 class="m-0 min-w-0 font-mono text-md font-normal [overflow-wrap:anywhere]">
            {previewing?.title || previewing?.path}
          </h2>
          <div class="flex shrink-0 items-center gap-2">
            {#if previewBody}
              <!-- @decision(DL-288) -->
              <button type="button" class={secondary} onclick={copyReport} data-testid="report-copy">
                <span aria-live="polite"
                  >{previewCopied === 'copied' ? 'Copied' : previewCopied === 'failed' ? 'Could not copy' : 'Copy'}</span
                >
              </button>
            {/if}
            {#if job && previewing?.path && !previewExpired && !reportsExpired(job)}
              <a class={secondary} href={fileURL(job.id, previewing.path, true)}>Download</a>
            {/if}
            <button type="button" class={secondary} onclick={() => (previewOpen = false)}>
              Close
            </button>
          </div>
        </div>
        <div class="px-5 py-4 text-read">
          {#if previewExpired}
            <!-- @decision(DL-236) -->
            <p class="m-0 text-soft" data-testid="preview-expired">{expiredLine(job)}</p>
          {:else if previewFailed}
            <p class="m-0 text-rust">{previewFailed}</p>
          {:else if !previewBody}
            <p class="m-0 text-soft">Loading the report…</p>
          {:else if reportHTML}
            <!-- An image spov did not collect answers 404, and becomes its
                 alt text rather than a broken picture. @decision(DL-051) -->
            <div class="md-body" onerrorcapture={missingImage}>{@html reportHTML}</div>
          {:else}
            <!-- The renderer declined, so the reader sees exactly what
                 the agent wrote rather than an error about it. -->
            <p class="m-0 font-mono text-md leading-relaxed whitespace-pre-wrap">
              {previewBody}
            </p>
          {/if}
        </div>
      </div>
    </div>
  {/if}
{:else}
  <p class="text-soft">Loading…</p>
{/if}
