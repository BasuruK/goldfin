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
  let max = 600;
  const direction = $derived(end ? -1 : 1);

  function resize(value: number) {
    width = Math.min(max, Math.max(min, value));
  }

  function keyboard(event: KeyboardEvent) {
    switch (event.key) {
      case 'ArrowLeft':
        resize(width - 16 * direction);
        break;
      case 'ArrowRight':
        resize(width + 16 * direction);
        break;
      case 'Home':
        resize(min);
        break;
      case 'End':
        resize(max);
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
  onfocus={(event) => {
    max = Math.min(
      600,
      Math.max(min, (event.currentTarget.parentElement?.clientWidth ?? 900) - 360)
    );
  }}
  onpointerdown={(event) => {
    if (event.button !== 0 || !event.isPrimary) return;
    event.currentTarget.focus({ preventScroll: true });
    event.currentTarget.setPointerCapture(event.pointerId);
    start = event.clientX;
    const panel = document.getElementById(controls);
    original = panel?.getBoundingClientRect().width ?? width;
  }}
  onpointermove={(event) => {
    if (event.currentTarget.hasPointerCapture(event.pointerId))
      resize(original + direction * (event.clientX - start));
  }}
  onkeydown={keyboard}
  onclick={(event) => {
    if (!event.detail) resize(width === min ? min + 64 : min);
  }}
></button>

<style>
  .panel-resize {
    position: absolute;
    inset-block: 0;
    inset-inline-start: var(--panel-size);
    translate: -50% 0;
    inline-size: 10px;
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
    border-inline: 4px solid transparent;
    background: var(--key) padding-box;
  }
  @media (hover: hover) and (pointer: fine) {
    .panel-resize:hover {
      border-inline: 4px solid transparent;
      background: var(--key) padding-box;
    }
  }
</style>
