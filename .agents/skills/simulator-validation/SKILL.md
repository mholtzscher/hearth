---
name: simulator-validation
description: Use when testing or debugging Hearth State, Commands, Entity Events, or recovery with simulated Devices. Drive simulator inputs and verify Core evidence.
---

# Simulator validation

Use Mise Daemons through the repository lifecycle tasks. Requires Mise
2026.9.12+. The stack uses loopback addresses and worktree-assigned ports.
Before validation, state the expected Core-visible result, stimulus, evidence,
and bounded wait budget.
Check the executable on `PATH` with `mise --version`.
If Mise is too old, report the required version and stop.
Upgrade shared tooling only when the user authorizes that change.

## Start

```sh
mise run simulator-start
```

The default uses `configs/scripted.simulator.yaml` in one native `hearthd`
process. The task creates `.data/simulator-stack/storage/`, installs missing
web dependencies, builds the Blood release binary, and starts the
`simulator-stack` daemon group. The checked-in configurations point
`agent.base_url` at `https://127.0.0.1:1` with starter questions disabled, so
no model request can succeed. Core still validates the selected provider's
credential while loading configuration. For the default OpenAI provider, set a
non-whitespace synthetic `HEARTH_OPENAI_API_KEY` such as `synthetic-only`
before starting; Core inherits it directly. Keep real credentials out of
commands, logs, and captures.
Mise supplies worktree addresses through CLI flags. `sim-core` runs
`scripts/simulator-start`, which execs `.data/blood-hearthd/bin/hearthd` with
`--config configs/scripted.simulator.yaml`,
`--http-addr 127.0.0.1:$SIM_CORE_PORT`,
`--sqlite-path .data/simulator-stack/storage/hearthd.db`, and `--create` only
when that database file does not exist. The script rejects a symlink or
non-regular path at the database location. `sim-web` depends on `sim-core` and
serves the dashboard on `127.0.0.1:$SIM_WEB_PORT`, proxying Core through
`HEARTHD_URL=http://127.0.0.1:$SIM_CORE_PORT`. There is no broker, separate
simulator daemon, or separate control port; the one daemon serves Core and
simulator controls on `$SIM_CORE_PORT`.
Mise Daemons requires `/readyz` and a `sim-healthy` control inventory entry
from `sim-core`, and dashboard reachability from `sim-web`.
`mise daemons start` alone selects this stack but skips storage creation, web
dependency installation, and the Blood build; use `mise run simulator-start`
instead.
Managed startup always uses `configs/scripted.simulator.yaml`; it accepts no
custom config path. For a custom scenario, read the separate-configuration
procedure in `references/validation.md`. The shipped file defines five
independent `kind: simulator` Adapters in the same `hearthd` process. The SDK
supports 25 built-in Entity types; the shipped preset's `sim-healthy` profile
covers 21 of them (113 Entities) and omits `hearth.colorrgb/v1`,
`hearth.lock/v1`, `hearth.mediaplayer/v1`, and `hearth.textsensor/v1`.
`sim-unhealthy`, `sim-rejecting`, `sim-timeout`, and `sim-unavailable` each
isolate one fault scenario. A configuration containing any simulator Adapter requires a numeric
loopback `http_addr`.

Discover the URLs with `mise env --json | jq '{SIM_CORE_PORT, SIM_WEB_PORT}'`.
Print only selected ports, never the full environment containing credentials.
Do not use fixed 8080/8181 URLs in this workflow. On failure, inspect
`mise daemons logs sim-core` and `mise daemons logs sim-web`, and read Core
evidence. Keep the stack available while diagnosing. Stop or restart during
validation only when needed for the scenario or a specific fix.

## Validate

Read `references/http-control.md` for simulator control APIs and exact
publication-ID matching. For scripted configuration fields, Commands, health,
recovery, notifications, Functions, or Device Facts, read
`references/validation.md`.
Check Core State, Command, Entity Event, notification, or Function evidence
by ID: a control snapshot or in-process acknowledgment does not prove final
State or history. Pause stops scheduled output only; pause unrelated tickers
for deterministic Command tests and collect fresh evidence within a deadline.
Use the agent-browser skill only for an actual browser check.

## Stop

When validation and diagnosis are complete, stop the stack unless the user
wants it left running:

```sh
mise run simulator-stop
```

This stops only this worktree's `sim-web` and `sim-core` daemons and retains
SQLite data for inspection. There is no NATS or JetStream data. Removing a
worktree does not automatically stop or prune its daemons; inspect
`mise daemons prune --dry-run` before cleanup.
After code changes, prefer `mise run validate`. Report configuration,
stimulus, expected/observed Core evidence, URLs, and cleanup status.
