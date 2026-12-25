# Discord notifications

`hearth-adapter-discord` is a stateless companion using the public Adapter SDK. Create
an **incoming webhook in an ordinary Discord text channel** you control. Forum
and media channels requiring threads are unsupported; the adapter never creates
webhooks, channels, or threads. Treat the entire URL as a credential.

Copy `configs/discord.example.yaml` to ignored `configs/discord.yaml`. Put the
full `https://discord.com/api/webhooks/<decimal-id>/<token>` URL in a separate
regular secret file (optional trailing newline), readable only by the operator
and process. Set `webhook_url_file` to that file, never put the URL in YAML,
flags, environment, logs, or registration. Versioned `/api/vN/webhooks/...` paths
are also accepted; userinfo, alternate hosts, fragments and query/thread settings
are rejected. The adapter adds `wait=true` itself.

```sh
go run ./adapters/discord/cmd/hearth-adapter-discord --config configs/discord.yaml
```

Process settings resolve flags > `HEARTH_ADAPTER_DISCORD_` environment > YAML > defaults.
Flags are `--config`, `--adapter-id`, `--nats-url`, `--log-level`, `--log-format`;
environment suffixes are `CONFIG`, `ADAPTER_ID`, `NATS_URL`, `LOG_LEVEL`,
`LOG_FORMAT`. The implicit `configs/discord.yaml` is optional; an explicit file
must exist. NATS defaults to `nats://127.0.0.1:4222`; logging defaults to info/text
and is not YAML configuration. Configure 1–64 destinations in YAML only.
Changes and secret rotation require restart.

Keep `adapter_id` and each local key stable: together they determine Core's
stable destination identity. Display-name or webhook changes preserve that ID.
Omitted routes are not deleted from Core's inventory; they become unavailable
until registered by the active runtime. Local configuration and all secrets are
validated before claiming a Session; serving starts before registration and
healthy reporting. Healthy means ready to serve, not a Discord connectivity
probe. Individual provider failures do not alter process health or crash Core.

Each invocation makes at most one POST, one embed, with mention parsing disabled.
Titles are optional (256 code points and 256 UTF-16 units); descriptions are
required (2000 code points, at most 4096 UTF-16 units). Incompatible text is
rejected, never truncated or split. HTTP 200 with a bounded decimal message ID
means accepted; its receipt proves provider acceptance, not human receipt.
Permanent refusals and 429 reject without sleeping/retrying. Server failures,
malformed successes and post-submission transport errors are unknown. Redirects
are never followed. All work respects the absolute Core deadline; shutdown
cancels and joins admitted handlers before releasing the Session.

In both Go and Blood, concurrent sends have no application queue, ordering
guarantee, or fixed concurrency cap. Blood opens a fresh HTTP/1.1 connection
for each POST and closes it afterward. While one webhook stalls, other
Notifications and Function invocations can reach Discord.

## Send through the Function API

The same Session also registers the `send_message` function, an alternative
invocation path over the identical webhook send. Discover it with
`GET /v1/adapters/discord-main/functions`, then invoke
`POST /v1/adapters/discord-main/functions/send_message/invocations` with the
discovered `catalog_revision` and
`{"destination":"<local-key>","text":"...","title":"..."}`; `destination` names
a configured local key and `title` is optional. The discovered input schema
lists the configured keys in `destination.enum`; use one of those values.
Notification destination display names are not accepted. Success returns
`{"destination":"<key>","receipt":"<discord-message-id>","status":"sent"}`.
Arguments and successful results are retained in Function history for thirty
days; see [Adapter functions](../reference/adapter-functions.md) for discovery, outcome,
and history details. The same no-retry rule applies: an ambiguous outcome is
not permission to retry, since a repeat creates another invocation and may
duplicate the message.

## Deploy the companion

Use your own supervisor or container configuration with existing Core/NATS;
no Compose file is provided. The Go release image is
`ghcr.io/mholtzscher/hearth/hearth-adapter-discord`. Pin a release tag in production.

Copy [the config example](../../configs/discord.example.yaml) to an
operator-managed `discord.yaml`. Set `nats_url` to a reachable trusted-private
address: container localhost does not point at the host. Mount the config
read-only at `/etc/hearth/discord.yaml` and pass `--config /etc/hearth/discord.yaml`.
Mount the separate webhook secret read-only at its configured `webhook_url_file`,
such as `/run/secrets/discord-household-webhook`. The
[non-secret example](../../deployments/discord-household-webhook.example) shows
the file shape. Restrict permissions but keep it readable by the process user.
Neither private file belongs in Git.

Allow outbound HTTPS to `discord.com` and twenty seconds for termination to
cancel/join handlers and release the runtime. The companion needs no inbound
port, writable persistent volume, or delivery queue. A read-only filesystem and
no-new-privileges are supported. Restarting never replays sends; Core retains
attempt history.

## Run the native Blood Adapter

Go is the default. You can switch Discord independently of other Adapters.
Build the image from the repository root:

```sh
docker build --load -f blood/Dockerfile --target discord -t hearth-discord-blood:local .
```

Set `HEARTH_CONFIG_DIR` to the absolute path of the directory containing
`discord.yaml` and `discord-household-webhook` on the host. Mount the YAML
that Go actually uses and keep the same destination keys and webhook files.
Use the container path `/etc/hearth/discord.yaml` for Blood's `--config`.

Check Go's flags and environment for overrides to `adapter_id`, `nats_url`,
and logging. Flags take precedence over environment variables. To preserve
each effective override, export the corresponding `HEARTH_ADAPTER_DISCORD_*`
variable and pass it before the image name with `-e` (for example,
`-e HEARTH_ADAPTER_DISCORD_ADAPTER_ID`).

Inside the container, `127.0.0.1` refers to the container itself. If Go's
NATS address is unreachable from the `hearth` network, pass
`-e HEARTH_ADAPTER_DISCORD_NATS_URL` with the variable set to a reachable
address for the same server, such as `nats://nats:4222`.

Mount one local regular file per webhook at its configured path. Each file
must fit in 4096 bytes, including any trailing newline. Blood reads these files
at startup without contacting Discord. Give the non-root container user
(UID 65532) read access to the YAML and each secret.

If you [enable telemetry](telemetry.md#turn-telemetry-on), switch from Go's
OTLP/HTTP protobuf to OTLP/HTTP JSON (`http/json`) for Blood. Pass each
`OTEL_*` variable explicitly to `docker run` with `-e`.

Pause sends and wait for outstanding requests to finish. Stop Go and wait
for it to exit before starting Blood. Never run both with the same `adapter_id`.

If the Blood container already exists and its image and configuration are
unchanged, run `docker start hearth-discord-blood` and skip `docker run`.
If either changed, remove the stopped container with
`docker rm hearth-discord-blood` before recreating it:

```sh
docker run -d --name hearth-discord-blood --network hearth \
  --read-only --user 65532:65532 --stop-signal SIGTERM --stop-timeout 20 \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/discord.yaml,dst=/etc/hearth/discord.yaml,readonly" \
  --mount "type=bind,src=$HEARTH_CONFIG_DIR/discord-household-webhook,dst=/run/secrets/discord-household-webhook,readonly" \
  hearth-discord-blood:local --config /etc/hearth/discord.yaml
```

To roll back, pause sends and wait for outstanding requests to finish.
Run `docker stop hearth-discord-blood` and wait for Blood to exit.
Restart Go with its original configuration, overrides, and secrets.

After either switch, check that Core lists the same destination IDs and a
callable `send_message` before resuming sends. Each new Session registers a
new `catalog_revision`. Rediscover it before invoking the Function. With the
same routes, Go and Blood produce the same `contract_fingerprint`.

## Operator-only A4 smoke check

**Not executed as part of automated validation: requires an operator-provided
test webhook.** Run Core and this companion against the same trusted NATS, then:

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
5. Restart the companion without sending again. Verify that the destination ID
   is unchanged, that destination-filtered history still shows exactly one
   attempt, and that the channel still shows exactly one matching message.

An ambiguous outcome is not permission to retry. Inspect Core history and the
channel first; every new invocation creates a new attempt and may duplicate a
message. See [Core notifications](../reference/notifications.md) for outcome/history details.
