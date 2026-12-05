<script lang="ts">
  // The Text tab (spec 9.7): the full batch text, syntax colored, the
  // selected statement highlighted; copy, download as .sql, and a button
  // that opens it in its own window (spec 9.8). The text is the server's
  // (GET /api/v1/plans/{id}/text): the companion file when there is one.
  import BatchText from '../components/BatchText.svelte';
  import { apiText, download, openTextWindow } from '../lib/api';
  import { copyText } from '../lib/grid';
  import {
    currentPlanId,
    currentStatementIndex,
    errorMessage,
    message,
    openStatement,
    planVersion,
    summary,
  } from '../lib/stores';

  let text = $state<string | null>(null);
  let copied = $state('');
  let request = 0;
  let fetchedFor = '';

  // Fetched again for another plan, or after its file was reloaded; not
  // when the same plan is opened again.
  $effect(() => {
    const id = $currentPlanId;
    const key = `${id}:${$planVersion}`;
    if (key === fetchedFor) return;
    fetchedFor = key;
    const req = ++request;
    text = null;
    if (id === null) return;
    apiText(`/api/v1/plans/${encodeURIComponent(id)}/text`)
      .then((t) => {
        if (req === request) text = t;
      })
      .catch((e) => {
        if (req === request) errorMessage.set(message(e));
      });
  });

  async function copy() {
    copied = text !== null && (await copyText(text)) ? 'Text copied' : 'Copy refused by the browser';
    setTimeout(() => (copied = ''), 1500);
  }

  function save() {
    const s = $summary;
    if (!s) return;
    download(`/api/v1/plans/${encodeURIComponent(s.id)}/text`, s.name.replace(/\.[^.]*$/, '') + '.sql').catch((e) =>
      errorMessage.set(message(e)),
    );
  }
</script>

<div class="text">
  {#if !$summary || $currentPlanId === null}
    <div class="note">No plan selected.</div>
  {:else}
    <div class="tools">
      <button type="button" onclick={copy} disabled={text === null}>Copy</button>
      <button type="button" onclick={save}>Download .sql</button>
      <button type="button" onclick={() => openTextWindow($currentPlanId!)} title="Open the text in a new browser tab, to keep it beside the plan"
        >Open in a window</button
      >
      {#if copied}<span class="note" role="status">{copied}</span>{/if}
    </div>
    {#if text === null}
      <div class="note">Loading the text.</div>
    {:else}
      <BatchText {text} summary={$summary} selected={$currentStatementIndex} onpick={(n) => openStatement(n)} />
    {/if}
  {/if}
</div>

<style>
  .text {
    display: flex;
    flex-direction: column;
    gap: 0.3rem;
    font-size: 0.8rem;
  }
  .tools {
    display: flex;
    gap: 0.4rem;
    align-items: center;
  }
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
</style>
