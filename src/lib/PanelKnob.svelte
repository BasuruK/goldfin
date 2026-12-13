<script lang="ts">
  import { Icon } from '$goldfin/lib/index.js';

  interface Props {
    class?: string;
    side: 'start' | 'end';
    expanded: boolean;
    controls: string;
    label: string;
    onclick: (event: MouseEvent) => void;
  }

  let { class: className, side, expanded, controls, label, onclick }: Props = $props();
</script>

<button
  type="button"
  class={['panel-knob', className]}
  data-side={side}
  aria-expanded={expanded}
  aria-controls={controls}
  aria-label={label}
  {onclick}
>
  <span class="panel-knob-arrow" aria-hidden="true"><Icon name="chevron" size={10} /></span>
</button>
