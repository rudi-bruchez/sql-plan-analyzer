<script lang="ts">
  // The Overview tab (spec 9.6): the selected statement as a whole, or the
  // whole batch when the root of the statements tree is selected. Groups and
  // values come from lib/overview.ts, which only arranges what the server
  // sent; a row about an operator selects it, a missing index row opens its
  // tab, a statement row of the batch opens that statement.
  import { onDestroy } from 'svelte';
  import { groupText, type Prop } from '../lib/properties';
  import { batchOverview, overviewGroups } from '../lib/overview';
  import { copyText } from '../lib/grid';
  import { activeTab, batchSelected, openStatement, selectedNodeId, statement, summary } from '../lib/stores';

  let folded = $state<Record<string, boolean>>({});
  let copied = $state('');
  let copyTimer: ReturnType<typeof setTimeout> | undefined;
  onDestroy(() => clearTimeout(copyTimer));

  const st = $derived($statement?.statement ?? null);
  const batch = $derived($batchSelected && $summary !== null && $summary.statements.length > 1);
  const groups = $derived(batch && $summary ? batchOverview($summary) : st ? overviewGroups(st) : []);

  async function copy(text: string, what: string) {
    copied = (await copyText(text)) ? `${what} copied` : 'Copy refused by the browser';
    clearTimeout(copyTimer);
    copyTimer = setTimeout(() => (copied = ''), 1500);
  }

  function valueOf(p: Prop): string {
    return p.value ?? `compiled ${p.estimated ?? ''}, runtime ${p.actual ?? ''}`;
  }
</script>

<div class="overview">
  {#if groups.length === 0}
    <div class="note">No statement selected.</div>
  {:else}
    <div class="head">
      <span class="title">{batch ? `Whole batch, ${$summary?.statements.length} statements` : st ? `Statement ${st.index + 1}` : ''}</span>
      {#if copied}<span class="note">{copied}</span>{/if}
    </div>
    {#each groups as g (g.name)}
      <section class="group">
        <div class="ghead">
          <button type="button" class="fold" onclick={() => (folded[g.name] = !folded[g.name])} aria-expanded={!folded[g.name]}>
            {folded[g.name] ? '▸' : '▾'} {g.name}
          </button>
          <button type="button" class="small" onclick={() => copy(groupText(g), g.name)} title="Copy this group as text">Copy</button>
        </div>
        {#if !folded[g.name]}
          {#each g.rows as p, i (i)}
            <div
              class="row"
              class:muted={p.muted}
              class:warning={p.severity === 'warning'}
              class:critical={p.severity === 'critical'}
              class:info={p.severity === 'info'}
            >
              <span class="label" title={p.names.join(', ')}>
                {p.label}{#if p.note}<span class="rownote">{` (${p.note})`}</span>{/if}
              </span>
              <span class="val">
                {#if p.bar !== undefined}<span class="bar"><span class="fill" style:width={Math.max(0, Math.min(1, p.bar)) * 100 + '%'}></span></span>{/if}
                {#if p.estimated !== undefined}
                  compiled <code>{p.estimated}</code>, runtime <code>{p.actual}</code>
                {:else if p.sql}
                  <code>{p.value}</code>
                {:else}
                  {p.value}
                {/if}
                {#if p.nodeLink !== undefined}
                  <button type="button" class="link small" title="Select this operator" onclick={() => selectedNodeId.set(p.nodeLink!)}>node {p.nodeLink}</button>
                {/if}
                {#if p.tab}
                  <button type="button" class="link small" onclick={() => activeTab.set(p.tab!)}>open {p.tab}</button>
                {/if}
                {#if p.statement !== undefined}
                  <button type="button" class="link small" onclick={() => openStatement(p.statement!)}>open</button>
                {/if}
              </span>
              <button type="button" class="copy small" onclick={() => copy(valueOf(p), 'Value')} title="Copy the value">⧉</button>
            </div>
          {/each}
        {/if}
      </section>
    {/each}
  {/if}
</div>

<style>
  .overview {
    font-size: 0.8rem;
  }
  .head {
    display: flex;
    gap: 0.6rem;
    align-items: center;
    margin-bottom: 0.3rem;
  }
  .title {
    font-weight: 600;
  }
  .note,
  .rownote {
    color: var(--muted);
    font-size: 0.75rem;
  }
  .group {
    margin-bottom: 0.4rem;
  }
  .ghead {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    border-bottom: 1px solid var(--border);
  }
  .fold {
    background: none;
    border: none;
    font-weight: 600;
    cursor: pointer;
    padding: 0.15rem 0;
  }
  .row {
    display: grid;
    grid-template-columns: minmax(10rem, 22rem) minmax(0, 1fr) auto;
    gap: 0.6rem;
    padding: 0.1rem 0.3rem;
    border-bottom: 1px solid var(--border-faint);
    align-items: baseline;
  }
  .row.muted {
    color: var(--muted);
  }
  .row.warning {
    border-left: 3px solid var(--warn);
  }
  .row.critical {
    border-left: 3px solid var(--error);
  }
  .row.info {
    border-left: 3px solid var(--accent);
  }
  .label {
    overflow-wrap: anywhere;
  }
  .val {
    overflow-wrap: anywhere;
    font-variant-numeric: tabular-nums;
  }
  .bar {
    display: inline-block;
    width: 6rem;
    height: 0.55rem;
    margin-right: 0.4rem;
    background: var(--border-faint);
    vertical-align: middle;
  }
  .fill {
    display: block;
    height: 100%;
    background: var(--accent);
  }
  code {
    font-family: var(--mono);
  }
  .small {
    font-size: 0.7rem;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    cursor: pointer;
    text-decoration: underline;
    padding: 0 0.2rem;
  }
  .copy {
    background: none;
    border: none;
    cursor: pointer;
    color: var(--muted);
  }
</style>
