<script lang="ts">
  // Talk to a running session. POSTs /api/v1/sessions/{ref}/messages.
  // Everything that is a function is in ../lib/steer.ts.
  //
  // At every width the form is one rounded container: the text, and under
  // it a toolbar of a "+" that attaches, the model chip (which opens the
  // model and the choice of what follows) and a small round Send. Below
  // `md`, while the box is empty, unfocused and the options are shut, the
  // toolbar is folded away and Send sits beside the field.
  //
  // @decision(DL-059) @decision(DL-019) @decision(DL-052) @decision(DL-106) @decision(DL-117) @decision(DL-211)
  // @decision(DL-207) @decision(DL-208) @decision(DL-278)
  import { tick, untrack } from 'svelte';
  import { cubicOut } from 'svelte/easing';
  import { Tween } from 'svelte/motion';
  import { Grow, moving, ms, unroll } from '../lib/motion';
  import { api, unwrap } from '../lib/api/client';
  import { type Command, type Option, type Picked, attached, labelled, listNote, options, pick, pickCommand, row, slashQuery } from '../lib/slash';
  import type { Skill } from '../lib/slash';
  import {
    type DraftImage,
    type Offered,
    type SentImages,
    ImageAccept,
    TypeBytes,
    admit,
    cleanName,
    imageData,
    imageType,
    mayNotReadImages,
    notAttached,
    restoredImages,
    sizeLabel,
  } from '../lib/attachments';
  import {
    type After,
    type Delivery,
    type EchoTrack,
    type JobState,
    Failed,
    canStop,
    composerStatus,
    controlsNote,
    commandIn,
    compactSession,
    draftProblem,
    newMessageID,
    offersAfter,
    restoredDraft,
    resumable,
    send,
    sendability,
    sendsOnEnter,
    stop,
    touchFirst,
    stopOutcome,
  } from '../lib/steer';
  import { Committed } from '../lib/jobform';
  import { type ResumeView, resumed } from '../lib/resume';
  import AttachMenu from './AttachMenu.svelte';
  import Icon from './Icon.svelte';
  import ImageDialog from './ImageDialog.svelte';
  import InfoToggle from './InfoToggle.svelte';
  import { modelChip, type ModelVariants } from '../lib/reasoning';
  import { stateMark, stateWord } from '../lib/subagent';
  import { viewHref, type SubagentNode } from '../lib/subagentview';
  import ModelSwitch from './ModelSwitch.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import { secondary } from './ui';

  interface Props {
    /** The session to send into, as the API's path takes it. */
    ref: string;
    /**
     * Whether the page has read the session's jobs. "No job" and "not
     * read yet" are both undefined without it.
     */
    jobKnown: boolean;
    /** The state of the session's job, or undefined when it has none. */
    jobState?: JobState;
    /**
     * The job's id, which Resume needs: that endpoint is addressed by
     * job rather than by session. Undefined exactly when `jobState` is.
     */
    jobId?: string;
    /**
     * Whether a turn is running right now, derived by the page from
     * the log it already holds. Interrupt is drawn only while it is true.
     *
     * @decision(DL-059) @decision(DL-053)
     */
    inFlight: boolean;
    /**
     * How many subagents are working, which the status line says once
     * the agent's own turn is over.
     *
     * @decision(DL-144)
     */
    working?: number;
    /**
     * The working subagents the status line opens a list of, each a link
     * to its view.
     *
     * @decision(DL-265)
     */
    workingSubagents?: readonly SubagentNode[];
    /**
     * A click on a link to a subagent's view, which the page may take
     * over to switch view without loading it again.
     *
     * @decision(DL-265)
     */
    onview?: (ev: MouseEvent, agent: string) => void;
    /**
     * Whether a compaction of the conversation is running, which the
     * status line says.
     *
     * @decision(DL-262)
     */
    compacting?: boolean;
    /**
     * How many turns the page has seen end (`turnsEnded`), which tells
     * the interrupt's outcome when it no longer describes the last turn.
     *
     * @decision(DL-059)
     */
    turnsEnded?: number;
    /**
     * Whether an ask in the transcript waits on the reader.
     *
     * @decision(DL-020)
     */
    asking?: boolean;
    /**
     * The model the session is on, from the log; undefined draws no
     * switch.
     *
     * @decision(DL-014)
     */
    model?: string;
    /**
     * The reasoning modes the session's sandbox lists, as the page read
     * them, and how to ask it to read them again.
     *
     * @decision(DL-161)
     */
    variants?: ModelVariants;
    onVariantsStale?: () => void;
    /** Called at each step of a send, so the page can draw the echo. */
    onEcho: EchoTrack;
    /**
     * Called after an act that has already moved the job's row, so the
     * page can re-read it rather than waiting out its ten-second poll.
     * Awaited — see `release` — so a control can stay disabled until the
     * page has read what it did. It is `Resource.refresh`, which never
     * rejects.
     */
    onJobChanged?: () => void | Promise<void>;
    /**
     * Set while an interactive session's sandbox is starting: the user can
     * type immediately and queue one message to dispatch once running.
     *
     * @decision(DL-229)
     */
    starting?: boolean;
    /** True while one message is already queued waiting for a starting sandbox. */
    queued?: boolean;
    /** Called when the user submits a message while `starting` is true. */
    onQueueStart?: (text: string, id: string) => void;
    /** Text handed back into the box (e.g. a cancelled or failed starting queue). */
    restored?: { seq: number; text: string; key?: string } | null;
    /** Called once `restored` has been folded into the box so it is never replayed on remount. */
    onRestoredConsumed?: () => void;
    /**
     * Set on a stopped session that can resume: the box resumes it with
     * what is written, and draws no status line, chip or options.
     *
     * @decision(DL-165)
     */
    resume?: ResumeView;
    /** Called once a resume was accepted, so the page re-reads. */
    onResumed?: () => void | Promise<void>;
    /**
     * The running sandbox's id, which the skill list is kept for; empty
     * offers no skills.
     *
     * @decision(DL-211)
     */
    sandbox?: string;
    /**
     * Where the page keeps the images it sent, by message id. Without
     * it, or without a running sandbox, nothing is attached.
     *
     * @decision(DL-206) @decision(DL-207)
     */
    sent?: SentImages;
  }

  const {
    ref,
    jobKnown,
    jobState,
    jobId,
    inFlight,
    working = 0,
    workingSubagents = [],
    onview,
    compacting = false,
    turnsEnded = 0,
    asking = false,
    model,
    variants,
    onVariantsStale,
    onEcho,
    onJobChanged,
    starting = false,
    queued = false,
    onQueueStart,
    restored = null,
    onRestoredConsumed,
    resume,
    onResumed,
    sandbox = '',
    sent,
  }: Props = $props();

  // Compact chrome when there is no live sandbox yet (resuming a stopped
  // session, or waiting for a sandbox to finish starting). @decision(DL-229)
  const compact = $derived(Boolean(resume || starting));

  // The skill autocomplete. The list is read from the sandbox only when
  // a slash opens it, kept for that sandbox, and read again for another
  // one, after a failed read, or while it was empty.
  //
  // @decision(DL-211)
  let caret = $state(0);
  let picked = $state<Picked | null>(null);
  let listState = $state<'loading' | 'ready' | 'failed' | 'idle'>('idle');
  let skillList = $state<Skill[]>([]);
  let listFor = '';
  let active = $state(0);
  let dismissed = $state(false);
  // A list closed by picking a command (or by giving one back), which a
  // change of the token opens again; one the reader closed with Escape
  // stays closed. @decision(DL-261)
  let closedByCommand = false;
  let wasOpen = false;
  const skillsOn = $derived(!compact && sandbox !== '');
  const query = $derived(skillsOn ? slashQuery(text, caret) : null);
  const listOpen = $derived(query !== null && !dismissed);
  // Each row names its repository only when the list's skills come
  // from two or more. @decision(DL-264)
  const skillLabels = $derived(labelled(skillList));
  // The composer's own commands are offered whatever the skill list's
  // state. @decision(DL-261)
  const offered = $derived<Option[]>(query !== null ? options(listState === 'ready' ? skillList : [], query) : []);
  // The highlighted option, never past the end of a narrowed list.
  const current = $derived(Math.min(active, Math.max(offered.length - 1, 0)));
  const said = $derived(query === null || listState === 'idle' ? '' : listNote(listState, skillList, query, offered.length));

  async function readSkills() {
    const forSandbox = sandbox;
    listFor = forSandbox;
    listState = 'loading';
    try {
      const got = await unwrap(await api.GET('/api/v1/sessions/{ref}/skills', { params: { path: { ref } } }));
      if (listFor !== forSandbox) return;
      // An answer for a sandbox the session has since left is read
      // again on the next slash.
      if (sandbox !== forSandbox) {
        listState = 'idle';
        return;
      }
      skillList = got.skills ?? [];
      listState = 'ready';
    } catch {
      if (listFor === forSandbox) listState = 'failed';
    }
  }

  // Where the caret is, and whether a list just opened, from the box's
  // own value: read on every input, caret move and press in it.
  let lastQuery: string | null = null;
  function onCaret(event: Event) {
    const area = event.currentTarget as HTMLTextAreaElement;
    caret = area.selectionStart ?? 0;
    const q = skillsOn ? slashQuery(area.value, caret) : null;
    // A narrowed list starts at its first option again, and a list
    // closed by picking a command opens again once the token changes.
    // @decision(DL-261)
    if (q !== lastQuery) {
      active = 0;
      if (q !== null && closedByCommand) {
        dismissed = false;
        closedByCommand = false;
      }
    }
    lastQuery = q;
    const opening = q !== null && !wasOpen;
    wasOpen = q !== null;
    if (!opening) return;
    dismissed = false;
    active = 0;
    const stale = listFor !== sandbox || listState === 'failed' || listState === 'idle' || (listState === 'ready' && skillList.length === 0);
    if (stale && listState !== 'loading') void readSkills();
  }

  // A row's pick: a command fills the box with itself and closes the
  // list, so Enter then sends it; a skill writes its token. @decision(DL-261)
  async function choose(option: Option) {
    if (option.kind === 'command') return chooseCommand(option.command);
    return chooseSkill(option.skill);
  }

  async function chooseCommand(command: Command) {
    text = pickCommand(command);
    picked = null;
    caret = text.length;
    lastQuery = command.id;
    dismissed = true;
    closedByCommand = true;
    await tick();
    // @decision(DL-155)
    if (box && document.activeElement === box) box.setSelectionRange(caret, caret);
  }

  async function chooseSkill(skill: Skill) {
    const r = pick(text, skill);
    text = r.text;
    picked = r.picked;
    caret = r.picked.token.length + 1;
    wasOpen = false;
    await tick();
    // The caret after the token, in the box that already has focus;
    // nothing focuses it from script. @decision(DL-155)
    if (box && document.activeElement === box) box.setSelectionRange(caret, caret);
  }

  // A press on an option keeps the box's focus, so a phone's keyboard
  // stays up. @decision(DL-155)
  const keepBoxFocus = (event: Event) => event.preventDefault();

  // The box was written from script (a send cleared it, a refusal gave
  // the words back): the next slash opens the list afresh.
  function rewritten() {
    wasOpen = false;
    dismissed = false;
    closedByCommand = false;
    lastQuery = null;
  }

  // The highlighted option stays in view as the arrows move.
  $effect(() => {
    if (!listOpen) return;
    document.getElementById(`composer-skill-${current}`)?.scrollIntoView?.({ block: 'nearest' });
  });

  let text = $state('');
  // What follows this message on a running job. Back to continue after
  // every send, so a handover is never left set by accident.
  //
  // @decision(DL-059) @decision(DL-052)
  let after = $state<After>('continue');
  let sending = $state(false);
  let failure = $state<unknown>(undefined);
  // What the failure was of, for its line. @decision(DL-261)
  let failedAct = $state<'message' | 'compact'>('message');
  let box = $state<HTMLTextAreaElement | null>(null);
  // The id to send again, set when the last send failed in a way that
  // does not say whether the sandbox took the message.
  //
  // @decision(DL-059)
  let replay = '';
  // The act the replay id was minted for: a retry by another button or
  // with another choice is a new message, not a replay.
  //
  // @decision(DL-059)
  let replayAct = '';

  const allowed = $derived(sendability(jobState));
  const choosesAfter = $derived(offersAfter(jobState, jobKnown));
  // The images attached to the draft, and the line that says which were
  // not. @decision(DL-207)
  let images = $state<DraftImage[]>([]);
  let attachNote = $state('');
  let previewIndex = $state<number | null>(null);
  let previewOpener = $state<HTMLElement | null>(null);

  function openPreview(event: MouseEvent, i: number) {
    event.stopPropagation();
    previewOpener = event.currentTarget as HTMLElement;
    previewIndex = i;
  }
  // Only a box that may attach holds them: a session that stopped
  // running neither draws nor sends what was attached before.
  const drafted = $derived(attachable ? images : []);
  // @decision(DL-261)
  const problem = $derived(draftProblem(text, drafted.length, skillsOn));
  const commandProblem = $derived(skillsOn && commandIn(text) !== null ? problem : '');
  // Without a running sandbox /compact is neither offered nor queued as
  // a message. @decision(DL-261)
  const waitingCommand = $derived(compact && commandIn(text) === 'compact' ? 'Compact once the session is running' : '');
  // A choice the page no longer offers is sent as the default.
  const following = $derived<After>(choosesAfter ? after : 'continue');
  // Stoppable AND in flight: Interrupt is drawn.
  //
  // @decision(DL-059)
  const stoppable = $derived(canStop(jobState) && inFlight);

  // Interrupt, and what came back.
  //
  // @decision(DL-059) @decision(DL-053)
  let stopping = $state(false);
  let stopSaid = $state('');
  let stopFailure = $state<unknown>(undefined);
  // The outcome describes the turn that just ended, so it clears when
  // the next one begins. Reads `inFlight` and writes `stopSaid`, which
  // it does not read, so it cannot re-dirty its own dependency.
  //
  // @decision(DL-059) @decision(DL-062)
  $effect(() => {
    if (!inFlight) return;
    stopSaid = '';
    stopFailure = undefined;
  });
  // The interrupted turn's end and the start of the turn it resumes can
  // arrive in one batch, or before the answer, and then `inFlight` never
  // falls for the effect above. So the outcome is also withheld once a
  // turn after the interrupted one has ended.
  //
  // @decision(DL-059)
  let stopEndsAt = $state(0);
  const stopShown = $derived(stopSaid !== '' && turnsEnded <= stopEndsAt);

  // Resume: the endpoint of DL-054. Requires the id as well as the
  // state — they arrive together off one job object.
  //
  // @decision(DL-059) @decision(DL-054)
  const releasable = $derived(resumable(jobState) && jobId !== undefined);

  // One bar above the box: the state, then every control. Only Resume
  // job on a blocked job is explained, behind an (i).
  //
  // @decision(DL-059) @decision(DL-221) @decision(DL-229)
  const status = $derived(compact ? null : composerStatus(jobState, inFlight, asking, working, compacting));
  const explained = $derived(controlsNote(jobState, releasable));
  let controlsOpen = $state(false);
  // The working subagents' list, opened from the status line. @decision(DL-265)
  let workersOpen = $state(false);
  let workersAnchor = $state<HTMLElement | null>(null);
  const canOpenWorkers = $derived(status?.subagents === true && workingSubagents.length > 0);
  $effect(() => {
    if (!canOpenWorkers) workersOpen = false;
  });
  $effect(() => {
    if (!workersOpen) return;
    const away = (e: PointerEvent) => {
      if (workersAnchor && !workersAnchor.contains(e.target as Node)) workersOpen = false;
    };
    const key = (e: KeyboardEvent) => {
      if (e.key === 'Escape') workersOpen = false;
    };
    window.addEventListener('pointerdown', away);
    window.addEventListener('keydown', key);
    return () => {
      window.removeEventListener('pointerdown', away);
      window.removeEventListener('keydown', key);
    };
  });
  // Whether the options a phone folds away are open.
  //
  // @decision(DL-106)
  let optionsOpen = $state(false);
  // How much of the options panel is drawn, from none (0) to all (1).
  //
  // @decision(DL-278)
  const panel = Tween.of(() => (optionsOpen ? 1 : 0), {
    duration: () => ms(Grow),
    easing: cubicOut,
  });
  let panelBody = $state<HTMLElement | null>(null);
  const panelHeight = $derived(panel.current < 1 ? `${panel.current * (panelBody?.offsetHeight ?? 0)}px` : 'auto');
  // Focus inside the panel goes back to the chip as it closes, or the
  // toolbar would fold under the reader. @decision(DL-278)
  function toggleOptions(event: MouseEvent) {
    const chipButton = event.currentTarget as HTMLElement;
    if (optionsOpen && panelBody?.contains(document.activeElement)) chipButton.focus();
    optionsOpen = !optionsOpen;
  }
  // The model and its reasoning mode, if any.
  //
  // @decision(DL-161)
  const modelShort = $derived(model ? modelChip(model) : '');
  const chip = $derived(
    `${modelShort || 'Options'}${choosesAfter && following === 'handover' ? ' · hand over' : ''}`,
  );
  // The field grows with its text at every width; the stylesheet's
  // max-height (40dvh) is what stops it and makes it scroll.
  //
  // Measured with the composer's height held: a page that is shorter for
  // the measuring clamps the scroll, which the tail latch reads as the
  // reader leaving the end.
  //
  // @decision(DL-106) @decision(DL-117) @decision(DL-208) @decision(DL-298)
  let whole = $state<HTMLElement | null>(null);
  $effect(() => {
    void text;
    if (!box) return;
    if (whole) whole.style.minHeight = `${whole.offsetHeight}px`;
    box.style.height = 'auto';
    box.style.height = `${box.scrollHeight}px`;
    if (whole) whole.style.minHeight = '';
  });
  // Whether focus is somewhere in the form. It folds the phone toolbar
  // and nothing else, so it needs no care on a wider screen.
  //
  // @decision(DL-117)
  let focused = $state(false);
  // The toolbar is folded only when nothing asks for it: no focus, no
  // words, no options (nor any still closing), no send in flight.
  //
  // @decision(DL-117)
  // From `md` it is always shown, except on a box that would resume,
  // which has nothing on it but Send. @decision(DL-208)
  let wide = $state(typeof window !== 'undefined' && window.matchMedia?.('(min-width: 48rem)').matches === true);
  $effect(() => {
    const mq = window.matchMedia?.('(min-width: 48rem)');
    if (!mq) return;
    wide = mq.matches;
    const on = () => (wide = mq.matches);
    mq.addEventListener?.('change', on);
    return () => mq.removeEventListener?.('change', on);
  });
  const toolbar = $derived((wide && !compact) || focused || text !== '' || optionsOpen || panel.current > 0 || sending || drafted.length > 0);
  // Focus that left the form folds it; focus that moved inside does not.
  //
  // @decision(DL-117)
  function onFocusOut(event: FocusEvent) {
    const next = event.relatedTarget;
    if (next instanceof Node && event.currentTarget instanceof Node && event.currentTarget.contains(next)) return;
    focused = false;
    menuOpen = false;
  }
  // The toolbar's buttons take no focus from the box on a press. On a
  // touch screen the box would blur at the press, the toolbar fold, and
  // the click land on whatever moved under the finger.
  //
  // @decision(DL-117)
  const keepFocus = (event: Event) => event.preventDefault();
  let resuming = $state(false);
  let resumeFailure = $state<unknown>(undefined);

  async function halt() {
    if (stopping) return;
    stopping = true;
    stopFailure = undefined;
    stopSaid = '';
    stopEndsAt = turnsEnded + 1;
    try {
      const was = await stop(() =>
        api.POST('/api/v1/sessions/{ref}/interrupt', {
          params: { path: { ref } },
          // No conversation named — the server resolves it.
          // @decision(DL-019)
          body: {},
        }),
      );
      stopSaid = stopOutcome(was);
      // No re-read here: the row does not move on this call, so the
      // resource's own poll is what finds the move.
      //
      // @decision(DL-053) @decision(DL-052)
    } catch (err) {
      stopFailure = err;
    } finally {
      stopping = false;
    }
  }

  async function release() {
    // `releasable` already withholds the button without a jobId; this
    // is the compiler's guard against a request to `/jobs/undefined`.
    if (!jobId || resuming) return;
    resuming = true;
    resumeFailure = undefined;
    try {
      await unwrap(await api.POST('/api/v1/jobs/{id}/resume', { params: { path: { id: jobId } } }));
      // Held until the re-read lands, not just the 204, or clearing
      // `resuming` early re-enables the button against a stale
      // `steered` and a second press gets a 409.
      //
      // @decision(DL-059) @decision(DL-054)
      await onJobChanged?.();
    } catch (err) {
      resumeFailure = err;
    } finally {
      resuming = false;
    }
  }

  // Interrupt and Resume share one line above the box. The button goes
  // last in the source as well as on the right, so reading order and
  // tab order agree.
  //
  // @decision(DL-056)
  // Interrupt and Resume are text on the status line with a 44
  // px tap area, which the negative margin keeps from making the line tall.
  //
  // @decision(DL-117)
  // At every width. @decision(DL-208)
  const slim =
    '-my-3 min-h-11 border-0 bg-transparent px-2 py-0 text-sm font-semibold text-ink hover:bg-transparent underline decoration-rule-2 underline-offset-[3px]';
  const kbd = 'rounded-[3px] border border-b-2 border-rule-2 bg-raised px-1 font-sans text-xs text-soft';

  // Attaching: offered only where a message can go to a running
  // sandbox, never on a box that would resume a stopped session.
  //
  // @decision(DL-207) @decision(DL-204)
  const attachable = $derived(!compact && sandbox !== '' && sent !== undefined);
  let menuOpen = $state(false);
  // A folded toolbar takes its menu with it.
  $effect(() => {
    if (!toolbar) menuOpen = false;
  });
  let picker = $state<HTMLInputElement | null>(null);
  // The models list, read once an image is first attached, says whether
  // the session's model takes images. @decision(DL-207)
  let imageModels = $state<{ models: string[]; image_input?: string[] | null }[] | undefined>(undefined);
  let modelsAsked = false;
  const imageWarning = $derived(drafted.length > 0 && mayNotReadImages(model, imageModels));
  let draftKeys = 0;

  // A file's first bytes, or the whole of it as a data: URL, read by the
  // browser's own reader.
  const readAs = <T,>(blob: Blob, how: 'buffer' | 'url') =>
    new Promise<T>((resolve, reject) => {
      const r = new FileReader();
      r.onload = () => resolve(r.result as T);
      r.onerror = () => reject(r.error);
      if (how === 'buffer') r.readAsArrayBuffer(blob);
      else r.readAsDataURL(blob);
    });

  // Each file is taken or refused from its size and its first bytes
  // before any is read whole, and one that cannot be read is named.
  async function attach(files: readonly File[]) {
    if (!attachable || files.length === 0) return;
    const unreadable: string[] = [];
    const heads = await Promise.allSettled(files.map((f) => readAs<ArrayBuffer>(f.slice(0, TypeBytes), 'buffer')));
    const offered: (Offered & { file: File })[] = [];
    heads.forEach((h, i) => {
      if (h.status === 'fulfilled') offered.push({ name: files[i].name, size: files[i].size, head: new Uint8Array(h.value), file: files[i] });
      else unreadable.push(`${files[i].name || 'a file'} could not be read`);
    });
    const r = admit(images, offered);
    const reads = await Promise.allSettled(r.taken.map((i) => readAs<string>(offered[i].file, 'url')));
    const added: DraftImage[] = [];
    reads.forEach((read, j) => {
      const f = offered[r.taken[j]];
      if (read.status === 'rejected') {
        unreadable.push(`${f.name || 'a file'} could not be read`);
        return;
      }
      // Typed by its bytes, whatever the file says it is.
      const url = `data:${imageType(f.head)};base64,${imageData({ url: read.value })}`;
      added.push({ key: `img${++draftKeys}`, name: cleanName(f.name), size: f.size, url });
    });
    // Another attach may have finished meanwhile: the limits hold.
    images = restoredImages(images, added);
    attachNote = notAttached([...r.refused, ...unreadable]);
    if (!modelsAsked && images.length > 0) {
      modelsAsked = true;
      api.GET('/api/v1/models').then(
        (res) => (imageModels = res.data?.providers ?? undefined),
        () => {},
      );
    }
  }

  function unattach(key: string) {
    images = images.filter((img) => img.key !== key);
    attachNote = '';
    previewIndex = null;
    previewOpener = null;
  }

  // A pasted image is attached rather than pasted as text; text pastes
  // as it always did.
  function onPaste(event: ClipboardEvent) {
    if (!attachable) return;
    // Copied text often comes with a picture of itself: text wins.
    if ([...(event.clipboardData?.types ?? [])].includes('text/plain')) return;
    const files = [...(event.clipboardData?.files ?? [])];
    if (files.length === 0) return;
    event.preventDefault();
    void attach(files);
  }

  // A file dropped anywhere on the page is attached, with the composer
  // outlined while a drag that holds files is over it. A file dropped
  // where nothing attaches is still not opened in place of the page.
  let dragging = $state(false);
  $effect(() => {
    const can = attachable;
    const holdsFiles = (e: DragEvent) => [...(e.dataTransfer?.types ?? [])].includes('Files');
    let depth = 0;
    const enter = (e: DragEvent) => {
      if (!holdsFiles(e) || !can) return;
      depth++;
      dragging = true;
    };
    const over = (e: DragEvent) => {
      if (holdsFiles(e)) e.preventDefault();
    };
    const leave = (e: DragEvent) => {
      if (!holdsFiles(e)) return;
      depth = e.relatedTarget === null ? 0 : Math.max(0, depth - 1);
      if (depth === 0) dragging = false;
    };
    const drop = (e: DragEvent) => {
      if (!holdsFiles(e)) return;
      e.preventDefault();
      depth = 0;
      dragging = false;
      if (can) void attach([...(e.dataTransfer?.files ?? [])]);
    };
    window.addEventListener('dragenter', enter);
    window.addEventListener('dragover', over);
    window.addEventListener('dragleave', leave);
    window.addEventListener('drop', drop);
    return () => {
      window.removeEventListener('dragenter', enter);
      window.removeEventListener('dragover', over);
      window.removeEventListener('dragleave', leave);
      window.removeEventListener('drop', drop);
      dragging = false;
    };
  });

  function pickImages() {
    picker?.click();
  }

  async function onPicked(event: Event) {
    const input = event.currentTarget as HTMLInputElement;
    const files = [...(input.files ?? [])];
    input.value = '';
    await attach(files);
  }

  // The rows of the form's grid, which an image row moves down.
  const fieldRow = $derived(drafted.length > 0 ? 2 : 1);

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    await go('steer');
  }

  // Text restored from a cancelled or failed starting queue. @decision(DL-229)
  let lastRestored = 0;
  $effect(() => {
    if (!restored || restored.seq === lastRestored) return;
    lastRestored = restored.seq;
    const words = restored.text;
    untrack(() => {
      text = restoredDraft(words, text);
      // It may have arrived, so it goes again under the same id.
      if (restored?.key && text === words) {
        replay = restored.key;
        replayAct = 'message';
      }
      rewritten();
      onRestoredConsumed?.();
    });
  });

  // Send steers: the agent reads it once its current step finishes.
  //
  // @decision(DL-059) @decision(DL-019) @decision(DL-229)
  // How many messages have left, so the arrow leaves with each.
  // @decision(DL-310)
  let flown = $state(0);
  function fly(_: Element, { out = false }: { out?: boolean } = {}) {
    return moving(Grow, (_t, u) => `transform:translateY(${(out ? -26 : 26) * u}px)`);
  }
  async function go(delivery: Delivery) {
    // The markup's `disabled` is not the guard: a form can be submitted
    // by Enter, by requestSubmit or by an extension. A job state that
    // refuses a message is not checked here — the form is not rendered
    // at all in that case.
    if (problem || waitingCommand || sending || committed || queued) return;
    if (resume) return goResume();
    if (starting) {
      const words = text;
      const key = newMessageID();
      failure = undefined;
      text = '';
      rewritten();
      onQueueStart?.(words, key);
      return;
    }
    // @decision(DL-261)
    if (skillsOn && commandIn(text) === 'compact') return goCompact();
    const words = text;
    // A retry with other images is another message. @decision(DL-207)
    const act = `${delivery}/${following}/${drafted.map((img) => img.key).join(',')}`;
    if (act !== replayAct) replay = '';
    replayAct = act;
    sending = true;
    failure = undefined;
    failedAct = 'message';
    // The skill goes with these words, and a pick made while they are
    // in flight belongs to the next message. @decision(DL-211)
    const sentPick = picked;
    picked = null;
    // The images go with them too, kept by the message's id for the
    // page's life so the echo and then the transcript draw them.
    // @decision(DL-206) @decision(DL-207)
    const sentImages = drafted;
    const key = replay || newMessageID();
    if (sentImages.length > 0) sent?.keep(key, sentImages);
    // Kept under the server's id before the echo takes it, so the
    // thumbnails never leave the page.
    const track: EchoTrack =
      sentImages.length > 0 && sent
        ? { ...onEcho, sent: (k, id) => (sent.rename(k, id), onEcho.sent(k, id)) }
        : onEcho;
    images = [];
    attachNote = '';
    previewIndex = null;
    previewOpener = null;
    // Cleared at once, as a chat app does, and the box is never
    // disabled, so it keeps its focus and a phone keeps its keyboard up.
    // The words are in the transcript as the echo meanwhile.
    //
    // @decision(DL-155)
    text = '';
    flown++;
    rewritten();
    try {
      // @decision(DL-210) @decision(DL-211)
      await send(words, delivery, (body) => api.POST('/api/v1/sessions/{ref}/messages', {
        params: { path: { ref } },
        body,
      }), track, replay, () => key, undefined, following, attached(words, sentPick),
        sentImages.map((img) => ({ name: img.name, data: imageData(img) })));
      replay = '';
      after = 'continue';
    } catch (err) {
      failure = err instanceof Failed ? err.cause : err;
      replay = err instanceof Failed ? err.replay : '';
      // A refusal gives the words back, ahead of anything written since.
      //
      // @decision(DL-059) @decision(DL-155)
      text = restoredDraft(words, text);
      rewritten();
      if (!picked) picked = sentPick;
      images = restoredImages(sentImages, images);
      // A refusal the server decided never reached the sandbox: nothing
      // will draw what was kept for it.
      if (replay === '') sent?.forget(key);
    } finally {
      sending = false;
    }
  }

  // /compact asks the server to compact the conversation: no bubble is
  // drawn, the box is cleared and keeps its focus, and a refusal gives
  // the words back; an answer that could not be read keeps its id for
  // the retry. @decision(DL-261) @decision(DL-059) @decision(DL-155)
  async function goCompact() {
    const words = text;
    if (replayAct !== 'compact') replay = '';
    replayAct = 'compact';
    sending = true;
    failure = undefined;
    failedAct = 'compact';
    picked = null;
    const key = replay || newMessageID();
    text = '';
    rewritten();
    try {
      await compactSession((body) => api.POST('/api/v1/sessions/{ref}/compact', { params: { path: { ref } }, body }), key);
      replay = '';
    } catch (err) {
      failure = err instanceof Failed ? err.cause : err;
      replay = err instanceof Failed ? err.replay : '';
      text = restoredDraft(words, text);
      rewritten();
      // The command given back is not offered again over itself.
      dismissed = true;
      closedByCommand = true;
      lastQuery = slashQuery(text, text.length);
    } finally {
      sending = false;
    }
  }

  // A resume that may have happened while its answer could not be read
  // keeps Send off while still on the stopped-session resume box; once
  // the session moves on (starting or running), the lock clears.
  //
  // @decision(DL-165) @decision(DL-090) @decision(DL-229)
  let committed = $state(false);
  $effect(() => {
    if (!resume) committed = false;
  });
  // A stopped session's box resumes it with what was written, cleared at
  // once, echoed immediately, and given back on a refusal.
  //
  // @decision(DL-165) @decision(DL-090) @decision(DL-229)
  async function goResume() {
    const words = text;
    const trimmed = words.trim();
    const key = newMessageID();
    sending = true;
    failure = undefined;
    text = '';
    rewritten();
    onEcho.open({ key, id: key, text: trimmed, at: Date.now(), sending: true, resuming: true });
    try {
      // No conversation named, as a send names none: the server steers an
      // omitted one into the session's oldest. @decision(DL-019)
      await resumed(
        (body) => api.POST('/api/v1/sessions/{ref}/resume', { params: { path: { ref } }, body }),
        { text: trimmed, id: key },
      );
      onEcho.sent(key, key);
      await onResumed?.();
    } catch (err) {
      failure = err;
      if (err instanceof Committed) {
        committed = true;
        onEcho.sent(key, key);
      } else {
        onEcho.failed(key);
        text = restoredDraft(words, text);
        rewritten();
      }
    } finally {
      sending = false;
    }
  }

  // On a touch screen Enter writes a new line and the button sends.
  //
  // @decision(DL-106)
  const touch = touchFirst();

  function onKeydown(event: KeyboardEvent) {
    // The open list takes the arrows, Tab, Escape, and on a keyboard a
    // plain Enter; a touch screen's Enter still writes a new line, and
    // Ctrl or Cmd-Enter still sends. Nothing is taken while an input
    // method composes.
    //
    // @decision(DL-211) @decision(DL-106)
    if (event.isComposing || event.keyCode === 229) return;
    if (listOpen && offered.length > 0) {
      const enter = event.key === 'Enter' && !event.shiftKey && !event.ctrlKey && !event.metaKey && !touch;
      if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
        event.preventDefault();
        const n = offered.length;
        active = (active + (event.key === 'ArrowDown' ? 1 : n - 1)) % n;
        return;
      }
      if (enter || event.key === 'Tab') {
        event.preventDefault();
        void choose(offered[current]);
        return;
      }
    }
    if (listOpen && event.key === 'Escape') {
      event.preventDefault();
      dismissed = true;
      closedByCommand = false;
      return;
    }
    if (!sendsOnEnter(event, touch)) return;
    event.preventDefault();
    void go('steer');
  }
</script>

<!-- As wide as the dock it stands in, which is the reading column's
     width. @decision(DL-059) @decision(DL-298) -->
<section
  bind:this={whole}
  aria-label="Talk to this session"
>
  {#if failure}
    <div class="mb-4"><Problem error={failure} what={failedAct === 'compact' ? 'compacting the session' : 'that message'} /></div>
  {/if}

  {#if stopFailure}
    <div class="mb-4"><Problem error={stopFailure} what="interrupting the turn" /></div>
  {/if}

  <!-- The state, then the controls: Interrupt only while there is a
       turn to stop (in-flight comes from the log already held, with no
       poll), Resume only where the endpoint accepts it. Outside the
       form: `canStop` and the form's guard are separate rules, and
       sending is refused on a `blocked` job, where Resume matters most.
       @decision(DL-059) @decision(DL-053) @decision(DL-054) -->
  {#if status || stoppable}
    <!-- @decision(DL-310) -->
    <div class="pb-3 max-lg:pb-2 max-md:pb-1.5" bind:this={workersAnchor} data-testid="composer-status" transition:unroll>
      <div class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 text-md">
        <div class="flex items-center gap-2">
          {#if status && canOpenWorkers}
            <!-- The status line opens the working subagents beneath it, in
                 the composer's own column, each a link to its own view.
                 @decision(DL-265) -->
            <button
              type="button"
              class="relative inline-flex cursor-pointer items-center gap-1 border-0 bg-transparent p-0 text-md hover:underline hover:decoration-rule-2 hover:underline-offset-[3px] focus-visible:underline focus-visible:underline-offset-[3px] focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 after:absolute after:-inset-2 after:content-['']"
              aria-expanded={workersOpen}
              aria-controls="composer-subagents"
              data-testid="composer-subagents-toggle"
              onmousedown={keepFocus}
              onclick={() => (workersOpen = !workersOpen)}
            >
              <StateMark mark={status.mark} word={status.word} class="breathe" />
              <Icon name="chevron" class="size-3 shrink-0 text-faint transition-transform {workersOpen ? '-rotate-90' : 'rotate-90'}" />
            </button>
          {:else if status}
            <StateMark mark={status.mark} word={status.word} class="breathe" />
          {/if}
        </div>
        <span class="flex flex-wrap items-center gap-2">
          {#if stoppable}
            <button type="button" data-testid="composer-stop" class="{secondary} {slim}" onclick={halt} disabled={stopping}
              >{stopping ? 'Interrupting…' : 'Interrupt'}</button
            >
          {/if}
          {#if releasable}
            <button type="button" data-testid="composer-resume" class="{secondary} {slim}" onclick={release} disabled={resuming}
              >{resuming ? 'Resuming…' : 'Resume job'}</button
            >
          {/if}
          {#if explained}
            <span data-testid="composer-controls-info"
              ><InfoToggle label="What Resume job does" controls="composer-controls-note" bind:open={controlsOpen} /></span
            >
          {/if}
        </span>
      </div>
      {#if canOpenWorkers && workersOpen}
        <div
          id="composer-subagents"
          aria-label="Working subagents"
          class="mt-2 max-h-[min(20rem,40dvh)] overflow-y-auto rounded-2xl border border-rule-2 bg-raised"
          data-testid="composer-subagents-list"
        >
          <ul class="m-0 flex list-none flex-col divide-y divide-rule p-0">
            {#each workingSubagents as node (node.id)}
              <li>
                <a
                  class="flex min-w-0 items-center justify-between gap-3 px-3.5 py-2.5 text-md text-ink no-underline hover:bg-sunk focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
                  href={viewHref(ref, node.id)}
                  data-testid="composer-subagent-link"
                  onclick={(ev) => {
                    workersOpen = false;
                    onview?.(ev, node.id);
                  }}
                >
                  <span class="min-w-0 truncate" title={node.label}>{node.label}</span>
                  <StateMark class="shrink-0 text-sm font-normal" mark={stateMark(node.state)} word={stateWord(node.state)} />
                </a>
              </li>
            {/each}
          </ul>
        </div>
      {/if}
    </div>
    {#if controlsOpen && explained}
      <p id="composer-controls-note" class="-mt-1 mb-3 text-sm leading-snug text-soft" data-testid="composer-resume-note">
        {explained}
      </p>
    {/if}
  {/if}

  {#if stopShown}
    <p class="mt-0 mb-3 text-md text-soft" data-testid="composer-stopped">{stopSaid}</p>
  {/if}

  {#if resumeFailure}
    <div class="mb-4"><Problem error={resumeFailure} what="resuming the job" /></div>
  {/if}

  {#if allowed.can && listOpen && (said !== '' || offered.length > 0)}
    <!-- The skills a slash at the start of the message offers: one
         element above the form, never a second copy, drawn as text.
         @decision(DL-211) -->
    <div class="mb-2 max-h-[40vh] max-w-full overflow-y-auto rounded-ctl border border-rule-2 bg-raised py-1 shadow-sm" data-testid="composer-skills">
      {#if offered.length > 0}
        <ul id="composer-skills" role="listbox" aria-label="Commands and skills" class="m-0 list-none p-0">
          {#each offered as option, i (option.key)}
            <!-- Picked by a press; the keyboard is the box's, through
                 aria-activedescendant. -->
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <li
              id="composer-skill-{i}"
              role="option"
              tabindex="-1"
              aria-selected={i === current}
              class="cursor-pointer px-3 py-1.5 text-md {i === current ? 'bg-sunk' : ''} hover:bg-sunk"
              data-testid={option.kind === 'command' ? 'composer-command' : 'composer-skill'}
              onmousedown={keepBoxFocus}
              onclick={() => void choose(option)}
            >
              {#if option.kind === 'command'}
                <!-- One of the composer's own commands. @decision(DL-261) -->
                <span class="font-mono font-medium text-ink">/{option.command.name}</span>
                <span class="block truncate text-sm text-soft">{option.command.description}</span>
              {:else}
                {@const shown = row(option.skill, skillLabels)}
                <span class="flex items-baseline gap-1.5">
                  <span class="min-w-0 truncate font-medium text-ink">{shown.name}</span>
                  {#if shown.repo}<span class="shrink-0 text-xs text-faint" data-testid="composer-skill-repo">{shown.repo}</span>{/if}
                  {#if shown.id}<span class="min-w-0 truncate font-mono text-xs text-faint">/{shown.id}</span>{/if}
                </span>
                {#if option.skill.description}<span class="block truncate text-sm text-soft">{option.skill.description}</span>{/if}
              {/if}
            </li>
          {/each}
        </ul>
      {/if}
      <!-- The skill list's state stays said below the commands.
           @decision(DL-261) -->
      {#if said}
        <p class="m-0 px-3 py-1.5 text-sm text-soft" role="status" data-testid="composer-skills-note">{said}</p>
      {/if}
    </div>
  {/if}

  {#if allowed.can}
    <!-- One container at every width: the attached images, the field,
         a toolbar of the "+", the chip and Send, and the options the chip
         opens. Each control is drawn once; below `md` the toolbar folds
         and Send sits beside the field. @decision(DL-117) @decision(DL-208) -->
    <form
      onsubmit={submit}
      onfocusin={() => (focused = true)}
      onfocusout={onFocusOut}
      data-testid="composer"
      data-toolbar={toolbar ? 'open' : 'folded'}
      data-dragging={dragging || undefined}
      class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-2 gap-y-0 rounded-2xl border bg-raised p-1 focus-within:border-olive dark:bg-paper {dragging
        ? 'border-olive ring-2 ring-olive/40'
        : 'border-rule-2'}"
    >
      {#if drafted.length > 0}
        <!-- @decision(DL-207) @decision(DL-233) -->
        <div class="col-span-2 flex flex-wrap gap-2 px-2 pt-2" style="grid-row: 1" data-testid="composer-images">
          {#each drafted as img, i (img.key)}
            <span class="relative block" data-testid="composer-image">
              <button
                type="button"
                class="block cursor-zoom-in overflow-hidden rounded-lg border border-rule-2 bg-sunk p-0 focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
                aria-label="Open {img.name || 'image'}"
                data-testid="composer-image-open"
                onmousedown={keepFocus}
                onclick={(e) => openPreview(e, i)}
              >
                <img src={img.url} alt={img.name} class="block size-12 object-cover" />
              </button>
              <button
                type="button"
                class="absolute -top-1.5 -right-1.5 z-10 grid size-5 cursor-pointer place-items-center rounded-full border border-rule-2 bg-raised p-0 text-soft after:absolute after:-top-3.5 after:-right-3.5 after:-bottom-1 after:-left-1 after:content-[''] hover:text-ink focus-visible:outline-2 focus-visible:outline-olive"
                aria-label="Remove {img.name}, {sizeLabel(img.size)}"
                data-testid="composer-image-remove"
                onmousedown={keepFocus}
                onclick={() => unattach(img.key)}><Icon name="cross" class="size-3" /></button
              >
            </span>
          {/each}
        </div>
      {/if}

      <label class="sr-only" for="composer-text">Message</label>
      <textarea
        id="composer-text"
        bind:this={box}
        bind:value={text}
        onkeydown={onKeydown}
        oninput={onCaret}
        onkeyup={onCaret}
        onclick={onCaret}
        onselect={onCaret}
        onpaste={onPaste}
        role={skillsOn ? 'combobox' : undefined}
        aria-autocomplete={skillsOn ? 'list' : undefined}
        aria-expanded={skillsOn ? listOpen && offered.length > 0 : undefined}
        aria-controls={listOpen && offered.length > 0 ? 'composer-skills' : undefined}
        aria-activedescendant={listOpen && offered.length > 0 ? `composer-skill-${current}` : undefined}
        rows="1"
        enterkeyhint={touch ? 'enter' : 'send'}
        aria-busy={sending}
        style="grid-row: {fieldRow}"
        class="block max-h-[40dvh] min-h-11 w-full resize-none rounded-xl border-0 bg-transparent px-3 py-2.5 text-read text-ink outline-none placeholder:text-faint disabled:opacity-60 {toolbar
          ? 'col-span-2'
          : 'col-start-1'}"
        placeholder={resume ? 'Resume session' : 'Message this session'}
      ></textarea>

      <!-- The toolbar's left: the "+" that attaches, then the chip.
           @decision(DL-207) @decision(DL-208) @decision(DL-229) -->
      <span class="{toolbar && !compact ? 'flex' : 'hidden'} col-start-1 min-w-0 items-center gap-1.5 py-0.5 pl-1" style="grid-row: {fieldRow + 1}">
        {#if attachable}
          <AttachMenu bind:open={menuOpen} onimage={pickImages} />
          <input
            bind:this={picker}
            type="file"
            multiple
            accept={ImageAccept}
            class="hidden"
            tabindex="-1"
            aria-hidden="true"
            data-testid="composer-picker"
            onchange={onPicked}
          />
        {/if}
        <button
          type="button"
          class="relative inline-flex h-8 min-w-0 cursor-pointer items-center gap-1.5 rounded-full border border-rule-2 bg-transparent px-2.5 py-0 text-sm text-soft transition-[scale] duration-[var(--t-press)] active:scale-[0.97] after:absolute after:-inset-y-1.5 after:inset-x-0 after:content-[''] focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
          aria-expanded={optionsOpen}
          aria-controls="composer-options"
          data-testid="composer-options-toggle"
          onmousedown={keepFocus}
          onclick={toggleOptions}
        >
          <Icon name="sliders" class="size-4 shrink-0" />
          <span class="truncate">{chip}</span>
          <Icon name="chevron" class="size-3 shrink-0 transition-transform duration-200 ease-out motion-reduce:transition-none {optionsOpen ? '-rotate-90' : 'rotate-90'}" />
        </button>
      </span>

      <!-- The toolbar's right: a faint Enter hint with a keyboard from
           `lg`, and Send. @decision(DL-208) @decision(DL-106) -->
      <span class="col-start-2 flex items-center gap-2 py-0.5 pr-1" style="grid-row: {toolbar ? fieldRow + 1 : fieldRow}">
        {#if !touch}
          <span class="hidden text-xs text-faint lg:inline" data-testid="composer-enter-hint"
            ><kbd class={kbd}>Enter</kbd> to send, <kbd class={kbd}>Shift</kbd> + <kbd class={kbd}>Enter</kbd> for a new line</span
          >
        {/if}
        <button
          type="submit"
          data-testid="composer-send"
          class="relative grid size-8 shrink-0 cursor-pointer place-items-center rounded-full border border-olive-b transition-[scale] duration-[var(--t-press)] active:not-disabled:scale-90 bg-olive-b p-0 text-on-accent after:absolute after:-inset-[7px] after:content-[''] hover:brightness-110 focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 disabled:cursor-default disabled:opacity-50"
          disabled={sending || committed || queued || problem !== ''}
          onmousedown={keepFocus}
          ><span class="absolute inset-0 grid place-items-center overflow-clip rounded-full *:[grid-area:1/1]"
            >{#key flown}<span in:fly out:fly={{ out: true }}><Icon name="send" class="size-4" /></span>{/key}</span
          ><span class="sr-only">{sending ? 'Sending…' : 'Send'}</span></button
        >
      </span>

      <!-- What the chip opens, inside the container under the toolbar, at
           every width. Clipped only while it moves, since the model list
           opens out of it. @decision(DL-106) @decision(DL-208) @decision(DL-278) -->
      <div
        id="composer-options"
        inert={!optionsOpen}
        style="grid-row: {fieldRow + 2}; height: {panelHeight}; opacity: {panel.current}"
        class="{(optionsOpen || panel.current > 0) && !compact ? 'block' : 'hidden'} col-span-2 {panel.current < 1 ? 'overflow-clip' : ''}"
      >
        <div class="pt-1" bind:this={panelBody}>
          <div class="flex flex-col gap-3 border-t border-rule px-3 pt-2.5 pb-1.5 md:flex-row md:flex-wrap md:items-center">
            <!-- On a running job only: what follows this one message.
                 @decision(DL-059) @decision(DL-052) -->
            {#if choosesAfter}
              <label class="flex items-center gap-2 text-md text-soft">
                Then
                <select
                  class="rounded-ctl border border-rule-2 bg-raised px-2 py-1 text-md text-ink disabled:opacity-60 focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-1"
                  data-testid="composer-after"
                  bind:value={after}
                  disabled={sending}
                >
                  <option value="continue">continue autonomously</option>
                  <option value="handover">hand over to me</option>
                </select>
              </label>
            {/if}

            <!-- Switching applies from the agent's next step; the reasoning
                 choice is a cell of its own beside it.
                 @decision(DL-014) @decision(DL-161) -->
            {#if model !== undefined}
              <ModelSwitch {ref} current={model} {variants} onStale={onVariantsStale} />
            {/if}
          </div>
        </div>
      </div>
    </form>
    <!-- Which files were not attached, and whether the model may not read
         images; quiet lines, never a refusal. @decision(DL-207) @decision(DL-221) -->
    {#if attachNote}
      <p class="mt-1.5 mb-0 text-sm text-soft" role="status" data-testid="composer-attach-note">{attachNote}</p>
    {/if}
    <!-- Why /compact cannot be sent as written. @decision(DL-261) -->
    {#if commandProblem || waitingCommand}
      <p class="mt-1.5 mb-0 text-sm text-soft" role="status" data-testid="composer-command-problem">{commandProblem || waitingCommand}</p>
    {/if}
    {#if imageWarning}
      <p class="mt-1.5 mb-0 text-sm text-soft" data-testid="composer-image-warning">This model may not read images</p>
    {/if}
  {:else}
    <!-- The reason, not an absent box — the same reasoning DL-013 gives
         for keeping an unavailable provider in the model list.
         @decision(DL-059) @decision(DL-052) @decision(DL-221) -->
    <p class="m-0 text-md text-soft" data-testid="composer-refusal">{allowed.why}</p>
  {/if}

  <ImageDialog images={drafted} opened={previewIndex} opener={previewOpener} onClose={() => (previewIndex = null)} />

</section>
