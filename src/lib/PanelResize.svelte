<script lang="ts">
  let {
    label,
    width = $bindable(),
    min,
    end = false,
    controls
  }: {
    label: string;
    width: number;
    min: number;
    end?: boolean;
    controls: string;
  } = $props();

  let start = 0;
  let original = 0;
  const direction = $derived(end ? -1 : 1);

  function ceiling(handle: HTMLButtonElement) {
    return Math.min(600, Math.max(min, (handle.parentElement?.clientWidth ?? 960) - 360));
  }

  function displayedWidth() {
    return document.getElementById(controls)?.getBoundingClientRect().width ?? width;
  }

  function resize(handle: HTMLButtonElement, value: number) {
    width = Math.min(ceiling(handle), Math.max(min, value));
  }

  function keyboard(event: KeyboardEvent & { currentTarget: HTMLButtonElement }) {
    switch (event.key) {
      case 'ArrowLeft':
        resize(event.currentTarget, displayedWidth() - 16 * direction);
        break;
      case 'ArrowRight':
        resize(event.currentTarget, displayedWidth() + 16 * direction);
        break;
      case 'Home':
        resize(event.currentTarget, min);
        break;
      case 'End':
        resize(event.currentTarget, ceiling(event.currentTarget));
        break;
      default:
        return;
    }
    event.preventDefault();
  }
</script>

<button
  type="button"
  class="panel-resize"
  class:end
  aria-label={label}
  aria-controls={controls}
  title="Drag or use the left and right arrow keys to resize"
  onpointerdown={(event) => {
    if (event.button !== 0 || !event.isPrimary) return;
    event.currentTarget.focus({ preventScroll: true });
    event.currentTarget.setPointerCapture(event.pointerId);
    start = event.clientX;
    original = displayedWidth();
  }}
  onpointermove={(event) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId))
      resize(event.currentTarget, original + direction * (event.clientX - start));
  }}
  onkeydown={keyboard}
  onclick={(event) => {
    if (!event.detail) resize(event.currentTarget, displayedWidth() <= min ? min + 64 : min);
  }}
></button>

<style>
  .panel-resize {
    position: absolute;
    inset-block: 0;
    inset-inline-start: var(--panel-size);
    translate: -50% 0;
    --resize-hit-width: 10px;
    inline-size: var(--resize-hit-width);
    padding: 0;
    border: 0;
    z-index: 2;
    cursor: ew-resize;
    touch-action: none;
    background: transparent;
  }
  .end {
    inset-inline: auto var(--panel-size);
    translate: 50% 0;
  }
  .panel-resize:is(:focus-visible, :active) {
    border-inline: calc((var(--resize-hit-width) - 2px) / 2) solid transparent;
    background: var(--key) padding-box;
  }
  @media (pointer: coarse) {
    .panel-resize {
      --resize-hit-width: 44px;
    }
  }
  @media (hover: hover) and (pointer: fine) {
    .panel-resize:hover {
      border-inline: calc((var(--resize-hit-width) - 2px) / 2) solid transparent;
      background: var(--key) padding-box;
    }
  }
</style>
