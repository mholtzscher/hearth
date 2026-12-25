# Hearth

Hearth is a home automation system for technical self-hosters. It keeps
mature specialist services, such as Zigbee2MQTT and Z-Wave JS, where useful.

## What it does

- Native companion Adapters connect devices and services to Core.
- Typed Entities separate reported State, availability, and Command outcomes.
  Acceptance is not proof of a physical effect.
- Automations run bounded Trigger, Condition, and Step definitions, retaining
  execution evidence without automatic effect replay.
- The browser offers conversation, live views, saved dashboards, and inspection.
  Agent-generated drafts require an explicit browser Save.

Core uses NATS/JetStream for messaging and SQLite for canonical records and
history. `hearthd` names the Core daemon; companions use `hearth-` names.
See [product direction](docs/architecture/product.md) and
[architecture](docs/architecture/architecture.md) for boundaries and ownership.

## Before you start

- **Use loopback or a trusted private network.** Hearth's HTTP API has no
  authentication. Broker access also exposes household data and control;
  individual Adapter guides describe their upstream security limits.
- **Core requires a model credential.** Model requests can incur provider
  charges. Keep credentials out of YAML, command arguments, shell history,
  logs, and committed files.
- **Simulation is not hardware acceptance.** Check each Adapter's compatibility
  and evidence limitations before connecting physical devices. Physical
  Commands need deliberate authorization, not an automated smoke check.
- **Back up before upgrades.** Development cutovers can reset data or prevent
  lossless downgrade. Use a consistent SQLite backup, including its WAL where
  applicable, and restore with its matching binary. See
  [timestamp compatibility](docs/reference/sqlite-mapping-standards.md#make-timestamp-compatibility-explicit)
  and [Automation upgrades](docs/reference/automation-definition-revisions.md#upgrade-and-rollback).

## Try it with simulated devices

Install [Mise](https://mise.jdx.dev/) and have `curl` and `jq` available.
Run from the repository root:

```sh
mise install
mise run web-install
```

The [simulator Core configuration](configs/hearthd.simulator.yaml) selects OpenCode Go. Supply a
nonempty `HEARTH_OPENCODE_GO_API_KEY` through your supervisor or secret manager
before starting. Household-assistant eligibility for Go remains unconfirmed;
review the [provider notes](docs/reference/agent-skills.md#opencode-go).
If you explicitly select OpenAI instead, supply `HEARTH_OPENAI_API_KEY`.
Neither provider's key substitutes for the other's.

```sh
mise run simulator-start
mise env --json | jq '{SIM_CORE_PORT, SIM_WEB_PORT}'
```

Open `http://127.0.0.1:<SIM_WEB_PORT>/` using the printed dashboard port.
The managed stack runs worktree-local NATS/JetStream, Core, scripted Devices,
and the browser. It does not start MQTT or optional physical-device Adapters.
Do not print the complete environment; it can contain credentials.

Check the selected Core's readiness:

```sh
core_port=$(mise env --json | jq -er .SIM_CORE_PORT)
curl -fsS "http://127.0.0.1:$core_port/readyz"
```

Readiness describes Core dependencies, not device health or physical outcomes.
Use the browser's Adapter, Entity, and Command reads for their separate evidence.
The [simulator reference](docs/reference/simulator.md) describes scenarios,
fault controls, notifications, and Functions.

When finished:

```sh
mise run simulator-stop
```

This stops only the worktree's simulator stack and preserves its data.

## Run Core with native Adapters

For a non-simulator deployment, provision NATS/JetStream and any upstream
specialist services separately. Loopback addresses in examples are defaults,
not provisioned brokers.

```sh
cp -n configs/hearthd.example.yaml configs/hearthd.yaml
mkdir -p .data
```

Edit the private config for your household timezone, trusted HTTP bind address,
NATS endpoint, SQLite path, and model provider. Supply the selected provider's
credential before launch: `HEARTH_OPENAI_API_KEY` for the default OpenAI provider,
`HEARTH_OPENCODE_GO_API_KEY` for OpenCode Go, or `HEARTH_FIREWORKS_API_KEY` for Fireworks.

```sh
go run ./cmd/hearthd --config configs/hearthd.yaml
```

Core settings resolve from CLI flags, `HEARTHD_` environment variables, YAML,
then defaults. An explicitly selected config must exist. Use
`go run ./cmd/hearthd --help` and the
[example config](configs/hearthd.example.yaml) for current settings; see
[provider continuation](docs/reference/agent-skills.md) before switching providers.

Choose the setup guide for your companion:

| Adapter | Setup and limitations |
| --- | --- |
| Zigbee2MQTT | [Lights, plugs, sensors, and event sources](docs/guides/zigbee2mqtt.md) |
| Z-Wave JS | [Switches and dimmers through an existing server](docs/guides/zwavejs.md) |
| ESPHome | [Native API discovery and static devices](docs/guides/esphome.md) |
| Ecowitt | [GW2000/WS90 weather measurements over MQTT](docs/guides/ecowitt.md) |
| Pirate Weather | [Current conditions and forecasts](docs/guides/pirateweather.md) |
| AccuWeather | [Daily pollen, mold and air-quality levels](docs/guides/accuweather.md) |
| Levoit | [VeSync air purifiers and optimistic Command evidence](docs/guides/levoit.md) |
| HomeKit | [Selected Devices in Apple Home and Siri](docs/guides/homekit.md) |
| Discord | [Notification destinations and one-shot sends](docs/guides/discord.md) |
| WhatsApp | [One personal agent and creator recipient](docs/guides/whatsapp.md) |
| Music Assistant | [Discover players and library media, or play a track](docs/reference/adapter-functions.md#music-assistant-discovery-and-playback) |
| August | [Read-only lock monitoring; controls remain blocked](docs/guides/august.md) |

### Opt in to native Blood Adapters

Go remains the default. To switch one Adapter at a time, follow the local
build and rollback instructions for [WhatsApp](docs/guides/whatsapp.md#run-the-native-blood-adapter),
[Discord](docs/guides/discord.md#run-the-native-blood-adapter),
[AccuWeather](docs/guides/accuweather.md#run-the-native-blood-adapter),
or [Ecowitt](docs/guides/ecowitt.md#run-the-native-blood-adapter).
All four use the [standalone Blood SDK](blood/sdk) and nats.c for private
NATS. WhatsApp, Discord, and AccuWeather use libcurl for HTTPS to fixed
provider hosts.
Only Ecowitt uses [blood/mqtt](blood/mqtt) and libmosquitto to subscribe
to a private MQTT broker. None uses Blood TLS.

The [release workflow](.github/workflows/release.yml) can publish images for
`linux/amd64` and `linux/arm64` only when it creates a release with the
repository variable `PUBLISH_BLOOD_IMAGES=true`. Check GHCR for the exact
tag before deploying:

- `ghcr.io/mholtzscher/hearth/hearth-adapter-whatsapp-blood:<release-tag>`
- `ghcr.io/mholtzscher/hearth/hearth-adapter-discord-blood:<release-tag>`
- `ghcr.io/mholtzscher/hearth/hearth-adapter-accuweather-blood:<release-tag>`
- `ghcr.io/mholtzscher/hearth/hearth-adapter-ecowitt-blood:<release-tag>`

See [native verification](docs/guides/testing.md#verify-the-native-blood-adapters)
for both Linux architectures.

## Development

The [Go workspace](go.work) lists the first-party modules checked together.
The SDK owns the adapter protocol; [process](internal/process/go.mod)
owns first-party CLI configuration, logging, telemetry, and shutdown helpers. Core and
adapter commands can use both without depending on each other's implementation.

Choose focused checks using the [testing guide](docs/guides/testing.md), then
run the completion gate with `GO_PACKAGES` unset:

```sh
GO_PACKAGES='./adapters/ecowitt/...' mise run test
GO_PACKAGES='./sdk/contracts/functionschema' mise run test
mise run validate
```

Local Go tests are non-race by default; CI enables race detection. Full validation
also generates and formats code, tidies modules, checks frontend code, and runs
browser stories/builds. Real-Mosquitto tests need Docker; browser checks need
the platform-specific setup in the [Storybook guide](docs/guides/storybook.md).

- [Coding standards](CODING_STANDARDS.md) govern changes.
- [Entity-type authoring](sdk/entitytypes/README.md) covers schemas and generated behavior.
- [Application logging](docs/guides/logging.md) covers safe diagnostics and evidence.
- [Telemetry](docs/guides/telemetry.md) covers OpenTelemetry trace, log, and metric export and the local ClickStack.
- [Verification recipes](.agents/skills/verify-hearth/features/README.md) cover
  bounded simulator journeys, including Core-only recovery.
- [Walkthrough videos](.agents/skills/hearth-walkthrough-video/SKILL.md) cover
  narrated videos of Hearth changes built from real screens and live data.

### Reuse the Blood SDK

The [Blood SDK](blood/sdk) supports typed sensors, Notifications, and
[Functions with flat string records](docs/reference/adapter-functions.md#standalone-blood-sdk).
Copy only `blood/sdk` into a separate Blood 0.0.22 workspace
as `sdk`. List `sdk` and your sibling Adapter package in `workspace.blood`.
Add this entry to `deps` in the Adapter's `package.blood`:

```blood
Dep { name: "hearth", source: .Path { path: "../sdk" }, allow_ffi: true }
```

The SDK needs only the nats.c development headers and library. It has no
dependency on Hearth applications, Go, YAML, libcurl, MQTT, credentials, or logging.

At the process root, call `hearth.connect` inside
`provide { std.sys.Host, hearth.Native } { ... }`. It installs process-wide
`SIGINT` and `SIGTERM` handlers that request shutdown. Use one event loop.
Call `Session.tick` frequently, even during provider work.

For sensors, call `Session.begin_observation` once per Observation and pass
the returned handle to `Session.poll_observation`. On `.None`, handle other
input and tick the Session before polling the same handle again. This keeps
the Observation ID stable across retries. `.Some(id)` means JetStream stored
or deduplicated the Observation. If you can block until a deadline, use
`Session.publish_observation` instead.

For Notifications, call `Session.begin_notification_registration`, then call
`Session.poll_notification_registration` until Core acknowledges registration.
Serve sends between polls with `Session.next_send` and a positive timeout
to keep the Session ticking. `next_send(0)` reads the backlog without waiting
or ticking. Call `Session.respond` once per returned Notification. Never
replay a send if the reply fails.

On every exit after connecting, including `.Stopping`, consume the linear
Session once with `Session.close`.

## Documentation

Use the [documentation index](docs/README.md) to find guides, references, and
decision records by reader and question. The [glossary](GLOSSARY.md) defines
canonical language. [Specs](specs/) hold unfinished work and a superseded
proposal awaiting an owner decision.
