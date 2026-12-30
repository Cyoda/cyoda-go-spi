# spitest — conformance test harness for storage plugins

`spitest` is a Go test harness that exercises the cyoda-go-spi contract
against a backend implementation. It is the canonical way for a storage
plugin to verify its compliance with a given SPI version.

## Using spitest in your plugin

In your plugin's tests, import the relevant `spitest` subpackages and
hand them a constructor that produces a fresh instance of your backend.
See `cyoda/cyoda-go/plugins/memory` for an idiomatic example.

The harness covers the full SPI surface: entity persistence, audit,
async search, scheduled tasks, transactions, workflow plugin contracts,
and key/value extension hooks. A backend without a scheduled-task store
returns an error satisfying `errors.Is(err, errors.ErrUnsupported)` from
`StoreFactory.ScheduledTaskStore`; the ScheduledTasks group then skips.

Groups that cover an *optional* interface — `GroupedAggregator`, for
example — skip themselves when your store does not implement it, by type
assertion. That is a conformant result, not a gap. Do not add a
`Harness.Skip` entry for such a group: `StoreFactoryConformance` treats
any `Skip` key that never matched as an error, so the entry would fail
your run.

## Reads over a history

The `History` group of `StoreFactoryConformance` writes a random history
through your store: creates, updates, deletes and recreates, inside and outside
transactions, several entities or several writes of one entity to a
transaction, savepoint rollbacks, two versions of one model, and two tenants
with the same entity ids. It records what it wrote and computes from the
record what each read has to return.

- `History/AsAt/<reader>` reads at every commit instant, one microsecond before
  each, and before and after the whole history. The readers are `GetAsAt`,
  `GetPage`, `Count`, `CountByState`, `Iterate`, `Search` and, if your store
  implements it, `GroupedAggregate`, which may decline a request. The case
  `Versions` compares the version metadata of every entity.
- `History/InTx/<reader>` reads the current state inside a transaction that has
  writes of its own, after later commits outside it. It has to be the state at
  `Begin` with the transaction's writes over it.

The instants are the ones your store reports, so it may keep fewer digits than
nanoseconds. An instant one microsecond before a reported one has to exclude
that commit. The random choices have fixed seeds, which the run logs and every
failure names.

## Pushed search predicates

A backend that evaluates part of a filter in its own query language can lose
a row there, and no later re-check brings it back. Two suites compare the
backend with the filter kernel (`spi.Prepare` and `PreparedFilter.Match`).

`Searcher/Boundary` is part of `StoreFactoryConformance`. Each of its cases
stores a few documents, runs a filter through `Search` and expects the rows
the case names. A case is skipped on its own, with the key
`Searcher/Boundary/<case>`; its documents are then not stored.

`PushdownSoundness` is a test of its own that your plugin calls. It runs the
same cases and several thousand generated filters, over the committed state,
inside a transaction and at a point in time, and requires that:

1. the pushed predicate selects every row the kernel matches;
2. the pushed predicate of an exact plan selects no other row;
3. `Search` returns exactly the rows the kernel matches.

```go
func TestPushdownSoundness(t *testing.T) {
	spitest.PushdownSoundness(t, spitest.PushdownHarness{
		Factory:    factory, // with a clock that moves by itself
		Ctx:        ctx,     // carries the tenant
		Candidates: candidates,
	})
}
```

`Candidates` returns the ids your pushed predicate selects before any
re-check in Go, and whether the plan is exact (nothing is re-checked). The run
fails if no plan is exact: a presence test, at least, can be. Leave it nil if
your backend pushes nothing; then only `Search` is compared, and the run logs
that. The random choices have a fixed seed, which the run logs too.

`FuzzPushdown` makes the same comparisons for filters that Go's fuzzing engine
makes up, over the committed state. Without `-fuzz` it runs its seed inputs.

## Sort order

`SortSoundness` is a test of its own that your plugin calls. It stores numbers
at the edges of their sort value (`spi.NumberSortValue`), dates and times of
every type in several spellings, text, booleans, null and absent values, sorts
them with `Search` under every ordering class in both directions, and compares
each answer with `spi.LessByOrder`. Rows that tie under the order may come in
any order. With `InTx` it does the same inside a transaction that has written,
changed and deleted rows.

```go
func TestSortSoundness(t *testing.T) {
	spitest.SortSoundness(t, spitest.SortHarness{
		Factory: factory,
		Ctx:     ctx, // carries the tenant
		InTx:    true,
	})
}
```

## Conformance against latest SPI HEAD (recommended for plugin authors)

If you maintain a third-party storage plugin, add a nightly job to your
own CI that exercises `spitest` against the latest SPI `main`. This
catches contract regressions before SPI tags a release.

The snippet below is a ready-to-paste GitHub Actions workflow. Drop it
into your plugin repo at `.github/workflows/spi-head-conformance.yml`,
adjust `MY_PLUGIN_TEST_PATH` to the test directory in your repo that
exercises `spitest`, and you'll get a nightly check.

```yaml
name: SPI HEAD conformance

on:
  schedule:
    - cron: '0 6 * * *'  # daily 06:00 UTC
  workflow_dispatch:

permissions:
  contents: read

env:
  MY_PLUGIN_TEST_PATH: ./...    # adjust to your tests' import path

jobs:
  spi-head:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v6.0.2
        with:
          path: plugin

      - uses: actions/checkout@v6.0.2
        with:
          repository: cyoda/cyoda-go-spi
          ref: main
          path: spi-head

      - uses: actions/setup-go@v6
        with:
          go-version-file: plugin/go.mod

      - name: Replace SPI dep with HEAD
        working-directory: plugin
        run: |
          go mod edit -replace github.com/cyoda/cyoda-go-spi=../spi-head
          go mod tidy

      - name: Run spitest against your backend
        working-directory: plugin
        run: go test -v $MY_PLUGIN_TEST_PATH

      - name: Restore go.mod (in case the job continues)
        working-directory: plugin
        run: |
          go mod edit -dropreplace github.com/cyoda/cyoda-go-spi
          go mod tidy
```

If the nightly run goes red, please open an issue against
[cyoda-go-spi](https://github.com/cyoda/cyoda-go-spi/issues)
referencing the failing commit and your plugin's import path.

## Registering your plugin

If you'd like to be notified before SPI breaking changes ship, open a
PR adding your plugin to [`KNOWN_CONSUMERS.md`](../KNOWN_CONSUMERS.md).
The deprecation policy in [`MAINTAINING.md`](../MAINTAINING.md)
requires SPI maintainers to notify each registered consumer before a
breaking change merges.
