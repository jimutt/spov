<script lang="ts">
  // The other sessions, as rows to go to: the panel's content from `lg`
  // and the sheet's below it.
  //
  // @decision(DL-307) @decision(DL-316)
  import { waits } from '../lib/attention';
  import { age, day, duration, listState, live, type Session } from '../lib/format';
  import { keepMore, panelGroups, panelTitle, wantsMore } from '../lib/othersessions';
  import { about } from '../lib/warm';
  import Icon from './Icon.svelte';
  import StateMark from './StateMark.svelte';
  import { secondary } from './ui';

  let { sessions, here, now, behind = false }: { sessions: Session[]; here: string | undefined; now: Date; behind?: boolean } = $props();
  let all = $state(wantsMore());
  const rows = $derived(panelGroups(sessions, here, all));
  function toggle(): void {
    all = !all;
    keepMore(all);
  }
  const repo = (s: Session) => s.repos?.[0]?.name ?? '';
</script>

<div class="flex min-h-full flex-col">
  <a class="{secondary} w-full" href="/sessions/new/"><Icon name="plus" class="mr-1.5 size-4" />New session</a>
  {#if behind}<p class="m-0 mt-3 px-2 text-sm text-faint">This list may be behind.</p>{/if}
  {#each rows.groups as group (group.title)}
    <h2 class="m-0 mt-5 mb-1 px-2 text-sm font-normal text-faint">{group.title}</h2>
    <ul class="m-0 list-none p-0">
      {#each group.sessions as s (s.id)}
        {@const st = listState(s)}
        <li>
          <a
            class="relative block rounded-ctl px-2 py-1.5 text-ink no-underline hover:bg-sunk active:bg-sunk focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2 aria-[current]:bg-sunk aria-[current]:before:absolute aria-[current]:before:inset-y-1.5 aria-[current]:before:-left-1 aria-[current]:before:w-0.5 aria-[current]:before:rounded-full aria-[current]:before:bg-olive"
            href={`/session/?id=${encodeURIComponent(s.id)}`}
            aria-current={s.id === here ? 'page' : undefined}
            {...about(s.id)}
            data-testid="panel-session"
          >
            <span class="block truncate text-md {waits(s) || s.id === here ? 'font-semibold' : ''}">{panelTitle(s)}</span>
            <span class="flex items-baseline gap-1.5 text-sm text-soft">
              <StateMark mark={st.mark} word={st.word} />
              {#if repo(s)}<span class="min-w-0 truncate">{repo(s)}</span>{/if}
              <span class="ml-auto shrink-0 tabular-nums">{live(s) ? duration(age(s, now)) : day(s.created_at, now)}</span>
            </span>
          </a>
        </li>
      {/each}
    </ul>
  {/each}
  {#if rows.more > 0}
    <button
      type="button"
      class="mt-1 flex w-full cursor-pointer items-center gap-1.5 rounded-ctl border-0 bg-transparent px-2 py-1.5 text-left text-md text-soft hover:bg-sunk hover:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2"
      aria-expanded={all}
      data-testid="panel-more"
      onclick={toggle}
    >
      <Icon name="chevron" class="size-3 text-faint {all ? '-rotate-90' : 'rotate-90'}" />
      {all ? 'Show fewer' : `Show ${rows.more} more`}
    </button>
  {/if}
  <span class="flex-1"></span>
  <a class="mt-4 rounded-ctl px-2 py-1.5 text-md text-soft no-underline hover:bg-sunk hover:text-ink focus-visible:outline-2 focus-visible:outline-olive focus-visible:-outline-offset-2" href="/">All sessions</a>
</div>
