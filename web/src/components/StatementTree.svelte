<script lang="ts">
  // The statements of the batch or procedure as a sortable tree grid
  // (spec 9.3): conditions, cursors and their operations nest under their
  // parent; sorting orders siblings and keeps the tree.
  import { count, ms, num, share } from '../lib/format';
  import { openTextWindow } from '../lib/api';
  import { activeTab, batchSelected, currentPlanId, currentStatementIndex, openStatement, summary } from '../lib/stores';
  import type { StatementSummary } from '../lib/types';

  type Key =
    | 'index'
    | 'firstLine'
    | 'estimatedCost'
    | 'estimatedCostShare'
    | 'elapsedMs'
    | 'cpuMs'
    | 'estRows'
    | 'actualRows'
    | 'operationCount'
    | 'warningCount';

  const columns: { key: Key; label: string; title: string; numeric: boolean }[] = [
    { key: 'firstLine', label: 'Statement', title: 'Statement text, first line', numeric: false },
    { key: 'estimatedCost', label: 'Est. cost', title: 'Estimated subtree cost (an estimate, not a measurement)', numeric: true },
    { key: 'estimatedCostShare', label: 'Est. share', title: 'Share of the batch estimated cost (an estimate)', numeric: true },
    { key: 'elapsedMs', label: 'Elapsed', title: 'Measured elapsed time (QueryTimeStats)', numeric: true },
    { key: 'cpuMs', label: 'CPU', title: 'Measured CPU time (QueryTimeStats)', numeric: true },
    { key: 'estRows', label: 'Est. rows', title: 'Estimated rows of the root operator', numeric: true },
    { key: 'actualRows', label: 'Actual rows', title: 'Measured rows returned: the root operator\'s, or the first operator\'s with counters below it', numeric: true },
    { key: 'operationCount', label: 'Ops', title: 'Operator count', numeric: true },
    { key: 'warningCount', label: 'Warnings', title: 'Warnings of the statement and its operators', numeric: true },
  ];

  let sortKey: Key = $state('index');
  let sortCol = $state(-1);
  let descending = $state(false);
  let folded: Record<number, boolean> = $state({});

  function sortBy(i: number) {
    if (sortCol === i) {
      if (descending) {
        sortCol = -1;
        sortKey = 'index';
        descending = false;
      } else descending = true;
    } else {
      sortCol = i;
      sortKey = columns[i].key;
      descending = columns[i].numeric;
    }
  }

  function compare(a: StatementSummary, b: StatementSummary): number {
    const x = a[sortKey];
    const y = b[sortKey];
    let c: number;
    if (x === null || y === null) {
      // Not available sorts after every value, whatever the direction.
      if (x === y) return a.index - b.index;
      return x === null ? 1 : -1;
    }
    c = typeof x === 'string' ? x.localeCompare(String(y)) : (x as number) - (y as number);
    if (descending) c = -c;
    return c || a.index - b.index;
  }

  const rows = $derived.by(() => {
    const sts = $summary?.statements ?? [];
    const kids = new Map<number, StatementSummary[]>();
    for (const s of sts) {
      const p = sts.some((o) => o.index === s.parentIndex) ? s.parentIndex : -1;
      const l = kids.get(p) ?? [];
      l.push(s);
      kids.set(p, l);
    }
    const out: { s: StatementSummary; depth: number; parent: boolean }[] = [];
    const walk = (p: number, depth: number) => {
      const l = [...(kids.get(p) ?? [])].sort(compare);
      for (const s of l) {
        const parent = kids.has(s.index);
        out.push({ s, depth, parent });
        if (parent && !folded[s.index]) walk(s.index, depth + 1);
      }
    };
    walk(-1, 0);
    return out;
  });

  function label(s: StatementSummary): string {
    if (s.firstLine) return s.firstLine;
    return s.kind;
  }

  function cell(s: StatementSummary, i: number): string {
    switch (i) {
      case 0:
        return label(s);
      case 1:
        return num(s.estimatedCost);
      case 2:
        return share(s.estimatedCostShare);
      case 3:
        return ms(s.elapsedMs);
      case 4:
        return ms(s.cpuMs);
      case 5:
        return count(s.estRows);
      case 6:
        return count(s.actualRows);
      case 7:
        return count(s.operationCount);
      default:
        return count(s.warningCount);
    }
  }

  // The root of the tree (spec 9.6): in a multi-statement plan, selecting
  // it shows the whole batch in the Overview.
  function selectBatch() {
    batchSelected.set(true);
    activeTab.set('Overview');
  }

  function keydown(e: KeyboardEvent, s: StatementSummary) {
    if (e.key === 'Enter' || e.key === ' ') {
      e.preventDefault();
      openStatement(s.index);
    }
  }
</script>

<div class="statements">
  {#if !$summary}
    <p class="empty">Select a plan in the list.</p>
  {:else}
    <table>
      <thead>
        <tr>
          {#each columns as c, i (i)}
            <th class:numeric={c.numeric} title={c.title} aria-sort={sortCol === i ? (descending ? 'descending' : 'ascending') : 'none'}>
              <button type="button" onclick={() => sortBy(i)}>
                {c.label}{sortCol === i ? (descending ? ' ▼' : ' ▲') : ''}
              </button>
            </th>
          {/each}
        </tr>
      </thead>
      <tbody>
        {#if $summary.statements.length > 1}
          <tr
            class="root"
            class:selected={$batchSelected}
            tabindex="0"
            onclick={selectBatch}
            onkeydown={(e) => {
              if (e.key === 'Enter' || e.key === ' ') {
                e.preventDefault();
                selectBatch();
              }
            }}
          >
            <td class="text" colspan={columns.length}>Whole batch ({$summary.statements.length} statements): overview of all statements</td>
          </tr>
        {/if}
        {#each rows as r (r.s.index)}
          <tr
            class:selected={!$batchSelected && r.s.index === $currentStatementIndex}
            class:empty-plan={r.s.operationCount === 0}
            tabindex="0"
            onclick={() => openStatement(r.s.index)}
            onkeydown={(e) => keydown(e, r.s)}
          >
            {#each columns as c, i (i)}
              {#if i === 0}
                <td class="text" title={r.s.firstLine}>
                  <span class="indent" style:padding-left="{r.depth * 1.1}rem"></span>
                  {#if r.parent}
                    <button
                      type="button"
                      class="fold"
                      aria-label={folded[r.s.index] ? 'Expand' : 'Collapse'}
                      onclick={(e) => {
                        e.stopPropagation();
                        folded[r.s.index] = !folded[r.s.index];
                      }}>{folded[r.s.index] ? '▸' : '▾'}</button
                    >
                  {:else}
                    <span class="fold-space"></span>
                  {/if}
                  <button
                    type="button"
                    class="textwin"
                    title="Open the query text in its own window, this statement highlighted (spec 9.8)"
                    onclick={async (e) => {
                      e.stopPropagation();
                      const id = $currentPlanId;
                      if (id === null) return;
                      openTextWindow(id);
                      await openStatement(r.s.index);
                    }}>text</button
                  >
                  <span class="kind">{r.s.kind}</span>
                  {cell(r.s, i)}

                </td>
              {:else}
                <td class:numeric={c.numeric} class:na={cell(r.s, i) === 'n/a'}>{cell(r.s, i)}</td>
              {/if}
            {/each}
          </tr>
        {/each}
      </tbody>
    </table>
  {/if}
</div>

<style>
  .statements {
    height: 100%;
    overflow: auto;
  }
  table {
    border-collapse: collapse;
    width: 100%;
    font-size: 0.85rem;
  }
  th {
    position: sticky;
    top: 0;
    background: var(--panel);
    border-bottom: 1px solid var(--border);
    text-align: left;
    white-space: nowrap;
    padding: 0;
  }
  .textwin {
    margin-right: 0.3rem;
    font-size: 0.7rem;
    padding: 0 0.3rem;
    visibility: hidden;
  }
  tr:hover .textwin,
  tr.selected .textwin,
  .textwin:focus-visible {
    visibility: visible;
  }
  th button {
    background: none;
    border: none;
    font: inherit;
    font-weight: 600;
    color: inherit;
    padding: 0.25rem 0.5rem;
    cursor: pointer;
    width: 100%;
    text-align: inherit;
  }
  th.numeric {
    text-align: right;
  }
  td {
    padding: 0.2rem 0.5rem;
    white-space: nowrap;
    border-bottom: 1px solid var(--border-faint);
  }
  td.numeric {
    text-align: right;
    font-variant-numeric: tabular-nums;
  }
  td.text {
    max-width: 28rem;
    overflow: hidden;
    text-overflow: ellipsis;
    font-family: var(--mono);
  }
  td.na {
    color: var(--muted);
  }
  tr {
    cursor: pointer;
  }
  tbody tr:hover {
    background: var(--hover);
  }
  tr.selected {
    background: var(--selected);
  }
  tr.root td.text {
    font-family: var(--sans);
    font-weight: 600;
  }
  tr.empty-plan td.text {
    color: var(--muted);
  }
  .indent {
    display: inline-block;
  }
  .fold,
  .fold-space {
    display: inline-block;
    width: 1.1rem;
    background: none;
    border: none;
    color: inherit;
    padding: 0;
    cursor: pointer;
  }
  .kind {
    font-family: var(--sans);
    font-size: 0.7rem;
    color: var(--muted);
    margin-right: 0.4rem;
  }
  .empty {
    color: var(--muted);
    padding: 0.5rem;
  }
</style>
