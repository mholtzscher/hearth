-- name: FieldMinuteExtremeCells :many
SELECT cell_start, sample_count, min_value, max_value FROM observation_rollups
WHERE entity_id = sqlc.arg(entity_id) AND field_path = sqlc.arg(field_path)
  AND cell_start >= sqlc.arg(from_unix) AND cell_start < sqlc.arg(end_unix)
  AND sample_count > 0
ORDER BY cell_start
LIMIT sqlc.arg(row_limit);

-- name: AvailabilityTransitionSeed :one
SELECT receive_order, status, source, reason_code, observed_at
FROM health_transitions
WHERE resource_kind = 'entity' AND entity_id = sqlc.arg(entity_id)
  AND observed_at < sqlc.arg(before_observed_at)
ORDER BY observed_at DESC, receive_order DESC LIMIT 1;

-- name: AvailabilityTransitionsInRange :many
SELECT receive_order, status, source, reason_code, observed_at
FROM health_transitions
WHERE resource_kind = 'entity' AND entity_id = sqlc.arg(entity_id)
  AND observed_at >= sqlc.arg(from_observed_at) AND observed_at < sqlc.arg(to_observed_at)
ORDER BY observed_at, receive_order
LIMIT sqlc.arg(row_limit);
