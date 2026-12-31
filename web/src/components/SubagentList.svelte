<script lang="ts">
  // A session's subagents in its details, each a link to its view.
  //
  // @decision(DL-113) @decision(DL-106)
  import { stateMark, stateWord } from '../lib/subagent';
  import type { SubagentNode, sidebarList } from '../lib/subagentview';
  import Icon from './Icon.svelte';
  import StateMark from './StateMark.svelte';

  let {
    list,
    viewing,
    href,
    onview,
  }: {
    list: ReturnType<typeof sidebarList>;
    /** The subagent whose view is open, "" for the main conversation. */
    viewing: string;
    href: (id: string) => string;
    onview: (ev: MouseEvent, id: string) => void;
  } = $props();
</script>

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
          href={href(node.id)}
          aria-current={node.id === viewing ? 'page' : undefined}
          data-testid="subagent-link"
          onclick={(ev) => onview(ev, node.id)}
        >
          <span class="min-w-0 truncate" title={node.label}>{node.label}</span>
          <span class="inline-flex items-center gap-2 text-sm font-normal text-soft">
            <StateMark mark={stateMark(node.state)} word={stateWord(node.state)} />
            <span class="tabular-nums">{node.calls === 1 ? '1 call' : `${node.calls} calls`}</span>
          </span>
        </a>
      </li>
{/snippet}
<section data-testid="subagents">
  <h2 class="m-0 mb-2 text-base font-semibold" data-testid="subagents-heading">
    Subagents{#if list.counts}{' '}<span class="font-normal text-soft"
        >·
        {#each list.counts.split(', ') as part, i (part)}<span class="whitespace-nowrap">{part}{i < list.counts.split(', ').length - 1 ? ',' : ''}</span>{' '}{/each}</span
      >{/if}
  </h2>
  {#if list.live.length}
    <ul class="m-0 flex list-none flex-col gap-1.5 p-0" data-testid="subagents-live">
      {#each list.live as node (node.id)}
        {@render subagentRow(node, node.depth)}
      {/each}
    </ul>
  {/if}
  {#if list.finished.length}
    <!-- Closed by default, as the Sandbox section is. A link in it
         closes the sheet like any other. @decision(DL-113) -->
    <details class={list.live.length ? 'mt-3' : ''} data-testid="subagents-finished">
      <summary
        class="flex cursor-pointer list-none items-center gap-1.5 text-md font-semibold select-none focus-visible:outline-2 focus-visible:outline-olive focus-visible:outline-offset-2"
      >
        <Icon name="chevron" class="chevron size-3 text-faint" />
        {list.finished.length} finished
      </summary>
      <ul class="m-0 mt-2 flex list-none flex-col gap-1.5 p-0">
        {#each list.finished as node (node.id)}
          {@render subagentRow(node, 0)}
        {/each}
      </ul>
    </details>
  {/if}
</section>
