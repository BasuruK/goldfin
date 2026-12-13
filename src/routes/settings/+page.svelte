<script lang="ts">
  import { dev } from '$app/env';
  import { page } from '$app/state';
  import { Button, Input, Section } from '$goldfin/lib/index.js';
  import { initials, saveProfile, shell } from '#lib/shell.svelte.js';

  const data = dev ? page.url.searchParams.get('data') : null;
  const fixture = data === 'demo' || data === 'worst' ? data : null;
  let name = $state(
    fixture === 'worst'
      ? 'Aleksandra Wiśniewska-Kowalczyk de la Cruz'
      : fixture === 'demo'
        ? 'Jo Lee'
        : shell.profile.name
  );
  let photo = $state(fixture ? '' : shell.profile.photo);
  let picker: HTMLInputElement;
  let loading = $state(false);
  let error = $state('');
  let saved = $state(false);

  async function upload() {
    const file = picker.files?.[0];
    if (!file) return;
    picker.value = '';
    saved = false;
    error = '';
    if (
      !['image/png', 'image/jpeg', 'image/webp'].includes(file.type) ||
      file.size > 5 * 1024 * 1024
    ) {
      error = 'Choose a PNG, JPEG or WebP image up to 5 MB.';
      return;
    }
    loading = true;
    try {
      const image = await createImageBitmap(file);
      try {
        const canvas = document.createElement('canvas');
        canvas.width = canvas.height = 192;
        const context = canvas.getContext('2d');
        if (!context) throw new Error();
        const size = Math.min(image.width, image.height);
        context.drawImage(
          image,
          (image.width - size) / 2,
          (image.height - size) / 2,
          size,
          size,
          0,
          0,
          192,
          192
        );
        photo = canvas.toDataURL('image/webp', 0.9);
      } finally {
        image.close();
      }
    } catch {
      error = 'Could not read this picture. Choose another image.';
    } finally {
      loading = false;
    }
  }

  function submit(event: SubmitEvent) {
    event.preventDefault();
    saved = false;
    if (loading || !name.trim()) return;
    try {
      saveProfile({ name: name.trim(), photo });
      name = shell.profile.name;
      error = '';
      saved = true;
    } catch {
      error = 'Could not save your profile. Check browser storage and try again.';
    }
  }
</script>

<svelte:head><title>Settings · Goldfin</title></svelte:head>

<form onsubmit={submit}>
  <Section
    title="Personal profile"
    legend="Your name and picture appear in the sidebar on this browser."
  >
    <div class="field inline-field picture">
      <div class="field-content">
        <span class="avatar" aria-hidden="true">
          {#if photo}<img src={photo} alt="" />{:else}{initials(name) || '?'}{/if}
        </span>
      </div>
      <div class="picture-controls">
        <div class="actions">
          <input
            hidden
            type="file"
            aria-label="Profile picture"
            accept="image/png,image/jpeg,image/webp"
            bind:this={picker}
            onchange={upload}
          />
          <Button type="button" disabled={loading} onclick={() => picker.click()}>
            {photo ? 'Change picture' : 'Upload picture'}
          </Button>
          {#if photo}
            <Button
              type="button"
              disabled={loading}
              onclick={() => {
                photo = '';
                saved = false;
                error = '';
              }}
            >
              Remove
            </Button>
          {/if}
        </div>
        <small>PNG, JPEG or WebP · Up to 5 MB</small>
      </div>
    </div>
    <Input
      label="Display name"
      required
      maxlength={80}
      bind:value={name}
      oninput={() => {
        saved = false;
      }}
    />
    <div class="actions">
      <Button class="primary" type="submit" disabled={loading || !name.trim() || !!fixture}>
        Save profile
      </Button>
      {#if saved}<span role="status">Profile saved.</span>{/if}
      {#if error}<span class="error" role="alert">{error}</span>{/if}
    </div>
  </Section>
</form>
{#if dev && fixture}
  <nav aria-label="Profile fixtures">
    <a href="?data=demo" data-active={fixture === 'demo'} data-sveltekit-reload>Demo data</a>
    <a href="?data=worst" data-active={fixture === 'worst'} data-sveltekit-reload>Worst case</a>
  </nav>
{/if}

<style>
  form {
    max-inline-size: 540px;
  }
  .picture {
    margin-block: 24px;
    row-gap: 12px;
  }
  .picture-controls {
    flex: 999 1 12rem;
    min-inline-size: 0;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 8px;
    flex-wrap: wrap;
    margin-block-start: 16px;
  }
  .picture .actions {
    margin: 0;
  }
  small {
    display: block;
    margin-block-start: 6px;
    color: var(--ufg3);
  }
  .avatar {
    flex: none;
    display: grid;
    place-items: center;
    inline-size: 72px;
    block-size: 72px;
    border-radius: 50%;
    overflow: hidden;
    background: var(--upill);
    font: 600 22px var(--font-ui);
  }
  img {
    inline-size: 100%;
  }
  nav {
    position: fixed;
    inset-block-end: 16px;
    inset-inline-start: 50%;
    translate: -50%;
    display: flex;
    background: var(--upill);
    border-radius: 20px;
  }
  nav a {
    padding: 6px 12px;
    color: var(--ufg);
    white-space: nowrap;
  }
  nav a[data-active='true'] {
    background: var(--usurf);
    border-radius: 20px;
  }
</style>
