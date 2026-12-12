<script lang="ts">
  import { budgetParts } from './budget.js';
  let {
    prompt = 0,
    completion = 0,
    maximum = 4096,
    label = 'Token budget'
  }: { prompt?: number; completion?: number; maximum?: number; label?: string } = $props();
  const parts = $derived(budgetParts(prompt, completion, maximum));
  const cellCount = 64;
  const promptEnd = $derived(Math.round(parts.promptPercent * cellCount / 100));
  const usedEnd = $derived(Math.round((parts.promptPercent + parts.completionPercent) * cellCount / 100));
  const meterMax = $derived(Number.isFinite(maximum) ? Math.max(1, maximum) : 1);
  const format = (value: number) => value.toLocaleString('en-US');
</script>

<div class="field">
  <div class="label-row">
    <span class="label">{label} ({format(maximum)} max)</span>
    <span class="value">{format(parts.used)} / {format(maximum)}</span>
  </div>
  <div
    class="budget-bar"
    role="meter"
    aria-label={label}
    aria-valuemin="0"
    aria-valuemax={meterMax}
    aria-valuenow={Math.min(meterMax, parts.used)}
    aria-valuetext={format(parts.used) + ' of ' + format(maximum) + ' tokens'}
  >
    {#each Array(cellCount) as _, i (i)}
      <span class:p={i < promptEnd} class:c={i >= promptEnd && i < usedEnd} aria-hidden="true"></span>
    {/each}
  </div>
  <div class="legend">
    <span class="k"><span class="sw sw-key"></span>Prompt</span>
    <span class="v">{format(prompt)}</span>
    <span class="k"><span class="sw sw-num"></span>Completion</span>
    <span class="v">{format(completion)}</span>
    <span class="k dim"><span class="sw sw-rest"></span>Remaining</span>
    <span class="v">{format(parts.remaining)}</span>
  </div>
  {#if parts.exceeded}<p class="field-msg error" role="status">Token budget exceeded.</p>{/if}
</div>
