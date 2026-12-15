<script lang="ts">
  import { tokenizeJsonLine, isNullLine, clampToken } from './json.js';
  let {
    line,
    index,
    formatted = false,
    arrayIndex,
    opens = false,
    folded = false,
    count = null,
    clampAt,
    stringExpanded = false,
    active = false,
    ontoggle,
    onexpandstring
  }: {
    line: string;
    index: number;
    formatted?: boolean;
    arrayIndex?: number;
    opens?: boolean;
    folded?: boolean;
    count?: number | null;
    clampAt?: number;
    stringExpanded?: boolean;
    active?: boolean;
    ontoggle: (index: number) => void;
    onexpandstring: (index: number) => void;
  } = $props();
  const nullLine = $derived(isNullLine(line));
  const tokens = $derived.by(() => {
    const parts = tokenizeJsonLine(formatted ? line.replace(/,$/, '') : line);
    if (arrayIndex !== undefined) parts.splice(1, 0, { text: `${arrayIndex}: `, cls: 'k-cnt' });
    return parts;
  });
  const stringClamp = $derived.by(() => {
    if (clampAt === undefined) return null;
    const strToken = tokens.find((t) => t.cls === 'k-str');
    if (!strToken || !strToken.text.startsWith('"')) return null;
    const inner = strToken.text.slice(1, -1);
    if (inner.length <= clampAt) return null;
    if (stringExpanded) return null;
    return clampToken(inner, clampAt);
  });
</script>

{#snippet row()}
  <span class="ln">{index + 1}</span>
  <span class="mark" aria-label={nullLine ? 'Missing value' : undefined}>
    {nullLine ? '●' : ''}
  </span>
  <span class="chev" aria-hidden="true">{opens ? (folded ? '▸' : '▾') : ''}</span>
  <code class="segs">
    {#each tokens as token, tokenIndex (tokenIndex)}
      {#if stringClamp && token.cls === 'k-str' && tokenIndex === tokens.findIndex((t) => t.cls === 'k-str')}
        <span class={token.cls}>"{stringClamp.shown}…"</span>
        <button type="button" class="k-more" onclick={() => onexpandstring(index)}>
          expand ({stringClamp.rest} more characters)
        </button>
      {:else}
        <span class={token.cls}>
          {formatted && token.cls === 'k-key' ? token.text.slice(1, -1) : token.text}
        </span>
      {/if}
    {/each}{#if count !== null}<span class="k-cnt">
        {` ${count} items`}
      </span>{/if}{#if formatted && folded}<span class="k-p">
        {line.endsWith('[') ? ' ]' : ' }'}
      </span>{/if}
  </code>
{/snippet}

{#if opens}
  <button
    type="button"
    class="jsonline clickable"
    class:is-null={nullLine}
    class:is-active={active}
    data-line={index}
    aria-expanded={!folded}
    onclick={() => ontoggle(index)}
  >
    {@render row()}
  </button>
{:else}
  <div class="jsonline" class:is-null={nullLine} class:is-active={active} data-line={index}>
    {@render row()}
  </div>
{/if}

<style>
  :global(.gf-json) .jsonline {
    min-block-size: 24px;
  }
  @media (pointer: coarse) {
    :global(.gf-json) .jsonline {
      min-block-size: 44px;
      align-items: center;
    }
  }
  .jsonline {
    display: grid;
    grid-template-columns: 40px 14px 14px minmax(0, 1fr);
    background-color: var(--row-bg, transparent);
  }
  @media (prefers-reduced-motion: no-preference) {
    .jsonline {
      transition: background-color 180ms ease;
    }
  }
  .jsonline.is-null {
    --row-bg: var(--badbg);
  }
  .jsonline.is-active {
    --row-bg: var(--uhl);
  }
  .jsonline.clickable {
    cursor: pointer;
  }
  button.jsonline {
    border: 0;
    padding: 0;
    font: inherit;
    color: inherit;
    text-align: start;
    inline-size: 100%;
  }
  button.jsonline:focus-visible {
    outline: 2px solid var(--key);
    outline-offset: 2px;
  }
  button.jsonline:active {
    background-image: linear-gradient(var(--hover), var(--hover));
  }
  @media (hover: hover) and (pointer: fine) {
    .jsonline.clickable:hover {
      background-image: linear-gradient(var(--hover), var(--hover));
    }
  }
  .jsonline .ln {
    text-align: end;
    color: var(--ufg3);
    opacity: 0.75;
    padding-inline-end: 6px;
  }
  .jsonline .mark {
    color: var(--bad);
    text-align: center;
    font-size: 9px;
  }
  .jsonline .chev {
    color: var(--ufg3);
    text-align: center;
    font-size: 10px;
  }
  .jsonline .segs {
    padding-inline-end: 16px;
    white-space: pre-wrap;
    overflow-wrap: anywhere;
  }
  .k-more {
    color: var(--key);
    font: inherit;
    background: none;
    border: 0;
    padding: 0;
    padding-inline-start: 8px;
    cursor: pointer;
  }
  .k-more:active {
    color: var(--ufg2);
  }
  .k-more:focus-visible {
    outline: 2px solid var(--ufg);
    outline-offset: 2px;
  }
  .jsonline :global(.k-key) {
    color: var(--key);
  }
  .jsonline :global(.k-str) {
    color: var(--str);
  }
  .jsonline :global(.k-num) {
    color: var(--num);
  }
  .jsonline :global(.k-ok) {
    color: var(--ok);
  }
  .jsonline :global(.k-bad) {
    color: var(--bad);
  }
  .jsonline :global(.k-p),
  .jsonline :global(.k-cnt) {
    color: var(--p);
  }
</style>
