<script lang="ts">
  // Talk to a running session. POSTs /api/v1/sessions/{ref}/messages.
  // Everything that is a function is in ../lib/steer.ts.
  //
  // Below `md` the form is one rounded container: the text, and under it a
  // toolbar of the model chip (which opens the model and the choice of what
  // follows) and a small round Send. While the box is empty, unfocused and
  // the options are shut, the toolbar is folded away and Send sits beside
  // the field. The same elements make up the desktop form.
  //
  // @decision(DL-059) @decision(DL-019) @decision(DL-052) @decision(DL-106) @decision(DL-117) @decision(DL-211)
  import { tick } from 'svelte';
  import { api, unwrap } from '../lib/api/client';
  import { type Picked, type Skill, attached, listNote, matches, pick, slashQuery } from '../lib/slash';
  import {
    type After,
    type Delivery,
    type EchoTrack,
    type JobState,
    Failed,
    canStop,
    composerStatus,
    controlsNote,
    deliveryNote,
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
  import Icon from './Icon.svelte';
  import InfoToggle from './InfoToggle.svelte';
  import { modelChip, type ModelVariants } from '../lib/reasoning';
  import ModelSwitch from './ModelSwitch.svelte';
  import Problem from './Problem.svelte';
  import StateMark from './StateMark.svelte';
  import { fieldBase, primary, secondary } from './ui';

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
  }

  const { ref, jobKnown, jobState, jobId, inFlight, working = 0, turnsEnded = 0, asking = false, model, variants, onVariantsStale, onEcho, onJobChanged, resume, onResumed, sandbox = '' }: Props =
    $props();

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
  let wasOpen = false;
  const skillsOn = $derived(!resume && sandbox !== '');
  const query = $derived(skillsOn ? slashQuery(text, caret) : null);
  const listOpen = $derived(query !== null && !dismissed);
  const offered = $derived(query !== null && listState === 'ready' ? matches(skillList, query) : []);
  // The highlighted option, never past the end of a narrowed list.
  const current = $derived(Math.min(active, Math.max(offered.length - 1, 0)));
  const said = $derived(query === null || listState === 'idle' ? '' : listNote(listState, skillList, query));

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
    // A narrowed list starts at its first option again.
    if (q !== lastQuery) active = 0;
    lastQuery = q;
    const opening = q !== null && !wasOpen;
    wasOpen = q !== null;
    if (!opening) return;
    dismissed = false;
    active = 0;
    const stale = listFor !== sandbox || listState === 'failed' || listState === 'idle' || (listState === 'ready' && skillList.length === 0);
    if (stale && listState !== 'loading') void readSkills();
  }

  async function choose(skill: Skill) {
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
  const problem = $derived(draftProblem(text));
  // A choice the page no longer offers is sent as the default.
  const following = $derived<After>(choosesAfter ? after : 'continue');
  // Stoppable AND in flight: Interrupt is drawn, and the note may name
  // it, only then.
  //
  // @decision(DL-059)
  const stoppable = $derived(canStop(jobState) && inFlight);
  const note = $derived(deliveryNote(jobState, following, jobKnown, stoppable));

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

  // One bar above the box: the state, then every control, with what
  // they do behind its (i).
  //
  // @decision(DL-059)
  const status = $derived(resume ? null : composerStatus(jobState, inFlight, asking, working));
  // @decision(DL-144)
  const explained = $derived(controlsNote(jobState, stoppable, releasable, inFlight ? 0 : working));
  let controlsOpen = $state(false);
  // Whether the options a phone folds away are open.
  //
  // @decision(DL-106)
  let optionsOpen = $state(false);
  // The model and its reasoning mode, if any.
  //
  // @decision(DL-161)
  const modelShort = $derived(model ? modelChip(model) : '');
  const chip = $derived(
    `${modelShort || 'Options'}${choosesAfter && following === 'handover' ? ' · hand over' : ''}`,
  );
  // The field grows with its text on a phone; the stylesheet's max-height
  // (40dvh) is what stops it and makes it scroll. On a wider screen it is
  // the reader's to resize.
  //
  // @decision(DL-106) @decision(DL-117)
  $effect(() => {
    void text;
    if (!box || window.matchMedia?.('(min-width: 48rem)').matches !== false) return;
    box.style.height = 'auto';
    box.style.height = `${box.scrollHeight}px`;
  });
  // Whether focus is somewhere in the form. It folds the phone toolbar
  // and nothing else, so it needs no care on a wider screen.
  //
  // @decision(DL-117)
  let focused = $state(false);
  // The toolbar is folded only when nothing asks for it: no focus, no
  // words, no options, no send in flight.
  //
  // @decision(DL-117)
  const toolbar = $derived(focused || text !== '' || optionsOpen || sending);
  // Focus that left the form folds it; focus that moved inside does not.
  //
  // @decision(DL-117)
  function onFocusOut(event: FocusEvent) {
    const next = event.relatedTarget;
    if (next instanceof Node && event.currentTarget instanceof Node && event.currentTarget.contains(next)) return;
    focused = false;
  }
  // The toolbar's buttons take no focus from the box on a press. On a
  // touch screen the box would blur at the press, the toolbar fold, and
  // the click land on whatever moved under the finger.
  //
  // @decision(DL-117)
  const keepFocus = (event: Event) => event.preventDefault();
  let noteOpen = $state(false);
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
  const pane = 'mb-3 max-lg:mb-2 max-md:mb-1.5 flex flex-wrap items-center justify-between gap-x-4 gap-y-2 text-md';
  // Below `md` Interrupt and Resume are text on the status line with a 44
  // px tap area, which the negative margin keeps from making the line tall.
  //
  // @decision(DL-117)
  const slim =
    'max-md:-my-3 max-md:min-h-11 max-md:border-0 max-md:bg-transparent max-md:px-2 max-md:py-0 max-md:text-sm max-md:font-semibold max-md:text-ink max-md:hover:bg-transparent max-md:underline max-md:decoration-rule-2 max-md:underline-offset-[3px]';
  const kbd = 'rounded-[3px] border border-b-2 border-rule-2 bg-raised px-1 font-sans text-xs text-soft';

  async function submit(event: SubmitEvent) {
    event.preventDefault();
    await go('steer');
  }

  // Send steers: the agent reads it once its current step finishes.
  //
  // @decision(DL-059) @decision(DL-019)
  async function go(delivery: Delivery) {
    // The markup's `disabled` is not the guard: a form can be submitted
    // by Enter, by requestSubmit or by an extension. A job state that
    // refuses a message is not checked here — the form is not rendered
    // at all in that case.
    if (problem || sending || committed) return;
    if (resume) return goResume();
    const words = text;
    const act = `${delivery}/${following}`;
    if (act !== replayAct) replay = '';
    replayAct = act;
    sending = true;
    failure = undefined;
    // The skill goes with these words, and a pick made while they are
    // in flight belongs to the next message. @decision(DL-211)
    const sentPick = picked;
    picked = null;
    // Cleared at once, as a chat app does, and the box is never
    // disabled, so it keeps its focus and a phone keeps its keyboard up.
    // The words are in the transcript as the echo meanwhile.
    //
    // @decision(DL-155)
    text = '';
    rewritten();
    try {
      // @decision(DL-210) @decision(DL-211)
      await send(words, delivery, (body) => api.POST('/api/v1/sessions/{ref}/messages', {
        params: { path: { ref } },
        body,
      }), onEcho, replay, undefined, undefined, following, attached(words, sentPick));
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
    } finally {
      sending = false;
    }
  }

  // A resume that may have happened while its answer could not be read
  // keeps Send off: a second one buys nothing but a refusal.
  //
  // @decision(DL-165) @decision(DL-090)
  let committed = $state(false);
  // A stopped session's box resumes it with what was written, cleared at
  // once and given back on a refusal, as a send is.
  //
  // @decision(DL-165) @decision(DL-090)
  async function goResume() {
    const words = text;
    sending = true;
    failure = undefined;
    text = '';
    rewritten();
    try {
      // No conversation named, as a send names none: the server steers an
      // omitted one into the session's oldest. @decision(DL-019)
      await resumed(
        (body) => api.POST('/api/v1/sessions/{ref}/resume', { params: { path: { ref } }, body }),
        { text: words.trim(), id: newMessageID() },
      );
      await onResumed?.();
    } catch (err) {
      failure = err;
      if (err instanceof Committed) committed = true;
      else text = restoredDraft(words, text);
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
      return;
    }
    if (!sendsOnEnter(event, touch)) return;
    event.preventDefault();
    void go('steer');
  }
</script>

<!-- Anchored at the foot of the transcript's column rather than fixed
     to the viewport — the "Jump to latest" control already occupies
     that spot. Does not disturb the tail latch: the page scrolls
     `document.scrollingElement`, and the growth effect re-measures for
     the taller document. Indented by the transcript's gutter, so it
     sits under the words. @decision(DL-059) @decision(DL-057) -->
<section
  class="mt-8 max-w-[var(--log-w)] max-lg:mt-0 max-lg:max-w-none"
  aria-label="Talk to this session"
>
  {#if failure}
    <div class="mb-4"><Problem error={failure} what="that message" /></div>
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
  {#if status}
    <div class={pane} data-testid="composer-status">
      <span class="flex items-center gap-2">
        <StateMark mark={status.mark} word={status.word} />
      </span>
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
        {#if explained.length > 0}
          <span data-testid="composer-controls-info"
            ><InfoToggle label="What these do" controls="composer-controls-note" bind:open={controlsOpen} /></span
          >
        {/if}
      </span>
    </div>
    {#if controlsOpen && explained.length > 0}
      <div id="composer-controls-note" class="-mt-1 mb-3 text-sm leading-snug text-soft" data-testid="composer-resume-note">
        {#each explained as line (line.control)}
          <p class="m-0"><b class="font-semibold text-ink">{line.control}:</b> {line.does}</p>
        {/each}
      </div>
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
        <ul id="composer-skills" role="listbox" aria-label="Skills" class="m-0 list-none p-0">
          {#each offered as skill, i (skill.id)}
            <!-- Picked by a press; the keyboard is the box's, through
                 aria-activedescendant. -->
            <!-- svelte-ignore a11y_click_events_have_key_events -->
            <li
              id="composer-skill-{i}"
              role="option"
              tabindex="-1"
              aria-selected={i === current}
              class="cursor-pointer px-3 py-1.5 text-md {i === current ? 'bg-sunk' : ''} hover:bg-sunk"
              data-testid="composer-skill"
              onmousedown={keepBoxFocus}
              onclick={() => void choose(skill)}
            >
              <span class="font-medium text-ink">{skill.name}</span>
              {#if skill.name !== skill.id}<span class="ml-1.5 font-mono text-xs text-faint">/{skill.id}</span>{/if}
              {#if skill.description}<span class="block truncate text-sm text-soft">{skill.description}</span>{/if}
            </li>
          {/each}
        </ul>
      {:else}
        <p class="m-0 px-3 py-1.5 text-sm text-soft" role="status" data-testid="composer-skills-note">{said}</p>
      {/if}
    </div>
  {/if}

  {#if allowed.can}
    <!-- Below `md` the form is the container: the field over a toolbar.
         The chip and Send are grid cells beside each other when the
         toolbar is open, and Send is beside the field when it is folded,
         so each control is drawn once. @decision(DL-117) -->
    <form
      onsubmit={submit}
      onfocusin={() => (focused = true)}
      onfocusout={onFocusOut}
      data-testid="composer"
      data-toolbar={toolbar ? 'open' : 'folded'}
      class="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-2 max-md:gap-y-0 max-md:rounded-2xl max-md:border max-md:border-rule-2 max-md:bg-raised max-md:dark:bg-paper max-md:p-1 max-md:focus-within:border-olive md:flex md:flex-wrap"
    >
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
        role={skillsOn ? 'combobox' : undefined}
        aria-autocomplete={skillsOn ? 'list' : undefined}
        aria-expanded={skillsOn ? listOpen && offered.length > 0 : undefined}
        aria-controls={listOpen && offered.length > 0 ? 'composer-skills' : undefined}
        aria-activedescendant={listOpen && offered.length > 0 ? `composer-skill-${current}` : undefined}
        rows="1"
        enterkeyhint={touch ? 'enter' : 'send'}
        aria-busy={sending}
        class="{fieldBase} resize-none px-3 py-2.5 text-read max-md:row-start-1 max-md:max-h-[40dvh] max-md:min-h-11 max-md:rounded-xl max-md:border-0 max-md:bg-transparent max-md:py-2.5 max-md:focus-visible:outline-0 {toolbar
          ? 'max-md:col-span-2'
          : 'max-md:col-start-1'} md:min-h-[5.75rem] md:resize-y"
        placeholder={resume ? 'Resume session' : 'Message this session'}
      ></textarea>

      <button
        type="button"
        class="{toolbar && !resume
          ? 'inline-flex'
          : 'hidden'} relative col-start-1 row-start-2 h-8 min-w-0 cursor-pointer items-center gap-1.5 justify-self-start rounded-full border border-rule-2 bg-transparent px-2.5 py-0 text-sm text-soft after:absolute after:-inset-y-1.5 after:inset-x-0 after:content-[''] focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2 md:hidden"
        aria-expanded={optionsOpen}
        aria-controls="composer-options"
        data-testid="composer-options-toggle"
        onmousedown={keepFocus}
        onclick={() => (optionsOpen = !optionsOpen)}
      >
        <Icon name="sliders" class="size-4 shrink-0" />
        <span class="truncate">{chip}</span>
        <Icon name="chevron" class="size-3 shrink-0 transition-transform {optionsOpen ? '-rotate-90' : 'rotate-90'}" />
      </button>

      <button
        type="submit"
        data-testid="composer-send"
        class="{primary} max-md:relative max-md:col-start-2 max-md:size-9 max-md:rounded-full max-md:p-0 max-md:after:absolute max-md:after:-inset-1 max-md:after:content-[''] {toolbar
          ? 'max-md:row-start-2'
          : 'max-md:row-start-1'}"
        disabled={sending || committed || problem !== ''}
        onmousedown={keepFocus}
        ><Icon name="send" class="size-5 md:hidden" /><span class="max-md:sr-only">{sending ? 'Sending…' : 'Send'}</span></button
      >

      <!-- What a phone folds away; on a wider screen the wrapper is not
           there and its contents lie in the form's own row.
           @decision(DL-106) -->
      <div
        id="composer-options"
        class="{optionsOpen ? 'flex' : 'hidden'} col-span-2 flex-col gap-3 max-md:row-start-3 max-md:mt-1 max-md:border-t max-md:border-rule max-md:px-3 max-md:pt-2.5 max-md:pb-1.5 md:contents"
      >
        <!-- On a running job only: what follows this one message.
             @decision(DL-059) @decision(DL-052) -->
        {#if choosesAfter}
          <span class="flex items-center gap-2">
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
          <!-- What follows the message, behind the choice it explains;
               names Interrupt only while it is on the page. Send has no
               line of its own. @decision(DL-059) @decision(DL-117) -->
          <span data-testid="composer-note-info"
            ><InfoToggle label="What happens after you send" controls="composer-note" bind:open={noteOpen} /></span
          >
          </span>
          {#if noteOpen}
            <p id="composer-note" class="m-0 max-w-[68ch] text-sm text-soft md:w-full" data-testid="composer-note">{note}</p>
          {/if}
        {/if}

        <!-- Switching applies from the agent's next step; the reasoning
             choice is a cell of its own beside it.
             @decision(DL-014) @decision(DL-161) -->
        {#if model !== undefined}
          <ModelSwitch {ref} current={model} {variants} onStale={onVariantsStale} />
        {/if}

        {#if !touch}
          <span class="text-sm text-faint md:ml-auto"
            ><kbd class={kbd}>Enter</kbd> to send, <kbd class={kbd}>Shift</kbd> + <kbd class={kbd}>Enter</kbd> for a new
            line</span
          >
        {/if}

      </div>
    </form>
  {:else}
    <!-- The reason, not an absent box — the same reasoning DL-013 gives
         for keeping an unavailable provider in the model list.
         @decision(DL-059) @decision(DL-052) -->
    <p class="m-0 text-md text-soft" data-testid="composer-refusal">
      {allowed.why} spov will not send a message it knows would not be read.
    </p>
  {/if}

</section>
