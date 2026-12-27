# Discord notifications

The `hearthd` daemon includes the Discord Adapter. It sends one-off messages
through Discord incoming webhooks for notification destinations and the
`send_message` Function. Create an **incoming webhook in an ordinary Discord
text channel** you control. Forum and media channels requiring threads are
unsupported; the Adapter never creates webhooks, channels, or threads. Treat the
entire URL as a credential.

## Configure and run

1. Copy [the config example](../../configs/discord.example.yaml) to a private
   daemon configuration file, such as `configs/discord.yaml`, or copy its
   `adapters` entry into your existing `configs/hearthd.yaml`. Add one or more
   destinations under `settings.destinations`.
2. Put the full
   `https://discord.com/api/webhooks/<decimal-id>/<token>` URL in a separate
   regular private secret file, at most 4096 bytes, with optional trailing
   newline, readable only by the operator and daemon process. Set `webhook_url_file` to that file, or
   name an environment variable holding the URL in `webhook_url_env`. Specify
   exactly one; both or neither fails startup. Never put the URL in a YAML
   value, flags, logs, or registration. Versioned `/api/vN/webhooks/...` paths
   are also accepted; userinfo, alternate hosts, fragments, and query or thread
   settings are rejected. The Adapter adds `wait=true` itself.
3. Supply the household Agent provider credential through your supervisor or
   secret manager. The example selects OpenAI and needs
   `HEARTH_OPENAI_API_KEY`. Keep Agent keys out of YAML and command arguments.
4. Build and start the daemon from the repository root:

   ```sh
   mise run blood-build
   .data/blood-hearthd/bin/hearthd --config configs/discord.yaml --create
   ```

   Use `--create` only when `sqlite_path` does not exist yet; omit it on every
   later start. Run the daemon in the foreground under your supervisor. SIGINT
   or SIGTERM cancels active transfers, joins Adapter workers, and closes
   SQLite. Restart the daemon to apply configuration changes or secret rotation.
   A failed or stalled Adapter worker is fenced offline and requires a daemon
   restart.

Adapter entries and destinations are YAML-only. Household settings resolve from
CLI flags, `HEARTHD_` environment variables, YAML, then defaults; an explicit
`--config` path must exist. The daemon validates configuration and secret
references before starting Adapter workers; the Discord worker also validates
each webhook before registering it.

Configuration fields are:

| Field | Requirement |
| --- | --- |
| `kind` | Literal `discord` |
| `adapter_id` | Stable, unique among configured Adapters. Must match `[a-z0-9][a-z0-9_-]{0,62}`. |
| `settings.destinations` | 1–64 local destination entries |
| `settings.destinations.<key>` | Local key, a lowercase slug of at most 63 characters |
| `...name` | Trimmed display name, 1–200 characters |
| `...webhook_url_file` or `...webhook_url_env` | Exactly one secret reference per destination |

Keep `adapter_id` and each local key stable: together they determine Core's
stable destination identity. Display-name or webhook changes preserve that ID.
Omitted routes are not deleted from Core's inventory; they become unavailable
until registered by the active runtime. The Discord worker registers
destinations and the Function catalog, reports healthy, then serves. Healthy
means ready to serve, not a Discord connectivity probe. Provider send failures
do not alter Adapter health or stop the daemon.

## Send behavior and limits

Each notification send or `send_message` invocation makes at most one POST with
one embed and mention parsing disabled. Titles are optional (256 code points and
256 UTF-16 units); descriptions are required and nonblank (2000 code points, at
most 4096 UTF-16 units). Incompatible text is rejected, never truncated or
split.

HTTP 200 with a decimal message ID of at most 256 characters in a complete,
bounded response body means accepted. Its receipt proves provider acceptance,
not human receipt. Permanent refusals and 429 reject without sleeping or
retrying. Server failures, malformed successes, and post-submission transport
errors are unknown. Redirects are never followed.

Concurrent notification sends and Function invocations progress together behind
a slow transfer. There is no waiting queue, ordering guarantee, or fixed
concurrency cap. Each attempt stops at the earlier of the absolute Core deadline
and ten seconds from starting; a response at or past that cutoff is recorded as
`unknown`/`transport_error`.

## Send through the Function API

The same Adapter also registers the `send_message` function, an alternative
invocation path over the identical webhook send. Discover it with
`GET /v1/adapters/discord-main/functions`, then invoke
`POST /v1/adapters/discord-main/functions/send_message/invocations` with the
discovered `catalog_revision` and
`{"destination":"<local-key>","text":"...","title":"..."}`; `destination` names
a configured local key and `title` is optional. The discovered input schema
lists the configured keys in `destination.enum`; use one of those values.
Notification destination display names are not accepted. The Function catalog
advertises a 10-second timeout. Success returns
`{"destination":"<key>","receipt":"<discord-message-id>","status":"sent"}`.
Arguments and successful results are retained in Function history for thirty
days; see [Adapter functions](../reference/adapter-functions.md) for discovery,
outcome, and history details. The same no-retry rule applies: an ambiguous
outcome is not permission to retry, since a repeat creates another invocation
and may duplicate the message.

## Run and supervise

Use your own supervisor with the single `hearthd` daemon; no separate Discord
process, broker, or Compose file is involved. The daemon
needs outbound HTTPS to `discord.com`; the Discord Adapter needs no inbound port
or writable persistent storage. The daemon owns SQLite and retains attempt
history. Shutdown cancels and joins active transfers before the daemon exits.
Restarting never replays sends.

## Operator-only A4 smoke check

**Not executed as part of automated validation: requires an operator-provided
test webhook.** Run the daemon with the Discord Adapter configured, then:

1. Discover `GET /v1/notification-destinations` and locate Household alerts.
2. Submit exactly one uniquely worded test message:

   ```sh
   curl -X POST http://127.0.0.1:8080/v1/notification-destinations/<ndst_id>/notifications \
     -H 'Content-Type: application/json' \
     -d '{"title":"Hearth smoke","message":"Operator test: replace with unique timestamp"}'
   ```

3. Record the returned `ntf_` ID, `accepted` status and decimal receipt.
   Inspect `GET /v1/notifications/<ntf_id>` and destination-filtered history.
4. Verify **exactly one** matching message in Discord, with that message ID
   (enable Developer Mode to copy its ID). Record time, release, destination ID,
   attempt ID and matching receipt; never record the webhook URL.
5. Restart the daemon without sending again. Verify that the destination ID
   is unchanged, that destination-filtered history still shows exactly one
   attempt, and that the channel still shows exactly one matching message.

An ambiguous outcome is not permission to retry. Inspect Core history and the
channel first; every new invocation creates a new attempt and may duplicate a
message. See [Core notifications](../reference/notifications.md) for outcome/history details.

Synthetic tests under `blood/adapters/discord/src` cover URL validation, payload
limits, response classification, and concurrent sends. The isolated public
journey `scripts/blood-journey --case discord` exercises notification and
Function concurrency and shutdown against a local HTTPS fixture.
