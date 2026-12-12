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

Adapter modules keep executable and provider behavior tests with their owners.
Tests that assert what Core and an adapter do together live in the separate
`tests/journeys` module. Keep root tests runnable without those directories.
Run all journey levels with `mise run test:journeys`.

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

### Select an owner and its consumers

`mise run test:affected -- adapters/ecowitt` runs all Go test levels for
`./adapters/ecowitt/...` and `./tests/journeys/ecowitt/...`. Pass one owner.
The task sets `GO_PACKAGES` itself, prints the selected packages in the test
command, and uses the usual cache and race settings. It does not inspect Git.

| Owner | Scope |
| --- | --- |
| `adapters/<name>` | Workspace adapter and matching journey. Music Assistant currently has no journey, so the task reports owner-only coverage. |
| `simulator` | Simulator and `tests/journeys/simulator` |
| `.` or `core` | Root module and all journeys |
| `sdk` or `internal/process` | Entire default Go test workspace, including Core, adapters, simulator and journeys |
| `tests/journeys` | All journeys |

Even `mise run test:affected -- sdk` excludes `tests/agenteval` and never
starts [hosted evaluation](#agent-evaluation). Update the selector when adding
cross-owner journeys or an adapter without a matching journey.

`mise run test:selection` checks every workspace adapter, shared-owner scope,
task argument forwarding, invalid targets and tag rejection. It compares
tracked `go.mod` files with `go.work` in both directions. The only exception
is the pinned HomeKit fork
at `adapters/homekit/third_party/hap`, covered by `homekit-hap-test`.
Both `validate` and the CI workspace shard run these checks.

### Select packages and flags

Set `GO_PACKAGES` to space-separated package patterns for the owner and affected
consumers. Use `/...` to include subpackages within a module.
Shared schema, codec, SDK, and module-contract changes require consumer checks.

```sh
GO_PACKAGES='./adapters/ecowitt/...' mise run test
GO_PACKAGES='./adapters/ecowitt/...' mise run test-compile
GO_PACKAGES='./adapters/ecowitt/...' mise run test:integration
mise run test:journeys -- -run '^TestLoadExampleConfig$' -count=1
GO_PACKAGES='./sdk/contracts/functionschema' mise run test
GO_PACKAGES='./sdk/entitytypes' mise run test -- -run '^TestJSONCodec' -count=1
GO_PACKAGES='./internal/modules/automations ./internal/app/hearthd' mise run test:integration
GO_PACKAGES='./sdk/contracts/functionschema' mise run --skip-deps lint
GO_PACKAGES='./sdk/contracts/functionschema' mise run --skip-deps vet
```

- Local `test` defaults to untagged units, without race instrumentation or
  preparation; normal Go caching applies. Flags follow `--`. Use `-- -race`
  optionally and shuffle/repeat when scheduling or order matters.
- `test:integration` adds integration and E2E tests to the unit suite for
  `GO_PACKAGES` or the default workspace. `test:journeys` selects only
  `./tests/journeys/...`, overriding `GO_PACKAGES` just as
  `test:affected -- tests/journeys` does.
  Both forward flags after `--` and set `-tags=integration` themselves;
  omit the tags flag.
  The `test` task rejects the retired `e2e` build tag because it can silently
  skip those tests. Replace `-tags=e2e` with `-tags=integration`.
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
- Storybook: use system `chromium` or `chromium-browser` on `PATH`, or install
  Playwright's bundled Chromium once with `mise run storybook-browser-install`.
  Use `mise run --skip-deps storybook-test -- <story-file>` for real-browser
  component, interaction, and accessibility checks. These use synthetic Core HTTP
  fixtures, not production Core, and are not E2E tests. See
  [dashboard development with Storybook](storybook.md).

The Testcontainers core dependency is pinned to an unreleased commit containing
the [Ryuk lifecycle fix](https://github.com/testcontainers/testcontainers-go/pull/3868).
Replace the pseudo-version with a tagged release once it includes that fix.

### Production dashboard browser journey

Run `mise run browser-e2e` with Chromium installed as above. It builds the
production dashboard, then runs `TestBrowserDashboardJourney` uncached against
an isolated production Core with a scripted light using the public Adapter SDK.
The journey is deterministic and uses no hosted model. The dedicated task sets
`HEARTH_BROWSER_E2E=1`; ordinary tagged Go runs skip the browser journey.
Both `validate` and the CI web job run the task.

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

## Agent evaluation

Deterministic fixtures do not show whether Agent changes, such as prompt, tool
text, or model settings, make the hosted model behave better or worse. Compare
revisions with [agent evaluation](agent-evaluation.md) before shipping such a
change. Hosted comparisons are manual.

Default local `test` and `validate` runs skip tests in `tests/agenteval`.
The CI build/test matrix skips the module, but lint and vet still cover it.
Run the scripted checks with
`GO_PACKAGES='./tests/agenteval/...' mise run test -- -tags=integration`.

## Completion gate

Dashboard conformance examples in `contracts/views/v1/examples.json` run through
the Go write boundary and frontend catalog parser. Keep compatibility reads and
strict writes distinct in assertions. `views-cache.test.ts` checks shared refresh
lifecycle; the non-temperature adapter fixture checks numeric-card reuse without
expanding the production catalog. The production dashboard journey uses Core,
public HTTP/MCP, the Adapter SDK, and a deterministic model. The Chromium
journey exercises the built dashboard. Hosted model evaluation is manual;
deterministic fixtures do not establish model selection quality.

Unset `GO_PACKAGES` and run `mise run validate` after final integration. It covers
generation, formatting, module tidying, lint, all default test levels, generated
fixture execution, vet, frontend tests/build, test selection, the production
browser journey, and Storybook tests/build. Storybook
fixtures cover pending `compose_view` calls and new and legacy view history;
they do not establish backend authoring or provider continuation. Install
the Storybook browser before this gate. Local Go tests are non-race; CI enables
race detection. Both `validate` and CI test shards run `test-compile` separately
from the tagged suite, including for the pinned HomeKit HAP fork. Each test
runs only in the tagged suite.

Review the final diff, including generated/formatting/module changes. Revalidate
later edits at the affected scope and rerun the full gate after final integration.
Report failed, skipped, cached, and unavailable checks honestly; a passing retry
does not explain a failure. Focused checks do not replace the completion gate.
