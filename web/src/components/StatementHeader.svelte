<script lang="ts">
  // The statement header (spec 9.3), one line always visible: first line of
  // the text (the full text folds out, syntax colored), plan type in words,
  // measured elapsed and CPU, DOP, and the count of warnings and spills.
  import { count, ms, planTypeWords } from '../lib/format';
  import { openTextWindow } from '../lib/api';
  import { tokenize } from '../lib/sql';
  import { currentPlanId, currentStatementIndex, statement, summary } from '../lib/stores';

  let open = $state(false);

  const st = $derived($statement?.statement ?? null);

  // The counts and the first line come from the server's statement summary
  // (internal/server summarize), never recomputed here.
  const sum = $derived($summary?.statements.find((s) => s.index === $currentStatementIndex) ?? null);
  const firstLine = $derived(sum?.firstLine || st?.kind || '');
  const warnings = $derived(sum?.warningCount ?? null);
  const spills = $derived(sum?.spillCount ?? null);

  const tokens = $derived(open && st ? tokenize(st.text) : []);
</script>

{#if st}
  <header class="statement-header">
    <div class="line">
      <button
        type="button"
        class="fold"
        aria-expanded={open}
        title={open ? 'Hide the full text' : 'Show the full text'}
        onclick={() => (open = !open)}>{open ? '▾' : '▸'}</button
      >
      <span class="first" title={firstLine}>{firstLine}</span>
      <span class="facts">
        <span class="fact"><span class="k">Plan</span> {planTypeWords(st.type)}</span>
        <span class="fact" title="Measured (QueryTimeStats)"
          ><span class="k">Elapsed</span> <span class:na={st.elapsedMs === null}>{ms(st.elapsedMs)}</span></span
        >
        <span class="fact" title="Measured (QueryTimeStats)"
          ><span class="k">CPU</span> <span class:na={st.cpuMs === null}>{ms(st.cpuMs)}</span></span
        >
        <span class="fact"><span class="k">DOP</span> {st.dop > 0 ? count(st.dop) : 'n/a'}</span>
        <span class="fact" class:alert={(warnings ?? 0) > 0}><span class="k">Warnings</span> {count(warnings)}</span>
        <span class="fact" class:alert={(spills ?? 0) > 0}><span class="k">Spills</span> {count(spills)}</span>
        {#if st.textTruncated}
          <span class="fact alert" title="A statement text of 3,999 characters or more">text probably truncated by SQL Server</span>
        {/if}
        {#if $currentPlanId !== null}
          <button type="button" class="window" title="Open the batch text in a new browser tab" onclick={() => openTextWindow($currentPlanId!)}
            >Text window</button
          >
        {/if}
      </span>
    </div>
    {#if open}
      <pre class="sql">{#each tokens as t, i (i)}<span class={t.kind}>{t.text}</span>{/each}</pre>
    {/if}
  </header>
{/if}

<style>
  .statement-header {
    border-bottom: 1px solid var(--border);
    background: var(--panel);
    font-size: 0.85rem;
  }
  .line {
    display: flex;
    align-items: baseline;
    gap: 0.5rem;
    padding: 0.3rem 0.5rem;
    min-width: 0;
  }
  .fold {
    background: none;
    border: none;
    color: inherit;
    cursor: pointer;
    padding: 0;
    width: 1rem;
  }
  .first {
    font-family: var(--mono);
    flex: 1 1 auto;
    min-width: 6rem;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .facts {
    display: flex;
    gap: 0.9rem;
    flex: 0 0 auto;
    white-space: nowrap;
  }
  .k {
    color: var(--muted);
  }
  .na {
    color: var(--muted);
  }
  .window {
    font-size: 0.75rem;
  }
  .alert {
    color: var(--warn);
  }
  .sql {
    margin: 0;
    padding: 0.5rem 0.75rem 0.75rem 2rem;
    max-height: 16rem;
    overflow: auto;
    font-family: var(--mono);
    font-size: 0.8rem;
    white-space: pre-wrap;
    border-top: 1px solid var(--border-faint);
  }
  .keyword {
    color: var(--sql-keyword);
    font-weight: 600;
  }
  .string {
    color: var(--sql-string);
  }
  .comment {
    color: var(--sql-comment);
    font-style: italic;
  }
  .number {
    color: var(--sql-number);
  }
  .variable {
    color: var(--sql-variable);
  }
</style>
