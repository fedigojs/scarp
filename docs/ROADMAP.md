# Scarp Roadmap

What we plan to build next. Items are listed roughly in the order we expect to work on them; nothing here has a release date. Finished features are documented in the [Feature Guide](FEATURES.md).

Accepted items on GitHub carry the `roadmap` label and, where there are several stages, a milestone.

## Plugins

Tracked in [#4](https://github.com/fedigojs/scarp/issues/4) and the **Plugins** milestone.

- [x] **Stage 1: custom language servers.** Add any language server in Settings → Language Servers (global or per project in `.scarp/lsp.json`, trusted projects only), with per-sub-project servers in monorepos.
- [x] **Stage 2: themes and icon packs.** Color themes (JSON) and icon packs (SVG folders) from the config folder, reloaded live, plus four built-in icon packs. Format: [THEMES.md](THEMES.md).
- [ ] **Stage 3: plugin API with permissions.** Status bar items, commands and panels from plugins. Plugins declare what they need; anything that runs commands works only in trusted projects and asks first.

## Remote helper (`scarp-server`)

An optional small helper that Scarp copies to a Linux server and runs over the existing SSH connection (no root, no open ports, exits when you disconnect). Scarp offers to install it on the first connection, remembers your choice per server, and always shows an **Install helper** button. Without it, remote projects keep working over plain SSH.

Design: [docs/design/remote-helper.md](design/remote-helper.md)

- [ ] **Stage 1:** helper, install/update/remove, fast Go to File and project search on the server.
- [ ] **Stage 2:** live file watching and atomic saves.
- [ ] **Stage 3:** language servers on the server (code navigation, ⌘-click, diagnostics on remote projects, monorepos included).
- [ ] **Later:** FreeBSD servers, remote run configurations and debugging.

## Pull requests

Work with GitHub pull requests without leaving the editor.

- [x] **Stage 1: create and edit.** Templates, reviewers, assignees, labels, milestone, draft, push before create, edit title/description/base, ready for review, close/reopen, current branch badge.
- [ ] **Stage 2: review and replies.** Comment threads on lines, reply, resolve, comments on the diff, submit a review (approve / request changes), apply suggestions.
- [ ] **Stage 3: merge.** Why merging is blocked, update the branch (rebase or merge), resolve PR conflicts locally, squash message, delete the branch after merge, auto-merge.
- [ ] **Stage 4: notifications.** New comments, reviews and failed checks; pull requests waiting for my review.

## User interface

- [x] **Icon set redesign.** Four built-in icon packs (Line, Tiles, Bubble, Bauhaus); each color theme brings one.
- [ ] **Pixel icon pack** and file type icons in packs.
