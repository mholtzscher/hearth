# Testing and validation

Choose the smallest boundary that can expose a plausible defect, with an explicit
expected result. Keep tests with the behavior's owner.

## Test boundaries

| Level | Boundary | Fixtures |
| --- | --- | --- |
| Unit | One owner's decisions, conversions, handlers, or transitions | Real owner with narrow doubles; in-process routers/decoders and response recorders allowed |
| Integration | Persistence, protocols, executable lifecycle, or selected assembly | Real SQLite, brokers, sockets, subprocesses, or hand-assembled systems |
| E2E | Public journeys through production Core | HTTP/MCP or public Adapter SDK; simulated devices allowed |
| Frontend unit/component | Parsing, interaction, loading/error states, display contracts | Vitest/jsdom with contract-shaped responses; not browser E2E |

Units may use temporary files, controlled goroutines/time, codecs, and plain
fixtures, but must not start real databases, brokers, listeners, or applications.
`httptest.NewServer` and generator/compiler execution are integration. A `Run`
path that rejects invalid configuration or cancellation before infrastructure
opens can remain unit. Hand-assembled Core is integration, not E2E.

Keep complete decision matrices at their owner. Higher-level scenarios need a
distinct persistence, delivery, assembly, recovery, or ordering guarantee—not a
one-test-per-feature quota. Use real dependencies for semantics doubles cannot
prove; use service doubles for transport validation independent of persistence.
Before moving or removing tests, identify the surviving assertions, including
independent entry-point safety and error contracts.

## Files and helpers

| File kind | Build constraint | Filename |
| --- | --- | --- |
| Unit | None | Ordinary `_test.go` |
| Integration | `//go:build integration` | `_integration_test.go` |
| E2E | `//go:build e2e` | `_e2e_test.go` |
| Fixture-only | As dependencies require | Recognizable helper/fixture name; no behavior suffix required |

- Split mixed files before tagging; preserve assertions and generated filenames.
  Tests, benchmarks, and examples are behavior entry points; `TestMain` is setup.
- Keep plain builders untagged. Tag helpers that import infrastructure, reference
  tagged declarations, or start infrastructure during initialization. Shared
  infrastructure uses `integration || e2e`; level-specific helpers use that level.
  Go compiles unused helpers too, so separate plain builders from setup.
- `dbtest`, `natstest`, and `mosquittotest` use `integration || e2e`; executable-only
  `cmdtest` uses `integration`.
- Lint checks declared tags/suffixes, not transitive behavior. Inspect fixture
  chains and verify default, integration, E2E, and combined selections compile.

## Fixtures and techniques

- Build only what assertions need. Reuse immutable preparation, but isolate each
  test's mutable state, database, connections, and cleanup. Plain NATS suffices
  for request/reply; use file-backed JetStream for stream/recovery guarantees.
- `dbtest.MigratedPath` gives Core journeys independent current-schema files;
  startup still performs its production version check. `dbtest.OpenAtVersion`
  copies an empty image at the requested historical version, including Go-backed
  migrations. Reuse only the starting schema: execute the upgrade/rollback being
  asserted in each test. Keep dedicated empty-database/full-history migration and
  production-startup tests; do not pre-migrate those fixtures.
- Identify captured, sanitized, or synthetic fixtures and relevant upstream
  versions. Synthetic peers prove scripted contracts, not device compatibility.
  Golden updates need a reviewed contract/example, not regeneration to pass.
- Synchronize with channels, barriers, or controlled time (`testing/synctest`
  where suitable). Keep real time/sockets when contractual. Bound fixture
  concurrency; diagnose failures instead of increasing deadlines or retrying
  until green. Liveness deadlines are not performance targets.
- Default to example/table tests with explicit outcomes. Property/model tests
  need an independent law/model, bounded generation, replay, shrinking where
  applicable, and non-vacuous assertions; no property library is required.
  Round trips also need explicit correct-value and rejection cases.
- Native fuzz targets/campaigns and mutation tooling are not maintained. Keep
  useful deterministic edge cases and negative controls; demonstrate regressions
  fail on buggy behavior when practical. This supersedes older tooling
  prescriptions, not their behavioral requirements or historical evidence.
- Coverage is diagnostic, not a quota. Benchmarks answer actual performance
  questions separately from correctness gates; report workload, instrumentation,
  cache state, repetitions, and outcomes. There is no fixed runtime budget, and
  reduced scope is not a same-workload speedup.

## Local iteration

Use existing mise tasks, selecting owning packages and affected consumers.
Shared schema, codec, SDK, and module-contract changes require consumer checks.

```sh
GO_PACKAGES='./contracts/functionschema' mise run test
GO_PACKAGES='./entitytypes' mise run test -- -run '^TestJSONCodec' -count=1
GO_PACKAGES='./internal/modules/automations' mise run test -- -tags=integration
GO_PACKAGES='./internal/app/hearthd' mise run test -- -tags=integration,e2e
GO_PACKAGES='./contracts/functionschema' mise run --skip-deps lint
GO_PACKAGES='./contracts/functionschema' mise run --skip-deps vet
```

- Local `test` defaults to untagged units, without race instrumentation or
  preparation; normal Go caching applies. Flags follow `--`. Use `-- -race`
  optionally and shuffle/repeat when scheduling or order matters.
- Tags are additive: `integration` includes units; `e2e` includes units;
  `integration,e2e` includes all levels. Units need neither Docker nor listeners.
  Selected real-Mosquitto tests require Docker and fail without it.
- Lint/vet analyze all levels, including focused runs. `CI=true` selects every
  test level with race detection for the selected packages.
- Use mise tasks for formatting, generation, and module tidying. Generated-code
  changes need owning fixture/real-boundary checks; review generated diffs rather
  than editing outputs by hand.
- Frontend: `mise run web-install` when needed, then
  `mise run --skip-deps web-check` for Ultracite lint and formatting,
  `mise run --skip-deps web-test -- <filter>` and
  `mise run --skip-deps web-build` for typecheck/build.
- Storybook: use system `chromium` or `chromium-browser` on `PATH`, or install
  Playwright's bundled Chromium once with `mise run storybook-browser-install`.
  Use `mise run --skip-deps storybook-test -- <story-file>` for real-browser
  component, interaction, and accessibility checks. These use synthetic Core HTTP
  fixtures, not production Core, and are not E2E tests. See
  [dashboard development with Storybook](storybook.md).

The Testcontainers core dependency is pinned to an unreleased commit containing
the [Ryuk lifecycle fix](https://github.com/testcontainers/testcontainers-go/pull/3868).
Replace the pseudo-version with a tagged release once it includes that fix.

## CI Go caches

CI splits Go validation into a `go-checks` job (generate, format, tidy, lint, vet,
HomeKit protocol check) and a `go-test` matrix of shards that `mise run test-shard`
defines: `agenteval-references`, `agenteval-rest`, `hearthd`, and `rest-1` to
`rest-3`, which split every other package by a hash of its path so a new package
joins exactly one shard automatically. Run a shard locally with
`CI=true mise run test-shard -- rest-1`; extra arguments go to `go test`.

Every Go job restores the dependency cache and its own build cache; `go-checks`
also restores the golangci-lint cache and is the only job that saves the dependency
cache. Only successful `main` pushes save caches. PRs restore main's snapshots
without saving large merge-ref caches that siblings cannot use, and fall back to the
old shared `go-build-v2` snapshot until main has saved the per-job caches;
PR-specific compiled changes may rebuild on each push. The
[CI workflow](../../.github/workflows/mise.yml) owns cache keys, retention (every
saved cache prefix needs an entry in `retain-go-caches`), race detection, and
concurrency settings. Cache reuse does not replace any check.
Each Go job first gives tracked files and directories content-derived mtimes
(`scripts/stamp-mtimes.py`), so cached test results for unchanged packages are
reused across checkouts; results recorded before that step existed are not reusable.

## Repository PR reviews

The [PR-Agent workflow](../../.github/workflows/pr-agent.yml) reviews non-draft
PRs and can send PR content and repository context to OpenAI, incurring API charges.
To enable it in a repository, add the Actions secret `OPENAI_KEY`, merge the
workflow into the default branch, then open a non-draft PR and inspect the
**PR Agent** run and review. Apply usage limits to the owning OpenAI project.
Disable the workflow in GitHub Actions to stop automatic reviews.

Automatic runs review only. Repository owners, members, and collaborators can
request `/review`, `/ask "your question"`, or `/improve` in a PR conversation
comment. Ordinary issues and unauthorized commenters cannot invoke those tools.
The workflow owns the model, permissions, and repository context settings;
PR-supplied `.pr_agent.toml` files are ignored. It reads PR content through
GitHub's API without checking out or executing PR code.

## Agent evaluation

Deterministic fixtures do not show whether Agent changes, such as prompt, tool
text, or model settings, make the hosted model behave better or worse. Compare
revisions with [agent evaluation](agent-evaluation.md) before shipping such a
change. Its scenarios and checks run in CI with a scripted model; hosted
comparisons are manual.

## Completion gate

Dashboard conformance examples in `contracts/views/v1/examples.json` run through
the Go write boundary and frontend catalog parser. Keep compatibility reads and
strict writes distinct in assertions. `views-cache.test.ts` checks shared refresh
lifecycle; the non-temperature adapter fixture checks numeric-card reuse without
expanding the production catalog. The production dashboard journey uses Core,
public HTTP/MCP, the Adapter SDK, and a deterministic model. A separate browser
journey with a hosted model checks actual generation and interactions; deterministic
fixtures do not establish model selection quality.

Unset `GO_PACKAGES` and run `mise run validate` after final integration. It covers
generation, formatting, module tidying, lint, all default test levels, generated
fixture execution, vet, frontend tests/build, and Storybook tests/build. Browser
fixtures cover pending `compose_view` calls and new and legacy view history;
they do not establish backend authoring or provider continuation. Install
the Storybook browser before this gate. Local Go tests are non-race; CI enables
race detection. Locally, `validate` skips `generate`, `format`, and the web checks
(`validate-web`) when their input files are unchanged since their last successful
run in this checkout (mise compares file modification times), and prints
`sources up-to-date, skipping` for each; CI always runs everything. Run
`mise run --force validate` to rerun every task regardless.

Review the final diff, including generated/formatting/module changes. Revalidate
later edits at the affected scope and rerun the full gate after final integration.
Report failed, skipped, cached, and unavailable checks honestly; a passing retry
does not explain a failure. Focused checks do not replace the completion gate.
