<script lang="ts">
  // One operator of the diagram (spec 9.4): the metric label in a colored
  // strip, the icon with its badges, the physical operator, the logical one
  // when it differs, the object. Every value comes from the API.
  import { clip, fullObject, iconFor, shortObject, shownWeight, type Metric } from '../lib/diagram';
  import { colorScale, ratio } from '../lib/colorScale';
  import type { Box, Node } from '../lib/types';

  interface Props {
    node: Node;
    box: Box;
    metric: Metric;
    max: number;
    selected: boolean;
    matched: boolean;
    /** Inside the segment selected in Top Operations. */
    insubtree: boolean;
    faded: boolean;
    collapsed: boolean;
    spill: boolean;
    fullNames: boolean;
    /** Level of detail: at a small zoom only the colored box is drawn. */
    detail: boolean;
    onselect: (id: number) => void;
    ontoggle: (id: number) => void;
    onhover: (id: number | null, e?: PointerEvent) => void;
  }

  let { node, box, metric, max, selected, matched, insubtree, faded, collapsed, spill, fullNames, detail, onselect, ontoggle, onhover }: Props =
    $props();

  // A collapsed subtree shows its cumulative value, as the API gives it.
  const raw = $derived(collapsed ? metric.total(node) : metric.value(node));
  const weight = $derived(shownWeight(metric, node, collapsed));
  const fill = $derived(colorScale(weight, max));
  const dark = $derived((ratio(weight, max) ?? 0) > 0.7);
  const label = $derived((collapsed ? 'Σ ' : '') + metric.format(raw));
  const icon = $derived(iconFor(node));
  const logical = $derived(node.logicalOp && node.logicalOp !== node.physicalOp ? node.logicalOp : '');
  const object = $derived(fullNames ? fullObject(node) : clip(shortObject(node), 24));
  const batch = $derived((node.actualMode || node.estimatedMode) === 'Batch');
  const hasChildren = $derived(node.children.length > 0);
</script>

<g
  class="node"
  class:selected
  class:matched
  class:insubtree
  class:faded
  class:exchange={node.exchange}
  transform="translate({box.x} {box.y})"
  role="button"
  tabindex="-1"
  aria-label="{node.physicalOp}, node {node.id}"
  data-node={node.id}
  onclick={(e) => {
    e.stopPropagation();
    onselect(node.id);
  }}
  onkeydown={() => {}}
  onpointerenter={(e) => onhover(node.id, e)}
  onpointermove={(e) => onhover(node.id, e)}
  onpointerleave={() => onhover(null)}
>
  <rect class="frame" width={box.w} height={box.h} rx="4" />
  <rect class="strip" width={box.w} height="18" rx="4" fill={fill} />
  {#if detail}
    <text class="label" class:dark x={box.w / 2} y="13">{label}</text>
    {#if node.exchange}
      <g class="unreliable"><circle cx="9" cy="9" r="6" /><text x="9" y="12.5">~</text></g>
    {/if}
    <image href={icon} x={box.w / 2 - 16} y="22" width="32" height="32" />
    {#if node.parallel}
      <image href="/icons/overlay-par.png" x={box.w / 2 + 6} y="40" width="16" height="16" />
    {/if}
    {#if batch}
      <image href="/icons/overlay-batch.png" x={box.w / 2 - 22} y="40" width="16" height="16" />
    {/if}
    {#if node.warnings.length > 0}
      <image href="/icons/overlay-warn.png" x={box.w / 2 + 6} y="20" width="16" height="16" />
    {/if}
    {#if spill}
      <g class="spill"><rect x="4" y="22" width="30" height="13" rx="2" /><text x="19" y="32">spill</text></g>
    {/if}
    <text class="op" x={box.w / 2} y="67">{clip(node.physicalOp, 22)}</text>
    {#if logical}
      <text class="sub" x={box.w / 2} y="78">({clip(logical, 24)})</text>
    {/if}
    {#if object}
      <text class="sub" x={box.w / 2} y={logical ? 89 : 79}>{object}</text>
    {/if}
    <text class="id" x={box.w - 4} y="88">{node.id}</text>
  {/if}
  {#if hasChildren && detail}
    <g
      class="toggle"
      role="button"
      tabindex="-1"
      aria-label={collapsed ? 'Expand the subtree' : 'Collapse the subtree'}
      onclick={(e) => {
        e.stopPropagation();
        ontoggle(node.id);
      }}
      onkeydown={() => {}}
    >
      <rect x={box.w - 16} y="20" width="13" height="13" rx="2" />
      <text x={box.w - 9.5} y="30.5">{collapsed ? '+' : '−'}</text>
    </g>
  {/if}
</g>

<style>
  .node {
    cursor: pointer;
  }
  .frame {
    fill: var(--panel);
    stroke: var(--border);
    stroke-width: 1;
  }
  .exchange .frame {
    stroke-dasharray: 4 3;
  }
  .selected .frame {
    stroke: var(--accent);
    stroke-width: 3;
  }
  .matched .frame {
    stroke: #e0a800;
    stroke-width: 3;
  }
  .insubtree .frame {
    fill: var(--selected);
  }
  .insubtree:not(.selected) .frame {
    stroke: var(--accent);
    stroke-width: 2;
  }
  .selected.matched .frame {
    stroke: var(--accent);
  }
  .faded {
    opacity: 0.25;
  }
  text {
    font-family: var(--sans);
    text-anchor: middle;
    fill: var(--fg);
    pointer-events: none;
  }
  .label {
    font-size: 11px;
    font-weight: 600;
    fill: #1d2129;
  }
  .label.dark {
    fill: #ffffff;
  }
  .op {
    font-size: 11px;
    font-weight: 600;
  }
  .sub {
    font-size: 10px;
    fill: var(--muted);
  }
  .id {
    font-size: 9px;
    text-anchor: end;
    fill: var(--muted);
  }
  .unreliable circle {
    fill: #f0b45a;
    stroke: #8a5a00;
  }
  .unreliable text {
    font-size: 11px;
    font-weight: 700;
    fill: #3a2600;
  }
  .spill rect {
    fill: #b00020;
  }
  .spill text {
    font-size: 9px;
    font-weight: 700;
    fill: #ffffff;
  }
  .toggle rect {
    fill: var(--bg);
    stroke: var(--muted);
  }
  .toggle text {
    font-size: 11px;
    font-weight: 700;
  }
  image {
    pointer-events: none;
  }
</style>
