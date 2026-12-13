<script lang="ts">
  import { SvelteSet } from "svelte/reactivity";
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type {
    GitHubAuthStatus,
    PullRequestDetail,
    PullRequestFile,
    PullRequestMeta,
    PullRequestSummary,
  } from "../../../bindings/scarp/internal/git/models";
  import { isExternalHttpUrl } from "../security/sanitize";
  import { diffSelection, errText, loadPullRequestMeta, prMarkdown } from "../git/pullRequests";
  import PrPicker from "./PrPicker.svelte";
  import PullRequestCreate from "./PullRequestCreate.svelte";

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

  let creating = $state(false);
  let meta = $state<PullRequestMeta | null>(null);
  // Inline edits of the open PR.
  let editTitle = $state<string | null>(null);
  let editBody = $state<string | null>(null);
  let editBodyFrom = ""; // the description the edit started from (lost-update check)
  let editBodyConflict = $state(false);
  let editBase = $state<string | null>(null);

  const root = $derived(ide.activeProject?.remoteHost ? "" : (ide.activeProject?.info.root ?? ""));
  const currentBranch = $derived(ide.gitStatus?.branch ?? "");

  // The status bar's PR badge asks to show a PR.
  $effect(() => {
    const req = ide.pullRequestFocus;
    if (req && root && auth?.login) {
      ide.pullRequestFocus = null;
      if (req.create) startCreate();
      else if (req.number) void select(req.number);
    }
  });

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
    if (auth.repoSlug && auth.login) {
      void loadList();
      loadPullRequestMeta(root)
        .then((m) => (meta = m))
        .catch(() => (meta = null));
    }
  }

  async function chooseAccount() {
    const project = ide.activeProject;
    if (project && (await ide.ensureGitAccount(project))) await init();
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
    cancelEdits();
    await loadDetail();
  }

  function cancelEdits() {
    editTitle = null;
    editBody = null;
    editBodyConflict = false;
    editBase = null;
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

  function startCreate() {
    creating = true;
    selected = null;
    detail = null;
  }

  async function afterCreate(n: number) {
    creating = false;
    filter = "open";
    void ide.refreshBranchPullRequest(true);
    await loadList();
    await select(n);
  }

  async function update(
    what: string,
    u: {
      title?: string;
      body?: string;
      base?: string;
      state?: string;
      expectBody?: string;
      milestone?: number;
    },
  ): Promise<boolean> {
    if (!detail) return false;
    actionBusy = what;
    try {
      await GitService.UpdatePullRequest(root, detail.number, {
        title: u.title ?? null,
        body: u.body ?? null,
        base: u.base ?? null,
        state: u.state ?? null,
        expectBody: u.expectBody ?? null,
        milestone: u.milestone ?? null,
      });
      await loadDetail();
      void loadList();
      return true;
    } catch (err) {
      const msg = errText(err);
      if (what === "body" && msg.includes("changed on GitHub")) editBodyConflict = true;
      ide.notify(`Could not update PR #${detail.number}: ${msg}`);
      return false;
    } finally {
      actionBusy = "";
    }
  }

  async function saveTitle() {
    if (editTitle === null || !detail) return;
    if (editTitle.trim() === detail.title || (await update("title", { title: editTitle }))) {
      editTitle = null;
    }
  }

  function startEditBody() {
    if (!detail) return;
    editBody = detail.body;
    editBodyFrom = detail.body;
    editBodyConflict = false;
  }

  async function saveBody() {
    if (editBody === null) return;
    if (await update("body", { body: editBody, expectBody: editBodyFrom })) editBody = null;
  }

  /** Someone changed the description on GitHub: show theirs, keep ours in the editor. */
  async function reloadKeepingEdit() {
    await loadDetail();
    if (detail) editBodyFrom = detail.body;
    editBodyConflict = false;
  }

  async function saveBase() {
    if (editBase === null || !detail) return;
    if (editBase === detail.baseRef || (await update("base", { base: editBase }))) editBase = null;
  }

  async function setState(state: "open" | "closed") {
    await update(state === "open" ? "reopen" : "close", { state });
    void ide.refreshBranchPullRequest(true);
  }

  async function setDraft(draft: boolean) {
    if (!detail) return;
    actionBusy = "draft";
    try {
      await GitService.SetPullRequestDraft(root, detail.number, draft);
      await loadDetail();
      void loadList();
    } catch (err) {
      ide.notify(`Could not change PR #${detail.number}: ${errText(err)}`);
    } finally {
      actionBusy = "";
    }
  }

  async function editPeople(
    kind: "labels" | "assignees" | "reviewers",
    before: string[],
    after: string[],
  ) {
    if (!detail) return;
    const { add, remove } = diffSelection(before, after);
    if (!add.length && !remove.length) return;
    actionBusy = kind;
    try {
      await GitService.EditPullRequestPeople(root, detail.number, kind, add, remove);
    } catch (err) {
      ide.notify(`Could not update ${kind} of PR #${detail.number}: ${errText(err)}`);
    } finally {
      actionBusy = "";
      await loadDetail();
    }
  }

  async function setMilestone(v: string[]) {
    await update("milestone", { milestone: v.length ? Number(v[0]) : 0 });
  }

  const md = prMarkdown;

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

  const peopleOptions = $derived(
    (meta?.assignable ?? []).map((u) => ({ value: u.login, label: u.login })),
  );
  const labelOptions = $derived(
    (meta?.labels ?? []).map((l) => ({
      value: l.name,
      label: l.name,
      hint: l.description,
      color: l.color,
    })),
  );
  const milestoneOptions = $derived(
    (meta?.milestones ?? []).map((m) => ({ value: String(m.number), label: m.title })),
  );

  let baseChoices = $state<string[] | null>(null);
  async function startEditBase() {
    if (!detail) return;
    editBase = detail.baseRef;
    try {
      const branches = (await GitService.GetBranches(root)) ?? [];
      baseChoices = branches
        .filter((b) => b.isRemote && b.name.startsWith("origin/") && b.name !== "origin/HEAD")
        .map((b) => b.name.slice("origin/".length))
        .filter((b) => b !== detail?.headRef);
    } catch {
      baseChoices = [];
    }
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
  {:else if auth?.needsAccount}
    <div class="signin">
      <div class="signin-title">Choose the Git account for this project</div>
      <p>
        Pull requests are opened, commented and merged as the project's Git account, the same one
        that pushes. This project doesn't have one yet.
      </p>
      <div class="row">
        <button type="button" class="btn primary" onclick={() => void chooseAccount()}>
          Choose account…
        </button>
        <button type="button" class="btn" onclick={() => void init()}>Retry</button>
      </div>
    </div>
  {:else if auth?.account && !auth.login}
    <div class="signin">
      <div class="signin-title">GitHub access for {auth.repoSlug}</div>
      <div class="err">{auth.error}</div>
      <p>
        This project uses the Git account <b>{auth.account}</b>. Add a GitHub token to that account
        (with Pull requests and Contents access), or pick another account for the project.
      </p>
      <div class="row">
        <button type="button" class="btn primary" onclick={() => ide.openSettings("git")}>
          Open Git accounts
        </button>
        <button type="button" class="btn" onclick={() => void init()}>Retry</button>
      </div>
    </div>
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
        <div class="who">
          Signed in as {auth.login}{auth.account ? ` (account ${auth.account})` : ""} · {auth.repoSlug}
        </div>
      {/if}
    </div>

    <div class="detail-col">
      {#if creating}
        <PullRequestCreate
          {root}
          oncreated={(n) => void afterCreate(n)}
          onopen={(n) => void select(n)}
          oncancel={() => (creating = false)}
        />
      {:else if selected === null}
        <div class="empty">Select a pull request.</div>
      {:else if detailError}
        <div class="empty err">{detailError}</div>
      {:else if !detail}
        <div class="empty">{detailBusy ? "Loading…" : ""}</div>
      {:else}
        <div class="d-head">
          {#if editTitle !== null}
            <div class="row">
              <input
                class="title-edit"
                bind:value={editTitle}
                onkeydown={(e) => {
                  if (e.key === "Enter") void saveTitle();
                  if (e.key === "Escape") editTitle = null;
                }}
              />
              <button
                type="button"
                class="btn primary"
                disabled={!editTitle.trim() || actionBusy === "title"}
                onclick={() => void saveTitle()}
              >
                Save
              </button>
              <button type="button" class="btn" onclick={() => (editTitle = null)}>Cancel</button>
            </div>
          {:else}
            <div class="d-title">
              {detail.title} <span class="num">#{detail.number}</span>
              {#if detail.state === "open"}
                <button
                  type="button"
                  class="icon small"
                  title="Edit title"
                  onclick={() => (editTitle = detail!.title)}
                >
                  ✎
                </button>
              {/if}
            </div>
          {/if}
          <div class="d-sub">
            <span
              class="badge st-{detail.draft && detail.state === 'open' ? 'draft' : detail.state}"
            >
              {stateLabel(detail)}
            </span>
            <span>{detail.author}</span>
            <code>{detail.isFork ? `${detail.headRepo}:` : ""}{detail.headRef}</code> →
            {#if editBase !== null}
              <select bind:value={editBase}>
                {#each [detail.baseRef, ...(baseChoices ?? []).filter((b) => b !== detail!.baseRef)] as b (b)}
                  <option value={b}>{b}</option>
                {/each}
              </select>
              <button
                type="button"
                class="link"
                disabled={actionBusy === "base"}
                onclick={() => void saveBase()}
              >
                Save
              </button>
              <button type="button" class="link" onclick={() => (editBase = null)}>Cancel</button>
            {:else if detail.state === "open"}
              <button
                type="button"
                class="base-btn"
                title="Change the branch to merge into"
                onclick={() => void startEditBase()}
              >
                <code>{detail.baseRef}</code> ▾
              </button>
            {:else}
              <code>{detail.baseRef}</code>
            {/if}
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
            {#if detail.state === "open" && detail.draft}
              <button
                type="button"
                class="btn"
                disabled={!!actionBusy}
                title="Let reviewers know the pull request is ready"
                onclick={() => void setDraft(false)}
              >
                Ready for review
              </button>
            {/if}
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
            {#if detail.state === "open"}
              {#if !detail.draft}
                <button
                  type="button"
                  class="btn"
                  disabled={!!actionBusy}
                  title="Mark as work in progress; it can't be merged until it's ready again"
                  onclick={() => void setDraft(true)}
                >
                  Convert to draft
                </button>
              {/if}
              <button
                type="button"
                class="btn"
                disabled={!!actionBusy}
                title="Close without merging; it can be reopened later"
                onclick={() => void setState("closed")}
              >
                Close
              </button>
            {:else if detail.state === "closed"}
              <button
                type="button"
                class="btn"
                disabled={!!actionBusy}
                onclick={() => void setState("open")}
              >
                Reopen
              </button>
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
            <div class="ov">
              <div class="ov-main">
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
                        <span class="muted">
                          {c.status === "completed" ? c.conclusion : c.status}
                        </span>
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
                          {r.state === "APPROVED"
                            ? "✓"
                            : r.state === "CHANGES_REQUESTED"
                              ? "✕"
                              : "–"}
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
                  <div class="sec-title">
                    Description
                    {#if detail.state === "open" && editBody === null}
                      <button type="button" class="link" onclick={startEditBody}>Edit</button>
                    {/if}
                  </div>
                  {#if editBody !== null}
                    {#if editBodyConflict}
                      <div class="note warn">
                        Someone changed the description on GitHub while you were editing. Your text
                        is still here.
                        <button type="button" class="link" onclick={() => void reloadKeepingEdit()}>
                          Load their version
                        </button>
                        then save again to replace it with yours.
                      </div>
                    {/if}
                    <textarea rows="12" bind:value={editBody}></textarea>
                    <div class="row">
                      <button
                        type="button"
                        class="btn primary"
                        disabled={actionBusy === "body"}
                        onclick={() => void saveBody()}
                      >
                        Save
                      </button>
                      <button
                        type="button"
                        class="btn"
                        onclick={() => {
                          editBody = null;
                          editBodyConflict = false;
                        }}
                      >
                        Cancel
                      </button>
                    </div>
                  {:else if detail.body.trim()}
                    <div class="md" role="presentation" onclick={onMdClick}>
                      <!-- eslint-disable-next-line svelte/no-at-html-tags -- sanitized with DOMPurify -->
                      {@html md(detail.body)}
                    </div>
                  {:else}
                    <div class="muted">No description.</div>
                  {/if}
                </div>
              </div>
              <div class="ov-side">
                <PrPicker
                  title="Reviewers"
                  options={peopleOptions.filter((p) => p.value !== detail!.author)}
                  selected={detail.requestedReviewers ?? []}
                  disabled={!meta || detail.state !== "open" || actionBusy === "reviewers"}
                  emptyText="No reviewers"
                  onchange={(v) =>
                    void editPeople("reviewers", detail!.requestedReviewers ?? [], v)}
                />
                <PrPicker
                  title="Assignees"
                  options={peopleOptions}
                  selected={detail.assignees ?? []}
                  disabled={!meta?.canPush || actionBusy === "assignees"}
                  emptyText="No one"
                  quick={meta?.viewer
                    ? { label: "assign yourself", value: meta.viewer }
                    : undefined}
                  onchange={(v) => void editPeople("assignees", detail!.assignees ?? [], v)}
                />
                <PrPicker
                  title="Labels"
                  options={labelOptions}
                  selected={detail.labels ?? []}
                  disabled={!meta?.canPush || actionBusy === "labels"}
                  emptyText="None yet"
                  onchange={(v) => void editPeople("labels", detail!.labels ?? [], v)}
                />
                <PrPicker
                  title="Milestone"
                  single
                  options={milestoneOptions}
                  selected={detail.milestone ? [String(detail.milestone.number)] : []}
                  disabled={!meta?.canPush || actionBusy === "milestone"}
                  emptyText="No milestone"
                  onchange={(v) => void setMilestone(v)}
                />
              </div>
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
  .ov {
    display: flex;
    gap: 16px;
  }
  .ov-main {
    flex: 1;
    min-width: 0;
  }
  .ov-side {
    width: 190px;
    flex: none;
  }
  .title-edit {
    flex: 1;
    font-size: 13px;
  }
  .base-btn {
    border: none;
    background: transparent;
    color: inherit;
    padding: 0;
    font: inherit;
    cursor: pointer;
  }
  .base-btn:hover code {
    text-decoration: underline;
  }
  .icon.small {
    font-size: 11px;
    padding: 0 4px;
  }
  .note {
    padding: 6px 8px;
    margin-bottom: 6px;
    border-radius: 4px;
    border: 1px solid #b8892f;
    background: var(--bg-surface);
  }
  .new-comment {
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
  .row {
    display: flex;
    gap: 8px;
    align-items: center;
  }
  .row input {
    flex: 1;
    max-width: 360px;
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
