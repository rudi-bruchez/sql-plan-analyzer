<script lang="ts">
  // The properties of one operator (spec 9.5): summary, warnings and
  // findings, then foldable groups. Values come from the API as they are;
  // lib/properties.ts groups them and maps the server's decisions to the
  // highlighted rows. A pinned panel stays on its node while another is
  // selected, so two panels side by side compare two nodes.
  import { barPercent, copyText } from '../lib/grid';
  import { filterGroups, groupProperties, groupText, highlight, panelText, propText, type Prop } from '../lib/properties';
  import { tokenize } from '../lib/sqlHighlight';
  import { activeTab, pinnedNodeIds, selectedExpression, selectedNodeId, settings, statement } from '../lib/stores';
  import { count, ms } from '../lib/format';
  import { DEFAULT_COST_BASIS, type CostBasis } from '../lib/topops';

  interface Props {
    nodeId: number;
    pinned?: boolean;
  }

  let { nodeId, pinned = false }: Props = $props();

  let filter = $state('');
  let hideDefaults = $state(false);
  let rawShown = $state<Record<string, boolean>>({});
  let folded = $state<Record<string, boolean>>({});
  let copied = $state('');

  const resp = $derived($statement);
  const st = $derived(resp?.statement ?? null);
  const node = $derived(st ? (st.nodes.find((n) => n.id === nodeId) ?? null) : null);
  const basis = $derived((($settings.costBasis as CostBasis | undefined) ?? DEFAULT_COST_BASIS) as CostBasis);
  const groups = $derived(node && st ? groupProperties(node, st, basis) : []);
  const shown = $derived(
    // The Summary stays whole: spec 9.5 makes it always visible.
    filterGroups(groups, filter).map((g) => ({ ...g, rows: hideDefaults && g.name !== 'Summary' ? g.rows.filter((r) => !r.muted) : g.rows })),
  );
  const marks = $derived(
    node && resp && st
      ? highlight(
          node,
          {
            underestimatedNodeIds: resp.underestimatedNodeIds,
            overestimatedNodeIds: resp.overestimatedNodeIds,
            spillNodeIds: resp.spillNodeIds,
          },
          st.findings,
        )
      : new Set<string>(),
  );

  async function copy(text: string, what: string) {
    copied = (await copyText(text)) ? `${what} copied` : 'Copy refused by the browser';
    setTimeout(() => (copied = ''), 1500);
  }

  function togglePin() {
    pinnedNodeIds.update((ids) => (ids.includes(nodeId) ? ids.filter((i) => i !== nodeId) : [...ids, nodeId]));
  }

  function openExpression(name: string) {
    selectedExpression.set(name);
    activeTab.set('Expressions');
  }

  function rowKey(group: string, i: number) {
    return `${group}/${i}`;
  }

  function valueOf(p: Prop): string {
    return p.value ?? `${p.estimated ?? ''} / ${p.actual ?? ''}`;
  }
</script>

{#if node}
  <div class="props" class:pinned>
    <div class="head">
      <span class="name" title={node.logicalOp}>{node.physicalOp} <span class="id">node {node.id}</span></span>
      <button type="button" onclick={togglePin} title={pinned ? 'Unpin this panel' : 'Keep this panel on this node to compare it with another'}>
        {$pinnedNodeIds.includes(nodeId) ? 'Unpin' : 'Pin'}
      </button>
      <button type="button" onclick={() => copy(panelText(node, shown), 'Panel')} title="Copy the whole panel as text">Copy all</button>
    </div>
    <div class="tools">
      <input type="search" placeholder="Find a property" bind:value={filter} aria-label="Find a property by name or value" />
      <label title="Hide false flags, zero counters and empty values"><input type="checkbox" bind:checked={hideDefaults} /> Hide defaults</label>
      {#if copied}<span class="copied">{copied}</span>{/if}
    </div>
    <div class="groups">
      {#each shown as g (g.name)}
        {#if g.rows.length || g.threads?.length}
          <section class="group" class:summary={g.name === 'Summary'} class:alerts={g.name === 'Warnings and findings'}>
            <div class="ghead">
              {#if g.name === 'Summary'}
                <span class="fold">{g.name}</span>
              {:else}
                <button type="button" class="fold" onclick={() => (folded[g.name] = !folded[g.name])} aria-expanded={!folded[g.name]}>
                  {folded[g.name] ? '▸' : '▾'} {g.name}
                </button>
              {/if}
              <button type="button" class="small" onclick={() => copy(groupText(g), g.name)} title="Copy this group as text">Copy</button>
            </div>
            {#if g.name === 'Summary' || !folded[g.name]}
              {#each g.rows as p, i (rowKey(g.name, i))}
                {#if p.estimated !== undefined && i === g.rows.findIndex((r) => r.estimated !== undefined)}
                  <div class="row colhead"><span></span><span>Estimated</span><span>Actual</span><span></span></div>
                {/if}
                <div
                  class="row"
                  class:pair={p.estimated !== undefined}
                  class:muted={p.muted}
                  class:hot={marks.has(p.label)}
                  class:warning={p.severity === 'warning'}
                  class:critical={p.severity === 'critical'}
                  class:info={p.severity === 'info'}
                >
                  <span class="label" title={p.names.join(', ')}>
                    {p.label}{#if p.note}<span class="note">{` (${p.note})`}</span>{/if}
                  </span>
                  {#if p.estimated !== undefined}
                    <span class="val num">{p.estimated}</span>
                    <span class="val num">{p.actual}</span>
                  {:else}
                    <span class="val">
                      {#if p.sql && !rawShown[rowKey(g.name, i)]}
                        <code class="sql">{#each tokenize(p.value ?? '') as t, k (k)}<span class={t.kind}>{t.text}</span>{/each}</code>
                      {:else if p.sql}
                        <code class="sql raw">{p.raw ?? p.value}</code>
                      {:else if p.expr}
                        <button type="button" class="link" title={p.exprText} onclick={() => openExpression(p.expr!)}>{p.value}</button>
                      {:else}
                        {p.value}
                      {/if}
                      {#if p.expr && p.sql}
                        <button type="button" class="link small" title={p.exprText} onclick={() => openExpression(p.expr!)}>in Expressions</button>
                      {/if}
                      {#if p.nodeLink !== undefined}
                        <button type="button" class="link small" title="Select the operator that defines it" onclick={() => selectedNodeId.set(p.nodeLink!)}>from node {p.nodeLink}</button>
                      {/if}
                      {#if p.raw && p.raw !== p.value}
                        <button type="button" class="small" onclick={() => (rawShown[rowKey(g.name, i)] = !rawShown[rowKey(g.name, i)])}>
                          {rawShown[rowKey(g.name, i)] ? 'formatted' : 'raw'}
                        </button>
                      {/if}
                    </span>
                  {/if}
                  <button type="button" class="copy small" onclick={() => copy(p.value !== undefined ? valueOf(p) : propText(p), 'Value')} title="Copy the value">⧉</button>
                </div>
              {/each}
              {#if g.threads?.length}
                {@const maxRows = Math.max(...g.threads.map((t) => t.rows ?? 0))}
                {@const maxElapsed = Math.max(...g.threads.map((t) => t.elapsedMs ?? 0))}
                <table class="threads" class:hot={marks.has('Per-thread counters')}>
                  <thead><tr><th>Thread</th><th>Rows</th><th>Elapsed</th><th>CPU</th><th>Reads</th></tr></thead>
                  <tbody>
                    {#each g.threads as t, k (k)}
                      <tr class:busiest={t.busiest} class:coordinator={t.coordinator}>
                        <td>{t.thread}{#if t.coordinator}<span class="tag">coordinator</span>{/if}{#if t.busiest}<span class="tag busy">busiest</span>{/if}</td>
                        <td class="num"><span class="bar" style:width={barPercent(false, t.rows, maxRows) + '%'}></span><span class="n">{count(t.rows)}</span></td>
                        <td class="num"><span class="bar" style:width={barPercent(false, t.elapsedMs, maxElapsed) + '%'}></span><span class="n">{ms(t.elapsedMs)}</span></td>
                        <td class="num">{ms(t.cpuMs)}</td>
                        <td class="num">{count(t.logicalReads)}</td>
                      </tr>
                    {/each}
                  </tbody>
                </table>
              {/if}
            {/if}
          </section>
        {/if}
      {/each}
    </div>
  </div>
{/if}

<style>
  .props {
    display: flex;
    flex-direction: column;
    min-height: 0;
    min-width: 0;
    flex: 1;
    font-size: 0.78rem;
  }
  .props.pinned {
    border-left: 2px solid var(--accent);
  }
  .head,
  .tools {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.2rem 0.4rem;
    flex-wrap: wrap;
  }
  .name {
    font-weight: 600;
    margin-right: auto;
  }
  .id,
  .note,
  .copied {
    color: var(--muted);
    font-weight: normal;
  }
  .tools input[type='search'] {
    flex: 1;
    min-width: 6rem;
    font: inherit;
  }
  .groups {
    flex: 1;
    overflow: auto;
    padding: 0 0.4rem 0.4rem;
  }
  .group {
    border-top: 1px solid var(--border-faint);
    padding: 0.15rem 0;
  }
  .ghead {
    display: flex;
    align-items: center;
  }
  .fold {
    background: none;
    border: none;
    color: inherit;
    font: inherit;
    font-weight: 600;
    cursor: pointer;
    padding: 0.1rem 0;
    margin-right: auto;
  }
  .row {
    display: grid;
    grid-template-columns: minmax(8rem, 40%) minmax(0, 1fr) auto;
    gap: 0.4rem;
    padding: 0.05rem 0.2rem;
    align-items: baseline;
  }
  .row.pair,
  .row.colhead {
    grid-template-columns: minmax(8rem, 40%) minmax(0, 1fr) minmax(0, 1fr) auto;
  }
  .colhead {
    color: var(--muted);
    font-size: 0.7rem;
  }
  .colhead span:nth-child(n + 2) {
    text-align: right;
  }
  .summary .row .val {
    font-size: 0.9rem;
  }
  .label {
    color: var(--muted);
    overflow-wrap: anywhere;
  }
  .val {
    overflow-wrap: anywhere;
  }
  .num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  .muted .val,
  .muted .label {
    opacity: 0.55;
  }
  .hot {
    background: color-mix(in srgb, var(--warn) 18%, transparent);
  }
  .hot .label {
    color: var(--fg);
    font-weight: 600;
  }
  .warning .label,
  .critical .label {
    color: var(--warn);
    font-weight: 600;
  }
  .critical .label {
    color: var(--error);
  }
  .info .label {
    color: var(--accent);
  }
  .sql {
    font-family: var(--mono);
    white-space: pre-wrap;
  }
  .sql .keyword {
    color: var(--sql-keyword);
  }
  .sql .string {
    color: var(--sql-string);
  }
  .sql .number {
    color: var(--sql-number);
  }
  .sql .param {
    color: var(--sql-variable);
  }
  .sql .comment {
    color: var(--sql-comment);
  }
  .sql .function {
    font-weight: 600;
  }
  button.small {
    font-size: 0.68rem;
    padding: 0 0.25rem;
  }
  .copy {
    background: none;
    border: none;
    color: var(--muted);
    cursor: pointer;
  }
  .link {
    background: none;
    border: none;
    color: var(--accent);
    text-decoration: underline;
    cursor: pointer;
    padding: 0;
    font: inherit;
  }
  .threads {
    border-collapse: collapse;
    width: 100%;
    margin-top: 0.2rem;
  }
  .threads th {
    text-align: left;
    color: var(--muted);
    font-weight: normal;
  }
  .threads td {
    padding: 0.05rem 0.3rem;
    border-bottom: 1px solid var(--border-faint);
    position: relative;
  }
  .threads td.num {
    min-width: 5rem;
  }
  .bar {
    position: absolute;
    left: 0;
    top: 15%;
    height: 70%;
    background: color-mix(in srgb, var(--accent) 22%, transparent);
  }
  .n {
    position: relative;
  }
  .tag {
    margin-left: 0.3rem;
    font-size: 0.66rem;
    color: var(--muted);
  }
  .tag.busy {
    color: var(--warn);
    font-weight: 600;
  }
  tr.busiest td {
    background: color-mix(in srgb, var(--warn) 14%, transparent);
  }
</style>
