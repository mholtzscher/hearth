# Testing and validation

Keep tests with the behavior's owner. Use these five questions in review:

1. What observable behavior does the test protect?
2. What plausible defect would this test catch?
3. What is the smallest boundary that can expose that failure?
4. What independent source tells us the expected result, without repeating the
   implementation's calculation?
5. What deterministic evidence shows the operation finished and produced that
   result, even when scheduling changes?

## Test boundaries

| Level | Boundary | Fixtures |
| --- | --- | --- |
| Unit | One owner's decisions, conversions, handlers, or transitions | Real owner with narrow doubles; in-process routers/decoders and response recorders allowed |
| Integration | Persistence, protocols, executable lifecycle, or selected assembly | Real SQLite, brokers, sockets, subprocesses, or hand-assembled systems |
| E2E | Public journeys through production Core | HTTP/MCP or public Adapter SDK; simulated devices allowed |
| Frontend unit/component | Parsing, interaction, loading/error states, display contracts | Vitest in Node or jsdom with contract-shaped responses |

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

Adapter modules keep executable and provider behavior tests with their owners.
Tests that assert what Core and an adapter do together live in the separate
`tests/journeys` module. Keep root tests runnable without those directories.

## Files and helpers

| File kind | Build constraint | Filename |
| --- | --- | --- |
| Unit | None | Ordinary `_test.go` |
| Integration | `//go:build integration` | `_integration_test.go` |
| E2E | `//go:build integration` | `_e2e_test.go` |
| Fixture-only | As dependencies require | Recognizable helper/fixture name; no behavior suffix required |

- Split mixed files before tagging; preserve assertions and generated filenames.
  Tests, benchmarks, and examples are behavior entry points; `TestMain` is setup.
- Keep plain builders untagged. Use `//go:build integration` for helpers that
  import infrastructure, reference tagged declarations, or start infrastructure
  during initialization, whether used by integration tests, E2E tests, or both.
  Go compiles unused helpers too, so separate plain builders from setup.
- Lint checks declared tags and filename suffixes, not transitive behavior.
  Inspect fixture chains and verify compilation both untagged and with
  `-tags=integration`.

## Fixtures and techniques

- Build only what assertions need. Reuse immutable preparation, but isolate each
  test's mutable state, database, connections, and cleanup. Plain NATS suffices
  for request/reply; use file-backed JetStream for stream/recovery guarantees.
- For current-schema SQLite tests, use `dbtest.OpenMigrated` for an open
  database or `dbtest.MigratedPath` when production Core should open the file
  and check its version. Fixtures that assemble their own files can copy
  `dbtest.Image`. For an upgrade or rollback, use `dbtest.OpenAtVersion` for
  the starting schema and run the transition under test. Start empty when
  testing first startup or the full migration history.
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

### Select packages and flags

Set `GO_PACKAGES` to space-separated package patterns for the owner and affected
consumers. Use `/...` to include subpackages within a module.
Shared schema, codec, SDK, and module-contract changes require consumer checks.

```sh
GO_PACKAGES='./adapters/ecowitt/...' mise run test
GO_PACKAGES='./adapters/ecowitt/...' mise run test-compile
GO_PACKAGES='./adapters/ecowitt/... ./tests/journeys/ecowitt/...' mise run test:integration
GO_PACKAGES='./tests/journeys/...' mise run test:integration
GO_PACKAGES='./sdk/contracts/functionschema' mise run test
GO_PACKAGES='./sdk/entitytypes' mise run test -- -run '^TestJSONCodec' -count=1
GO_PACKAGES='./internal/modules/automations ./internal/app/hearthd' mise run test:integration
GO_PACKAGES='./sdk/contracts/functionschema' mise run --skip-deps lint
GO_PACKAGES='./sdk/contracts/functionschema' mise run --skip-deps vet
```

- Local `test` defaults to untagged units, without race instrumentation or
  preparation; normal Go caching applies. Flags follow `--`. Use `-- -race`
  optionally and shuffle/repeat when scheduling or order matters.
- `mise run test:integration` is an alias for `mise run test -- -tags=integration`.
  It runs unit, integration, and E2E tests. Use `integration`, not `e2e`, as the build tag.
- Units need neither Docker nor listeners.
  Selected real-Mosquitto tests require Docker and fail without it.
- `test-compile` compiles untagged tests without running them or keeping binaries,
  even under `CI=true`. It catches unit tests and helpers that depend on
  integration-only declarations.
- Lint/vet analyze all levels, including focused runs. `CI=true` makes `test` run every
  test level with race detection for the selected packages.
- Focused Go tasks run independently, with or without `--skip-deps`. Run
  `mise run generate` when needed, `mise run format` to format Go files,
  and `mise run tidy` to update module metadata. Generated-code
  changes need owning fixture/real-boundary checks; review generated diffs rather
  than editing outputs by hand.
- Frontend: `mise run web-install` when needed, then
  `mise run --skip-deps web-check` for Ultracite lint and formatting,
  `mise run --skip-deps web-test -- <filter>` and
  `mise run web-build` for typecheck/build.
  The `unit` project defaults to jsdom. If a test file needs no DOM, put
  `// @vitest-environment node` at the top to run it in Node. The `scripts`
  project already uses Node.
- Storybook: use system `chromium` or `chromium-browser` on `PATH`, or install
  Playwright's bundled Chromium once with `mise run storybook-browser-install`.
  Use `mise run --skip-deps storybook-test -- <story-file>` for real-browser
  component, interaction, and accessibility checks. These use synthetic Core HTTP
  fixtures, not production Core, and are not E2E tests. See
  [dashboard development with Storybook](storybook.md).

The Testcontainers core dependency is pinned to an unreleased commit containing
the [Ryuk lifecycle fix](https://github.com/testcontainers/testcontainers-go/pull/3868).
Replace the pseudo-version with a tagged release once it includes that fix.

### Verify the native Blood Adapters

Run `mise run blood-verify` from the repository root with Docker BuildKit
and the project's Go toolchain. [scripts/verify-blood](../../scripts/verify-blood)
defaults to the host architecture. To check both platforms, use matching
runners or Docker with emulation:

```sh
BLOOD_ARCH=arm64 mise run blood-verify
BLOOD_ARCH=amd64 mise run blood-verify
```

For a focused check, build either stage of [blood/Dockerfile](../../blood/Dockerfile):

```sh
docker build -f blood/Dockerfile --target standalone .
docker build -f blood/Dockerfile --target verify .
```

The Dockerfile pins Blood 0.0.22. The `standalone` stage copies only
`blood/sdk` and runs native tests, checks, and lint without network access.
The `verify` stage builds all four release binaries and checks the full Blood
workspace, including native tests and lockfile integrity.

The mise task also runs the Go `TestBlood` journeys in the read-only WhatsApp,
Discord, AccuWeather, and Ecowitt runtime images with external networking disabled.
Skipped tests fail verification.

The Discord journeys use a local HTTPS fixture for Notifications and
`send_message`. They cover concurrent delivery, provider outcomes, admission,
invalid startup, and rollback to Go without a live webhook.

The Ecowitt journey uses real Core services and a Mosquitto broker pinned to
`eclipse-mosquitto:2.1.2-alpine`. The broker and test process share the
loopback interface of a container started with `--network none`. The journey
publishes a [sanitized gateway report](../../adapters/ecowitt/provider/testdata/gw2000-ws90-report.txt)
over MQTT. It requires no live station.

Synthetic responses cannot establish live provider compatibility. Only an
operator should run the [WhatsApp send](whatsapp.md#operator-only-live-smoke-check),
[Discord send](discord.md#operator-only-a4-smoke-check), or
[AccuWeather poll](accuweather.md#operator-only-live-check).

### Production dashboard browser journey

Run `mise run browser-e2e` with Chromium installed as above. It builds the
production dashboard, then runs `TestBrowserDashboardJourney` uncached against
an isolated production Core with a scripted light using the public Adapter SDK.
The journey is deterministic and uses no hosted model. The dedicated task sets
`HEARTH_BROWSER_E2E=1`; ordinary tagged Go runs skip the browser journey.
Both `validate` and the CI `web / browser` job require an explicit pass for
`TestBrowserDashboardJourney`. A skipped or missing test fails the task.

## CI web checks

The required `web` check passes only when all three parallel jobs succeed:

- `web / checks` runs `web-check` and `web-test`, then builds the dashboard image.
- `web / browser` restores the shared Go caches, typechecks and builds the
  production dashboard, then runs the Chromium journey with Go race detection.
- `web / storybook` runs Chromium interaction and accessibility checks, then
  builds and uploads the `storybook` artifact for 14 days.

## CI Go caches

On `main`, the workspace job saves shared Go dependencies. Core saves the Go
build cache for all jobs except Journeys, which saves its own. Both build caches
include race-instrumented artifacts and reusable test results. Only successful
jobs save snapshots. After the backend passes, CI keeps the newest snapshot of
each cache.

PRs restore these Go caches without saving them, so PR-specific changes may
rebuild on each push. The [CI workflow](../../.github/workflows/mise.yml) owns
cache keys, retention, race detection, and concurrency settings.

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

## Completion gate

Dashboard conformance examples in `contracts/views/v1/examples.json` run through
the Go write boundary and frontend catalog parser. Keep compatibility reads and
strict writes distinct in assertions. `views-cache.test.ts` checks shared refresh
lifecycle; the non-temperature adapter fixture checks numeric-card reuse without
expanding the production catalog. The production dashboard journey uses Core,
public HTTP/MCP, the Adapter SDK, and a deterministic model. The Chromium
journey exercises the built dashboard. Deterministic fixtures do not establish
model selection quality.

Unset `GO_PACKAGES` and run `mise run validate` after final integration. It covers
generation, formatting, module tidying, lint, all default test levels, generated
fixture execution, vet, frontend tests/build, the production browser journey,
and Storybook tests/build. Storybook
fixtures cover pending `compose_view` calls and new and legacy view history;
they do not establish backend authoring or provider continuation. Install
the Storybook browser before this gate. Local Go tests are non-race; CI enables
race detection. Both `validate` and CI test shards run `test-compile` separately
from the tagged suite. Each test runs only in the tagged suite.

Both `validate` and the CI workspace job check that tracked `go.mod` files and
`go.work` entries match in both directions.

`mise run semguard` runs separate fixture checks for custom rules and the
built-in Go pack. It then scans the repository once with both sets of rules
enabled. Both `mise run validate` and CI run this task once. Broken fixtures,
tool errors and forbidden imports fail the task. Warnings are advisory.
For a direct UI SDK import that may bypass a shared Hearth control, compare
the controls and discuss any tradeoff before changing the UI.
Cover both allowed and forbidden imports when changing the
[UI SDK boundaries](../../CODING_STANDARDS.md#use-public-ui-sdk-entries).
Semguard rejects Radix and Assistant UI imports, including scoped packages and
subpaths. Check `web/.storybook` separately: Semguard 0.8 skips hidden source
directories and Go `testdata` directories. For dependency changes, check
`web/package.json`, `web/pnpm-lock.yaml`, and the full installed graph
(`pnpm --dir web list --depth Infinity --json`) for both retired libraries,
including transitive and development dependencies.

The Go pack warns on `defer-in-loop`, `lock-without-unlock`,
`no-empty-error-check`, `no-print` and `no-utility-package`. On each Semguard
upgrade, review the pack defaults and update `off` in `semguard.toml` so new
rules only run after review.

Add custom rules under `.semguard/rules/` and register them in `semguard.toml`.
Use `deny` for explicit dependency boundaries and `warn` when a match needs
judgment. Cover allowed and flagged cases in `scripts/test-semguard` with
the built-in pack disabled.
Test keyboard, pointer and accessibility behavior in the UI rather than
inferring it from the presence of a handler or prop.

Review the final diff, including generated/formatting/module changes. Revalidate
later edits at the affected scope and rerun the full gate after final integration.
Report failed, skipped, cached, and unavailable checks honestly; a passing retry
does not explain a failure. Focused checks do not replace the completion gate.
