<script lang="ts">
  import type { Snippet } from 'svelte';
  import PanelResize from './PanelResize.svelte';
  import PanelKnob from './PanelKnob.svelte';

  interface Props {
    sidebarLabel: string;
    sidebar: Snippet;
    main: Snippet;
  }

  let { sidebarLabel, sidebar, main }: Props = $props();

  let width = $state(360);
  let collapsed = $state(false);

  const toggleLabel = $derived(collapsed ? 'Expand side panel' : 'Collapse side panel');
</script>

<div
  class="master-detail-layout"
  style:--requested-width={width + 'px'}
  data-panel-collapsed={collapsed ? 'true' : 'false'}
>
  <aside id="configuration-panel" class="master-detail-sidebar" aria-label={sidebarLabel}>
    <div class="master-detail-sidebar-body" id="master-detail-sidebar-body">
      {@render sidebar()}
    </div>
  </aside>
  {#if !collapsed}
    <PanelResize
      label="Resize configuration panel"
      bind:width
      min={300}
      controls="configuration-panel"
    />
  {/if}

  <div class="master-detail-main">
    {@render main()}
  </div>

  <PanelKnob
    class="master-detail-toggle"
    side="start"
    expanded={!collapsed}
    controls="master-detail-sidebar-body"
    label={toggleLabel}
    onclick={() => {
      collapsed = !collapsed;
    }}
  />
</div>
