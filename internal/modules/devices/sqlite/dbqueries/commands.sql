-- name: CreateCommand :exec
INSERT INTO commands (
    id, entity_id, adapter_id, runtime_id, operation, parameters_json,
    correlation_id, status, requested_at, deadline_at, accepted_at,
    completed_at, outcome_observation_id, failure_code
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?);

-- name: GetCommand :one
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE id = ?;

-- name: ListEntityCommandsFirstPage :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ?
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListEntityCommandsAfter :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ?
  AND (requested_at < ? OR (requested_at = ? AND id < ?))
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsFirstPage :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsAfter :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE (requested_at < ? OR (requested_at = ? AND id < ?))
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByEntityFirstPage :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ?
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByEntityAfter :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ?
  AND (requested_at < ? OR (requested_at = ? AND id < ?))
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByStatusFirstPage :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE status = ?
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByStatusAfter :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE status = ?
  AND (requested_at < ? OR (requested_at = ? AND id < ?))
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByEntityStatusFirstPage :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ? AND status = ?
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: ListCommandsByEntityStatusAfter :many
SELECT id, entity_id, adapter_id, runtime_id, operation, parameters_json,
       correlation_id, status, requested_at, deadline_at, accepted_at,
       completed_at, outcome_observation_id, failure_code
FROM commands
WHERE entity_id = ? AND status = ?
  AND (requested_at < ? OR (requested_at = ? AND id < ?))
ORDER BY requested_at DESC, id DESC
LIMIT ?;

-- name: MarkCommandAccepted :execrows
UPDATE commands
SET accepted_at = COALESCE(accepted_at, ?),
    status = CASE WHEN status = 'requested' THEN 'accepted' ELSE status END
WHERE id = ? AND status IN ('requested', 'accepted', 'satisfied');

-- name: CompleteCommand :execrows
UPDATE commands
SET status = ?, completed_at = ?, failure_code = ?
WHERE id = ? AND status IN ('requested', 'accepted');

-- name: SatisfyCommandFromObservation :execrows
UPDATE commands
SET status = 'satisfied', completed_at = ?, outcome_observation_id = ?
WHERE id = ?
  AND entity_id = ?
  AND adapter_id = ?
  AND runtime_id = ?
  AND status IN ('requested', 'accepted');

-- name: InterruptActiveCommands :many
UPDATE commands
SET status = 'interrupted', completed_at = ?, failure_code = 'core_restarted'
WHERE status IN ('requested', 'accepted')
RETURNING id, entity_id, adapter_id, runtime_id, operation, parameters_json,
          correlation_id, status, requested_at, deadline_at, accepted_at,
          completed_at, outcome_observation_id, failure_code;
