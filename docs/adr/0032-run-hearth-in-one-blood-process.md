---
status: accepted
---

# Run Hearth in one Blood process

Hearth runs Core and all twelve first-party Adapters in one native `hearthd`
process written in Blood, distributed as one executable per platform that may
load packaged trusted native libraries. Adapters compile against the standalone
`blood/sdk`, never Core, and exchange checked typed values over bounded
per-instance FIFOs. Core's single SQLite writer commits evidence and hands each
first-seen Device Fact directly to Automations once before the next write.
Accepted on 2026-12-25.

NATS and JetStream leave every target path: production, development, simulator
and browser. There is no broker, separate Adapter process, heartbeat, lease,
host sidecar, Go runtime, internal wire protocol or historical replay. The React
dashboard stays in its separate `hearth-web` container. Native `hearthd`
serves the API, `/docs`, OpenAPI and schema endpoints, MCP, Agent SSE and live
Device Fact SSE with gap signals; it does not serve the SPA or package
dashboard assets. No dashboard UI is embedded or served by the daemon.

Configuration keeps flag > `HEARTHD_` environment > YAML > built-in default
precedence while Adapter instances are selected explicitly by `kind`. Startup
rejects unknown keys, duplicate IDs, inline credentials and unresolved
references before starting workers. Secrets resolve from environment names or
files. Fresh SQLite requires explicit `--create`; only stopped synthetic Goose
36 originals migrate, through `hearthd migrate --from SOURCE --to TARGET` into
a new marked file, never by normal startup. Originals, HomeKit private storage
and a stopped rollback stack remain untouched. Simulator Adapters are explicit
`kind: simulator` instances bound to numeric loopback.

SQLite remains the ACID evidence store with one writer, foreign keys, WAL and
`synchronous=NORMAL`. Observations, Entity Events, State and history, Command
attempts and outcomes, and notification and Function Attempts commit before
external work is dispatched. SDK report, availability and provider
receipts remain. A crash interrupts unfinished Runs and marks outstanding
Attempts and Invocations unknown; an uncertain commit returns indeterminate and
never redispatches. Outboxes, `automation_fact_receipts`, Adapter lease storage
and the availability projection retire. The 30-second stale cutoff, coherent
Condition evaluation, retained `fct_` provenance,
`(fact_id, automation_id)` uniqueness and no-replay rules remain. Process
recovery covers process crashes. Host power loss can erase a recent commit
even after a real effect, and no recovery undoes an external effect.

Provider trust boundaries remain where each external protocol is spoken:
hostname and certificate validation, host allowlists, request validation,
loopback or trusted-network limits on unauthenticated HTTP and MCP, secret
redaction, and explicit loopback simulator controls. Native dependencies are
packaged trusted libraries, not pre-alpha Blood TLS or custom cryptography.
External telemetry remains OTLP to the operator's backend.

## Affected prior decisions

- [ADR 0002](0002-earn-every-production-use-of-nats.md),
  [0007](0007-use-expiring-request-reply-for-commands.md),
  [0008](0008-project-jetstream-observations-into-sqlite.md): NATS and
  JetStream no longer have a production use. Deadlines and no stale or queued
  execution stand; in-process typed calls replace request/reply and SDK reports
  replace JetStream observation ingress.
- [ADR 0009](0009-use-json-schema-for-version-one-contracts.md),
  [0011](0011-provide-a-thin-go-adapter-sdk.md): Adapter-boundary wire schemas
  and the Go Adapter SDK retire. Versioned public HTTP and MCP contracts, JSON
  Schema and OpenAPI remain; typed SDK values replace internal envelopes.
- [ADR 0016](0016-fence-adapter-instance-runtimes.md): Adapter claims, leases,
  renewals, heartbeat sampling, expiry sweeps and subject-scoped runtime IDs
  retire. The supervisor's in-process generation, FIFO, deadline and
  health-revision fences still reject stale replies and reports. Lease fields
  leave HTTP, OpenAPI, MCP, Agent results and web types.
- [ADR 0017](0017-model-adapter-health-and-entity-availability.md): tri-state
  Adapter health and Entity availability, and their precedence over Commands,
  remain. Availability is read authoritatively with health in one snapshot
  rather than from a lagging Devices projection.
- [ADR 0019](0019-device-facts-over-core-nats.md),
  [0020](0020-durable-device-facts-via-outbox.md),
  [0021](0021-drive-automations-from-device-facts.md): outbox publication,
  stream and consumer recovery, and matched-Fact receipts retire. First-seen
  facts, stable `fct_` identity, previous State, Command exclusion,
  age-bounded admission and idempotent `(fact_id, automation_id)` retention
  stand.
- [ADR 0012](0012-record-command-attempts-without-replay.md),
  [0018](0018-return-command-evidence-capability.md),
  [0023](0023-serve-mcp-from-core-http-server.md),
  [0024](0024-carry-previous-state-on-observation-facts.md),
  [0025](0025-schedule-automations-without-replay.md),
  [0026](0026-scope-persistence-failures-to-operations.md),
  [0027](0027-distinguish-observed-settings-from-stateless-actions.md),
  [0028](0028-allow-a-stateful-homekit-bridge-adapter.md),
  [0029](0029-adopt-a-shared-motion-vocabulary.md),
  [0030](0030-export-telemetry-to-an-external-otlp-backend.md),
  [0031](0031-keep-retention-in-the-collector-and-outcomes-in-events.md):
  their domain scope stands; NATS-specific transport and broker boundary
  details are replaced by this decision.
