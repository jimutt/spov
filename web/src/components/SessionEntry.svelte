<script lang="ts">
  // One row of the session list's table: state, session, started and
  // running for. The last thing said is the session cell's caption,
  // answered from the store in one query for the whole page.
  //
  // The title leads the session cell at every width when there is one,
  // else the repository, else the name (sessionHeadline). The meta line
  // carries the kind and the session's name, and the repository too
  // below a title; requested resources and the sandbox id are on the
  // session page.
  //
  // Below `md` the row is five short lines (headline and time; state;
  // kind and name; the last words; running time) instead of the table's
  // columns, and the lifetime bar is left for the page.
  //
  // @decision(DL-058) @decision(DL-055) @decision(DL-060) @decision(DL-106)
  // @decision(DL-116) @decision(DL-147) @decision(DL-151)
  import { age, duration, kindName, lifetime, listState, live, repoLine, repoNames, sessionHeadline, speaker, when } from '../lib/format';
  import type { Session } from '../lib/format';
  import { snapshotExpiring } from '../lib/resume';
  import Icon from './Icon.svelte';
  import StateMark from './StateMark.svelte';

  import { flushSync } from 'svelte';
  import { keepOpened } from '../lib/kept';
  import { about } from '../lib/warm';

  let {
    session,
    now,
    opened = false,
    onopen,
  }: {
    session: Session;
    now: Date;
    /** Whether this is the row last opened, whose title travels. */
    opened?: boolean;
    onopen?: (id: string) => void;
  } = $props();
  // The names must stand on the row before the browser leaves the page.
  // @decision(DL-303)
  function open(): void {
    keepOpened(session.id);
    flushSync(() => onopen?.(session.id));
  }

  const life = $derived(lifetime(session, now));
  const repos = $derived(repoNames(session));
  const lead = $derived(sessionHeadline(session));
  const titled = $derived(lead.kind === 'title');
  // The job driving this session, if one is. Its state is what the
  // State column shows, and its kind names the row.
  //
  // @decision(DL-060)
  const job = $derived(session.job);
  const state = $derived(listState(session));
  const last = $derived(session.last_message);
  const said = $derived(last?.text?.trim() ?? '');
  // @decision(DL-090) @decision(DL-233)
  const expiring = $derived(snapshotExpiring(session.resume, now));

  const trackTone = $derived(!live(session) ? 'bg-rule-2' : life.warn ? 'bg-gold' : 'bg-olive');
</script>

<div
  class="relative grid grid-cols-[minmax(0,1fr)_auto] items-start gap-x-3 gap-y-1 border-b border-rule px-2 pt-3.5 pb-4 max-md:py-3 hover:bg-sunk active:bg-sunk has-[a:focus-visible]:outline-2 has-[a:focus-visible]:-outline-offset-2 has-[a:focus-visible]:outline-olive md:grid-cols-[124px_minmax(0,1fr)_120px_132px] md:gap-x-5 md:gap-y-0"
  role="row"
>
  <span class="pt-0.5 text-md max-md:col-start-1 max-md:row-start-2 max-md:pt-0" role="cell">
    <StateMark mark={state.mark} word={state.word} />
    {#if state.why}<span class="mt-0.5 ml-3.5 block text-sm text-soft max-md:mt-0 max-md:ml-0 max-md:inline max-md:before:content-['·_']">{state.why}</span>{/if}
    {#if expiring}<span
        class="mt-0.5 ml-3.5 inline-flex items-center gap-1 text-sm font-medium text-gold-t max-md:mt-0 max-md:ml-2"
        title={expiring.title}
        data-testid="session-snapshot-expiring"
        ><Icon name="clock" class="size-3 shrink-0" /><span>{expiring.label}</span><span class="sr-only"> until snapshot is discarded</span></span
      >{/if}
  </span>

  <div class="min-w-0 max-md:contents" role="cell">
    <!-- The name stretches over the whole row, so the row is the link. -->
    <a
      class="text-base font-semibold text-ink no-underline after:absolute after:inset-0 focus-visible:outline-none max-md:col-start-1 max-md:row-start-1 max-md:block max-md:min-w-0 max-md:truncate {titled
        ? 'block w-fit max-w-full min-w-0 truncate'
        : ''} {opened ? 'vt-title' : ''}"
      {...about(session.id)}
      onclick={open}
      href={`/session/?id=${encodeURIComponent(session.id)}`}
      title={lead.kind === 'title' ? lead.title : lead.kind === 'repo' && lead.repo.more > 0 ? repos.join(', ') : undefined}
      >{#if lead.kind === 'title'}{lead.title}{:else if lead.kind === 'repo'}<span class="font-normal text-soft">{lead.repo.owner}</span
        >{lead.repo.name}{#if lead.repo.more > 0}<span class="ml-1.5 text-sm font-normal text-soft">+{lead.repo.more}</span
          >{/if}{:else}{lead.name}{/if}</a
    >
    <div class="mt-0.5 flex flex-wrap gap-x-2.5 gap-y-0.5 text-md text-soft max-md:col-span-2 max-md:row-start-3 max-md:mt-0 max-md:flex-nowrap max-md:overflow-hidden max-md:text-sm max-md:whitespace-nowrap">
      <span>{job ? `${kindName(job.kind)} job` : 'Interactive'}</span>
      {#if titled && repos.length > 0}<span class="min-w-0 truncate before:mr-2.5 before:content-['·']">{repoLine(session)}</span>{/if}
      {#if lead.kind !== 'name'}<span class="min-w-0 truncate before:mr-2.5 before:content-['·']">{session.name || session.id}</span>{/if}
    </div>
    {#if session.error}
      <p class="m-0 mt-1.5 line-clamp-2 max-w-[64ch] text-md text-rust max-md:col-span-2 max-md:row-start-4 max-md:mt-0.5">{session.error}</p>
    {:else if last}
      <!-- Two lines at most: the list is scanned, and one entry that
           runs long pushes every other one off the screen. -->
      <p class="m-0 mt-1.5 line-clamp-2 max-w-[64ch] text-md text-soft max-md:col-span-2 max-md:row-start-4 max-md:mt-0.5">
        <b class="font-semibold text-ink">{speaker(last.role)}:</b>
        {#if said}{said}{:else}…{/if}
      </p>
    {:else}
      <p class="m-0 mt-1.5 max-w-[64ch] text-md text-soft max-md:col-span-2 max-md:row-start-4 max-md:mt-0.5">
        {session.state === 'starting' ? 'Waiting for the sandbox to become ready.' : 'Nothing recorded yet.'}
      </p>
    {/if}
  </div>

  <span class="pt-0.5 text-md text-soft tabular-nums max-md:col-start-2 max-md:row-start-1 max-md:pt-0 max-md:text-right max-md:text-sm" role="cell"
    >{when(session.created_at, now)}</span
  >

  <div class="pt-0.5 text-md text-soft tabular-nums max-md:col-start-1 max-md:row-start-5 max-md:pt-0 max-md:text-sm" role="cell">
    <span class="text-ink">{duration(age(session, now))}</span>
    <div class="relative mt-1.5 mb-1 h-[3px] max-w-[132px] bg-sunk max-md:hidden">
      <span class="absolute inset-y-0 left-0 {trackTone}" style={`width:${(life.fraction * 100).toFixed(1)}%`}></span>
    </div>
    <span class="text-sm {life.warn ? 'font-semibold text-gold-t' : 'text-soft max-md:hidden'} {life.warn ? 'max-md:ml-2' : ''}">{life.note}</span>
  </div>
</div>
