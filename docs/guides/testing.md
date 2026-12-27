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
| Integration | Persistence, protocols, executable lifecycle, or selected assembly | Real SQLite, native libraries, loopback peers/sockets, subprocesses, or hand-assembled systems |
| E2E | Public journeys through production `hearthd` | Built release or packaged runtime; HTTP/MCP, synthetic provider peers, and simulated Devices |
| Frontend unit/component | Parsing, interaction, loading/error states, display contracts | Vitest in Node or jsdom with contract-shaped responses |

Units may use temporary files, controlled time, codecs, and plain fixtures, but
must not start real databases, external peers, listeners, or applications. Keep
real SQLite, native libraries, loopback sockets, subprocesses, and assembled Core
at integration or higher boundaries; a `run` or `migrate` path that rejects
invalid configuration or cancellation before infrastructure opens can remain
unit. Hand-assembled Core is integration, not E2E.

Blood keeps unit and integration tests in sibling `*_tests.blood` files without
build tags. Classify a test by what it exercises: one that creates a real SQLite
file, binds a loopback listener, calls native libraries, or starts a subprocess
is integration even beside its owner. Whole-daemon runs use one native `hearthd`
process with all twelve Adapters and in-process typed calls; Device Facts stream
over SSE with gap signals. There is no broker, separate Adapter process, host
sidecar, internal wire protocol, or historical replay in any test path. All
fixtures are synthetic: do not use household data, real credentials, or provider
messages.

Keep complete decision matrices at their owner. Higher-level scenarios need a
distinct persistence, delivery, assembly, recovery, or ordering guarantee—not a
one-test-per-feature quota. Use real dependencies for semantics doubles cannot
prove; use service doubles for transport validation independent of persistence.
Before moving or removing tests, identify the surviving assertions, including
independent entry-point safety and error contracts.

Adapter packages import the shared typed SDK, never Core internals, and keep
provider and executable behavior tests with their owners. Assembled Core and
Adapter tests live with `blood/hearthd`, and whole-daemon journeys live in
`blood/tests` and run against the built release, instrumented builds, or
packaged images. Keep the native Blood suite runnable without Docker.

## Files and helpers

| File kind | Location | Role |
| --- | --- | --- |
| Unit and integration | Sibling `*_tests.blood` | Native Blood tests owned by the same package; test names state the behavior |
| Whole-daemon journeys | `blood/tests/*.py` and `blood/tests/peers/` | Release or packaged runtime with synthetic peers and scripted Devices |
| Shared fixture tests | `blood/tests/*.blood` | Copied into isolated workspaces or instrumented builds by parity and release scripts |
| Fixture-only helpers | Sibling `*_fixture_tests.blood` or recognizable helper module | Compiled with owning tests; no behavior suffix required |

- Blood has no build tags; `*_tests.blood` files run in the same native suite.
  Keep builders plain and put fixture support in a recognizable helper or fixture
  module. Separate setup from behavior. Fixture-only modules such as
  `*_fixture_tests.blood` compile with the tests that import them and contain no
  behavior entry points.
- The parity and release scripts copy selected `blood/tests/*.blood` entries into
  isolated workspaces; production packages do not depend on them.
- Whole-daemon Python journeys under `blood/tests/` are run by the release and
  package tasks, not by `blood test`.

## Fixtures and techniques

- Build only what assertions need. Reuse immutable preparation, but isolate each
  test's mutable state, database, connections, and cleanup. Use the typed shared
  SDK and in-process calls by default; use loopback peers when protocol behavior
  requires them.
- For current-schema SQLite tests, create fresh files in isolated temporary
  directories and clean them up. For migration or upgrade tests, start from a
  stopped synthetic Goose 36 original and run
  `hearthd migrate --from SOURCE --to TARGET` into a new path. Assert the original
  and the stopped rollback stack stay untouched. Normal startup refuses legacy or
  unmarked existing files, and `--create` applies only to a fresh path.
- Identify captured, sanitized, or synthetic fixtures and relevant upstream
  versions. Synthetic peers prove scripted contracts, not device compatibility.
  Golden updates need a reviewed contract/example, not regeneration to pass.
- Synchronize with channels, barriers, or controlled time. Keep real time/sockets
  when contractual. Bound fixture concurrency; diagnose failures instead of
  increasing deadlines or retrying until green. Liveness deadlines are not
  performance targets.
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

Run focused native tests through mise so it supplies the pinned Blood toolchain
and native libraries. Target paths are relative to `blood/`, and flags follow
`--`:

```sh
mise run blood-test -- hearthd/src/household_tests.blood
mise run blood-test -- hearthd/src/core/automations/uncertainty_tests.blood
mise run blood-test -- hearthd/src/core/devices/availability_tests.blood
mise run blood-test -- hearthd/src/household_tests.blood --timeout 20 --json
mise run blood-test
mise run blood-parity
mise run blood-check
mise run --skip-deps semguard
```

- `mise run blood-test -- <target>` unsets `BLOOD_DB` and runs only
  `blood test --engine native` for the selected targets and flags; use `-k TEXT`
  to filter test names. It depends on `blood-native`.
- A bare `mise run blood-test` verifies the standalone copied SDK declares empty
  caps and no dependencies or FFI, runs the full Blood workspace suite with the
  native engine and requires a nonzero pass count with zero failures, refusals,
  omissions, or skips, runs `blood check` and `blood lint`, then runs the release
  lifecycle check.
- `mise run blood-native` checks pinned Blood 0.0.23, clang, Rust tools, and the
  native C prerequisites (SQLite3 JSON, libcurl, libevent, libsodium, libmosquitto,
  and platform crypto), then provisions llhttp, noise-c, and HAP under
  `.data/blood-native`. `BLOOD_OFFLINE=1` refuses downloads and requires
  `BLOOD_NATIVE_ARCHIVES` when provisioning is needed. An absolute `BLOOD_CC`
  skips provisioning.
- `mise run blood-build` builds `.data/blood-hearthd/bin/hearthd` in a fresh
  workspace with bundled backend assets. `mise run blood-lifecycle` checks
  startup, shutdown, and restart of that binary.
- `mise run blood-parity` checks derived contracts, generated routes against the
  OpenAPI snapshot, SDK examples against native device mappings, captured
  expression cases, and view examples against native Core operations. Regenerate
  derived contracts with `mise run blood-catalog -- --write`; `mise run generate`
  regenerates the TypeScript dashboard view schema. Regenerate routes with
  `mise run blood-routes -- --write` after route generator or OpenAPI snapshot
  changes. Review generated diffs instead of editing outputs by hand.
- `mise run blood-instrumented` runs focused
  `hearthd/src/household_tests.blood` and
  `hearthd/src/core/automations/uncertainty_tests.blood` tests, then builds release
  and `--cut` entries and verifies the Devices commit cut and restart without
  Automation replay. `mise run blood-journey-public` runs the public household
  journey in an isolated Docker network; pass `-- --extended` or
  `-- --case <adapter>` for provider journeys. `mise run blood-journey` runs it
  before `blood-instrumented`.
- `mise run blood-release-check` runs host loopback acceptance checks against
  `.data/blood-hearthd/bin/hearthd`, covering public HTTP/MCP/OpenAPI/SSE
  contracts, embedded backend assets, Agent, chat, dashboard, tool, simulator,
  migration, telemetry, and packaging checks. The task does not build the
  binary; run `mise run blood-build` or the full `mise run blood-test` first when
  running it alone so `.data/blood-hearthd/bin/hearthd` exists.
- `mise run blood-package-check` builds and verifies the runtime, fixture, and
  `hearth-web` images. Pass `-- --platform linux/amd64|linux/arm64` to choose the
  target, `--backend-only` for runtime and fixture packaging plus public journeys,
  or `--browser-only` for the packaged browser smoke.
- Docker-backed provider journeys and packaged image checks require a reachable
  Docker daemon and fail without it.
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

### Production dashboard browser journey

Run `mise run browser-e2e` with Chromium installed as above. It builds the
packaged `hearthd` runtime and separate `hearth-web` dashboard images, runs one
`hearthd` daemon with a scripted `kind: simulator` Adapter, and drives the built
dashboard in Chromium. The daemon serves the API, `/docs`, schema and OpenAPI
endpoints, MCP, Agent SSE, and live Device Facts SSE; it does not serve the SPA.
The journey is deterministic, uses no hosted model, and uses synthetic fixtures
only. `BLOOD_PLATFORM` selects the target architecture; both `mise run validate`
and the CI `web / browser` job require an explicit pass. A skipped or missing
journey fails the task.

## CI checks

- `Blood / linux/amd64` and `Blood / linux/arm64` build the Debian trixie
  `check-tools` image from `blood/Dockerfile` and run
  `mise run --skip-tools blood-check` offline against a Git archive.
  `blood/package.lock` must match the lock used to build the image before and
  after the checks. The required `blood` check passes only when both native
  architectures succeed.
- `semguard` runs `mise run --skip-tools semguard`.
- `Package / linux/amd64` and `Package / linux/arm64` run
  `mise run --skip-tools blood-package-check -- --platform <platform> --backend-only`.
- The required `backend` check requires both the aggregate `blood` check and
  the `backend-package` matrix to succeed; it fails if either architecture or
  category is skipped, failed, or cancelled.
- `web / checks` runs `mise run web-check ::: web-test`, builds the `hearth-web`
  dashboard image, runs `mise run generate`, then checks the clean working tree.
- `Browser / linux/amd64` and `Browser / linux/arm64` install Chromium and run
  `mise run --skip-tools --skip-deps browser-e2e`; the required `web / browser`
  check passes only when both matrix jobs succeed.
- `web / storybook` runs Chromium interaction and accessibility checks, then
  builds and uploads the `storybook` artifact for 14 days.
- The required `web` check passes only when `web / checks`, `web / browser`, and
  `web / storybook` all succeed.

The web jobs fail if their commands leave tracked or untracked changes in the
checkout.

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
native Core operations in `blood-view-examples` and the frontend catalog parser in
`views.test.ts`. Keep compatibility reads and strict writes distinct in
assertions. `views-cache.test.ts` checks shared refresh lifecycle; the
non-temperature adapter fixture checks numeric-card reuse without expanding the
production catalog. Deterministic fixtures do not establish model selection
quality.

Run `mise run validate` after final integration. It runs the ordered host Blood
gate (`blood-test`, `blood-parity`, `blood-release-check`, `blood-instrumented`),
`semguard`, `web-check`, `web-test`, `web-build`, `storybook-test`,
`storybook-build`, packaged backend checks for Linux amd64 and arm64, and
`browser-e2e`. Install the Storybook browser before this gate.

`mise run semguard` runs separate fixture checks for the custom TypeScript rules
with `packs = []`, then scans the repository once. Both `mise run validate` and
CI run this task once. Broken fixtures, tool errors, and forbidden imports fail
the task. Warnings are advisory.
For a direct UI SDK import that may bypass a shared Hearth control, compare
the controls and discuss any tradeoff before changing the UI.
Cover both allowed and forbidden imports when changing the
[UI SDK boundaries](../../CODING_STANDARDS.md#use-public-ui-sdk-entries).
Semguard rejects Radix and Assistant UI imports, including scoped packages and
subpaths. Check `web/.storybook` separately: Semguard 0.8 skips hidden source
directories. For dependency changes, check `web/package.json`,
`web/pnpm-lock.yaml`, and the full installed graph
(`pnpm --dir web list --depth Infinity --json`) for both retired libraries,
including transitive and development dependencies.

Add custom rules under `.semguard/rules/` and register them in `semguard.toml`.
Use `deny` for explicit dependency boundaries and `warn` when a match needs
judgment. Cover allowed and flagged cases in `scripts/test-semguard` with
`packs = []`.
Test keyboard, pointer and accessibility behavior in the UI rather than
inferring it from the presence of a handler or prop.

Review the final diff, including generated/formatting/lockfile changes.
Revalidate later edits at the affected scope and rerun the full gate after
final integration. Report failed, skipped, cached, and unavailable checks
honestly; a passing retry does not explain a failure. Focused checks do not
replace the completion gate.
