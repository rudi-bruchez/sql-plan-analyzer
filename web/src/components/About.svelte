<script lang="ts">
  // The About panel (spec 17): the license of this project and the
  // attributions of everything it includes. Text only; the same notices are
  // in the NOTICE file at the root of the repository.
  let dialog: HTMLDialogElement | undefined = $state();
</script>

<button type="button" class="about-button" onclick={() => dialog?.showModal()}>About</button>

<dialog bind:this={dialog} class="about" aria-labelledby="about-title">
  <h2 id="about-title">About sql-plan-analyzer</h2>
  <p>
    A local viewer of SQL Server execution plans. Copyright (c) 2026 Rudi Bruchez, released under the MIT License.
    Source: github.com/rudi-bruchez/sql-plan-analyzer.
  </p>

  <h3>Execution time logic</h3>
  <p>
    Parts of the plan reading, executions, cost, text output and analysis code follow the logic of extract.py 1.6.1,
    from the sqlserver-query-plans plugin by Erik Darling (github.com/erikdarlingdata/claude-plugins), MIT License,
    reimplemented in Go.
  </p>

  <h3>Operator icons</h3>
  <p>
    The operator icons are those of the Microsoft documentation (MicrosoftDocs/sql-docs, Showplan logical and physical
    operators reference), copyright Microsoft, licensed under CC BY 4.0
    (creativecommons.org/licenses/by/4.0). They come from the rudi-bruchez/query-plan fork, where their light background
    was made transparent, and were cut into one file per icon for this page.
  </p>

  <h3>Overlay icons</h3>
  <p>
    The batch mode, parallelism and warning overlays come from the Fat Cow "Farm Fresh" web icons pack
    (www.fatcow.com/free-icons), as the rudi-bruchez/query-plan fork states, licensed under CC BY 3.0 US
    (creativecommons.org/licenses/by/3.0/us).
  </p>

  <h3>Front-end libraries</h3>
  <!-- Paragraphs, not a list: the panel sits inside the plan list's nav,
       whose li elements the end-to-end test counts as plan entries. -->
  <p>svelte 5.60.2, copyright (c) 2016-2026 Svelte Contributors, MIT License.</p>
  <p>clsx 2.1.1 (used by svelte), copyright (c) Luke Edwards, MIT License.</p>

  <p class="note">The full license texts are in the NOTICE and LICENSE files of the repository.</p>

  <form method="dialog">
    <button type="submit">Close</button>
  </form>
</dialog>

<style>
  .about-button {
    margin-left: 0.5rem;
  }
  .about {
    max-width: 40rem;
    max-height: 80vh;
    overflow: auto;
    background: var(--bg);
    color: var(--fg);
    border: 1px solid var(--border);
    border-radius: 6px;
    padding: 1rem 1.25rem;
    font-size: 0.9rem;
    line-height: 1.4;
  }
  .about::backdrop {
    background: rgb(0 0 0 / 40%);
  }
  h2 {
    font-size: 1.1rem;
    margin: 0 0 0.5rem;
  }
  h3 {
    font-size: 0.95rem;
    margin: 0.9rem 0 0.25rem;
  }
  p {
    margin: 0.25rem 0;
  }
  .note {
    color: var(--muted);
    margin-top: 0.9rem;
  }
  form {
    margin-top: 0.75rem;
    text-align: right;
  }
</style>
