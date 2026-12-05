<script lang="ts">
  // The query text window (spec 9.8), opened in its own browser tab so it
  // can sit on a second screen: the batch text of a plan, each statement
  // marked and linked to its plan in the main window, the statement
  // selected there highlighted here (BroadcastChannel spa-selection). It
  // follows the main window to another plan.
  import { onMount } from 'svelte';
  import BatchText from '../components/BatchText.svelte';
  import { api, apiText, download, token } from '../lib/api';
  import { CHANNEL, readMessage, windowAction, type SelectionMessage } from '../lib/channel';
  import { copyText } from '../lib/grid';
  import type { PlanSummary } from '../lib/types';

  // Read once, before anything else: token() removes t from the address
  // and keeps it for a reload of this window.
  token();
  let planId = $state<string | null>(new URL(location.href).searchParams.get('plan'));
  let summary = $state<PlanSummary | null>(null);
  let text = $state<string | null>(null);
  let selected = $state<number | null>(null);
  // The main page's planVersion the text was loaded under; null until the
  // first selection message.
  let version: number | null = null;
  let error = $state('');
  let copied = $state('');
  let channel: BroadcastChannel | null = null;
  let request = 0;

  async function load(id: string) {
    const req = ++request;
    error = '';
    try {
      const path = `/api/v1/plans/${encodeURIComponent(id)}`;
      const [s, t] = await Promise.all([api<PlanSummary>(path), apiText(path + '/text')]);
      if (req !== request) return;
      summary = s;
      text = t;
      document.title = `${s.name}: query text`;
    } catch (e) {
      if (req !== request) return;
      summary = null;
      text = null;
      error = e instanceof Error ? e.message : String(e);
    }
  }

  function post(m: SelectionMessage) {
    channel?.postMessage(m);
  }

  function pick(n: number) {
    selected = n;
    if (planId !== null) post({ type: 'open', plan: planId, statement: n });
  }

  async function copy() {
    copied = text !== null && (await copyText(text)) ? 'Text copied' : 'Copy refused by the browser';
    setTimeout(() => (copied = ''), 1500);
  }

  function save() {
    if (!summary) return;
    download(`/api/v1/plans/${encodeURIComponent(summary.id)}/text`, summary.name.replace(/\.[^.]*$/, '') + '.sql').catch(
      (e) => (error = e instanceof Error ? e.message : String(e)),
    );
  }

  onMount(() => {
    if (planId === null) {
      error = 'No plan given: open this window from the Text tab.';
    } else {
      load(planId);
    }
    if (typeof BroadcastChannel === 'undefined') return;
    channel = new BroadcastChannel(CHANNEL);
    channel.onmessage = (e: MessageEvent) => {
      const m = readMessage(e.data);
      if (m?.type !== 'selection' || m.plan === null) return;
      const action = windowAction({ plan: planId, version }, m);
      if (action === 'ignore') return;
      version = m.version;
      selected = m.statement;
      if (action === 'load') {
        planId = m.plan;
        load(m.plan);
      }
    };
    post({ type: 'hello' });
    return () => channel?.close();
  });
</script>

<div class="window">
  <header>
    <span class="title">{summary ? summary.name : 'Query text'}</span>
    <button type="button" onclick={copy} disabled={text === null}>Copy</button>
    <button type="button" onclick={save} disabled={!summary}>Download .sql</button>
    {#if copied}<span class="note" role="status">{copied}</span>{/if}
    <span class="note">Click a statement to open its plan in the main window.</span>
  </header>
  {#if error}
    <div class="error" role="alert">{error}</div>
  {/if}
  {#if summary && text !== null}
    <main><BatchText {text} {summary} {selected} onpick={pick} /></main>
  {:else if !error}
    <div class="note">Loading the text.</div>
  {/if}
</div>

<style>
  .window {
    display: flex;
    flex-direction: column;
    height: 100vh;
  }
  header {
    display: flex;
    align-items: center;
    gap: 0.5rem;
    padding: 0.3rem 0.6rem;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
    font-size: 0.85rem;
  }
  .title {
    font-weight: 600;
  }
  main {
    flex: 1;
    overflow: auto;
    padding: 0.5rem 0.6rem;
  }
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
  .error {
    color: var(--error);
    padding: 0.5rem 0.6rem;
  }
</style>
