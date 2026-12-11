<script lang="ts">
  import { DropdownMenu as Primitive } from 'bits-ui';
  import type { Snippet } from 'svelte';

  let { children }: { children?: Snippet } = $props();
</script>
<!-- GroupHeading needs a Group context; the part carries it so a screen writes one tag. -->
<Primitive.Group>
  <Primitive.GroupHeading class="gf-menu-label">{@render children?.()}</Primitive.GroupHeading>
</Primitive.Group>

<style>
  /* Handed to a bits-ui part, so :global() is required. */
  :global(.gf-menu-label) {
    padding: 6px 10px 4px;
    border-block-end: 1px solid var(--uline);
    color: var(--ufg3);
    font: 600 11.5px var(--font-ui);
  }
</style>