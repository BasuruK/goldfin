<script lang="ts">
  import type { Snippet } from 'svelte';
  import PanelKnob from './PanelKnob.svelte';

  interface Props {
    sidebarLabel: string;
    sidebar: Snippet;
    main: Snippet;
  }

  let { sidebarLabel, sidebar, main }: Props = $props();

  let collapsed = $state(false);

  const toggleLabel = $derived(collapsed ? 'Expand side panel' : 'Collapse side panel');
</script>

<div class="master-detail-layout" data-panel-collapsed={collapsed ? 'true' : 'false'}>
  <aside class="master-detail-sidebar" aria-label={sidebarLabel}>
    <div class="master-detail-sidebar-body" id="master-detail-sidebar-body">
      {@render sidebar()}
    </div>
  </aside>

  <div class="master-detail-main">
    {@render main()}
  </div>

  <PanelKnob
    class="master-detail-toggle"
    side="start"
    expanded={!collapsed}
    controls="master-detail-sidebar-body"
    label={toggleLabel}
    onclick={() => { collapsed = !collapsed; }}
  />
</div>
