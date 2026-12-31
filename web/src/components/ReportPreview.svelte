<script lang="ts">
  // A job's report, read without leaving the session's page.
  //
  // @decision(DL-051) @decision(DL-063) @decision(DL-236) @decision(DL-288)
  import { expiredLine, fileURL, imageSource, missingImage, reportsExpired, type Deliverable } from '../lib/deliverables';
  import type { Job } from '../lib/format';
  import { render } from '../lib/markdown';
  import { lockScroll } from '../lib/scrolllock';
  import { copyText } from '../lib/serviceaccounts';
  import { secondary } from './ui';

  let {
    job,
    showing = $bindable(false),
    drawn,
    onexpired,
  }: {
    job: Job | undefined;
    /** Whether a report is open, for the page behind to know. */
    showing?: boolean;
    /** Whether the page has a session to draw it over. */
    drawn: boolean;
    /** The report's files turned out to have expired. */
    onexpired: () => void;
  } = $props();

  // Whether the pointer went down on the backdrop rather than inside
  // the panel. See the click handler.
  let backdropPress = false;
  // The element focus returns to when the preview closes, so a reader
  // who opened it from the keyboard is put back where they were rather
  // than at the top of the document.
  let openedFrom: HTMLElement | null = null;
  let panel = $state<HTMLElement | null>(null);
  // The report being read, its body once fetched, and why it could not
  // be. A body is fetched only when its preview opens, from the file
  // endpoint: no job view carries one.
  //
  // @decision(DL-051)
  let report = $state<Deliverable | undefined>(undefined);
  let body = $state('');
  let failed = $state('');
  // The report's files expired while the page was open. @decision(DL-236)
  let expired = $state(false);
  // What the last press of the preview's Copy came to. @decision(DL-288)
  let copied = $state<'' | 'copied' | 'failed'>('');
  // Counts report opens, so a fetch can tell it is no longer the latest.
  let opens = 0;
  // The report as sanitised HTML, rendered only while the preview is
  // open. Its images resolve to the job's own collected files.
  //
  // @decision(DL-063)
  // Keyed on the job's id, a string: the job object is re-parsed on
  // every poll, and a 10 MiB report must not re-render every 10 s.
  const jobID = $derived(job?.id ?? '');
  const reportHTML = $derived(
    showing && body && jobID
      ? render(body, imageSource(jobID, window.location.origin))
      : null,
  );

  // open fetches one report's body and shows it.
  //
  // @decision(DL-051)
  export async function open(d: Deliverable, opener: HTMLElement) {
    if (!job || !d.path) return;
    report = d;
    body = '';
    failed = '';
    expired = false;
    copied = '';
    openedFrom = opener;
    showing = true;
    // A body that arrives after another report was opened, or after the
    // preview closed, is dropped.
    const seq = ++opens;
    const current = () => showing && seq === opens;
    try {
      const r = await fetch(new URL(fileURL(job.id, d.path), window.location.origin), { credentials: 'same-origin' });
      // @decision(DL-236)
      if (r.status === 410) {
        if (current()) expired = true;
        onexpired();
        return;
      }
      if (!r.ok) throw new Error(`the report could not be read (${r.status})`);
      const text = await r.text();
      if (current()) body = text;
    } catch (e) {
      if (current()) failed = e instanceof Error ? e.message : String(e);
    }
  }

  // copyReport copies the open report's Markdown as the agent wrote it,
  // not the rendered text.
  //
  // @decision(DL-288)
  async function copyReport() {
    const seq = opens;
    const ok = await copyText(body, navigator.clipboard);
    if (seq === opens) copied = ok ? 'copied' : 'failed';
  }

  // The preview's keyboard and focus behaviour, in one effect. Escape
  // is bound on the window so it works without a click inside first;
  // focus moves into the panel on open and returns to the opening
  // control on close; the page behind is stopped from scrolling.
  //
  // @decision(DL-063)
  $effect(() => {
    if (!showing) return;
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') showing = false;
    };
    window.addEventListener('keydown', onKey);
    const release = lockScroll();
    // After the panel is in the DOM.
    const frame = requestAnimationFrame(() => panel?.focus());
    return () => {
      window.removeEventListener('keydown', onKey);
      release();
      cancelAnimationFrame(frame);
      openedFrom?.focus();
      openedFrom = null;
    };
  });
</script>

<!-- The report, read without leaving the page. A modal rather than a
     section on the page, since the sidebar is not where a document is
     read. Dismissed by Escape, the backdrop and its own control.
     Content is sanitised (lib/markdown.ts) — the second of the two
     places Svelte's escaping is bypassed. @decision(DL-063) -->
{#if showing && drawn}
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
      if (e.target === e.currentTarget && backdropPress) showing = false;
      backdropPress = false;
    }}
  >
    <div
      class="w-full max-w-[min(112ch,calc(100vw-2rem))] border border-rule bg-paper shadow-sm"
      bind:this={panel}
      tabindex="-1"
      role="dialog"
      aria-modal="true"
      aria-label="The report this job produced"
    >
      <div
        class="flex flex-wrap items-center justify-between gap-x-4 gap-y-2 border-b border-rule bg-raised px-5 py-3"
      >
        <h2 class="m-0 min-w-0 font-mono text-md font-normal [overflow-wrap:anywhere]">
          {report?.title || report?.path}
        </h2>
        <div class="flex shrink-0 items-center gap-2">
          {#if body}
            <!-- @decision(DL-288) -->
            <button type="button" class={secondary} onclick={copyReport} data-testid="report-copy">
              <span aria-live="polite"
                >{copied === 'copied' ? 'Copied' : copied === 'failed' ? 'Could not copy' : 'Copy'}</span
              >
            </button>
          {/if}
          {#if job && report?.path && !expired && !reportsExpired(job)}
            <a class={secondary} href={fileURL(job.id, report.path, true)}>Download</a>
          {/if}
          <button type="button" class={secondary} onclick={() => (showing = false)}>
            Close
          </button>
        </div>
      </div>
      <div class="px-5 py-4 text-read">
        {#if expired}
          <!-- @decision(DL-236) -->
          <p class="m-0 text-soft" data-testid="preview-expired">{expiredLine(job)}</p>
        {:else if failed}
          <p class="m-0 text-rust">{failed}</p>
        {:else if !body}
          <p class="m-0 text-soft">Loading the report…</p>
        {:else if reportHTML}
          <!-- An image spov did not collect answers 404, and becomes its
               alt text rather than a broken picture. @decision(DL-051) -->
          <div class="md-body" onerrorcapture={missingImage}>{@html reportHTML}</div>
        {:else}
          <!-- The renderer declined, so the reader sees exactly what
               the agent wrote rather than an error about it. -->
          <p class="m-0 font-mono text-md leading-relaxed whitespace-pre-wrap">
            {body}
          </p>
        {/if}
      </div>
    </div>
  </div>
{/if}
