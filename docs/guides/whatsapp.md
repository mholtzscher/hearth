# WhatsApp notifications

`hearth-adapter-whatsapp` is a personal, outbound-only notification companion
using the public Adapter SDK. Each instance serves one WhatsApp agent and one
opaque creator recipient. It registers one notification destination and never
registers Devices or Functions.

The WhatsApp Agent Platform is limited by country and account. See the
[WhatsApp Help Center entry](https://faq.whatsapp.com/1050934623978152), which
links the official developer manual (pp. 3–6, 9, 25–28) used for the setup,
limits, and response behavior below. These chats are **not end-to-end
encrypted**. Use this channel only for non-sensitive household notifications
that the recipient has opted into, never as the sole channel for a critical
alert.

The adapter has no runtime inbound path, poller, messaging SDK, queue, invite or
receipt collection, media, template, or enrollment UI. One setup poll is
performed manually outside the adapter; the process only sends.

## Create the agent and obtain the creator ID

These steps are **operator-only**. The manual commands below call WhatsApp with
your agent token; do not run them in automated validation.

1. In WhatsApp, open **Settings → Agents** and create one agent for this
   household.
2. Open the agent chat, then **Chat Info → API key** to copy the API key. The
   key is also shown when the agent is created. Store it in a separate regular
   secret file readable only by the operator and process; never put it in YAML,
   a URL, a command argument, logs, or this repository.
3. From the creator's handset, send one setup message to the agent. This is the
   only inbound message used.
4. After the message has been sent, read the updates feed once outside the
   adapter. Adjust `token_file` and run this in Bash:

   ```bash
   (
     set +x
     set -o pipefail
     token_file=/run/secrets/whatsapp-agent-token
     printf 'Authorization: Bearer %s\n' "$(<"$token_file")" |
       curl --fail --silent --show-error --max-time 20 --header @- \
         'https://api.whatsapp.com/agent/v1/updates?offset=0' |
       jq -er '[.entry[].changes[].value.messages[]?] |
         sort_by((.timestamp // 0) | tonumber) | last | .from'
   )
   ```

   The token is read by the shell builtin and piped to `curl --header @-`; it
   never enters `curl` arguments, the environment, history, or output. Only the
   chosen `from` is printed. If several setup messages or senders are present,
   confirm the returned value is the intended recent creator before using it.
   Copy the complete `from`, including the whole `user:` prefix. Do not
   substitute a phone number or an agent ID. If the feed was empty or
   ambiguous, repeat only this read-only lookup; never repeat a send.

A recipient can change after account re-registration or a number change. Repeat
the setup lookup, update the private `recipient_id`, and restart the companion.
The destination key and name remain stable in Core; only the local recipient
changes.

## Configure the companion

One configuration file is required: copy `configs/whatsapp.example.yaml` to
ignored `configs/whatsapp.yaml` for the default path, or pass another file with
`--config`. Keep the file private. Configure:

- `recipient_id`: the complete opaque `user:<id>` value from the setup lookup.
- Choose one token source: set `token_file` to a separate regular file (an
  optional trailing newline is allowed), or omit `token_file` and inject
  `WHATSAPP_AGENT_TOKEN` into the process environment from your secret manager.
  An explicit file takes precedence and never falls back to the environment,
  even if unreadable. An empty or malformed environment token fails startup.
  Do not put the token value in YAML, command arguments, or logs.
- `destination.key` and `destination.name`: the stable local key and display
  name that Core receives.

Keep `adapter_id` and `destination.key` stable: together they determine Core's
stable destination identity. Changing either creates a new destination and
leaves earlier attempt history under the old identity; changing only
`destination.name` updates its display name. The token is read once at startup,
so token rotation and any configuration change require restart. The recipient
ID and agent token stay local. Notification registration carries only the
destination key and name.

```sh
go run ./adapters/whatsapp/cmd/hearth-adapter-whatsapp --config configs/whatsapp.yaml
```

Process settings resolve flags > `HEARTH_ADAPTER_WHATSAPP_` environment > YAML >
defaults. Flags are `--config`, `--adapter-id`, `--nats-url`, `--log-level`,
`--log-format`; environment suffixes are `CONFIG`, `ADAPTER_ID`, `NATS_URL`,
`LOG_LEVEL`, `LOG_FORMAT`. The default `configs/whatsapp.yaml` is used only when
neither `--config` nor `HEARTH_ADAPTER_WHATSAPP_CONFIG` is set, and it must
exist. NATS defaults to `nats://127.0.0.1:4222`; logging defaults to info/text
and is not YAML configuration. The recipient, token-file path, and destination are
YAML-only. There is no token command-line flag.
Configuration and the selected credential are validated before a Session is claimed.
Serving starts before registration and healthy reporting. Healthy means ready
to serve, not a WhatsApp connectivity probe.

## Send behavior and limits

Each notification makes at most one POST to the fixed
`https://api.whatsapp.com/agent/v1/messages` endpoint with
`Authorization: Bearer <agent-token>`, `Content-Type: application/json`, and:

```json
{"messaging_product":"whatsapp","to":"user:<id>","type":"text","text":{"body":"..."}}
```

An optional title is rendered as the title, a blank line, then the message. The
shared notification limits are 256 code points for the title and 2000 for the
message, so the rendered body is at most 2258 code points (256 + 2 + 2000).
That is below the provider's documented 4096-character body maximum; the manual
does not define its counting algorithm, so only the shared code-point limits are
enforced. Incompatible text is rejected, never truncated or split. No reply
context or optional message fields are sent.

The provider allows 12 messages per rolling minute per agent. One send may be in
flight per instance. A concurrent send returns `not_sent`/`adapter_busy` instead
of waiting; there is no scheduler or queue. A provider 429 is surfaced as
`rejected`/`provider_rate_limited`; it is not retried. All sends respect the
absolute Core deadline. Redirects are never followed, and an ambiguous transport
failure or cancellation after submission is not retried.

A `200` response is accepted only when its complete, bounded JSON has exactly
one `messages` item with a nonempty `id` in `wamid.…` form, no whitespace or
control characters, and within Core's 256-character receipt limit. Malformed or
over-limit success is `unknown`/`invalid_response`. This receipt proves provider
acceptance, not delivery to, or display on, the handset.

An unavailable token source, or a token containing whitespace or control
characters, stops startup before the Session is claimed and logs the fixed
`token_unavailable` diagnostic. It does not log the token, path, recipient, or
raw error. A provider authentication refusal instead rejects that send and
leaves the process healthy. Provider response bodies are never logged or
returned.

Provider error classification uses only a complete, bounded response body,
documented numeric codes, and the exact documented field name:

| Provider response | Core outcome |
| --- | --- |
| `400`/`190`, `401`/`190`, or `403`/`131005` | `rejected`/`provider_forbidden` |
| `400`/`100` with `error.message` exactly `text.body` | `rejected`/`invalid_message` |
| Any other `400`/`100` | `rejected`/`provider_forbidden` |
| `400`/`131009` | `rejected`/`invalid_message` |
| `429`/`130429` | `rejected`/`provider_rate_limited` |
| `503`/`131016` in a complete bounded body | `rejected`/`provider_rejected` |
| `401` or `403` with another code | `rejected`/`provider_forbidden` |
| Other explicit `4xx` refusals | `rejected`/`provider_rejected` |
| `503` with an incomplete or oversized error body | `unknown`/`provider_error` |
| Redirects, `500`, and other uncertain failures | `unknown`/`provider_error` |
| Transport errors or cancellation after possible submission | `unknown`/`transport_error` |

An unknown outcome means submission may have occurred. It is not permission to
retry: a new attempt can duplicate the message. Inspect Core history and the
handset first.

## Deploy the companion

Use your own supervisor or container configuration with existing Core/NATS; no
Compose file is provided. The release image is
`ghcr.io/mholtzscher/hearth/hearth-adapter-whatsapp`. Pin a release tag in
production.

Copy [the config example](../../configs/whatsapp.example.yaml) to an
operator-managed `whatsapp.yaml`. Set `nats_url` to a reachable trusted-private
address: container localhost does not point at the host. Mount the config
read-only at `/etc/hearth/whatsapp.yaml` and pass
`--config /etc/hearth/whatsapp.yaml`. For environment-based deployments, omit `token_file` and inject
`WHATSAPP_AGENT_TOKEN` only into the adapter container. Treat access to
container environment inspection as access to the secret. Recreate the
container after rotating it. For file-based deployments, mount the token read-only at its
configured `token_file`, such as `/run/secrets/whatsapp-agent-token`, with
permissions that keep it readable by the process user. Neither private file
belongs in Git.

Allow outbound HTTPS to `api.whatsapp.com` and twenty seconds for termination to
cancel/join handlers and release the runtime. The companion needs no inbound
port, writable persistent volume, or delivery queue. A read-only filesystem and
no-new-privileges are supported. Restarting never replays sends; Core retains
attempt history.

## Run the native Blood Adapter

From the repository root, build for your Docker host (`linux/arm64` or
`linux/amd64`):

```sh
docker build --load -f blood/Dockerfile --target whatsapp -t hearth-whatsapp-blood:local .
```

Set `HEARTH_CONFIG_DIR` to the absolute path of your private configuration
directory. Prepare `whatsapp.yaml` from [the example](../../configs/whatsapp.example.yaml)
as described above. Replace `hearth` with your existing Docker network and
set `nats_url` to Core's trusted private broker on that network (for example,
`nats://nats:4222`). Put `whatsapp-agent-token` in the same directory and keep
the example's `token_file` path. To use `WHATSAPP_AGENT_TOKEN` instead, omit
`token_file` and replace the token mount with `-e WHATSAPP_AGENT_TOKEN`
after exporting the secret.

Allow UID 65532 to read the mounted files. The container needs no inbound
ports. Allow outbound HTTPS to the fixed host `api.whatsapp.com`.

If you export [Telemetry](telemetry.md#turn-telemetry-on), switch any
OTLP/protobuf settings to OTLP/HTTP JSON (`http/json`) for Blood. Pass each
required environment variable to `docker run` explicitly, for example
`-e OTEL_EXPORTER_OTLP_ENDPOINT -e OTEL_EXPORTER_OTLP_PROTOCOL`.

Pause sends and let active attempts finish. Record the destination ID and
keep the same `adapter_id` and `destination.key`. Disable automatic restart
and stop the Go instance before starting Blood.

```sh
docker run -d --name hearth-whatsapp-blood --network hearth \
  --read-only --user 65532:65532 --stop-signal SIGTERM --stop-timeout 20 \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/whatsapp.yaml,dst=/etc/hearth/whatsapp.yaml,readonly" \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/whatsapp-agent-token,dst=/run/secrets/whatsapp-agent-token,readonly" \
  hearth-whatsapp-blood:local --config /etc/hearth/whatsapp.yaml
```

Wait for a fresh heartbeat, healthy status, and the same destination ID in
Core before resuming sends. Readiness does not verify the token with WhatsApp.

To roll back, pause sends again and let active attempts finish. Run
`docker stop hearth-whatsapp-blood` and wait for exit. Restart Go with the
original settings and repeat the readiness checks. Neither restart replays
messages. Never resubmit an uncertain attempt to test recovery.

## Operator-only live smoke check

**Not executed as part of automated validation: sends a real WhatsApp message
and requires an operator-provided agent token and creator recipient.** Run Core
and this companion against the same trusted NATS, then:

1. Confirm the one-time setup poll has stopped and no fresh inbound message is
   being collected. The adapter does not poll.
2. Discover `GET /v1/notification-destinations`, locate the configured
   destination name, and keep its `ndst_` ID in a quoted shell variable.
3. Note the destination's existing attempt history. Submit one uniquely worded
   test message through Core:

   ```sh
   core=http://127.0.0.1:8080
   ndst_id=ndst_... # from the discovered destination
   unique="Hearth smoke $(date -u +%Y%m%dT%H%M%SZ)"
   jq -n --arg message "$unique" '{title:"Hearth smoke",message:$message}' |
     curl --fail --silent --show-error --max-time 20 \
       --request POST "$core/v1/notification-destinations/$ndst_id/notifications" \
       --header 'Content-Type: application/json' --data-binary @-
   ```

4. Record the returned `ntf_` ID, `accepted` status, and `wamid.…` receipt.
   Inspect `GET /v1/notifications/<ntf_id>` and destination-filtered history.
   Confirm the unique new attempt appears; if history already existed, compare
   with the pre-send list instead of expecting the destination's only attempt.
   Never record the token or the recipient ID in evidence.
5. Independently verify the message on the handset. The provider receipt proves
   acceptance, not handset delivery or display; record receipt and handset
   arrival as separate observations. Verify one message with that unique
   wording.
6. Restart the companion without sending again. Verify that the destination ID
   is unchanged, destination-filtered history contains the same pre-existing
   attempts plus the unique new attempt with no duplicate, and the handset still
   shows one matching message. No replay occurs.

An ambiguous outcome is not permission to retry. Inspect Core history and the
handset first; every new invocation creates a new attempt and may duplicate a
message. See [Core notifications](../reference/notifications.md) for outcome and
history details.
