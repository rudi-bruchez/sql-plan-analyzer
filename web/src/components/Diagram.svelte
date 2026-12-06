<script lang="ts">
  // The plan diagram (spec 9.4). Go lays the tree out (StatementResponse
  // layout); this component draws it as SVG and handles the view: zoom from
  // 5 % to 400 %, drag panning, fit, minimap, hover tooltip, selection
  // shared with every panel, search, cost filter, collapse, keyboard.
  // Panning and zooming change one transform: boxes are never laid out again.
  import { untrack } from 'svelte';
  import { bytes, count, estTotalRowsOf, ms, NA, num, share } from '../lib/format';
  import { colorScale } from '../lib/colorScale';
  import {
    available,
    EDGE_METRICS,
    edgeMetricFor,
    edgeWidth,
    factor,
    fullObject,
    labelPoint,
    matches,
    METRICS,
    metricFor,
    shownWeight,
  } from '../lib/diagram';
  import {
    currentPlanId,
    currentStatementIndex,
    metric,
    selectedNodeId,
    selectedSubtreeId,
    setOrientation,
    setSetting,
    settings,
    statement,
  } from '../lib/stores';
  import { subtreeIds } from '../lib/topops';
  import type { Box, Node } from '../lib/types';
  import Minimap from './Minimap.svelte';
  import NodeBox from './NodeBox.svelte';

  const MIN_ZOOM = 0.05;
  const MAX_ZOOM = 4;
  /** Below this zoom a box shows its color only. */
  const DETAIL_ZOOM = 0.35;
  const MARGIN = 20;

  const resp = $derived($statement);
  const st = $derived(resp?.statement ?? null);
  const layout = $derived(resp?.layout ?? null);
  const nodes = $derived(new Map<number, Node>((st?.nodes ?? []).map((n) => [n.id, n])));
  const boxes = $derived(new Map<number, Box>((layout?.boxes ?? []).map((b) => [b.id, b])));
  const spills = $derived(new Set(resp?.spillNodeIds ?? []));
  const under = $derived(new Set(resp?.underestimatedNodeIds ?? []));
  const over = $derived(new Set(resp?.overestimatedNodeIds ?? []));
  const ttb = $derived(resp?.orientation === 'ttb');
  const root = $derived(st?.nodes.find((n) => n.parentId < 0) ?? null);

  const m = $derived(metricFor($metric, st?.type ?? 'estimated'));
  const em = $derived(edgeMetricFor(String($settings.edgeMetric ?? ''), st?.type ?? 'estimated'));
  const legend = $derived(
    m.key === 'errorFactor'
      ? 'actual rows over the estimate, per execution'
      : m.measured
        ? 'measured'
        : 'estimate, not a measurement',
  );

  // Collapsed subtrees, for the statement shown.
  let collapsed = $state(new Set<number>());
  const hidden = $derived.by(() => {
    const out = new Set<number>();
    const walk = (id: number) => {
      for (const c of nodes.get(id)?.children ?? []) {
        if (!out.has(c)) {
          out.add(c);
          walk(c);
        }
      }
    };
    for (const id of collapsed) walk(id);
    return out;
  });

  function toggle(id: number) {
    const next = new Set(collapsed);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    collapsed = next;
  }

  // Colors, the minimap and the filter use the value each box shows: the
  // subtree total on a collapsed node. The scale's maximum is taken over the
  // boxes drawn, so a collapsed total sets the top of the scale too.
  const weights = $derived(new Map((st?.nodes ?? []).map((n) => [n.id, shownWeight(m, n, collapsed.has(n.id))])));
  const maxWeight = $derived(
    Math.max(0, ...[...weights].filter(([id]) => !hidden.has(id)).map(([, v]) => v ?? 0)),
  );
  const colors = $derived(new Map([...weights].map(([id, w]) => [id, colorScale(w, maxWeight)])));
  const edgeValues = $derived(new Map((st?.nodes ?? []).map((n) => [n.id, em.value(n)])));
  const maxEdge = $derived(Math.max(0, ...[...edgeValues.values()].map((v) => v ?? 0)));

  // The cost filter: nodes below this share of the largest value fade out.
  let threshold = $state(0);
  const faded = $derived.by(() => {
    const out = new Set<number>();
    if (threshold <= 0) return out;
    for (const [id, w] of weights) if (!hidden.has(id) && (w === null || w < (threshold / 100) * maxWeight)) out.add(id);
    return out;
  });

  // Search: matches are highlighted, Enter moves to the next.
  let query = $state('');
  let matchAt = $state(-1);
  // An id match comes first, then text matches in node order.
  const found = $derived.by(() => {
    if (!query.trim()) return [];
    const ids = (st?.nodes ?? []).filter((n) => matches(n, query)).map((n) => n.id);
    const q = query.trim();
    const byId = /^\d+$/.test(q) ? ids.filter((id) => id === Number(q)) : [];
    return [...byId, ...ids.filter((id) => !byId.includes(id))];
  });
  const foundSet = $derived(new Set(found));

  // A segment selected in Top Operations highlights its whole subtree.
  const subtree = $derived(st && $selectedSubtreeId !== null ? subtreeIds(st, $selectedSubtreeId) : new Set<number>());

  function nextMatch(back = false) {
    if (found.length === 0) return;
    matchAt = (matchAt + (back ? found.length - 1 : 1)) % found.length;
    selectedNodeId.set(found[matchAt]);
  }

  // The view: plan coordinates times k plus (x, y) give screen pixels.
  let vx = $state(0);
  let vy = $state(0);
  let k = $state(1);
  let cw = $state(0);
  let ch = $state(0);
  let fullNames = $state(false);
  const detail = $derived(k >= DETAIL_ZOOM);

  function fit() {
    if (!layout || cw === 0 || ch === 0) return;
    const z = Math.min((cw - 2 * MARGIN) / Math.max(layout.width, 1), (ch - 2 * MARGIN) / Math.max(layout.height, 1), 1);
    k = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z));
    vx = (cw - layout.width * k) / 2;
    vy = (ch - layout.height * k) / 2;
  }

  function zoomAt(px: number, py: number, z: number) {
    const nk = Math.min(MAX_ZOOM, Math.max(MIN_ZOOM, z));
    vx = px - ((px - vx) * nk) / k;
    vy = py - ((py - vy) * nk) / k;
    k = nk;
  }

  function centerOn(x: number, y: number) {
    vx = cw / 2 - x * k;
    vy = ch / 2 - y * k;
  }

  // A new statement resets the collapsed subtrees and fits the view; the
  // same statement laid out again (orientation) keeps them and fits.
  let shownKey = '';
  let fittedLayout: unknown = null;
  $effect(() => {
    const key = `${$currentPlanId}:${$currentStatementIndex}`;
    void layout;
    void cw;
    void ch;
    untrack(() => {
      if (key !== shownKey) {
        collapsed = new Set();
        threshold = 0;
        matchAt = -1;
      }
      if (layout && cw > 0 && ch > 0) {
        if (key !== shownKey || layout !== fittedLayout) {
          fit();
          fittedLayout = layout;
          shownKey = key;
        }
      }
    });
  });

  // A node selected elsewhere (a grid, the keyboard, the search) is shown:
  // its collapsed ancestors open, the view moves when it is out of sight.
  $effect(() => {
    const id = $selectedNodeId;
    void layout;
    untrack(() => {
      if (id === null || !layout) return;
      if (hidden.has(id)) {
        const next = new Set(collapsed);
        for (let p = nodes.get(id)?.parentId ?? -1; p >= 0; p = nodes.get(p)?.parentId ?? -1) next.delete(p);
        collapsed = next;
      }
      const b = boxes.get(id);
      if (!b) return;
      const left = vx + b.x * k;
      const top = vy + b.y * k;
      if (left < 0 || top < 0 || left + b.w * k > cw || top + b.h * k > ch) centerOn(b.x + b.w / 2, b.y + b.h / 2);
    });
  });

  // Mouse: the wheel zooms around the pointer, a drag pans.
  let svg: SVGSVGElement | undefined = $state();
  let drag = $state<{ x: number; y: number; vx: number; vy: number; moved: boolean } | null>(null);
  let dragged = false;

  $effect(() => {
    if (!svg) return;
    const el = svg;
    const wheel = (e: WheelEvent) => {
      e.preventDefault();
      const r = el.getBoundingClientRect();
      zoomAt(e.clientX - r.left, e.clientY - r.top, k * Math.exp(-e.deltaY * 0.0015));
    };
    el.addEventListener('wheel', wheel, { passive: false });
    return () => el.removeEventListener('wheel', wheel);
  });

  function down(e: PointerEvent) {
    if (e.button !== 0) return;
    drag = { x: e.clientX, y: e.clientY, vx, vy, moved: false };
    dragged = false;
  }

  function move(e: PointerEvent) {
    if (!drag) return;
    const dx = e.clientX - drag.x;
    const dy = e.clientY - drag.y;
    if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
    if (!drag.moved) {
      drag.moved = true;
      svg?.setPointerCapture?.(e.pointerId);
    }
    vx = drag.vx + dx;
    vy = drag.vy + dy;
  }

  function up() {
    dragged = drag?.moved ?? false;
    drag = null;
  }

  function select(id: number) {
    if (dragged) return;
    selectedNodeId.set(id);
  }

  // Hover tooltip.
  let hoverId = $state<number | null>(null);
  let tipX = $state(0);
  let tipY = $state(0);
  let tipW = $state(0);
  let tipH = $state(0);
  // The tooltip stays inside the diagram: it goes left of or above the
  // pointer near the right or bottom edge.
  const tipLeft = $derived(tipX + 14 + tipW > cw ? Math.max(0, tipX - 14 - tipW) : tipX + 14);
  const tipTop = $derived(tipY + 14 + tipH > ch ? Math.max(0, tipY - 14 - tipH) : tipY + 14);
  let wrap: HTMLDivElement | undefined = $state();
  const hovered = $derived(hoverId === null ? null : (nodes.get(hoverId) ?? null));

  function hover(id: number | null, e?: PointerEvent) {
    if (drag?.moved) {
      hoverId = null;
      return;
    }
    hoverId = id;
    if (e && wrap) {
      const r = wrap.getBoundingClientRect();
      tipX = e.clientX - r.left;
      tipY = e.clientY - r.top;
    }
  }

  // Keyboard: arrows follow the tree, Escape clears the selection. With the
  // root on the left, children are to the right and siblings above and
  // below; top-down, children are below and siblings left and right.
  function key(e: KeyboardEvent) {
    if (!st || !root) return;
    if (e.key === 'Escape') {
      selectedNodeId.set(null);
      e.preventDefault();
      return;
    }
    const dirs: Record<string, 'parent' | 'child' | 'prev' | 'next'> = ttb
      ? { ArrowUp: 'parent', ArrowDown: 'child', ArrowLeft: 'prev', ArrowRight: 'next' }
      : { ArrowLeft: 'parent', ArrowRight: 'child', ArrowUp: 'prev', ArrowDown: 'next' };
    const d = dirs[e.key];
    if (!d) return;
    e.preventDefault();
    const cur = $selectedNodeId === null ? null : nodes.get($selectedNodeId);
    if (!cur) {
      selectedNodeId.set(root.id);
      return;
    }
    let to: number | undefined;
    if (d === 'parent') to = cur.parentId >= 0 ? cur.parentId : undefined;
    else if (d === 'child') to = collapsed.has(cur.id) ? undefined : cur.children[0];
    else {
      const sib = nodes.get(cur.parentId)?.children ?? [];
      to = sib[sib.indexOf(cur.id) + (d === 'next' ? 1 : -1)];
    }
    if (to !== undefined && nodes.has(to)) selectedNodeId.set(to);
  }

  const paths = $derived(
    (layout?.edges ?? []).map((ed) => ({
      ...ed,
      d: ed.points.map((p, i) => `${i ? 'L' : 'M'}${p[0]} ${p[1]}`).join(' '),
      at: labelPoint(ed.points),
      x0: Math.min(...ed.points.map((p) => p[0])),
      x1: Math.max(...ed.points.map((p) => p[0])),
      y0: Math.min(...ed.points.map((p) => p[1])),
      y1: Math.max(...ed.points.map((p) => p[1])),
    })),
  );

  const visible = $derived({ x: -vx / k, y: -vy / k, w: cw / k, h: ch / k });

  // Only what is in or near the view is drawn, so a plan of thousands of
  // operators pans and zooms smoothly; the boxes keep their coordinates.
  const near = $derived.by(() => {
    const mx = visible.w * 0.25;
    const my = visible.h * 0.25;
    return { x0: visible.x - mx, y0: visible.y - my, x1: visible.x + visible.w + mx, y1: visible.y + visible.h + my };
  });
  const shownBoxes = $derived(
    (layout?.boxes ?? []).filter(
      (b) => !hidden.has(b.id) && b.x + b.w >= near.x0 && b.x <= near.x1 && b.y + b.h >= near.y0 && b.y <= near.y1,
    ),
  );
  const shownPaths = $derived(
    paths.filter((p) => !hidden.has(p.from) && p.x1 >= near.x0 && p.x0 <= near.x1 && p.y1 >= near.y0 && p.y0 <= near.y1),
  );
  const showMinimap = $derived(!!layout && (layout.width * k > cw || layout.height * k > ch));

  function setMetric(v: string) {
    metric.set(v);
  }
</script>

<div class="diagram">
  <div class="tools">
    <label
      >Metric
      <select value={m.key} onchange={(e) => setMetric((e.currentTarget as HTMLSelectElement).value)}>
        {#each METRICS as x (x.key)}
          <option value={x.key} disabled={!st || !available(x, st.type)}>{x.label}</option>
        {/each}
      </select>
    </label>
    <span class="legend" title="Color: pale yellow (low) to red (high); grey: not available">
      <span class="swatch"></span>{legend}
    </span>
    <label
      >Edges
      <select value={em.key} onchange={(e) => setSetting('edgeMetric', (e.currentTarget as HTMLSelectElement).value)}>
        {#each EDGE_METRICS as x (x.key)}
          <option value={x.key} disabled={x.key === 'actualRows' && st?.type === 'estimated'}>{x.label}</option>
        {/each}
      </select>
    </label>
    <label title="Nodes below this share of the largest value fade out"
      >Fade below
      <input type="range" min="0" max="100" step="1" bind:value={threshold} />
      <span class="num">{threshold} %</span>
    </label>
    <input
      class="search"
      type="search"
      placeholder="Search: id, operator, object, predicate"
      bind:value={query}
      oninput={() => (matchAt = -1)}
      onkeydown={(e) => {
        if (e.key === 'Enter') {
          e.preventDefault();
          nextMatch(e.shiftKey);
        }
      }}
    />
    {#if query.trim()}
      <span class="num">{found.length ? `${matchAt + 1 || '-'} of ${found.length}` : 'no match'}</span>
    {/if}
    <span class="spacer"></span>
    <button type="button" onclick={() => (fullNames = !fullNames)} aria-pressed={fullNames} title="Show full object names"
      >Full names</button
    >
    <button
      type="button"
      onclick={() => setOrientation(ttb ? 'rtl' : 'ttb')}
      title="Root on the left, or at the top"
      disabled={!st}>{ttb ? 'Left to right' : 'Top down'}</button
    >
    <button type="button" onclick={() => zoomAt(cw / 2, ch / 2, k / 1.25)} title="Zoom out">−</button>
    <span class="num zoom">{Math.round(k * 100)} %</span>
    <button type="button" onclick={() => zoomAt(cw / 2, ch / 2, k * 1.25)} title="Zoom in">+</button>
    <button type="button" onclick={fit} title="Fit the plan in the view">Fit</button>
  </div>

  <!-- svelte-ignore a11y_no_noninteractive_tabindex, a11y_no_noninteractive_element_interactions -->
  <div
    class="canvas"
    bind:this={wrap}
    bind:clientWidth={cw}
    bind:clientHeight={ch}
    tabindex="0"
    role="application"
    aria-label="Plan diagram: arrow keys move the selection, Escape clears it"
    onkeydown={key}
  >
    {#if st && layout && st.nodes.length > 0}
      <svg
        bind:this={svg}
        class:panning={drag !== null}
        width={cw}
        height={ch}
        role="presentation"
        onpointerdown={down}
        onpointermove={move}
        onpointerup={up}
        onpointercancel={up}
        onclick={() => {
          if (!dragged) selectedNodeId.set(null);
        }}
      >
        <g transform="translate({vx} {vy}) scale({k})">
          {#each shownPaths as ed (ed.from)}
            <path
              class="edge"
              class:under={under.has(ed.from)}
              class:over={over.has(ed.from)}
              d={ed.d}
              stroke-width={edgeWidth(edgeValues.get(ed.from) ?? null, maxEdge)}
            />
            {#if detail}
              <text class="edge-value" x={ed.at[0]} y={ed.at[1] - 3}>{em.format(edgeValues.get(ed.from) ?? null)}</text>
            {/if}
          {/each}
          {#each shownBoxes as b (b.id)}
            {@const n = nodes.get(b.id)}
            {#if n}
              <NodeBox
                node={n}
                box={b}
                metric={m}
                max={maxWeight}
                selected={$selectedNodeId === b.id}
                matched={foundSet.has(b.id)}
                insubtree={subtree.has(b.id)}
                faded={faded.has(b.id)}
                collapsed={collapsed.has(b.id)}
                spill={spills.has(b.id)}
                {fullNames}
                {detail}
                onselect={select}
                ontoggle={toggle}
                onhover={hover}
              />
            {/if}
          {/each}
        </g>
      </svg>
      {#if showMinimap}
        <div class="minimap">
          <Minimap
            boxes={layout.boxes}
            {colors}
            {hidden}
            width={layout.width}
            height={layout.height}
            view={visible}
            oncenter={centerOn}
          />
        </div>
      {/if}
      {#if hovered}
        <div class="tip" style:left="{tipLeft}px" style:top="{tipTop}px" role="tooltip" bind:offsetWidth={tipW} bind:offsetHeight={tipH}>
          <div class="tip-title">{hovered.physicalOp} <span class="muted">node {hovered.id}</span></div>
          {#if hovered.logicalOp && hovered.logicalOp !== hovered.physicalOp}<div>{hovered.logicalOp}</div>{/if}
          {#if fullObject(hovered)}<div class="obj">{fullObject(hovered)}</div>{/if}
          <table>
            <tbody>
              {#if collapsed.has(hovered.id)}
                <tr><th>Subtree, {m.label.toLowerCase()}</th><td>{m.format(m.total(hovered))}</td></tr>
              {/if}
              {#if hovered.exchange}
                <tr
                  ><th>Raw elapsed</th><td
                    >{ms(hovered.exchangeRawElapsedMs)} <span class="warn">unreliable: an exchange's counter includes waiting</span></td
                  ></tr
                >
                <tr><th>Unexplained wait</th><td>{ms(hovered.unexplainedExchangeWaitMs)} (measured)</td></tr>
              {:else}
                <tr><th>Self elapsed</th><td>{ms(hovered.selfElapsedMs)} (measured)</td></tr>
              {/if}
              <tr><th>Self CPU</th><td>{ms(hovered.selfCpuMs)} (measured)</td></tr>
              <tr><th>Actual %</th><td>{share(hovered.combinedShare)} (CPU {share(hovered.cpuShare)}, I/O {share(hovered.ioShare)})</td></tr>
              <tr><th>Actual rows</th><td>{count(hovered.actualTotalRows)}</td></tr>
              <tr><th>Estimated rows</th><td>{count(estTotalRowsOf(hovered))} (estimate)</td></tr>
              <tr><th>Executions</th><td>{count(hovered.executions)}</td></tr>
              <tr><th>Error factor</th><td>{factor(hovered.errorFactor)}</td></tr>
              <tr><th>Logical reads</th><td>{count(hovered.logicalReads)}</td></tr>
              <tr><th>Data size</th><td>{bytes(hovered.dataBytes)} (estimate)</td></tr>
              <tr><th>Own cost</th><td>{num(hovered.ownCost)} (estimate)</td></tr>
              <tr><th>Subtree cost</th><td>{num(hovered.subtreeCost)} (estimate)</td></tr>
            </tbody>
          </table>
          {#if spills.has(hovered.id)}<div class="warn">Spill to tempdb</div>{/if}
          {#each hovered.warnings as w, i (i)}<div class="warn">{w.message || w.kind}</div>{/each}
        </div>
      {/if}
    {:else if st}
      <div class="empty">This statement has no operator tree.</div>
    {:else}
      <div class="empty">No statement selected.</div>
    {/if}
  </div>
</div>

<style>
  .diagram {
    display: flex;
    flex-direction: column;
    flex: 1;
    min-height: 0;
    min-width: 0;
  }
  .tools {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    gap: 0.5rem;
    padding: 0.2rem 0.4rem;
    border-bottom: 1px solid var(--border-faint);
    font-size: 0.78rem;
  }
  .tools label {
    display: inline-flex;
    align-items: center;
    gap: 0.25rem;
  }
  .tools select,
  .tools input {
    font: inherit;
  }
  .search {
    width: 16rem;
  }
  .spacer {
    flex: 1;
  }
  .num {
    font-variant-numeric: tabular-nums;
    color: var(--muted);
  }
  .zoom {
    min-width: 3.2rem;
    text-align: center;
  }
  .legend {
    display: inline-flex;
    align-items: center;
    gap: 0.3rem;
    color: var(--muted);
  }
  .swatch {
    display: inline-block;
    width: 3rem;
    height: 0.7rem;
    border: 1px solid var(--border);
    background: linear-gradient(to right, #fff5c0, #fc9a4f, #d7301f);
  }
  .canvas {
    position: relative;
    flex: 1;
    min-height: 0;
    overflow: hidden;
    outline: none;
  }
  .canvas:focus-visible {
    box-shadow: inset 0 0 0 2px var(--accent);
  }
  svg {
    display: block;
    cursor: grab;
    user-select: none;
    touch-action: none;
  }
  svg.panning {
    cursor: grabbing;
  }
  .edge {
    fill: none;
    stroke: #9aa1ac;
  }
  .edge.under {
    stroke: #d7301f;
  }
  .edge.over {
    stroke: #6a51a3;
  }
  .edge-value {
    font-family: var(--sans);
    font-size: 10px;
    fill: var(--muted);
    text-anchor: middle;
    pointer-events: none;
  }
  .minimap {
    position: absolute;
    right: 8px;
    bottom: 8px;
  }
  .tip {
    position: absolute;
    z-index: 5;
    max-width: 26rem;
    padding: 0.4rem 0.55rem;
    background: var(--bg);
    border: 1px solid var(--border);
    border-radius: 4px;
    box-shadow: 0 2px 8px rgba(0, 0, 0, 0.25);
    font-size: 0.75rem;
    pointer-events: none;
  }
  .tip-title {
    font-weight: 600;
  }
  .tip th {
    text-align: left;
    font-weight: normal;
    color: var(--muted);
    padding-right: 0.6rem;
    white-space: nowrap;
  }
  .tip table {
    border-collapse: collapse;
    margin-top: 0.2rem;
  }
  .obj {
    word-break: break-all;
    color: var(--muted);
  }
  .muted {
    color: var(--muted);
    font-weight: normal;
  }
  .warn {
    color: var(--warn);
  }
  .empty {
    padding: 0.5rem;
    color: var(--muted);
    font-size: 0.85rem;
  }
</style>
