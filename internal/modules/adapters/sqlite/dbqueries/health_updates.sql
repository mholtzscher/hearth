-- name: GetHealthHead :one
SELECT adapter_id, CAST(CASE WHEN typeof(revision) = 'integer' THEN revision ELSE 0 END AS INTEGER) AS revision,
snapshot_json, traceparent, tracestate
FROM adapter_health_heads WHERE adapter_id = ?;

-- name: UpsertHealthHead :exec
INSERT INTO adapter_health_heads (adapter_id, revision, snapshot_json, traceparent, tracestate)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(adapter_id) DO UPDATE SET revision = excluded.revision,
snapshot_json = excluded.snapshot_json, traceparent = excluded.traceparent, tracestate = excluded.tracestate;

-- name: InsertHealthUpdate :exec
INSERT INTO adapter_health_outbox (message_id, adapter_id, revision, snapshot_json,
enqueued_at, correlation_id, causation_id, traceparent, tracestate)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: ListPendingHealthUpdates :many
SELECT message_id, adapter_id, CAST(CASE WHEN typeof(revision) = 'integer' THEN revision ELSE 0 END AS INTEGER) AS revision,
snapshot_json, enqueued_at, correlation_id,
causation_id, traceparent, tracestate
FROM adapter_health_outbox ORDER BY enqueue_order LIMIT ?;

-- name: DeleteHealthUpdate :exec
DELETE FROM adapter_health_outbox WHERE message_id = ?;

-- name: ListAdapterInstances :many
SELECT adapter_id, active_runtime_id, health_runtime_id, health_status, health_reason_code,
health_source, health_since, health_evidence_at, health_source_observed_at, retired_at
FROM adapter_instances ORDER BY adapter_id;

-- name: HealthUpdateBacklog :one
SELECT COUNT(*) AS pending, CAST(COALESCE(MIN(enqueued_at), '') AS TEXT) AS oldest_enqueued_at
FROM adapter_health_outbox;
