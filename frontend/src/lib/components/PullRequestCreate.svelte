<script lang="ts">
  // The "New pull request" form: base branch, title, description (from the repository's
  // template or the commits), reviewers, assignees, labels, milestone, draft; pushes the branch
  // first when GitHub doesn't have all of its commits yet.
  import { ide } from "../state/ide.svelte";
  import { confirmDelete } from "../state/confirm.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type {
    NewPullRequestInfo,
    PullRequestMeta,
  } from "../../../bindings/scarp/internal/git/models";
  import { errText, loadPullRequestMeta, prMarkdown } from "../git/pullRequests";
  import PrPicker from "./PrPicker.svelte";

  interface Props {
    root: string;
    oncreated: (number: number) => void;
    onopen: (number: number) => void;
    oncancel: () => void;
  }
  let { root, oncreated, onopen, oncancel }: Props = $props();

  let info = $state<NewPullRequestInfo | null>(null);
  let meta = $state<PullRequestMeta | null>(null);
  let loadError = $state("");
  let busy = $state("");
  let base = $state("");
  let title = $state("");
  let body = $state("");
  let bodyIsSuggestion = $state(true); // false once the user typed into the description
  let template = $state("");
  let draft = $state(false);
  let preview = $state(false);
  let showCommits = $state(false);
  let reviewers = $state<string[]>([]);
  let assignees = $state<string[]>([]);
  let labels = $state<string[]>([]);
  let milestone = $state<string[]>([]);

  const project = $derived(ide.activeProject);
  const commits = $derived(info?.commits ?? []);
  const branches = $derived(info?.branches ?? []);

  $effect(() => {
    if (root) void load("");
  });

  async function load(newBase: string) {
    busy = "load";
    loadError = "";
    try {
      const next = await GitService.GetNewPullRequestInfo(root, "", newBase);
      if (!next) return;
      const firstLoad = !info;
      info = next;
      base = next.base;
      if (firstLoad || !title.trim()) title = next.suggestTitle;
      if (firstLoad || bodyIsSuggestion) {
        body = next.suggestBody;
        bodyIsSuggestion = true;
        template = next.templates?.[0]?.path ?? "";
      }
    } catch (err) {
      loadError = errText(err);
    } finally {
      busy = "";
    }
    loadPullRequestMeta(root)
      .then((m) => (meta = m))
      .catch(() => (meta = null));
  }

  async function changeBase(b: string) {
    if (b && b !== base) await load(b);
  }

  async function pickTemplate(path: string) {
    const tpl = info?.templates?.find((t) => t.path === path);
    const next = tpl?.body ?? "";
    if (!bodyIsSuggestion && body.trim() && body !== next) {
      const ok = await confirmDelete({
        title: "Replace Description",
        message: "The description you wrote will be replaced with the template.",
        confirmLabel: "Replace",
      });
      if (!ok) return;
    }
    template = path;
    body = next;
    bodyIsSuggestion = true;
  }

  function insertCommits() {
    const list = [...commits]
      .reverse()
      .map((c) => `- ${c.subject}`)
      .join("\n");
    if (!list) return;
    body = body.trim() ? `${body.replace(/\s+$/, "")}\n\n${list}\n` : `${list}\n`;
    bodyIsSuggestion = false;
  }

  async function push(): Promise<boolean> {
    if (!info || !project) return false;
    if (!(await ide.ensureGitAccount(project))) return false;
    busy = "push";
    try {
      await GitService.PushBranch(root, info.head, "origin", "", false, "");
      await ide.refreshGit();
      return true;
    } catch (err) {
      ide.notify(`Push failed: ${errText(err)}`);
      return false;
    } finally {
      busy = "";
    }
  }

  async function create() {
    if (!info) return;
    if (info.needsPush && !(await push())) return;
    busy = "create";
    try {
      const res = await GitService.CreatePullRequest(root, {
        base,
        head: info.head,
        title,
        body,
        draft,
        reviewers,
        assignees,
        labels,
        milestone: milestone.length ? Number(milestone[0]) : 0,
      });
      if (!res) return;
      for (const w of res.warnings ?? []) ide.notify(`PR #${res.pr.number}: ${w}`);
      ide.notify(`Created pull request #${res.pr.number}`);
      oncreated(res.pr.number);
    } catch (err) {
      ide.notify(`Could not create the pull request: ${errText(err)}`);
      // The PR may exist now (e.g. created on GitHub meanwhile): refresh the form's state.
      void load(base);
    } finally {
      busy = "";
    }
  }

  const people = $derived(
    (meta?.assignable ?? []).map((u) => ({ value: u.login, label: u.login })),
  );
  // GitHub refuses a review request from the PR's own author.
  const reviewerOptions = $derived(people.filter((p) => p.value !== meta?.viewer));
  const labelOptions = $derived(
    (meta?.labels ?? []).map((l) => ({
      value: l.name,
      label: l.name,
      hint: l.description,
      color: l.color,
    })),
  );
  const milestoneOptions = $derived(
    (meta?.milestones ?? []).map((m) => ({
      value: String(m.number),
      label: m.title,
      hint: m.dueOn ? `due ${new Date(m.dueOn).toLocaleDateString()}` : "",
    })),
  );
  const canCreate = $derived(
    !!info && !!title.trim() && !!base && !info.existingPr && !busy && commits.length > 0,
  );
  const createLabel = $derived(
    busy === "push"
      ? "Pushing…"
      : busy === "create"
        ? "Creating…"
        : `${info?.needsPush ? "Push and create" : "Create"}${draft ? " draft" : ""} pull request`,
  );
</script>

<div class="create">
  <div class="main">
    <div class="d-title">New pull request</div>
    {#if loadError}
      <div class="err">{loadError}</div>
      <div class="row">
        <button type="button" class="btn" onclick={() => void load(base)}>Retry</button>
        <button type="button" class="btn" onclick={oncancel}>Cancel</button>
      </div>
    {:else if !info}
      <div class="muted">Loading…</div>
    {:else}
      <div class="branches">
        <span class="muted">Merge</span>
        <code>{info.head}</code>
        <span class="muted">into</span>
        <select
          value={base}
          onchange={(e) => void changeBase((e.currentTarget as HTMLSelectElement).value)}
        >
          {#if !branches.includes(base)}<option value={base}>{base}</option>{/if}
          {#each branches as b (b)}
            <option value={b}>{b}{b === info.defaultBase ? " (default)" : ""}</option>
          {/each}
        </select>
        <span class="muted">
          {commits.length} commit{commits.length === 1 ? "" : "s"} · {info.filesChanged}
          file{info.filesChanged === 1 ? "" : "s"}
        </span>
      </div>

      {#if info.existingPr}
        <div class="note info">
          Pull request #{info.existingPr.number} «{info.existingPr.title}» is already open for this
          branch. New commits you push are added to it.
          <button type="button" class="link" onclick={() => onopen(info!.existingPr!.number)}>
            Open it
          </button>
        </div>
      {:else if commits.length === 0}
        <div class="note warn">
          '{info.head}' has no commits that '{base}' doesn't already have. Commit your changes
          first, or pick another branch to merge into.
        </div>
      {/if}
      {#if info.behind > 0}
        <div class="note warn">
          origin/{info.head} has {info.behind} commit{info.behind === 1 ? "" : "s"} that your branch doesn't.
          Update the branch (pull) before pushing, or the push will be rejected.
        </div>
      {:else if info.needsPush && !info.existingPr && commits.length > 0}
        <div class="note">
          {info.onRemote
            ? `${info.ahead} commit${info.ahead === 1 ? " is" : "s are"} not pushed yet.`
            : `'${info.head}' is not on GitHub yet.`}
          It will be pushed to origin first.
        </div>
      {/if}

      <input class="title-in" placeholder="Title" bind:value={title} />

      <div class="body-bar">
        <div class="seg">
          <button type="button" class:active={!preview} onclick={() => (preview = false)}>
            Write
          </button>
          <button type="button" class:active={preview} onclick={() => (preview = true)}>
            Preview
          </button>
        </div>
        {#if (info.templates?.length ?? 0) > 1}
          <select
            value={template}
            title="Description template"
            onchange={(e) => void pickTemplate((e.currentTarget as HTMLSelectElement).value)}
          >
            {#each info.templates as t (t.path)}
              <option value={t.path}>{t.name}</option>
            {/each}
          </select>
        {/if}
        {#if commits.length > 0}
          <button type="button" class="link" onclick={insertCommits}>Insert commit list</button>
        {/if}
      </div>
      {#if preview}
        <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with DOMPurify -->
        <div class="md preview">{@html prMarkdown(body) || "<i>Nothing to preview</i>"}</div>
      {:else}
        <textarea
          placeholder="Description (Markdown)"
          rows="10"
          bind:value={body}
          oninput={() => (bodyIsSuggestion = false)}></textarea>
      {/if}

      <label class="chk">
        <input type="checkbox" bind:checked={draft} /> Draft (not ready for review yet)
      </label>
      <div class="row">
        <button
          type="button"
          class="btn primary"
          disabled={!canCreate || info.behind > 0}
          onclick={() => void create()}
        >
          {createLabel}
        </button>
        <button type="button" class="btn" onclick={oncancel}>Cancel</button>
      </div>

      {#if commits.length > 0}
        <button type="button" class="link" onclick={() => (showCommits = !showCommits)}>
          {showCommits ? "▾" : "▸"} Commits in this pull request
        </button>
        {#if showCommits}
          <div class="commits">
            {#each commits as c (c.hash)}
              <div><code>{c.hash.slice(0, 7)}</code> {c.subject}</div>
            {/each}
          </div>
        {/if}
      {/if}
    {/if}
  </div>

  {#if info}
    <div class="side">
      <PrPicker
        title="Reviewers"
        options={reviewerOptions}
        selected={reviewers}
        disabled={!meta}
        emptyText="No reviewers"
        onchange={(v) => (reviewers = v)}
      />
      <PrPicker
        title="Assignees"
        options={people}
        selected={assignees}
        disabled={!meta?.canPush}
        emptyText="No one"
        quick={meta?.viewer ? { label: "assign yourself", value: meta.viewer } : undefined}
        onchange={(v) => (assignees = v)}
      />
      <PrPicker
        title="Labels"
        options={labelOptions}
        selected={labels}
        disabled={!meta?.canPush}
        emptyText="None yet"
        onchange={(v) => (labels = v)}
      />
      <PrPicker
        title="Milestone"
        single
        options={milestoneOptions}
        selected={milestone}
        disabled={!meta?.canPush}
        emptyText="No milestone"
        onchange={(v) => (milestone = v)}
      />
      {#if meta && !meta.canPush}
        <div class="muted small">
          You can't set assignees, labels or milestones in this repository.
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .create {
    display: flex;
    gap: 16px;
    padding: 10px 12px;
    min-height: 0;
    overflow: auto;
  }
  .main {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
    gap: 8px;
  }
  .side {
    width: 200px;
    flex: none;
  }
  .d-title {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-bright);
  }
  .branches,
  .row,
  .body-bar {
    display: flex;
    gap: 8px;
    align-items: center;
    flex-wrap: wrap;
  }
  .body-bar .link {
    margin-left: auto;
  }
  code {
    font-family: var(--font-mono);
  }
  .muted {
    color: var(--text-muted);
  }
  .small {
    font-size: 11px;
    padding-top: 6px;
  }
  .err {
    color: #e06c6c;
  }
  .note {
    padding: 6px 8px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-surface);
  }
  .note.warn {
    border-color: #b8892f;
  }
  .note.info {
    border-color: var(--accent);
  }
  .seg {
    display: flex;
    gap: 2px;
  }
  .seg button {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 3px 8px;
    border-radius: 4px;
    cursor: var(--cursor-action);
  }
  .seg button.active {
    background: var(--bg-active);
    color: var(--text-bright);
  }
  textarea,
  input:not([type="checkbox"]),
  select {
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 5px 8px;
    resize: vertical;
  }
  select {
    padding: 3px 4px;
  }
  .title-in {
    font-size: 13px;
  }
  .preview {
    min-height: 120px;
    padding: 6px 8px;
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
  }
  .md :global(p) {
    margin: 0 0 6px;
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    padding: 4px 10px;
    border-radius: 4px;
    cursor: var(--cursor-action);
  }
  .btn:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .btn.primary {
    background: var(--accent);
    border-color: var(--accent);
    color: #fff;
  }
  .link {
    border: none;
    background: none;
    color: var(--accent);
    padding: 0;
    font: inherit;
    cursor: var(--cursor-action);
    text-align: left;
  }
  .commits {
    font-size: 11px;
    display: flex;
    flex-direction: column;
    gap: 2px;
    max-height: 160px;
    overflow: auto;
  }
</style>
