# Product Direction

<!-- impeccable:product-schema 1 -->

**Status:** Evolving

## Platform

web

## Purpose

Hearth is a dependable home automation system. Useful household behavior is the primary goal; internal mechanisms must serve real household needs rather than justify a technology exercise.

## Audience

Hearth initially serves technical self-hosters. Each trusted deployment owns one household; version 1 does not model a separate Site or Home object. Making installation reproducible for other households matters, but multi-tenant hosting and one-deployment/many-home operation do not.

## Product boundary

Hearth aims to become a [functional replacement](../../GLOSSARY.md) for Home Assistant. The disposable Home Assistant migration adapter has been removed; native Adapters connect directly to their upstream systems. A household can still migrate Device by Device while retaining Home Assistant outside Hearth. Hearth may retain mature specialist protocol services rather than reimplementing their device protocols.

Hearth ships as one native `hearthd` daemon with first-party Adapters running in-process and a separate `hearth-web` container for the browser application. Internal delivery uses direct in-process handoffs; an external message broker is not part of the product.

## Positioning

Hearth combines native in-process Adapter ownership, typed Entity State and Commands, and retained execution evidence with an agent-first browser workflow. Conversation produces live views that the household can edit and explicitly save as independent dashboards. Home Assistant replacement means satisfying the household's required behavior, not matching its entire ecosystem.

## Operating Context

A technical self-hoster installs and operates `hearthd` and the separate `hearth-web` dashboard container on a trusted network. `hearthd` owns SQLite and the public HTTP, OpenAPI, MCP and event surfaces; `hearth-web` serves the dashboard and proxies same-origin requests to Core. External provider and specialist protocol systems remain operator-managed. Migration proceeds Device by Device while the household remains operational.

The primary browser workflow is conversation, generated live view, customization, and explicit dashboard save. Saved dashboards reopen independently of their originating conversations and display current data without another model request. Diagnostic tools are secondary navigation, not the primary household experience.

## Capabilities and Constraints

- Home provides the conversation workspace and live canvas. Generated views and manual edits remain drafts until explicitly saved. Hearth can change a selected draft's title, forecast periods, and chart window; other changes use the browser editor.
- Saved dashboards retain resource references, not captured readings. Rendering, refreshing, or saving a dashboard must not execute device Commands; only a household member's gesture on a control sends one.
- View cards show readings, trends, ranges, and charts, and some cards offer controls. Controls derive from Entity support. An Entity type without a card control is a current limitation, not a product non-goal. The [card catalog](../reference/dashboards.md) lists which cards control which Entity types.
- Core exposes HTTP and MCP interfaces for inspection and supported actions. `hearthd` serves the HTTP API, `/docs`, schema and OpenAPI documents, MCP and server-sent events. The household Agent uses the shared MCP catalog for those actions and a native tool for dashboard authoring. The separate `hearth-web` container serves the single-page dashboard and proxies those paths; `hearthd` does not serve the SPA.
- Automations support Triggers, Conditions, and ordered Steps, with retained execution history. Commands distinguish admission, dispatch, and observed satisfaction; acceptance alone does not establish a physical outcome.
- The current HTTP API has no authentication. Deployment remains limited to loopback or a trusted private network; public exposure is unsupported. Any remote access requires an operator-managed trusted network or external authentication proxy.
- Canonical terminology comes from the [glossary](../../GLOSSARY.md). In particular, State, Entity availability, Adapter health, and Command outcome are distinct facts.

Current browser behavior and dashboard limitations are documented in [Agent-first dashboards](../reference/dashboards.md). Technical contracts and implementation details remain in their owning specifications and guides.

## Evidence on Hand

- [Agent-first dashboards](../reference/dashboards.md) documents the implemented conversation, draft, save, live-data, and compatibility contracts.
- [The web application](../../web/src/app.tsx) implements Home, Dashboards, and secondary Development navigation in the separate `hearth-web` container. Its stack is React, TypeScript, and Vite.
- [The README](../../README.md) documents adapter coverage, setup, agent behavior, and feature-specific validation limits.
- [The simulator configuration](../../configs/scripted.simulator.yaml) supplies simulated Devices and fault scenarios for explicitly configured `kind: simulator` instances. Simulation is not evidence of physical-device behavior.

## Product Principles

- Prioritize useful, dependable household behavior over technology demonstrations or broad ecosystem parity.
- Keep the household operational during migration, remove the Home Assistant dependency when migration is complete, and keep the daemon self-contained without an external message broker or replay log.
- Make conversation the primary browser workflow while allowing explicitly saved dashboards to work independently of conversation and model requests.
- Preserve explicit intent and truthful evidence: a draft is not a save, a reading is not a requested value, and an accepted action is not proof of its physical outcome.

## Explicit non-goals

- Reimplement mature radio or device protocol stacks merely to remove a dependency.
- Build a multi-tenant hosted control plane.
- Operate several unrelated households from one deployment.
- Require an external message broker or historical replay for internal delivery, or serve the browser SPA from `hearthd`.
- Pursue broad Home Assistant ecosystem parity before satisfying concrete household needs.
