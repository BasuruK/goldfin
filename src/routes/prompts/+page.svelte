<script lang="ts">
  import { onMount } from 'svelte';
  import { goto } from '$app/navigation';
  import { Popover } from 'bits-ui';
  import { messageFor } from '#lib/request-core.ts';
  import { patchPrompt, validatePromptDraft, type SavedPrompt } from '#lib/prompts/api.ts';
  import { Button, ConfirmDialog, Icon } from '$goldfin/lib/index.js';
  import { DEFAULT_FOLDER_COLORS, formatUpdatedAt } from '#lib/graphs/api.ts';
  import {
    loadPromptList,
    mergePrompt,
    promptStore,
    removePrompt
  } from '#lib/prompts/store.svelte.js';

  let edit = $state<{
    id: string;
    name: string;
    color: string;
    saving: boolean;
    error: string;
  } | null>(null);
  let nameInput = $state<HTMLInputElement>();
  const shortDate = new Intl.DateTimeFormat(undefined, { month: 'short', day: 'numeric' });

  function toggleEdit(open: boolean, prompt: SavedPrompt, color: string) {
    if (edit?.saving) return;
    if (open) edit = { id: prompt.id, name: prompt.name, color, saving: false, error: '' };
    else if (edit?.id === prompt.id) edit = null;
  }

  async function saveCard(prompt: SavedPrompt, color: string) {
    const draft = edit;
    if (!draft || draft.saving) return;
    const name = draft.name.trim();
    draft.error = validatePromptDraft(name, '') ?? '';
    if (draft.error) return;
    const patch = {
      ...(name !== prompt.name && { name }),
      ...(draft.color !== color && { color: draft.color })
    };
    draft.saving = true;
    try {
      if (Object.keys(patch).length) mergePrompt(await patchPrompt(prompt.id, patch));
      edit = null;
    } catch (error) {
      draft.saving = false;
      draft.error = messageFor(error, 'Could not save the Prompt. Try again.');
    }
  }

  let query = $state('');
  const search = $derived(query.trim().toLowerCase());
  const matches = $derived(
    promptStore.prompts
      .map((prompt, index) => ({
        prompt,
        color:
          prompt.color ??
          DEFAULT_FOLDER_COLORS[index % DEFAULT_FOLDER_COLORS.length] ??
          DEFAULT_FOLDER_COLORS[0]
      }))
      .filter(
        ({ prompt }) =>
          !search ||
          prompt.name.toLowerCase().includes(search) ||
          prompt.latestVersion?.content.toLowerCase().includes(search)
      )
  );

  onMount(() => {
    void loadPromptList();
  });
</script>

<svelte:head><title>Prompts · Goldfin</title></svelte:head>

<div class="prompt-library">
  <header>
    <div>
      <h1 class="page-title">Prompts</h1>
      <p class="page-lead">Save system instructions and select them on LLM nodes.</p>
    </div>
    <Button class="primary" onclick={() => goto('/prompts/editor/')}>
      <svg aria-hidden="true" width="16" height="16" viewBox="0 0 16 16">
        <path d="M8 3v10M3 8h10" stroke="currentColor" stroke-width="1.5" stroke-linecap="round" />
      </svg>
      New prompt
    </Button>
  </header>

  {#if promptStore.listState === 'failed'}
    <div>
      <p class="note error" role="alert">{promptStore.listError}</p>
      <Button onclick={loadPromptList}>Retry</Button>
    </div>
  {:else if promptStore.listState !== 'loaded'}
    <p class="note" role="status">Loading Prompts…</p>
  {:else}
    <div class="search">
      <svg
        aria-hidden="true"
        width="16"
        height="16"
        viewBox="0 0 16 16"
        fill="none"
        stroke="currentColor"
        stroke-width="1.5"
      >
        <circle cx="6.5" cy="6.5" r="4.75" /><path d="m10 10 4 4" stroke-linecap="round" />
      </svg>
      <input
        class="input"
        type="search"
        aria-label="Search prompts"
        placeholder="Search by name or instructions…"
        bind:value={query}
      />
      <span role="status">{matches.length} {matches.length === 1 ? 'prompt' : 'prompts'}</span>
    </div>
    {#if !promptStore.prompts.length}
      <p class="empty">No prompts yet. Choose New prompt to write your first one.</p>
    {:else if !matches.length}
      <div class="empty">
        <p>No prompts match your search.</p>
        <Button onclick={() => (query = '')}>Clear search</Button>
      </div>
    {:else}
      <ul aria-label="Prompt library">
        {#each matches as { prompt, color } (prompt.id)}
          {@const date = prompt.latestVersion?.createdAt ?? prompt.createdAt}
          <li>
            <div
              class="card"
              class:custom={!!prompt.color || (edit?.id === prompt.id && edit.color !== color)}
              style:--ink={edit?.id === prompt.id ? edit.color : color}
            >
              <svg
                class="art"
                aria-hidden="true"
                viewBox="0 0 144 136"
                fill="none"
                stroke-linecap="round"
                stroke-linejoin="round"
              >
                <g class="sheet">
                  <rect
                    x="28"
                    y="20"
                    width="86"
                    height="104"
                    rx="14"
                    fill="currentColor"
                    opacity=".26"
                    transform="rotate(-10 71 72)"
                  />
                  <rect
                    x="28"
                    y="20"
                    width="86"
                    height="104"
                    rx="14"
                    fill="currentColor"
                    opacity=".42"
                    transform="rotate(-5 71 72)"
                  />
                  <rect x="28" y="20" width="86" height="104" rx="14" fill="currentColor" />
                  <g stroke="var(--print)" stroke-width="4">
                    <path d="M43 55v-8h28v8M57 47v31m-6 0h12" />
                    <path d="M82 63h16M82 78h16M43 92h55M43 106h40" opacity=".65" />
                  </g>
                </g>
                <g class="spark" fill="currentColor" stroke="var(--print)" stroke-width="3.5">
                  <path d="M100 11Q102 32 122 34Q102 36 100 57Q98 36 78 34Q98 32 100 11Z" />
                  <path
                    d="M124 3Q125 14 136 15Q125 16 124 27Q123 16 112 15Q123 14 124 3Z"
                    stroke-width="2.5"
                  />
                </g>
              </svg>
              <div class="name">
                <a
                  href={'/prompts/editor/?id=' + encodeURIComponent(prompt.id)}
                  title={prompt.name}
                >
                  <strong>{prompt.name}</strong>
                </a>
                <Popover.Root
                  bind:open={
                    () => edit?.id === prompt.id, (open) => toggleEdit(open, prompt, color)
                  }
                >
                  <Popover.Trigger
                    class="prompt-edit"
                    aria-label={'Edit ' + prompt.name}
                    title="Edit name and color"
                  >
                    <Icon name="edit" size={9} />
                  </Popover.Trigger>
                  {#if edit?.id === prompt.id}
                    <Popover.Portal>
                      <Popover.Content
                        class="dd-menu gf-menu prompt-popover"
                        side="top"
                        sideOffset={72}
                        collisionPadding={12}
                        role="dialog"
                        aria-label="Edit prompt"
                        onOpenAutoFocus={(event) => {
                          event.preventDefault();
                          nameInput?.select();
                        }}
                      >
                        <form
                          onsubmit={(event) => {
                            event.preventDefault();
                            void saveCard(prompt, color);
                          }}
                        >
                          <input
                            class="input"
                            aria-label="Prompt name"
                            maxlength={80}
                            bind:this={nameInput}
                            bind:value={edit.name}
                            disabled={edit.saving}
                            aria-invalid={!!edit.error}
                          />
                          <input
                            type="color"
                            aria-label="Prompt color"
                            bind:value={edit.color}
                            disabled={edit.saving}
                          />
                          <Button
                            class="icon"
                            type="submit"
                            aria-label="Save"
                            disabled={edit.saving}
                          >
                            <Icon name="check" size={14} />
                          </Button>
                          <Button
                            class="icon"
                            aria-label="Cancel"
                            disabled={edit.saving}
                            onclick={() => (edit = null)}
                          >
                            <Icon name="close" size={14} />
                          </Button>
                          {#if edit.error}<p class="note error" role="alert">{edit.error}</p>{/if}
                        </form>
                      </Popover.Content>
                    </Popover.Portal>
                  {/if}
                </Popover.Root>
              </div>
              <div class="prompt-delete">
                <ConfirmDialog
                  iconTrigger
                  tone="bad"
                  icon="trash"
                  trigger={`Delete ${prompt.name}`}
                  title="Delete this Prompt?"
                  description={`This permanently deletes “${prompt.name}” and all its saved versions.`}
                  action="Delete"
                  onConfirm={() => removePrompt(prompt.id)}
                />
              </div>
            </div>
            <div class="meta">
              <time datetime={date} title={formatUpdatedAt(date)}>
                {formatUpdatedAt(date) && shortDate.format(new Date(date))}
              </time>
            </div>
          </li>
        {/each}
      </ul>
    {/if}
  {/if}
</div>

<style>
  .prompt-library {
    display: grid;
    gap: 20px;
    padding-block-start: clamp(12px, 3vw, 40px);
  }
  header,
  .search {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 12px;
    flex-wrap: wrap;
  }
  .search {
    position: relative;
  }
  .search svg {
    position: absolute;
    inset-inline-start: 11px;
    color: var(--ufg3);
    pointer-events: none;
  }
  .search input {
    padding-inline-start: 34px;
    font-family: var(--font-ui);
    min-inline-size: 0;
    flex: 1;
  }
  .search span,
  .meta {
    font: 500 11px/1.3 var(--font-mono);
    color: var(--ufg3);
  }
  .meta {
    text-align: center;
    padding-block-start: 6px;
  }
  .empty {
    padding: 48px 16px;
    text-align: center;
    color: var(--ufg2);
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 4px 0 0;
    display: grid;
    grid-template-columns: repeat(auto-fill, minmax(min(100%, 105px), 1fr));
    gap: 24px 12px;
  }
  li {
    position: relative;
    min-inline-size: 0;
    max-inline-size: 125px;
  }
  .name {
    display: grid;
    grid-template-columns: minmax(0, auto) 0;
    align-items: start;
    max-inline-size: calc(100% - 32px);
  }
  .name a {
    color: inherit;
    text-decoration: none;
  }
  .name a::before {
    content: '';
    position: absolute;
    inset: 0;
    border-radius: inherit;
  }
  .card:has(a:focus-visible) {
    outline: 2px solid var(--key);
    outline-offset: 3px;
  }
  .name :global(.prompt-edit) {
    position: relative;
    margin-block-start: -5px;
    margin-inline-start: 2px;
    display: grid;
    place-items: center;
    inline-size: 14px;
    block-size: 14px;
    padding: 0;
    border: 0;
    border-radius: 50%;
    background: var(--uprim);
    color: var(--uprimfg);
    cursor: pointer;
  }
  .name :global(.prompt-edit)::before {
    content: '';
    position: absolute;
    inset: -9px;
  }
  .prompt-delete {
    position: absolute;
    inset-block-start: 3px;
    inset-inline-end: 3px;
    border-radius: var(--radius-control);
    background: color-mix(in oklch, var(--usurf) 60%, transparent);
  }
  @media (hover: hover) and (pointer: fine) {
    .card :global(.prompt-edit) {
      opacity: 0;
    }
    .card:hover :global(.prompt-edit),
    .card:focus-within :global(.prompt-edit) {
      opacity: 1;
    }
    .prompt-delete :global(.dialog-icon-trigger) {
      width: 24px;
      height: 24px;
    }
  }
  @media (pointer: coarse) {
    .name :global(.prompt-edit)::before {
      inset: -15px;
    }
  }
  :global(.gf-menu.dd-menu.prompt-popover) {
    inline-size: min(304px, 100vi - 24px);
    padding: 8px;
  }
  form {
    display: grid;
    grid-template-columns: minmax(0, 1fr) auto auto auto;
    align-items: center;
    gap: 6px;
  }
  form .input {
    min-inline-size: 0;
    font-family: var(--font-ui);
  }
  form p {
    grid-column: 1 / -1;
    margin: 0;
  }
  input[type='color'] {
    inline-size: 32px;
    block-size: 32px;
    padding: 2px;
    border: 1px solid var(--uline);
    border-radius: var(--radius-control);
    background: var(--ubg);
    cursor: pointer;
  }
  input[type='color']::-webkit-color-swatch-wrapper {
    padding: 0;
  }
  input[type='color']::-webkit-color-swatch {
    border: 0;
    border-radius: 6px;
  }
  .card {
    position: relative;
    display: grid;
    place-items: center;
    grid-template-columns: minmax(0, 1fr);
    grid-template-rows: 64px 1fr;
    padding: 4px 6px 6px;
    block-size: 103px;
    --print: oklch(from var(--ink) min(l, 0.5) c h);
    border-radius: 10px;
    color: oklch(100% 0 none);
    text-decoration: none;
    background: linear-gradient(
      160deg,
      oklch(from var(--ink) 79% calc(c * 0.7) h),
      oklch(from var(--ink) 49% c h) 78%
    );
  }
  .card.custom {
    background: linear-gradient(
      160deg,
      color-mix(in srgb, var(--ink) 65%, white),
      color-mix(in srgb, var(--ink) 42%, black) 78%
    );
  }
  strong {
    font: 600 12px/1.18 var(--font-ui);
    text-align: center;
    overflow-wrap: anywhere;
    display: -webkit-box;
    -webkit-box-orient: vertical;
    line-clamp: 2;
    -webkit-line-clamp: 2;
    overflow: clip;
  }
  .art {
    width: 60px;
    overflow: visible;
  }
  .spark {
    transform-origin: 105px 30px;
  }
  @media (prefers-reduced-motion: no-preference) and (hover: hover) and (pointer: fine) {
    .sheet,
    .spark {
      transition: transform var(--duration-menu) var(--ease-out);
    }
    .card:has(a:hover) .sheet {
      transform: translateY(-4px);
    }
    .card:has(a:hover) .spark {
      transform: translate(4px, -5px) rotate(8deg) scale(1.09);
    }
  }
</style>
