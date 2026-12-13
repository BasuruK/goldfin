<script lang="ts">
  import { useSvelteFlow } from '@xyflow/svelte';

  const { fitView } = useSvelteFlow();
  let width = $state(0);
  let height = $state(0);

  $effect(() => {
    if (!width || !height) return;
    const frame = requestAnimationFrame(
      () => void fitView({ padding: 0.16, minZoom: 0.01, maxZoom: 1.1 })
    );
    return () => cancelAnimationFrame(frame);
  });
</script>

<div aria-hidden="true" bind:clientWidth={width} bind:clientHeight={height}></div>

<style>
  div {
    position: absolute;
    inset: 0;
    pointer-events: none;
  }
</style>
