# Design: Remote Helper (`scarp-server`)

| | |
|---|---|
| **Status** | Planned, not started. Design only. |
| **Area** | Remote SSH |
| **Platforms (server side)** | Linux `amd64`, Linux `arm64`. FreeBSD later, not in the first version. |
| **Related** | [Roadmap](../ROADMAP.md) · [Feature Guide, Remote SSH](../FEATURES.md#9-remote-ssh--docker-services) |

## 1. Summary

Scarp can open a folder on any SSH host as a full project tab today. Every operation (listing a folder, reading or saving a file, Quick Open, search, Git) is a separate shell command sent over a shared OpenSSH `ControlMaster` connection. Nothing is installed on the server.

This works everywhere, but it has limits:

- Quick Open and project search walk the whole tree on every call (`rg --files` or `find`), which is slow on large projects and on servers without `ripgrep`.
- Scarp cannot see changes made on the server (by `git pull`, a build, another editor or a colleague) until the user refreshes.
- Saving a file is `cat > file`. If the connection drops in the middle, the file on the server is left truncated.
- Language features (go to definition, hover, diagnostics, ⌘-click) do not work on remote projects, because the language servers and the project's toolchain (`.venv`, Go modules, `node_modules`) live on the server, not on the Mac.

The **remote helper** is a small, optional program that Scarp copies to the server and runs over the SSH connection that is already open. It keeps an index of the project, watches files, saves atomically and, later, runs language servers next to the code.

The helper is **optional**. Without it, everything keeps working exactly as today over plain SSH. That remains the default for production servers and for anyone who does not want anything copied to a host.

## 2. Goals and non-goals

**Goals**

- Fast Quick Open (Go to File) and project search on remote projects of 100k+ files.
- Live file tree and editor updates when files change on the server.
- Saves that never leave a half-written file behind.
- Language servers running on the server with the server's own virtual environments and toolchains, so ⌘-click, hover, completion and diagnostics work on remote projects, including monorepos with several sub-projects.
- Zero setup on the server: no root, no package manager, no daemon, no open ports, no runtime dependencies.
- Clear user control: Scarp offers to install, remembers the answer per server, and the user can change it at any time.

**Non-goals**

- Not a general remote shell or remote code execution service. The helper only performs a fixed list of operations (section 7).
- Not a background service. It never runs when Scarp is not connected.
- No root installs, no system-wide files, no `systemd` units, no cron jobs.
- Not a replacement for the SSH terminal, remote Git or the Docker panel. These keep using plain SSH.
- No Windows or macOS servers in this design.

## 3. User experience

### 3.1 First connection to a new server

When the user connects to a server Scarp has not seen before (or has no saved choice for), the remote view shows a non-blocking prompt:

> **Install the Scarp helper on `prod-db-1`?**
> Makes search and Go to File faster, shows file changes live and enables code navigation. About 10 MB in `~/.scarp-server`, runs only while Scarp is connected, no root needed.
>
> **[Install]** **[Not now]** **[Never for this server]**

- **Install**: installs and starts the helper, remembers *Install* for this server.
- **Not now**: does nothing, remembers nothing. The prompt comes back on the next connection.
- **Never for this server**: remembers *Don't install*. Scarp never asks again for this server.

The prompt never blocks the connection. The project opens over plain SSH immediately, and the helper takes over when it is ready.

### 3.2 The "Install helper" button

The remote view header (next to the server name) always shows a small helper status chip, whatever the saved choice is:

| State | Chip | Click |
|---|---|---|
| Not installed | `⬇ Install helper` | Installs now (same as **Install** above) and saves *Install* for this server. |
| Installing | `Installing… 40%` | Shows progress, **Cancel**. |
| Running | `● Helper` (green) | Menu: version, uptime, memory, index size, **Restart**, **Reindex**, **Disable for this server**, **Remove from server…** |
| Outdated | `● Helper (update)` | Updates to the version that matches Scarp. |
| Failed | `● Helper` (red) | Shows the error and **Retry**, **Use plain SSH**. |

So after the user said **Never for this server**, they can still press **Install helper** at any time and get it. The button is small and does not take space from the tree.

### 3.3 Per-server setting

Each server in the Remote SSH settings has a **Helper** field:

- **Ask** (default for new servers)
- **Install automatically**
- **Don't install**

Plus the actions **Install now**, **Update**, **Remove from server…**. The choice is stored per SSH host alias in Scarp's remote state file (next to the remembered folders), not on the server.

### 3.4 Removing

**Remove from server…** goes through the standard delete confirmation dialog (Cancel focused, no "don't ask again"):

> **Remove the Scarp helper from `prod-db-1`?**
> Deletes `~/.scarp-server` on the server (binary, index and logs). Your project files are not touched.

It stops the running helper, deletes `~/.scarp-server` completely and sets the server's choice to **Don't install**.

### 3.5 What the user sees when the helper is not there

Nothing changes compared to today. All remote features keep their current plain-SSH implementation. Features that only exist with the helper (live file watching, code navigation on remote projects) show a short hint with the **Install helper** button instead of being silently missing.

## 4. Architecture

```
 Mac (Scarp)                                           Linux server
 ┌──────────────────────────────┐   SSH (existing     ┌──────────────────────────────────┐
 │ internal/remote              │   ControlMaster)    │ ~/.scarp-server/<version>/        │
 │  ├─ plain SSH backend (today)│ ──────────────────▶ │   scarp-server   (static Go)      │
 │  └─ helper client ───────────┼── ssh host         ─┼─▶ stdin/stdout: JSON-RPC         │
 │       JSON-RPC over stdio    │   ~/.scarp-server/  │    ├─ fs (read, atomic write)     │
 │                              │   <ver>/scarp-server│    ├─ index (files, trigram)      │
 │                              │                     │    ├─ watch (inotify)             │
 │                              │                     │    └─ lsp proxy (stage 3)         │
 └──────────────────────────────┘                     └──────────────────────────────────┘
```

- **One binary**: `scarp-server`, written in Go, built with `CGO_ENABLED=0`, fully static. Expected size 8 to 12 MB. No libc, Node, Python or other runtime required on the server.
- **Transport**: Scarp runs `ssh <alias> ~/.scarp-server/<version>/scarp-server --stdio` through the existing `ControlMaster` socket. The helper talks only over its stdin/stdout. It opens **no network ports** and listens on nothing.
- **Lifetime**: the helper runs as the SSH user and exits when its stdin closes (the connection drops, the project tab closes or Scarp quits). There is no daemon and nothing starts on boot. If the session stays open but idle, the helper also exits after an idle timeout (default 30 minutes with no requests and no open projects).
- **Backend selection in Scarp**: `internal/remote` gets a small interface (list dir, read, write, quick-open, search, watch). Two implementations: the existing shell-command one and the helper client. Each call uses the helper when it is running and healthy, otherwise plain SSH. The UI does not know which one answered.
- **One helper per server connection**, shared by all project tabs open on that server. Each project is registered as a *workspace root* on the helper.

## 5. Installation and updates

### 5.1 Where the binary comes from

Recommended: **bundle the Linux helper binaries inside Scarp's release** (`linux/amd64` and `linux/arm64`, compressed). The SHA-256 of each binary is compiled into the Scarp app at build time.

Why:

- Production servers often have no outbound internet. The server never downloads anything; the Mac uploads the binary.
- The helper version always equals the Scarp version. No compatibility matrix.
- The checksum comes from the signed (or, until signing exists, verified-by-updater) Scarp app itself, not from a file next to the binary, so a tampered download cannot carry a matching checksum.

Cost: roughly +8 to 10 MB compressed for the app download. Alternative (see open questions): download the helper on demand from the GitHub release on the Mac, verified the same way as Scarp's own updater.

### 5.2 Install steps

1. **Detect the platform**: `uname -sm`. Supported: `Linux x86_64` → `amd64`, `Linux aarch64` → `arm64`. Anything else: the chip shows "Not supported on this server (FreeBSD amd64)" and Scarp stays on plain SSH.
2. **Check the home folder**: `$HOME` must exist and be writable; check free space (need about 3× the binary size) and whether the filesystem allows executing files (`noexec` home is detected by trying to run the binary with `--version`).
3. **Upload** through the existing SSH connection to `~/.scarp-server/<version>/scarp-server.tmp` (streamed over stdin of a `cat > …` command, which works even where the SFTP subsystem is disabled; SFTP can be used where it is available).
4. **Verify**: run `sha256sum` (or `--self-check`, which hashes its own executable) and compare with the checksum compiled into Scarp. On mismatch: delete the temp file, show an error, never run it.
5. **Activate**: `chmod 700`, rename `scarp-server.tmp` → `scarp-server` (atomic), run `scarp-server --version` to confirm it starts.
6. **Clean up**: delete any `~/.scarp-server/<other-version>/` folders that are not in use by another running helper (a lock file per version folder tells which ones are running).

Folder layout on the server:

```
~/.scarp-server/                 (0700)
  0.9.0/
    scarp-server                 (0700)
    running.lock                 (held while a helper of this version runs)
  cache/<workspace-hash>/        index files, can be deleted any time
  logs/helper.log                rotated, max 1 MB × 2
```

### 5.3 Updates

When Scarp updates, the next connection finds that the server has an older version. If the server's choice is **Install automatically** or the helper was installed before, Scarp installs the new version (steps above) and starts it; the old folder is removed when no helper of that version is running. If the choice is **Ask**, the chip shows *update* and nothing happens until the user clicks it.

### 5.4 Removal

`Remove from server…` (with confirmation) stops the helper and runs `rm -rf -- "$HOME/.scarp-server"` with the path checked to be exactly that folder. Nothing else on the server is ever created by the helper, so nothing else needs cleaning.

## 6. Protocol

### 6.1 Framing

JSON-RPC 2.0 over the helper's stdin/stdout, with `Content-Length:` header framing (the same framing language servers use, so one reader/writer implementation serves both). Stderr is for logs only and is shown in Scarp's helper log view.

### 6.2 Handshake

The first message from Scarp:

```json
{"jsonrpc":"2.0","id":1,"method":"initialize","params":{
  "protocolVersion": 1,
  "clientVersion": "1.4.0",
  "capabilities": ["fs","index","watch"],
  "limits": {"maxMemoryMB": 256, "maxWatchedDirs": 50000}
}}
```

The helper answers with its own `protocolVersion`, `helperVersion`, platform, and the capabilities it supports. Rules:

- Major mismatch of `protocolVersion`: Scarp stops the helper and offers an update (normally impossible because versions are bundled, but protects against stale binaries).
- Capabilities are negotiated, so a newer Scarp can talk to an older helper for the features both know.

### 6.3 Methods (by stage)

**Stage 1**

| Method | Purpose |
|---|---|
| `workspace/open {root}` | Register a workspace root; starts indexing. Returns a `workspaceId`. |
| `workspace/close {workspaceId}` | Drop the root and its index from memory. |
| `fs/list {path}` | Directory listing (name, kind, size, mtime, mode). |
| `fs/read {path, maxBytes}` | File content (base64 for binary) with `mtime` and content hash. |
| `fs/stat {paths[]}` | Batch stat. |
| `index/files {workspaceId, query, limit}` | Fuzzy Go to File from the in-memory file list. |
| `search/text {workspaceId, query, regex, caseSensitive, include, exclude, maxResults}` | Project search; streams partial results via `$/progress`. |
| `$/cancel {id}` | Cancel a running request (search, indexing). |
| `helper/status` | Memory, index size, uptime, version. |
| `helper/shutdown` | Clean exit. |

**Stage 2**

| Method | Purpose |
|---|---|
| `fs/write {path, content, expectedHash?}` | Atomic save (section 8). Fails with `conflict` if `expectedHash` does not match the current file. |
| `fs/create`, `fs/rename`, `fs/delete` | File operations, confined to workspace roots. Delete still asks for confirmation in the UI first. |
| `watch/changes` (notification) | Batched change events (created, changed, deleted, renamed) per workspace, debounced (~100 ms). |

**Stage 3**

| Method | Purpose |
|---|---|
| `lsp/start {workspaceId, serverId, root}` | Start a language server on the server for a sub-project root. |
| `lsp/message {sessionId, payload}` | Forward a language server message both ways. |
| `lsp/stop {sessionId}` | Stop a language server. |
| `tools/detect {workspaceId}` | Report which language servers and toolchains exist on the server (`.venv`, `go`, `node`, `pyright`, `gopls`…). |

### 6.4 Errors

Standard JSON-RPC error objects with stable string codes in `data.code`: `outside_workspace`, `not_found`, `permission_denied`, `too_large`, `conflict`, `limit_reached`, `unsupported`. Scarp maps each to a plain-English message.

## 7. Security model

The helper runs code on someone's server, so it is designed to do as little as possible.

1. **Runs as the SSH user.** It has exactly the permissions the user already has over SSH, never more. It never asks for or uses `sudo`.
2. **No listening sockets.** Only stdin/stdout of the SSH session. Nothing is reachable from the network; there is no new attack surface on the host.
3. **Whitelisted operations only.** The protocol has no "run this command" or "eval" method. The only process the helper ever starts is a language server in stage 3, and only one configured in Scarp's language server settings for that project. Project-level server config (`.scarp/lsp.json`) is honored only if the remote project is trusted (same Workspace Trust rules as local projects).
4. **Path confinement.** Every `fs/*`, `index/*`, `search/*` and `watch/*` path must resolve (after `..` cleanup and symlink resolution) inside a registered workspace root. Symlinks pointing outside the root are listed but not followed for reads or writes. The only exception is `fs/list` for the folder browser before a project is opened, which is read-only.
5. **Binary integrity.** The binary is verified against a SHA-256 compiled into the Scarp app before it is ever executed, and on every start the helper's `--version` output must match the expected version. When Scarp releases are code-signed, the helper binaries are covered by the same release checksums the updater already verifies.
6. **No persistence.** No daemon, no startup entries, no cron, no changes to shell rc files. When the SSH session closes, the helper exits. All its files are in `~/.scarp-server` with mode `0700`.
7. **No secrets on the server.** The helper never receives passwords, tokens or keys. Git credentials, database secrets and SSH keys stay on the Mac.
8. **Minimal environment.** The helper starts with a clean environment plus `HOME`, `USER`, `PATH`, `LANG`; language servers in stage 3 get the project's virtual environment variables (`VIRTUAL_ENV` etc.) only in trusted projects.

## 8. Atomic saves (stage 2)

`fs/write` writes to a temp file in the **same folder** (`.name.scarp-<random>.tmp`), `fsync`s it, copies the original file's mode (and owner/group when the user is allowed to), then `rename`s it over the target and `fsync`s the folder. If the connection drops at any point, the original file is intact and the temp file is cleaned up on the next start.

Edge cases:

- **Target is a symlink**: write through to the real file (resolve, then do the temp+rename next to the real file), so the link is kept.
- **Hard links or no write permission on the folder** (temp file cannot be created): fall back to in-place write and warn once per file.
- **Conflict detection**: Scarp sends the hash of the content it last loaded. If the file changed on the server since then, the helper refuses with `conflict` and Scarp shows the usual "file changed on disk" choice.

Plain-SSH saves (without the helper) get the same temp+rename approach via a shell snippet as an independent improvement, so they no longer truncate files on a dropped connection.

## 9. Indexing and search (stage 1)

- On `workspace/open` the helper walks the root with the same ignore rules Scarp uses locally (`.git`, `node_modules`, virtualenvs, `vendor`, build output, plus `.gitignore`), keeping an in-memory list of paths.
- **Go to File** runs fuzzy matching on that list on the server and sends back only the top results, not the whole file list.
- **Search** uses a trigram index of text files under a size limit (default 1 MB per file) to narrow candidate files, then scans them. Files without an index (still indexing, too large) are scanned directly. Results stream back as they are found and can be cancelled.
- The index is rebuilt from file watching events (stage 2) and stored in `~/.scarp-server/cache/<workspace-hash>/` so reconnecting does not re-read everything. The cache is disposable and capped (default 200 MB per server, oldest workspaces evicted).
- Monorepos: one workspace root, many sub-projects. Sub-project detection (`pyproject.toml`, `go.mod`, `package.json`, `Cargo.toml`, `.venv`) runs on the server and is reported to Scarp, the same rules as the local language server roots.

## 10. File watching (stage 2)

- Linux `inotify`, one watch per directory, skipping ignored folders.
- If the per-user inotify limit is hit (`fs.inotify.max_user_watches`), the helper switches that workspace to periodic polling of modification times (every 5 s, cheapest first: open files, then expanded tree folders), and reports a hint to Scarp explaining the limit. It never tries to change system settings.
- Events are debounced and coalesced, so a `git checkout` of thousands of files arrives as one batch.

## 11. Remote language servers (stage 3)

- Language servers run **on the server**, inside the project, with the server's `.venv`, Go toolchain and `node_modules`, so results match what actually runs there.
- Scarp decides which server to run for which sub-project (the same settings, built-in → global → project, as for local projects). The helper only starts the given command in the given folder after checking it against the configured list, and proxies messages.
- File URIs are rewritten between the server's paths and the paths Scarp shows (`ssh://alias/path`).
- If the language server is missing on the server, Scarp shows it in **Project Tools** for that remote project with an **Install** hint (for example `pip install` into the project's `.venv`), never installing anything without the user's click.
- The existing crash guard applies: 3 failures in a minute stop automatic restarts until the user clicks **Restart**.

## 12. Failure handling and fallback

| Situation | Behavior |
|---|---|
| Unsupported OS/arch, `noexec` home, no disk space, checksum mismatch | Helper not used. Chip shows the reason. Plain SSH continues. Nothing is left on the server (temp files removed). |
| Helper crashes | Scarp falls back to plain SSH for pending requests, restarts the helper once. A second crash within a minute → stays on plain SSH, red chip with **Retry**. |
| Helper hangs (no answer to `helper/status` ping within 10 s) | Killed, treated as a crash. |
| SSH connection drops | Helper exits with it. On reconnect Scarp starts it again; the index cache makes this fast. |
| Version mismatch | Update offered (or done automatically if the server is set to **Install automatically**). |
| Request fails with `unsupported` | That one feature uses plain SSH. |

The rule: **the helper can only make things faster or add features; its failure never breaks a remote project.**

## 13. Resource limits

Defaults, adjustable in settings and sent in `initialize`:

- Memory: soft limit 256 MB (Go `GOMEMLIMIT`), indexing pauses and drops the trigram index (keeps the file list) above it.
- CPU: indexing runs at low priority (`nice 10`, I/O idle class where available) and with limited parallelism (half the cores, max 4).
- Disk: cache max 200 MB per server; logs max 2 MB.
- File size: no indexing over 1 MB per file; `fs/read` max as today (2 MB in the editor, larger files read-only in chunks later).
- Idle exit after 30 minutes without requests or open workspaces.

The status menu shows memory, CPU time and index size, so the user can see it is cheap.

## 14. Code layout (planned)

```
cmd/scarp-server/          main package of the helper (separate binary)
internal/remotehelper/
  protocol/                message types shared by Scarp and the helper
  server/                  helper-side handlers: fs, index, search, watch, lsp proxy
  client/                  Scarp-side client, install/update/remove logic
internal/remote/           existing package; gets the backend interface and picks
                           helper or plain SSH per call
```

The protocol package is shared, so both sides compile against the same message types and a mismatch is a build error, not a runtime surprise. The release workflow gains a step that builds `linux/amd64` and `linux/arm64` helpers before packaging the app and embeds their checksums.

## 15. Stages

**Stage 1: helper, installation, protocol, fast navigation**
- `cmd/scarp-server`, handshake, `fs/list`, `fs/read`, index, Go to File, search.
- Install / update / remove flow, per-server choice (Ask / Install automatically / Don't install), header chip, settings field.
- Release workflow builds and bundles the helpers.

**Stage 2: live files and safe saves**
- `inotify` watching with polling fallback, live tree and editor reload.
- Atomic `fs/write` with conflict detection; file operations through the helper.
- Atomic save for the plain-SSH path as well.

**Stage 3: language intelligence on the server**
- Language server proxy, tool detection, monorepo sub-project roots, Project Tools for remote projects.
- ⌘-click, hover, completion, diagnostics, rename on remote projects.

**Later**
- FreeBSD (`amd64`, `arm64`).
- Remote run configurations and test runner through the helper.
- Remote debugging.

## 16. Testing plan

Only tests that catch regressions and real bugs:

- **Path confinement**: table tests with `..`, absolute paths, symlinks to outside the root, symlink loops, paths with spaces/newlines. Any escape is a security bug.
- **Atomic write**: kill the helper between temp write and rename, and check the original file is untouched; symlink targets keep the link; mode is preserved; `conflict` fires when the file changed.
- **Protocol compatibility**: handshake between client and helper of different protocol minor versions; unknown methods return `unsupported` and the client falls back.
- **Install flow**: against a container with `sshd` (Linux amd64 in CI): fresh install, checksum mismatch (must not execute), update cleans old version, remove deletes the folder, `noexec` home detected.
- **Fallback**: helper killed mid-request, the request completes over plain SSH.
- **Watching**: inotify limit forced low → polling fallback still reports changes.
- **Search parity**: the same queries return the same results through the helper and through plain SSH on a fixture tree (catches ignore-rule drift).

## 17. Open questions

1. **Bundle vs download**: bundle the helpers in the app (+8 to 10 MB download, works with offline servers) or download them on demand from the GitHub release on the Mac? Current recommendation: bundle.
2. **Default for new servers**: *Ask* (current plan) or *Don't install* with only the button? Production servers argue for being careful.
3. **Shared accounts**: if several people use the same Unix user on a server with different Scarp versions, multiple version folders can coexist. Is the per-version lock file enough, or should old versions be kept for N days?
4. **Release signing**: until releases are code-signed, integrity relies on the checksum compiled into the app. Do we want a separate signature (for example minisign) for the helper binaries?
5. **Index cache on shared servers**: should the cache be off by default on servers marked as production (environment color/tag, as in the Database tool)?
6. **Jump hosts**: the helper works through any SSH route OpenSSH supports (ProxyJump), but install time on slow links may need a progress bar and resume. Worth it?
