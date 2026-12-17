<script lang="ts">
  import { keys } from "../ui/keys";
  import RepoSwitcher from "./RepoSwitcher.svelte";
  import HooksOffNote from "../ui/HooksOffNote.svelte";
  import { ide } from "../state/ide.svelte";
  import type { FileChange } from "../../../bindings/scarp/internal/git/models";
  import FileIcon from "./FileIcon.svelte";
  import ContextMenu, { type ContextMenuItem } from "./ContextMenu.svelte";
  import GitStashesView from "./GitStashesView.svelte";
  import {
    commitCompletions,
    issueKeyFromBranch,
    scopesFromHistory,
    type Completion,
  } from "../git/commitMessage";

  let fileCtxMenu = $state<{ x: number; y: number; items: ContextMenuItem[] } | null>(null);

  function openFileMenu(e: MouseEvent, ch: FileChange, staged: boolean) {
    e.preventDefault();
    e.stopPropagation();
    const items: ContextMenuItem[] = [
      {
        label: "Open Diff",
        action: () => void ide.openWorkingDiff(ch.path, staged),
      },
      {
        label: staged ? "Unstage File" : "Stage File",
        action: () => (staged ? void ide.unstageFiles([ch.path]) : void ide.stageFiles([ch.path])),
      },
      { divider: true },
      {
        label: "Stash Only This File...",
        action: () => ide.openStashModal([ch.path]),
      },
      {
        label: "Copy File Patch",
        action: () => void ide.createAndCopyPatch([ch.path], staged),
      },
      {
        label: "Copy File Path",
        action: () => void navigator.clipboard.writeText(ch.path),
      },
    ];
    if (!staged) {
      items.push({ divider: true });
      items.push({
        label: "Rollback / Discard File",
        danger: true,
        action: () => void ide.discardFiles([ch.path]),
      });
    }
    fileCtxMenu = { x: e.clientX, y: e.clientY, items };
  }

  let status = $derived(ide.gitStatus);
  let changes = $derived(status?.changes ?? []);

  let conflictedFiles = $derived<FileChange[]>(changes.filter((c) => c.conflicted));
  let stagedFiles = $derived<FileChange[]>(
    changes.filter((c) => !c.conflicted && (c.staged === "full" || c.staged === "partial")),
  );
  let trackedChanges = $derived<FileChange[]>(
    changes.filter(
      (c) => !c.conflicted && !c.untracked && (c.staged === "none" || c.staged === "partial"),
    ),
  );
  let unversionedFiles = $derived<FileChange[]>(
    changes.filter((c) => !c.conflicted && c.untracked),
  );

  let groupByDir = $state(true);
  let openStaged = $state(true);
  let openTracked = $state(true);
  let openUnversioned = $state(true);
  let collapsedDirs = $state<Record<string, boolean>>({});

  let changeCount = $derived(changes.filter((c) => !c.conflicted).length);

  // "Create Branch Here" on a detached HEAD.
  let detachedBranchName = $state<string | null>(null);
  function createBranchHere() {
    const name = (detachedBranchName ?? "").trim();
    if (!name) return;
    detachedBranchName = null;
    void ide.createBranch(name, true, "");
  }

  function openMoreMenu(e: MouseEvent) {
    e.preventDefault();
    e.stopPropagation();
    const r = (e.currentTarget as HTMLElement).getBoundingClientRect();
    fileCtxMenu = {
      x: r.left,
      y: r.bottom + 2,
      items: [
        {
          label: "Stash Changes...",
          disabled: changeCount === 0,
          action: () => ide.openStashModal([]),
        },
        { label: "Show Stashes", action: () => ide.showStashes() },
        { divider: true },
        { label: "Copy Changes as Patch", action: () => void ide.copyChangesPatch() },
        { label: "Save Changes as Patch File...", action: () => void ide.saveChangesPatch() },
        { label: "Apply Patch...", action: () => ide.openPatchModal() },
      ],
    };
  }

  type DirBucket = {
    dir: string;
    files: FileChange[];
  };

  function fileName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx === -1 ? p : p.slice(idx + 1);
  }

  function dirName(p: string): string {
    const idx = p.lastIndexOf("/");
    return idx === -1 ? "" : p.slice(0, idx);
  }

  function groupFiles(files: FileChange[]): DirBucket[] {
    const map = new Map<string, FileChange[]>();
    for (const ch of files) {
      const dir = dirName(ch.path) || ".";
      const arr = map.get(dir);
      if (arr) {
        arr.push(ch);
      } else {
        map.set(dir, [ch]);
      }
    }
    return Array.from(map.entries())
      .sort(([a], [b]) => {
        if (a === ".") return -1;
        if (b === ".") return 1;
        return a.localeCompare(b);
      })
      .map(([dir, list]) => ({
        dir,
        files: [...list].sort((a, b) => fileName(a.path).localeCompare(fileName(b.path))),
      }));
  }

  let stagedBuckets = $derived(groupFiles(stagedFiles));
  let trackedBuckets = $derived(groupFiles(trackedChanges));
  let unversionedBuckets = $derived(groupFiles(unversionedFiles));

  function toggleDir(scope: string, dir: string) {
    const key = `${scope}:${dir}`;
    collapsedDirs = { ...collapsedDirs, [key]: !collapsedDirs[key] };
  }

  function isDirCollapsed(scope: string, dir: string): boolean {
    return !!collapsedDirs[`${scope}:${dir}`];
  }

  function statusLetter(ch: FileChange, staged: boolean): string {
    if (ch.conflicted) return "U";
    if (ch.untracked) return "?";
    return staged ? ch.indexStatus || "M" : ch.workStatus || "M";
  }

  function statusColor(letter: string): string {
    switch (letter) {
      case "A":
        return "var(--green)";
      case "?":
        return "#d47d6a";
      case "D":
        return "var(--red)";
      case "U":
        return "var(--red)";
      case "R":
      case "C":
        return "var(--purple)";
      default:
        return "var(--blue)";
    }
  }

  // Commit message completion (Settings → Git → Commit Message Completion).
  let msgEl: HTMLTextAreaElement | undefined = $state();
  let completion = $state<Completion | null>(null);
  let compIndex = $state(0);
  let msgScopes = $derived(
    scopesFromHistory((ide.activeProject?.gitLog ?? []).map((c) => c.subject)),
  );
  let msgBranch = $derived(ide.activeProject?.gitStatus?.branch ?? "");
  let msgIssueKey = $derived(
    issueKeyFromBranch(msgBranch, ide.gitFor(ide.activeProject).commitIssuePattern ?? ""),
  );
  let msgProblems = $derived(ide.commitMessageProblems(ide.activeProject?.commitMessage ?? ""));

  function updateCompletion() {
    if (
      !ide.settings.gitCommitCompletion ||
      !msgEl ||
      msgEl.selectionStart !== msgEl.selectionEnd
    ) {
      completion = null;
      return;
    }
    completion = commitCompletions(msgEl.value, msgEl.selectionStart, {
      scopes: msgScopes,
      issueKey: msgIssueKey,
      branch: msgBranch,
    });
    compIndex = 0;
  }

  function acceptCompletion(i: number) {
    const c = completion;
    const project = ide.activeProject;
    if (!c || !project || !msgEl) return;
    const item = c.items[i];
    const v = project.commitMessage;
    project.commitMessage = v.slice(0, c.from) + item.insert + v.slice(c.to);
    const caret = c.from + item.insert.length;
    completion = null;
    const el = msgEl;
    queueMicrotask(() => {
      el.focus();
      el.setSelectionRange(caret, caret);
    });
  }

  function handleCommitKeydown(e: KeyboardEvent) {
    if (completion && !e.metaKey && !e.ctrlKey) {
      const n = completion.items.length;
      if (e.key === "ArrowDown" || e.key === "ArrowUp") {
        e.preventDefault();
        compIndex = (compIndex + (e.key === "ArrowDown" ? 1 : n - 1)) % n;
        return;
      }
      if (e.key === "Enter" || e.key === "Tab") {
        e.preventDefault();
        acceptCompletion(compIndex);
        return;
      }
      if (e.key === "Escape") {
        e.preventDefault();
        e.stopPropagation();
        completion = null;
        return;
      }
    }
    if ((e.metaKey || e.ctrlKey) && e.key === "Enter") {
      e.preventDefault();
      void ide.commitChanges(e.shiftKey);
    }
  }

  async function rollbackAllTracked() {
    const paths = trackedChanges.map((c) => c.path);
    if (paths.length > 0) {
      await ide.discardFiles(paths);
    }
  }
</script>

{#snippet chevSvg(open: boolean)}
  <svg
    class="chev-svg"
    class:open
    viewBox="0 0 12 12"
    width="11"
    height="11"
    fill="none"
    stroke="currentColor"
    stroke-width="1.5"
  >
    <path d="M4.25 2.5 7.75 6l-3.5 3.5" stroke-linecap="round" stroke-linejoin="round" />
  </svg>
{/snippet}

{#snippet fileRow(ch: FileChange, staged: boolean, allowDiscard: boolean, indentLevel: 0 | 1 | 2)}
  {@const code = statusLetter(ch, staged)}
  {@const active =
    ide.activeDiff?.kind === "working" &&
    ide.activeDiff.relPath === ch.path &&
    ide.activeDiff.staged === staged}
  <div
    class="file-row"
    class:active
    class:indent-1={indentLevel === 1}
    class:indent-2={indentLevel === 2}
    role="button"
    tabindex="0"
    onclick={() => void ide.openWorkingDiff(ch.path, staged)}
    oncontextmenu={(e) => openFileMenu(e, ch, staged)}
    onkeydown={(e) => {
      if (e.key === "Enter") void ide.openWorkingDiff(ch.path, staged);
    }}
  >
    <input
      type="checkbox"
      checked={staged}
      onclick={(e) => e.stopPropagation()}
      onchange={() => {
        if (staged) {
          void ide.unstageFiles([ch.path]);
        } else {
          void ide.stageFiles([ch.path]);
        }
      }}
      title={staged ? "Unstage file" : "Stage file"}
    />
    <FileIcon name={fileName(ch.path)} size={15} />
    <span class="fname" style:color={statusColor(code)}>{fileName(ch.path)}</span>
    {#if !groupByDir && dirName(ch.path)}
      <span class="fdir">{dirName(ch.path)}</span>
    {/if}
    {#if allowDiscard}
      <div class="row-acts">
        <button
          type="button"
          class="ract"
          title="Rollback / Discard file"
          onclick={(e) => {
            e.stopPropagation();
            void ide.discardFiles([ch.path]);
          }}
        >
          ↺
        </button>
      </div>
    {/if}
    <span class="fcode" style:color={statusColor(code)}>{code}</span>
  </div>
{/snippet}

<div class="commit-panel">
  <div class="panel-header">
    {#if status?.isRepo}
      <div class="tabs" role="tablist">
        <button
          type="button"
          role="tab"
          class="tab"
          class:active={ide.commitPanelTab === "changes"}
          aria-selected={ide.commitPanelTab === "changes"}
          onclick={() => (ide.commitPanelTab = "changes")}
        >
          Changes
          {#if changeCount > 0}<span class="tab-cnt">{changeCount}</span>{/if}
        </button>
        <button
          type="button"
          role="tab"
          class="tab"
          class:active={ide.commitPanelTab === "stashes"}
          aria-selected={ide.commitPanelTab === "stashes"}
          title="Changes you put aside to work on later"
          onclick={() => (ide.commitPanelTab = "stashes")}
        >
          Stashes
          {#if ide.gitStashes.length > 0}<span class="tab-cnt">{ide.gitStashes.length}</span>{/if}
        </button>
      </div>
      <div class="tools">
        {#if ide.commitPanelTab === "changes"}
          <button
            type="button"
            class="ibtn"
            class:on={groupByDir}
            title={groupByDir ? "Group by Folder: On" : "Group by Folder: Off"}
            aria-label="Group by Folder"
            onclick={() => (groupByDir = !groupByDir)}
          >
            <svg viewBox="0 0 16 16" width="14" height="14" fill="none" stroke="currentColor">
              <path d="M2 3.5h4l1.2 1.5H14v7.5H2z" stroke-width="1.2" stroke-linejoin="round" />
            </svg>
          </button>
        {/if}
        <button
          type="button"
          class="ibtn"
          title="Stash and Patch Actions"
          aria-label="Stash and Patch Actions"
          onclick={openMoreMenu}
        >
          ⋯
        </button>
        <button
          type="button"
          class="ibtn"
          title="Refresh Git Status"
          aria-label="Refresh Git Status"
          onclick={() => void ide.refreshGit()}
        >
          ↻
        </button>
      </div>
    {:else}
      <span class="title">Commit</span>
    {/if}
  </div>
  <RepoSwitcher />

  {#if !ide.workspace}
    <div class="empty">Open a project to use Git.</div>
  {:else if !status?.isRepo}
    <div class="empty">
      <p><strong>{ide.workspace.name}</strong> is not a Git repository.</p>
      {#if !ide.activeProject?.remoteHost}
        <button type="button" class="init-btn" onclick={() => void ide.openInitGit()}>
          Initialize Git Repository…
        </button>
      {/if}
    </div>
  {:else}
    {#if ide.commitPanelTab === "stashes"}
      <GitStashesView {changeCount} />
    {:else}
      {#if status.state === "merging" || status.state === "rebasing" || status.state === "cherry-picking" || status.state === "reverting"}
        <div class="state-banner">
          <span>
            {status.state === "merging"
              ? "MERGE"
              : status.state === "rebasing"
                ? "REBASE"
                : status.state === "cherry-picking"
                  ? "CHERRY-PICK"
                  : "REVERT"} IN PROGRESS
          </span>
          <div class="sb-acts">
            {#if conflictedFiles.length > 0}
              <button
                type="button"
                class="sb-btn primary"
                onclick={() => ide.openConflictsDialog()}
              >
                Resolve...
              </button>
            {:else}
              <button
                type="button"
                class="sb-btn primary"
                disabled={ide.gitBusy}
                onclick={() =>
                  void (status.state === "merging" ? ide.completeMerge() : ide.continueOperation())}
              >
                {status.state === "merging" ? "Commit Merge" : "Continue"}
              </button>
            {/if}
            {#if status.state !== "merging"}
              <button
                type="button"
                class="sb-btn"
                disabled={ide.gitBusy}
                title="Drop the commit being applied and go on with the next one"
                onclick={() => void ide.skipOperation()}
              >
                Skip
              </button>
            {/if}
            <button
              type="button"
              class="sb-btn danger"
              onclick={() => void ide.abortCurrentOperation()}
            >
              Abort
            </button>
          </div>
        </div>
      {/if}

      {#if !status.hasRemote && !ide.activeProject?.remoteHost}
        <div class="remote-banner">
          <span>No remote yet: commits stay on this computer.</span>
          <span class="rb-acts">
            <button
              type="button"
              class="sb-btn"
              title="Create an empty repository on GitHub or Gitea and push there"
              onclick={() => ide.openCreateRemoteRepo()}
            >
              Create on GitHub…
            </button>
            <button type="button" class="sb-btn" onclick={() => void ide.openRemotesModal()}>
              Add Remote…
            </button>
          </span>
        </div>
      {/if}

      {#if status.detached && status.state === "normal"}
        <div class="state-banner detached-banner">
          {#if detachedBranchName === null}
            <span title="Commits made here belong to no branch and are easy to lose">
              NOT ON A BRANCH (DETACHED HEAD)
            </span>
            <div class="sb-acts">
              <button
                type="button"
                class="sb-btn primary"
                disabled={ide.gitBusy}
                onclick={() => (detachedBranchName = "")}
              >
                Create Branch Here...
              </button>
            </div>
          {:else}
            <!-- svelte-ignore a11y_autofocus -->
            <input
              class="sb-input"
              placeholder="New branch name"
              autofocus
              bind:value={detachedBranchName}
              onkeydown={(e) => {
                if (e.key === "Enter") createBranchHere();
                else if (e.key === "Escape") detachedBranchName = null;
              }}
            />
            <div class="sb-acts">
              <button
                type="button"
                class="sb-btn primary"
                disabled={!detachedBranchName.trim()}
                onclick={createBranchHere}
              >
                Create
              </button>
              <button type="button" class="sb-btn" onclick={() => (detachedBranchName = null)}>
                Cancel
              </button>
            </div>
          {/if}
        </div>
      {/if}

      <div class="changes-scroll">
        {#if conflictedFiles.length > 0}
          <div class="group">
            <div class="group-hdr">
              <span class="group-title conflict-title">
                Merge Conflicts <span class="cnt">{conflictedFiles.length}</span>
              </span>
            </div>
            {#each conflictedFiles as ch (ch.path + ":conflict")}
              {@const active = ide.activeConflict?.relPath === ch.path}
              <div
                class="file-row"
                class:active
                role="button"
                tabindex="0"
                onclick={() => void ide.openConflictMerge(ch.path)}
                onkeydown={(e) => {
                  if (e.key === "Enter") void ide.openConflictMerge(ch.path);
                }}
              >
                <span class="fcode" style:color="var(--red)" style:margin-left="0">!</span>
                <span class="fname" style:color="var(--red)">{fileName(ch.path)}</span>
                {#if dirName(ch.path)}
                  <span class="fdir">{dirName(ch.path)}</span>
                {/if}
                <span class="resolve-tag">3-Way</span>
              </div>
            {/each}
          </div>
        {/if}

        <!-- Staged Changes -->
        {#if stagedFiles.length > 0}
          <div class="group">
            <div class="group-hdr">
              <button
                type="button"
                class="chev-btn"
                onclick={() => (openStaged = !openStaged)}
                aria-label="Toggle Staged Changes"
              >
                {@render chevSvg(openStaged)}
              </button>
              <input
                type="checkbox"
                checked={true}
                onchange={() => void ide.unstageAll()}
                title="Unstage all files"
              />
              <button type="button" class="group-toggle" onclick={() => (openStaged = !openStaged)}>
                <span class="group-title">
                  Staged Changes <span class="cnt">{stagedFiles.length}</span>
                </span>
              </button>
              <button
                type="button"
                class="gact"
                onclick={() => void ide.unstageAll()}
                title="Unstage All"
              >
                Unstage All
              </button>
            </div>

            {#if openStaged}
              {#if groupByDir}
                {#each stagedBuckets as bucket (bucket.dir)}
                  {@const collapsed = isDirCollapsed("staged", bucket.dir)}
                  {#if bucket.dir !== "."}
                    <div class="dir-row">
                      <button
                        type="button"
                        class="chev-btn"
                        onclick={() => toggleDir("staged", bucket.dir)}
                        aria-label="Toggle folder"
                      >
                        {@render chevSvg(!collapsed)}
                      </button>
                      <input
                        type="checkbox"
                        checked={true}
                        onchange={() => void ide.unstageFiles(bucket.files.map((f) => f.path))}
                        title="Unstage directory"
                      />
                      <FileIcon name={bucket.dir} isDir={true} open={!collapsed} size={15} />
                      <button
                        type="button"
                        class="dir-name"
                        onclick={() => toggleDir("staged", bucket.dir)}
                      >
                        {bucket.dir} <span class="dcnt">{bucket.files.length}</span>
                      </button>
                    </div>
                  {/if}
                  {#if !collapsed || bucket.dir === "."}
                    {#each bucket.files as ch (ch.path + ":staged")}
                      {@render fileRow(ch, true, false, bucket.dir !== "." ? 2 : 1)}
                    {/each}
                  {/if}
                {/each}
              {:else}
                {#each stagedFiles as ch (ch.path + ":staged")}
                  {@render fileRow(ch, true, false, 0)}
                {/each}
              {/if}
            {/if}
          </div>
        {/if}

        <!-- Tracked Changes -->
        <div class="group">
          <div class="group-hdr">
            <button
              type="button"
              class="chev-btn"
              onclick={() => (openTracked = !openTracked)}
              aria-label="Toggle Changes"
            >
              {@render chevSvg(openTracked)}
            </button>
            <input
              type="checkbox"
              checked={false}
              disabled={trackedChanges.length === 0}
              onchange={() => void ide.stageFiles(trackedChanges.map((c) => c.path))}
              title="Stage all tracked changes"
            />
            <button type="button" class="group-toggle" onclick={() => (openTracked = !openTracked)}>
              <span class="group-title">
                Changes <span class="cnt">{trackedChanges.length}</span>
              </span>
            </button>
            {#if trackedChanges.length > 0}
              <div class="gacts">
                <button
                  type="button"
                  class="gact"
                  onclick={() => void rollbackAllTracked()}
                  title="Rollback all tracked changes"
                >
                  Rollback
                </button>
                <button
                  type="button"
                  class="gact"
                  onclick={() => void ide.stageFiles(trackedChanges.map((c) => c.path))}
                  title="Stage all tracked changes"
                >
                  Stage All
                </button>
              </div>
            {/if}
          </div>

          {#if stagedFiles.length === 0 && trackedChanges.length === 0 && unversionedFiles.length === 0}
            <div class="clean-msg">Working tree clean.</div>
          {:else if openTracked}
            {#if groupByDir}
              {#each trackedBuckets as bucket (bucket.dir)}
                {@const collapsed = isDirCollapsed("tracked", bucket.dir)}
                {#if bucket.dir !== "."}
                  <div class="dir-row">
                    <button
                      type="button"
                      class="chev-btn"
                      onclick={() => toggleDir("tracked", bucket.dir)}
                      aria-label="Toggle folder"
                    >
                      {@render chevSvg(!collapsed)}
                    </button>
                    <input
                      type="checkbox"
                      checked={false}
                      onchange={() => void ide.stageFiles(bucket.files.map((f) => f.path))}
                      title="Stage directory"
                    />
                    <FileIcon name={bucket.dir} isDir={true} open={!collapsed} size={15} />
                    <button
                      type="button"
                      class="dir-name"
                      onclick={() => toggleDir("tracked", bucket.dir)}
                    >
                      {bucket.dir} <span class="dcnt">{bucket.files.length}</span>
                    </button>
                  </div>
                {/if}
                {#if !collapsed || bucket.dir === "."}
                  {#each bucket.files as ch (ch.path + ":tracked")}
                    {@render fileRow(ch, false, true, bucket.dir !== "." ? 2 : 1)}
                  {/each}
                {/if}
              {/each}
            {:else}
              {#each trackedChanges as ch (ch.path + ":tracked")}
                {@render fileRow(ch, false, true, 0)}
              {/each}
            {/if}
          {/if}
        </div>

        <!-- Unversioned Files (separate section) -->
        {#if unversionedFiles.length > 0}
          <div class="group">
            <div class="group-hdr">
              <button
                type="button"
                class="chev-btn"
                onclick={() => (openUnversioned = !openUnversioned)}
                aria-label="Toggle Unversioned Files"
              >
                {@render chevSvg(openUnversioned)}
              </button>
              <input
                type="checkbox"
                checked={false}
                onchange={() => void ide.stageFiles(unversionedFiles.map((c) => c.path))}
                title="Stage all unversioned files"
              />
              <button
                type="button"
                class="group-toggle"
                onclick={() => (openUnversioned = !openUnversioned)}
              >
                <span class="group-title unversioned-title">
                  Unversioned Files <span class="cnt">{unversionedFiles.length}</span>
                </span>
              </button>
              <button
                type="button"
                class="gact"
                onclick={() => void ide.stageFiles(unversionedFiles.map((c) => c.path))}
                title="Stage all unversioned files"
              >
                Add All
              </button>
            </div>

            {#if openUnversioned}
              {#if groupByDir}
                {#each unversionedBuckets as bucket (bucket.dir)}
                  {@const collapsed = isDirCollapsed("unv", bucket.dir)}
                  {#if bucket.dir !== "."}
                    <div class="dir-row">
                      <button
                        type="button"
                        class="chev-btn"
                        onclick={() => toggleDir("unv", bucket.dir)}
                        aria-label="Toggle folder"
                      >
                        {@render chevSvg(!collapsed)}
                      </button>
                      <input
                        type="checkbox"
                        checked={false}
                        onchange={() => void ide.stageFiles(bucket.files.map((f) => f.path))}
                        title="Stage directory"
                      />
                      <FileIcon name={bucket.dir} isDir={true} open={!collapsed} size={15} />
                      <button
                        type="button"
                        class="dir-name"
                        onclick={() => toggleDir("unv", bucket.dir)}
                      >
                        {bucket.dir} <span class="dcnt">{bucket.files.length}</span>
                      </button>
                    </div>
                  {/if}
                  {#if !collapsed || bucket.dir === "."}
                    {#each bucket.files as ch (ch.path + ":unv")}
                      {@render fileRow(ch, false, true, bucket.dir !== "." ? 2 : 1)}
                    {/each}
                  {/if}
                {/each}
              {:else}
                {#each unversionedFiles as ch (ch.path + ":unv")}
                  {@render fileRow(ch, false, true, 0)}
                {/each}
              {/if}
            {/if}
          </div>
        {/if}
      </div>

      <!-- Bottom Commit composer -->
      {#if ide.activeProject}
        <div class="composer">
          <div class="amend-line">
            <label class="amend-row">
              <input type="checkbox" bind:checked={ide.activeProject.commitAmend} />
              <span>Amend</span>
            </label>
            <HooksOffNote action="commit" />
          </div>

          <div class="msg-wrap">
            <textarea
              bind:this={msgEl}
              bind:value={ide.activeProject.commitMessage}
              placeholder={keys("Commit message... (⌘Enter to commit)")}
              rows="4"
              oninput={updateCompletion}
              onblur={() => (completion = null)}
              onkeydown={handleCommitKeydown}></textarea>
            {#if completion}
              <div class="msg-complete" role="listbox">
                {#each completion.items as it, i (it.label)}
                  <button
                    type="button"
                    role="option"
                    aria-selected={i === compIndex}
                    class:active={i === compIndex}
                    onmousedown={(e) => {
                      e.preventDefault();
                      acceptCompletion(i);
                    }}
                  >
                    <span class="mc-label">{it.label}</span>
                    <span class="mc-detail">{it.detail}</span>
                  </button>
                {/each}
              </div>
            {/if}
          </div>
          {#if msgProblems.length}
            <ul
              class="msg-problems"
              class:block={ide.gitFor(ide.activeProject).commitConvention === "block"}
            >
              {#each msgProblems as p (p)}<li>{p}</li>{/each}
            </ul>
          {/if}

          <div class="commit-btns">
            <button
              type="button"
              class="cbtn primary"
              disabled={ide.gitBusy || (stagedFiles.length === 0 && !ide.activeProject.commitAmend)}
              onclick={() => void ide.commitChanges(false)}
            >
              Commit
            </button>
            <button
              type="button"
              class="cbtn"
              disabled={ide.gitBusy || (stagedFiles.length === 0 && !ide.activeProject.commitAmend)}
              onclick={() => void ide.commitChanges(true)}
            >
              Commit &amp; Push
            </button>
          </div>
        </div>
      {/if}
    {/if}
  {/if}
</div>

{#if fileCtxMenu}
  <ContextMenu
    x={fileCtxMenu.x}
    y={fileCtxMenu.y}
    items={fileCtxMenu.items}
    onClose={() => (fileCtxMenu = null)}
  />
{/if}

<style>
  .commit-panel {
    width: 100%;
    height: 100%;
    display: flex;
    flex-direction: column;
    background: var(--bg-surface);
    overflow: hidden;
  }

  .panel-header {
    height: 31px;
    padding: 0 8px 0 10px;
    display: flex;
    align-items: center;
    justify-content: space-between;
    border-bottom: 1px solid var(--border-subtle);
    flex-shrink: 0;
  }

  .title {
    font-size: 11px;
    font-weight: 600;
    letter-spacing: 0.05em;
    text-transform: uppercase;
    color: var(--text-secondary);
  }

  .tools {
    display: flex;
    align-items: center;
    gap: 4px;
  }

  .tabs {
    display: flex;
    align-items: stretch;
    height: 100%;
    gap: 2px;
    margin-left: -4px;
  }

  .tab {
    display: inline-flex;
    align-items: center;
    gap: 5px;
    padding: 0 6px;
    font-size: 12px;
    color: var(--text-muted);
    border-bottom: 2px solid transparent;
    margin-bottom: -1px;
  }

  .tab:hover {
    color: var(--text-primary);
  }

  .tab.active {
    color: var(--text-primary);
    border-bottom-color: var(--accent);
  }

  .tab-cnt {
    font-size: 10.5px;
    padding: 0 5px;
    border-radius: 8px;
    background: var(--bg-hover);
    color: var(--text-secondary);
  }

  .ibtn {
    width: 22px;
    height: 22px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    border-radius: 3px;
    font-size: 13px;
    color: var(--text-muted);
  }

  .ibtn:hover {
    background: var(--bg-hover);
    color: var(--text-primary);
  }

  .ibtn.on {
    color: var(--accent-text);
  }

  .changes-scroll {
    flex: 1;
    min-height: 0;
    overflow-y: auto;
    padding: 6px 0;
  }

  .group {
    margin-bottom: 8px;
  }

  .group-hdr {
    height: 26px;
    padding: 0 8px 0 6px;
    display: flex;
    align-items: center;
    gap: 6px;
  }

  .group-hdr:hover {
    background: color-mix(in srgb, var(--text-primary) 2.5%, transparent);
  }

  .group-toggle {
    flex: 1;
    min-width: 0;
    display: inline-flex;
    align-items: center;
    justify-content: flex-start;
    gap: 4px;
    padding: 1px 2px;
    border-radius: 2px;
    color: var(--text-secondary);
    text-align: left;
  }

  .group-toggle:hover {
    color: var(--text-primary);
  }

  .chev-btn {
    width: 15px;
    height: 18px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    color: var(--text-muted);
    flex-shrink: 0;
    border-radius: 2px;
  }

  .chev-btn:hover {
    color: var(--text-primary);
    background: color-mix(in srgb, var(--text-primary) 6%, transparent);
  }

  .chev-svg {
    transition: transform 0.1s ease;
  }

  .chev-svg.open {
    transform: rotate(90deg);
  }

  .group-title {
    font-size: 11.5px;
    font-weight: 600;
    color: var(--text-secondary);
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }

  .unversioned-title {
    color: var(--red);
  }

  .cnt {
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 500;
    color: var(--text-muted);
  }

  .gacts {
    display: inline-flex;
    align-items: center;
    gap: 2px;
    flex-shrink: 0;
  }

  .gact {
    font-size: 10.5px;
    color: var(--accent-text);
    padding: 1px 5px;
    border-radius: 2px;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .gact:hover {
    background: var(--accent-soft);
  }

  .dir-row {
    height: 25px;
    padding: 0 8px 0 22px;
    display: flex;
    align-items: center;
    gap: 7px;
    font-size: 12px;
    color: var(--text-secondary);
  }

  .dir-row:hover {
    background: var(--bg-hover);
  }

  .dir-name {
    flex: 1;
    min-width: 0;
    text-align: left;
    font-size: 12px;
    color: var(--text-secondary);
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .dcnt {
    margin-left: 5px;
    font-family: var(--font-mono);
    font-size: 10.5px;
    color: var(--text-muted);
  }

  .file-row {
    height: 25px;
    padding: 0 8px 0 27px;
    display: flex;
    align-items: center;
    gap: 7px;
    cursor: var(--cursor-action);
    font-size: 12px;
  }

  .file-row.indent-1 {
    padding-left: 44px;
  }

  .file-row.indent-2 {
    padding-left: 62px;
  }

  .file-row:hover {
    background: var(--bg-hover);
  }

  .file-row.active {
    background: var(--bg-active);
  }

  .file-row input[type="checkbox"] {
    margin: 0;
    accent-color: var(--accent);
    cursor: var(--cursor-action);
    flex-shrink: 0;
  }

  .fname {
    font-weight: 500;
    white-space: nowrap;
    flex-shrink: 0;
  }

  .fdir {
    color: var(--text-muted);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
    flex: 1;
    min-width: 0;
  }

  .row-acts {
    display: none;
    margin-left: auto;
  }

  .file-row:hover .row-acts {
    display: inline-flex;
  }

  .ract {
    width: 18px;
    height: 18px;
    border-radius: 2px;
    font-size: 11px;
    color: var(--text-muted);
  }

  .ract:hover {
    background: color-mix(in srgb, var(--text-primary) 8%, transparent);
    color: var(--text-primary);
  }

  .fcode {
    margin-left: auto;
    font-family: var(--font-mono);
    font-size: 10.5px;
    font-weight: 600;
    flex-shrink: 0;
  }

  .file-row:hover .row-acts + .fcode {
    margin-left: 4px;
  }

  .clean-msg,
  .empty {
    padding: 16px 12px;
    color: var(--text-muted);
    font-size: 12px;
  }

  .empty p {
    margin: 0;
  }

  .init-btn {
    margin-top: 10px;
    padding: 4px 10px;
    font-size: 12px;
    border-radius: var(--radius-sm);
    border: 1px solid var(--accent);
    background: var(--accent);
    color: var(--on-accent);
    cursor: var(--cursor-action);
  }

  .rb-acts {
    display: flex;
    gap: 4px;
  }

  .remote-banner {
    padding: 6px 8px;
    background: var(--bg-active);
    border-bottom: 1px solid var(--border-subtle);
    display: flex;
    flex-direction: column;
    align-items: flex-start;
    gap: 5px;
    font-size: 11px;
    color: var(--text-secondary);
  }

  .state-banner {
    padding: 5px 8px;
    background: color-mix(in srgb, var(--red) 14%, transparent);
    border-bottom: 1px solid color-mix(in srgb, var(--red) 32%, transparent);
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 8px;
    font-size: 10.5px;
    font-weight: 600;
    letter-spacing: 0.04em;
    color: var(--red);
    flex-shrink: 0;
  }

  .detached-banner {
    background: color-mix(in srgb, var(--yellow) 14%, transparent);
    border-bottom-color: color-mix(in srgb, var(--yellow) 32%, transparent);
    color: var(--yellow);
    gap: 6px;
  }

  .sb-input {
    flex: 1;
    min-width: 0;
    height: 19px;
    padding: 0 6px;
    font-size: 11px;
    background: var(--bg-input);
    border: 1px solid var(--border-strong);
    border-radius: 2px;
    color: var(--text-primary);
  }

  .sb-acts {
    display: flex;
    gap: 4px;
    flex-shrink: 0;
  }

  .sb-btn {
    height: 19px;
    white-space: nowrap;
    padding: 0 7px;
    border-radius: 2px;
    font-size: 10.5px;
    font-weight: 500;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .sb-btn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
  }

  .sb-btn.danger {
    color: var(--red);
    border-color: color-mix(in srgb, var(--red) 45%, transparent);
  }

  .conflict-title {
    color: var(--red);
  }

  .resolve-tag {
    margin-left: auto;
    font-size: 10px;
    font-family: var(--font-mono);
    padding: 0 5px;
    border-radius: 2px;
    background: color-mix(in srgb, var(--red) 20%, transparent);
    color: var(--red);
  }

  .msg-wrap {
    position: relative;
    display: flex;
    flex-direction: column;
  }

  .msg-complete {
    position: absolute;
    left: 0;
    right: 0;
    bottom: calc(100% + 2px);
    z-index: 20;
    max-height: 220px;
    overflow: auto;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    border-radius: 4px;
    padding: 2px 0;
    box-shadow: 0 4px 14px rgba(0, 0, 0, 0.3);
  }

  .msg-complete button {
    display: flex;
    width: 100%;
    gap: 10px;
    align-items: baseline;
    padding: 3px 8px;
    background: none;
    border: none;
    text-align: left;
    color: var(--text-primary);
    font-size: 12px;
    cursor: var(--cursor-action);
  }

  .msg-complete button.active {
    background: color-mix(in srgb, var(--accent) 22%, transparent);
  }

  .mc-label {
    font-family: var(--font-mono);
  }

  .mc-detail {
    color: var(--text-muted);
    font-size: 11px;
    overflow: hidden;
    text-overflow: ellipsis;
    white-space: nowrap;
  }

  .msg-problems {
    margin: 0;
    padding: 0 0 0 14px;
    font-size: 11px;
    line-height: 1.4;
    color: var(--yellow);
  }

  .msg-problems.block {
    color: var(--red);
  }

  .composer {
    border-top: 1px solid var(--border-subtle);
    padding: 8px;
    display: flex;
    flex-direction: column;
    gap: 7px;
    background: var(--bg-bar);
    flex-shrink: 0;
  }

  .amend-row {
    display: inline-flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
    width: fit-content;
  }

  .amend-row input {
    margin: 0;
    accent-color: var(--accent);
  }

  textarea {
    width: 100%;
    resize: vertical;
    min-height: 68px;
    max-height: 180px;
    padding: 7px 8px;
    background: var(--bg-editor);
    border: 1px solid var(--border-subtle);
    border-radius: var(--radius-sm);
    font-size: 12px;
    line-height: 1.45;
    outline: none;
    -webkit-user-select: text;
    user-select: text;
  }

  textarea:focus {
    border-color: var(--accent);
  }

  .amend-line {
    display: flex;
    align-items: center;
    justify-content: space-between;
    gap: 6px;
  }

  .commit-btns {
    display: grid;
    grid-template-columns: 1fr 1fr;
    gap: 6px;
  }

  .cbtn {
    height: 26px;
    border-radius: var(--radius-sm);
    font-size: 11.5px;
    font-weight: 500;
    background: var(--bg-elevated);
    border: 1px solid var(--border-strong);
    color: var(--text-primary);
  }

  .cbtn:hover:not(:disabled) {
    background: var(--bg-hover);
  }

  .cbtn.primary {
    background: var(--accent-fill);
    border-color: transparent;
    color: var(--on-accent);
  }

  .cbtn.primary:hover:not(:disabled) {
    background: var(--accent-fill);
  }

  .cbtn:disabled {
    opacity: 0.6;
    cursor: default;
  }

  /* A faded accent fill hides its label; a disabled primary looks like a
     plain button instead. */
  .cbtn.primary:disabled {
    opacity: 1;
    background: var(--bg-hover);
    border-color: var(--border-subtle);
    color: var(--text-muted);
  }
</style>
