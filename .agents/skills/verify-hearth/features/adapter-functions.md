# Adapter Functions

An API operator discovers an Adapter's current Function catalog, invokes one
revision-bound operation, and reads its retained result by exact invocation ID.
The native simulator echoes the submitted arguments without vendor hardware.
An optional held invocation stays running until control release.

## Sub-features

- `function.catalog`: discover `inspect` and its current catalog revision.
- `function.invoke`: one valid revision-bound call returns `succeeded`.
- `function.audit`: exact-ID retained arguments and result match the request.
- `function.hold`: optional held call remains `running` until released.

## How to get to it (user POV)

- HTTP `GET /v1/adapters/sim-healthy/functions` and `/functions/inspect`.
- HTTP `POST /v1/adapters/sim-healthy/functions/inspect/invocations`.
- HTTP `GET /v1/adapter-function-invocations/{id}` and Adapter invocation history.
- Optional hold control: `GET /v1/sim/functions/invocations` and
  `POST /v1/sim/functions/invocations/{id}/release`.
  This map does not claim a browser Function editor or MCP route.

## Driving it with curl

Preconditions: baseline and [shared setup](README.md). The default simulator
registers `inspect` and `hold`; no config edits or custom provider are needed.

- **Discover and validate the current descriptor:**

  ```sh
  curl -fsS --max-time 2 "$CORE/v1/adapters/sim-healthy/functions" > "$EVIDENCE/functions.json"
  curl -fsS --max-time 2 "$CORE/v1/adapters/sim-healthy/functions/inspect" > "$EVIDENCE/inspect-descriptor.json"
  REVISION=$(jq -er .catalog_revision "$EVIDENCE/inspect-descriptor.json")
  jq -e '.function_key == "inspect" and .callable == true' "$EVIDENCE/inspect-descriptor.json"
  jq -e --arg revision "$REVISION" 'any(.items[];
    .adapter_id == "sim-healthy" and .function_key == "inspect" and
    .catalog_revision == $revision and .callable == true)' "$EVIDENCE/functions.json"
  ```

- **Invoke once, recording request and status:**

  ```sh
  jq -n --arg revision "$REVISION" --arg marker "$(basename "$EVIDENCE")" \
    '{catalog_revision:$revision,arguments:{marker:$marker,sequence:42}}' > "$EVIDENCE/function-input.json"
  STATUS=$(curl -sS --max-time 60 -w '%{http_code}' -o "$EVIDENCE/function-response.json" \
    -X POST "$CORE/v1/adapters/sim-healthy/functions/inspect/invocations" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/function-input.json")
  printf '%s\n' "$STATUS" > "$EVIDENCE/function-status.txt"
  test "$STATUS" = 200
  INVOCATION=$(jq -er .id "$EVIDENCE/function-response.json")
  ```

- **Read authoritative retained evidence:**

  ```sh
  curl -fsS --max-time 2 "$CORE/v1/adapter-function-invocations/$INVOCATION" > "$EVIDENCE/function-core.json"
  jq -e --arg id "$INVOCATION" --slurpfile request "$EVIDENCE/function-input.json" '
    .id == $id and .adapter_id == "sim-healthy" and .function_key == "inspect" and
    .status == "succeeded" and .catalog_revision == $request[0].catalog_revision and
    .arguments == $request[0].arguments and .result == $request[0].arguments' \
    "$EVIDENCE/function-core.json"
  curl -fsS --max-time 2 "$CORE/v1/adapters/sim-healthy/function-invocations?function_key=inspect&limit=50" \
    > "$EVIDENCE/function-history.json"
  jq -e --arg id "$INVOCATION" 'any(.items[]; .id == $id and .status == "succeeded")' \
    "$EVIDENCE/function-history.json"
  ```

- **Optional held invocation:** use this when claiming `function.hold`. Run the
  block in one shell call because the POST remains open until release. The
  preset `hold` Function has a 30-second timeout, so release promptly.

  ```sh
  HOLD_REVISION=$(curl -fsS --max-time 2 "$CORE/v1/adapters/sim-healthy/functions/hold" \
    | tee "$EVIDENCE/hold-descriptor.json" | jq -er .catalog_revision)
  HOLD_MARKER="hold-$(basename "$EVIDENCE")"
  jq -n --arg revision "$HOLD_REVISION" --arg marker "$HOLD_MARKER" \
    '{catalog_revision:$revision,arguments:{marker:$marker}}' > "$EVIDENCE/function-hold-input.json"
  curl -sS --max-time 60 -w '%{http_code}' -o "$EVIDENCE/function-hold-response.json" \
    -X POST "$CORE/v1/adapters/sim-healthy/functions/hold/invocations" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/function-hold-input.json" \
    > "$EVIDENCE/function-hold-status.txt" &
  HOLD_PID=$!
  wait_core "/v1/adapters/sim-healthy/function-invocations?function_key=hold&limit=50" \
    "$EVIDENCE/function-hold-history.json" \
    'any(.items[]; .function_key == "hold" and .status == "running" and
      .arguments.marker == $marker)' --arg marker "$HOLD_MARKER"
  HOLD_INVOCATION=$(jq -er --arg marker "$HOLD_MARKER" '
    .items[] | select(.function_key == "hold" and .status == "running" and
      .arguments.marker == $marker) | .id' "$EVIDENCE/function-hold-history.json")
  curl -fsS --max-time 2 "$CORE/v1/adapter-function-invocations/$HOLD_INVOCATION" \
    > "$EVIDENCE/function-hold-running.json"
  jq -e --arg id "$HOLD_INVOCATION" '.id == $id and .status == "running" and .completed_at == null' \
    "$EVIDENCE/function-hold-running.json"
  wait_core "/v1/sim/functions/invocations" "$EVIDENCE/function-pending.json" \
    'any(.[]; .adapter_id == "sim-healthy" and .invocation_id == $id)' \
    --arg id "$HOLD_INVOCATION"
  RELEASE_STATUS=$(curl -sS --max-time 5 -o "$EVIDENCE/function-release.txt" \
    -w '%{http_code}' -X POST "$CORE/v1/sim/functions/invocations/$HOLD_INVOCATION/release")
  printf '%s\n' "$RELEASE_STATUS" > "$EVIDENCE/function-release-status.txt"
  test "$RELEASE_STATUS" = 204
  wait "$HOLD_PID"
  test "$(cat "$EVIDENCE/function-hold-status.txt")" = 200
  jq -e --arg id "$HOLD_INVOCATION" '.id == $id and .status == "succeeded" and .result == {}' \
    "$EVIDENCE/function-hold-response.json"
  wait_core "/v1/adapter-function-invocations/$HOLD_INVOCATION" \
    "$EVIDENCE/function-hold-core.json" \
    '.id == $id and .status == "succeeded" and .arguments.marker == $marker and
     .result == {} and .catalog_revision == $revision and .completed_at != null' \
    --arg id "$HOLD_INVOCATION" --arg marker "$HOLD_MARKER" --arg revision "$HOLD_REVISION"
  curl -fsS --max-time 2 "$CORE/v1/sim/functions/invocations" > "$EVIDENCE/function-pending-after.json"
  jq -e --arg id "$HOLD_INVOCATION" 'all(.[]; .invocation_id != $id)' \
    "$EVIDENCE/function-pending-after.json"
  ```

## Gotchas

- Simulator restart changes the catalog revision. A 409 `catalog_changed`
  requires rediscovery, not forced reuse of the old descriptor.
- A lost POST response can hide a completed invocation. Match the unique marker
  in retained history before considering any new call; never blindly resubmit.
- A release 204 proves control accepted the release, not Core completion. Poll
  the exact `afi_...` invocation ID. After the 30-second hold timeout, release
  cannot change the retained `unknown/outcome_timeout` outcome.
- This semantic object comparison is not a byte-preservation or large-number
  proof. Exact-number representation, stale-revision, and other modeled outcomes
  have separate procedures in the existing simulator scenario reference.
- `succeeded` here proves the scripted Adapter boundary, not that a vendor
  refresh produced fresh State or that an external side effect happened.
