<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import { ci } from "../ci/ci.svelte";
  import type { DispatchWorkflow } from "../../../bindings/scarp/internal/ci/models";

  // GitHub's Run workflow form: a workflow with a workflow_dispatch trigger, the branch to run
  // it on, and the inputs its file declares on that branch.

  let { onclose }: { onclose: () => void } = $props();

  let refs = $state<string[]>([]);
  let ref = $state("");
  let workflows = $state<DispatchWorkflow[]>([]);
  let wfId = $state(0);
  let values = $state<Record<string, string>>({});
  let loading = $state(true);
  let error = $state("");

  const wf = $derived(workflows.find((w) => w.id === wfId));
  const missing = $derived(
    (wf?.inputs ?? []).filter((i) => i.required && i.type !== "boolean" && !values[i.name]?.trim()),
  );

  async function loadRefs() {
    try {
      const r = await ci.dispatchRefs();
      refs = r.branches ?? [];
      ref = ci.branch && refs.includes(ci.branch) ? ci.branch : r.default || refs[0] || "";
      await loadWorkflows();
    } catch (err) {
      error = ide.cleanErr(err);
      loading = false;
    }
  }

  /** Reads the workflows again for the branch: their inputs may differ from one to another. */
  async function loadWorkflows() {
    if (!ref) {
      loading = false;
      return;
    }
    loading = true;
    error = "";
    try {
      const list = await ci.dispatchWorkflows(ref);
      // A branch change keeps the chosen workflow, and the values typed where inputs match.
      workflows = list;
      if (!list.some((w) => w.id === wfId)) wfId = list[0]?.id ?? 0;
      resetValues(true);
    } catch (err) {
      workflows = [];
      error = ide.cleanErr(err);
    } finally {
      loading = false;
    }
  }

  function resetValues(keep: boolean) {
    const next: Record<string, string> = {};
    for (const i of wf?.inputs ?? []) {
      next[i.name] = keep && i.name in values ? values[i.name] : (i.default ?? "");
    }
    values = next;
  }

  function submit() {
    if (!wf || missing.length || ci.actionBusy) return;
    const inputs: Record<string, string> = {};
    for (const i of wf.inputs ?? []) inputs[i.name] = values[i.name] ?? "";
    void ci.runWorkflow(wf, ref, inputs).then((ok) => {
      if (ok) onclose();
    });
  }

  void loadRefs();
</script>

<div class="run-wf" role="dialog" aria-label="Run workflow">
  <div class="head">
    <b>Run Workflow</b>
    <span class="hint">GitHub Actions workflows with a <code>workflow_dispatch</code> trigger</span>
    <span class="spacer"></span>
    <button type="button" class="link" title="Close" onclick={onclose}>×</button>
  </div>

  <div class="grid">
    <label for="ci-rw-ref">Use workflow from</label>
    <select
      id="ci-rw-ref"
      class="field"
      bind:value={ref}
      onchange={() => void loadWorkflows()}
      disabled={!refs.length}
    >
      {#each refs as b (b)}<option value={b}>{b}</option>{/each}
    </select>

    <label for="ci-rw-wf">Workflow</label>
    <select
      id="ci-rw-wf"
      class="field"
      bind:value={wfId}
      onchange={() => resetValues(false)}
      disabled={!workflows.length}
    >
      {#each workflows as w (w.id)}<option value={w.id}>{w.name} — {w.path}</option>{/each}
    </select>

    {#each wf?.inputs ?? [] as i (i.name)}
      <label for="ci-rw-in-{i.name}" title={i.name}>
        {i.description || i.name}{#if i.required && i.type !== "boolean"}<span class="req">
            *
          </span>{/if}
        {#if i.description}<span class="name">{i.name}</span>{/if}
      </label>
      {#if i.type === "boolean"}
        <input
          id="ci-rw-in-{i.name}"
          type="checkbox"
          class="ctrl-check"
          checked={values[i.name] === "true"}
          onchange={(e) =>
            (values[i.name] = (e.currentTarget as HTMLInputElement).checked ? "true" : "false")}
        />
      {:else if (i.type === "choice" || i.type === "environment") && i.options?.length}
        <select id="ci-rw-in-{i.name}" class="field" bind:value={values[i.name]}>
          {#if !i.required && !i.options.includes(values[i.name] ?? "")}<option value=""
            ></option>{/if}
          {#each i.options as o (o)}<option value={o}>{o}</option>{/each}
        </select>
      {:else}
        <input
          id="ci-rw-in-{i.name}"
          class="field"
          type={i.type === "number" ? "number" : "text"}
          spellcheck="false"
          bind:value={values[i.name]}
        />
      {/if}
    {/each}
  </div>

  {#if error}<div class="err">{error}</div>{/if}
  {#if !loading && !error && !workflows.length && ref}
    <div class="note">No workflow on {ref} has a <code>workflow_dispatch</code> trigger.</div>
  {/if}

  <div class="foot">
    {#if loading}<span class="note">Reading workflows…</span>{/if}
    {#if missing.length}<span class="note">
        Fill in {missing.map((i) => i.name).join(", ")}
      </span>{/if}
    <span class="spacer"></span>
    <button type="button" class="act" onclick={onclose}>Cancel</button>
    <button
      type="button"
      class="act primary"
      disabled={!wf || loading || !!missing.length || !!ci.actionBusy}
      onclick={submit}
    >
      {ci.actionBusy === "run" ? "Starting…" : "Run Workflow"}
    </button>
  </div>
</div>

<style>
  .run-wf {
    margin: 8px 10px;
    padding: 8px 10px;
    border: 1px solid var(--border-subtle);
    border-radius: 5px;
    display: flex;
    flex-direction: column;
    gap: 8px;
    max-width: 640px;
  }
  .head,
  .foot {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .hint,
  .note,
  .name {
    color: var(--text-muted);
    font-size: 11px;
  }
  .spacer {
    flex: 1;
  }
  .grid {
    display: grid;
    grid-template-columns: minmax(140px, max-content) minmax(0, 1fr);
    gap: 6px 10px;
    align-items: center;
  }
  .grid label {
    color: var(--text-secondary);
    display: flex;
    flex-direction: column;
  }
  .grid .ctrl-check {
    justify-self: start;
  }
  .req {
    color: var(--red);
    margin-left: 2px;
  }
  .field {
    min-width: 0;
    padding: 2px 6px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-editor);
    color: var(--text-primary);
    font: inherit;
  }
  .err {
    color: var(--red);
    white-space: pre-wrap;
  }
  .link {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    font: inherit;
  }
  .act {
    padding: 2px 10px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: transparent;
    color: var(--text-primary);
    font: inherit;
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .act:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .act.primary {
    background: var(--accent-fill);
    border-color: var(--accent-fill);
    color: var(--on-accent);
  }
  .act.primary:hover:not(:disabled) {
    background: var(--accent-hover);
    border-color: var(--accent-hover);
  }
  .act:disabled {
    opacity: 0.55;
    cursor: default;
  }
</style>
