<script lang="ts">
  // A destructive control that acts only on a second press. The first
  // press asks in place, and "Keep it" takes focus so a stray Enter or
  // Space backs out. The caller owns the request and its failure, since
  // a refused act re-reads the page and may unmount this.
  //
  // @decision(DL-057) @decision(DL-056)
  import { tick } from 'svelte';
  import { danger, dangerConfirm, primary, secondary } from './ui';

  // `tone` is "safe" for an act that costs money but destroys nothing,
  // such as Resume, which is drawn as a primary button and backs out
  // with `no`. @decision(DL-090)
  // `disabled` keeps the control from being opened or confirmed while
  // its caller is busy, and `name` is the buttons' accessible name when
  // the label alone is ambiguous. @decision(DL-142)
  // `float` hangs the question under the button as a card, for a bar that
  // must not grow; the caller's element is what it hangs from.
  // @decision(DL-299)
  let {
    label,
    question,
    yes,
    run,
    testid,
    tone = 'danger',
    no = 'Keep it',
    disabled = false,
    name = undefined,
    float = false,
    onask = undefined,
  }: {
    label: string;
    question: string;
    yes: string;
    run: () => Promise<void>;
    testid: string;
    tone?: 'danger' | 'safe';
    no?: string;
    disabled?: boolean;
    name?: string;
    float?: boolean;
    /** Called as the question opens. */
    onask?: () => void;
  } = $props();

  let asking = $state(false);
  let pending = $state(false);
  let keep = $state<HTMLButtonElement | undefined>(undefined);
  let opener = $state<HTMLButtonElement | undefined>(undefined);

  async function ask() {
    if (disabled) return;
    asking = true;
    onask?.();
    await tick();
    keep?.focus();
  }

  async function back() {
    asking = false;
    await tick();
    opener?.focus();
  }

  async function confirm() {
    if (pending || disabled) return;
    pending = true;
    try {
      await run();
    } finally {
      pending = false;
      asking = false;
      // The disabled buttons dropped focus. If the act left this
      // control on the page, focus returns to it; if not, `opener` is
      // unbound and nothing happens.
      await tick();
      opener?.focus();
    }
  }

  // On both buttons rather than the group, which is not interactive;
  // focus is on one of them while the question is open.
  function onKeydown(e: KeyboardEvent) {
    if (e.key === 'Escape' && !pending) {
      e.preventDefault();
      void back();
    }
  }
</script>

{#if asking && float}
  <!-- Holds the button's place behind the card's corner. -->
  <span class="{tone === 'safe' ? secondary : danger} invisible" aria-hidden="true">{label}</span>
{/if}
{#if asking}
  <div
    class={float ? 'absolute top-0 right-0 z-10 w-72 rounded-ctl border border-rule-2 bg-raised p-3 whitespace-normal shadow-sm' : undefined}
    role="group"
    aria-label={label}
    data-testid={`${testid}-ask`}
  >
    <p class="m-0 mb-2 text-sm text-soft">{question}</p>
    <div class="flex flex-wrap gap-2">
      <button
        type="button"
        data-testid={`${testid}-yes`}
        class={tone === 'safe' ? primary : dangerConfirm}
        disabled={pending || disabled}
        aria-label={name}
        onkeydown={onKeydown}
        onclick={confirm}>{pending ? 'Working…' : yes}</button
      >
      <button
        type="button"
        data-testid={`${testid}-keep`}
        class={secondary}
        disabled={pending}
        bind:this={keep}
        onkeydown={onKeydown}
        onclick={back}>{no}</button
      >
    </div>
  </div>
{:else}
  <button
    type="button"
    data-testid={testid}
    class={tone === 'safe' ? secondary : danger}
    {disabled}
    aria-label={name}
    bind:this={opener}
    onclick={ask}>{label}</button
  >
{/if}
