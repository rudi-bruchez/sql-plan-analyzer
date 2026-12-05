<script lang="ts">
  // The minimap of a large plan (spec 9.4): every box at a small scale, in
  // its metric color, and the part of the plan the diagram shows. A click or
  // a drag moves the view there.
  import type { Box } from '../lib/types';

  interface Props {
    boxes: Box[];
    colors: Map<number, string>;
    hidden: Set<number>;
    width: number;
    height: number;
    /** The visible part of the plan, in plan coordinates. */
    view: { x: number; y: number; w: number; h: number };
    /** Centers the diagram on a point of the plan. */
    oncenter: (x: number, y: number) => void;
  }

  let { boxes, colors, hidden, width, height, view, oncenter }: Props = $props();

  const SIZE = 180;
  const scale = $derived(Math.min(SIZE / Math.max(width, 1), SIZE / Math.max(height, 1)));
  const w = $derived(Math.max(1, width * scale));
  const h = $derived(Math.max(1, height * scale));

  function at(e: PointerEvent) {
    const r = (e.currentTarget as SVGElement).getBoundingClientRect();
    oncenter((e.clientX - r.left) / scale, (e.clientY - r.top) / scale);
  }

  function down(e: PointerEvent) {
    e.stopPropagation();
    (e.currentTarget as Element).setPointerCapture?.(e.pointerId);
    at(e);
  }

  function move(e: PointerEvent) {
    if (e.buttons & 1) at(e);
  }
</script>

<svg
  class="minimap"
  width={w}
  height={h}
  role="img"
  aria-label="Minimap"
  onpointerdown={down}
  onpointermove={move}
>
  <g transform="scale({scale})">
    {#each boxes as b (b.id)}
      {#if !hidden.has(b.id)}
        <rect x={b.x} y={b.y} width={b.w} height={b.h} fill={colors.get(b.id)} />
      {/if}
    {/each}
  </g>
  <rect class="view" x={view.x * scale} y={view.y * scale} width={view.w * scale} height={view.h * scale} />
</svg>

<style>
  .minimap {
    background: var(--bg);
    border: 1px solid var(--border);
    box-shadow: 0 1px 4px rgba(0, 0, 0, 0.2);
    cursor: crosshair;
    display: block;
  }
  .view {
    fill: none;
    stroke: var(--accent);
    stroke-width: 1.5;
  }
</style>
