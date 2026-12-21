# Contributing to Scarp

Thank you for your interest in contributing to **Scarp**!

## Development Setup

1. Install prerequisites:
   - Go `1.27.5+`
   - Node.js `26` (Active LTS, see `frontend/.nvmrc`) & `npm`
   - Wails v3 CLI: `go install github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0` (the version pinned in `go.mod`)
   - [Task](https://taskfile.dev/) (`brew install go-task`)
2. Install frontend dependencies:
   ```bash
   npm --prefix frontend install
   ```
3. Start development mode with hot reload:
   ```bash
   task dev
   ```

## Regenerating Wails TypeScript Bindings

Whenever you add or modify exported methods or types on any Go service in `internal/*`, regenerate bindings before building:

```bash
task bindings    # wails3 generate bindings -clean=true -ts -i
```

Commit only the binding files that belong to your change.

## Testing Rules

Tests in Scarp exist to catch real bugs and regressions, not to raise a coverage number.

- **Every bug fix ships with a regression test** that fails without the fix and passes with it. Check this: revert the fix locally and watch the test fail.
- **Risky code gets tests for its real failure modes.** That means anything that can lose or corrupt data (file writes, remote saves, git reset/stash/rebase/merge, DB edits), run commands or programs (terminals, run configs, language servers, git config in untrusted projects), or touch security (Workspace Trust, credentials, updates). Test what actually goes wrong: an interrupted write, a hostile file name, a mid-batch failure, an untrusted repository.
- **No coverage padding.** Don't write tests for getters, UI text or code that can't break in an interesting way.
- **Test behavior, not implementation.** Prefer real git repositories, real SQLite, temp dirs and fake binaries on `PATH` over mocks. Isolate user state (see the notes below).
- **Destructive UI actions** must call `confirmDelete`; `frontend/tests/confirmDeletes.test.ts` fails on a new destructive call that doesn't, unless it is allow-listed with a reason.

How to run them:

```bash
go test -race -count=1 ./internal/...   # Go (live DB tests: see below)
npm --prefix frontend test              # frontend unit tests (vitest, frontend/tests/)
```

The lefthook pre-push hook runs both, and CI runs them on every push and pull request, including the live Postgres/MySQL tests.

## Quality Checks

Before opening a pull request, please ensure all checks pass with **0 errors and 0 warnings**:

```bash
go vet ./...
go test -race -count=1 ./internal/...
npm --prefix frontend run check
npm --prefix frontend test
npm --prefix frontend run build
golangci-lint run ./...
npm --prefix frontend run lint
npm --prefix frontend run format:check
```

### Linters, Formatters and Git Hooks

- Go: [golangci-lint](https://golangci-lint.run) v2 (`.golangci.yml`) lints and formats with `gofumpt` + `goimports` (`golangci-lint fmt ./...`).
- Frontend: ESLint (`frontend/eslint.config.js`), Prettier (`frontend/.prettierrc.json`) and `svelte-check`. Use `npm run lint`, `npm run lint:fix`, `npm run format`.
- Existing ESLint violations are recorded in `frontend/eslint-suppressions.json`; after fixing some, run `npx eslint . --prune-suppressions` in `frontend/`. A stale entry fails both the pre-commit hook (for the staged file) and CI.
- Hooks are managed by [lefthook](https://lefthook.dev) (`lefthook.yml`). Install once with `brew install lefthook golangci-lint && lefthook install`. Pre-commit formats and lints the staged files (Go lint reports only new issues); pre-push runs `svelte-check`, the frontend unit tests (`npm test`, vitest) and `go test`. Hook commands go through `scripts/hooks/with-tool.sh`, which adds common install dirs to `PATH` for GUI git clients and names a missing tool. Skip hooks once with `LEFTHOOK=0 git ...`.

### Test Isolation Note
Any Go test that initializes `workspace.NewService`, `history.NewService`, `remote.NewService`, or `tools.NewService` must isolate `HOME` using `t.Setenv("HOME", t.TempDir())` so tests never touch the developer's local `Application Support/scarp` state.

The macOS part of the updater install tests (`internal/updater/install_mac_test.go`: signed bundle and bundle identifier checks) runs only on macOS, which CI does not cover; run `go test ./internal/updater/` on a Mac when you change the updater.

### Live Database Tests
Postgres and MySQL tests in `internal/database` skip unless `SCARP_TEST_PG` / `SCARP_TEST_MYSQL` point at a disposable server (they create and drop databases). CI runs them in the `Database Live Tests` job and fails if any of them skip. Locally:

```bash
docker run -d --rm --name scarp-pg -e POSTGRES_HOST_AUTH_METHOD=trust -p 5432:5432 postgres:17
docker run -d --rm --name scarp-mysql -e MYSQL_ALLOW_EMPTY_PASSWORD=1 -p 3306:3306 mysql:8
SCARP_TEST_PG=postgres://postgres@127.0.0.1:5432/postgres \
SCARP_TEST_MYSQL=mysql://root@127.0.0.1:3306/ go test -count=1 ./internal/database/
```

## macOS Signing and Notarization

The release job `build-macos` (`.github/workflows/release.yml`) signs `Scarp.app` with a Developer ID Application certificate and the hardened runtime, notarizes it and staples the ticket. It then makes the updater zip and the dmg from the stapled app, and signs, notarizes and staples the dmg too. `build/darwin/verify.sh` checks the app, the app in the zip and the app in the dmg with `codesign`, `stapler` and Gatekeeper (`spctl`).

This takes six repository secrets:

| Secret | Holds |
|--------|-------|
| `APPLE_DEVELOPER_ID_P12` | The Developer ID Application certificate with its private key, exported as `.p12`, base64 |
| `APPLE_DEVELOPER_ID_PASSWORD` | The password of that `.p12` (it can't be empty) |
| `APPLE_TEAM_ID` | The team's 10-character Team ID |
| `APPLE_NOTARY_KEY` | An App Store Connect team API key (`AuthKey_….p8`, role Developer), base64 |
| `APPLE_NOTARY_KEY_ID` | That key's Key ID |
| `APPLE_NOTARY_ISSUER` | The Issuer ID shown above the team keys |

Without any of them (forks, test runs) the app is signed ad hoc, with the same hardened runtime and entitlements, and is not notarized. With only some of them the release fails.

**Entitlements** (`build/darwin/entitlements.plist`). Scarp's own code needs none: Go and the cgo parts generate no code at run time and load only system frameworks, and WKWebView runs its JavaScript JIT in WebKit's own processes. The entries are for the programs Scarp starts (terminal, run configurations, tests, debugger, profiler). macOS asks for privacy access on their behalf through Scarp, and under the hardened runtime it refuses without asking unless Scarp holds the entitlement. The prompt texts are the `NS…UsageDescription` keys in `build/darwin/Info.plist`.

- `com.apple.security.device.audio-input`: the microphone.
- `com.apple.security.device.camera`: the camera.
- `com.apple.security.automation.apple-events`: Apple events to other apps (`osascript`).

**Updates.** The updater installs a bundle only with the installed app's bundle identifier and, once the installed app carries a Team ID, only with the same Team ID. An ad hoc install accepts the first Developer ID build; after that, an ad hoc build can no longer update it.

**Locally**, `task package` (and `task install`, `task dmg`) sign ad hoc with the same hardened runtime and entitlements. `task darwin:sign -- --identity "Developer ID Application: … (TEAMID)"` signs with the Developer ID in your keychain.

## Commit Style

We use [Conventional Commits](https://www.conventionalcommits.org/) in English (`feat:`, `fix:`, `perf:`, `style:`, `refactor:`, `docs:`, `chore:`).
