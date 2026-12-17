<script lang="ts">
  import { ide } from "../state/ide.svelte";
  import * as GitService from "../../../bindings/scarp/internal/git/service";
  import type { PullRequestDetail } from "../../../bindings/scarp/internal/git/models";
  import { errText } from "../git/pullRequests";

  interface Props {
    root: string;
    detail: PullRequestDetail;
    onupdated: () => void;
    onmerged: () => void;
  }

  let { root, detail, onupdated, onmerged }: Props = $props();

  const ms = $derived(detail.mergeStatus ?? null);
  const blockers = $derived(ms?.blockers ?? []);
  const errorBlockers = $derived(blockers.filter((b) => b.severity === "error"));
  const hasConflicts = $derived(
    blockers.some((b) => b.code === "conflicts") || detail.mergeable === false,
  );
  const isBehind = $derived(blockers.some((b) => b.code === "behind"));
  const allowMerge = $derived(ms ? ms.allowMergeCommit : true);
  const allowSquash = $derived(ms ? ms.allowSquashMerge : true);
  const allowRebase = $derived(ms ? ms.allowRebaseMerge : true);

  let method = $state<"squash" | "merge" | "rebase">("squash");
  let expanded = $state(false);
  let commitTitle = $state("");
  let commitMessage = $state("");
  let deleteBranch = $state(false);
  let busy = $state("");
  let error = $state("");

  // Reset form defaults whenever the user switches to a different PR.
  let lastPr = -1;
  $effect(() => {
    if (detail.number !== lastPr) {
      lastPr = detail.number;
      expanded = false;
      error = "";
      commitTitle = `${detail.title} (#${detail.number})`;
      commitMessage = "";
      deleteBranch = !detail.isFork && (ms?.deleteBranchOnMerge ?? true);
      if (allowSquash) method = "squash";
      else if (allowMerge) method = "merge";
      else if (allowRebase) method = "rebase";
    }
  });

  const canMergeNow = $derived(
    !detail.draft &&
      !hasConflicts &&
      detail.state === "open" &&
      (errorBlockers.length === 0 || !!ms?.viewerCanMergeAsAdmin),
  );

  const tone = $derived.by(() => {
    if (ms?.autoMerge) return "auto";
    if (hasConflicts || errorBlockers.length > 0) return "blocked";
    if (blockers.length > 0) return "warn";
    return "ready";
  });

  const headline = $derived.by(() => {
    if (ms?.autoMerge) {
      return `Auto-merge enabled (${ms.autoMerge.mergeMethod.toLowerCase()})${ms.autoMerge.enabledBy ? ` by @${ms.autoMerge.enabledBy}` : ""}`;
    }
    if (hasConflicts) return `Conflicts with ${detail.baseRef} must be resolved`;
    if (errorBlockers.length > 0) return "Merging is blocked";
    if (blockers.length > 0) return "Mergeable with warnings";
    return "Ready to merge";
  });

  async function doMerge() {
    if (busy) return;
    busy = "merge";
    error = "";
    try {
      const res = await GitService.MergePullRequestWithOptions(root, detail.number, {
        method,
        commitTitle: method === "rebase" ? "" : commitTitle,
        commitMessage: method === "rebase" ? "" : commitMessage,
        sha: detail.headSha || "",
        deleteBranch: !detail.isFork && deleteBranch,
        headRef: detail.headRef,
        baseRef: detail.baseRef,
        isFork: detail.isFork,
      });
      const branchNote = res?.branchDeleted
        ? ` · deleted ${detail.headRef}`
        : res?.branchDeleteError
          ? ` (branch not deleted: ${res.branchDeleteError})`
          : "";
      ide.pushNotification({
        type: "success",
        group: "Pull Requests",
        title: `PR #${detail.number} merged (${method})`,
        body: `${detail.title}${branchNote}`,
      });
      expanded = false;
      void ide.refreshBranchPullRequest(true);
      await ide.refreshGit();
      onmerged();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function updateBranch(updMethod: "merge" | "rebase") {
    if (busy) return;
    busy = `update:${updMethod}`;
    error = "";
    try {
      const res = await GitService.UpdatePullRequestBranch(
        root,
        detail.number,
        updMethod,
        detail.headSha || "",
      );
      await ide.refreshGit();
      if (res?.status === "conflicts") {
        ide.pushNotification({
          type: "warning",
          group: "Pull Requests",
          title: `Conflicts rebasing PR #${detail.number}`,
          body: res.message,
          actions: [{ label: "Resolve Conflicts…", run: () => ide.openConflictsDialog() }],
        });
        ide.openConflictsDialog();
      } else {
        ide.notify(res?.message || `Updated ${detail.headRef} with ${detail.baseRef}`);
        onupdated();
      }
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function resolveConflictsLocally(strategy: "merge" | "rebase") {
    if (busy) return;
    busy = `resolve:${strategy}`;
    error = "";
    try {
      const res = await GitService.ResolvePullRequestConflictsLocally(
        root,
        detail.number,
        strategy,
      );
      await ide.refreshGit();
      if (res?.status === "conflicts") {
        ide.pushNotification({
          type: "warning",
          group: "Pull Requests",
          title: `Resolve PR #${detail.number} conflicts locally`,
          body: res.message,
          actions: [{ label: "Open 3-Way Merge", run: () => ide.openConflictsDialog() }],
        });
        ide.openConflictsDialog();
      } else {
        ide.notify(res?.message || `Merged ${detail.baseRef} into ${detail.headRef} cleanly`);
        onupdated();
      }
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function enableAutoMerge() {
    if (busy || !ms?.nodeId) return;
    busy = "automerge:on";
    error = "";
    try {
      await GitService.EnablePullRequestAutoMerge(root, {
        pullRequestId: ms.nodeId,
        method,
        commitTitle: method === "rebase" ? "" : commitTitle,
        commitMessage: method === "rebase" ? "" : commitMessage,
      });
      ide.notify(`Auto-merge enabled (${method}) on PR #${detail.number}`);
      onupdated();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }

  async function disableAutoMerge() {
    if (busy || !ms?.nodeId) return;
    busy = "automerge:off";
    error = "";
    try {
      await GitService.DisablePullRequestAutoMerge(root, ms.nodeId);
      ide.notify(`Auto-merge disabled on PR #${detail.number}`);
      onupdated();
    } catch (err) {
      error = errText(err);
    } finally {
      busy = "";
    }
  }
</script>

{#if detail.state === "open"}
  <div class="merge-card tone-{tone}">
    <div class="mc-head">
      <span class="mc-dot">
        {#if tone === "ready"}✓{:else if tone === "auto"}⟳{:else if tone === "warn"}!{:else}✕{/if}
      </span>
      <div class="mc-title">
        <b>{headline}</b>
        {#if ms?.reviewDecision === "APPROVED" && errorBlockers.length === 0}
          <span class="pill ok">Approved</span>
        {/if}
        {#if ms?.viewerCanMergeAsAdmin && errorBlockers.length > 0 && !detail.draft && !hasConflicts}
          <span class="pill muted">Admin override available</span>
        {/if}
      </div>
      {#if ms?.autoMerge}
        <button type="button" class="btn" disabled={!!busy} onclick={() => void disableAutoMerge()}>
          {busy === "automerge:off" ? "Disabling…" : "Disable auto-merge"}
        </button>
      {/if}
    </div>

    {#if blockers.length > 0}
      <ul class="blockers">
        {#each blockers as b, bi (bi)}
          <li class="blk sev-{b.severity}">
            <span class="blk-ic">
              {#if b.severity === "error"}✕{:else if b.severity === "warn"}⚠{:else}ℹ{/if}
            </span>
            <span>{b.message}</span>
          </li>
        {/each}
      </ul>
    {/if}

    {#if error}
      <div class="mc-err">{error}</div>
    {/if}

    <div class="mc-actions">
      {#if hasConflicts}
        <button
          type="button"
          class="btn primary"
          disabled={!!busy}
          title="Check out PR branch, merge base locally and open 3-Way Merge for conflicts"
          onclick={() => void resolveConflictsLocally("merge")}
        >
          {busy === "resolve:merge" ? "Preparing merge…" : "Resolve conflicts locally"}
        </button>
        <button
          type="button"
          class="btn"
          disabled={!!busy}
          title="Check out PR branch, rebase onto base locally and open 3-Way Merge for conflicts"
          onclick={() => void resolveConflictsLocally("rebase")}
        >
          {busy === "resolve:rebase" ? "Rebasing…" : "Resolve via rebase"}
        </button>
      {/if}

      {#if !hasConflicts && (isBehind || ms?.mergeStateStatus === "CLEAN" || ms?.mergeStateStatus === "UNSTABLE" || ms?.mergeStateStatus === "BLOCKED")}
        <button
          type="button"
          class="btn"
          disabled={!!busy}
          title={`Merge ${detail.baseRef} into ${detail.headRef} on GitHub`}
          onclick={() => void updateBranch("merge")}
        >
          {busy === "update:merge" ? "Updating…" : "Update branch (merge)"}
        </button>
        {#if !detail.isFork}
          <button
            type="button"
            class="btn"
            disabled={!!busy}
            title={`Rebase ${detail.headRef} onto ${detail.baseRef} locally and push with --force-with-lease`}
            onclick={() => void updateBranch("rebase")}
          >
            {busy === "update:rebase" ? "Rebasing…" : "Update branch (rebase)"}
          </button>
        {/if}
      {/if}

      {#if !expanded}
        <button
          type="button"
          class="btn"
          class:primary={canMergeNow}
          disabled={detail.draft || hasConflicts || !!busy}
          title={detail.draft
            ? "Mark Ready for review first"
            : hasConflicts
              ? "Resolve merge conflicts first"
              : "Configure merge method, commit message, branch deletion or auto-merge"}
          onclick={() => (expanded = true)}
        >
          {canMergeNow ? "Merge pull request…" : "Merge / Auto-merge…"}
        </button>
      {/if}
    </div>

    {#if expanded}
      <div class="mc-form">
        <div class="mc-row">
          <label class="mc-lbl" for="pr-merge-method">Method</label>
          <select id="pr-merge-method" bind:value={method}>
            {#if allowSquash}<option value="squash">Squash and merge</option>{/if}
            {#if allowMerge}<option value="merge">Create a merge commit</option>{/if}
            {#if allowRebase}<option value="rebase">Rebase and merge</option>{/if}
          </select>
        </div>

        {#if method !== "rebase"}
          <input type="text" class="mc-inp" placeholder="Commit title" bind:value={commitTitle} />
          <textarea
            rows="3"
            class="mc-ta"
            placeholder={method === "squash"
              ? "Extended squash commit message (optional)…"
              : "Extended merge commit message (optional)…"}
            bind:value={commitMessage}></textarea>
        {/if}

        {#if !detail.isFork}
          <label class="mc-chk">
            <input type="checkbox" bind:checked={deleteBranch} />
            <span>
              Delete branch <code>{detail.headRef}</code> on GitHub after merge
            </span>
          </label>
        {/if}

        <div class="mc-form-btns">
          <button
            type="button"
            class="btn primary"
            disabled={!canMergeNow || !!busy}
            title={!canMergeNow ? "Resolve merge blockers above before merging" : ""}
            onclick={() => void doMerge()}
          >
            {busy === "merge"
              ? "Merging…"
              : method === "squash"
                ? "Confirm squash and merge"
                : method === "rebase"
                  ? "Confirm rebase and merge"
                  : "Confirm merge"}
          </button>

          {#if ms?.autoMergeAllowed && !ms?.autoMerge && ms?.nodeId}
            <button
              type="button"
              class="btn"
              disabled={detail.draft || hasConflicts || !!busy}
              title="Automatically merge once all required reviews and status checks pass"
              onclick={() => void enableAutoMerge()}
            >
              {busy === "automerge:on" ? "Enabling…" : "Enable auto-merge"}
            </button>
          {/if}

          <button type="button" class="btn" disabled={!!busy} onclick={() => (expanded = false)}>
            Cancel
          </button>
        </div>
      </div>
    {/if}
  </div>
{/if}

<style>
  .merge-card {
    margin-bottom: 14px;
    border: 1px solid var(--border-subtle);
    border-radius: 6px;
    background: var(--bg-panel);
    overflow: hidden;
  }
  .merge-card.tone-ready {
    border-color: rgba(97, 201, 124, 0.4);
  }
  .merge-card.tone-blocked {
    border-color: rgba(242, 119, 122, 0.45);
  }
  .merge-card.tone-warn {
    border-color: rgba(232, 163, 61, 0.45);
  }
  .merge-card.tone-auto {
    border-color: rgba(169, 139, 250, 0.45);
  }
  .mc-head {
    display: flex;
    align-items: center;
    gap: 8px;
    padding: 8px 10px;
    background: var(--bg-elevated, var(--bg-panel));
    border-bottom: 1px solid var(--border-subtle);
  }
  .mc-dot {
    width: 18px;
    height: 18px;
    border-radius: 50%;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    font-size: 11px;
    font-weight: 700;
    flex: none;
  }
  .tone-ready .mc-dot {
    background: rgba(97, 201, 124, 0.2);
    color: #61c97c;
  }
  .tone-blocked .mc-dot {
    background: rgba(242, 119, 122, 0.2);
    color: #f2777a;
  }
  .tone-warn .mc-dot {
    background: rgba(232, 163, 61, 0.2);
    color: #e8a33d;
  }
  .tone-auto .mc-dot {
    background: rgba(169, 139, 250, 0.2);
    color: #a98bfa;
  }
  .mc-title {
    display: flex;
    align-items: center;
    gap: 6px;
    flex: 1;
    flex-wrap: wrap;
    font-size: 12px;
  }
  .pill {
    font-size: 10px;
    padding: 1px 6px;
    border-radius: 9px;
  }
  .pill.ok {
    background: rgba(97, 201, 124, 0.16);
    color: #61c97c;
  }
  .pill.muted {
    background: var(--bg-hover);
    color: var(--text-muted);
  }
  .blockers {
    list-style: none;
    margin: 0;
    padding: 6px 10px;
    display: flex;
    flex-direction: column;
    gap: 4px;
    border-bottom: 1px solid var(--border-subtle);
  }
  .blk {
    display: flex;
    align-items: baseline;
    gap: 6px;
    font-size: 11.5px;
    line-height: 1.4;
  }
  .blk-ic {
    width: 12px;
    text-align: center;
    flex: none;
    font-weight: 700;
  }
  .blk.sev-error .blk-ic {
    color: #f2777a;
  }
  .blk.sev-warn .blk-ic {
    color: #e8a33d;
  }
  .blk.sev-info .blk-ic {
    color: #5ab0f6;
  }
  .mc-err {
    margin: 6px 10px 0;
    padding: 6px 8px;
    border-radius: 4px;
    font-size: 11.5px;
    color: #f2777a;
    background: rgba(242, 119, 122, 0.12);
    border: 1px solid rgba(242, 119, 122, 0.35);
  }
  .mc-actions {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    padding: 8px 10px;
  }
  .mc-form {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px 10px;
    border-top: 1px solid var(--border-subtle);
    background: var(--bg-editor);
  }
  .mc-row {
    display: flex;
    align-items: center;
    gap: 8px;
  }
  .mc-lbl {
    font-size: 11px;
    color: var(--text-muted);
  }
  .mc-inp,
  .mc-ta,
  select {
    background: var(--bg-panel);
    color: var(--text-primary);
    border: 1px solid var(--border-subtle);
    border-radius: 4px;
    padding: 5px 8px;
    font: inherit;
    font-size: 12px;
  }
  .mc-ta {
    resize: vertical;
  }
  .mc-chk {
    display: flex;
    align-items: center;
    gap: 6px;
    font-size: 11.5px;
    color: var(--text-secondary);
    cursor: var(--cursor-action);
  }
  .mc-chk code {
    font-family: var(--font-mono);
    font-size: 11px;
  }
  .mc-form-btns {
    display: flex;
    flex-wrap: wrap;
    gap: 6px;
    margin-top: 2px;
  }
  .btn {
    padding: 4px 10px;
    border-radius: 4px;
    border: 1px solid var(--border-subtle);
    background: var(--bg-panel);
    color: var(--text-primary);
    font-size: 11.5px;
    cursor: var(--cursor-action);
  }
  .btn:hover:not(:disabled) {
    background: var(--bg-hover);
  }
  .btn:disabled {
    opacity: 0.45;
    cursor: not-allowed;
  }
  .btn.primary {
    background: var(--accent-blue);
    border-color: var(--accent-blue);
    color: #fff;
  }
</style>
