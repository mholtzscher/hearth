# Notifications

An operator sends one test message to a discovered destination and inspects its
durable attempt. Native simulator accepted attempts are receiptless: Core
records `accepted` without a `receipt` field. Simulator request captures
independently show the payload Core submitted; `accepted` and a capture do not
establish Discord or physical delivery.

## Sub-features

- `notification.browser`: destination detail sends one message through the UI.
- `notification.http`: production manual-send API records one attempt.
- `notification.audit`: history and simulator capture match the exact attempt.
- `notification.pending`: a held send leaves a pending capture until release.

## How to get to it (user POV)

- **Destinations** → **Simulated accepted notification** → **Send test message**.
- **Inspect attempt <id>**, **History for this destination**, or **Notifications**.
- HTTP `POST /v1/notification-destinations/{id}/notifications` and
  `GET /v1/notifications/{id}`.

## Driving it with agent-browser and curl

Preconditions: baseline and [shared setup](README.md). Use only the native
`sim-healthy` accepted and held destinations, without behavior overrides. No
webhook, secret file, physical provider, or Automation is required.

- **Discover:**

  ```sh
  curl -fsS --max-time 2 "$SIM/v1/sim/notifications/destinations" > "$EVIDENCE/destinations.json"
  DESTINATION=$(jq -er '[.[] | select(.adapter_id == "sim-healthy" and .key == "accepted")]
    | if length == 1 then .[0].destination_id else error("expected one destination") end' \
    "$EVIDENCE/destinations.json")
  HELD_DESTINATION=$(jq -er '[.[] | select(.adapter_id == "sim-healthy" and .key == "held")]
    | if length == 1 then .[0].destination_id else error("expected one held destination") end' \
    "$EVIDENCE/destinations.json")
  curl -fsS --max-time 2 "$CORE/v1/notification-destinations/$DESTINATION" > "$EVIDENCE/destination-core.json"
  jq -e '.available == true' "$EVIDENCE/destination-core.json"
  MESSAGE="verify-hearth $(basename "$EVIDENCE")"
  ```

- **Dashboard action:**

  ```sh
  agent-browser find role link click --name Destinations --exact
  agent-browser wait --text 'Simulated accepted notification'
  agent-browser find role link click --name 'Simulated accepted notification' --exact
  agent-browser wait --url "**/notification-destinations/$DESTINATION"
  agent-browser wait '#notification-message'
  agent-browser find label 'Title (optional, up to 256 characters)' fill 'Hearth verification'
  agent-browser find label 'Message (required, up to 2000 characters)' fill "$MESSAGE"
  agent-browser snapshot > "$EVIDENCE/notification-before.txt"
  agent-browser screenshot "$EVIDENCE/notification-before.png"
  agent-browser find role button click --name 'Send test message' --exact
  agent-browser wait --text 'Inspect attempt'
  agent-browser snapshot > "$EVIDENCE/notification-result.txt"
  ```

  Read `ATTEMPT` from the **Inspect attempt** link, then run:

  ```sh
  agent-browser find role link click --name "Inspect attempt $ATTEMPT" --exact
  agent-browser wait --url "**/notifications/$ATTEMPT"
  agent-browser wait --text 'Notification history'
  agent-browser wait --text 'Provider confirmed acceptance, not delivery to a recipient.'
  agent-browser snapshot > "$EVIDENCE/notification-audit.txt"
  agent-browser screenshot "$EVIDENCE/notification-audit.png"
  ```

  Require the exact attempt, destination, title, and message in detail; the
  native simulator attempt has no receipt, so the **Provider receipt** row shows
  `—`. Waiting only for the attempt ID can match the sender page's link before
  navigation settles. Other history entry points require their own interactions
  if claimed.
- **Durable result and independent receive evidence:**

  ```sh
  curl -fsS --max-time 2 "$CORE/v1/notifications/$ATTEMPT" > "$EVIDENCE/notification-core.json"
  jq -e --arg id "$ATTEMPT" --arg destination "$DESTINATION" --arg message "$MESSAGE" '
    .id == $id and .destination_id == $destination and .status == "accepted" and
    .title == "Hearth verification" and .message == $message and
    .completed_at != null and (has("receipt") | not)' "$EVIDENCE/notification-core.json"
  curl -fsS --max-time 2 "$SIM/v1/sim/notifications/requests?adapter_id=sim-healthy&after_sequence=0&limit=1000" \
    > "$EVIDENCE/notification-captures.json"
  jq -e --arg id "$ATTEMPT" --arg destination "$DESTINATION" --arg message "$MESSAGE" 'any(.items[];
    .attempt_id == $id and .destination_id == $destination and
    .adapter_id == "sim-healthy" and .local_key == "accepted" and
    .finished_at != null and
    .message.Title == "Hearth verification" and .message.Text == $message)' \
    "$EVIDENCE/notification-captures.json"
  ```

- **Alternate HTTP sender:** use a different message marker, save a body with
  `title` and `message` using `jq -n`, and issue one request:

  ```sh
  HTTP_MESSAGE="$MESSAGE http"
  jq -n --arg message "$HTTP_MESSAGE" '{title:"Hearth verification",message:$message}' > "$EVIDENCE/notification-input.json"
  STATUS=$(curl -sS --max-time 60 -w '%{http_code}' -o "$EVIDENCE/notification-http.json" \
    -X POST "$CORE/v1/notification-destinations/$DESTINATION/notifications" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/notification-input.json")
  printf '%s\n' "$STATUS" > "$EVIDENCE/notification-http-status.txt"
  test "$STATUS" = 201
  HTTP_ATTEMPT=$(jq -er .id "$EVIDENCE/notification-http.json")
  ```

  Repeat the exact-ID checks using `HTTP_ATTEMPT` and `HTTP_MESSAGE`, including
  the absent `receipt` field, with separate artifact names. Keep `ATTEMPT` and
  `MESSAGE` for the browser HAR assertions during cleanup. This is an additional
  send, not a way to fetch the browser action's attempt or capture.
- **Held send and pending capture:** run this block in one shell call because
  the POST stays open until release. The send deadline is 10 seconds, so release
  promptly after observing the pending capture.

  ```sh
  PENDING_MESSAGE="$MESSAGE held"
  jq -n --arg message "$PENDING_MESSAGE" '{title:"Hearth verification",message:$message}' \
    > "$EVIDENCE/held-notification-input.json"
  curl -sS --max-time 60 -w '%{http_code}' -o "$EVIDENCE/held-notification-http.json" \
    -X POST "$CORE/v1/notification-destinations/$HELD_DESTINATION/notifications" \
    -H 'content-type: application/json' --data-binary @"$EVIDENCE/held-notification-input.json" \
    > "$EVIDENCE/held-notification-status.txt" &
  HELD_PID=$!
  for attempt in $(seq 1 15); do
    if curl -fsS --max-time 2 \
        "$SIM/v1/sim/notifications/requests?adapter_id=sim-healthy&after_sequence=0&limit=1000" \
        > "$EVIDENCE/held-notification-captures.json" &&
       jq -e --arg destination "$HELD_DESTINATION" --arg message "$PENDING_MESSAGE" '
         any(.items[];
           .destination_id == $destination and .message.Text == $message and
           .finished_at == null and .behavior == {outcome:"accepted",hold:true})' \
         "$EVIDENCE/held-notification-captures.json" >/dev/null; then
      break
    fi
    sleep 0.5
  done
  PENDING_ATTEMPT=$(jq -er --arg destination "$HELD_DESTINATION" --arg message "$PENDING_MESSAGE" '
    .items[] | select(.destination_id == $destination and .message.Text == $message and
      .finished_at == null) | .attempt_id' \
    "$EVIDENCE/held-notification-captures.json")
  curl -fsS --max-time 2 "$CORE/v1/notifications/$PENDING_ATTEMPT" > "$EVIDENCE/held-notification-running.json"
  jq -e --arg id "$PENDING_ATTEMPT" --arg destination "$HELD_DESTINATION" --arg message "$PENDING_MESSAGE" '
    .id == $id and .destination_id == $destination and .message == $message and
    .status == "running" and .completed_at == null and (has("receipt") | not)' \
    "$EVIDENCE/held-notification-running.json"
  RELEASE_STATUS=$(curl -sS --max-time 5 -o "$EVIDENCE/held-notification-release.txt" \
    -w '%{http_code}' -X POST "$SIM/v1/sim/notifications/requests/$PENDING_ATTEMPT/release")
  printf '%s\n' "$RELEASE_STATUS" > "$EVIDENCE/held-notification-release-status.txt"
  test "$RELEASE_STATUS" = 204
  wait "$HELD_PID"
  test "$(cat "$EVIDENCE/held-notification-status.txt")" = 201
  curl -fsS --max-time 2 "$CORE/v1/notifications/$PENDING_ATTEMPT" > "$EVIDENCE/held-notification-core.json"
  jq -e --arg id "$PENDING_ATTEMPT" --arg destination "$HELD_DESTINATION" --arg message "$PENDING_MESSAGE" '
    .id == $id and .destination_id == $destination and .status == "accepted" and
    .title == "Hearth verification" and .message == $message and
    .completed_at != null and (has("receipt") | not)' "$EVIDENCE/held-notification-core.json"
  curl -fsS --max-time 2 "$SIM/v1/sim/notifications/requests?adapter_id=sim-healthy&after_sequence=0&limit=1000" \
    > "$EVIDENCE/held-notification-completed.json"
  jq -e --arg id "$PENDING_ATTEMPT" --arg message "$PENDING_MESSAGE" 'any(.items[];
    .attempt_id == $id and .message.Text == $message and .finished_at != null and
    .behavior == {outcome:"accepted",hold:true})' "$EVIDENCE/held-notification-completed.json"
  ```

  Require the pending capture to have `finished_at: null` while Core reports
  `status: "running"`, then both the release response and completion capture to
  show the same attempt completed without a receipt.

## Gotchas

- Every click/send creates a new attempt. Unknown or transport failure is
  ambiguous; inspect history rather than retrying to obtain a nicer result.
- Core uses lowercase `title`/`message`; SDK capture uses `message.Title` and
  `message.Text`. Native simulator accepted evidence is receiptless; Core omits
  `receipt`, and a simulator capture proves handler receipt, not durable
  provider acceptance or external delivery.
- If captures are paginated, follow `has_more` using the per-Adapter sequence.
  Missing/evicted captures cannot prove no send. See the existing simulator
  control reference for retention metadata and absence/count experiments.
- Rejected, not-sent, and unknown destinations are separate recipes, not
  expected failures of this accepted path; held is covered by
  `notification.pending`. Native Automation notification scenarios are available
  in the existing simulator skill and are outside this initial proof.
