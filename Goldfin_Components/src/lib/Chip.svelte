<script lang="ts">
  import type { HTMLAttributes } from 'svelte/elements';
  import type { Snippet } from 'svelte';

  type Props = HTMLAttributes<HTMLSpanElement> & {
    tone?: string;
    children?: Snippet;
  };

  let { tone = 'ok', children, ...rest }: Props = $props();
</script>

<span {...rest} class="chip" data-tone={tone}>
  <span class="chip-dot" aria-hidden="true"></span>
  {@render children?.()}
</span>

<style>
  .chip {
    display: inline-flex;
    align-items: center;
    --chip-tone: var(--ufg2);
    gap: 6px;
    block-size: 28px;
    padding: 0 11px;
    border-radius: 999px;
    background: color-mix(in oklch, var(--chip-tone) 10%, var(--usurf));
    color: light-dark(var(--ufg2), var(--chip-tone));
    font-size: 13px;
    font-weight: 500;
    white-space: nowrap;
  }
  .chip-dot { flex: none; inline-size: 7px; block-size: 7px; border-radius: 50%; background: var(--chip-tone); }
  .chip[data-tone="ok"]      { --chip-tone: var(--ok); }
  .chip[data-tone="running"] { --chip-tone: var(--runchipfg); }
  .chip[data-tone="stopped"] { --chip-tone: var(--ufg3); }
  .chip[data-tone="error"]   { --chip-tone: var(--bad); }
</style>
