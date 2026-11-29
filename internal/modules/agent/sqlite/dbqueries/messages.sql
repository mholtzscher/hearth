-- name: ListMessages :many
SELECT id, role, message_json, created_at
FROM agent_messages
WHERE conversation_id = ?
ORDER BY id;

-- name: ListRecentMessageJson :many
SELECT role, message_json
FROM agent_messages
WHERE conversation_id = ?
ORDER BY id DESC
LIMIT ?;

-- ListMessagesSinceLastUser reads the latest reply's assistant and tool rows,
-- oldest-first.
-- name: ListMessagesSinceLastUser :many
SELECT reply.role, reply.message_json
FROM agent_messages AS reply
WHERE reply.conversation_id = sqlc.arg(conversation_id)
  AND reply.role IN ('assistant', 'tool')
  AND reply.id > COALESCE((
      SELECT MAX(last_user.id) FROM agent_messages AS last_user
      WHERE last_user.conversation_id = sqlc.arg(conversation_id) AND last_user.role = 'user'
  ), 0)
ORDER BY id;

-- name: InsertMessage :execlastid
INSERT INTO agent_messages (conversation_id, role, message_json, created_at)
VALUES (?, ?, ?, ?);

-- name: GetConversationProvider :one
SELECT CAST(COALESCE(json_extract(message_json, '$.extra.hearth_model_provider'), 'openai') AS TEXT) AS provider
FROM agent_messages
WHERE conversation_id = ? AND role = 'user'
ORDER BY id LIMIT 1;
