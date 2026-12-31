<script lang="ts">
  // Three quiet dots: the agent is working and has nothing new to show yet.
  // They stand at the end of the conversation, or on the line of what it
  // does now.
  //
  // @decision(DL-317)
  import { Grow, moving } from '../lib/motion';

  let { class: klass = '' }: { class?: string } = $props();
  const appear = (_: Element) => moving(Grow, (t) => `opacity:${t}`);
</script>

<span class="working inline-flex items-center gap-1 {klass}" role="img" aria-label="The agent is working" data-testid="working" in:appear>
  <span></span><span></span><span></span>
</span>
