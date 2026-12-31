---
paths:
  - "**/*.go"
---
# Race Detector Discipline

`go test -race` is not a gate while you work. CI runs it on every PR; do not run it
locally as well just before the PR. When to run which tests: `tdd.md`.

## Rules

- **During iteration** (subagent dispatch, single-task verification, between commits):
  use `go test -short ./...` or scoped tests like `go test ./internal/foo/...`. No `-race`.
- **At the end of a change:** CI's `go test -race ./...` on the PR. Run it locally only where no CI run follows.
- **If a race-related bug is suspected**: run `-race` on the specific package
  while debugging, then drop it once the fix lands.

## Why

`-race` instrumentation makes tests 2-10x slower. Running it at every step burns
wall-clock time without finding new bugs — races that exist after a small change
were almost certainly there before. The run CI makes on the PR catches what matters.
