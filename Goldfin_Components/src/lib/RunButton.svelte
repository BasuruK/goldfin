<script lang="ts">
  import { onDestroy } from 'svelte';
  import Sea from './Sea.svelte';
  let {
    onRun,
    onStop,
    disabled = false,
    label = 'Run',
    ariaLabel = 'Run main LLM test case',
    runningText = 'Running main LLM test case…',
    doneText = 'Test case complete.',
    stoppedText = 'Run stopped.',
    probeElapsed,
    keyshortcuts,
    sample = false
  }: {
    onRun?: () => void | Promise<void>;
    onStop?: () => void;
    disabled?: boolean;
    label?: string;
    ariaLabel?: string;
    runningText?: string;
    doneText?: string;
    stoppedText?: string;
    probeElapsed?: string;
    keyshortcuts?: string;
    sample?: boolean;
  } = $props();
  let busy = $state(false);
  let sinking = $state(false);
  let status = $state('');
  let alive = true;
  let timer: ReturnType<typeof setTimeout> | undefined;
  let sinkTimer: ReturnType<typeof setTimeout> | undefined;
  let currentRun = 0;
  onDestroy(() => {
    alive = false;
    clearTimeout(timer);
    clearTimeout(sinkTimer);
  });
  function settle(message: string) {
    if (!alive) return;
    busy = false;
    status = message;
    if (probeElapsed !== undefined) return;
    sinking = true;
    clearTimeout(sinkTimer);
    sinkTimer = setTimeout(() => {
      if (alive) sinking = false;
    }, 1100);
  }
  async function run() {
    if (disabled && !busy) return;
    if (busy) {
      currentRun++;
      clearTimeout(timer);
      onStop?.();
      settle(stoppedText);
      return;
    }
    const thisRun = ++currentRun;
    busy = true;
    sinking = false;
    status = runningText;
    try {
      if (onRun) await onRun();
      else if (sample) await new Promise((resolve) => (timer = setTimeout(resolve, 1900)));
      else throw new Error('Connect the main LLM test-case runner.');
      if (thisRun === currentRun) settle(sample ? 'Sample test case complete.' : doneText);
    } catch (error) {
      if (alive && thisRun === currentRun) {
        settle(error instanceof Error ? error.message : 'Test case failed. Try again.');
      }
    }
  }
  export function trigger() {
    if (busy) return;
    void run();
  }
</script>

<div class="od-stack">
  <button
    type="button"
    class="run-btn"
    disabled={disabled && !busy}
    aria-label={busy ? `Stop: ${ariaLabel}` : ariaLabel}
    aria-busy={busy}
    aria-keyshortcuts={keyshortcuts}
    data-wave={probeElapsed === undefined && (busy || sinking)}
    class:probe-running={busy && probeElapsed !== undefined}
    onclick={run}
  >
    {#if busy && probeElapsed !== undefined}
      <span class="probe-light" aria-hidden="true"></span>
      <span class="label" aria-hidden="true">
        <span class="probe-signal"><i></i><i></i><i></i><i></i></span>
        Running Probe
        <span class="probe-elapsed">{probeElapsed}</span>
        <span class="probe-stop"></span>
      </span>
    {:else}
      <span class="label"><span>{busy ? 'Stop' : label}</span></span>
      {#if probeElapsed === undefined}<Sea {sinking} />{/if}
    {/if}
  </button>
  <span class="field-desc" role="status">
    {status || (sample ? 'Local sample · no model call' : '')}
  </span>
</div>
