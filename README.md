# Hearth

Hearth is a home automation system for technical self-hosters. It keeps
mature specialist services, such as Zigbee2MQTT and Z-Wave JS, where useful.

## What it does

- One native Blood `hearthd` process embeds Core, the household Agent, the
  simulator, and all twelve first-party Adapters through the shared typed Blood
  SDK. Adapters pass Observations, Entity Events, Commands, Notifications, and
  Function calls to Core in-process. No NATS or JetStream broker, Go runtime,
  host sidecar, internal wire contract, heartbeat, or historical trigger replay
  sits between them.
- Typed Entities separate reported State, availability, and Command outcomes.
  Acceptance is not proof of a physical effect.
- Automations run bounded Trigger, Condition, and Step definitions, retaining
  execution evidence without automatic effect replay. A crash between an
  accepted report and automatic trigger admission can lose that trigger. A
  restart marks interrupted work instead of replaying it.
- The dashboard is the separate `hearth-web` image. It serves the browser SPA
  and proxies API, `/docs`, schema and OpenAPI, MCP, and SSE requests to
  `hearthd`. `hearthd` serves those public interfaces itself and does not serve
  the SPA. The browser offers conversation, live views, saved dashboards, and
  inspection. Agent-generated drafts require an explicit browser Save.
- SQLite stores canonical records and history. Device Facts stream live over
  SSE with explicit gaps on overflow. Startup refreshes current readings without
  synthesizing past Events.
- A configuration selects each Adapter explicitly by `kind`. Simulator
  instances use `kind: simulator` inside the same `hearthd` process and bind
  numeric loopback only. Simulated inputs and configured outcomes are not
  physical-device behavior or proof of external delivery.

See [product direction](docs/architecture/product.md) and
[architecture](docs/architecture/architecture.md) for boundaries and ownership.

## Before you start

- **Use loopback or a trusted private network.** Hearth's HTTP API, MCP server,
  documentation routes, and Agent SSE have no authentication. Individual
  Adapter guides describe their upstream security limits.
- **Core requires a model credential.** Model requests can incur provider
  charges. Supply the selected Agent provider's key through the process
  environment or a secret manager. Keep credentials out of YAML, command
  arguments, shell history, logs, and committed files. A key for one provider
  does not substitute for another provider's key.
- **Simulation is not hardware acceptance.** Use synthetic credentials and
  synthetic data only. Check each Adapter's compatibility and evidence
  limitations before connecting physical devices. Physical Commands need
  deliberate authorization, not an automated smoke check.
- **Back up before upgrades.** Development cutovers can reset data or prevent
  lossless downgrade. Take a stopped, consistent whole-state backup, including
  SQLite files and the complete private HomeKit directory, and restore with the
  matching binary and schema. See
  [timestamp compatibility](docs/reference/sqlite-mapping-standards.md#make-timestamp-compatibility-explicit)
  and [Automation upgrades](docs/reference/automation-definition-revisions.md#upgrade-and-rollback).

## Try it with simulated devices

Install [Mise](https://mise.jdx.dev/) and have `curl` and `jq` available. Run
from the repository root:

```sh
mise install
mise run web-install
```

The managed simulator uses
[configs/scripted.simulator.yaml](configs/scripted.simulator.yaml). That file
points `agent.base_url` at `https://127.0.0.1:1` and disables starter
questions, so no model call can succeed. It still selects the default
`openai` provider, so startup requires a nonempty `HEARTH_OPENAI_API_KEY`.
Supply a synthetic-only value through your supervisor, secret manager, or
environment before starting. Never use a real provider key for the simulator,
and keep the value out of YAML, flags, logs, and committed files.

```sh
export HEARTH_OPENAI_API_KEY=synthetic-only
```

Start the managed worktree-local stack:

```sh
mise run simulator-start
mise env --json | jq '{SIM_CORE_PORT, SIM_WEB_PORT}'
```

The task provisions pinned native libraries when needed, builds the Blood
`hearthd` release binary, creates `.data/simulator-stack/storage`, and starts
two loopback-bound daemons: `sim-core` for the single `hearthd` process and
`sim-web` for the development dashboard. It does not start NATS, JetStream, a
separate simulator process, or MQTT. Do not print the complete environment; it
can contain credentials.

Open `http://127.0.0.1:<SIM_WEB_PORT>/` using the printed dashboard port.

Check the selected Core's readiness:

```sh
core_port=$(mise env --json | jq -er .SIM_CORE_PORT)
curl -fsS "http://127.0.0.1:$core_port/readyz"
```

A ready Core returns `{"status":"ready"}`. During startup recovery,
`/healthz` can return `{"status":"ok"}` while `/readyz` returns HTTP 503
`{"status":"not_ready"}` and ordinary routes return HTTP 503. The managed
`sim-core` readiness check also requires `/v1/sim/entities` to list
`sim-healthy`. Readiness describes Core startup and dependencies, not device
health or physical outcomes. Use the browser's Adapter, Entity, and Command
reads for their separate evidence.

The [minimal simulator example](configs/simulator.example.yaml) shows one
`kind: simulator` Adapter with one power Entity and the same unused loopback
model endpoint. Copy it to a private path and pass `--create` only when its
`sqlite_path` does not exist. A configuration containing a simulator Adapter
requires a numeric loopback `http_addr`.

When finished:

```sh
mise run simulator-stop
```

This stops only the worktree's `sim-web` and `sim-core` daemons and preserves
their data. The [simulator reference](docs/reference/simulator.md) describes
scripted Devices, fault controls, notifications, and Functions.

## Run Hearth with native Adapters

Hearth runs all Adapters inside one `hearthd` process. Provision only the
upstream services your selected Adapters need, such as an MQTT broker for
Zigbee2MQTT or Ecowitt, a Z-Wave JS WebSocket server, or Music Assistant.
Loopback addresses in examples are defaults, not provisioned external services.
Hearth itself needs no NATS or JetStream broker.

Build the native release binary:

```sh
mise install
mise run blood-build
```

`blood-build` runs `blood-native` to provision pinned llhttp, noise-c, and HAP
libraries under `.data/blood-native`, then builds
`.data/blood-hearthd/bin/hearthd`. An absolute `BLOOD_CC` override skips native
provisioning. The [host build requirements](#host-build-requirements-and-supported-cpus)
list the compiler, Rust, and native libraries. You can also use the packaged
`hearthd` and `hearth-web` images described below.

Create a private configuration from the
[household example](configs/hearthd.example.yaml):

```sh
cp -n configs/hearthd.example.yaml configs/hearthd.yaml
install -d -m 700 .data
```

Edit the private file for the required `household_timezone` (IANA zone or
`UTC`), `http_addr` (default `127.0.0.1:8080`), `sqlite_path`,
`household_unit_system`, retention windows, Agent provider and model, and
explicit Adapter instances. The example lists AccuWeather and Discord entries.
Reference Adapter secrets by environment variable name or private file path.
Copy an example from the table below or copy its adapter entry into one
household configuration. Unknown YAML fields, duplicate Adapter IDs, unresolved
secret references, and obsolete broker settings fail before workers start.

Supply the selected Agent provider's credential before launch:

| Provider | Environment credential | Default endpoint |
| --- | --- | --- |
| `openai` (default) | `HEARTH_OPENAI_API_KEY` | OpenAI Responses API |
| `opencode-go` | `HEARTH_OPENCODE_GO_API_KEY` | `https://opencode.ai/inference/go/openai/v1` |
| `fireworks` | `HEARTH_FIREWORKS_API_KEY` | `https://api.fireworks.ai/inference/v1` |

`agent.base_url`, when set, must be an absolute `http` or `https` API root.
Leave it empty for the provider default. Read
[provider connection and continuation](docs/reference/agent-skills.md#provider-connection)
before switching providers. Core reads the selected provider's key once at
startup and never logs, persists, or echoes it. Provider keys come only from
the environment. Adapter secrets use the environment variable name or private
file path named in their settings. Never put secret values in YAML or command
arguments.

Start `hearthd`:

```sh
.data/blood-hearthd/bin/hearthd --config configs/hearthd.yaml
```

Add `--create` only when `sqlite_path` does not exist yet. Without
`--create`, startup refuses a missing database, a legacy unmarked database,
or an unrecognized schema before mutation. `--create` refuses an existing
database. Household settings resolve from CLI flags, `HEARTHD_` environment
variables, YAML, then defaults. An explicit `--config` or `HEARTHD_CONFIG`
path must exist. Obsolete broker flags, environment variables, and YAML keys
are rejected.

Check the Core probes using its configured address. These examples use the
default loopback address:

```sh
curl -fsS http://127.0.0.1:8080/healthz
curl -fsS http://127.0.0.1:8080/readyz
```

`/healthz` returns `{"status":"ok"}` while the process is live.
`/readyz` returns `{"status":"ready"}` after startup and recovery finish.
Readiness does not report device health, Adapter health, or physical outcomes.

### Adapter examples and setup guides

Each example is a standalone household configuration or an Adapter entry to
merge into one. Keep `adapter_id` and destination keys stable once used.

| Adapter | Example | Setup and limitations |
| --- | --- | --- |
| AccuWeather | [accuweather.example.yaml](configs/accuweather.example.yaml) | [Daily pollen, mold, and air quality](docs/guides/accuweather.md) |
| August | [august.example.yaml](configs/august.example.yaml) | [Read-only lock monitoring](docs/guides/august.md) |
| Discord | [discord.example.yaml](configs/discord.example.yaml) | [Notification destinations](docs/guides/discord.md) |
| Ecowitt | [ecowitt.example.yaml](configs/ecowitt.example.yaml) | [GW2000/WS90 measurements over MQTT](docs/guides/ecowitt.md) |
| ESPHome | [esphome.example.yaml](configs/esphome.example.yaml) | [Native API discovery and static devices](docs/guides/esphome.md) |
| HomeKit | [homekit.example.yaml](configs/homekit.example.yaml) | [Selected Devices in Apple Home and Siri](docs/guides/homekit.md) |
| Levoit | [levoit.example.yaml](configs/levoit.example.yaml) | [VeSync purifiers and optimistic Command evidence](docs/guides/levoit.md) |
| Music Assistant | [music-assistant.example.yaml](configs/music-assistant.example.yaml) | [Discovery, playback, and volume Functions](docs/reference/adapter-functions.md#music-assistant-discovery-and-playback) |
| Pirate Weather | [pirateweather.example.yaml](configs/pirateweather.example.yaml) | [Current conditions and forecasts](docs/guides/pirateweather.md) |
| WhatsApp | [whatsapp.example.yaml](configs/whatsapp.example.yaml) | [One personal agent and creator recipient](docs/guides/whatsapp.md) |
| Zigbee2MQTT | [zigbee2mqtt.example.yaml](configs/zigbee2mqtt.example.yaml) | [Lights, plugs, sensors, and event sources](docs/guides/zigbee2mqtt.md) |
| Z-Wave JS | [zwavejs.example.yaml](configs/zwavejs.example.yaml) | [Switches and dimmers through an existing server](docs/guides/zwavejs.md) |

### Packaged images and private storage

`blood/Dockerfile` defines the release images and build stages. The `runtime`
target is a Debian trixie-slim image with:

- One `hearthd` entrypoint at `/usr/local/bin/hearthd`. No NATS server, broker
  client, sidecar process, or other application process runs.
- Non-root user and group `hearthd` with UID and GID `65532` and no home
  directory.
- CA certificates, tzdata, and the native runtime libraries needed by SQLite,
  HTTPS, MQTT, and cryptography providers: `libsqlite3-0`,
  `libevent-core-2.1-7t64`, `libcurl4t64`, `libmosquitto1`, and
  `libsodium23`. Static llhttp, noise-c, and HAP libraries are built into the
  binary, and their license notices are installed under `/usr/share/doc/`.
- A read-only root filesystem compatible layout. Mount a writable private
  directory at `/data` owned by UID and GID `65532` with mode `0700`. The
  database is created with mode `0600`. Use `--sqlite-path /data/db` or
  another path inside that private directory.
- Loopback listener by default. Keep `hearthd` unpublished on loopback or a
  trusted private network. Do not publish its port to untrusted networks.

Mount configuration read-only and supply the selected provider key through the
container environment or supervisor secret injection. Pass
`--agent-starter-questions=false` when starter questions are not needed. For a
fresh database, pass `--create` once with `--sqlite-path /data/db`. Omit it on
every later start.

`web/Dockerfile` builds the separate `hearth-web` image from Node 26 and
`pnpm@12`, then serves the static bundle with nginx on port 80. At runtime,
`HEARTHD_URL` selects the upstream `hearthd` URL and defaults to
`http://127.0.0.1:8080`. The proxy preserves the original host and origin,
streams SSE and MCP without buffering, and proxies `/v1`, `/mcp`,
`/openapi.json`, `/openapi`, `/schemas`, `/healthz`, `/readyz`, `/docs`,
`/api`, and `/agent`. It returns 404 for private `/mcp.json`, `/contracts`,
and missing assets. `hearthd` serves no CORS headers, so the dashboard uses
same-origin requests through this proxy. For separate containers, share the
network namespace or set `HEARTHD_URL` to a private network address that
reaches `hearthd`. Expose only `hearth-web` on loopback or behind your trusted
network boundary. Build a local dashboard image with
`mise run web-docker-build`.

`mise run blood-package-check` builds and verifies the packaged images. It
checks the runtime user, PID 1 ownership, read-only root filesystem, private
`/data` permissions, database mode, loopback-only listener, CA bundle, native
libraries, absence of NATS, packaged HTTP/OpenAPI/MCP/SSE behavior, graceful
SIGTERM exit, lifecycle recovery, and browser smoke. Pass
`--platform linux/amd64` or `--platform linux/arm64`, and optionally
`--backend-only` or `--browser-only`. The fixture image is for synthetic tests
only.

## Shut down, back up, migrate, and roll back

### Shut down cleanly

Send `SIGTERM` to `hearthd` or stop its container, then wait for the process
to exit with code 0. The packaged check sends `SIGTERM` and waits up to 45
seconds for exit code 0. Graceful shutdown closes new work, drains Agent turns,
Runs, Functions, Notifications, and Devices and Commands, commits retained
evidence, joins workers, closes storage, and flushes telemetry. Do not send
`SIGKILL` unless the process fails to exit. A forced kill or crash can leave
interrupted Runs, unknown Notification Attempts, or unresolved Commands that
require the documented recovery and operator decisions. It never replays them.

The dashboard is stateless and can be stopped separately. For the managed
simulator, use `mise run simulator-stop`.

### Back up and restore whole state while stopped

Stop `hearthd` cleanly and confirm it has exited before copying anything. Never
copy a live SQLite database or a live HomeKit directory. Copy the complete
state as one unit:

1. The SQLite database file and any `-wal`, `-shm`, or `-journal` sidecars
   present after shutdown.
2. The private configuration and every secret file it references.
3. The complete HomeKit `data_dir`, including `bridge.json` and every `hap`
   epoch directory, such as `hap`, `hap-1`, and later epochs. This directory
   holds pairing keys, setup credentials, accessory identities, modes, and
   exposures.
4. Any host-level CA certificates or optional telemetry credentials you need
   to reproduce the deployment.

Preserve ownership and permissions. For the runtime image, the private
`/data` mount and copied HomeKit directory must remain owned by
`65532:65532` with mode `0700`, and database files must stay private. For
example, after the stop has completed:

```sh
backup_dir=/secure/hearth-backup-YYYYMMDD
install -d -m 700 "$backup_dir" "$backup_dir/state" "$backup_dir/config"
cp -a /srv/hearth-state/. "$backup_dir/state/"
cp -a /srv/hearth-config/. "$backup_dir/config/"
```

Set the paths to your private state and configuration directories, and include
the complete HomeKit `data_dir` even when it sits outside the state directory.
Keep backups private. To restore, stop Hearth and copy the database, sidecars,
configuration, secret files, and complete HomeKit directory back with their
original permissions. Start a matching binary and schema version. Do not point
an older binary at a newer database, and do not mix old and new writers.
Discard browser cursors from a replaced database. The
[SQLite mapping standards](docs/reference/sqlite-mapping-standards.md#make-timestamp-compatibility-explicit)
and [Automation upgrades](docs/reference/automation-definition-revisions.md#upgrade-and-rollback)
describe compatibility and rollback limits.

Restore a HomeKit `data_dir` only into that one bridge instance. Do not replace
it to reset pairing. To intentionally reset pairings, call `reset_pairing`
with the exact confirmation string `reset_all_homekit_pairings`. That rotates
credentials and creates a new epoch, and Apple Home treats the bridge as new.

### Start fresh or migrate an offline v0.46 copy

For a fresh household, choose a new `sqlite_path` that does not exist and
start `hearthd` with `--create` once. Later starts omit `--create`. Normal
startup never initializes or migrates an existing unmarked or legacy database.

Migration is an explicit, offline copy operation for a stopped legacy
v0.46.0 database with the Goose 36 schema. The source schema must match the
pinned 126-row v0.46.0 schema oracle and the 37-row Goose ledger through version
36. Hearth refuses unknown versions, schemas, inconsistent ledgers, or damaged
copies. The command never mutates the source and never replaces an existing
target.

1. Stop the old v0.46 stack and every database writer. Leave the original
   database, its files, the original HomeKit directory, configuration, and the
   old broker stack untouched and stopped.
2. Run the new `hearthd` binary with the migration subcommand. `--from` and
   `--to` take distinct nonempty paths that do not start with `-`, and the
   target must not exist:

   ```sh
   .data/blood-hearthd/bin/hearthd migrate \
     --from /path/to/stopped-v0.46/hearthd.db \
     --to /path/to/new/hearthd.db
   ```

   The same subcommand is available as the entrypoint of the `hearthd` image
   with a read-only source mount and a writable target directory owned by
   `65532:65532`. The command reads committed source and WAL bytes through the
   SQLite Backup API into private scratch files under the target directory,
   converts only that copy, drops transport outboxes and Fact receipts, rebuilds
   runtime records without leases, ends abandoned active Adapter generations at
   the reconciliation timestamp with `hearth.core_restarted`, clears active
   runtime pointers, records unhealthy Adapter health and its transition, and
   reconciles Entity availability before publishing. It checks integrity and
   schema, writes the new schema marker last, and publishes the target
   atomically. Exit code 0 means publication succeeded.
   A migration refusal prints `migration refused; target was not published`,
   leaves `TARGET` unpublished, and leaves no bootable partial target.
3. While the old stack remains stopped, copy the entire HomeKit `data_dir` into
   the new deployment's private HomeKit path. Include `bridge.json` and every
   `hap` epoch directory. Verify permissions, ownership, pairing keys,
   accessory IDs, modes, and exposures. `hearthd migrate` converts SQLite only.
4. Start the first boot on the migrated `TARGET` without `--create`, using the
   new configuration with explicit Adapters, fresh provider credentials, no
   broker settings, and a loopback or trusted bind address. Wait until
   `/healthz` returns `{"status":"ok"}` and `/readyz` returns
   `{"status":"ready"}`. Then verify retained data through the public API and
   dashboard: Entity and Adapter IDs, State anchors, paged history,
   availability timelines, mappings, retirement, dashboards, Agent
   conversations, notification receipts, Automation definitions, Runs, Skips,
   function contracts, and HomeKit pairing, accessory IDs, and modes.
   Check the recovery transitions from step 2 in history, not in current
   health: configured Adapters start new generations. Verify that no Entity
   has a duplicate availability baseline.

   First boot marks unfinished Notification Attempts and Function Invocations
   as `unknown`. It marks unfinished Commands, Runs, and Steps as
   `interrupted`. Both outcomes carry `core_restarted`. Core never resends
   these effects. It clears all pending sequence holds, including those due
   later, keeps unexpired progress, and resets sequences whose deadlines have
   passed. The global schedule watermark advances to at least the startup
   minute. Core does not replay missed minutes or retained inputs.
5. On a disposable validated copy, register an unchanged Adapter Function and
   run a migrated Function Step to require success with the pinned contract.
   Register a changed contract and require refusal without dispatch.
6. Second boot validation: stop the new `hearthd` cleanly, then start it again
   without `--create`. Verify readiness, HomeKit accessories and pairing, and
   check retained IDs and history. Normal operation can prune expired rows
   and admit new work, such as a matching schedule minute or a new reading.
   To isolate restart behavior, use a synthetic copy with no configured
   Adapters, new inputs, pending recovery, due work, or expired rows. Only
   `automation_schedule_watermarks` may advance. The watermark must not move
   backward. Expect no new Run, Skip, Command, Notification, or Invocation.

Migration is validated against stopped synthetic v0.46.0 fixtures. Rehearse on
disposable copies before a household cutover. Never run the old and new stacks
against one household.

### Expected cutover risks and rollback

Cutover has risks that synthetic checks do not remove:

- External effects already dispatched can succeed or fail without matching
  evidence, and a timeout or unknown outcome does not prove that a physical
  action or provider message did not happen. Do not blindly retry an uncertain
  effect.
- No broker buffers or replays work. A crash can lose a trigger between accepted
  report commit and automatic admission. Schedule occurrences missed while
  stopped have no replay history.
- One fatal trap stops the whole household because all Adapters share one
  `hearthd` process. A wedged native operation in one Adapter can keep other
  Instances working but requires an operator process restart for replacement.
- External devices, provider networks, Apple Home discovery over mDNS, HAP TCP
  reachability, real credentials, and provider billing are live-only
  conditions. The simulator and synthetic peers do not establish hardware
  acceptance or provider eligibility.
- New writes, new pairings, and new external effects made after cutover do not
  exist in the original v0.46 database. A rollback cannot undo external effects
  or losslessly downgrade new writes.

To roll back, stop the new `hearthd` cleanly and stop `hearth-web`. Confirm
neither new process is running, and never run both stacks against one
household. Keep the new state aside if you need it for investigation. Restore
the exact untouched original whole stack: the original v0.46 binaries or images,
original configuration and secret files, original stopped SQLite files,
original HomeKit `data_dir` with all epochs, and the original broker stack and
its store, together with the original legacy Adapter processes. The original
NATS/JetStream broker stack and its store stay stopped and untouched during the
new deployment. Start the old stack in its previous dependency order with its
matching versions, then verify its probes and retained household evidence.
Restore only into the original single HomeKit bridge instance. Rollback returns
to the pre-cutover point and cannot merge new writes.

## Release process and workflows

The Build workflow in `.github/workflows/mise.yml` verifies each change:

- `blood-native`: a native matrix on `ubuntu-latest` (`linux/amd64`) and
  `ubuntu-24.04-arm` (`linux/arm64`). Each job builds the trusted Debian
  trixie `check-tools` target from `blood/Dockerfile`, extracts a fresh Git
  archive into an isolated `--network none` container, checks the locked
  Blood package hash before and after, and runs
  `mise run --skip-tools blood-check`. That gate runs the standalone SDK and
  Blood workspace tests, lifecycle, contract parity, host-loopback release
  checks, and the instrumented commit-cut journey.
- `blood`: requires both `blood-native` matrix jobs.
- `semguard`: tests Semguard rules and scans the repository.
- `backend-package`: verifies packaged backend images on the same native Linux
  `linux/amd64` and `linux/arm64` runners with
  `mise run --skip-tools blood-package-check -- --platform <platform> --backend-only`.
  The ARM64 job uses the hosted ARM64 runner; the workflow does not fall back
  to emulation.
- `backend`: requires both `blood` and `backend-package`.
- `web-checks`, `web-browser-arch`, and `web-storybook`: check, test, build,
  and run browser and Storybook checks for the dashboard and its image.
  `web-browser` requires the browser architecture matrix, and `web` requires
  `web-checks`, `web-browser`, and `web-storybook`.

The Release workflow in `.github/workflows/release.yml` runs on pushes to
`main`. Release Please creates a release, and when a release is created on
`main`, the `publish-images` job checks out the tag without persisted
credentials, sets up QEMU for `arm64` and Docker Buildx, logs in to GHCR, and
publishes multi-platform images for `linux/amd64` and `linux/arm64`:

- `ghcr.io/<owner>/<repo>/hearthd:<tag>` and `ghcr.io/<owner>/<repo>/hearthd:latest`
  from the `runtime` target in `blood/Dockerfile`.
- `ghcr.io/<owner>/<repo>/hearth-web:<tag>` and
  `ghcr.io/<owner>/<repo>/hearth-web:latest` from `web/Dockerfile`.

Local release checks use the same mise tasks:

```sh
mise run blood-build
mise run blood-lifecycle
mise run blood-release-check
mise run blood-package-check
mise run blood-journey
mise run blood-check
mise run validate
```

`blood-release-check` runs the host-loopback acceptance suite against the
production binary, including migration comparisons and interrupted migration
cuts. `blood-package-check` builds and verifies the packaged `runtime`,
`fixture`, and `web` images. `validate` runs the full local gate: Blood checks,
Semguard, dashboard checks, tests, build, Storybook, packaged backend checks
for `linux/amd64` and `linux/arm64`, and the browser smoke test.

## Development

The Blood workspace is declared in [blood/workspace.blood](blood/workspace.blood)
with locked dependencies in `blood/package.lock`. The standalone SDK in
`blood/sdk` owns shared models, ports, and Adapter contracts and has no Core,
provider, SQLite, or broker dependency. Core, simulator, and all Adapters live
under `blood/hearthd` and `blood/adapters/`. Synthetic lifecycle, journey,
migration, packaging, and provider checks live under `blood/tests`. The
[testing guide](docs/guides/testing.md) describes validation boundaries.

Use the mise tasks rather than invoking compilers or package tools directly:

| Activity | Command |
| --- | --- |
| Provision native libraries | `mise run blood-native` |
| Fetch locked Blood dependencies | `mise run blood-fetch` |
| Refresh Blood lockfile | `mise run blood-lock` |
| Build release binary | `mise run blood-build` |
| Lifecycle smoke | `mise run blood-lifecycle` |
| Blood workspace and SDK tests | `mise run blood-test` |
| Contract catalog and route checks | `mise run blood-catalog`, `mise run blood-routes` |
| SDK, expression, and view examples | `mise run blood-examples`, `mise run blood-expr-examples`, `mise run blood-view-examples` |
| Public and instrumented journeys | `mise run blood-journey` |
| Host release checks | `mise run blood-release-check` |
| Packaged image checks | `mise run blood-package-check` |
| Ordered host gate | `mise run blood-check` |
| Full completion gate | `mise run validate` |

Dashboard work uses the separate `web/` directory and pnpm tasks:
`mise run web-install`, `web-check`, `web-fix`, `web-test`, `web-build`,
`web-dev`, `web-typecheck`, `storybook-start`, `storybook-stop`,
`storybook-test`, and `storybook-build`. Local Storybook checks and the
package browser check need Chromium. `mise run web-fix` applies Ultracite
formatting and safe lint fixes. `mise run web-check` checks lint and formatting.

### Host build requirements and supported CPUs

`scripts/blood-native` preflights and provisions the pinned native libraries
under `.data/blood-native`. It supports Linux `x86_64`, Linux
`aarch64`/`arm64` on Debian trixie, and macOS `arm64`. It rejects other
hosts. Run `scripts/blood-native --check` to validate prerequisites without
provisioning. The build needs:

- Blood `0.0.23`, pinned by `mise.toml` and matched by `scripts/blood-native`.
  Blood 0.0.23 documents Linux x86-64 and arm64 hosts with glibc 2.27+ and
  Clang 16+, and macOS 15+ on Apple Silicon with Xcode Command Line Tools.
- `clang` (override with `HEARTH_CLANG`), `tar`, `ar`, `cmake`, `make`,
  `patch`, `pkg-config` or `pkgconf`, `sha256sum` or `shasum`, and Rust
  `1.100.1` with `cargo` and `rustc` for the HAP native library.
- Native development libraries: SQLite 3 with JSON support, libcurl 8.14.1 or
  newer with ASYNCHDNS, SSL, `https`, and `ws` protocol support,
  `libevent_core`, libsodium, libmosquitto 2, and platform SHA-256 support
  from OpenSSL on Linux or CommonCrypto on macOS.
- On Debian trixie, install `clang cmake make patch libsqlite3-dev
  libcurl4-openssl-dev libevent-dev libsodium-dev libmosquitto-dev libssl-dev`
  and the Rust toolchain. On macOS, install Xcode Command Line Tools plus the
  Homebrew formulas `cmake sqlite curl libevent libsodium mosquitto`.
- `curl` for downloading pinned sources. For an offline build, first populate
  the caches while connected, for example with `mise run blood-fetch` and
  `mise run blood-native`. Offline provisioning needs the fetched locked Blood
  dependencies and the HAP Cargo registry cache under
  `.data/blood-native/cache/cargo`; the four pinned archives alone are not
  sufficient. Set `BLOOD_OFFLINE=1` and `BLOOD_NATIVE_ARCHIVES` to a directory
  containing exactly `llhttp.tar.gz`, `noise-c.tar.gz`, `edgelink-hap.crate`,
  and `mdns-sd.crate`.

`blood-native` builds pinned llhttp, noise-c, and HAP into
`.data/blood-native` and writes the verified compiler and include/library paths
for `scripts/blood-cc`. The release Dockerfile pins the Blood `0.0.23` release
archives for `linux/amd64` and `linux/arm64`, verifies their SHA-256 digests,
and builds HAP with Rust `1.100.1`.

Blood 0.0.23 documents default CPU floors of Intel Haswell or AMD Zen for Linux
x86-64 and AWS Graviton2 or Raspberry Pi 5 for Linux arm64. To build for older
CPUs, Blood documents `BLOOD_CPU=generic`. The Hearth release image sets
`BLOOD_CPU=generic` and supports only the `linux/amd64` and `linux/arm64`
image targets verified by CI. Hearth's checks do not establish a specific older
CPU model below Blood's default floor, so verify a target machine with the
packaged smoke checks before deployment.

- [Coding standards](CODING_STANDARDS.md) govern changes.
- [Blood SDK](blood/sdk) holds shared models, ports, contracts, and the
  entity-type definitions under `blood/sdk/entitytypes`.
- [Application logging](docs/guides/logging.md) covers safe diagnostics and
  evidence.
- [Telemetry](docs/guides/telemetry.md) covers OpenTelemetry trace, log, and
  metric export and the local ClickStack.
- [Verification recipes](.agents/skills/verify-hearth/features/README.md) cover
  bounded simulator journeys, including Core-only recovery.
- [Walkthrough videos](.agents/skills/hearth-walkthrough-video/SKILL.md) cover
  narrated videos of Hearth changes built from real screens and live data.

## Documentation

Use the [documentation index](docs/README.md) to find guides, references, and
decision records by reader and question. The [glossary](GLOSSARY.md) defines
canonical language. [Specs](specs/) hold unfinished work and a superseded
proposal awaiting an owner decision.
