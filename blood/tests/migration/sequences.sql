-- D8 fixture: d8-v046-sequences (v0.46.0 synthetic stopped capture; b054c966; Goose 36; data-only replay after goose36.sql).
-- Owners (v0.46.0): internal/modules/automations/sqlite; internal/modules/devices/sqlite; internal/modules/adapters/sqlite.
-- Retained catalog: 39 tables (37 domain + goose_db_version + sqlite_sequence); omitted: none. Populated: 20/37 domain tables; 32 data rows.
-- Exact row values/types/order, raw JSON, timestamps, BLOBs and sqlite_sequence high-water marks; original JSON oracle copied unchanged.
PRAGMA foreign_keys=ON;
BEGIN;
PRAGMA defer_foreign_keys=ON;
-- Seed sqlite_sequence in source rowid order (includes emptied AUTOINCREMENT tables).
INSERT INTO "sqlite_sequence" ("name", "seq") VALUES
  ('health_transitions', 5),
  ('adapter_health_outbox', 3),
  ('observations', 3),
  ('device_facts_outbox', 3);
INSERT INTO "devices" ("id", "kind", "name", "created_at", "updated_at", "name_override", "area_id") VALUES
  ('dev_01a2b083-47da-7efb-b626-be4bd8421cdb', 'sensor', 'Dryer', '2026-12-26T04:01:41.000000000Z', '2026-12-26T04:01:41.000000000Z', NULL, NULL);
INSERT INTO "entities" ("id", "device_id", "name", "type_id", "support_json", "created_at", "updated_at", "enabled", "name_override", "area_id") VALUES
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'dev_01a2b083-47da-7efb-b626-be4bd8421cdb', 'Active', 'hearth.binarysensor/v1', '{"state":{},"operations":{}}', '2026-12-26T04:01:41.000000000Z', '2026-12-26T04:01:41.000000000Z', 1, NULL, NULL);
INSERT INTO "adapter_instances" ("adapter_id", "active_runtime_id", "health_runtime_id", "health_status", "health_reason_code", "health_source", "health_since", "health_evidence_at", "health_source_observed_at", "retired_at") VALUES
  ('sim-sequences', NULL, 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'unhealthy', 'hearth.stopped', 'core', '2026-12-26T04:02:03.000000000Z', '2026-12-26T04:02:03.000000000Z', NULL, NULL);
INSERT INTO "adapter_runtimes" ("runtime_id", "adapter_id", "software_name", "software_version", "claimed_at", "last_heartbeat_at", "lease_expires_at", "ended_at", "end_reason") VALUES
  ('run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'sim-sequences', 'simulator', '0.46.0', '2026-12-26T04:01:40.000000000Z', '2026-12-26T04:01:51.000000000Z', '2026-12-26T04:02:06.000000000Z', '2026-12-26T04:02:03.000000000Z', 'stopped');
INSERT INTO "adapter_bindings" ("adapter_id", "binding_key", "device_id", "external_device_id", "created_at", "updated_at") VALUES
  ('sim-sequences', 'dryer', 'dev_01a2b083-47da-7efb-b626-be4bd8421cdb', NULL, '2026-12-26T04:01:41.000000000Z', '2026-12-26T04:01:41.000000000Z');
INSERT INTO "adapter_entity_mappings" ("adapter_id", "binding_key", "entity_key", "entity_id", "external_entity_id", "created_at", "updated_at") VALUES
  ('sim-sequences', 'dryer', 'active', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'dryer.active', '2026-12-26T04:01:41.000000000Z', '2026-12-26T04:01:41.000000000Z');
INSERT INTO "observations" ("receive_order", "observation_id", "adapter_id", "runtime_id", "entity_id", "disposition", "rejection_code", "state_value_json", "adapter_received_at", "source_updated_at", "observed_at") VALUES
  (1, 'obs_01a2b083-47db-76ed-8acf-7552fbd5d0da', 'sim-sequences', 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'applied', NULL, 'false', '2026-12-26T04:01:42.000000000Z', NULL, '2026-12-26T04:01:42.000000000Z'),
  (2, 'obs_01a2b083-47df-702a-bf40-03d204c16e95', 'sim-sequences', 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'applied', NULL, 'true', '2026-12-26T04:01:44.000000000Z', NULL, '2026-12-26T04:01:44.000000000Z'),
  (3, 'obs_01a2b083-47e1-72de-8986-a0bea4c5169b', 'sim-sequences', 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'applied', NULL, 'false', '2026-12-26T04:02:00.000000000Z', NULL, '2026-12-26T04:02:00.000000000Z');
INSERT INTO "entity_states" ("entity_id", "observation_id", "value_json", "adapter_received_at", "source_updated_at", "observed_at", "receive_order") VALUES
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'obs_01a2b083-47e1-72de-8986-a0bea4c5169b', 'false', '2026-12-26T04:02:00.000000000Z', NULL, '2026-12-26T04:02:00.000000000Z', 3);
INSERT INTO "health_transitions" ("receive_order", "resource_kind", "adapter_id", "entity_id", "runtime_id", "status", "source", "reason_code", "source_observed_at", "observed_at", "source_health_revision", "source_health_update_id") VALUES
  (1, 'adapter', 'sim-sequences', NULL, 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'unknown', 'core', 'hearth.awaiting_health', NULL, '2026-12-26T04:01:40.000000000Z', NULL, NULL),
  (2, 'adapter', 'sim-sequences', NULL, 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'healthy', 'adapter', NULL, '2026-12-26T04:01:41.000000000Z', '2026-12-26T04:01:41.000000000Z', NULL, NULL),
  (3, 'entity', 'sim-sequences', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'unknown', 'core', 'hearth.awaiting_entity_report', NULL, '2026-12-26T04:01:41.000000000Z', NULL, NULL),
  (4, 'adapter', 'sim-sequences', NULL, 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'unhealthy', 'core', 'hearth.stopped', NULL, '2026-12-26T04:02:03.000000000Z', NULL, NULL),
  (5, 'entity', 'sim-sequences', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'run_01890f47-7a6b-7c4d-8e9f-0123456789ab', 'unavailable', 'adapter_health', 'hearth.stopped', NULL, '2026-12-26T04:02:03.000000000Z', 3, 'ahu_01a2b083-47e2-7c3c-abd1-36c589684be4');
INSERT INTO "automation_fact_receipts" ("fact_id", "automation_id") VALUES
  ('fct_01a2b083-47df-7367-99a6-f24853631f82', 'aut_01a2b083-47de-7d00-99ce-32d308f47533'),
  ('fct_01a2b083-47e1-7693-b755-573eb437f314', 'aut_01a2b083-47de-7d00-99ce-32d308f47533');
INSERT INTO "automation_schedule_watermarks" ("id", "highwater_at") VALUES
  ('global', '2026-12-26T04:01:00.000000000Z');
INSERT INTO "adapter_health_heads" ("adapter_id", "revision", "snapshot_json", "traceparent", "tracestate") VALUES
  ('sim-sequences', 3, '{"adapter_id":"sim-sequences","changed_at":"2026-12-26T04:02:03Z","evidence_at":"2026-12-26T04:02:03Z","reason_code":"hearth.stopped","revision":3,"runtime_id":"run_01890f47-7a6b-7c4d-8e9f-0123456789ab","source":"core","status":"unhealthy"}', '', '');
INSERT INTO "device_adapter_health_projection" ("adapter_id", "revision", "snapshot_json", "last_message_id", "applied_at") VALUES
  ('sim-sequences', 3, '{"adapter_id":"sim-sequences","changed_at":"2026-12-26T04:02:03Z","evidence_at":"2026-12-26T04:02:03Z","reason_code":"hearth.stopped","revision":3,"runtime_id":"run_01890f47-7a6b-7c4d-8e9f-0123456789ab","source":"core","status":"unhealthy"}', 'ahu_01a2b083-47e2-7c3c-abd1-36c589684be4', '2026-12-26T04:02:03.000000000Z');
INSERT INTO "entity_availability_effective" ("entity_id", "status", "source", "reason_code", "current_since", "evidence_at", "source_observed_at", "latest_transition_receive_order") VALUES
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'unavailable', 'adapter_health', 'hearth.stopped', '2026-12-26T04:02:03.000000000Z', '2026-12-26T04:02:03.000000000Z', NULL, 5);
INSERT INTO "automations" ("id", "revision", "created_at", "updated_at") VALUES
  ('aut_01a2b083-47dc-7203-ae9f-0e584099ffe6', 1, '2026-12-26T04:01:43.000000000Z', '2026-12-26T04:01:43.000000000Z'),
  ('aut_01a2b083-47de-7d00-99ce-32d308f47533', 1, '2026-12-26T04:01:43.000000000Z', '2026-12-26T04:01:43.000000000Z');
INSERT INTO "automation_step_executions" ("run_id", "step_id", "sequence", "kind", "phase", "started_at", "completed_at", "evidence_json") VALUES
  ('arn_01a2b083-47df-79eb-86f5-7e9968b89fba', 'wait', 0, 'delay', 'succeeded', '2026-12-26T04:01:44.000000000Z', '2026-12-26T04:02:02.000000000Z', '{}');
INSERT INTO "state_changes" ("entity_id", "field_path", "observed_at", "receive_order", "value_json") VALUES
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', '', '2026-12-26T04:01:42.000000000Z', 1, 'false'),
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', '', '2026-12-26T04:01:44.000000000Z', 2, 'true'),
  ('ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', '', '2026-12-26T04:02:00.000000000Z', 3, 'false');
INSERT INTO "automation_definition_revisions" ("automation_id", "revision", "definition_json") VALUES
  ('aut_01a2b083-47dc-7203-ae9f-0e584099ffe6', 1, '{"name":"Dryer cycle","enabled":true,"triggers":[{"id":"dryer","kind":"sequence","stages":[{"entity_id":"ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":15},{"entity_id":"ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc","comparisons":[{"value_pointer":"","operator":"eq","operand":false}],"for_seconds":60}],"within_seconds":14400}],"steps":[{"id":"wait","kind":"delay","duration_ms":18000}]}'),
  ('aut_01a2b083-47de-7d00-99ce-32d308f47533', 1, '{"name":"Dryer transitions","enabled":true,"triggers":[{"id":"changed","kind":"observation","entity_id":"ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc","dispositions":["applied"],"comparisons":[]}],"steps":[{"id":"wait","kind":"delay","duration_ms":18000}]}');
INSERT INTO "automation_sequences" ("automation_id", "revision", "trigger_id", "activated_at", "completed_json", "started_at", "due_at", "deadline", "last_receive_order", "rearming") VALUES
  ('aut_01a2b083-47dc-7203-ae9f-0e584099ffe6', 1, 'dryer', '2026-12-26T04:01:59.000000000Z', '[{"started_at":"2026-12-26T04:01:44Z","due_at":"2026-12-26T04:01:59Z","confirmed_at":"2026-12-26T04:01:59Z"}]', '2026-12-26T04:02:00.000000000Z', '2026-12-26T04:03:00.000000000Z', '2026-12-26T08:01:59.000000000Z', 3, 0);
INSERT INTO "automation_history" ("id", "automation_id", "automation_name", "kind", "revision", "recorded_at", "fact_id", "fact_family", "fact_entity_id", "fact_variant", "fact_causation_id", "fact_value_json", "fact_emitted_at", "fact_previous_value_json", "definition_revision", "run_source", "run_status", "run_failure_code", "run_started_at", "run_completed_at", "run_matched_trigger_ids_json", "skip_matched_triggers_json", "skip_reason", "skip_source", "condition_decision_json", "condition_mode", "condition_bypassed", "condition_result", "data_evidence", "value_initialization_json", "parent_automation_id", "parent_run_id", "parent_step_id", "sequence_evidence_json") VALUES
  ('arn_01a2b083-47df-79eb-86f5-7e9968b89fba', 'aut_01a2b083-47de-7d00-99ce-32d308f47533', 'Dryer transitions', 'run', 1, '2026-12-26T04:01:44.000000000Z', 'fct_01a2b083-47df-7367-99a6-f24853631f82', 'observation', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'applied', 'obs_01a2b083-47df-702a-bf40-03d204c16e95', 'true', '2026-12-26T04:01:44.000000000Z', 'false', 1, 'device_fact', 'succeeded', NULL, '2026-12-26T04:01:44.000000000Z', '2026-12-26T04:02:02.000000000Z', '["changed"]', NULL, NULL, NULL, '{"mode":"not_configured","bypass_requested":false}', 'not_configured', 0, NULL, 'recorded', '{"kind":"initialized","recorded_at":"2026-12-26T04:01:44Z","values":{}}', NULL, NULL, NULL, NULL),
  ('ask_01a2b083-47e1-7abe-8795-503265f194a4', 'aut_01a2b083-47de-7d00-99ce-32d308f47533', 'Dryer transitions', 'skip', 1, '2026-12-26T04:02:00.000000000Z', 'fct_01a2b083-47e1-7693-b755-573eb437f314', 'observation', 'ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc', 'applied', 'obs_01a2b083-47e1-72de-8986-a0bea4c5169b', 'false', '2026-12-26T04:02:00.000000000Z', 'true', NULL, NULL, NULL, NULL, NULL, NULL, NULL, '[{"id":"changed","kind":"observation","entity_id":"ent_01a2b083-47da-7eff-bed2-a48f0efa0dbc","dispositions":["applied"],"comparisons":[]}]', 'automation_busy', 'device_fact', '{"mode":"not_configured","bypass_requested":false}', 'not_configured', 0, NULL, 'legacy_unavailable', NULL, NULL, NULL, NULL, NULL);
COMMIT;
