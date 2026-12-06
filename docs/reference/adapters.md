# Adapters

Adapter management reads and retirement are available over HTTP and MCP. Adapter
runtime claim, heartbeat and release belong to the SDK and NATS; see
[Adapter Functions](adapter-functions.md) for the Function operations on the same
resource and [Adapter health projection](../architecture/adapter-health-projection.md)
for how health becomes Entity availability.

## List and detail

`GET /v1/adapters` and MCP `list_adapters` page Adapter instances by ID. Each item
carries the Adapter ID and its current health; the HTTP item also carries the
runtime evidence. `GET /v1/adapters/{adapter_id}` and MCP `get_adapter` return one
Adapter, retired or not.

Both lists hide retired Adapters by default. Pass `include_retired=true` (HTTP
query parameter) or `include_retired: true` (MCP argument) to list them too. The
cursor is the last returned Adapter ID, so a page can end before or after a
retired ID without skipping or repeating an Adapter. The dashboard Adapters page
never sends the parameter, so retired Adapters drop out of it.

A retired Adapter has `retired_at`, an RFC 3339 UTC timestamp, on its list item and
its detail. The field is absent for an Adapter that is not retired, so those
bodies are unchanged. Health history and Function invocations of a retired
Adapter stay readable.

## Retire

`DELETE /v1/adapters/{adapter_id}` (operation `retire-adapter`) and MCP
`retire_adapter` set `retired_at`. Nothing is deleted: runtimes, health
transitions, health heads, the Function catalog and invocations stay as they are,
and Function invocations still expire under the existing thirty-day retention.
The Hearth Agent can discover `retire_adapter` through `tool_search` like any
other management tool and calls it without a confirmation step.

Retirement succeeds only when the Adapter exists, is offline, owns nothing and
has no running Function invocation:

| Condition | HTTP | MCP |
| --- | --- | --- |
| Success | 204 with no body | Receipt `{adapter_id, retired_at, retired: true}` |
| Adapter retired earlier | 204; the original `retired_at` stays | The same receipt with the original `retired_at` |
| Invalid Adapter ID | 400 | `invalid_adapter_id` |
| Unknown Adapter | 404 | `adapter_not_found` |
| Active runtime, or any runtime without `ended_at` | 409 problem with `code: adapter_online` | `adapter_online` |
| Any Binding or Entity mapping, including a Device with no Entities | 409 problem with `code: adapter_owns_devices` | `adapter_owns_devices` |
| A Function invocation with status `running` | 409 problem with `code: adapter_function_running` | `adapter_function_running` |

The 409 body is an `application/problem+json` document whose `code` is one of the
three values above. The ownership check happens first, so an Adapter that owns
Devices reports `adapter_owns_devices` even while online. Remove an Adapter's
Devices before retiring it. The same check runs first for an Adapter that is
already retired, so one that now owns Devices returns 409 `adapter_owns_devices`
rather than 204.

Retirement changes no health. The retired Adapter keeps its last health, which is
usually `unhealthy` with `hearth.heartbeat_expired`. The health supervisor, the
health outbox and the Devices health projection ignore `retired_at`.

## Revive

A claim of a retired Adapter ID clears `retired_at` inside the claim transaction.
The Adapter reappears in the default list with its earlier health history, and
its health revisions continue. The claim contract and the SDK are unchanged, so
restarting the process is the only way to undo a retirement. There is no
`restore_adapter` operation. Function calls to a retired Adapter fail with
`adapter_unavailable` because the Adapter has no active runtime.

## Ownership race

Devices owns the Binding and mapping tables. The retire operation reads their
counts through the Devices repository in one query, and then runs the Adapters
transaction that checks runtimes and invocations and sets `retired_at`. The two
steps do not share a transaction. Between them, a claim, a Binding registration
and a lease expiry could all complete, which needs more than the fifteen second
lease grace inside one request. If that happens the Adapter owns a Device and is
hidden from the default list. The Device keeps working, and the next claim of the
Adapter ID revives the Adapter. Core accepts this race rather than adding a
cross-module transaction.

## Downgrade

Migration `00035_adapter_retirement.sql` adds the nullable `retired_at` column.
Its Down step drops the column, which forgets every retirement.
