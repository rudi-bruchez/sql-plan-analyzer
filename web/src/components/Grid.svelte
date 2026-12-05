<script lang="ts" generics="R extends GridRow">
  // A grid of every tabular tab (spec 9.7): sortable on every
  // column (click the header, again to reverse), a filter per column (text,
  // or a comparison such as ">100"), a column chooser over every attribute,
  // copy of the active cell, the selected row or the whole grid as
  // tab-separated text (buttons, or Ctrl+C for the active cell). Selecting a
  // row selects its node everywhere. Numbers are right-aligned, grouped and
  // with units; a bar in each numeric cell shows the value against the
  // largest one of the column.
  import { untrack } from 'svelte';
  import { bytes, count, ms, num, share } from '../lib/format';
  import { factor } from '../lib/diagram';
  import {
    barPercent,
    cellText,
    copyText,
    filterProblem,
    toTSV,
    type Dir,
    type GridColumn,
    type GridRow,
  } from '../lib/grid';
  import { selectedNodeId, setSetting, settings } from '../lib/stores';

  type Column = GridColumn<R>;
  import ColumnChooser from './ColumnChooser.svelte';

  interface Props {
    /** The key of the visible columns in the settings. */
    name: string;
    rows: R[];
    columns: Column[];
    defaultColumns: string[];
    sortKey: string | null;
    dir: Dir;
    filters: Record<string, string>;
    onsort: (key: string, dir: Dir) => void;
    onfilter: (filters: Record<string, string>) => void;
    onselect: (row: R) => void;
    /** Plan Tree: indent the operator cell and show a fold toggle. */
    tree?: boolean;
    collapsed?: Set<number>;
    ontoggle?: (id: number) => void;
    rowClass?: (row: R) => string;
    /** The selected row's key, when it differs from the selected node (wait and segment rows). */
    selectedKey?: string | null;
  }

  let {
    name,
    rows,
    columns,
    defaultColumns,
    sortKey,
    dir,
    filters,
    onsort,
    onfilter,
    onselect,
    tree = false,
    collapsed = new Set<number>(),
    ontoggle,
    rowClass = () => '',
    selectedKey = null,
  }: Props = $props();

  const visibleKeys = $derived(($settings.columns ?? {})[name] ?? defaultColumns);
  const shown = $derived(
    visibleKeys.map((k) => columns.find((c) => c.key === k)).filter((c): c is Column => !!c),
  );

  function setVisible(keys: string[]) {
    setSetting('columns', { ...($settings.columns ?? {}), [name]: keys });
  }

  const NUMERIC = new Set(['ms', 'count', 'bytes', 'share', 'factor', 'cost', 'number']);

  // The largest value of each numeric column among the rows shown, for the
  // bars; the error factor is compared by its distance from 1 either way.
  function magnitude(c: Column, v: unknown): number | null {
    if (typeof v !== 'number' || !Number.isFinite(v)) return null;
    if (c.format === 'factor') return v > 0 ? Math.max(v, 1 / v) : null;
    return Math.abs(v);
  }
  const maxima = $derived(
    new Map(
      shown
        .filter((c) => NUMERIC.has(c.format))
        .map((c) => [c.key, Math.max(0, ...rows.map((r) => magnitude(c, r[c.key]) ?? 0))]),
    ),
  );

  // A share column's bar is the share itself; another column's is its
  // magnitude over the column's largest.
  function bar(c: Column, v: unknown): number {
    if (c.format === 'share') return barPercent(true, typeof v === 'number' ? v : null, 0);
    return barPercent(false, magnitude(c, v), maxima.get(c.key) ?? 0);
  }

  const problems = $derived(
    shown
      .map((c) => [c.label, filterProblem(filters[c.key] ?? '')] as const)
      .filter(([, p]) => p !== null)
      .map(([l, p]) => `${l}: ${p}`),
  );

  function show(c: Column, v: unknown): string {
    if (v === null || v === undefined) return c.format === 'text' || c.format === 'flag' || c.format === 'id' ? '' : 'n/a';
    switch (c.format) {
      case 'ms':
        return ms(v as number);
      case 'count':
        return count(v as number);
      case 'bytes':
        return bytes(v as number);
      case 'share':
        return share(v as number);
      case 'factor':
        return factor(v as number);
      case 'cost':
      case 'number':
        return num(v as number);
      case 'flag':
        return v ? 'yes' : '';
      default:
        return String(v);
    }
  }

  function header(c: Column) {
    const d: Dir = sortKey === c.key ? (dir === 'desc' ? 'asc' : 'desc') : c.format === 'text' || c.format === 'id' ? 'asc' : 'desc';
    onsort(c.key, d);
  }

  // Rows without a kind (the other tabs) follow the selected node too.
  function selected(r: R): boolean {
    if (selectedKey !== null) return r.key === selectedKey;
    const follows = r.kind === undefined || r.kind === 'operator' || r.kind === 'segment';
    return r.nodeId !== null && r.nodeId === $selectedNodeId && follows;
  }

  // The active cell, for "Copy cell" and Ctrl+C.
  let active = $state<{ key: string; col: string } | null>(null);
  let copied = $state('');

  async function copy(text: string, what: string) {
    copied = (await copyText(text)) ? `${what} copied` : 'Copy refused by the browser';
    setTimeout(() => (copied = ''), 1500);
  }

  function copyCell() {
    const r = rows.find((x) => x.key === active?.key);
    const c = shown.find((x) => x.key === active?.col);
    if (r && c) copy(cellText(r[c.key]), 'Cell');
  }

  function copyRow() {
    const r = rows.find((x) => selected(x)) ?? rows.find((x) => x.key === active?.key);
    if (r) copy(toTSV([r], shown.map((c) => c.key)), 'Row');
  }

  function copyGrid() {
    const head = shown.map((c) => cellText(c.label)).join('\t');
    copy(head + '\n' + toTSV(rows, shown.map((c) => c.key)), 'Grid');
  }

  function keydown(e: KeyboardEvent) {
    if ((e.ctrlKey || e.metaKey) && e.key === 'c' && active && !window.getSelection()?.toString()) {
      e.preventDefault();
      copyCell();
    }
  }

  function click(r: R, c: Column) {
    active = { key: r.key, col: c.key };
    onselect(r);
  }

  // A node selected elsewhere (the diagram) scrolls its row into view.
  let body: HTMLTableSectionElement | undefined = $state();
  $effect(() => {
    void $selectedNodeId;
    void selectedKey;
    untrack(() => {
      queueMicrotask(() => body?.querySelector('tr.selected')?.scrollIntoView({ block: 'nearest' }));
    });
  });
</script>

<div class="grid">
  <div class="tools">
    <span class="count">{rows.length} {rows.length === 1 ? 'row' : 'rows'}</span>
    <ColumnChooser {columns} visible={visibleKeys} defaults={defaultColumns} onchange={setVisible} />
    <button type="button" onclick={copyCell} disabled={!active} title="Copy the active cell (Ctrl+C)">Copy cell</button>
    <button type="button" onclick={copyRow} title="Copy the selected row as tab-separated text">Copy row</button>
    <button type="button" onclick={copyGrid} title="Copy the whole grid, with its header, as tab-separated text">Copy grid</button>
    {#if copied}<span class="copied" role="status">{copied}</span>{/if}
  </div>
  {#each problems as p, i (i)}
    <div class="hint" role="status">Filter {p}.</div>
  {/each}
  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div class="scroll" tabindex="0" role="region" aria-label="Grid" onkeydown={keydown}>
    <table>
      <thead>
        <tr>
          {#each shown as c (c.key)}
            <th
              class:num={NUMERIC.has(c.format)}
              title={c.title ?? (c.estimate ? 'Estimate, not a measurement' : '')}
              aria-sort={sortKey === c.key ? (dir === 'asc' ? 'ascending' : 'descending') : 'none'}
            >
              <button type="button" class="sort" onclick={() => header(c)}>
                {c.label}{#if sortKey === c.key}<span class="arrow">{dir === 'asc' ? ' ▲' : ' ▼'}</span>{/if}
              </button>
            </th>
          {/each}
        </tr>
        <tr class="filters">
          {#each shown as c (c.key)}
            <th>
              <input
                type="search"
                aria-label="Filter {c.label}"
                placeholder="filter"
                title={NUMERIC.has(c.format) ? 'Text, or a comparison: >100, <=5, =0' : 'Text contained, any case'}
                class:bad={filterProblem(filters[c.key] ?? '') !== null}
                value={filters[c.key] ?? ''}
                oninput={(e) => onfilter({ ...filters, [c.key]: (e.currentTarget as HTMLInputElement).value })}
              />
            </th>
          {/each}
        </tr>
      </thead>
      <tbody bind:this={body}>
        {#each rows as r (r.key)}
          <tr
            data-node={r.nodeId}
            class={rowClass(r)}
            class:selected={selected(r)}
            class:extra={r.kind === 'unattributed' || r.kind === 'exchangeWait'}
          >
            {#each shown as c (c.key)}
              {@const v = r[c.key] as unknown}
              <td
                class:num={NUMERIC.has(c.format)}
                class:active={active?.key === r.key && active?.col === c.key}
                class:emphasis={c.emphasis === true && v !== null && v !== undefined && v !== '' && v !== false}
                onclick={() => click(r, c)}
              >
                {#if tree && c.key === 'operator'}
                  <span class="indent" style:padding-left="{(r.depth ?? 0) * 1.1}rem">
                    {#if r.hasChildren && r.nodeId !== null}
                      <button
                        type="button"
                        class="fold"
                        aria-label={collapsed.has(r.nodeId) ? 'Expand' : 'Collapse'}
                        onclick={(e) => {
                          e.stopPropagation();
                          ontoggle?.(r.nodeId!);
                        }}>{collapsed.has(r.nodeId) ? '▸' : '▾'}</button
                      >
                    {:else}
                      <span class="leaf"></span>
                    {/if}
                    {show(c, v)}
                  </span>
                {:else if NUMERIC.has(c.format)}
                  <span class="bar" style:width="{bar(c, v)}%"></span>
                  <span class="value">{show(c, v)}</span>
                {:else}
                  {show(c, v)}
                  {#if c.key === 'operator' && r.folded && r.folded.length > 0}
                    <span class="muted" title="Folded under this segment: nodes {r.folded.join(', ')}"
                      >+{r.folded.length} folded</span
                    >
                  {/if}
                {/if}
              </td>
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
    {#if rows.length === 0}
      <div class="empty">No row.</div>
    {/if}
  </div>
</div>

<style>
  .grid {
    display: flex;
    flex-direction: column;
    min-height: 0;
    flex: 1;
  }
  .tools {
    display: flex;
    align-items: center;
    gap: 0.4rem;
    padding: 0.2rem 0;
    font-size: 0.78rem;
    flex-wrap: wrap;
  }
  .count,
  .copied,
  .muted {
    color: var(--muted);
  }
  .muted {
    margin-left: 0.3rem;
    font-size: 0.72rem;
  }
  .hint {
    color: var(--warn);
    font-size: 0.75rem;
    padding: 0.1rem 0;
  }
  .filters input.bad {
    outline: 1px solid var(--warn);
  }
  .scroll {
    flex: 1;
    min-height: 0;
    overflow: auto;
    outline: none;
  }
  .scroll:focus-visible {
    box-shadow: inset 0 0 0 2px var(--accent);
  }
  table {
    border-collapse: collapse;
    font-size: 0.78rem;
    width: max-content;
    min-width: 100%;
  }
  thead th {
    position: sticky;
    top: 0;
    background: var(--panel);
    z-index: 1;
    text-align: left;
    font-weight: 600;
    border-bottom: 1px solid var(--border);
    padding: 0;
    white-space: nowrap;
  }
  thead tr.filters th {
    top: 1.5rem;
  }
  .sort {
    background: none;
    border: none;
    font-weight: 600;
    padding: 0.2rem 0.4rem;
    cursor: pointer;
    width: 100%;
    text-align: inherit;
    height: 1.5rem;
  }
  th.num {
    text-align: right;
  }
  .filters input {
    width: 100%;
    min-width: 4rem;
    box-sizing: border-box;
    font: inherit;
    font-size: 0.72rem;
    padding: 0.05rem 0.2rem;
  }
  td {
    padding: 0.1rem 0.4rem;
    border-bottom: 1px solid var(--border-faint);
    white-space: nowrap;
    cursor: pointer;
    position: relative;
  }
  td.num {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  td.emphasis {
    font-weight: 600;
    color: var(--accent);
  }
  td.active {
    box-shadow: inset 0 0 0 1px var(--accent);
  }
  .bar {
    position: absolute;
    left: 0;
    top: 2px;
    bottom: 2px;
    background: color-mix(in srgb, var(--accent) 18%, transparent);
    pointer-events: none;
  }
  .value {
    position: relative;
  }
  tr:hover td {
    background: var(--hover);
  }
  tr.selected td {
    background: var(--selected);
  }
  tr.extra td {
    font-style: italic;
  }
  tr.est-error td:first-child {
    box-shadow: inset 3px 0 0 #d7301f;
  }
  tr.residual td {
    color: var(--warn);
  }
  tr.differs td {
    color: var(--warn);
  }
  tr.severity-critical td:first-child {
    box-shadow: inset 3px 0 0 var(--error);
  }
  tr.severity-warning td:first-child {
    box-shadow: inset 3px 0 0 var(--warn);
  }
  tr.severity-info td:first-child {
    box-shadow: inset 3px 0 0 var(--accent);
  }
  tr.lookup td:nth-child(2) {
    text-decoration: underline dotted;
  }
  .indent {
    display: inline-flex;
    align-items: center;
    gap: 0.2rem;
  }
  .fold {
    background: none;
    border: none;
    padding: 0;
    width: 1rem;
    cursor: pointer;
  }
  .leaf {
    display: inline-block;
    width: 1rem;
  }
  .empty {
    padding: 0.5rem;
    color: var(--muted);
  }
</style>
