# Notes for AI coding assistants

Read [CONTRIBUTING.md](CONTRIBUTING.md) first. These rules are not optional:

## Tests

- Every bug fix comes with a regression test that fails without the fix. Revert the fix and run the test to prove it.
- Code that can lose data, run commands or programs, or touch security (git operations, DB edits, remote files, Workspace Trust, credentials, updates) gets tests for its real failure modes.
- No tests written only to raise coverage.
- New destructive UI actions must go through `confirmDelete` (enforced by `frontend/tests/confirmDeletes.test.ts`).
- Run `go test -race -count=1 ./internal/...` and `npm --prefix frontend test` before you finish.

## Other rules

- All UI text, commits, docs and anything posted on GitHub are in English.
- Every local path field uses `frontend/src/lib/ui/PathInput.svelte`.
- Keep `README.md` in sync with `docs/FEATURES.md` when you add a feature.
- Never name other editors, IDEs or tools that inspired a feature in code, comments, commits, docs or UI.
- Projects are often monorepos: features that look at project files (language servers, virtualenvs, run configurations, tests, Git) must handle sub-projects and their own repositories.
- Commit messages follow Conventional Commits with a scope, as in the history: `feat(git): …`, `fix(ui): …`, `docs: …`.
