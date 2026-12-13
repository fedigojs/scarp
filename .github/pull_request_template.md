## What and why

## Tests

- [ ] Bug fix: a regression test that fails without the fix is included
- [ ] Risky change (data loss, running commands, git/DB/remote, security): its real failure modes are tested
- [ ] `go test -race ./internal/...` and `npm --prefix frontend test` pass

See [Testing Rules](https://github.com/fedigojs/scarp/blob/main/CONTRIBUTING.md#testing-rules).
