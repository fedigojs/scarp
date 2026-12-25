# Scarp Complete Feature Guide

This guide documents every major feature and workflow built into **Scarp**, including configuration file formats, keyboard shortcuts, and security & memory controls.

## Table of Contents

1. [Code Editor, Navigation & Refactoring](#1-code-editor-navigation--refactoring)
2. [Git & Version Control](#2-git--version-control)
3. [GitHub Pull Requests](#3-github-pull-requests)
4. [Database Tool (PostgreSQL, MySQL, SQLite)](#4-database-tool-postgresql-mysql-sqlite)
5. [HTTP Client (`.http` / `.rest`)](#5-http-client-http--rest)
6. [Debugger, Test Runner, Error Checker & Profiler](#6-debugger-test-runner-error-checker--profiler)
7. [Run Configurations, Ports & Pro Split Terminal](#7-run-configurations-ports--pro-split-terminal)
8. [Rich Diagrams, Markdown & Media Preview](#8-rich-diagrams-markdown--media-preview)
9. [Remote SSH & Docker Services](#9-remote-ssh--docker-services)
10. [Languages & Tools Manager](#10-languages--tools-manager)
11. [Workspace Trust & Security Hardening](#11-workspace-trust--security-hardening)
12. [Themes, Tool Window Layout & Draggable Dialogs](#12-themes-tool-window-layout--draggable-dialogs)
13. [Memory, Runtime & Storage Diagnostics](#13-memory-runtime--storage-diagnostics)
14. [In-App Auto-Updater](#14-in-app-auto-updater)

---

## 1. Code Editor, Navigation & Refactoring

### Editing & Formatting
- **CodeMirror 6 engine** with syntax highlighting for Go, Python, TypeScript/JavaScript, JSX/TSX, Svelte, Rust, SQL, HTTP, HTML, CSS, JSON, YAML, Markdown, Shell, Dockerfile, TOML, Nginx, `.env`/INI, Makefile, XML/SVG/plist, and Diff/Patch.
- **`.editorconfig` support:** automatically reads `.editorconfig` rules up the directory tree (`indent_style`, `indent_size`, `tab_width`, `end_of_line`, `trim_trailing_whitespace`, `insert_final_newline`) and applies them per file.
- **Ergonomic shortcuts:** `⌥Click` multicursor, `⌘D` duplicate line/selection, `⌘Backspace` delete line, `⇧Enter` new line below, `⇧⌥↑/↓` move line, `⌃G` select next occurrence, `⇧⌘U` toggle case, `⌘/` smart comments, `⌘F`/`⌘R` Find & Replace, vertical indent guides, and full editor context menu.
- **Split Editor (`⌘\`) & Multi-Row Tabs:** edit the same file in two synchronized panes; enable multi-row tabs in Settings so open files wrap across rows instead of scrolling off-screen.
- **Reorder & Pin Tabs:** drag file tabs and project tabs to reorder them (Escape cancels a drag). Pin a file tab or a whole project from its context menu: pinned tabs stay first, show a pin instead of the close button, and are not closed by `⌘W` / `⌘⇧W`, middle click or "Close Other" — close them from their menu. Order and pins survive restarts.

  <img src="images/tabs-pinned.png" alt="Project tabs with a pinned project on the left and colored worktree tabs" width="720" />

- **Code Formatting (`⌥⌘L`):** built-in JSON formatter plus automatic detection of `goimports`/`gofmt`, `ruff`/`black`, `prettier`, and `rustfmt`.
- **Silent Background Autosave:** configurable save on app focus loss/minimize, tab/project switch, before Git operations, and after typing idle.

### Scratches
Notes, drafts and throwaway code in an ordinary folder that you choose. Off by default: turn it on in **Settings → Files & General → Scratches**.

- **Your folder, plain files:** pick any folder (`~/Scratches` is suggested and is created only when you ask). Scarp keeps nothing of its own in it, so any other program can use the same files and a synced folder works too. Changing the folder or turning scratches off never moves or deletes files. If the folder is missing (a disconnected drive, for example), Scarp says so and does not create an empty one in its place. Your home folder, a whole disk and Scarp's own config folder are refused.
- **This project and Shared:** the **Scratches** section under the Project tree has two parts. **This project** is the subfolder named after the project (letter case does not matter); it is created with the first scratch. **Shared** is everything else in the folder and is collapsed until you open it. Use **Choose Another Folder...** in its menu to bind a project to another subfolder; the binding is kept in Scarp's settings. Worktrees use the folder of their main checkout, and a second project with the same name gets a folder of its own (`parent-name`).
- **Create:** **New Scratch File** (`⇧⌘N`, the section's `+`, or Find Action) asks for a name, a type and where to put it. **New Scratch from Selection** in the editor menu starts one from the selected text. An existing file is never overwritten.
- **Organize:** rename, make folders, and drag files and folders between **This project** and **Shared**. A move that would replace something is refused.
- **Move to Trash:** deleting asks first and uses the system Trash (the Recycle Bin on Windows). If the Trash is not available, you get an error and the file stays.
- **Editing:** scratches open in normal tabs in any project, with highlighting, autosave, reload after outside changes and Local History (it does not follow a rename or a move). They are not part of the project: no Git, language server or tests. In a Remote SSH project the section shows the scratches on your computer.

### Code Intelligence & Search
- **Compact Workspace Symbol Index:** scans workspace files in parallel and maintains a compact in-memory index (automatically evicting idle project indexes to keep RAM low), cached on disk per project in the user cache folder so a file whose size and modification time did not change is not parsed again on the next start or after an idle drop, so navigation works in milliseconds even before an LSP server finishes warming up.
- **Navigation:**
  - `⌘Click` / `⌘B` / `F12` — Go to Declaration / Definition (import- and re-export-aware for Python, TypeScript, and Go)
  - `⇧F12` / `⌥F7` — Find Usages
  - `⌘F12` — File Structure (Outline)
  - `⌘[` / `⌘]` — Navigate Back / Forward
  - `Double ⇧` — Search Everywhere (Files, Symbols, Actions, Text)
  - `⌘P` Quick Open, `⌥⌘O` Go to Symbol, `⌘E` Recent Files, `⇧⌘A` Find Action, `⇧⌘F` Global Search & Replace (local & Remote SSH)
  - **Locate Open File** (crosshair in the Project tree header) — expands the folders down to the open file, scrolls to it and briefly highlights its row. Works for Remote SSH projects too.
- **Quick Fix & Refactoring:**
  - `⌥↵` — Quick Fix / Auto-Import (combines LSP Code Actions with instant index-based auto-imports)
  - `⇧F6` — Rename Symbol across the workspace
  - `⌥⌘M` — Extract Function / Method (with parameter & return-value inference)
  - `⌥⌘V` — Extract Variable
  - `F6` — Move Symbol to File (with automatic import updates)
- **TODO Panel:** scans the active workspace (local or Remote SSH) for `TODO`, `FIXME`, `HACK`, `XXX`, `BUG`, and `NOTE` markers in comments (Markdown: `<!-- -->` or a line starting with `TODO:`; prose and string literals that only mention a tag are skipped) with tag toggles, text filtering, grouped file tree, and click-to-jump.

---

## 2. Git & Version Control

<p align="center"><img src="images/overview-dark.png" alt="Scarp with the Git window open: branch tree, commit graph with worktree labels, changed files" width="900" /></p>

### 3-Pane Git Log (`⌘9`)
- **Pane 1 — Branch Tree, Tags & Stashes:**
  - Collapsible `/` prefix folder tree for Local and Remote branches (`origin/feat/...`, `origin/dependabot/...`) with a **`Tree / Flat`** toggle and instant branch search filter.
  - Rows stay quiet: only commits to push (`↗N`, green) and to pull (`↙N`, blue) are shown; a deleted upstream crosses the name out. Age, merge state and the rest are in the tooltip (hover a branch for a plain-language summary). Branches with a commit in the last 24 hours are a little brighter; merged and month-old branches are dimmed. Section counts appear on hover. Settings → Git & Version Control can bring back more on the rows: **Show Branch Age** (last-commit age, green dot on recently active branches and folders) and **Show Commit Counts** (`+N` commits not in the current branch, `✓` for merged ones, branches per folder). Both are off by default.
  - The current branch is listed first in bold with `◆`; the `HEAD` row shows its name and push/pull counts. Collapsed folders sum up what is inside (`◆`, `↗N`, `↙N`). Folders inside a remote (`origin/feat`, `origin/dependabot`) start collapsed; turn off **Collapse Remote Branch Folders** in Settings → Git & Version Control to open them. Remote branches show new commits not yet pulled into the local branch that tracks them.
  - **Pin Branch** (branch context menu, local or remote): pinned branches get a `★` and a **Pinned** section at the top, in the order they were pinned. Pins belong to the repository, so every worktree of it shows the same ones; a sub-project with its own repository has its own. Renaming a branch keeps its pin; deleting it drops the pin.
  - Drag the right edge of the branches column (or the left edge of the details column) to resize it; the width is remembered, double-click the edge to reset.
  - **Click** a branch to jump to its last commit in the log; **double-click** (or `Enter`) shows only that branch in the log (marked with a funnel), double-click again to show all. Checkout is in the context menu and on the left toolbar.
  - **Worktrees section** (shown when the repository has more than one working tree): every tree with its branch, uncommitted changes and state; see [Worktrees](#worktrees) below for the whole workflow. A local branch checked out in another worktree gets a folder mark, and its menu offers **Open Worktree** instead of Checkout (Delete is disabled, since Git refuses it).
  - **Local branch context menu:** Checkout, Show Only This Branch in Log, Pin / Unpin Branch, New Branch, Rebase onto, Checkout & Rebase, Merge into current, Compare with current, Show Diff with Working Tree, Update, Push, Create PR on Web, Set/Change/Unset Upstream, Reset Hard to upstream, Rename, Delete, Force Delete (`-D`), Copy Branch Name.
  - **Remote branch context menu:** Checkout (switches to the local branch that tracks it, creating it when missing, instead of leaving you on a detached HEAD; a local branch of the same name that tracks something else is left alone), Show Only This Branch in Log, Pin / Unpin Branch, New Branch, Rebase onto, Pull using Rebase, Merge into current, Compare with current, Show Diff with Working Tree, Reset current Hard to remote, **Delete Remote Branch** (`git push <remote> --delete <branch>` with confirmation), Copy Branch Name.
  - **Tags context menu:** Checkout Tag (detached HEAD), New Branch from Tag, Show Diff with Working Tree, Push Tag to remote, Copy Tag Name, Delete Local Tag, Delete Remote Tag, and **Delete Local & Remote Tag** (with confirmation).
  - **Left toolbar:** Toggle tree, Fetch All Remotes, New Branch, Checkout selected branch, Update (`⌘T`), Delete selected local/remote branch, Compare branch, a **More** menu (**Undo Last Operation**, **Reflog**, **Clean Up Branches**, **Remember Conflict Resolutions**, **New Worktree**, **Manage Remotes**, **Stash Changes**, **Show Stashes**, **Apply Patch**), Jump to HEAD, Expand/Collapse All. Drag the buttons to reorder them; the order is remembered. **Fetch & Prune** (`--all --prune --tags`) lives in the title bar's branch popup and in Manage Remotes; Fetch (also on this toolbar), Push and Settings are in the title bar.
- **Pane 2 — Commit Graph & Multi-Commit Operations:**
  - Chronological `--date-order` topological graph with color segmentation across branch boundaries: teal for unpushed local commits (`HEAD` bullseye), indigo/purple for pushed base (`origin/main`), sky blue for incoming tracked commits, distinct high-contrast colors for side branches, and subtle steel-blue tint on current-branch rows.
  - Branch labels are quiet text with a small tag icon. A local branch and its remote on the same commit share one label (`origin & feat/x`); the current branch is highlighted; more refs on one commit show as `+N` with the full list on hover. Local branches with a `/` (`feat/x`) are told apart from remote ones, and `origin/HEAD` and the stash are not shown as branches.
  - **Commit context menu:** Copy Revision Number, Copy Commit Message, Open Commit on Web, Cherry-Pick, Checkout Revision (detached HEAD), Compare with Local, Reset Current Branch (Soft / Mixed / Hard), Revert Commit, **Undo Commit…** (on the `HEAD` commit: `git reset --soft HEAD~1`, its changes stay staged), **Edit Commit Message…**, Drop Commit, Rebase onto this commit, Interactively Rebase from Here, **Push All up to Here…** (on an unpushed commit), New Branch and New Tag from the commit.
  - Dates read `Today 10:06`, `Yesterday 16:17`, then `10.12.2026, 13:55` (hover for "3 hours ago"); the author column fits the longest name.
  - Live **CI Status** column (`✓` success, `!` failure, a turning ring while running, `⏸` awaiting approval — clickable: a run of the project's GitHub Actions or of a connected Woodpecker server opens in the [CI tool window](#ci-tool-window), anything else in the browser; auto-polling while pending). Covers GitHub Actions and, with **Settings → Git & Version Control → Git Log: CI Statuses From Outside CI** (off by default, needs a GitHub token), commit statuses posted by outside CI such as Woodpecker (`build-staff: success · build-chat: failure`), for every commit the Git Log shows: the rows on screen are asked for once scrolling stops, and finished results are cached; a status pending for over 12 hours counts as abandoned. A commit already built on one branch keeps its result when a push of it to another branch waits for approval (`build-staff: success, rerun awaiting approval`).
  - **Multi-commit selection (`⌘Click` / `⇧Click`):** aggregates changed files across all selected commits in Pane 3, opens multi-commit diffs, and enables batch **Cherry-Pick**, **Squash**, and **Drop**.
  - Filter by branch, text/regex/case, commit hash, author, date, and file path.
- **Pane 3 — Changed Files & Commit Details:**
  - Commit details: subject, then hash (click to copy), author and date, and **In N branches:** every local and remote branch that contains the commit (current branch first; click one to show only it in the log; `+N more` past eight). Branches are looked up in the background, so a big repository never slows down picking a commit. The full message follows.
  - Compressed directory tree or flat file list; clicking a file opens a real **Editor Diff Tab (`⇄ file`)** alongside editable code tabs.
  - Right-click any file in a commit to **Open Diff**, **Open Current File**, **Checkout File from This Revision**, **Revert File to Parent (`hash^`)**, or **Copy File Path**.

<p align="center"><img src="images/git-log-pinned.png" alt="Git Log with pinned branches on top of the branch tree, the commit graph and changed files" width="900" /></p>

### Worktrees

A worktree is a second folder of the same repository with its own branch checked out. You (or an agent) can work there in parallel without touching the files of your main checkout, then bring the finished work back. Scarp shows every tree of the repository, gives each one its own color, and handles the whole loop: create, switch, bring the work in, remove.

<p align="center"><img src="images/worktrees-git-window.png" alt="Trees strip in the Git window header with a worktree's context menu" width="900" /></p>

- **Where you see them:**
  - The **Trees** strip in the Git window header, next to Log / Console / File History / Pull Requests: the current tree is highlighted, the others show their uncommitted changes (`●N`), work you don't have yet (`↗N`) and their state (`merging`, `rebasing`, `locked`, `missing`). Click switches to that tree's project tab, right-click opens its menu.
  - The **working tree chip** in the title bar, next to the branch: its menu lists every tree with its branch and state and switches to its project tab, opening it if needed.
  - The **Worktrees** section of the branch tree (folder name, branch or detached commit, badges; the tree this project is opened in is marked `here`). Click shows its commit in the log, double-click opens it as a project.
  - The log puts a colored `▣ name ●N` label on the commit each tree is on (click opens that tree), and worktree project tabs carry the same colored square and underline. A worktree's tab opens right after its repository's tabs.

<p align="center"><img src="images/worktrees-switcher.png" alt="Working tree chip menu in the title bar" width="380" /></p>

- **New Worktree…** (Trees strip `+`, Worktrees section, Git Log → More, branch menu): a new or existing branch, the branch to start from, and the folder (suggested next to the main one, never a non-empty folder). Scarp creates it and opens it as a tab.

<p align="center"><img src="images/worktrees-new.png" alt="New Worktree dialog" width="300" /></p>

- **Bring into This Tree…** previews what would come from another tree before anything changes: its commits and files, a dry-run conflict check (`git merge-tree`), and warnings (its uncommitted changes won't come, it is locked or mid-rebase, you have uncommitted changes here). Then **Merge** (conflicts open the resolve window) or **Squash into one commit** (refused if conflicts are predicted or files are staged). It runs only in this tree and never touches the other one; Undo is offered afterwards.

<p align="center"><img src="images/worktrees-bring-in.png" alt="Bring Work into This Tree dialog with commits, files and a clean merge check" width="340" /></p>

- **Remove Worktree…** deletes the tree's folder after a confirmation that says how many uncommitted changes would be lost, and, if ticked, its branch too (Scarp tells you when the branch's work is already in yours). The tree's open project tab is closed first. Locked trees are refused; **Prune Missing Worktrees…** cleans up trees whose folder is gone.

<p align="center"><img src="images/worktrees-remove.png" alt="Remove Worktree confirmation with the option to delete the branch" width="260" /></p>

- **Compare with This Tree** diffs the two branches. The tree's menu also has **Open as Project** and **Reveal in Finder**; in the branch tree section, **Show in Log** and **Copy Path** too.
- **Git account:** a linked worktree without an account of its own uses the account of the repository's main checkout, so commits and pushes from an agent's tree go out as the same person. Binding the worktree to another account overrides it.

### Push, Pull & Fetch Progress

Push, pull, fetch and Update run in the background and show their real progress in a notification balloon (and in the status bar), so the dialog closes at once and you keep working.

- The bar follows Git's own phases (enumerating, counting, compressing, writing or receiving objects, resolving deltas, updating files), including what the remote reports, with the percentage of each phase.
- A repository's **pre-push hook** (tests, linters) is its own phase: the last line it printed is shown, and after a few pushes Scarp estimates how long it takes (median of the last 5 runs) and shows the time left.
- Progress lines never end up in the result message or the Git Console output.

<p align="center">
  <img src="images/git-progress-hook.png" alt="Push balloon while the pre-push hook runs, with time left" width="388" />
  <img src="images/git-progress-transfer.png" alt="Push balloon while objects are written" width="388" />
</p>

### CI Tool Window
The **CI** tool window (left bottom stripe) shows the project's builds without leaving Scarp, from **Woodpecker** or **GitHub Actions**: a saved Woodpecker server that builds the project's `origin` repository is used first, otherwise a repository on GitHub with Actions workflows is shown on its own (with the project's GitHub account from Settings → Git & Version Control; public repositories work without one).

<p align="center"><img src="images/ci-pipelines.png" alt="CI tool window: GitHub Actions runs, the jobs and steps of a running pipeline and a step log" width="900" /></p>

- **Pipelines:** number, workflow name (GitHub), title (the commit message, or *Deploy to staging* for a deployment), event, branch, commit, author, duration and age, with the state as a badge: `✓` success, `!` failed, a turning ring for running, `○` queued, `⏸` awaiting approval, `–` canceled, declined or skipped. A pipeline that has not started says why: *awaiting approval*, *queued* or *declined*. `↑` / `↓` in the list move between pipelines.
- **Filters:** text (`#number`, message, commit, author, branch or deploy target), status, event, branch (all, the checked-out one, or any remote branch), **Mine** (pipelines by the token's user) and **Hide awaiting approval**. Status, event and branch are applied by the server, the filters are remembered per project, and **Load more** fetches older pages (30 at a time).
- **Pipeline header:** the whole commit message (click to expand), event, deploy target, branch, author, age and duration; the commit opens in the Git Log.
- **Workflows and steps** of the chosen pipeline (GitHub: its jobs and their steps) with their state and duration; errors the server reports before any step ran are shown on top. Services (containers beside the steps, such as a test database) are listed apart under **Services** instead of looking like a step that ran for the whole build. Opening a pipeline picks the failed step, else the running one.
- **Actions** under the pipeline header, with **Settings → Git & Version Control → CI Tool Window → Allow Actions** (off by default: the tool window is read only, and the backend refuses these calls too), each asking first: **Approve** / **Decline** a pipeline awaiting approval (GitHub: the environments the account may review), **Cancel** a running or queued one, **Restart** a finished one (GitHub: **Rerun All**, and **Rerun Failed** after a failure; restarting a deploy deploys again and says so), and on Woodpecker **Deploy…**: a target and variables (such as `SITE=staff`), suggested from earlier deploys and the `evaluate:` conditions of the project's Woodpecker config. A target with `prod` in its name has to be typed to confirm. The pipeline's variables are shown in its header. The server's own rights decide what the token may do.
- **Run Workflow…** (GitHub Actions, with **Settings → Git & Version Control → CI Tool Window → Run Workflows**, which needs Allow Actions; off by default, and refused by the backend too): like *Run workflow* on GitHub, pick a branch and one of the active workflows whose file on that branch has a `workflow_dispatch` trigger, and fill in the inputs that file declares, in its order: `boolean` as a checkbox, `choice` and `environment` as a list (environments from the repository), `number` and `string` as fields, with their defaults, descriptions and required marks. Switching branches reads the workflows again and keeps matching values. It asks first, listing the inputs; a workflow or value with `prod` in it has to be typed to confirm. The new run opens in the list when GitHub reports it. Running needs a GitHub account whose token may write Actions (fine-grained: *Actions → Read and write*; classic: `repo` and `workflow`); GitHub's refusal (403/404) says so, and a bad input shows GitHub's own reason.
- **Step log** with line numbers and terminal colour codes removed: **Find** (`⌘F`, `Enter` / `⇧Enter` between matches), **First Error**, **Wrap** and **Time** (since the step started) toggles, **Copy** and **Save…**. File references such as `src/app.ts:3:1`, Go's `x_test.go:12` or Python's `File "a.py", line 4` open the file in the editor at that line, also when the build printed them under its checkout folder (`/woodpecker/src/…`, `/home/runner/work/…`). A running Woodpecker step's log is streamed live (sent in batches of 100 ms) and the view follows its end unless you scroll up; GitHub gives a job's log only once the job has finished, so it appears then, cut per step from the job's log by time and step headers.
- **Deployments:** per deploy target, what is deployed there (**Deployed**: the last successful deploy) and, when it differs, the last attempt (failed, running or awaiting approval), with commit, branch, author and age; click one to open it. Woodpecker deployments come from its *deployment* pipelines, GitHub's from the repository's Deployments.
- **Notifications** (**Settings → Git & Version Control → CI Tool Window → Notify About Failures**, off by default): every minute, also while the tool window is closed, Scarp checks your own pipelines (by the server's or GitHub account's user) and tells when one that was running fails, or passes after the previous one on its branch failed, with **Show in CI**. The CI button on the stripe shows how many failed since you last looked.
- **Status bar** (**Settings → Git & Version Control → CI Tool Window → Show in Status Bar**, off by default): the state of the current branch's latest pipeline (deploys left out) next to the branch, with its number; the tooltip has the pipeline, message, commit, author, age and duration, and a click opens it in the CI tool window. It is checked every 5 seconds while that pipeline runs (GitHub: 15), otherwise every minute (GitHub: 2).
- While anything shown is running, the list and the open pipeline refresh every 3 seconds (GitHub: 10), otherwise every 15 (GitHub: 30), and only while the tool window is on screen.
- Drag the edges between the three columns to resize them (double-click resets); the widths are remembered.
- **Connecting Woodpecker:** add a server with a personal access token (Woodpecker → User settings → Personal access token) in the tool window itself or in **Settings → Git & Version Control → CI Servers**. Scarp checks the token, keeps it in the system keychain and sends it only to that server; the address must be `https` (plain `http` only for this machine). Servers already seen in the Git Log's CI badges are offered in the address field.

### 3-Way Merge, Interactive Rebase, Commit, Stash, Patch, Reflog & Remotes
- **Maximizable 3-Way Merge Window:** floating or fullscreen (`⤢`) **Left / Result / Right** diff & merge tool with Myers 3-way alignment (no raw conflict markers), SVG Bezier ribbons, gutter arrows (`»`, `«`, `×`, `+»`, `«+`), `F7`/`⇧F7` conflict navigation, live editing + undo/redo, and safe **Abort & Rollback** guard during rebase, merge, cherry-pick, or revert. While one of these is in progress the Commit panel shows a banner with **Resolve…**, **Continue** (or **Commit Merge**), **Skip** (rebase, cherry-pick, revert) and **Abort**; Continue keeps the original commit message, says so when a commit has no changes left after resolving (offers **Skip Commit**), and shows Git's real reason when it stops for anything other than a conflict. When a rebase cannot go on because of unstaged changes, Scarp names the files and offers **Stage and Continue**; when two branches added the same file under names that differ only in letter case (one file on a macOS or Windows disk), it asks which name to keep. Update (`⌘T`) uses the strategy chosen in Settings → Git & Version Control: **Fast-forward Only** (default: moves your branch to the remote one and refuses, changing nothing, when you have commits of your own; the notice then offers **Rebase** or **Merge** once, and **Rebase & Push** / **Merge & Push** after a rejected push), **Rebase** or **Merge**. The branch menu in Git Log offers the other two as well. The chosen strategy is always used regardless of `pull.rebase` / `pull.ff` in your Git config, and if your uncommitted changes clash with the update after it finished, Scarp says so and points to the conflicts and to the copy kept in Stashes. Accepting the side of a modify/delete conflict that deleted the file asks first.
- **When Git says no:** a rejected push explains why and offers the fitting next step: **Update & Push** when someone else pushed, **Force Push…** when you rewrote already pushed commits (the confirmation lists the remote commits it replaces; the lease is pinned to exactly that remote commit, so anything pushed after you looked makes it fail; never a plain force; shared branches like `main` get a warning), **Overwrite Remote…** with the same list when the remote has someone else's commits, and plain-language messages for protected branches, files over the server's size limit and server-side checks. A checkout blocked by uncommitted changes offers **Stash & Switch** (changes go to Stashes under a name that says where they came from; if the switch still fails they are put back). A detached HEAD shows a yellow "Not on a branch" banner with **Create Branch Here**, and switching away from commits that are on no branch asks first. A leftover `.git/index.lock` gets a **Remove Lock File…** action (refused while the lock is fresh). **Undo Last Operation** (Git Log → More, and the **Undo** button on the result) moves the branch back to before the last rebase, merge, pull, reset, cherry-pick, revert, drop or squash, keeping uncommitted changes; it refuses once new commits were made (Reflog still has them), and the undo can be undone. **Remember Conflict Resolutions** (Git Log → More; offered once when conflicts come back) lets Git reapply your earlier fix to the same conflict.

<p align="center">
  <img src="images/git-push-rejected.png" alt="Push rejected notification offering Update and Push" width="388" />
  <img src="images/git-stash-switch.png" alt="Checkout blocked by changes, offering Stash and Switch" width="388" />
</p>
<p align="center">
  <img src="images/git-detached-banner.png" alt="Not on a branch banner with Create Branch Here" width="430" />
  <img src="images/git-more-menu.png" alt="Git Log More menu with Undo Last Operation and Remember Conflict Resolutions" width="410" />
</p>

  - Non-conflicting changes are **applied as soon as the window opens** (Settings → Git & Version Control → *Apply Non-Conflicting Changes Automatically*, on by default; undo with `⌘Z`), so only real conflicts are left. With the setting off, use **`«» Apply Non-Conflicting`**.
  - **Resolve Simple** merges conflicts word by word when both sides changed the same lines but different words. With *Resolve Simple Conflicts When the Merge Window Opens* (Settings → Git & Version Control, off by default) that happens on open as well.
  - **Simple conflicts wand in the Conflicts dialog** (Settings → Git & Version Control → *Simple Conflicts Wand in the Conflicts Dialog*, off by default): every conflicted file is marked **✨ auto** when all its conflicts can be merged automatically (one-sided changes, the same change on both sides, edits to neighbouring lines or to different words of a line), or shows how many real conflicts it has. **✨ Resolve Simple (N)** resolves and stages all such files at once, **✨** on a row does one file, without opening the merge window. Deleted, binary, symlink and submodule conflicts, files with mixed line endings, files edited by hand since Git stopped and files with unsaved edits are never touched. Files resolved in the current step are listed under *Resolved in this step* with **Revert Resolution**, which puts the file back into conflict with its markers (asks first). *Resolve Simple Conflicts on Every Step* does the same automatically each time a merge, rebase step, cherry-pick or revert stops, so only the real conflicts are left; the operation still waits for you to continue.
  - **Apply** stays disabled until every change has been taken or ignored; a green *All changes processed* bar says when you are done.
  - An **overview strip** next to the Result shows where every conflict (red) and change (blue/green) is in the whole file, greys out what is resolved and frames the visible part; click a mark to jump to it, or anywhere on the strip to scroll there. The toolbar counter says *Conflict 2 of 3* and jumps to the next unresolved one.

<p align="center"><img src="images/merge-3way.png" alt="3-way merge window with Local, Result and Incoming panes, the conflict counter and the overview strip" width="900" /></p>

- **Side-by-Side Diff Block Actions:** each changed block has controls in the gap between the panes. In a working-tree diff `»` reverts just that block (after confirmation) and `+` stages it; in a staged diff `»` unstages it. Only the highlighted lines change, neighbouring changes stay, and the scroll position is kept. In a commit's diff (Git Log → commit → file) `»` puts that block back the way it was before the commit, in your working copy, and **Restore Previous Version** does it for the whole file (deleting it when the commit added it). The block is found by the lines around it even if the file moved since; when those lines changed, nothing is written and Scarp says so. Both ask first, never stage anything, and save the current content to Local History, so the restore can be undone from there.
- **Interactive Rebase (*Interactively Rebase from Here*):** 2-pane modal supporting `pick`, `reword`, `squash`, `fixup`, `drop`, multi-squash, and commit reordering.
- **Compare Branches Modal:** compares any two branches/refs with two commit columns (`Only in Target` with one-click `Pick`, `Only in Current`), `⇄ Swap`, and `Changed Files` opening side-by-side diffs.
- **Commit Panel (`⌘K`) & Push Dialog (`⇧⌘K`):** directory-grouped staged/unstaged/unversioned trees, partial hunk staging, Amend, Commit & Push, 2-pane Push Preview with Push Tags and Force Push, and **Git Console** with full ANSI color output (**Open Log File** shows `git.log`: every history-changing command with exit code and output, plus each operation's HEAD before/after, kept across restarts; `~/Library/Logs/Scarp/` on macOS). Pressing **Push** closes the dialog at once: the push (including slow pre-push hooks) runs in the background, and a notification shows its progress and result.

<p align="center"><img src="images/git-push-dialog.png" alt="Push Commits dialog with the commits and changed files" width="600" /></p>

- **Commit Message Help (Settings → Git & Version Control):** **Commit Message Completion** (on by default) suggests Conventional Commits types at the start of the message, scopes already used in the repository inside `type(`, and the issue key found in the branch name (`feature/KSU-123-login` → `KSU-123`) or the branch name itself; ↑↓ chooses, Enter or Tab inserts. **Conventional Commits Check** (Off / Warn / Block) checks the `type(scope): subject` form, a first line of at most 72 characters and the empty line before the description; Warn lists the problems under the message, Block also stops the commit and offers **Commit Anyway**. **Require an Issue Key** with a configurable **Issue Key Pattern** (a regular expression, `KEY-123` by default) checks that every message names an issue.
- **Stashes Tab (Commit panel → Changes | Stashes):** lists every stash with its name, branch, age and file count; expand a stash to see its files and open their diffs. **Restore** (pop) is the main action; the row menu has Apply (keep in list), New Branch from Stash, Show in Git Log and Drop (with confirmation). An empty list explains what stash is for.
- **Stash Changes Dialog:** custom message, include untracked files, keep staged changes, or stash a single/selected file from the Commit panel; options are explained in plain language (git flags in tooltips). Stash Changes is disabled with a reason when the working tree is clean; afterwards the notification offers Restore and Show Stashes.
- **Patches (Commit panel `⋯` menu):** **Copy Changes as Patch**, **Save Changes as Patch File** (native Save dialog), and **Apply Patch**, which checks the patch (`git apply --check`) as you paste or load it and enables Apply only when it fits.
- **Clean Up Branches (Git Log → More):** lists local branches that are merged into your base branches (`main, master, develop, dev` by default; the remote copy is used when there is one), whose remote branch was deleted, or that had no commits for a chosen time (30 days to a year, or never), grouped and oldest first, with the author, age and how many commits are in no base branch. Only branches whose deletion loses nothing are ticked; the current branch, branches open in a worktree, the base branches and patterns you exclude (e.g. `release/*`) are never listed. Deleting asks first, keeps any branch that got new commits since the list was shown, never touches remote branches, and the result offers **Restore**. The base branches, stale time and exclusions are remembered.

<p align="center"><img src="images/git-branch-cleanup.png" alt="Clean Up Branches dialog with merged, remote-deleted and quiet branches" width="640" /></p>

- **Git Reflog Modal:** searchable history of `HEAD@{...}` movements with action badges (`commit`, `rebase`, `reset`, `checkout`) and one-click `Checkout`, `Branch`, `Reset` (mixed), and `Hard` recovery.
- **Initialize Git:** a local project without a repository gets a one-time notice (**Initialize Git…** / **Never for This Project**; not for the home folder, a folder inside another repository, or a monorepo whose sub-projects already have repositories), an **Initialize Git Repository…** button in the Commit panel, **Initialize Git…** in the status bar and **Git: Initialize Repository...** in Find Action. One dialog sets the folder, the branch name (`main` unless `init.defaultBranch` says otherwise), a starter `.gitignore` for the detected stacks in every sub-project (Go, Node.js, Python, Rust, Java, Gradle, plus `.env` secrets, `.DS_Store` and virtual environments under any name; review and edit before creating; an existing `.gitignore` is never replaced), the commit author when Git has none (for this repository or all), an `origin` remote, and the first commit. The first commit goes through the project's Git account and stops, naming the files, when a file is over 50 MB or there are more than 20,000 files (a dependency folder missing from `.gitignore`). A folder inside another repository needs an explicit **Create a separate repository anyway**.

<p align="center"><img src="images/git-init.png" alt="Initialize Git Repository dialog with branch, .gitignore, remote and first commit options" width="520" /></p>

- **Manage Remotes Modal:** list, add, edit URL, rename, remove (with confirmation) and **Test** remotes (`git ls-remote` with the project's Git account: reachable, empty, or Git's error), and run `Fetch & Prune`; after a URL change the notice offers **Fetch Now**. Also in Find Action (**Git: Manage Remotes...**). A repository without a remote shows **No remote yet** with **Create on GitHub…** and **Add Remote…** in the Commit panel, and Push opens Manage Remotes (prefilled with `origin`) and continues to the push once a remote is added.

<p align="center">
  <img src="images/git-no-remote.png" alt="Commit panel banner: No remote yet, with Create on GitHub and Add Remote" width="390" />
  <img src="images/git-remotes.png" alt="Git Remotes dialog without remotes, pointing to Add Remote and Create on GitHub" width="420" />
</p>

- **Monorepos with several repositories:** when sub-projects have their own repositories (found up to four folders deep, skipping dependencies and build output), a **Repository** picker appears next to the branch in the toolbar, at the top of the Commit panel and the Git Log branches column, and in the status bar (also **Git: Switch Repository to …** in Find Action). Commit, Git Log, branches, push/pull, stashes, worktrees, pull requests, CI, blame and gutter marks all work on the picked repository; the choice is remembered per project, a picked repository that is gone falls back to the next one, and a project folder that is no repository itself starts on its first sub-project repository. Files outside the picked repository never get another file's history, gutter or rollback. The picker's menu lists every repository with its branch, commits to push (`↗`) and pull (`↙`) and uncommitted changes, read locally without fetching; a green dot on the picker means another repository has commits to push (an agent committed there, say). Repositories are looked up again when the window comes back to the front and when the menu opens, so one created with `git init` or a clone shows up by itself. **Push Repositories…** (also Push / `⇧⌘K` whenever commits wait outside the picked repository) lists each repository with commits to push, its branch and target (`new` when the branch is not on the remote yet) and its commits, with a checkbox each; **Details…** opens the usual Push dialog for one of them. The checked ones are pushed one after another and a rejected one does not stop the rest: the result names what was pushed and what was not, and the first rejection is explained with its usual actions (**Update & Push**, **Force Push…**) after the Git tools switch to that repository. The picker's menu also offers **Initialize Git in a Folder…** (put a sub-project under Git) and **Find Repositories Again**.
- **Create Repository on Git Host:** from the Commit panel's **No remote yet** banner, Manage Remotes, Find Action (**Git: Create Repository on GitHub...**) or the Initialize Git dialog (**Remote: Create on GitHub**). Pick one of your GitHub or Gitea/Forgejo accounts (with a token), the owner (you or one of your organizations), name, description and visibility (private by default). Scarp creates an empty repository (no README, so your history pushes as it is), adds it as `origin` (named after the owner when `origin` is taken), uses that account for the project, and opens Push. If the host makes the repository public although private was asked for, Scarp says so instead of pushing.

<p align="center"><img src="images/git-create-repo.png" alt="Create Repository on Git Host dialog with account, owner, name, description and visibility" width="500" /></p>

- **Git options (Settings → Git & Version Control):** Update strategy, auto-stash, background auto-fetch, **Notify When the Branch Falls Behind** (after a background fetch, a notice with **Update** when the current branch's remote got new commits), **Watch Branches for New Commits** (e.g. `main, dev`: after a background fetch, a notice with **Rebase onto It** / **Merge It** when one of them got commits the current branch lacks (both first fast-forward your local copy, e.g. `main` to `origin/main`, when it has no commits of its own); the remote copy is used when there is one; each count is told once and again only when it grows; both off by default), **Prune on Fetch** (on by default), **Sign Commits & Tags** (Follow Git Config / Always / Never, also for rebases), **Skip Git Hooks** (`--no-verify` for commit and push; off by default, and while it is on the Commit panel and Push dialog show an orange **Hooks off** chip), Git Log commit limit, **First-Parent History Only** for the log, branch tree options, inline blame, current line blame and merge-window auto-apply. **Per project:** the switch at the top of the section (*All Projects* / the open project) lets a project have its own auto-fetch interval, behind notices, watched branches, commit message rules (Conventional Commits check, issue key and its pattern) and branch-cleanup choices; each such value says whether it is the project's own (**Use value for all projects** removes it) or follows the value for all projects. Choices made in the Clean Up Branches dialog are saved for that project.
- **Background Git refresh:** every 8 seconds Scarp checks the git status of the open projects. A check that only sees edited files reloads just the status; branches, tags, worktrees, stashes and authors are reloaded when something else changed and at least once a minute. A background fetch that brought nothing refreshes nothing, and the Git Log is reloaded only in projects where it is on screen. Ahead/behind counts for all branches come from one `git for-each-ref` call (`%(ahead-behind:HEAD)`, Git 2.41+; older Git counts branch by branch).
- **Git Accounts (Settings → Git & Version Control):** add GitHub, GitLab, Bitbucket, Gitea/Forgejo or any other Git server account with a personal access token (kept in the system keychain, never in Scarp's files), author name and e-mail. Accounts are global; each project uses the one you choose. Scarp controls the sender: before the first commit, push, pull or fetch in a project it always asks which account to use (or offers to add one) and pins the choice, and network commands of a project without a choice are refused (background auto-fetch skips it). A bound project commits with the account's author (passed explicitly and written to its `.git/config`) and its HTTPS remotes get only the account's token: the global `~/.gitconfig` identity and your credential helpers (e.g. `osxkeychain`) are switched off for it. *System Git* can still be chosen explicitly per project. A linked worktree uses the account of its repository's main checkout unless it has its own. **Check access** shows the token's login, scopes and expiry, your permission on the repository, and runs `git ls-remote`.

<p align="center"><img src="images/settings-git-accounts.png" alt="Settings, Git accounts with the account used by this project" width="520" /></p>

- **Inline Blame, Gutter Hunks & Local History:** click gutter bars to preview/revert individual hunks, annotate lines with Git Blame, use **Open in Browser** / **Copy Web Link** (editor menu, for the selected lines) and **Open Line in Browser** / **Copy Web Link to Line** (line-number menu) to get a link to those lines on GitHub, GitLab, Bitbucket or Gitea (points at the HEAD commit when it is pushed, so the link keeps showing the same lines; otherwise at the branch, with a note; Settings → Git & Version Control → *Links to the Repository Website*, on by default), turn on **Current Line Blame** (Settings → Git & Version Control, off by default) to see who last changed the line under the caret, when and in which commit, greyed out at the end of that line (edited, unsaved or uncommitted lines say *Not committed yet*; click it to show the commit in Git Log), and right-click a line number to annotate, open the commit that last changed that line, copy its hash or a `path:line` reference, toggle a breakpoint or show the line's changes; browse/diff/restore **Local History** snapshots independent of Git.

---

## 3. GitHub Pull Requests

Open the **Pull Requests** panel in any local repository whose `origin` remote points to `github.com`.

<p align="center"><img src="images/pr-overview.png" alt="Pull request with the merge readiness card, checks, reviews, reviewers and labels" width="900" /></p>

- **Authentication:** a project bound to a Git account (Settings → Git & Version Control → Accounts) talks to GitHub only as that account: pull requests, comments and merges are never sent with another token. A project without an account is asked to pick one first, like before a push. Projects set to the system Git setup detect tokens in order: `GITHUB_TOKEN` / `GH_TOKEN` env vars → Scarp-saved token (stored with `0600` permissions) → a `github.com` account → `gh auth token`; a token can also be pasted inside the panel.
- **Filters:** `Open`, `Mine`, `Review` (review requested), and `Closed`.
- **Inspect & Review:** view Markdown PR body (sanitized), labels, requested reviewers, live CI check runs with conclusions, submitted reviews, conversation & line-anchored review threads, and interactive line-numbered per-file diffs.
- **Line Review Threads & Suggestions:**
  - **Inline Diff Comments:** click the `+` gutter button on any diff line (or **Shift+Click** a second line in the same hunk for a multi-line range) to start a comment or click **`± Insert suggestion`** to pre-fill a GitHub ```` ```suggestion ```` block from the selected lines. Post immediately as a single comment or queue into a pending review.
  - **Threaded Replies & Resolve:** reply inline (`⌘↵`) to any review thread from the **Files** or **Conversation** tab, toggle **Resolve conversation / Unresolve** (resolved threads collapse cleanly and can be hidden/shown across the diff), and click `path:line` to jump straight to that line in the editor.
  - **Submit Review (`Review changes`):** batch queued inline comments with a summary body and submit as **Comment**, **Approve**, or **Request changes** (with self-approval guard on your own PRs).
  - **Apply Suggestions:** ```` ```suggestion ```` blocks render as suggested-change cards with one-click **Apply suggestion** to write the change atomically into the local working tree (confined inside the repository root, preserving LF/CRLF, reloading open tabs, and refreshing Git status).

<p align="center"><img src="images/pr-review-threads.png" alt="Files tab of a pull request with an inline review thread and reply box" width="900" /></p>

- **Actions:**
  - **Checkout PR** locally (automatically fetches and checks out PR branches, including fork PRs).
  - **Comment** on the PR conversation.
  - **Create Pull Request** from the current branch: pick the branch to merge into, see the commits and changed files, title and description suggested from the commits, the repository's PR template (`.github/`, root or `docs/`, including `PULL_REQUEST_TEMPLATE/` with several templates), Write/Preview, "Insert commit list", reviewers, assignees ("assign yourself"), labels, milestone and Draft. Unpushed commits are pushed first ("Push and create"); a branch that already has an open PR links to it instead. If reviewers or assignees can't be set, the PR is still created and the problem is shown.

<p align="center"><img src="images/pr-create.png" alt="New pull request form filled from the repository's PR template" width="900" /></p>

  - **Edit** title, description (refuses to overwrite a description someone else changed on GitHub meanwhile, keeping your text), the branch to merge into, reviewers, assignees, labels and milestone; only the names you changed are sent, so others' edits are kept.
  - **Ready for review / Convert to draft**, **Close** and **Reopen**.
  - **Edit and delete your own comments** (conversation and inline; deleting asks first; an edit made on GitHub meanwhile is never overwritten) and **reactions** (👍 👎 😄 🎉 😕 ❤️ 🚀 👀) on any comment.
  - **Status bar badges:** `PR #N` for the current branch (open, draft, merged or closed) and `Review (N)` whenever open pull requests are waiting for your review; clicking either jumps straight to the Pull Requests panel.
  - **PR Activity Notifications:** quiet background polling notifies you in the Notification Center (with one-click **Open PR #N**) when a PR is newly assigned for your review, or when one of your open PRs receives new comments, a new review (approved / changes requested), or newly failing checks.
  - **Merge Readiness, Branch Update, Local Conflicts & Auto-Merge:**
    - Plain-language merge status card explaining **why merging is blocked** (draft, conflicts, changes requested, approving review required, failing/pending checks, unresolved review conversations, behind base, branch protection rules).
    - **Update branch** via GitHub merge or local rebase + `--force-with-lease` push; if a rebase hits conflicts, Scarp opens the 3-Way Merge tool right away.
    - **Resolve PR conflicts locally** (merge or rebase strategy, refusing dirty working trees) — checks out the PR branch, merges/rebases the base branch, and opens Scarp's built-in 3-Way Merge window.
    - **Merge Pull Request** with repository-allowed strategies (`squash`, `merge`, or `rebase`), customizable **squash / merge commit title & message**, optional **Delete branch after merge** on GitHub, and one-click **Enable / Disable auto-merge** when enabled on the repository.

---

## 4. Database Tool (PostgreSQL, MySQL, SQLite)

Open the **Database** panel to manage connections, browse schemas, and run SQL queries without leaving Scarp.

<p align="center"><img src="images/db-table-editor.png" alt="Database tool window: connection tree with environments and the editable table data grid" width="900" /></p>

- **Supported Drivers:**
  - **PostgreSQL** (`pgx`), SSL modes `disable`, `allow`, `prefer`, `require`, `verify-ca`, `verify-full`
  - **MySQL / MariaDB** (`go-sql-driver/mysql`), SSL modes `disabled`, `preferred`, `required`, `verify-ca`, `verify-identity`
  - **SQLite** (pure-Go `modernc.org/sqlite` — no external CGO SQLite library required)
- **Connection dialog** with four tabs:
  - **General:** paste a connection URL (`postgres://…`, `mysql://…`, `jdbc:…`, Go MySQL DSNs, `sqlite://…`) to fill the fields, or **Copy URL** back; name and group; environment (Development, Test, Staging, Production) with its color or a custom one; password **saved in the Keychain**, **asked on first connect** (kept in memory only) or none; Read-only and "Confirm destructive statements" (both on by default for Production).
  - **SSH:** tunnel through a bastion with ssh-agent, a private key (with passphrase) or a password. Host aliases, users, ports and `IdentityFile` from `~/.ssh/config` are used. Host keys are checked against `~/.ssh/known_hosts`; a new host is trusted on first connect and remembered in `<ConfigDir>/scarp/known_hosts`, a changed key is refused. The tunnel reconnects on its own after a drop.
  - **SSL:** mode plus CA certificate, client certificate and client key files.
  - **Advanced:** connect and query timeouts, default row limit, Postgres default schema (`search_path`), startup SQL run on every new session, and extra driver options.
- **Test Connection** reports each step (SSH, database) with its time, the server version, the round trip of `SELECT 1` and the TLS version and cipher, or a hint on what to fix.
- **Credential Security:** connection metadata is saved in `<ConfigDir>/scarp/db-connections.json`; passwords and SSH secrets live in the OS keychain (macOS Keychain, Windows Credential Manager, Secret Service) and are **never sent back to the WebView**. Without a keychain they fall back to `db-secrets.json` (`0600`); passwords saved there by older versions move to the keychain automatically.
- **Connection list:** groups, environment color stripe and tag, SSH and read-only badges, Duplicate, Disconnect, and **import of connections found in the project** (`DATABASE_URL`-style URLs, Laravel `DB_*`, `PG*`, `POSTGRES_*`/`MYSQL_*` in `.env` and Docker Compose files, with published Compose ports). The project root and subfolders up to two levels deep are searched (e.g. `backend/.env`), skipping `node_modules`, `vendor`, virtualenvs and build output; the database name (`DB_NAME`, `POSTGRES_DB`, …) is filled in too.
- **Database Explorer:** connection → databases → schemas → Tables / Views / Materialized Views / Functions / Sequences / Types (Postgres), tables / views / routines (MySQL), or a single database (SQLite). Tables expand into Columns (type, PK/FK, nullable, default), Keys, Indexes, Foreign Keys and Triggers. Nodes load lazily, show counts, sizes and row estimates, and can be refreshed; the search box filters the loaded tree. With an empty Database field every non-system database is shown; **Choose Databases…** picks which ones appear (or all, including system ones).
- **Tool window and tabs:** the Database tool window shows the connection tree on the left (resizable) with an icon toolbar (New Connection, Refresh, New Console, Choose Databases, Edit, Disconnect, Collapse All, and Found in This Project for importing connections from `.env` / Compose files) and, to its right, tabs for consoles and opened tables. Tabs stay alive while you switch between them; closing one with unsaved edits or an open transaction asks first.
- **Table data editor:** double-click a table or view. The toolbar has Reload, paging (50/100/500/1000 rows, total count), **＋ Add Row, − Delete Rows, Duplicate, Revert, Preview SQL, Submit (⌘↵)**, the transaction mode, a `WHERE` filter, CSV/JSON copy and a console button. Click a header to sort (ascending → descending → off).
- **Table filters:** nothing is applied until you press Enter or Apply. The empty `WHERE` field shows an example built from a real column of the table (a date column → `created_at > now() - interval '1 day'`, otherwise the key, e.g. `id = 1000`); Tab takes it for editing. While typing, the field suggests column names, then operators, then the column's most frequent values with their counts (Ctrl+Space opens the list). The funnel in each column header opens a quick filter: a checklist of the column's values with counts (search, Select all / none, NULL), and for numbers and dates a From/To range with the smallest and largest value and Last 24 hours / 7 / 30 days. Quick filters show as chips under the toolbar and combine with `WHERE` by AND. The clock button lists the table's recent filters to apply again in one click.
  - Select cells with click, drag, ⇧-click or ⇧-arrows (row numbers select whole rows); Enter, F2, double-click or typing edits a cell; with several cells selected the new value goes into all of them. ⇧↵ opens the **Value Editor** (multi-line, Format JSON, Set NULL). ⌥⌘N sets NULL, ⌥⌘D sets DEFAULT, ⌥⌘Z reverts the selection, ⌘⌫ deletes rows, ⌘C copies cells as tab-separated text and ⌘V pastes a range (e.g. from a spreadsheet).
  - Changed cells, new rows and deleted rows are highlighted and counted in the footer; nothing reaches the database until **Submit**, which runs every change in one transaction (rows are found by primary key and each UPDATE/DELETE must match exactly one row). A failure rolls the whole batch back and points at the row that failed. Deleting rows, and any submit on a Production connection, shows the statements and asks first.
  - Right-click: Edit, Value Editor, Set NULL / DEFAULT, Revert Selected, Add / Duplicate / Delete Row, Copy, Paste, Copy as INSERT / UPDATE, Filter by This Value.
  - Editing needs a primary key; views, materialized views and read-only connections open read-only, with the reason on the toolbar. Binary values and values too long to show in full are not editable.
- **Transactions (Tx: Auto / Manual):** every console and table tab has its own database session. In Auto mode each statement (or Submit) commits at once; in Manual mode they collect in one transaction until **Commit** or **Rollback**, the tab shows how many statements are pending, and a failed statement does not abort the transaction (Postgres savepoints).
- **Context menu:** Open Console (on a database: a console already on it, or a new one there), Open Data, Copy Name / Qualified Name, Generate `SELECT` / `INSERT` / DDL into the console, Refresh, and Drop (always confirmed; disabled on read-only connections).
- **Drop databases:** "Drop Database…" on a database, ⌘/⇧-click several and "Drop N Databases…" (or Delete), or "Drop Databases…" on a connection: a checklist with a wildcard filter (`test_*`) and "Select All Matching". The confirmation lists every name with its size; on Postgres an option terminates other sessions first (`WITH (FORCE)`, or `pg_terminate_backend` before 13). Production connections ask you to type the database name (or the count). Databases are dropped one by one with a report, failures do not stop the rest, and Scarp closes its own sessions to them. System databases, the connection's own database and read-only connections are protected.
- **Query consoles:** New Console on a connection opens another console tab (each keeps its text between sessions). The toolbar has Run (⌘↵, statement under the cursor or the selection), Run All (⇧⌘↵), Cancel, the transaction mode, the database and (Postgres) schema the statements run in, and the row limit. Every statement that returns rows gets its own **Result** tab with filtering and CSV/JSON copy; everything else is logged with timing in the **Output** tab. Autocomplete follows the chosen database.

<p align="center"><img src="images/db-console.png" alt="SQL console with a query and its Result tab" width="900" /></p>

- **Safety:** Read-only connections run every statement in a read-only transaction; with "Confirm destructive statements" the console asks before `DROP`, `TRUNCATE`, `ALTER TABLE … DROP` and `UPDATE`/`DELETE` without `WHERE`. A colored bar above the console names the environment.

---

## 5. HTTP Client (`.http` / `.rest`)

Open any `.http` or `.rest` file to edit requests with syntax highlighting and run them via the integrated **HTTP Client** side panel.

### File Syntax Example
```http
@baseUrl = https://api.example.com

### List users
GET {{baseUrl}}/users?limit=10
Authorization: Bearer {{token}}
Accept: application/json

### Create user
POST {{baseUrl}}/users
Content-Type: application/json
X-Request-Id: {{$uuid}}

{
  "name": "Ada",
  "createdAt": "{{$isoTimestamp}}"
}
```

### Environments & Variables
- Define environments in `http-client.env.json` and sensitive overrides in `http-client.private.env.json` (searched from the `.http` file's directory up to the workspace root). Variables in a `"$shared"` block apply to every environment.
- **Built-in dynamic variables:**
  - `{{$uuid}}` / `{{$random.uuid}}` — random UUID v4
  - `{{$timestamp}}` — current Unix timestamp (seconds)
  - `{{$isoTimestamp}}` — current UTC ISO-8601 timestamp
  - `{{$randomInt}}` / `{{$randomInt min max}}` — cryptographically random integer
  - `{{$processEnv VAR_NAME}}` — OS environment variable
  - `{{$dotenv VAR_NAME}}` — value loaded from project `.env`
- **Execution & Response Viewer:** click the inline gutter **`▶`** icon or press **`⌘↵`** (even with unsaved edits!), switch environments from the toolbar, cancel in-flight requests, inspect **Body** (formatted JSON or Raw), **Headers**, **Request**, redirect chain, response size & duration, or **Copy as cURL**.

---

## 6. Debugger, Test Runner, Error Checker & Profiler

### Visual Debugger (Go, Python, TypeScript/JS, Rust tests)
- Click or hover the slim editor gutter (or press `⌘F8`) to toggle red breakpoints.
- **Adapters:**
  - **Go:** Delve (`dlv`) over DAP (one-click inline install via Tools Manager).
  - **Python:** `debugpy` over DAP (one-click inline install via Tools Manager).
  - **TypeScript / JavaScript:** built-in Node.js V8 Inspector over CDP (with `--experimental-strip-types` for `.ts` — zero extra adapter needed). `vitest` and `jest` tests are debugged inside their own runner, breakpoints in `.ts` source map to the transformed code.
  - **Rust tests:** `cargo test --no-run` builds the test binary, then `lldb-dap` runs the single test (comes with the Xcode Command Line Tools on macOS, `brew install llvm` or `apt install lldb` elsewhere).
- Configure entrypoint & CLI arguments right from the **Debug** panel; step with `F8` (Step Over), `F7` (Step Into), `⇧F8` (Step Out), `F9` (Continue), `⌘F2` (Stop); inspect Call Stack frames, expand Local Variables, and evaluate expressions live.

### Built-in Test Runner
- Displays inline green **`▶`** run and debug icons in the editor gutter beside `go test`, `pytest`, `vitest`/`jest` and `cargo test` tests.
- The **Tests** panel finds every test of the project, in every sub-project, without running any project code: sub-project → file → class / `describe` / module → test. Each sub-project runs with its own toolchain from its own folder:
  - **Go:** each `go.mod` is a module, tests run with `go test -run` per package.
  - **Python:** `pytest` from the sub-project's own `.venv` (its `pytest.ini`, `conftest.py` and Django settings apply); a Django project without pytest runs `manage.py test`.
  - **TypeScript/JavaScript:** each `package.json` with its own `vitest` or `jest` (also hoisted to a workspace root), else `node --test`.
  - **Rust:** each crate, Cargo workspace members included; unit tests, `tests/*.rs` and `#[tokio::test]`-style tests run with `cargo test -- --exact`.
  - **Other languages:** add a test command for a folder (**+** in the panel: `make test`, `mix test`, `dotnet test`…). It shows as one entry and passes when the command exits with 0. Stored in `.scarp/tests.json` to share with the team.
- Check the tests you need and press **Run Selected**: fully checked files and sub-projects run whole, the rest by name, so no unchecked test runs. The checked set is remembered per project. **Run Failed** reruns what failed last; **Debug** starts the visual debugger on the highlighted Go, pytest, `vitest`, `jest`, `node --test` or Rust test.
- Live pass/fail statuses on every level, test by test as they finish (subtests and parametrized cases roll up into their test, a file that fails to import is marked failed), durations, name filter, failed-only filter, the failure output of the highlighted test, and **Stop**, which ends the runner with all its worker processes. The tree refreshes when you save a test file.
- **Settings → Files & General → Tests → Test Tree: Groups, Related Tests and History** (off by default) adds:
  - **Group by** folder, file or status. **By Folder** puts files in their folders, so a Django backend reads `backend (tests/) → access → test_admin.py` (folder chains with one child merge into one row); a fully checked folder of a `pytest` sub-project runs as that folder (`pytest tests/access`). **By Status** lists Running, Failed, Slow (over 1 s, slowest first, up to 100), Not Run, Passed and Skipped. Every group, sub-project and folder shows its failed, passed and total counts, and its **▶** runs it.
  - **Related tests** on top of the tree: affected by **uncommitted changes** (follows the git status as you edit), by the **branch's changes** since it left `origin/HEAD` (or `main` / `master`, untracked files included), or related to the **file open in the editor**. A test file is related when it changed, imports a changed module (Python, also relative imports; JS/TS relative imports, `vi.mock` / `jest.mock`), lies in the same Go package or Rust crate, belongs to the same Django app (the folder with `apps.py`, or `tests/<app>/`), lies under a changed `conftest.py`, or is named after the changed file (`test_models.py` for `models.py` in the same app, `tree.test.ts` for `tree.ts`). Each file says why; nothing of the project runs to find out.
  - **Previous / Next Failed Test** (`⇧F8` / `F8` in the tree) through the whole tree, expanding what hides it.
  - **Run history** per project, kept across restarts: statuses and durations of tests not run this session, the last 30 runs (**◷**), and marks on tests that failed after passing (**new**), failed several runs in a row (**×3**) or flipped between passing and failing at least three times in their last 10 runs (**flaky**). **Clear History…** asks first.

### Project-Wide Error Checker (`Problems`)
- One-click **`▶ Check Project Errors`** (or targeted `Go` / `Py` / `TS` checks) runs `go vet ./...`, Python `ruff` / `pyright` / stdlib `ast.parse`, and TypeScript `tsc --noEmit`, feeding diagnostics into both the **Problems** list and inline editor squiggles.

### Built-in CPU & Memory Profiler
- Profile the active file or test from the **Profiler** panel or editor context menu:
  - **Go:** `go test` / binary `pprof` (`-cpuprofile` & `-memprofile`)
  - **Python:** stdlib `cProfile` (CPU) & `tracemalloc` (Memory)
  - **TypeScript / JavaScript:** Node.js V8 `--cpu-prof` & `--heap-prof`
- Displays Self/Total heat bars, **`My Code`** filter (hiding stdlib/vendor frames), column sorting, and one-click jump to `file:line` hotspots.

---

## 7. Run Configurations, Ports & Pro Split Terminal

### Run Configurations
Named launch commands per project, edited in the **Run Configurations** dialog (its title names the project). Scarp keeps them in its own settings folder (`<ConfigDir>/scarp/runconfigs/`), so nothing new appears in the project's Git status. Tick **Share** on a configuration to store it in `<project>/.scarp/run.json` instead, for your team to commit; unticking asks first, and the file is removed when nothing shared is left in it. A `run.json` from the repository is read as shared configurations. The shared file looks like this:

```json
{
  "version": 1,
  "configurations": [
    {
      "id": "api-dev",
      "name": "API Server",
      "command": "go run ./cmd/api",
      "cwd": "backend",
      "envFile": ".env.local",
      "env": {
        "LOG_LEVEL": "debug"
      }
    }
  ]
}
```

Variables from `envFile` are loaded first, with explicit `env` keys overriding them.

**Python configurations:** the **+** button offers **Python** or **Shell Command**. A Python configuration builds the command line itself, so nobody types the interpreter path:

```json
{
  "id": "run-2",
  "name": "Django server",
  "type": "python",
  "command": "",
  "python": { "interpreter": "", "mode": "django", "script": "src/manage.py", "module": "", "args": "runserver" },
  "cwd": "src",
  "envFile": ".env",
  "env": {}
}
```

<p align="center"><img src="images/run-python-config.png" alt="Run Configurations dialog with a FastAPI configuration using the sub-project's virtualenv" width="560" /></p>

- **Run:** Script (`python main.py …`), Module (`python -m pkg …`), Django (`manage.py` + a command, `runserver` by default) or FastAPI (`python -m uvicorn main:app`, `--reload` by default). A new Python configuration is prefilled from the project: the nearest `manage.py`, or a `main.py`/`app.py` that creates `FastAPI()`.
- **Interpreter:** Auto picks the nearest virtualenv (`.venv`, `venv`, `env`) from the working directory up to the project root, so in a monorepo each sub-project runs with its own; then a Poetry environment kept outside the project, then the pyenv version from `.python-version`, then `python3` on `PATH`. The dropdown lists every interpreter found, or **Other...** for any path. A pinned interpreter that disappears stops the run with a clear error instead of silently using another Python.
- The virtualenv is activated for the process (`VIRTUAL_ENV`, its `bin` first on `PATH`), and a **Will run** line shows the exact command.
- The debugger and the pytest runner use the same lookup, starting from the file being debugged or tested.

<p align="center"><img src="images/tests-tree.png" alt="Tests panel: tests related to the open file on top, checked tests run, one failure with its output" width="900" /></p>

**Title bar Run widget:** the list holds the configurations of every open project, grouped by project (the current one first); each one runs in its own project (folder, environment, trust), and picking another project's configuration and pressing Run switches to that project's tab. The pick is remembered per project tab. While the selected configuration runs, the green Run button turns into **Rerun** (a circular arrow with a green dot; `⌃R`, or `Shift+F10` on Linux and Windows, restarts it in its own output tab) and a red **Stop** button appears next to it. Running configurations are marked with `●` in the configuration list. When the selected configuration is idle but others of the project run, Stop shows how many and offers each of them and **Stop All**. Only the active project's runs count, so sub-projects of a monorepo opened as separate projects never mix, and it works the same when the Run tool window is in its own window.

**Failure hints:** when a run fails with an error Scarp recognizes, a bar above the output explains it and offers a fix: `uv run` on a `pyproject.toml` without a `[project]` table (**Convert to Python Configuration**, which opens the converted configuration for review), a missing Python module, a script that is not there, a command that is not installed, or a port that is already in use. For a busy port the bar names the port and the process holding it (`Port 8080 is used by node (pid 4120)`), read from the error messages of Go, Node, Python (uvicorn, Flask), Spring, Vite, Puma and Docker, with **Show in Ports** and **Stop It & Rerun** (asks first, stops the holder, waits for the port to free up and starts the configuration again).

### Ports Tool Window
The **Ports** tool window (on the left bottom stripe, or **Find Action → Open Ports**) lists every TCP port listening on this machine:

<p align="center"><img src="images/ports.png" alt="Ports tool window: listening ports with their process, PID and owner (run configuration, terminal or Docker container)" width="900" /></p>


- **Columns:** port, bind address (**All interfaces** or the exact addresses, with a `local` tag for loopback-only ports), process and its full command line, PID, and **owner**: the run configuration, terminal or Docker container it belongs to. IPv4 and IPv6 sockets of one process are one row. A process counts as a run configuration's or terminal's when that session's shell is among its parents; a container owns the host ports it publishes (Docker Desktop and OrbStack listen through their own proxy, so the port decides). Clicking the owner shows that run's output, the terminal or the container in the Docker tool window.
- **Actions** (row buttons and right-click): **Open in Browser** (`http://localhost:PORT`), **Copy URL**, **Copy PID**, **Copy Command Line**, and **Stop**: a run configuration stops through its own Stop, a container through `docker stop`, any other process gets SIGTERM; if it is still running three seconds later Scarp offers **Force Kill** (SIGKILL). Every stop asks first.
- **Guards:** Scarp never stops pid 1, itself or the programs that started it, or another user's process (those rows are read-only and say why), and right before signalling it checks again that the pid still listens on that port, so a pid reused by another program in the meantime is left alone.
- **Filter & refresh:** filter by port, process, PID or owner; **Hide system processes** (on by default) hides other users' processes and OS services such as AirPlay (`ControlCenter` on 5000/7000) and Handoff (`rapportd`), but typing a port number always shows who holds it. The list refreshes every 3 seconds while the tool window is on screen, and not at all when it is hidden.
- **Platforms:** macOS and Linux read sockets with `lsof` (`ss` on Linux without `lsof`); Windows is not supported yet.

### Pro Per-Project Split Terminal (`⌘\``)
- **Isolated per project:** each open project owns its own terminal tabs and recursive **Split Right / Split Down** pane layout. Splitting or closing a pane never restarts the other panes: their shell session, scrollback and running processes stay as they are. Switching project tabs keeps background terminals running; closing a project tab or quitting Scarp detects active child processes and stops them cleanly (asking first: **Stop and Close** for a project, **Stop All and Quit** when quitting).
- **Shell Choice (`Settings → Terminal → Shell`):** new terminals use the system default shell, any shell from `/etc/shells` or Homebrew, or a custom path; an invalid path falls back to the default with a warning. On Windows the terminal runs in a ConPTY pseudo console; the default is PowerShell 7 (else Windows PowerShell), and cmd, Git Bash and WSL are offered. Run Configurations pass the command the way each shell expects (`-lc`, `-Command`, `/S /C`), and closing a terminal stops everything started in it.
- **Nerd Font Icons With Any Font:** prompt icons (Powerlevel10k, Starship, oh-my-posh) render whatever terminal font is picked: an installed Symbols Nerd Font or the one bundled with Scarp fills in the missing glyphs. Presets include **JetBrainsMono Nerd Font**, **MesloLGS Nerd Font** and **Hack Nerd Font**.
- **Login Shell PATH:** loads your login shell environment at startup so GUI launches from `/Applications/Scarp.app` see Homebrew, Go, Node, pyenv, nvm, and Rust binaries automatically. The `PATH` it prints is saved, so later starts show the window at once with the saved one and refresh it from the shell in the background.
- **Smart Output Highlighting:** automatically adds theme-aware ANSI colors to plain, uncolored logs (log levels like `ERROR`/`WARN`/`INFO`/`DEBUG`, timestamps, URLs, `[process]` prefixes with stable per-process colors, `key=value` pairs, and `PASS`/`FAIL` markers) while leaving already-colored output and full-screen apps (`vim`, `htop`, `less`) untouched.
- **Command Blocks (`Settings → Terminal → Command Blocks`, on by default):** in zsh and bash each command and its output form a block. A thin bar left of it turns red when the command failed (hover it for the exit code). Hover a block for **Copy Output**, **Copy Command**, **Copy All** and **Save…**, or right-click it for the same; click the bar to select the whole block, and `⌘↑` / `⌘↓` select the previous / next command. Blocks come from a small integration script Scarp loads when the shell starts, after your own `.zshrc` / `.bash_profile` (your files are never changed). Full-screen programs (`vim`, `less`) and `clear` work as before. Other shells, SSH and Docker terminals have no blocks.
- **macOS line editing:** `⌥←` / `⌥→` jump by word, `⌘←` / `⌘→` go to the start / end of the line and `⌘⌫` deletes to the start of the line, in any shell (also over SSH and in Docker). Full-screen programs (`vim`, `less`) get the keys unchanged.
- **Clickable `file:line` Links:** click file paths and stack-trace lines in terminal output to jump directly to that line in the editor.
- **Batched PTY Streaming:** coalesces high-volume terminal output into larger frames to keep the UI responsive and CPU usage low.

---

## 8. Rich Diagrams, Markdown & Media Preview

Switch any supported file between **`Code`**, **`Split`**, and **`Preview`** modes (with Fullscreen `⤢` / `Esc`, GPU-composited Pan/Zoom, hue-preserving Dark/Light mode, and SVG/PNG export):

- **PlantUML** (`.puml`, `.plantuml`, `.iuml`) — renders via local `plantuml` + Graphviz with automatic server fallback.
- **Graphviz** (`@startdot`, `.dot`, `.gv`) — renders directly via local `dot -Tsvg` with Kroki fallback.
- **Mermaid** (`.mmd`, `.mermaid`) — live client-side rendering.
- **Markdown** (`.md`) — GitHub Flavored Markdown with relative local images, clickable workspace file links, HTML/SVG sanitization, and live embedded PlantUML/Mermaid diagram blocks.
- **CSV and Excel tables:**
  - **CSV / TSV** (`.csv`, `.tsv`) opens as a table, with **Code**, **Split** and **Table** modes. The delimiter (`,` `;` tab `|`) is found automatically, quoted fields may hold line breaks, and the table follows unsaved edits of the text. Edit in Code or Split. A jump to a line (from Search, for example) opens the text.
  - **Excel** (`.xlsx`, `.xlsm`, `.xltx`, `.xltm`) opens read-only with a tab per sheet (hidden sheets in italics). Numbers and dates keep their Excel format; dates in Excel's regional short format are shown as `2026-06-02`. A formula saved without a result is shown as the formula. Macros never run. Colors, charts and images are not shown: use **Open Externally** for them, for `.xls` and for password-protected files. Workbooks in Remote SSH projects are not shown.
  - **In the table:** filter rows (`⌘F`), use the first row as the header or not, drag column borders, select with the mouse, arrows, `⇧` or `⌘A`, and copy with `⌘C` (pastes into spreadsheets as cells). The full text of the selected cell is shown below the table. A sheet with more than a million cells shows its first rows and says so.
- **Media Viewers** — **SVG**, **Image Viewer** (`.png`, `.jpg`, `.jpeg`, `.webp`, `.gif`, `.bmp`, `.ico` with transparency checkerboard & Pan/Zoom), **PDF Viewer** (`.pdf`), and **Audio/Video Player** streamed via Scarp's local media handler.
- **Trackpad Pan/Zoom** — In diagram, SVG and image previews, pinch zooms at the fingers, two-finger scroll pans, `⌘`+wheel zooms, drag pans, double-click toggles 100% / fit, and `⌘+` / `⌘-` / `⌘0` zoom the canvas (instead of the whole UI) while the pointer is over it. PlantUML/Mermaid blocks inside Markdown get a **⤢ Zoom** button that opens them in a fullscreen zoomable view.

---

## 9. Remote SSH & Docker Services

- **Remote SSH Panel:** parse and edit `~/.ssh/config` visually or raw, connect with detached OpenSSH `ControlMaster` multiplexing (works over plain SSH with zero remote install by default), browse remote folders with remembered recent paths, and open any remote directory as a full **Project Tab** (file tree, Quick Open, remote search, remote Git, and pre-cd'd SSH terminal).
- **Password sign-in:** each host signs in with an SSH key or a password. The password is kept in the OS keychain (or asked on every connect), handed to OpenSSH through Scarp's own askpass over a private socket (never in arguments, environment or files), and asked at most once per connection: files, Git, Docker, the helper and SSH terminals share it. One try per connect, and a saved password the server rejects is not retried until a new one is typed, so a changed password cannot get you banned by fail2ban. Jump host passwords, key passphrases, one-time codes and new host keys appear as prompts.
- **Optional Remote Helper (`scarp-server`):** static Go binary (`linux/amd64` and `linux/arm64`, bundled with compiled-in SHA-256 verification) that runs strictly over the existing SSH stdio stream (`~/.scarp-server/<ver>/scarp-server --stdio`, no root, no open ports, exits on disconnect or idle):
  - **Per-server control:** non-blocking first-connection banner (**Install** / **Not now** / **Never for this server**), permanent header status chip (showing version, uptime, memory, index size, watch mode, detected server tools, **Restart**, **Reindex**, **Disable**, and confirmed **Remove from server…**), plus an **Ask / Install automatically / Don't install** policy in host settings.
  - **Fast Go to File & Trigram Search:** server-side in-memory file index (respecting `.gitignore` and ignore rules, cached in `~/.scarp-server/cache/` up to 200 MB) and trigram-accelerated text search with request cancellation and automatic memory guardrails.
  - **Live File Watching & Atomic Saves:** `inotify` directory watching (with automatic 5-second polling fallback and hint when `fs.inotify.max_user_watches` is reached) pushes debounced batches to update the remote tree and reload unmodified tabs live; writes use same-directory temp + `fsync` + atomic `rename` with SHA-256 conflict detection and symlink/mode preservation (plain-SSH saves also use temp+rename atomicity).
  - **Remote Language Servers (Monorepos Included):** detects sub-projects (`pyproject.toml`, `.venv`, `go.mod`, `package.json`, `Cargo.toml`) and installed servers on the host, proxies stdio LSP traffic over `scarp-server` with automatic `file://` ↔ `ssh://` URI rewriting (enabling diagnostics, hover, completion, ⌘-click Go to Definition, references, code actions, and rename on remote projects while honoring Workspace Trust).
  - **Automatic Fallback:** any unsupported platform, checksum mismatch, `noexec` home, or repeated crash falls back transparently to plain SSH without disrupting your remote session.
- **2-Column Docker Services Panel:** automatically follows your local Docker daemon or the active Remote SSH host. Shows Compose-grouped stacks & containers (start/restart/stop stack or container), live streaming logs with filter & pause (new lines are applied in batches every 50 ms, so a container printing hundreds of lines a second does not freeze the UI), Properties & Ports, Mounts, searchable Env inspector, `>_ Exec` shell, and Images/Volumes tables.

---

## 10. Languages & Tools Manager

Open **`Settings → Languages & Tools`** (or click `LSP: ...` in the StatusBar → **Install Tools…**) to install, update, or remove tools in Scarp's isolated directory (`<ConfigDir>/scarp/tools/`):

- **LSP Servers:** `pyright` (Python), `gopls` (Go), `typescript-language-server` (TS/JS), `svelteserver` (Svelte), `rust-analyzer` (Rust).
- **Formatters (`⌥⌘L`):** `ruff` (Python), `prettier` (JS/TS/CSS/HTML/JSON/YAML/MD/Svelte), `goimports` (Go).
- **Debuggers:** `dlv` (Go Delve), `debugpy` (Python).

Scarp never mutates your global system binaries and automatically falls back to workspace symbol + current-file completion when no LSP is installed.

**Project Tools:** when a project opens, Scarp looks at its project files and those of sub-projects two levels down (`pyproject.toml`, `requirements.txt`, `setup.py`, `Pipfile`, `go.mod`, `package.json`, `tsconfig.json`, `svelte.config.js`, `Cargo.toml`; `node_modules`, `vendor`, virtualenvs and build output are skipped) and, if language servers or formatters for those languages are missing, shows one notification with **Install All**, **Show List** and **Not for This Project** (remembered per project). `Settings → Project Tools` (also in Find Action) lists every language server, formatter and debugger the project uses, grouped by kind, each with what it does, which folders need it, and its status: Installed (with version, installed by Scarp or from the system), Not installed with an **Install** button, or the missing prerequisite (Node.js, Go, Python). **Install All Missing** installs the rest; the missing count shows next to the section name.

<p align="center"><img src="images/settings-project-tools.png" alt="Settings, Project Tools listing language servers and formatters with their status" width="520" /></p>

### Language Servers

**`Settings → Language Servers`** lists every language server Scarp can start, built-in and your own, with its live state for the open project (running, where its binary was found, not found with the install command, or the last lines it printed before it crashed).

- **Add any LSP server** that speaks stdio: name, language ids, file extensions, command (with a file picker), arguments, environment (`NAME=value`, `$VAR` expands), `initializationOptions` and `settings` (JSON, answered to `workspace/configuration`), and an optional highlighting mode for languages Scarp does not know (C, C++, C#, Java, Kotlin, Lua, Ruby, Swift, Haskell, OCaml and more). Extensions only apply to files Scarp would otherwise open as Plain Text.
- **Change or turn off built-in servers:** edits apply on top of the built-in definition; **Reset** brings the defaults back. Delete and Reset always ask first.
- **Per-project servers:** `.scarp/lsp.json` (`{"servers": [...]}`, same fields) adds servers or overrides single fields by `id`, e.g. `{"id": "python", "settings": {...}}`. It is used only in trusted projects, because it names commands Scarp runs. Saving the file restarts the project's servers.
- **Monorepos:** a server with root markers runs once per sub-project, in the nearest folder holding a marker (`pyproject.toml`/`.venv` for Python, `go.mod`, `package.json`/`tsconfig.json`, `Cargo.toml`). Python servers get the sub-project's virtualenv (`VIRTUAL_ENV`, venv `bin` first on `PATH`, `python.pythonPath`), so Go to Definition opens library code from that venv. Custom servers take a **Sub-project markers** list.
- **Errors you can act on:** a missing server shows one notification with its install command; a crash shows the server's stderr. After 3 crashes in a minute Scarp stops restarting it until you press **Restart**.
- **Restart & reindex:** click `LSP: ...` in the StatusBar (or use Find Action) for **Restart Language Servers** and **Reindex Project** (restarts servers and rebuilds the symbol index); the same menu opens **Language Servers…** and **Install Tools…**. The StatusBar shows `(off)` or `(crashed)` next to a server that is not running.

<p align="center"><img src="images/settings-language-servers.png" alt="Settings, Language Servers" width="520" /></p>

---

## 11. Workspace Trust & Security Hardening

- **Workspace Trust (Restricted Mode):** opening a repository for the first time starts it in **Restricted Mode**. In Restricted Mode, Scarp never automatically launches project-local binaries (`node_modules/.bin`, `.venv/bin`, etc.) for LSPs or formatters, and prompts via the **Trust Prompt** modal before executing explicit Run, Test, Debug, or Profile commands. Git in a restricted project ignores every program the repository names in its own `.git/config` or `.git/hooks` (fsmonitor, filters, textconv, merge drivers, hooks, credential helpers, upload-pack, `ext::` remotes); your global Git settings keep working. External diff tools are never used inside Scarp, since it reads Git's own diff format.
- **AI Assistants (MCP):** with **Settings → Privacy & Security → AI Assistants (MCP) → Let AI Clients Read From Scarp** (off by default), an AI client that you connect on this computer can read from the running Scarp over the Model Context Protocol. **Copy Command** gives the line that adds Scarp to Claude Code, **Copy Configuration** the `mcpServers` entry for other clients with local servers.
  - **Tools:** `ci_pipelines` lists the latest Woodpecker or GitHub Actions pipelines (by branch or state); `ci_failure` says why one failed: the state of its steps and, for the failed ones, the end of the log and the lines around the first error. Without a number it takes the latest failed pipeline and says when a newer one on that branch passed.
  - **Which project:** the one the client runs in, or the one it names. Only projects open in Scarp can be read; when the client's own folder is not open, the project in front answers and the reply says so. In a monorepo the closest repository around the folder is used, else the one the Git tools work on.
  - **Limits:** read only: no tool can change a pipeline, also with **Allow Actions** on. CI tokens stay in the keychain, and passwords and keys that Scarp recognizes in logs are masked (it cannot recognize all of them). What a client reads goes to the AI service behind it.
  - **How it connects:** the client starts `scarp --mcp`, a process without a window that asks the running Scarp over a local socket (`<ConfigDir>/scarp/mcp/`, only your user can open it, with a new random token each time Scarp starts). No network port is opened. **MCP** in the status bar shows that this is on; its tooltip names the last request.
- **Parent Inheritance:** trusting a parent directory (e.g. `~/dev`) automatically trusts projects inside it; trusted roots are stored in `<ConfigDir>/scarp/trusted-projects.json` (`0600`).
- **Sanitization & Atomic Writes:** Markdown previews, PR descriptions/comments, and SVG renders pass through strict HTML/SVG/URL sanitization (`sanitize.ts`). Settings, run configs, trust lists, and database secrets are written atomically via temp-file rename (`fsutil.WriteFileAtomic`).

---

## 12. Themes, Tool Window Layout & Draggable Dialogs

- **Appearance & Themes (`Settings → Appearance`):**
  - Switch between **Dark**, **Light**, and **System** appearance modes.
  - **18 WCAG AA contrast-verified presets:** Default Dark, Default Light, Catppuccin (Dark & Light), Dracula, Everforest (Dark & Light), Gruvbox Material (Dark & Light), Monokai, Nord, One Dark Pro, One Light, Tokyo Night, Tokyo Night Day, Solarized Dark, Solarized Light, and Vesper.
  - Customize background, foreground, and accent overrides, editor/terminal font family & size, and UI zoom (`⌘+` / `⌘-` / `⌘0`).
  - Light themes switch the Scarp logo (Welcome screen, title bar, status bar) to a dark version so it stays readable.
  - **Custom color themes:** JSON files in `<ConfigDir>/scarp/themes` appear in Color Theme next to the built-ins (light, dark or both variants; `extends` a built-in theme to change only a few colors). Saved changes apply right away; a broken file is skipped and its problem (file, line, field) is shown in Settings and as a notification. **Open Themes Folder** opens it. Format: [THEMES.md](THEMES.md).
  - **Icon packs:** **Line** (default), **Tiles**, **Bubble** and **Bauhaus** redraw the tool window, title bar and file tree icons. Each color theme brings its own pack (**Match Theme**); picking a pack in Settings uses it with every theme. Custom packs are folders with `manifest.json` + SVGs in `<ConfigDir>/scarp/icons`; missing icons fall back to Line, and every SVG is sanitized (no scripts, styles or external references). The Docker tool window is a whale carrying containers in every pack.

<p align="center"><img src="images/settings-appearance.png" alt="Settings, Appearance with color theme and icon pack" width="520" />&nbsp;<img src="images/overview-light.png" alt="Scarp in the default light theme" width="520" /></p>

- **4-Stripe Drag-and-Drop Tool Windows:** tool window buttons sit on four stripes (**left top**, **left bottom**, **right top**, **right bottom**) and can be dragged freely between stripes or moved via context menu. Left and right side panes can be open simultaneously; layout persists in `settings.json`.
- **Bottom Tool Windows:** the bottom panel shows one tool at a time with only its own tabs: **Terminal** (⌘\`), **Run** (run configuration output, Tests, Profiler; ⌘4), **Debug** (⌘5), **Problems** (Problems, TODO; ⌘6), **Database** (⌘7), **Docker** (⌘8), **Ports**, **CI**, **Git** (Log, Console, File History, Pull Requests; ⌘9) and **Activity** (Activity, Logs). Activity has no stripe button: it opens from the Notifications drawer, View → Activity Log or View → Logs. Reopening a tool returns to the tab it showed last; hiding the panel keeps terminals and running configurations alive.
- **Panels per Project:** each project tab keeps its own tool panels: which tool the bottom panel (and a left or right dock) shows, its tab, whether the panel is open, and its floating tools. Switching project tabs swaps them, a project shown for the first time starts with the panels of the one shown before it, and a restart shows every project as it was left (saved per project in `panels.json`). Panel height, where each tool is docked and tools in their own windows are shared by all projects.
- **Run Tool Window:** each launched run configuration gets its own output tab with a status dot, Rerun, Stop, Scroll to End and Clear; launching the same configuration again restarts it in its tab.
- **Rearrangeable Toolbars:** drag the buttons of the Git Log rail, the Run rail and the title bar groups to change their order; it is saved in `settings.json` (`toolbarOrders`). Right-click the tool window stripe → Reset Tool Window Layout & Button Order restores the defaults.
- **Customizable Toolbars** (**Settings → Appearance → Customizable Toolbars**, off by default): right-click a button on a tool window stripe, the Git Log rail, the Run rail or the title bar → **Hide**; right-click empty space there → **Toolbar Settings…** lists every button with a checkbox and **Show All**. A hidden tool window still opens from the menu and its shortcut. Drag one of the title bar's Git buttons (Back, Forward, Commit, Fetch, Update, Push) into the middle of the title bar, where a drop area lights up, to move the whole group to the center of the window, and drag it back to the left the same way, or use **Move Git Buttons to the Center / Left** in the right-click menu. Saved in `settings.json` (`toolbarHidden`, `titleGitPlacement`); turning the setting off shows every button on the left again and keeps your choices for next time.
- **Full screen on macOS:** the title bar drops the room it keeps for the window buttons while the window is full screen, where macOS hides them.
- **Dock / Float Tool Windows:** every bottom tool window can be docked at the bottom, left or right, or float over the editor. Drag its header to tear it off or to dock it (drop zones light up at the edges), or use the header's Float button and ⋯ → Dock Bottom / Left / Right / Float. Placement and sizes are saved (`toolWindowDocks`); terminals and running processes keep running while a window moves. Docker and Database stack their list above the details when narrow.
- **Main Window Place:** Scarp opens on the monitor where it was when you quit, at the same position and size, zoomed or full screen if it was. The place is saved a second after the window stops moving, so it survives a crash. If that monitor is unplugged, the window opens in the middle of the main screen, shrunk to fit, never off screen.
- **Terminal in Its Own Window:** the Terminal's header button (or ⋯ → Open in New Window) moves it into a separate native window that can go to another monitor. Its tabs, splits and running commands move with it: the shells keep running and the new window replays their recent output (about 1 MB per terminal), then continues live. It shows the Terminal of the project active in the main window; file links open in the main window. **Dock Back** (or closing the window) returns it where it was docked, with the same sessions. The window's position and size are remembered (a window left on an unplugged monitor reopens on the main screen), and a Terminal that was in its own window when Scarp quit opens there again. Closing a project or quitting stops what runs in it, wherever it is shown. **Problems/TODO, Ports, CI and Activity/Logs** can move into their own window the same way: they show the main window's active project, and their actions that open something (a file, a commit, Settings, a confirmation) run in the main window, which comes forward. **Docker** moves too: its window lists containers, live logs and inspect data of the active project's host (or the host picked there), asks before removing anything in that window, and **Exec** opens the shell in the Terminal. **Run** (Output, Tests, Profiler) moves as well: running configurations keep running and their output moves with them, a finished or stopped run shows its output in the new place and is never started again by the move, and Rerun, ⌃R, Stop and the Ports tool's Stop work from either window. **Git** (Log, Console, File History, Pull Requests) moves too: the window shows the main window's active project, selecting commits and filters work there, and every git action (checkout, fetch, branch, cherry-pick, reset and the rest) runs in the main window, where its confirmations and dialogs appear; Git File History opened from the main window shows up in the Git window. A tool window opens as a normal window even when the main window is full screen on macOS. Each new window opens shifted from the ones already open, so none hides another. **Tools Window:** ⋯ → **Move to Tools Window** puts a tool into one shared window that holds several tools as tabs (for example Terminal, Run and Ports side by side on the second monitor); each tab keeps working while another is shown. In a tool's own window ⋯ → Move to Tools Window, and in the Tools Window ⋯ → Move to Own Window, move it between the two without docking it back. Dock Back returns one tool and leaves the others; closing the Tools Window returns all of them. It reopens with its tools after a restart.

<p align="center"><img src="images/tool-window-menu.png" alt="A bottom tool window's ⋯ menu: dock, float, Open in New Window, Move to Tools Window" width="380" /></p>

- **Unified Draggable Dialogs:** dialogs share a consistent look and can be dragged anywhere on screen by their title bar.
- **Delete Confirmation:** every delete, discard and reset (branches, tags, stashes, files, remotes, connections, reverting diff blocks and more) asks first in one consistent dialog, with Cancel focused.
- **Native Path Pickers:** every file or folder path field (run configurations, database certificates and SQLite files, SSH `IdentityFile`, Git Log path filter) has a button that opens the system file dialog; paths inside the project are shown relative to it, paths in your home folder as `~/…`.
- **Project Tabs:** the open project tab is tinted with the project's color badge (the same one as in the title bar), other tabs are muted.
- **Activity on project tabs:** a green dot when run configurations of the project run (with their number when there are several), a terminal mark while a command runs in one of its terminals (zsh/bash with command blocks on), and a thin bar with the percentage when the running program reports progress. When a terminal command that took over 10 seconds or a run configuration ends while its project is in the background, the tab shows ✓ or ✗ until you open it (stopping it yourself leaves no mark). Hover the tab to see what runs and for how long.
- **Recent Projects:** the project switcher in the title bar and the Welcome screen list open and recent projects. Hover a recent project and press **×** (or right-click it → **Remove from Recent Projects**) to take it off the list; Scarp asks first, and only the list changes, the folder stays on disk. A recent project whose folder was deleted or moved offers to be removed when you open it, and missing folders are dropped from the list at the next start.

<p align="center"><img src="images/recent-projects.png" alt="Project switcher with open and recent projects, the hovered recent project shows a remove button" width="420" /></p>

- **Open Files from Finder or Explorer / Default Editor:** Scarp is listed under **Open With** for text, config and source files (JSON, plain text, Markdown, YAML, TOML, XML, CSV, logs, `.ini`/`.conf`/`.env`, scripts and code). **Settings → Files & General → Default Editor** shows which app opens each kind of file now and makes Scarp the default for the ones you tick (macOS may ask you to confirm). On Windows, Scarp registers itself for the current user at every start (no admin rights, also for the portable zip) and **Open Default Apps Settings** opens Scarp's page in Windows Settings, where you pick it, since Windows lets no app set itself as the default; the uninstaller removes the registration. Opening a file while Scarp runs hands it to the running window instead of starting a second Scarp. A file opened from Finder, the Dock icon or `scarp file.json` goes to the open project that holds it (the deepest one, so a sub-project opened on its own wins), else to a recently used Git repository that holds it, else to the **Files** tab: a project tab without a folder that lists the files opened this way and edits them with no tree, Git or language server. Only those files can be read or saved through it. A file double-clicked while Scarp is starting opens once the window is ready. The Files tab is not restored after a restart.

---

## 13. Memory, Runtime & Storage Diagnostics

Click the live RAM meter in the bottom-right StatusBar (or open **`Settings → Memory & Storage`**) to inspect resource usage in real time:

- **Total Memory Breakdown:** separates Scarp's core Go process, WebKit helper processes, LSP servers, and terminal shells — accurately **excluding** user programs you run inside terminals (like dev servers or builds).
- **15-Minute History Chart & Peaks:** samples every 5 seconds to display trends and session peaks for Core, WebView, and Total memory.
- **Go Heap Breakdown:** splits Symbol Indexes, Other Live Heap, Goroutine Stacks, Runtime Metadata, and Free Held Heap.
- **Actionable Hints & Cleanup:** surfaces one-click actions (`Run GC`, `Drop Index`, `Drop Inactive Indexes`) plus per-project memory/disk breakdowns and cache cleanup for Local History, Managed Tools, Settings, and WebKit Cache.
- **Diagnostic Log (`Settings → Files & General → Diagnostics`, on by default):** a local `scarp.log` in `~/Library/Logs/Scarp` records what you need to explain a problem afterwards: the machine (macOS version, Intel or Apple silicon, CPU, memory), errors shown in the UI, JavaScript errors and panics (with stacks; fatal crashes go to `crash.log`), **UI freezes** over 200 ms and **slow clicks and key presses** (from the input to the first painted frame) together with what was busy at that moment (git refresh, language server diagnostics, file watcher events, terminal output), a stuck native main thread, language server / terminal / run process starts, exits and crashes, and git commands slower than a second. Passwords, tokens, keys and credentials in URLs are masked, and SQL, file contents and typed keys are never recorded. Files rotate at 5 MB (about 25 MB in total with `git.log`). The **Logs** tab (next to Activity; **View → Logs**, **Help → Show Logs** or **Show Logs** in Settings) shows `scarp.log`, `git.log` and `crash.log` live as they grow, with All / Warnings / Errors, **Freezes** and **Processes** filters, search, and stacks or git output folded under each line. **Help → Export Logs…** (or the button in Settings) saves all logs plus a short `system.txt` into one zip to send; **Reveal Log File** shows the folder. **Clear Logs…** (after a confirmation) deletes them. Turning the switch off stops every log file at once.
- **Menu Bar Icon (`Settings → Files & General`, on by default):** **Show Icon in the Menu Bar** puts the Scarp icon next to the clock (Show Scarp, Open Project…, Settings…, Check for Updates…, Quit Scarp). Turning it off removes the status item, not only hides it: with several displays macOS keeps a copy on each and recomputes them on the app's main thread whenever displays or Spaces change.
- **Arrow Cursor over Controls:** buttons, tabs and rows keep the arrow (`--cursor-action` in `app.css`), as in native IDEs. Each change of the cursor's shape is a synchronous round trip from the main thread to the macOS window server, which on Macs with several high-resolution displays made hover and clicks lag.
- **Memory Limit (`Settings → Memory & Storage`):** the soft memory limit of Scarp's Go process. **Automatic** (the default) keeps `128 MiB`, so bursts return memory to the OS quickly; **256 MB**, **512 MB**, **1 GB** or **No limit** let the garbage collector run less often, which saves processor time when many large projects are open, at the cost of more memory held after busy moments. **Adaptive** starts at `128 MiB` and goes up a step (256 MB, 512 MB, 1 GB) after a minute short of memory, until the next start; each raise is written to `scarp.log`. The change applies at once, without a restart. It does not cover the WebKit interface processes or language servers. `GOMEMLIMIT`, when set, overrides it.
- **Short of Memory:** Scarp counts its Go process as short of memory when, for a whole minute, the heap it keeps stays above 70% of the limit and the garbage collector takes at least a tenth of its processor time (and over a second of it). The Go card of **Memory & Storage** always shows the collector's share of CPU over the last minute and the limit, the chart draws the limit as a dashed line, and a hint with **Raise limit** appears while it lasts. **Warn When Short of Memory** (`Settings → Memory & Storage`, off by default) also sends a notification with **Raise to …**, once per limit; with Adaptive it tells you the limit was raised.
- **Profiling Scarp itself:** start with `SCARP_PPROF=127.0.0.1:6060` (loopback-only, disabled by default).

---

## 14. In-App Auto-Updater

- Periodically checks GitHub Releases (and on demand via **Settings** or StatusBar) with automatic fallback to `https://github.com/fedigojs/scarp/releases/latest` redirect if the GitHub REST API is rate-limited (HTTP `403`/`429`).
- Validates that release downloads and redirects stay strictly on `https://github.com` / `*.githubusercontent.com`, verifies the **SHA-256 checksum** from `checksums.txt`, verifies **macOS bundle & signing identity**, replaces the installed `.app` bundle (macOS), binary (Linux portable install in `~/.local/bin`) or `scarp.exe` (Windows: the running exe is moved aside to `scarp.exe.old` and removed on the next start), clears quarantine attributes, and relaunches Scarp in one click. A Linux package install (`.deb`, `.rpm`, pacman `.pkg.tar.zst` in `/usr/bin`) can't replace itself: the update notice names the package and the command to install it, with a link to the release page. The new version starts only after the running one has quit; if you cancel the **Quit Scarp?** question (a command still runs, files are unsaved), Scarp stays open and the update takes effect the next time you start it.
- **Update Without Restarting** (**Settings → Files & General**, off by default): when a release changed only the interface, the notice offers **Update Now** instead of **Update & Restart**. Each release publishes its frontend on its own (`Scarp-frontend.tar.gz`) with `frontend.json`, which names the *backend fingerprint*: a hash of everything that goes into the Go binary (Go sources, `go.mod`/`go.sum`, build files, the release workflow and the `@wailsio/runtime` version), but not the frontend, docs, tests or version strings. The update applies only when that fingerprint equals the one built into the running app, so the new UI always talks to the Go code and bindings it was built for; any other release still uses **Update & Restart**. Scarp settles unsaved files and running terminal processes with you first (as before quitting), verifies both files against `checksums.txt`, unpacks the archive (plain files only) into `<ConfigDir>/scarp/frontend-update/`, switches to it and reloads every window. Terminal sessions and test, debug and profiler runs end with the reload. The installed interface is used on later starts while it is newer than the app and built for the same backend; after a full update, or with the setting off, Scarp goes back to the built-in one and removes it.
