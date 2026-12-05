<script lang="ts">
  // Top Operations (spec 9.7): Operators mode, one row per operator with its
  // own values plus the unattributed CPU row and the exchange wait rows of
  // spec 8.1.2; Segments mode, one row per subtree with cumulative values,
  // segments of nearly the same weight as their parent folded under it.
  // Default sort: self elapsed on an actual plan, estimated own cost
  // otherwise.
  import { untrack } from 'svelte';
  import Grid from '../components/Grid.svelte';
  import { filterRows, sortRows, type Dir } from '../lib/grid';
  import {
    currentPlanId,
    currentStatementIndex,
    selectedNodeId,
    selectedSubtreeId,
    setSetting,
    settings,
    statement,
  } from '../lib/stores';
  import CostBasisChoice from '../components/CostBasisChoice.svelte';
  import {
    DEFAULT_ESTIMATED_COLUMNS,
    DEFAULT_OPERATOR_COLUMNS,
    DEFAULT_SEGMENT_COLUMNS,
    defaultSegmentKey,
    isParallel,
    OPERATOR_COLUMNS,
    operatorRows,
    segmentColumns,
    segmentRows,
    DEFAULT_COST_BASIS,
    type CostBasis,
    type Row,
  } from '../lib/topops';

  type Mode = 'operators' | 'segments';

  const resp = $derived($statement);
  const st = $derived(resp?.statement ?? null);
  const actual = $derived(st?.type === 'actual');
  const parallel = $derived(st ? isParallel(st) : false);

  let mode = $state<Mode>('operators');
  const basis = $derived((($settings.costBasis as CostBasis | undefined) ?? DEFAULT_COST_BASIS) as CostBasis);
  let sortKey = $state<string | null>(null);
  let dir = $state<Dir>('desc');
  let filters = $state<Record<string, string>>({});
  let chosen = $state<Row | null>(null);

  function defaultSort(m: Mode): string | null {
    if (!st) return null;
    if (m === 'segments') return defaultSegmentKey(st);
    return actual ? 'selfElapsedMs' : 'ownCost';
  }

  // A new statement, or another mode, goes back to the default sort.
  let shownKey = '';
  $effect(() => {
    const key = `${$currentPlanId}:${$currentStatementIndex}:${st?.type ?? ''}:${mode}`;
    untrack(() => {
      if (key === shownKey) return;
      shownKey = key;
      sortKey = defaultSort(mode);
      dir = 'desc';
      filters = {};
      chosen = null;
    });
  });

  const rows = $derived.by(() => {
    if (!st) return [];
    const spills = resp?.spillNodeIds ?? [];
    const base =
      mode === 'operators' ? operatorRows(st, spills, basis) : segmentRows(st, sortKey ?? undefined, spills, basis);
    const kept = filterRows(base, filters);
    return sortKey ? sortRows(kept, sortKey as keyof Row, dir) : kept;
  });

  const columns = $derived(mode === 'operators' ? OPERATOR_COLUMNS : segmentColumns(st?.type ?? 'estimated'));
  const defaults = $derived(
    mode === 'segments' ? DEFAULT_SEGMENT_COLUMNS : actual ? DEFAULT_OPERATOR_COLUMNS : DEFAULT_ESTIMATED_COLUMNS,
  );
  const gridName = $derived(mode === 'segments' ? 'topSegments' : actual ? 'topOperators' : 'topOperatorsEstimated');

  // A wait row and its exchange's operator row select the same node; the
  // row clicked stays highlighted while its node is the selected one.
  const selectedKey = $derived(
    chosen && chosen.nodeId !== null && chosen.nodeId === $selectedNodeId && chosen.kind === 'exchangeWait'
      ? chosen.key
      : null,
  );

  function select(r: Row) {
    chosen = r;
    if (r.nodeId === null) {
      selectedNodeId.set(null);
      return;
    }
    selectedNodeId.set(r.nodeId);
    if (r.kind === 'segment') selectedSubtreeId.set(r.nodeId);
  }
</script>

<div class="top">
  {#if !st}
    <div class="note">No statement selected.</div>
  {:else if st.nodes.length === 0}
    <div class="note">This statement has no operator tree.</div>
  {:else}
    <div class="head">
      <div class="modes" role="radiogroup" aria-label="Top Operations mode">
        <label><input type="radio" bind:group={mode} value="operators" /> Operators</label>
        <label><input type="radio" bind:group={mode} value="segments" /> Segments</label>
      </div>
      {#if actual}<CostBasisChoice value={basis} onchange={(b) => setSetting('costBasis', b)} />{/if}
      {#if !actual}
        <span class="estimated"
          >Estimated: {st.type === 'actualNoTimes' ? 'the plan has no operator times, ' : ''}costs are the optimizer's estimates, not measurements.</span
        >
      {:else if mode === 'operators'}
        <span class="note"
          >Measured. Exchanges have no self elapsed (their counters mix work and waiting); a wait at an exchange
          above 10 % of the statement elapsed has its own row.</span
        >
      {/if}
    </div>
    {#if mode === 'segments' && actual && parallel}
      <div class="why" role="note">
        Segment elapsed is not available on a parallel plan: the branches run at the same time and no counter gives a
        segment's wall clock (a branch can be shorter than a branch it contains). Segments are ranked by CPU and data
        volume.
      </div>
    {/if}
    {#if mode === 'operators' && st.countersInconsistent}
      <div class="why" role="note">
        Operator counters exceed the statement totals: the CPU not reported by any operator is not shown, and CPU shares
        are taken over the sum of self CPU.
      </div>
    {/if}
    {#if mode === 'segments'}
      <div class="note">
        A segment is folded under its parent when the parent's value of the sorted metric is at most 1.1 times its own.
      </div>
    {/if}
    <Grid
      name={gridName}
      {rows}
      {columns}
      defaultColumns={defaults}
      {sortKey}
      {dir}
      {filters}
      {selectedKey}
      onsort={(k, d) => {
        sortKey = k;
        dir = d;
      }}
      onfilter={(f) => (filters = f)}
      onselect={select}
    />
  {/if}
</div>

<style>
  .top {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: 0.8rem;
  }
  .head {
    display: flex;
    align-items: center;
    gap: 0.8rem;
    flex-wrap: wrap;
  }
  .modes {
    display: inline-flex;
    gap: 0.6rem;
  }
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
  .estimated {
    color: var(--warn);
    font-size: 0.75rem;
  }
  .why {
    margin: 0.2rem 0;
    padding: 0.25rem 0.4rem;
    border-left: 3px solid var(--warn);
    background: var(--panel);
    font-size: 0.75rem;
  }
</style>
