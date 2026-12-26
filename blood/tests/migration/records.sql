-- D8 fixture: d8-v046-records (v0.46.0 synthetic stopped capture; b054c966; Goose 36; data-only replay after goose36.sql).
-- Owners (v0.46.0): internal/modules/agent; internal/modules/dashboards/sqlite; internal/modules/notifications/sqlite; internal/modules/adapters/sqlite.
-- Retained catalog: 39 tables (37 domain + goose_db_version + sqlite_sequence); omitted: none. Populated: 10/37 domain tables; 13 data rows.
-- Exact row values/types/order, raw JSON, timestamps, BLOBs and sqlite_sequence high-water marks; original JSON oracle copied unchanged.
PRAGMA foreign_keys=ON;
BEGIN;
PRAGMA defer_foreign_keys=ON;
-- Seed sqlite_sequence in source rowid order (includes emptied AUTOINCREMENT tables).
INSERT INTO "sqlite_sequence" ("name", "seq") VALUES
  ('agent_messages', 4),
  ('health_transitions', 1),
  ('adapter_health_outbox', 1);
INSERT INTO "adapter_instances" ("adapter_id", "active_runtime_id", "health_runtime_id", "health_status", "health_reason_code", "health_source", "health_since", "health_evidence_at", "health_source_observed_at", "retired_at") VALUES
  ('notify-legacy', 'run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'unknown', 'hearth.awaiting_health', 'core', '2026-12-26T03:56:41.136363000Z', '2026-12-26T03:56:41.136363000Z', NULL, NULL);
INSERT INTO "adapter_runtimes" ("runtime_id", "adapter_id", "software_name", "software_version", "claimed_at", "last_heartbeat_at", "lease_expires_at", "ended_at", "end_reason") VALUES
  ('run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'notify-legacy', 'notify-legacy', '1', '2026-12-26T03:56:41.136363000Z', NULL, '2026-12-26T03:56:56.136363000Z', NULL, NULL);
INSERT INTO "health_transitions" ("receive_order", "resource_kind", "adapter_id", "entity_id", "runtime_id", "status", "source", "reason_code", "source_observed_at", "observed_at", "source_health_revision", "source_health_update_id") VALUES
  (1, 'adapter', 'notify-legacy', NULL, 'run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'unknown', 'core', 'hearth.awaiting_health', NULL, '2026-12-26T03:56:41.136363000Z', NULL, NULL);
INSERT INTO "agent_conversations" ("id", "created_at") VALUES
  ('aconv_01a2b07e5d297b1fa1b9844f71e69e43', '2026-12-26T03:56:41.129730000Z');
INSERT INTO "agent_messages" ("id", "conversation_id", "role", "message_json", "created_at") VALUES
  (1, 'aconv_01a2b07e5d297b1fa1b9844f71e69e43', 'user', '{"role":"user","content":"Rename this draft to Legacy notes.","extra":{"hearth_model_provider":"openai","hearth_view_context_v1":{"definition":{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"First","spec":{"elements":{"a":{"props":{"text":"Hello"},"type":"Note"},"root":{"children":["a"],"props":{"gap":"small"},"type":"Stack"}},"root":"root"}}}}}', '2026-12-26T03:56:41.131771000Z'),
  (2, 'aconv_01a2b07e5d297b1fa1b9844f71e69e43', 'assistant', '{"role":"assistant","content":"","tool_calls":[{"id":"legacy-edit","type":"function","function":{"name":"compose_view","arguments":"{\"mode\":\"edit\",\"changes\":[{\"op\":\"set_title\",\"title\":\"Legacy notes\"}]}"}}],"extra":{"_eino_msg_id":"33798041-d20a-4585-aedc-1aa014488a2a"}}', '2026-12-26T03:56:41.134484000Z'),
  (3, 'aconv_01a2b07e5d297b1fa1b9844f71e69e43', 'tool', '{"role":"tool","content":"{\"kind\":\"hearth.view\",\"artifact_id\":\"view_01a2b07e-5d2f-7743-9b41-20f3902a4b16\",\"definition\":{\"schema_version\":1,\"catalog_version\":\"hearth.dashboard/v1\",\"title\":\"Legacy notes\",\"spec\":{\"root\":\"root\",\"elements\":{\"a\":{\"type\":\"Note\",\"props\":{\"text\":\"Hello\"}},\"root\":{\"type\":\"Stack\",\"props\":{\"gap\":\"small\"},\"children\":[\"a\"]}}}}}","tool_call_id":"legacy-edit","tool_name":"compose_view"}', '2026-12-26T03:56:41.135486000Z'),
  (4, 'aconv_01a2b07e5d297b1fa1b9844f71e69e43', 'assistant', '{"role":"assistant","content":"Draft updated.","extra":{"_eino_msg_id":"b4b42af0-db93-4591-a1a2-e0d793c29750"}}', '2026-12-26T03:56:41.135698000Z');
INSERT INTO "notification_destinations" ("id", "adapter_id", "local_key", "runtime_id", "name") VALUES
  ('ndst_01a2b07e-5d30-7c3c-bf29-ffe55581e6d2', 'notify-legacy', 'home', 'run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'Home');
INSERT INTO "notification_attempts" ("id", "destination_id", "destination_name", "adapter_id", "local_key", "runtime_id", "title", "message", "started_at", "deadline", "completed_at", "outcome", "reason_code", "receipt") VALUES
  ('ntf_01a2b07e-5d30-7d98-bc87-a2a5febf678c', 'ndst_01a2b07e-5d30-7c3c-bf29-ffe55581e6d2', 'Home', 'notify-legacy', 'home', 'run_01a2b07e-5d30-7589-8c6b-2411d98017c0', 'Notes', 'Dashboard updated.', '2026-12-26T03:56:41.136891000Z', '2026-12-26T03:56:51.136891000Z', '2026-12-26T03:56:41.136983000Z', 'accepted', '', 'synthetic-receipt-001');
INSERT INTO "adapter_health_heads" ("adapter_id", "revision", "snapshot_json", "traceparent", "tracestate") VALUES
  ('notify-legacy', 1, '{"adapter_id":"notify-legacy","changed_at":"2026-12-26T03:56:41.136363Z","evidence_at":"2026-12-26T03:56:41.136363Z","reason_code":"hearth.awaiting_health","revision":1,"runtime_id":"run_01a2b07e-5d30-7589-8c6b-2411d98017c0","source":"core","status":"unknown"}', '', '');
INSERT INTO "adapter_health_outbox" ("enqueue_order", "message_id", "adapter_id", "revision", "snapshot_json", "enqueued_at", "correlation_id", "causation_id", "traceparent", "tracestate") VALUES
  (1, 'ahu_01a2b07e-5d30-7952-aa18-0a088a9e24a1', 'notify-legacy', 1, '{"adapter_id":"notify-legacy","changed_at":"2026-12-26T03:56:41.136363Z","evidence_at":"2026-12-26T03:56:41.136363Z","reason_code":"hearth.awaiting_health","revision":1,"runtime_id":"run_01a2b07e-5d30-7589-8c6b-2411d98017c0","source":"core","status":"unknown"}', '2026-12-26T03:56:41.136363000Z', 'cor_01a2b07e-5d30-7822-9ef0-73df84d11a6f', NULL, '', '');
INSERT INTO "dashboards" ("id", "revision", "definition_json", "created_at", "updated_at") VALUES
  ('dash_01a2b07e-5d25-7e5f-bcf7-416088543bee', 2, '{"schema_version":1,"catalog_version":"hearth.dashboard/v1","title":"Legacy notes","spec":{"elements":{"a":{"props":{"text":"Hello"},"type":"Note"},"root":{"children":["a"],"props":{"gap":"small"},"type":"Stack"}},"root":"root"}}', '2026-12-26T03:56:41.125942Z', '2026-12-26T03:56:41.136278Z');
COMMIT;
