<script lang="ts">
  // XML (spec 9.7): the raw plan, one element per line, foldable,
  // searchable, the selected operator highlighted and scrolled into view.
  // The text is the server's (GET /raw?as=text, decoded as the parser
  // decodes the file); lines are drawn only where the view is, so that a
  // large plan stays responsive.
  import { tick, untrack } from 'svelte';
  import { apiText } from '../lib/api';
  import { currentPlanId, errorMessage, message, planVersion, selectedNodeId, statement } from '../lib/stores';
  import { findNode, foldXml, visibleLines, type Line } from '../lib/xmlFold';

  const ROW = 18;

  let lines = $state.raw<Line[]>([]);
  let loading = $state(false);
  let folded = $state.raw(new Set<number>());
  let query = $state('');
  let matchAt = $state(0);
  let scroller: HTMLDivElement | undefined = $state();
  let scrollTop = $state(0);
  let height = $state(300);
  let failed = $state('');
  let request = 0;
  let fetchedFor = '';

  // Fetched again for another plan, or after its file was reloaded; the
  // same plan opened again keeps its lines and folds.
  $effect(() => {
    const id = $currentPlanId;
    const key = `${id}:${$planVersion}`;
    if (key === fetchedFor) return;
    fetchedFor = key;
    const req = ++request;
    lines = [];
    folded = new Set();
    failed = '';
    // The view is drawn anew from the top: a scroll position kept from the
    // previous plan would draw no line at all.
    scrollTop = 0;
    if (id === null) return;
    loading = true;
    apiText(`/api/v1/plans/${encodeURIComponent(id)}/raw?as=text`)
      .then((t) => {
        if (req !== request) return;
        lines = foldXml(t);
        loading = false;
      })
      .catch((e) => {
        if (req !== request) return;
        loading = false;
        failed = message(e);
        errorMessage.set(failed);
      });
  });

  const shown = $derived(visibleLines(lines, folded));
  const first = $derived(Math.max(0, Math.floor(scrollTop / ROW) - 10));
  const last = $derived(Math.min(shown.length, Math.ceil((scrollTop + height) / ROW) + 10));

  const target = $derived(
    $statement && $selectedNodeId !== null ? findNode(lines, $statement.statement.id, $selectedNodeId) : -1,
  );

  const matches = $derived.by(() => {
    const q = query.trim().toLowerCase();
    if (!q) return [];
    const out: number[] = [];
    for (let i = 0; i < lines.length; i++) if (lines[i].text.toLowerCase().includes(q)) out.push(i);
    return out;
  });
  const current = $derived(matches.length ? matches[Math.min(matchAt, matches.length - 1)] : -1);

  /** Unfolds the ancestors of line i and scrolls it into view, once the lines are drawn. */
  async function reveal(i: number) {
    if (i < 0 || i >= lines.length) return;
    const next = new Set(folded);
    let changed = false;
    for (let p = lines[i].parent; p >= 0; p = lines[p].parent) if (next.delete(p)) changed = true;
    if (changed) folded = next;
    await tick();
    const at = visibleLines(lines, folded).indexOf(i);
    if (!scroller || at < 0) return;
    const y = at * ROW;
    if (y < scroller.scrollTop || y > scroller.scrollTop + scroller.clientHeight - ROW) {
      scroller.scrollTop = Math.max(0, y - scroller.clientHeight / 3);
      scrollTop = scroller.scrollTop;
    }
  }

  // Also when the view appears (the lines just arrived).
  $effect(() => {
    const t = target;
    const s = scroller;
    untrack(() => s && reveal(t));
  });

  $effect(() => {
    const c = current;
    untrack(() => reveal(c));
  });

  function step(d: number) {
    if (!matches.length) return;
    matchAt = (Math.min(matchAt, matches.length - 1) + d + matches.length) % matches.length;
  }

  function toggle(i: number) {
    const next = new Set(folded);
    if (next.has(i)) next.delete(i);
    else next.add(i);
    folded = next;
  }

  /** Folds every element deeper than depth, or none. */
  function foldFrom(depth: number | null) {
    folded = new Set(depth === null ? [] : lines.flatMap((l, i) => (l.end > i && l.depth >= depth ? [i] : [])));
  }
</script>

<div class="xml">
  <div class="tools">
    <input
      type="search"
      placeholder="Search the XML"
      aria-label="Search the XML"
      bind:value={query}
      oninput={() => (matchAt = 0)}
      onkeydown={(e) => {
        if (e.key === 'Enter') step(e.shiftKey ? -1 : 1);
      }}
    />
    <button type="button" onclick={() => step(-1)} disabled={!matches.length}>Previous</button>
    <button type="button" onclick={() => step(1)} disabled={!matches.length}>Next</button>
    {#if query.trim()}<span class="note">{matches.length ? `${Math.min(matchAt, matches.length - 1) + 1} of ${matches.length}` : 'no match'}</span>{/if}
    <button type="button" onclick={() => foldFrom(4)} title="Fold the elements below the statements">Fold</button>
    <button type="button" onclick={() => foldFrom(null)}>Unfold all</button>
    <span class="note">{lines.length.toLocaleString('en-US')} lines</span>
  </div>
  {#if loading}
    <div class="note">Loading the plan.</div>
  {:else if failed}
    <div class="note">The plan's XML could not be loaded: {failed}</div>
  {:else if lines.length === 0}
    <div class="note">No plan selected.</div>
  {:else}
    <div
      class="scroll"
      bind:this={scroller}
      bind:clientHeight={height}
      onscroll={(e) => (scrollTop = (e.currentTarget as HTMLDivElement).scrollTop)}
    >
      <div class="space" style:height="{shown.length * ROW}px">
        <div class="rows" style:transform="translateY({first * ROW}px)">
          {#each shown.slice(first, last) as i (i)}
            {@const l = lines[i]}
            <div class="line" class:target={i === target} class:match={i === current} style:padding-left="{l.depth * 1.1 + 1.2}rem">
              {#if l.end > i}
                <button type="button" class="fold" aria-label={folded.has(i) ? 'Unfold' : 'Fold'} onclick={() => toggle(i)}
                  >{folded.has(i) ? '▸' : '▾'}</button
                >
              {/if}
              <span class="code">{l.text}</span>{#if folded.has(i)}<span class="more"> … {lines[l.end].text}</span>{/if}
            </div>
          {/each}
        </div>
      </div>
    </div>
  {/if}
</div>

<style>
  .xml {
    display: flex;
    flex-direction: column;
    height: 100%;
    min-height: 0;
    font-size: 0.8rem;
    gap: 0.2rem;
  }
  .tools {
    display: flex;
    gap: 0.4rem;
    align-items: center;
    flex-wrap: wrap;
  }
  .note {
    color: var(--muted);
    font-size: 0.75rem;
  }
  .scroll {
    flex: 1;
    min-height: 0;
    overflow: auto;
    border: 1px solid var(--border-faint);
  }
  .space {
    position: relative;
  }
  .rows {
    position: absolute;
    left: 0;
    top: 0;
    min-width: 100%;
  }
  .line {
    position: relative;
    height: 18px;
    line-height: 18px;
    white-space: pre;
    font-family: var(--mono);
    font-size: 0.75rem;
  }
  .line.target {
    background: var(--selected);
  }
  .line.match {
    outline: 1px solid var(--accent);
  }
  .fold {
    position: absolute;
    margin-left: -1.1rem;
    background: none;
    border: none;
    padding: 0;
    width: 1rem;
    cursor: pointer;
    font-size: 0.7rem;
  }
  .more {
    color: var(--muted);
  }
</style>
