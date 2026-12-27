# Hearth dashboard development

The React dashboard is the household workspace and Core inspection UI. For product behavior, use the [documentation index](../docs/README.md), not a second API or page catalog here. All commands below run from the repository root.

## Run locally

Install [Mise](https://mise.jdx.dev/), then:

```sh
mise install
HEARTH_OPENAI_API_KEY=synthetic mise run simulator-start
```

`mise run simulator-start` builds `hearthd` and starts the `sim-core` and `sim-web` daemons on loopback. `sim-core` runs `configs/scripted.simulator.yaml` with scripted Devices; `sim-web` serves the dashboard and proxies Core through `HEARTHD_URL`. Use the printed worktree-local web URL.

`configs/scripted.simulator.yaml` sets the Agent base URL to loopback `https://127.0.0.1:1` and configures no model, so the stack does not contact a model provider. Core still requires its default OpenAI provider credential at startup; set `HEARTH_OPENAI_API_KEY` to a synthetic value such as `synthetic` before starting. Keep real credentials out of the browser. See [Core setup](../README.md#try-it-with-simulated-devices) and [provider compatibility](../docs/reference/agent-skills.md). Stop the managed stack with `mise run simulator-stop`.

To use an already running Core, set the proxy target to its URL:

```sh
HEARTHD_URL=http://127.0.0.1:8080 mise run web-dev
```

Open `http://127.0.0.1:5173`. Leave the toolbar's base URL empty to use Vite's same-origin proxy for `/v1`, `/healthz`, `/readyz`, and `/openapi.json`. The Core API has no authentication or CORS headers. Keep it on loopback or a trusted private network. A toolbar override is stored in `localStorage`, but cross-origin browser reads fail without CORS; an override needs a same-origin deployment, not merely a reachable Core.

## Remote access through Tailscale

The managed dev server binds loopback. Instead of widening its bind:

```sh
mise run web-dev
tailscale serve --bg --http=8088 http://127.0.0.1:5173
```

Use `http://<machine>.<tailnet>.ts.net:8088/`, or `--https=443` for TLS. Vite allowlists this machine's tailnet names when `tailscale` is on `PATH`. For another hostname, set `HEARTH_ALLOWED_HOSTS=host.example,.suffix.example`; a leading dot allows the suffix. Only the dashboard port needs exposure because the proxy reaches Core server-side. Every device permitted by tailnet ACLs can use the unauthenticated dashboard and API.

## Develop and verify UI

Follow [Storybook development](../docs/guides/storybook.md) for synthetic, credential-free component work, MCP discovery, and browser verification. Follow [coding standards](../CODING_STANDARDS.md#dashboard-design-system) and [design intent](../DESIGN.md) when changing UI.

```sh
mise run web-fix
mise run web-check
mise run --skip-deps web-test
mise run web-build
```

Review safe fixes before rerunning checks. Ultracite's default rules apply; build output, dependencies, and the generated MSW worker are excluded. Use [the testing guide](../docs/guides/testing.md) for final validation.

### Automation editor safety

Edit Automations on their household page. Review Hearth’s suggestions on the canvas. **Duplicate** opens an unsaved copy with automatic Runs off. **Save** persists a draft. The header’s On/Off switch immediately updates the saved definition when there are no pending edits. External HTTP/MCP CRUD is unchanged. The exact-JSON inspector preserves untouched literal/expression tokens, including large integers, but cannot guarantee that a model reproduces original literals. Core rechecks current support on save.

Failed saves keep the draft. Conflicts offer reload or explicit save-as-new; ambiguous creation is never automatically retried. Check the library before another creation. Referenced children are read-only previews of their current definitions. Editing a draft does not execute or simulate it; use retained Run/Skip detail for execution evidence.

## Container deployment

Releases publish `ghcr.io/mholtzscher/hearth/hearth-web:<tag>`. The separate `hearth-web` static nginx image serves the dashboard and proxies Core server-side; `hearthd` does not serve the SPA:

```sh
mise run web-docker-build
docker run --rm -p 8081:80 -e HEARTHD_URL=http://hearthd:8080 hearth-web:dev
```

Nginx renders its configuration when the container starts. Set `HEARTHD_URL` to the Core URL (default `http://127.0.0.1:8080`); its hostname must resolve when nginx starts. The image proxies `/v1`, `/mcp`, `/openapi`, `/schemas`, `/docs`, `/api`, `/agent`, `/healthz`, and `/readyz`, and returns 404 for `/mcp.json` and `/contracts`.

## Device Facts

Open `/device-facts` to watch live server-sent events from `GET /v1/debug/device-facts/stream`. Core sends a gap on every connection and when the stream buffer overflows. The stream resumes with new facts only. Missed facts are never replayed.
