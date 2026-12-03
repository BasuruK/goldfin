<script lang="ts">
  /* eslint-disable svelte/no-at-html-tags -- Preview HTML is sanitized in renderMarkdown() before {@html}. */
  import type { Snippet } from 'svelte';
  import { SegmentedControl } from '$goldfin/lib/index.js';
  import { renderMarkdown } from '#lib/markdown.ts';

  export type MarkdownViewMode = 'raw' | 'preview';

  let {
    value = $bindable(''),
    viewMode = $bindable<MarkdownViewMode>('raw'),
    editable = false,
    id = undefined,
    placeholder = '',
    disabled = false,
    spellcheck = false,
    minRows = 12,
    class: className = '',
    monospace = true,
    hideToolbar = false,
    fill = false,
    toolbarEnd,
    oninput
  }: {
    value?: string;
    viewMode?: MarkdownViewMode;
    editable?: boolean;
    id?: string;
    placeholder?: string;
    disabled?: boolean;
    spellcheck?: boolean;
    minRows?: number;
    class?: string;
    monospace?: boolean;
    hideToolbar?: boolean;
    fill?: boolean;
    toolbarEnd?: Snippet;
    oninput?: (event: Event) => void;
  } = $props();

  const previewHtml = $derived(viewMode === 'preview' ? renderMarkdown(value) : '');
  const showToolbar = $derived(!hideToolbar);
</script>

<div class={['markdown-field', fill && 'fill', className]}>
  <div class="markdown-field-shell">
    {#if showToolbar}
      <div class="markdown-field-corner-toolbar">
        <SegmentedControl
          bind:value={viewMode}
          disabled={disabled}
          label="Markdown view"
          items={[
            { value: 'raw', label: 'Raw' },
            { value: 'preview', label: 'Preview' }
          ]}
        />
        {#if toolbarEnd}
          <div class="markdown-field-corner-actions">
            {@render toolbarEnd()}
          </div>
        {/if}
      </div>
    {/if}

    {#if viewMode === 'raw'}
      {#if editable}
        <textarea
          {id}
          class="markdown-field-body markdown-field-raw input"
          class:markdown-field-mono={monospace}
          class:has-toolbar={showToolbar}
          {placeholder}
          {disabled}
          spellcheck={spellcheck}
          rows={minRows}
          bind:value
          {oninput}
        ></textarea>
      {:else}
        <pre
          {id}
          class="markdown-field-body markdown-field-raw markdown-field-readonly playground-text"
          class:markdown-field-mono={monospace}
          class:has-toolbar={showToolbar}
        >{value}</pre>
      {/if}
    {:else}
      <div
        class="markdown-field-body markdown-field-preview"
        class:markdown-field-mono={monospace}
        class:has-toolbar={showToolbar}
        aria-live="polite"
      >
        {#if previewHtml}
          {@html previewHtml}
        {:else}
          <p class="markdown-field-empty">{placeholder || 'Nothing to preview.'}</p>
        {/if}
      </div>
    {/if}
  </div>
</div>

<style>
  .markdown-field {
    display: block;
    min-inline-size: 0;
  }

  .markdown-field.fill {
    display: flex;
    flex-direction: column;
    flex: 1 1 auto;
    min-block-size: 0;
  }

  .markdown-field-shell {
    --markdown-toolbar-inset: 8px;
    --markdown-scrollbar-gutter: 12px;
    position: relative;
    border: 1px solid var(--uline);
    border-radius: 8px;
    background: var(--usurf);
    min-block-size: 12rem;
    min-inline-size: 0;
  }

  :global(.markdown-field.embedded) .markdown-field-shell {
    border: none;
    border-radius: 0;
    background: transparent;
    min-block-size: 0;
  }

  .markdown-field.fill .markdown-field-shell {
    flex: 1 1 auto;
    min-block-size: 0;
    display: flex;
    flex-direction: column;
  }

  .markdown-field-corner-toolbar {
    position: absolute;
    inset-block-start: var(--markdown-toolbar-inset);
    inset-inline-end: calc(var(--markdown-toolbar-inset) + var(--markdown-scrollbar-gutter));
    z-index: 2;
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    max-inline-size: calc(
      100% - var(--markdown-toolbar-inset) - var(--markdown-scrollbar-gutter) - var(--markdown-toolbar-inset)
    );
    min-block-size: 30px;
  }

  .markdown-field-corner-toolbar :global(.seg) {
    flex-shrink: 0;
    align-self: center;
  }

  /* Anchor thumb can land between segments while the 220ms slide runs; snap it here. */
  .markdown-field-corner-toolbar :global(.seg-thumb) {
    transition: none !important;
  }

  .markdown-field-corner-actions {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: flex-end;
    gap: 8px;
    align-self: center;
  }

  .markdown-field-corner-actions :global(.od-stack) {
    display: flex;
    flex-direction: row;
    align-items: center;
    gap: 0;
  }

  .markdown-field-corner-actions :global(.field-msg:empty) {
    display: none;
  }

  .markdown-field-corner-actions :global(.field-msg:not(:empty)) {
    position: absolute;
    inline-size: 1px;
    block-size: 1px;
    padding: 0;
    margin: -1px;
    overflow: hidden;
    clip: rect(0, 0, 0, 0);
    white-space: nowrap;
    border: 0;
  }

  .markdown-field-corner-actions :global(.copy-btn),
  .markdown-field-corner-actions :global(.btn) {
    block-size: 30px;
    align-self: center;
  }

  .markdown-field-body {
    margin: 0;
    min-block-size: 12rem;
    padding: 16px;
    font-size: 12px;
    line-height: 1.55;
    color: var(--ufg);
    min-inline-size: 0;
    box-sizing: border-box;
    scrollbar-gutter: stable;
  }

  .markdown-field-body.has-toolbar {
    padding-block-start: 48px;
  }

  :global(.markdown-field.embedded) .markdown-field-body {
    min-block-size: 0;
  }

  .markdown-field.fill .markdown-field-body {
    flex: 1 1 auto;
    min-block-size: 0;
    max-block-size: none;
    overflow: auto;
  }

  .markdown-field-raw {
    white-space: pre-wrap;
    word-break: break-word;
    background: transparent;
    border: none;
  }

  .markdown-field-readonly,
  .markdown-field-preview {
    max-block-size: min(60vh, 32rem);
    overflow: auto;
  }

  .markdown-field.fill .markdown-field-readonly,
  .markdown-field.fill .markdown-field-preview {
    max-block-size: none;
  }

  .markdown-field-mono {
    font-family: var(--font-mono);
  }

  textarea.markdown-field-raw {
    display: block;
    inline-size: 100%;
    field-sizing: content;
    min-block-size: 12rem;
    max-block-size: min(60vh, 32rem);
    overflow: auto;
    resize: none;
  }

  .markdown-field.fill textarea.markdown-field-raw {
    field-sizing: fixed;
    flex: 1 1 auto;
    block-size: auto;
    min-block-size: 12rem;
    max-block-size: none;
  }

  .markdown-field-preview {
    font-size: 13px;
    line-height: 1.6;
    background: transparent;
  }

  .markdown-field-preview :global(table) {
    display: block;
    max-inline-size: 100%;
    overflow-x: auto;
    border-collapse: collapse;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.45;
  }

  .markdown-field-preview :global(th),
  .markdown-field-preview :global(td) {
    border: 1px solid var(--uline);
    padding: 6px 10px;
    text-align: start;
    vertical-align: top;
  }

  .markdown-field-preview :global(th) {
    background: var(--upill);
    font-weight: 600;
  }

  .markdown-field-preview :global(h1),
  .markdown-field-preview :global(h2),
  .markdown-field-preview :global(h3),
  .markdown-field-preview :global(p),
  .markdown-field-preview :global(ul),
  .markdown-field-preview :global(ol) {
    margin: 0 0 0.75em;
  }

  .markdown-field-preview :global(h1:last-child),
  .markdown-field-preview :global(h2:last-child),
  .markdown-field-preview :global(h3:last-child),
  .markdown-field-preview :global(p:last-child) {
    margin-block-end: 0;
  }

  .markdown-field-empty {
    margin: 0;
    color: var(--ufg3);
    font-family: var(--font-mono);
    font-size: 12px;
  }
</style>