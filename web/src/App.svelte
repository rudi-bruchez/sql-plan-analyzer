<script lang="ts">
  // The page shell (spec 9.1): the plan list on the left; on the right the
  // statements, the statement header, then the diagram, properties and tabs.
  import { onMount } from 'svelte';
  import { events } from './lib/api';
  import { dragSize } from './lib/resize';
  import { errorMessage, loadSettings, refreshPlans, setSetting, settings, uploadFiles } from './lib/stores';
  import Panels from './components/Panels.svelte';
  import PlanList from './components/PlanList.svelte';
  import StatementHeader from './components/StatementHeader.svelte';
  import StatementTree from './components/StatementTree.svelte';

  let dragging = $state(false);

  const sizes = $derived($settings.sizes ?? {});
  const listWidth = $derived(sizes.planList ?? 260);
  const treeHeight = $derived(sizes.statements ?? 140);

  function setSize(name: string, n: number) {
    setSetting('sizes', { ...($settings.sizes ?? {}), [name]: n });
  }

  function hasFiles(e: DragEvent): boolean {
    return [...(e.dataTransfer?.types ?? [])].includes('Files');
  }

  function over(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy';
    dragging = true;
  }

  function drop(e: DragEvent) {
    if (!hasFiles(e)) return;
    e.preventDefault();
    dragging = false;
    const files = [...(e.dataTransfer?.files ?? [])];
    if (files.length) uploadFiles(files);
  }

  onMount(() => {
    loadSettings();
    refreshPlans();
    return events(refreshPlans);
  });
</script>

<svelte:window
  ondragover={over}
  ondragleave={(e) => {
    if (e.relatedTarget === null) dragging = false;
  }}
  ondrop={drop}
/>

<div class="app" class:dragging style:grid-template-columns={`${listWidth}px 6px minmax(0, 1fr)`}>
  <aside class="list">
    <PlanList />
  </aside>
  <div
    class="splitter v"
    role="separator"
    aria-orientation="vertical"
    onpointerdown={(e) => dragSize(e, 'x', listWidth, 1, 160, (n) => setSize('planList', n))}
  ></div>
  <main style:grid-template-rows={`${treeHeight}px 6px auto 1fr`}>
    <div class="tree"><StatementTree /></div>
    <div
      class="splitter h"
      role="separator"
      aria-orientation="horizontal"
      onpointerdown={(e) => dragSize(e, 'y', treeHeight, 1, 60, (n) => setSize('statements', n))}
    ></div>
    <div class="header"><StatementHeader /></div>
    <div class="panels"><Panels /></div>
  </main>
  {#if $errorMessage}
    <div class="error" role="alert">
      <span>{$errorMessage}</span>
      <button type="button" aria-label="Dismiss" onclick={() => errorMessage.set('')}>×</button>
    </div>
  {/if}
  {#if dragging}
    <div class="drop">Drop plan files (and their .sql companions) to open them</div>
  {/if}
</div>

<style>
  :global(:root) {
    color-scheme: light dark;
    --sans: system-ui, -apple-system, 'Segoe UI', sans-serif;
    --mono: ui-monospace, 'Cascadia Mono', 'DejaVu Sans Mono', monospace;
    --bg: #ffffff;
    --fg: #1d2129;
    --panel: #f4f5f7;
    --muted: #5f6672;
    --border: #d4d7dd;
    --border-faint: #eceef1;
    --hover: #eef3fb;
    --selected: #dbe7fa;
    --accent: #2f6fd6;
    --error: #b00020;
    --warn: #a15c00;
    --sql-keyword: #1f4fb8;
    --sql-string: #a31515;
    --sql-comment: #3d7a3d;
    --sql-number: #8a4b00;
    --sql-variable: #7a3e9d;
  }
  @media (prefers-color-scheme: dark) {
    :global(:root) {
      --bg: #1b1d21;
      --fg: #e3e5e8;
      --panel: #24272c;
      --muted: #9aa1ac;
      --border: #3a3e45;
      --border-faint: #2c2f35;
      --hover: #2a3240;
      --selected: #2d3d57;
      --accent: #6ea0ff;
      --error: #ff7b8a;
      --warn: #f0b45a;
      --sql-keyword: #7fb0ff;
      --sql-string: #f09a8a;
      --sql-comment: #86b886;
      --sql-number: #e0b070;
      --sql-variable: #cf9cf0;
    }
  }
  :global(html, body) {
    margin: 0;
    height: 100%;
    background: var(--bg);
    color: var(--fg);
    font-family: var(--sans);
  }
  :global(#app) {
    height: 100%;
  }
  :global(button) {
    font: inherit;
    color: inherit;
  }
  .app {
    display: grid;
    height: 100vh;
    overflow: hidden;
    position: relative;
  }
  .list {
    background: var(--panel);
    min-width: 0;
    overflow: hidden;
  }
  main {
    display: grid;
    grid-template-columns: minmax(0, 1fr);
    min-width: 0;
    min-height: 0;
  }
  .header {
    min-width: 0;
  }
  .tree {
    min-height: 0;
    overflow: hidden;
  }
  .panels {
    min-height: 0;
  }
  .splitter {
    background: var(--border);
  }
  .splitter.v {
    cursor: col-resize;
  }
  .splitter.h {
    cursor: row-resize;
  }
  .splitter:hover {
    background: var(--accent);
  }
  .error {
    position: absolute;
    left: 50%;
    bottom: 1rem;
    transform: translateX(-50%);
    max-width: 70%;
    display: flex;
    gap: 0.75rem;
    align-items: flex-start;
    padding: 0.5rem 0.75rem;
    background: var(--panel);
    border: 1px solid var(--error);
    color: var(--error);
    border-radius: 4px;
    white-space: pre-wrap;
    font-size: 0.85rem;
  }
  .error button {
    background: none;
    border: none;
    cursor: pointer;
  }
  .drop {
    position: absolute;
    inset: 0;
    display: flex;
    align-items: center;
    justify-content: center;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    border: 3px dashed var(--accent);
    font-size: 1.2rem;
    pointer-events: none;
  }
</style>
