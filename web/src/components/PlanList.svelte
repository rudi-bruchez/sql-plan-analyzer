<script lang="ts">
  // The plan list (spec 9.2): one entry per file, grouped by folder, with
  // engine, plan type in words, statement count and total duration.
  import { ms, planTypeWords } from '../lib/format';
  import { currentPlanId, openPlan, plans, removePlan, uploadFiles } from '../lib/stores';
  import type { PlanItem } from '../lib/types';
  import About from './About.svelte';

  let input: HTMLInputElement | undefined = $state();

  const groups = $derived.by(() => {
    const m = new Map<string, PlanItem[]>();
    for (const p of $plans) {
      const g = m.get(p.folder) ?? [];
      g.push(p);
      m.set(p.folder, g);
    }
    return [...m.entries()];
  });

  function folderLabel(folder: string): string {
    if (!folder) return '';
    const parts = folder.split(/[\\/]/).filter(Boolean);
    return (parts[parts.length - 1] ?? folder) + '/';
  }

  function status(p: PlanItem): string {
    if (p.missing) return 'file missing';
    if (p.notLoaded) return 'not loaded (over the 128 MiB cap)';
    if (p.err) return p.err;
    return '';
  }

  function details(p: PlanItem): string {
    if (!p.planType) return '';
    const parts = [p.engine === 'postgres' ? 'PostgreSQL' : 'SQL Server', planTypeWords(p.planType)];
    parts.push(`${p.statementCount} statement${p.statementCount === 1 ? '' : 's'}`);
    if (p.elapsedMs !== null) parts.push(ms(p.elapsedMs));
    return parts.join(', ');
  }

  // Every entry opens on click: a broken or not loaded plan answers 409
  // and the server's message is shown.
  function choose(p: PlanItem) {
    openPlan(p);
  }

  function picked(e: Event) {
    const el = e.currentTarget as HTMLInputElement;
    const files = el.files ? [...el.files] : [];
    el.value = '';
    if (files.length) uploadFiles(files);
  }
</script>

<nav class="plans" aria-label="Plans">
  <h2>Plans</h2>
  {#if $plans.length === 0}
    <p class="empty">No plan open. Drop .sqlplan files here or use Open.</p>
  {/if}
  {#each groups as [folder, items] (folder)}
    <section class="group">
      {#if folder}
        <h3 title={folder}>{folderLabel(folder)}</h3>
      {/if}
      <ul>
        {#each items as p (p.id)}
          <li class:current={p.id === $currentPlanId} class:broken={status(p) !== ''}>
            <button
              class="entry"
              type="button"
              title={p.path}
              onclick={() => choose(p)}
            >
              <span class="name">
                {p.name}
                {#if p.changed}<span class="changed" title="Changed on disk: click to reload">*</span>{/if}
              </span>
              {#if details(p)}<span class="details">{details(p)}</span>{/if}
              {#if status(p)}<span class="status">{status(p)}</span>{/if}
            </button>
            <button
              class="remove"
              type="button"
              title="Remove from the list (the file stays on disk)"
              aria-label={`Remove ${p.name}`}
              onclick={() => removePlan(p.id)}>×</button
            >
          </li>
        {/each}
      </ul>
    </section>
  {/each}
  <div class="open">
    <button type="button" onclick={() => input?.click()}>Open</button>
    <input bind:this={input} class="hidden" type="file" multiple onchange={picked} />
    <About />
  </div>
</nav>

<style>
  .plans {
    display: flex;
    flex-direction: column;
    height: 100%;
    overflow: auto;
    padding: 0.5rem;
    box-sizing: border-box;
  }
  h2 {
    font-size: 0.9rem;
    margin: 0 0 0.5rem;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    color: var(--muted);
  }
  h3 {
    font-size: 0.85rem;
    margin: 0.5rem 0 0.25rem;
    color: var(--muted);
    font-weight: 600;
  }
  ul {
    list-style: none;
    margin: 0;
    padding: 0;
  }
  li {
    display: flex;
    align-items: flex-start;
    border-radius: 4px;
  }
  li.current {
    background: var(--selected);
  }
  .entry {
    flex: 1;
    min-width: 0;
    text-align: left;
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    padding: 0.3rem 0.4rem;
    cursor: pointer;
    display: flex;
    flex-direction: column;
  }
  .name {
    font-weight: 600;
    overflow-wrap: anywhere;
  }
  .changed {
    color: var(--accent);
    margin-left: 0.25rem;
  }
  .details {
    font-size: 0.8rem;
    color: var(--muted);
  }
  .status {
    font-size: 0.8rem;
    color: var(--error);
    overflow-wrap: anywhere;
  }
  .remove {
    background: none;
    border: none;
    color: var(--muted);
    cursor: pointer;
    font-size: 1rem;
    padding: 0.2rem 0.4rem;
  }
  .remove:hover {
    color: var(--error);
  }
  .empty {
    font-size: 0.85rem;
    color: var(--muted);
  }
  .open {
    margin-top: auto;
    padding-top: 0.5rem;
  }
  .hidden {
    display: none;
  }
</style>
