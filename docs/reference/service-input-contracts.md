# Service input error contracts

Devices, Adapters, and other Core services validate independently callable entry
points. HTTP and MCP validation does not replace those checks. Typed SDK identities
such as `sdk.DeviceId`, `sdk.EntityId`, `sdk.CommandId`, `sdk.DestinationId`,
`sdk.InvocationId`, `sdk.FunctionKey`, and `sdk.Revision` are parsed at boundaries
and passed as constructed values. String-keyed entry points still validate their
own keys. Operation-specific errors own distinctions current callers use; there is
no universal invalid-identity sentinel or requirement that every parse error
acquire one.

## Scoped classes

| Entry point | Invalid input contract |
| --- | --- |
| Device, Entity, and Command direct reads; Entity enablement | Malformed typed identities fail at `sdk.*.parse` before storage. Missing resources retain their not-found outcomes. Collection limits outside 1..200 return `StorageError.InvalidInput`. |
| Device and Entity metadata patches | `MetadataError.InvalidPatch` covers an empty patch, a malformed name, Area ID or tag ID, more than 32 distinct tags, an assigned Label of the wrong kind, and one Label ID used as both Area and Tag. An assigned Label that does not exist returns `MetadataError.LabelNotFound`; edited Label IDs are checked in sorted order after the overlap check. Missing targets return `DeviceNotFound` or `EntityNotFound`; `Storage` and `Indeterminate` stay distinct. HTTP PATCH maps `InvalidPatch` and assigned-Label `LabelNotFound` to 400 `invalid metadata patch`. |
| Label catalog writes | `MetadataError.InvalidLabel` covers malformed ID or name; `LabelNotFound`, `LabelNameConflict`, and `LabelLimitReached` cover facts checked in the write transaction. The catalog cap is 200 labels across both kinds. |
| Device and Entity collection queries | `StorageError.InvalidInput` covers a page limit outside 1..200. `list_entities` also returns it when a filtered Label ID does not exist. Cursor shape and ownership are validated by the HTTP/API layer before the service call. |
| Entity Label selector | HTTP validates Label ID count up to 8, canonical Label ID shape, Entity type count up to 16, and known Entity types before calling `core.devices.list_entities`. The service returns `StorageError.InvalidInput` when a well-formed filtered Label does not exist. |
| Adapter management reads and history | `get_adapter` validates the slug with `valid_adapter_id` (the `sdk.FunctionKey` grammar) before storage and returns `InstanceError.InvalidId` for bad shape or `NotFound` for a missing instance. `list_adapters` returns `InstanceError.InvalidPage` for an invalid limit, cursor, or retired-filter mismatch. `list_adapter_health_history` returns `InstanceError.InvalidPage` for an invalid slug, limit, or cursor and `NotFound` for a missing instance. |
| Function discovery, invocation, and history | Invalid adapter shape returns `DiscoveryError.InvalidAdapter`; missing Adapter or Function returns `AdapterNotFound` or `FunctionNotFound`. `start_invocation` returns `InvocationError.InvalidArguments` for schema-invalid input, `CatalogChanged`, `AdapterUnavailable`, `DeadlineExpired`, or `IdConflict`. Invocation list filters return `InvocationError.InvalidFilter`; missing invocation returns `NotFound`. |
| Notification input and history | `start` returns `Error.InvalidInput` for malformed attempt identity or invalid title/message, `DestinationNotFound` for a missing destination, and `AttemptIdConflict` for a reserved identity collision. `get_attempt` returns `InvalidInput` or `AttemptNotFound`; list limits outside 1..200 return `InvalidInput`. Destination reads return `DestinationNotFound`. |
| History and state-change queries | `query_history` returns `HistoryQueryError.InvalidQuery`, `QueryLimit`, `ValueType`, `UnsupportedSource`, or `EntityNotFound`. `query_state_changes` returns `ChangeError.Range`, `Field`, `Bucket`, `BucketLimit`, `RowLimit`, `ValueType`, `Unsupported`, `Missing`, `Canceled`, or `Storage`. |

Missing canonical resources retain their not-found identities. Operational, context,
and storage failures retain their original `StorageError` or module error; do not
translate an unknown failure into invalid input by inspecting text. Direct callers
needing a shape-specific branch can run `sdk.*.parse`, `valid_label_id`,
`valid_adapter_id`, or the notification `valid_id` first. The service still
rechecks safety, and persistence checks remain enforced independently.

## Current consumers

- HTTP handlers parse path, parent, and filter identities before service calls;
  MCP typed arguments and SDK schemas validate independently. They retain their
  intentional protocol-specific statuses and result shapes. Service validation
  creates no new public status or code. MCP modeled validation failures contain
  matching JSON text and structured content; see
  [MCP failure contracts](mcp-errors.md).
- Automation Command reconciliation reads by the retained validated Command ID.
  `StepEffect.reconcile` treats a missing row with a recorded `NoCommand`
  outcome as resolved, otherwise leaves progress `Pending`, and treats conflict
  and invalid transition as `Unresolved`; storage failure propagates to the Run
  owner. It does not redispatch. Effect admission keeps actionable `NoCommand`
  reasons distinct from `Unverified`.
- Devices registration and owned-mapping reads validate the Adapter runtime route
  in `write_route` or `registration_active` before service use. The service
  rechecks the active runtime in its transaction and returns typed `Closed`,
  `StaleGeneration`, `InvalidMapping`, or `InvalidCursor` outcomes. Missing
  Adapter and operational failures keep their distinct handling.
- Adapter entry points and the Core writer validate generation and deadline before
  calling services. Core services recheck Adapter, runtime, Entity, revision, and
  availability facts against current transactional data. Expected stale, closed,
  and expired failures keep their typed outcomes; unexpected errors do not gain a
  new reply policy.

## Verification boundary

Service tests use real temporary SQLite databases and check that malformed
identities fail before storage, while canonical identities retain missing,
conflict, and storage identities. Adapter edge cases use the same public parser as
the service guard: `sdk.FunctionKey.parse`, `valid_label_id`,
`valid_adapter_id`, or `valid_id`. Existing page, patch, owner-scope, real-SQLite,
and HTTP/MCP suites retain their own complete matrices. These tests pin a latent
internal consistency contract; they do not establish a new public endpoint
regression, since those entry points already validate identities.
