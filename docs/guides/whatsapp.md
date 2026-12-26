# WhatsApp notifications

The `hearthd` daemon includes the WhatsApp Adapter. Each configured Adapter
entry serves one WhatsApp agent and one opaque creator recipient. It registers
one notification destination and never registers Devices, Commands, or
Functions.

The WhatsApp Agent Platform is limited by country and account. See the
[WhatsApp Help Center entry](https://faq.whatsapp.com/1050934623978152), which
links the official developer manual (pp. 3–6, 9, 25–28) used for the setup,
limits, and response behavior below. These chats are **not end-to-end
encrypted**. Use this channel only for non-sensitive household notifications
that the recipient has opted into, never as the sole channel for a critical
alert.

The Adapter has no runtime inbound path, poller, messaging SDK, queue, invite or
receipt collection, media, template, or enrollment UI. One setup poll is
performed manually outside the Adapter; the Adapter only sends.

## Create the agent and obtain the creator ID

These steps are **operator-only**. The manual commands below call WhatsApp with
your agent token; do not run them in automated validation.

1. In WhatsApp, open **Settings → Agents** and create one agent for this
   household.
2. Open the agent chat, then **Chat Info → API key** to copy the API key. The
   key is also shown when the agent is created. Store it in a separate regular
   secret file readable only by the operator and daemon process; never put it in
   YAML, a URL, a command argument, logs, or this repository.
3. From the creator's handset, send one setup message to the agent. This is the
   only inbound message used.
4. After the message has been sent, read the updates feed once outside the
   Adapter. Adjust `token_file` and run this in Bash:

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
the setup lookup, update the private `recipient_id` in the daemon configuration,
and restart the daemon. The destination key and name remain stable in Core; only
the local recipient changes.

## Configure the daemon

Copy [the config example](../../configs/whatsapp.example.yaml) to a private
daemon configuration file, such as `configs/whatsapp.yaml`, or copy its
`adapters` entry into your existing `configs/hearthd.yaml`. Keep the file
private. Under `settings`, configure:

- `recipient_id`: the complete opaque `user:<id>` value from the setup lookup.
  It must start with `user:`, have content after the prefix, and contain no
  whitespace or control characters.
- Exactly one token source. Set `token_file` to a separate regular file with
  optional trailing newline, at most 4096 bytes, or set `token_env` to the name
  of an environment variable holding the token. Both or neither fails startup.
  An environment token must be nonempty and contain no whitespace or control
  characters, including a trailing newline. Do not put the token value in YAML,
  command arguments, or logs.
- `destination.key` and `destination.name`: the stable local key, a lowercase
  slug of at most 63 characters, and display name, 1–200 trimmed characters,
  that Core receives.

Keep `adapter_id` and `destination.key` stable: together they determine Core's
stable destination identity. Changing either creates a new destination and
leaves earlier attempt history under the old identity; changing only
`destination.name` updates its display name. The token is read once at startup,
so token rotation and any configuration change require a daemon restart. The
recipient ID and agent token stay local. Notification registration carries only
the destination key and name.

Adapter entries and `settings` are YAML-only. Household settings resolve from
CLI flags, `HEARTHD_` environment variables, YAML, then defaults; an explicit
`--config` path must exist. There are no Adapter-specific CLI flags or
environment overrides; `token_env` only names the environment variable that
holds the token. The daemon validates configuration and the selected token
source before starting any Adapter worker. The Adapter registers the
destination, reports healthy, and then serves. Healthy means ready to serve,
not a WhatsApp connectivity probe.

Supply the household Agent provider credential through your supervisor or
secret manager. The example selects OpenAI and needs `HEARTH_OPENAI_API_KEY`.
Keep Agent keys out of YAML and command arguments.

```sh
mise run blood-build
.data/blood-hearthd/bin/hearthd --config configs/whatsapp.yaml --create
```

Use `--create` only when `sqlite_path` does not exist yet; omit it on every
later start. Run the daemon in the foreground under your supervisor. SIGINT or
SIGTERM cancels an active send, joins Adapter workers, and closes SQLite. A
failed or stalled Adapter worker is fenced offline and requires a daemon
restart.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `kind` | Literal `whatsapp` |
| `adapter_id` | Stable subject-safe slug; unique among configured Adapters |
| `settings.recipient_id` | Complete opaque `user:<id>`; no whitespace or control characters |
| `settings.token_file` or `settings.token_env` | Exactly one token source; private regular file or environment variable name |
| `settings.destination.key` | Stable local destination key; lowercase slug, at most 63 characters |
| `settings.destination.name` | Trimmed display name, 1–200 characters |

## Send behavior and limits

Each notification makes at most one POST to the fixed
`https://api.whatsapp.com/agent/v1/messages` endpoint with
`Authorization: Bearer <agent-token>`, `Content-Type: application/json`, and:

```json
{"messaging_product":"whatsapp","to":"user:<id>","type":"text","text":{"body":"..."}}
```

An optional title is rendered as the title, a blank line, then the message. The
shared notification limits are 256 code points for the title and 2000
nonblank message code points, so the rendered body is at most 2258 code points
(256 + 2 + 2000). That is below the provider's documented 4096-character body
maximum; the manual does not define its counting algorithm, so only the shared
code-point limits are enforced. Incompatible text is rejected, never truncated
or split. No reply context or optional message fields are sent.

The provider allows 12 messages per rolling minute per agent. One send may be in
flight per configured WhatsApp Adapter entry. A concurrent send returns
`not_sent`/`adapter_busy` instead of waiting; there is no scheduler or queue. A
provider 429 is surfaced as `rejected`/`provider_rate_limited`; it is not
retried, and `Retry-After` does not change the outcome. All sends respect the
absolute Core deadline. Each attempted POST stops at the earlier of that
deadline and ten seconds from starting, opens a fresh HTTP/1.1 connection, never
reuses a connection, and never follows redirects. An ambiguous transport failure
or cancellation after submission is not retried.

A `200` response is accepted only when its complete, bounded JSON has exactly
one `messages` item with a nonempty `id` in `wamid.…` form, no whitespace or
control characters, within Core's 256-character receipt limit, and not
containing the agent token. Malformed or over-limit success is
`unknown`/`invalid_response`; a read failure after `200` is
`unknown`/`transport_error`. This receipt proves provider acceptance, not
delivery to, or display on, the handset.

An unavailable token source, both or neither token source, a malformed token, or
an invalid recipient stops startup before any Adapter worker starts. Startup
prints a fixed configuration diagnostic without the token, path, recipient, or
raw error. A provider authentication refusal instead rejects that send and
leaves the process healthy. Provider response bodies are never logged or
returned.

Provider error classification uses only a complete, bounded response body,
documented numeric codes, and the exact documented field name:

| Provider response | Core outcome |
| --- | --- |
| Any `401` or `403` | `rejected`/`provider_forbidden` |
| `400` with complete bounded body code `190`, or code `100` other than the exact message case below | `rejected`/`provider_forbidden` |
| `400` with code `100` and `error.message` exactly `text.body` in a complete bounded body | `rejected`/`invalid_message` |
| `400` with code `131009` in a complete bounded body | `rejected`/`invalid_message` |
| Any `429` | `rejected`/`provider_rate_limited` |
| `503` with code `131016` in a complete bounded body | `rejected`/`provider_rejected` |
| Other explicit `4xx` refusals, including malformed `400` bodies | `rejected`/`provider_rejected` |
| `503` with incomplete, oversized, or nonmatching error body, `500`, redirects, and other uncertain failures | `unknown`/`provider_error` |
| Transport errors or cancellation after possible submission | `unknown`/`transport_error` |

An unknown outcome means submission may have occurred. It is not permission to
retry: a new attempt can duplicate the message. Inspect Core history and the
handset first.

## Run and supervise

Use your own supervisor with the single `hearthd` daemon; no separate WhatsApp
process, broker, or Compose file is involved. The
Adapter needs outbound HTTPS to `api.whatsapp.com`. It needs no inbound port or
delivery queue; the daemon owns SQLite and retains attempt history.

For file-based deployments, keep the configuration and token file private and
readable by the daemon process user. For environment-based deployments, inject
the token only into the daemon process; treat access to process environment
inspection as access to the secret. Recreate or restart the daemon after
rotating the token. Neither private file belongs in Git. Shutdown cancels and
joins an active send before the daemon exits. Restarting never replays sends.

## Operator-only live smoke check

**Not executed as part of automated validation: sends a real WhatsApp message
and requires an operator-provided agent token and creator recipient.** Run the
daemon with the WhatsApp Adapter configured, then:

1. Confirm the one-time setup poll has stopped and no fresh inbound message is
   being collected. The Adapter does not poll.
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
6. Restart the daemon without sending again. Verify that the destination ID
   is unchanged, destination-filtered history contains the same pre-existing
   attempts plus the unique new attempt with no duplicate, and the handset still
   shows one matching message. No replay occurs.

An ambiguous outcome is not permission to retry. Inspect Core history and the
handset first; every new invocation creates a new attempt and may duplicate a
message. See [Core notifications](../reference/notifications.md) for outcome and
history details.

Synthetic tests under `blood/adapters/whatsapp/src` cover token and recipient
validation, text limits, timeout and single-flight behavior, response
classification, and receipt handling. The isolated public journey
`scripts/blood-journey --case whatsapp` enforces a fresh HTTP/1.1 connection
per attempt and exercises single-flight busy handling, redirect refusal,
ambiguous loss, rate limiting, recovery, and shutdown against a local HTTPS
fixture.
