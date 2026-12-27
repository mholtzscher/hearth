# Entity Events and live-only Device Facts

An operator can inspect named occurrences without confusing them with State.
Core records an Entity Event once by exact event ID. Device Facts are live-only:
each SSE connection starts with a connected gap, and a new connection never
replays retained State or Event history, including after a same-database Core
restart.

## Sub-features

- `events.history`: accepted event evidence has the reported name and exact ID.
- `events.stateless`: event-source State remains null and has no Command sender.
- `events.live`: Device Facts streams deliver live events before and after a
  same-database restart without replaying retained history.

## How to get to it (user POV)

- **Devices** → **Simulated button** → **Events**, or Entity jump/direct detail.
- Entity detail → **Entity events**; HTTP `GET /v1/entities/{id}/events`.
- **Device facts** page or `GET /v1/debug/device-facts/stream` for live facts.
- Controls use `/v1/sim` on Core's listener. A restart uses the same worktree's
  Mise daemon names.

## Driving it with agent-browser and curl

Preconditions: baseline and [shared setup](README.md); this run owns `sim-core`
and `sim-web`. The scripted simulator runs in `sim-core`, so stopping Core also
stops the simulator: no input can be accepted or queued during the outage. No
broker or separate simulator daemon exists.

- **Set the event source and pause scheduled output:**

  ```sh
  EVENTS=$(entity_id sim-healthy simulated-button events)
  curl -fsS --max-time 2 -X POST "$SIM/v1/sim/entities/$EVENTS/pause" > "$EVIDENCE/events-paused.json"
  ```

- **Record one live event and its Core evidence before restart:**

  ```sh
  FACTS_BEFORE_PID=
  FACTS_AFTER_PID=
  stop_facts() {
    for pid in "$FACTS_BEFORE_PID" "$FACTS_AFTER_PID"; do
      if [ -n "$pid" ]; then
        kill "$pid" 2>/dev/null || true
        wait "$pid" 2>/dev/null || true
      fi
    done
  }
  trap stop_facts EXIT
  printf '%s\n' '{"name":"double_press"}' > "$EVIDENCE/event-before-input.json"
  curl -fsS -N --max-time 30 "$CORE/v1/debug/device-facts/stream" \
    > "$EVIDENCE/facts-before.sse" 2> "$EVIDENCE/facts-before.err" &
  FACTS_BEFORE_PID=$!
  for attempt in $(seq 1 20); do
    grep -qx 'event: gap' "$EVIDENCE/facts-before.sse" 2>/dev/null && break
    sleep 1
  done
  grep -qx 'event: gap' "$EVIDENCE/facts-before.sse"
  curl -fsS --max-time 2 -X POST "$SIM/v1/sim/entities/$EVENTS/publish" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/event-before-input.json" \
    > "$EVIDENCE/event-before-published.json"
  EVENT_BEFORE=$(jq -er .event_id "$EVIDENCE/event-before-published.json")
  for attempt in $(seq 1 20); do
    grep -qF "$EVENT_BEFORE" "$EVIDENCE/facts-before.sse" 2>/dev/null && break
    sleep 1
  done
  grep -qF "$EVENT_BEFORE" "$EVIDENCE/facts-before.sse"
  kill "$FACTS_BEFORE_PID" 2>/dev/null || true
  wait "$FACTS_BEFORE_PID" || true
  FACTS_BEFORE_PID=
  sed -n 's/^data: //p' "$EVIDENCE/facts-before.sse" | jq -s . > "$EVIDENCE/facts-before.json"
  jq -e --arg id "$EVENT_BEFORE" --arg entity "$EVENTS" '
    .[0] == {reason:"connected"} and
    any(.[]; .report_id == $id and .entity_id == $entity and
      .body == {kind:"event",name:"double_press"})' \
    "$EVIDENCE/facts-before.json"
  EVENT_BEFORE_SEQ=$(jq -er --arg id "$EVENT_BEFORE" \
    '.[] | select(.report_id == $id) | .sequence' "$EVIDENCE/facts-before.json")
  wait_core "/v1/entities/$EVENTS/events?limit=50" "$EVIDENCE/event-before-history.json" \
    '[.items[] | select(.event_id == $id and .name == "double_press" and
      .disposition == "accepted")] | length == 1' --arg id "$EVENT_BEFORE"
  curl -fsS --max-time 2 "$CORE/v1/entities/$EVENTS" > "$EVIDENCE/event-before-entity.json"
  jq -e 'has("state") and .state == null' "$EVIDENCE/event-before-entity.json"
  jq -c '[.items[].event_id]' "$EVIDENCE/event-before-history.json" > "$EVIDENCE/event-ids-before.json"
  ```

- **Restart Core on the same database and rerun Doctor:**

  ```sh
  cp "$EVIDENCE/daemons-doctor.json" "$EVIDENCE/daemons-doctor-before.json"
  mise daemons ls --json > "$EVIDENCE/daemons-before-restart.json"
  OLD_CORE_PID=$(jq -er '.[] | select(.name == "sim-core") | .pid' "$EVIDENCE/daemons-before-restart.json")
  mise daemons stop sim-core > "$EVIDENCE/core-stop.log" 2>&1
  mise daemons ls --json > "$EVIDENCE/daemons-stopped.json"
  ! kill -0 "$OLD_CORE_PID" 2>/dev/null
  jq -e 'any(.[]; .name == "sim-core") and
    all(.[] | select(.name == "sim-core"); .pid == null)' \
    "$EVIDENCE/daemons-stopped.json" >/dev/null
  test -s .data/simulator-stack/storage/hearthd.db
  mise daemons start sim-core > "$EVIDENCE/core-start.log" 2>&1
  ```

  Rerun the [Doctor checks](../SKILL.md#doctor) after restart against the
  restarted process and same SQLite file; its process record shows the new PID.
  Preserve the pre-restart `daemons-doctor-before.json` and outage artifacts.
  Then pause the restarted event source and check the retained event:

  ```sh
  curl -fsS --max-time 2 -X POST "$SIM/v1/sim/entities/$EVENTS/pause" > "$EVIDENCE/events-paused-after.json"
  wait_core "/v1/entities/$EVENTS/events?limit=50" "$EVIDENCE/event-retained.json" \
    '[.items[] | select(.event_id == $id and .name == "double_press" and
      .disposition == "accepted")] | length == 1' --arg id "$EVENT_BEFORE"
  ```

- **Quiesce every other synthetic source before the post-restart stream:**

  Use only the run-owned fresh fixture. Pause every other Entity through this
  stack's control listener, save each response, and confirm all are paused.
  Leave the already-paused Event source unchanged; do not pause it again. Make
  no host-wide changes.

  ```sh
  curl -fsS --max-time 2 "$SIM/v1/sim/entities" > "$EVIDENCE/quiesce-before.json"
  jq -e --arg events "$EVENTS" \
    'any(.[]; .entity_id == $events and .paused == true)' \
    "$EVIDENCE/quiesce-before.json"
  jq -er --arg events "$EVENTS" \
    '.[] | select(.entity_id != $events) | .entity_id' \
    "$EVIDENCE/quiesce-before.json" > "$EVIDENCE/quiesce-ids.txt"
  while read -r id; do
    curl -fsS --max-time 2 -X POST "$SIM/v1/sim/entities/$id/pause" \
      > "$EVIDENCE/quiesce-$id.json"
    jq -e --arg id "$id" '.entity_id == $id and .paused == true' \
      "$EVIDENCE/quiesce-$id.json"
  done < "$EVIDENCE/quiesce-ids.txt"
  curl -fsS --max-time 2 "$SIM/v1/sim/entities" > "$EVIDENCE/quiesced.json"
  jq -e 'length > 0 and all(.[]; .paused == true)' "$EVIDENCE/quiesced.json"
  ```

- **Open a fresh stream with the old cursor, then record one live event:**

  ```sh
  curl -fsS -N --max-time 30 -H "Last-Event-ID: $EVENT_BEFORE_SEQ" \
    "$CORE/v1/debug/device-facts/stream" > "$EVIDENCE/facts-after.sse" \
    2> "$EVIDENCE/facts-after.err" &
  FACTS_AFTER_PID=$!
  for attempt in $(seq 1 20); do
    grep -qx 'event: gap' "$EVIDENCE/facts-after.sse" 2>/dev/null && break
    sleep 1
  done
  grep -qx 'event: gap' "$EVIDENCE/facts-after.sse"
  sleep 2
  if grep -q '^event: fact$' "$EVIDENCE/facts-after.sse"; then
    echo 'unexpected fact during post-restart quiet window' >&2
    exit 1
  fi
  printf '%s\n' '{"name":"single_press"}' > "$EVIDENCE/event-after-input.json"
  curl -fsS --max-time 2 -X POST "$SIM/v1/sim/entities/$EVENTS/publish" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/event-after-input.json" \
    > "$EVIDENCE/event-after-published.json"
  EVENT_AFTER=$(jq -er .event_id "$EVIDENCE/event-after-published.json")
  for attempt in $(seq 1 20); do
    grep -qF "$EVENT_AFTER" "$EVIDENCE/facts-after.sse" 2>/dev/null && break
    sleep 1
  done
  grep -qF "$EVENT_AFTER" "$EVIDENCE/facts-after.sse"
  kill "$FACTS_AFTER_PID" 2>/dev/null || true
  wait "$FACTS_AFTER_PID" || true
  FACTS_AFTER_PID=
  sed -n 's/^data: //p' "$EVIDENCE/facts-after.sse" | jq -s . > "$EVIDENCE/facts-after.json"
  jq -e --arg new "$EVENT_AFTER" --arg entity "$EVENTS" \
    --slurpfile old_ids "$EVIDENCE/event-ids-before.json" '
    .[0] == {reason:"connected"} and
    ([.[] | select(has("report_id"))] | length) == 1 and
    all(.[] | select(has("report_id"));
      .report_id as $id | ($old_ids[0] | index($id)) == null) and
    any(.[]; .report_id == $new and .entity_id == $entity and
      .body == {kind:"event",name:"single_press"})' \
    "$EVIDENCE/facts-after.json"
  ```

- **Assert both events and browser history on Core:**

  ```sh
  wait_core "/v1/entities/$EVENTS/events?limit=50" "$EVIDENCE/event-history.json" \
    '([.items[] | select(.event_id == $before and .name == "double_press" and
        .disposition == "accepted")] | length == 1) and
     ([.items[] | select(.event_id == $after and .name == "single_press" and
        .disposition == "accepted")] | length == 1)' \
    --arg before "$EVENT_BEFORE" --arg after "$EVENT_AFTER"
  curl -fsS --max-time 2 "$CORE/v1/entities/$EVENTS" > "$EVIDENCE/event-entity.json"
  jq -e 'has("state") and .state == null' "$EVIDENCE/event-entity.json"
  agent-browser open "$WEB/#/entities/$EVENTS"
  agent-browser wait --text 'Event source'
  agent-browser find role button click --name 'Latest / Refresh history' --exact
  agent-browser wait --text "$EVENT_AFTER"
  agent-browser snapshot > "$EVIDENCE/event-detail.txt"
  agent-browser screenshot "$EVIDENCE/event-detail.png"
  ```

  Require **Event source**, supported names, both exact events in history and
  live frames, and no sender. For the Device navigation route, select
  **Simulated button**, wait with `agent-browser wait "a[href='#/entities/$EVENTS']"`,
  then click the **Events** link and save a separate snapshot.

## Gotchas

- Publish success returns Core's publication ID for this input; it is not proof
  of accepted disposition or State. Compare the exact ID in Core history. Reject
  dispositions are failed expectations, not recoverable events.
- Core readiness does not wait for registration or startup output. Startup
  publications and tickers can emit unrelated facts before the post-restart
  connection; quiesce every other source in this run-owned fixture and confirm
  all are paused before opening it. Pause the event source once after restart
  before further stimulus; poll exact event IDs, following history cursors when
  needed.
- A fresh SSE connection sends `event: gap` with reason `connected` before any
  live fact. `Last-Event-ID` does not replay retained history. Missing facts
  after overflow or reconnect need a new stimulus to prove liveness; the history
  API remains authoritative for recorded events.
- Opening the same Entity URL can retain its existing history view. Use
  **Latest / Refresh history** after restart to fetch the newly recorded event.
- This proves a managed same-database restart and live-only SSE behavior, not
  crash recovery, offline queuing, broker loss (no broker exists), stream
  retention exhaustion, or physical input.
- A failed restart still needs final stack cleanup. Restart only this run's
  `sim-core`; preserve the same database rather than reseeding.
