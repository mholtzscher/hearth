---
name: verify-hearth
description: Verify Hearth end to end through its debug dashboard and HTTP API using worktree-local simulated Devices. Use for live feature checks, durable outcome evidence, and recovery verification without physical hardware.
---

# Verify Hearth

Invoke with `@verify-hearth` in OpenCode. Drive the real dashboard and Core;
the scripted simulator runs in-process and replaces Devices, not Core. Read the
[feature index](features/README.md) and the selected recipe before starting.
State the feature ID, entry point, expected result, and deadline. A passing API
journey does not prove its browser entry point, and simulated outcomes do not
establish physical-device behavior.

Use the existing [simulator skill](../simulator-validation/SKILL.md) for stack
mechanics. Read its [control reference](../simulator-validation/references/http-control.md)
when injecting input and its [scenario reference](../simulator-validation/references/validation.md)
for custom presets or advanced recovery. This skill owns the feature map, not a
second lifecycle harness. Repository commands below run from the worktree root.

## Launch

Use a dedicated fresh worktree with no running daemons and no
`.data/simulator-stack/storage`. Never reuse a worktree that already has
running daemons or retained storage; use a fresh worktree. One run owns the two
simulator daemons, `sim-core` and `sim-web`, in that worktree. Independent runs
need different worktrees; different browser sessions alone do not isolate
Core.

Prerequisites: Mise 2026.9.12+, repository tools, `curl`, `jq`, `python3`, and Bash.
Use `mise install` when repository tools are missing. Use the checked-in
loopback Agent in `configs/scripted.simulator.yaml` with a synthetic
non-whitespace `HEARTH_OPENAI_API_KEY`, for example
`HEARTH_OPENAI_API_KEY=synthetic-only`. Core validates that credential at
startup even though the loopback Agent sends no model calls. Never use a real
provider credential or copy any credential into artifacts. These recipes incur
no model calls. HTTP and simulator control share Core's unauthenticated loopback
listener: stay on loopback and use only the scripted simulator Adapters.

For browser recipes, load the installed agent-browser skill and its CLI guide
with `agent-browser skills get core` before driving. Read
[browser evidence](references/browser-evidence.md) for guide-path recovery and
HAR inspection. Keep any guide-path override process-local; shared tooling
installation or upgrades need separate authorization.

Run in Bash with `set -euo pipefail`. Keep the printed evidence path; subsequent
shell calls must export the same `EVIDENCE` and source its `run.env`.

```sh
set -euo pipefail
export EVIDENCE="$PWD/.data/verification/$(date -u +%Y%m%dT%H%M%SZ)-$$"
mkdir -p "$EVIDENCE"
mise --version > "$EVIDENCE/mise-version.txt"
git rev-parse HEAD > "$EVIDENCE/revision.txt"
git status --short > "$EVIDENCE/worktree.txt"
mise daemons ls --json > "$EVIDENCE/daemons-before.json"
jq -e 'all(.[]; .pid == null)' "$EVIDENCE/daemons-before.json" >/dev/null
test ! -e .data/simulator-stack/storage
# Save selected assigned ports only, before owning or starting the stack.
mise env --json | jq '{SIM_CORE_PORT, SIM_WEB_PORT}' > "$EVIDENCE/ports.json"
python3 - "$(jq -er .SIM_CORE_PORT "$EVIDENCE/ports.json")" \
  "$(jq -er .SIM_WEB_PORT "$EVIDENCE/ports.json")" <<'PY'
import socket, sys
for raw in sys.argv[1:]:
    port = int(raw)
    if not 1 <= port <= 65535:
        raise SystemExit(f"invalid port: {raw}")
    with socket.socket() as sock:
        try:
            sock.bind(("127.0.0.1", port))
        except OSError as error:
            raise SystemExit(f"port {port} is already bound: {error}")
PY
# Synthetic credential for the loopback Agent; no provider call is made.
export HEARTH_OPENAI_API_KEY=synthetic-only
# Ownership begins here, including a partially failed start.
touch "$EVIDENCE/owns-stack"
mise run simulator-start > "$EVIDENCE/launch.log" 2>&1
export CORE="http://127.0.0.1:$(jq -er .SIM_CORE_PORT "$EVIDENCE/ports.json")"
export SIM="$CORE"
export WEB="http://127.0.0.1:$(jq -er .SIM_WEB_PORT "$EVIDENCE/ports.json")"
printf 'export CORE=%q SIM=%q WEB=%q\n' "$CORE" "$SIM" "$WEB" > "$EVIDENCE/run.env"
printf '%s\n' "$EVIDENCE"
```

The task installs frontend dependencies when absent, builds the native Blood
binary, and supervises `sim-core` then `sim-web`. `sim-core` runs `hearthd`
with `configs/scripted.simulator.yaml` and the in-process simulator Adapters;
Core owns SQLite and serves `/v1/sim` controls on the same listener. `sim-web`
runs Vite and proxies Core. Core initializes or opens its own SQLite file; the
checked-in scripted preset registers seed Devices, destinations, and Functions
automatically. No login, manual SQL, or automation seeds are needed. Data lives
in `.data/simulator-stack/storage/hearthd.db`; no broker or broker storage is
used. Mise allocates loopback ports per worktree; the preflight saves only
the selected assigned ports and refuses if either is already bound before
ownership begins. Diagnose bind failures rather than killing an unrelated
listener.

On a failed start, inspect the saved log, record the failure, and run Cleanup
for this run's partial stack. Start any retry in a fresh worktree because this
one now contains storage; product-code repairs require separate scope.

## Doctor

Run before the first drive, after a managed restart, and after surprising
behavior. The checks below require the two expected daemon records in this
worktree, live PIDs, matching assigned ports, and no other running daemon in
this worktree. Inspect the captured running command lines against the daemon
commands in [mise.toml](../../../mise.toml); these start this checkout through
`scripts/simulator-start` and Vite. Record source revision and dirty state, not
an invented binary version. Runtime source or config changes after launch
invalidate build provenance. Stop and relaunch after such changes; skill-only
edits do not change the app.

```sh
source "$EVIDENCE/run.env"
mise daemons ls --json > "$EVIDENCE/daemons-doctor.json"
jq -e --arg root "$PWD" --slurpfile ports "$EVIDENCE/ports.json" '
  {"sim-core": ($ports[0].SIM_CORE_PORT | tonumber),
   "sim-web": ($ports[0].SIM_WEB_PORT | tonumber)} as $expected
  | [.[] | select(.name as $name | $expected | has($name))] as $daemons
  | (($daemons | map(.name) | sort) == ($expected | keys | sort))
    and all($daemons[]; .root == $root and .source == ($root + "/mise.toml")
      and .status == "running" and .pid != null and .port == $expected[.name])
    and all(.[] | select(.name != "sim-core" and .name != "sim-web"); .pid == null)
' "$EVIDENCE/daemons-doctor.json" >/dev/null
jq -er '.[] | select(.name == "sim-core" or .name == "sim-web") | .pid' \
  "$EVIDENCE/daemons-doctor.json" | while read -r pid; do
    kill -0 "$pid"
    ps -p "$pid" -o pid,ppid,lstart,args
  done > "$EVIDENCE/processes.txt"
curl -fsS --max-time 2 "$CORE/readyz" > "$EVIDENCE/core-ready.json"
curl -fsS --max-time 2 "$WEB/readyz" > "$EVIDENCE/proxy-ready.json"
curl -fsS --max-time 2 "$SIM/v1/sim/entities" > "$EVIDENCE/inventory.json"
jq -e 'any(.[]; .adapter_id == "sim-healthy" and
  .binding_key == "simulated-light" and .key == "power")' \
  "$EVIDENCE/inventory.json" >/dev/null
curl -fsS --max-time 2 "$CORE/v1/adapters/sim-healthy" > "$EVIDENCE/adapter.json"
test -s .data/simulator-stack/storage/hearthd.db
```

Core readiness and control inventory are separate gates: a listening process
alone is insufficient. For browser recipes, use a unique session, check the
proxy setting, and start one HAR capture before the first mutation:

```sh
export AGENT_BROWSER_SESSION="$(agent-browser session id --scope worktree --prefix "verify-hearth-$(basename "$EVIDENCE")")"
printf 'export AGENT_BROWSER_SESSION=%q\n' "$AGENT_BROWSER_SESSION" >> "$EVIDENCE/run.env"
agent-browser open "$WEB/#/devices"
agent-browser wait --text 'Simulated light'
agent-browser snapshot > "$EVIDENCE/browser-doctor.txt"
agent-browser find role button click --name 'Connection settings' --exact
agent-browser wait '#base-url'
agent-browser get value '#base-url' > "$EVIDENCE/browser-base-url.txt"
test -z "$(cat "$EVIDENCE/browser-base-url.txt")"
agent-browser find role button click --name 'Connection settings' --exact
if [ ! -f "$EVIDENCE/owns-browser-har" ]; then
  agent-browser network har start
  touch "$EVIDENCE/owns-browser-har"
fi
```

Require `Hearth Debug`, `readyz: ready`, the owned URL, and seeded inventory.
Fresh sessions have an empty **hearthd base URL**, selecting the same-origin
proxy. A saved remote base URL would invalidate the target; never switch to a
household instance to get a passing result. See managed logs with
`mise daemons logs sim-core -n 100`. The other daemon name is `sim-web`.

## Drive and evidence

Use [features/README.md](features/README.md) for shared shell setup and feature
selection. Browser actions use real accessible names and fresh snapshot refs;
avoid coordinates and internal React setters. API actions use production `/v1`
routes. Simulator controls on `$SIM` share `$CORE`'s listener and supply
external stimulus only; a control response or publication ID proves Core
accepted that report for processing, not State or external delivery. Check the
exact ID in authoritative Core reads.

Keep evidence under `$EVIDENCE`, outside runtime storage: action transcript,
request bodies/statuses/responses, exact returned IDs, authoritative follow-up
reads, browser snapshots, and screenshots with app identity. Record the expected
and observed result and each checked entry point in `result.md`. An ambiguous
POST is a failure to confirm, not permission to retry. Inspect retained history
before any new mutation.
Cleanup saves the browser HAR before closing the session. Then follow
[HAR inspection](references/browser-evidence.md#inspect-the-har-after-cleanup)
to extract mutation bodies, statuses, and returned IDs and check submission counts.

## Cleanup

On success or failure, close only the named browser session and stop only the
stack whose launch this run recorded. If launch failed before `run.env` existed,
skip sourcing it and browser closure, but still stop the partial owned stack.

```sh
cleanup_failed=0
if [ -f "$EVIDENCE/run.env" ]; then source "$EVIDENCE/run.env"; fi
if [ -n "${AGENT_BROWSER_SESSION:-}" ]; then
  if [ -f "$EVIDENCE/owns-browser-har" ]; then
    agent-browser network har stop "$EVIDENCE/dashboard.har" \
      > "$EVIDENCE/browser-har-stop.txt" 2>&1 || cleanup_failed=1
  fi
  agent-browser close > "$EVIDENCE/browser-close.txt" 2>&1 || cleanup_failed=1
fi
stack_started=0
if [ -f "$EVIDENCE/run.env" ]; then stack_started=1; fi
if mise daemons ls --json > "$EVIDENCE/daemons-stop-before.json"; then
  if jq -e 'any(.[]; (.name == "sim-core" or .name == "sim-web") and
      .pid != null)' "$EVIDENCE/daemons-stop-before.json" >/dev/null; then
    stack_started=1
  fi
  jq -r '.[] | select(.name == "sim-core" or .name == "sim-web") |
    .pid // empty' "$EVIDENCE/daemons-stop-before.json" > "$EVIDENCE/owned-pids.txt"
else
  cleanup_failed=1
  : > "$EVIDENCE/owned-pids.txt"
fi
while read -r pid; do
  if ! kill -0 "$pid" 2>/dev/null; then
    cleanup_failed=1
  elif ! ps -p "$pid" -o pid,ppid,lstart,args \
      > "$EVIDENCE/cleanup-before-$pid.txt"; then
    cleanup_failed=1
  fi
done < "$EVIDENCE/owned-pids.txt"
if [ -f "$EVIDENCE/owns-stack" ] && [ "$stack_started" = 1 ]; then
  mise run simulator-stop > "$EVIDENCE/stop.log" 2>&1 || cleanup_failed=1
fi
while read -r pid; do
  if kill -0 "$pid" 2>/dev/null; then cleanup_failed=1; fi
done < "$EVIDENCE/owned-pids.txt"
if [ "$stack_started" = 1 ]; then
  if [ ! -f "$EVIDENCE/ports.json" ]; then
    cleanup_failed=1
  elif ! python3 - "$(jq -er .SIM_CORE_PORT "$EVIDENCE/ports.json")" \
      "$(jq -er .SIM_WEB_PORT "$EVIDENCE/ports.json")" <<'PY'
import socket, sys
for raw in sys.argv[1:]:
    port = int(raw)
    with socket.socket() as sock:
        sock.settimeout(0.5)
        try:
            sock.connect(("127.0.0.1", port))
        except ConnectionRefusedError:
            continue
        except OSError as error:
            raise SystemExit(f"port {port} not confirmed closed: {error}")
        raise SystemExit(f"port {port} still accepts connections")
PY
  then
    cleanup_failed=1
  fi
fi
if mise daemons ls --json > "$EVIDENCE/daemons-after.json"; then
  jq -e 'all(.[]; .pid == null)' "$EVIDENCE/daemons-after.json" >/dev/null ||
    cleanup_failed=1
else
  cleanup_failed=1
fi
test -s "$EVIDENCE/revision.txt"
test -s "$EVIDENCE/daemons-after.json"
find "$EVIDENCE" -maxdepth 1 -type f -print
test "$cleanup_failed" = 0
```

Attempt owned stack teardown even if browser closure fails; report either
cleanup error. Do not kill PIDs or stop unrelated stacks: `simulator-stop`
names only this stack's `sim-web` and `sim-core`, and stop is skipped when
ownership began but no owned daemon started (no `run.env` and no live owned
PID). Before stopping, record owned PIDs and confirm each is live with its
command line; after stopping, confirm each recorded PID exited, both selected
owned ports are closed, and no daemon remains. If partial start occurred, stop
only the owned stack and preserve every artifact for diagnosis. Simulator
pause/behavior overrides and held captures disappear when `sim-core` stops.
Preserve SQLite and proof artifacts as the lifecycle tasks intend; a subsequent
fresh-baseline run needs a fresh worktree, not deletion of retained evidence.
Remove only run-created disposable scratch files. Report evidence paths and
coverage gaps; one exercised feature proves that path, not the whole map.
