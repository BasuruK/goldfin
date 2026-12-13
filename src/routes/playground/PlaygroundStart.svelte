<script lang="ts">
  import llmIllustration from './llm-illustration.webp';
  import ocrIllustration from './ocr-illustration.webp';

  let { onChoose }: { onChoose: (mode: 'ocr' | 'llm') => void } = $props();

  const choices = [
    { mode: 'ocr', label: 'OCR', image: ocrIllustration },
    { mode: 'llm', label: 'LLM', image: llmIllustration }
  ] as const;
</script>

<div class="playground-start">
  <header>
    <h1>Playground</h1>
    <p>Extract text from a Document or test how an LLM responds to your input.</p>
  </header>

  <section aria-labelledby="playground-start-title">
    <h2 id="playground-start-title">Get started <span>Choose a model to test.</span></h2>
    <div class="choices">
      {#each choices as { mode, label, image } (mode)}
        <button type="button" class="choice" data-model={mode} onclick={() => onChoose(mode)}>
          <span class="illustration" aria-hidden="true">
            <img src={image} width="512" height="512" alt="" />
          </span>
          <span class="choice-label">{label}</span>
        </button>
      {/each}
    </div>
  </section>
</div>

<style>
  .playground-start {
    display: grid;
    gap: clamp(44px, 7vw, 80px);
    inline-size: min(100%, 36rem);
    margin-inline: auto;
    padding-block: clamp(24px, 4vw, 52px);
  }

  .playground-start h1 {
    margin-block: 0;
    margin-inline: 0;
    color: var(--ufg);
    font: 600 clamp(32px, 4vw, 40px)/1.1 var(--font-ui);
    letter-spacing: -0.04em;
  }

  .playground-start p {
    margin-block: 16px 0;
    margin-inline: 0;
    color: var(--ufg2);
    font-size: 14px;
  }

  .playground-start h2 {
    display: flex;
    flex-wrap: wrap;
    gap: 4px 10px;
    margin-block: 0 24px;
    margin-inline: 0;
    color: var(--ufg);
    font: 600 16px/1.35 var(--font-ui);
  }

  .playground-start h2 span {
    color: var(--ufg3);
    font-weight: 400;
  }

  .choices {
    display: grid;
    grid-template-columns: repeat(2, minmax(0, 1fr));
    gap: 16px;
  }

  .choice {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    align-content: center;
    min-block-size: 316px;
    padding: 0;
    border: 1px solid transparent;
    border-radius: var(--radius-panel);
    background: color-mix(in oklch, var(--uline) 28%, var(--usurf));
    color: var(--ufg);
    font: 600 clamp(20px, 2.3vw, 26px)/1.2 var(--font-ui);
    text-align: center;
    cursor: pointer;
  }

  @media (hover: hover) and (pointer: fine) {
    .choice:hover {
      border-color: var(--uline);
      background: color-mix(in oklch, var(--uline) 44%, var(--usurf));
    }
  }

  .choice:active {
    border-color: var(--ufg3);
    background: color-mix(in oklch, var(--uline) 64%, var(--usurf));
  }

  .illustration {
    --illustration-height: 188px;
    display: grid;
    place-items: center;
    block-size: var(--illustration-height);
    overflow: clip;
    border-start-start-radius: var(--radius-panel);
    border-start-end-radius: var(--radius-panel);
    pointer-events: none;
  }

  .illustration img {
    display: block;
    inline-size: min(100%, 184px, var(--illustration-height));
    block-size: auto;
  }

  @media (max-width: 540px) {
    .choices {
      gap: 12px;
    }

    .choice {
      min-block-size: 208px;
    }

    .illustration {
      --illustration-height: 132px;
    }
  }
</style>
