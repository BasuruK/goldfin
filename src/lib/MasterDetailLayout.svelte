<script lang="ts">
  import type { Snippet } from 'svelte';
  import { Button } from '$goldfin/lib/index.js';
  import RailToggleIcon from '#lib/RailToggleIcon.svelte';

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

  <Button
    class="master-detail-toggle icon"
    aria-expanded={!collapsed}
    aria-controls="master-detail-sidebar-body"
    aria-label={toggleLabel}
    onclick={() => {
      collapsed = !collapsed;
    }}
  >
    <RailToggleIcon mirrored={collapsed} />
  </Button>
</div>