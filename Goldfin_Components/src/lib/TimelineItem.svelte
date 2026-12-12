<script lang="ts">
  import TimelineMarker from './TimelineMarker.svelte';
  import Pill from './Pill.svelte';
  import type { Snippet } from 'svelte';

  // `status` is a string (rendered in a Pill) or a snippet that replaces the Pill entirely.
  let {
    title,
    description = '',
    meta = '',
    time = '',
    datetime,
    state = 'pending',
    status = state,
    statusVariant = '',
    icon,
    dateColumn = false,
    collapsible = false,
    open = false,
    summary = 'Details',
    children
  }: {
    title: string;
    description?: string;
    meta?: string;
    time?: string;
    datetime?: string;
    state?: string;
    status?: string | Snippet;
    statusVariant?: string;
    icon?: string;
    dateColumn?: boolean;
    collapsible?: boolean;
    open?: boolean;
    summary?: string;
    children?: Snippet;
  } = $props();
</script>

<li class="timeline-item" data-state={state} aria-current={state === 'current' ? 'step' : undefined}>
  {#if dateColumn}<span class="timeline-time timeline-date">{time}</span>{/if}
  <TimelineMarker icon={state === 'complete' ? 'check' : icon} />
  <div class="timeline-body od-field">
    {#if !dateColumn && time}
      {#if datetime}
        <time class="timeline-time" {datetime}>{time}</time>
      {:else}
        <span class="timeline-time">{time}</span>
      {/if}
    {/if}
    <div class="od-cluster timeline-heading">
      <h4 class="timeline-title">{title}</h4>
      {#if typeof status === 'function'}
        {@render status()}
      {:else}
        <Pill variant={statusVariant} class="timeline-status">{status}</Pill>
      {/if}
    </div>
    {#if meta}<p class="timeline-meta">{meta}</p>{/if}
    {#if collapsible}
      <details class="timeline-details" {open}>
        <summary>{summary}</summary>
        {#if description}<p class="timeline-description">{description}</p>{/if}
        {@render children?.()}
      </details>
    {:else}
      {#if description}<p class="timeline-description">{description}</p>{/if}
      {@render children?.()}
    {/if}
  </div>
</li>
