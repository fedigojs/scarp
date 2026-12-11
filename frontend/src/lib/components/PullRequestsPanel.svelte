<script lang="ts">
  import { marked } from "marked";
  import { SvelteSet } from "svelte/reactivity";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type {
    GitHubAuthStatus,
    PullRequestDetail,
    PullRequestFile,
    PullRequestSummary,
  } from "../../../bindings/scarp/internal/git/models";
  import { isExternalHttpUrl, sanitizeHtml } from "../security/sanitize";

  type Filter = "open" | "mine" | "review" | "closed";
  type DetailTab = "overview" | "files" | "comments";

  let auth = $state<GitHubAuthStatus | null>(null);
  let filter = $state<Filter>("open");
  let list = $state<PullRequestSummary[]>([]);
  let listBusy = $state(false);
  let listError = $state("");
  let selected = $state<number | null>(null);
  let detail = $state<PullRequestDetail | null>(null);
  let detailBusy = $state(false);
  let detailError = $state("");
  let tab = $state<DetailTab>("overview");
  let files = $state<PullRequestFile[] | null>(null);
  const openFiles = new SvelteSet<string>();
  let commentText = $state("");
  let actionBusy = $state("");
  let tokenInput = $state("");
  let mergeMethod = $state<"merge" | "squash" | "rebase">("squash");
  let confirmMerge = $state(false);

  // New PR form
  let creating = $state(false);
  let newTitle = $state("");
  let newBody = $state("");
  let newBase = $state("");
  let newDraft = $state(false);

  const root = $derived(ide.activeProject?.remoteHost ? "" : (ide.activeProject?.info.root ?? ""));
  const currentBranch = $derived(ide.gitStatus?.branch ?? "");

  let loadedRoot = "";
  $effect(() => {
    const r = root;
    if (r && r !== loadedRoot) {
      loadedRoot = r;
      selected = null;
      detail = null;
      void init();
    }
  });

  async function init() {
    if (!root) return;
    try {
      auth = await GitService.GetGitHubAuthStatus(root);
    } catch (err) {
      auth = null;
      listError = errText(err);
      return;
    }
    if (auth.repoSlug) void loadList();
  }

  function errText(err: unknown): string {
    return String((err as { message?: string })?.message ?? err).replace(/^Error:\s*/, "");
  }

  async function loadList() {
    if (!root) return;
    listBusy = true;
    listError = "";
    try {
      list =
        (await GitService.ListPullRequests(root, filter === "closed" ? "closed" : filter)) ?? [];
    } catch (err) {
      listError = errText(err);
      list = [];
    } finally {
      listBusy = false;
    }
  }

  function setFilter(f: Filter) {
    filter = f;
    void loadList();
  }

  async function select(n: number) {
    selected = n;
    creating = false;
    tab = "overview";
    files = null;
    openFiles.clear();
    confirmMerge = false;
    await loadDetail();
  }

  async function loadDetail() {
    if (selected === null) return;
    const n = selected;
    detailBusy = true;
    detailError = "";
    try {
      const d = await GitService.GetPullRequest(root, n);
      if (selected === n) detail = d;
    } catch (err) {
      if (selected === n) {
        detailError = errText(err);
        detail = null;
      }
    } finally {
      detailBusy = false;
    }
  }

  async function showFiles() {
    tab = "files";
    if (files || selected === null) return;
    try {
      files = (await GitService.GetPullRequestFiles(root, selected)) ?? [];
    } catch (err) {
      ide.notify(`Could not load files: ${errText(err)}`);
      files = [];
    }
  }

  function toggleFile(name: string) {
    if (openFiles.has(name)) openFiles.delete(name);
    else openFiles.add(name);
  }

  async function checkout() {
    if (!detail) return;
    actionBusy = "checkout";
    try {
      const branch = await GitService.CheckoutPullRequest(root, detail.number);
      ide.notify(`Checked out PR #${detail.number} as '${branch}'`);
      await ide.refreshGit();
    } catch (err) {
      ide.notify(`Checkout failed: ${errText(err)}`);
      await ide.refreshGit();
    } finally {
      actionBusy = "";
    }
  }

  async function merge() {
    if (!detail) return;
    actionBusy = "merge";
    try {
      await GitService.MergePullRequest(root, detail.number, mergeMethod);
      ide.notify(`PR #${detail.number} merged (${mergeMethod})`);
      confirmMerge = false;
      await loadDetail();
      void loadList();
    } catch (err) {
      ide.notify(`Merge failed: ${errText(err)}`);
    } finally {
      actionBusy = "";
    }
  }

  async function postComment() {
    if (!detail || !commentText.trim()) return;
    actionBusy = "comment";
    try {
      await GitService.CommentOnPullRequest(root, detail.number, commentText);
      commentText = "";
      await loadDetail();
    } catch (err) {
      ide.notify(`Comment failed: ${errText(err)}`);
    } finally {
      actionBusy = "";
    }
  }

  async function saveToken() {
    actionBusy = "token";
    try {
      await GitService.SetGitHubToken(tokenInput.trim());
      tokenInput = "";
      await init();
    } catch (err) {
      ide.notify(`Token rejected: ${errText(err)}`);
    } finally {
      actionBusy = "";
    }
  }

  async function startCreate() {
    creating = true;
    selected = null;
    detail = null;
    newTitle = currentBranch
      .replace(/^[\w-]+\//, "")
      .replace(/[-_]+/g, " ")
      .trim();
    newBody = "";
    newDraft = false;
    if (!newBase) {
      try {
        newBase = await GitService.GetDefaultBranch(root);
      } catch {
        newBase = "main";
      }
    }
  }

  async function submitCreate() {
    actionBusy = "create";
    try {
      const pr = await GitService.CreatePullRequest(root, {
        base: newBase.trim(),
        head: currentBranch,
        title: newTitle,
        body: newBody,
        draft: newDraft,
      });
      creating = false;
      if (pr) {
        ide.notify(`Created PR #${pr.number}`);
        filter = "open";
        await loadList();
        await select(pr.number);
      }
    } catch (err) {
      ide.notify(`Could not create PR: ${errText(err)}. Is '${currentBranch}' pushed?`);
    } finally {
      actionBusy = "";
    }
  }

  function md(src: string): string {
    if (!src.trim()) return "";
    return sanitizeHtml(marked.parse(src, { async: false, gfm: true, breaks: true }) as string);
  }

  function onMdClick(e: MouseEvent) {
    const a = (e.target as HTMLElement)?.closest("a");
    if (!a) return;
    e.preventDefault();
    const href = a.getAttribute("href") ?? "";
    if (isExternalHttpUrl(href)) void ide.openExternalURL(href);
  }

  function ago(iso: string): string {
    const t = Date.parse(iso);
    if (!t) return "";
    const s = Math.max(0, (Date.now() - t) / 1000);
    if (s < 60) return "just now";
    if (s < 3600) return `${Math.floor(s / 60)}m ago`;
    if (s < 86400) return `${Math.floor(s / 3600)}h ago`;
    if (s < 86400 * 30) return `${Math.floor(s / 86400)}d ago`;
    return new Date(t).toLocaleDateString();
  }

  function checkIcon(status: string, conclusion: string): { icon: string; cls: string } {
    if (status !== "completed") return { icon: "●", cls: "pending" };
    if (conclusion === "success") return { icon: "✓", cls: "ok" };
    if (conclusion === "failure" || conclusion === "timed_out" || conclusion === "action_required")
      return { icon: "✕", cls: "fail" };
    return { icon: "–", cls: "neutral" };
  }

  function stateLabel(p: PullRequestSummary): string {
    if (p.state === "open" && p.draft) return "Draft";
    return p.state[0].toUpperCase() + p.state.slice(1);
  }

  function patchLineClass(line: string): string {
    if (line.startsWith("@@")) return "hunk";
    if (line.startsWith("+")) return "add";
    if (line.startsWith("-")) return "del";
    return "";
  }

  const checksSummary = $derived.by(() => {
    const c = detail?.checks ?? [];
    let ok = 0,
      fail = 0,
      pending = 0;
    for (const x of c) {
      const k = checkIcon(x.status, x.conclusion).cls;
      if (k === "ok") ok++;
      else if (k === "fail") fail++;
      else if (k === "pending") pending++;
    }
    return { ok, fail, pending, total: c.length };
  });
</script>

<div class="prs">
  {#if !root}
    <div class="empty">Pull requests are available for local Git projects.</div>
  {:else if auth && !auth.repoSlug}
    <div class="empty">{auth.error || "This project has no GitHub 'origin' remote."}</div>
  {:else if auth && (!auth.hasToken || (auth.error && !auth.login))}
    <div class="signin">
      <div class="signin-title">Connect GitHub to see pull requests for {auth.repoSlug}</div>
      {#if auth.error}<div class="err">{auth.error}</div>{/if}
      <p>
        The easiest way is the GitHub CLI: run <code>gh auth login</code> in a terminal, then press Retry.
        Or paste a personal access token (fine-grained, with Pull requests and Contents access). It is
        stored only on this Mac, in Scarp's config folder, readable by you alone.
      </p>
      <div class="row">
        <input
          type="password"
          placeholder="github_pat_…"
          bind:value={tokenInput}
          autocomplete="off"
          spellcheck="false"
        />
        <button
          type="button"
          class="btn primary"
          disabled={!tokenInput.trim() || actionBusy === "token"}
          onclick={() => void saveToken()}
        >
          Save token
        </button>
        <button type="button" class="btn" onclick={() => void init()}>Retry</button>
      </div>
    </div>
  {:else}
    <div class="list-col">
      <div class="list-bar">
        <div class="seg">
          {#each [["open", "Open"], ["mine", "Mine"], ["review", "Review"], ["closed", "Closed"]] as [f, label] (f)}
            <button
              type="button"
              class:active={filter === f}
              onclick={() => setFilter(f as Filter)}
            >
              {label}
            </button>
          {/each}
        </div>
        <button
          type="button"
          class="icon"
          title="Refresh"
          disabled={listBusy}
          onclick={() => void loadList()}
        >
          ⟳
        </button>
        <button
          type="button"
          class="icon"
          title="New pull request from '{currentBranch}'"
          onclick={() => void startCreate()}
        >
          ＋
        </button>
      </div>
      <div class="list">
        {#if listError}
          <div class="empty err">{listError}</div>
        {:else if listBusy && list.length === 0}
          <div class="empty">Loading…</div>
        {:else if list.length === 0}
          <div class="empty">No pull requests.</div>
        {:else}
          {#each list as p (p.number)}
            <button
              type="button"
              class="pr-row"
              class:sel={selected === p.number}
              onclick={() => void select(p.number)}
            >
              <span
                class="state st-{p.draft && p.state === 'open' ? 'draft' : p.state}"
                title={stateLabel(p)}
              >
                ●
              </span>
              <span class="pr-main">
                <span class="pr-title">{p.title}</span>
                <span class="pr-meta">
                  #{p.number} · {p.author} · {p.headRef} → {p.baseRef} · {ago(p.updatedAt)}
                </span>
              </span>
              {#if p.comments > 0}<span class="cmt">💬 {p.comments}</span>{/if}
            </button>
          {/each}
        {/if}
      </div>
      {#if auth?.login}
        <div class="who">Signed in as {auth.login} · {auth.repoSlug}</div>
      {/if}
    </div>

    <div class="detail-col">
      {#if creating}
        <div class="create">
          <div class="d-title">New pull request</div>
          <div class="d-sub">
            <code>{currentBranch || "?"}</code> →
            <input class="base" bind:value={newBase} spellcheck="false" />
          </div>
          <input class="title-in" placeholder="Title" bind:value={newTitle} />
          <textarea placeholder="Description (Markdown)" rows="8" bind:value={newBody}></textarea>
          <label class="chk">
            <input type="checkbox" bind:checked={newDraft} /> Create as draft
          </label>
          <div class="row">
            <button
              type="button"
              class="btn primary"
              disabled={!newTitle.trim() || !currentBranch || actionBusy === "create"}
              onclick={() => void submitCreate()}
            >
              Create pull request
            </button>
            <button type="button" class="btn" onclick={() => (creating = false)}>Cancel</button>
          </div>
          <div class="hint">
            Push the branch first; the PR is created on GitHub from the pushed branch.
          </div>
        </div>
      {:else if selected === null}
        <div class="empty">Select a pull request.</div>
      {:else if detailError}
        <div class="empty err">{detailError}</div>
      {:else if !detail}
        <div class="empty">{detailBusy ? "Loading…" : ""}</div>
      {:else}
        <div class="d-head">
          <div class="d-title">
            {detail.title} <span class="num">#{detail.number}</span>
          </div>
          <div class="d-sub">
            <span
              class="badge st-{detail.draft && detail.state === 'open' ? 'draft' : detail.state}"
            >
              {stateLabel(detail)}
            </span>
            <span>{detail.author}</span>
            <code>{detail.isFork ? `${detail.headRepo}:` : ""}{detail.headRef}</code> →
            <code>{detail.baseRef}</code>
            <span class="plus">+{detail.additions}</span><span class="minus">
              −{detail.deletions}
            </span>
            <span class="muted">{detail.changedFiles} files · {detail.commits} commits</span>
          </div>
          <div class="actions">
            <button
              type="button"
              class="btn"
              disabled={!!actionBusy}
              onclick={() => void checkout()}
            >
              {actionBusy === "checkout" ? "Checking out…" : "Checkout"}
            </button>
            <button type="button" class="btn" onclick={() => void ide.openExternalURL(detail!.url)}>
              Open on GitHub
            </button>
            {#if detail.state === "open"}
              {#if confirmMerge}
                <select bind:value={mergeMethod}>
                  <option value="squash">Squash and merge</option>
                  <option value="merge">Create a merge commit</option>
                  <option value="rebase">Rebase and merge</option>
                </select>
                <button
                  type="button"
                  class="btn danger"
                  disabled={!!actionBusy}
                  onclick={() => void merge()}
                >
                  {actionBusy === "merge" ? "Merging…" : "Confirm merge"}
                </button>
                <button type="button" class="btn" onclick={() => (confirmMerge = false)}>
                  Cancel
                </button>
              {:else}
                <button
                  type="button"
                  class="btn primary"
                  disabled={detail.draft || detail.mergeable === false}
                  title={detail.mergeable === false
                    ? `Not mergeable (${detail.mergeableState})`
                    : ""}
                  onclick={() => (confirmMerge = true)}
                >
                  Merge…
                </button>
              {/if}
            {/if}
            <button type="button" class="icon" title="Refresh" onclick={() => void loadDetail()}>
              ⟳
            </button>
          </div>
          <div class="tabs">
            <button
              type="button"
              class:active={tab === "overview"}
              onclick={() => (tab = "overview")}
            >
              Overview
            </button>
            <button type="button" class:active={tab === "files"} onclick={() => void showFiles()}>
              Files <span class="muted">{detail.changedFiles}</span>
            </button>
            <button
              type="button"
              class:active={tab === "comments"}
              onclick={() => (tab = "comments")}
            >
              Conversation <span class="muted">{detail.commentList?.length ?? 0}</span>
            </button>
          </div>
        </div>

        <div class="d-body">
          {#if tab === "overview"}
            {#if detail.checks?.length}
              <div class="sec">
                <div class="sec-title">
                  Checks
                  <span class="muted">
                    {checksSummary.ok} passed{checksSummary.fail
                      ? `, ${checksSummary.fail} failed`
                      : ""}{checksSummary.pending ? `, ${checksSummary.pending} running` : ""}
                  </span>
                </div>
                {#each detail.checks as c, ci (ci)}
                  {@const k = checkIcon(c.status, c.conclusion)}
                  <div class="check">
                    <span class="ck {k.cls}">{k.icon}</span>
                    <span>{c.name}</span>
                    <span class="muted">{c.status === "completed" ? c.conclusion : c.status}</span>
                    {#if c.url}
                      <button
                        type="button"
                        class="link"
                        onclick={() => void ide.openExternalURL(c.url)}
                      >
                        Details
                      </button>
                    {/if}
                  </div>
                {/each}
              </div>
            {/if}
            {#if detail.reviews?.length || detail.requestedReviewers?.length}
              <div class="sec">
                <div class="sec-title">Reviews</div>
                {#each (detail.reviews ?? []).filter((r) => r.state !== "COMMENTED") as r, ri (ri)}
                  <div class="check">
                    <span
                      class="ck {r.state === 'APPROVED'
                        ? 'ok'
                        : r.state === 'CHANGES_REQUESTED'
                          ? 'fail'
                          : 'neutral'}"
                    >
                      {r.state === "APPROVED" ? "✓" : r.state === "CHANGES_REQUESTED" ? "✕" : "–"}
                    </span>
                    <span>{r.author}</span>
                    <span class="muted">
                      {r.state.toLowerCase().replace("_", " ")} · {ago(r.submittedAt)}
                    </span>
                  </div>
                {/each}
                {#each detail.requestedReviewers ?? [] as rr (rr)}
                  <div class="check">
                    <span class="ck pending">●</span><span>{rr}</span><span class="muted">
                      review requested
                    </span>
                  </div>
                {/each}
              </div>
            {/if}
            <div class="sec">
              <div class="sec-title">Description</div>
              {#if detail.body.trim()}
                <div class="md" role="presentation" onclick={onMdClick}>
                  <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with DOMPurify -->
                  {@html md(detail.body)}
                </div>
              {:else}
                <div class="muted">No description.</div>
              {/if}
            </div>
          {:else if tab === "files"}
            {#if !files}
              <div class="empty">Loading…</div>
            {:else}
              {#each files as f (f.filename)}
                <button type="button" class="file-row" onclick={() => toggleFile(f.filename)}>
                  <span class="caret">{openFiles.has(f.filename) ? "▾" : "▸"}</span>
                  <span class="fstat fs-{f.status}">{f.status[0].toUpperCase()}</span>
                  <span class="fname">
                    {f.previousFilename ? `${f.previousFilename} → ` : ""}{f.filename}
                  </span>
                  <span class="plus">+{f.additions}</span><span class="minus">−{f.deletions}</span>
                </button>
                {#if openFiles.has(f.filename)}
                  {#if f.patch}
                    <pre class="patch">{#each f.patch.split("\n") as line, li (li)}<span
                          class={patchLineClass(line)}
                          >{line}
</span>{/each}</pre>
                    {#if f.patchTruncated}<div class="muted pad">Diff truncated.</div>{/if}
                  {:else}
                    <div class="muted pad">No textual diff (binary or too large).</div>
                  {/if}
                {/if}
              {/each}
            {/if}
          {:else}
            {#each detail.commentList ?? [] as c, ci (ci)}
              <div class="comment">
                <div class="c-head">
                  <b>{c.author}</b>
                  <span class="muted">{ago(c.createdAt)}</span>
                  {#if c.path}<code>{c.path}{c.line ? `:${c.line}` : ""}</code>{/if}
                </div>
                <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with DOMPurify -->
                <div class="md" role="presentation" onclick={onMdClick}>{@html md(c.body)}</div>
              </div>
            {:else}
              <div class="muted pad">No comments yet.</div>
            {/each}
            <div class="new-comment">
              <textarea rows="4" placeholder="Leave a comment (Markdown)" bind:value={commentText}
              ></textarea>
              <button
                type="button"
                class="btn primary"
                disabled={!commentText.trim() || actionBusy === "comment"}
                onclick={() => void postComment()}
              >
                Comment
              </button>
            </div>
          {/if}
        </div>
      {/if}
    </div>
  {/if}
</div>

<style>
  .prs {
    display: flex;
    height: 100%;
    min-height: 0;
    font-family: var(--font-ui);
    font-size: 12px;
    color: var(--text-primary);
  }
  .list-col {
    width: 38%;
    min-width: 260px;
    max-width: 480px;
    display: flex;
    flex-direction: column;
    border-right: 1px solid var(--border-subtle);
  }
  .list-bar {
    display: flex;
    align-items: center;
    gap: 4px;
    padding: 6px 8px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .seg {
    display: flex;
    flex: 1;
    gap: 2px;
  }
  .seg button,
  .tabs button {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font: inherit;
    padding: 3px 8px;
    border-radius: 4px;
    cursor: pointer;
  }
  .seg button.active {
    background: var(--bg-active);
    color: var(--text-bright);
  }
  .icon {
    border: none;
    background: transparent;
    color: var(--text-secondary);
    font-size: 14px;
    cursor: pointer;
    padding: 2px 6px;
    border-radius: 4px;
  }
  .icon:hover {
    background: var(--bg-hover);
  }
  .list {
    flex: 1;
    overflow: auto;
  }
  .pr-row {
    display: flex;
    align-items: flex-start;
    gap: 8px;
    width: 100%;
    padding: 6px 10px;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    border-bottom: 1px solid var(--border-subtle);
  }
  .pr-row:hover {
    background: var(--bg-hover);
  }
  .pr-row.sel {
    background: var(--bg-active);
  }
  .pr-main {
    display: flex;
    flex-direction: column;
    min-width: 0;
    flex: 1;
    gap: 2px;
  }
  .pr-title {
    color: var(--text-bright);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .pr-meta {
    color: var(--text-muted);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .cmt {
    color: var(--text-muted);
    font-size: 11px;
  }
  .state {
    font-size: 10px;
    margin-top: 2px;
  }
  .st-open {
    color: #61c97c;
  }
  .st-draft {
    color: #8b93a7;
  }
  .st-merged {
    color: #b38be0;
  }
  .st-closed {
    color: #f2777a;
  }
  .who {
    padding: 4px 10px;
    color: var(--text-muted);
    font-size: 11px;
    border-top: 1px solid var(--border-subtle);
  }
  .detail-col {
    flex: 1;
    min-width: 0;
    display: flex;
    flex-direction: column;
  }
  .d-head {
    padding: 8px 12px 0;
    border-bottom: 1px solid var(--border-subtle);
  }
  .d-title {
    font-size: 14px;
    font-weight: 600;
    color: var(--text-bright);
  }
  .num {
    color: var(--text-muted);
    font-weight: 400;
  }
  .d-sub {
    display: flex;
    align-items: center;
    flex-wrap: wrap;
    gap: 8px;
    margin-top: 4px;
    color: var(--text-secondary);
  }
  code {
    font-family: var(--font-mono);
    font-size: 11px;
    background: var(--bg-surface);
    padding: 0 4px;
    border-radius: 3px;
  }
  .badge {
    padding: 1px 8px;
    border-radius: 10px;
    border: 1px solid currentColor;
    font-weight: 600;
    font-size: 11px;
  }
  .plus {
    color: #61c97c;
    font-family: var(--font-mono);
  }
  .minus {
    color: #f2777a;
    font-family: var(--font-mono);
  }
  .muted {
    color: var(--text-muted);
  }
  .pad {
    padding: 6px 12px;
  }
  .actions {
    display: flex;
    align-items: center;
    gap: 6px;
    margin: 8px 0;
  }
  .actions select {
    background: var(--bg-surface);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 3px 4px;
  }
  .btn {
    border: 1px solid var(--border-strong);
    background: var(--bg-surface);
    color: var(--text-primary);
    font: inherit;
    padding: 4px 10px;
    border-radius: 4px;
    cursor: pointer;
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
  .btn.danger {
    background: #c94a4a;
    border-color: #c94a4a;
    color: #fff;
  }
  .tabs {
    display: flex;
    gap: 2px;
  }
  .tabs button {
    border-radius: 0;
    border-bottom: 2px solid transparent;
    padding: 5px 10px;
  }
  .tabs button.active {
    color: var(--text-bright);
    border-bottom-color: var(--accent);
  }
  .d-body {
    flex: 1;
    overflow: auto;
    min-height: 0;
  }
  .sec {
    padding: 8px 12px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .sec-title {
    font-weight: 600;
    margin-bottom: 6px;
    display: flex;
    gap: 8px;
  }
  .check {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 2px 0;
  }
  .ck {
    width: 14px;
    text-align: center;
    font-weight: 700;
  }
  .ck.ok {
    color: #61c97c;
  }
  .ck.fail {
    color: #f2777a;
  }
  .ck.pending {
    color: #e8a33d;
  }
  .ck.neutral {
    color: var(--text-muted);
  }
  .link {
    border: none;
    background: transparent;
    color: var(--accent-text, var(--accent));
    cursor: pointer;
    font: inherit;
    padding: 0;
  }
  .md {
    line-height: 1.55;
    user-select: text;
    overflow-wrap: anywhere;
  }
  .md :global(pre) {
    background: var(--bg-surface);
    padding: 8px;
    border-radius: 4px;
    overflow: auto;
  }
  .md :global(img) {
    max-width: 100%;
  }
  .md :global(a) {
    color: var(--accent-text, var(--accent));
  }
  .file-row {
    display: flex;
    align-items: center;
    gap: 8px;
    width: 100%;
    padding: 4px 12px;
    border: none;
    background: transparent;
    color: inherit;
    font: inherit;
    text-align: left;
    cursor: pointer;
    border-bottom: 1px solid var(--border-subtle);
  }
  .file-row:hover {
    background: var(--bg-hover);
  }
  .fname {
    flex: 1;
    font-family: var(--font-mono);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }
  .fstat {
    font-family: var(--font-mono);
    font-weight: 700;
    width: 12px;
  }
  .fs-added {
    color: #61c97c;
  }
  .fs-removed {
    color: #f2777a;
  }
  .fs-modified,
  .fs-changed {
    color: #e8a33d;
  }
  .fs-renamed {
    color: #5ab0f6;
  }
  .caret {
    color: var(--text-muted);
    width: 10px;
  }
  .patch {
    margin: 0;
    padding: 4px 0;
    font-family: var(--font-mono);
    font-size: 12px;
    line-height: 1.45;
    background: var(--bg-editor);
    overflow: auto;
    user-select: text;
  }
  .patch span {
    display: block;
    padding: 0 12px;
    white-space: pre;
  }
  .patch .add {
    background: rgba(97, 201, 124, 0.12);
  }
  .patch .del {
    background: rgba(242, 119, 122, 0.12);
  }
  .patch .hunk {
    color: #5ab0f6;
  }
  .comment {
    padding: 8px 12px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .c-head {
    display: flex;
    gap: 8px;
    align-items: center;
    margin-bottom: 4px;
  }
  .new-comment,
  .create {
    display: flex;
    flex-direction: column;
    gap: 8px;
    padding: 10px 12px;
  }
  .new-comment .btn {
    align-self: flex-end;
  }
  textarea,
  input:not([type="checkbox"]) {
    background: var(--bg-editor);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    font: inherit;
    padding: 5px 8px;
    resize: vertical;
  }
  .base {
    width: 140px;
    font-family: var(--font-mono);
  }
  .chk {
    display: flex;
    align-items: center;
    gap: 6px;
  }
  .row {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .row input {
    flex: 1;
    max-width: 360px;
  }
  .hint {
    color: var(--text-muted);
    font-size: 11px;
  }
  .signin {
    padding: 16px;
    max-width: 640px;
    line-height: 1.55;
  }
  .signin-title {
    font-size: 13px;
    font-weight: 600;
    color: var(--text-bright);
    margin-bottom: 6px;
  }
  .empty {
    padding: 14px;
    color: var(--text-muted);
  }
  .err {
    color: var(--red, #f2777a);
  }
</style>
