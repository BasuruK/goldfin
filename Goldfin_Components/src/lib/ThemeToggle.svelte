<script lang="ts">
  import Icon from './Icon.svelte';
  let { theme = $bindable('dark') }: { theme?: string } = $props();
  $effect(() => { document.body.dataset.theme = theme; });
</script>

<div class="theme-pair" role="group" aria-label="Color theme">
  {#each ['light', 'dark'] as mode (mode)}
    <button class="theme-btn" type="button" aria-label={mode === 'light' ? 'Light theme' : 'Dark theme'}
      aria-pressed={theme === mode} onclick={() => theme = mode}>
      <Icon name={mode === 'light' ? 'sun' : 'moon'} />
    </button>
  {/each}
</div>
