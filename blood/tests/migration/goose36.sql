-- D8 fixture: d8-v046-goose36 (v0.46.0 synthetic baseline; b054c966; Goose migration version 36; 37 applied ledger rows).
-- Owners (v0.46.0): internal/platform/db/migrations (schema + ledger); v0.46.0 module SQLite owners adapters, devices, automations, notifications, dashboards, agent.
-- Retained: 39 catalog tables (37 domain + goose_db_version + sqlite_sequence), 81 indexes (37 explicit + 44 auto), 3 views, 3 triggers; omitted: none.
-- Replay before one data-only script; deterministic ledger tstamp '2026-01-01 00:00:00'; source read-only (immutable=1).
PRAGMA foreign_keys=ON;
BEGIN;
CREATE TABLE goose_db_version (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		version_id INTEGER NOT NULL,
		is_applied INTEGER NOT NULL,
		tstamp TIMESTAMP DEFAULT (datetime('now'))
	);
CREATE TABLE devices (
    id         TEXT PRIMARY KEY CHECK (substr(id, 1, 4) = 'dev_'),
    kind       TEXT NOT NULL CHECK (length(kind) BETWEEN 1 AND 128),
    name       TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
, name_override TEXT CHECK (name_override IS NULL OR length(name_override) BETWEEN 1 AND 128), area_id TEXT REFERENCES labels(id) ON DELETE SET NULL);
CREATE TABLE entities (
    id           TEXT PRIMARY KEY CHECK (substr(id, 1, 4) = 'ent_'),
    device_id    TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    name         TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
    type_id      TEXT NOT NULL CHECK (length(type_id) BETWEEN 1 AND 128),
    support_json TEXT NOT NULL CHECK (
        json_valid(support_json) AND json_type(support_json) = 'object'
    ),
    created_at   TEXT NOT NULL,
    updated_at   TEXT NOT NULL,
    enabled      INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0, 1))
, name_override TEXT CHECK (name_override IS NULL OR length(name_override) BETWEEN 1 AND 128), area_id TEXT REFERENCES labels(id) ON DELETE SET NULL);
CREATE INDEX entities_device_id_idx ON entities(device_id, id);
CREATE TABLE adapter_instances (
    adapter_id                         TEXT PRIMARY KEY CHECK (
        length(adapter_id) BETWEEN 1 AND 63
        AND substr(adapter_id, 1, 1) GLOB '[a-z0-9]'
        AND adapter_id NOT GLOB '*[^a-z0-9_-]*'
    ),
    active_runtime_id                 TEXT REFERENCES adapter_runtimes(runtime_id),
    health_runtime_id                 TEXT REFERENCES adapter_runtimes(runtime_id),
    health_status                     TEXT NOT NULL CHECK (
        health_status IN ('unknown', 'healthy', 'unhealthy')
    ),
    health_reason_code                TEXT CHECK (
        health_reason_code IS NULL OR (
            length(health_reason_code) BETWEEN 1 AND 128
            AND health_reason_code GLOB '*.*'
            AND health_reason_code NOT GLOB '*[^a-z0-9._-]*'
        )
    ),
    health_source                     TEXT NOT NULL CHECK (
        health_source IN ('core', 'adapter')
    ),
    health_since                      TEXT NOT NULL,
    health_evidence_at                TEXT NOT NULL,
    health_source_observed_at         TEXT, retired_at TEXT,
    CHECK (
        (health_status = 'healthy' AND health_reason_code IS NULL)
        OR (health_status IN ('unknown', 'unhealthy') AND health_reason_code IS NOT NULL)
    ),
    CHECK (
        (health_source = 'core' AND health_source_observed_at IS NULL)
        OR (health_source = 'adapter' AND health_source_observed_at IS NOT NULL)
    )
);
CREATE TABLE adapter_runtimes (
    runtime_id        TEXT PRIMARY KEY CHECK (
        length(runtime_id) = 40 AND substr(runtime_id, 1, 4) = 'run_'
    ),
    adapter_id        TEXT NOT NULL REFERENCES adapter_instances(adapter_id) ON DELETE RESTRICT,
    software_name     TEXT NOT NULL CHECK (
        length(software_name) BETWEEN 1 AND 63
        AND substr(software_name, 1, 1) GLOB '[a-z0-9]'
        AND software_name NOT GLOB '*[^a-z0-9_-]*'
    ),
    software_version  TEXT NOT NULL CHECK (length(software_version) BETWEEN 1 AND 128),
    claimed_at        TEXT NOT NULL,
    last_heartbeat_at TEXT,
    lease_expires_at  TEXT NOT NULL,
    ended_at          TEXT,
    end_reason        TEXT CHECK (
        end_reason IS NULL OR end_reason IN ('heartbeat_expired', 'stopped')
    ),
    CHECK (
        (ended_at IS NULL AND end_reason IS NULL)
        OR (ended_at IS NOT NULL AND end_reason IS NOT NULL)
    )
);
CREATE UNIQUE INDEX adapter_runtimes_one_active_idx
    ON adapter_runtimes(adapter_id)
    WHERE ended_at IS NULL;
CREATE INDEX adapter_runtimes_adapter_idx
    ON adapter_runtimes(adapter_id);
CREATE INDEX adapter_runtimes_lease_expiry_idx
    ON adapter_runtimes(lease_expires_at)
    WHERE ended_at IS NULL;
CREATE TABLE commands (
    id                     TEXT PRIMARY KEY CHECK (substr(id, 1, 4) = 'cmd_'),
    entity_id              TEXT NOT NULL REFERENCES entities(id) ON DELETE RESTRICT,
    adapter_id             TEXT NOT NULL CHECK (length(adapter_id) BETWEEN 1 AND 63),
    runtime_id             TEXT REFERENCES adapter_runtimes(runtime_id) ON DELETE RESTRICT,
    operation              TEXT NOT NULL CHECK (length(operation) BETWEEN 1 AND 63),
    parameters_json        TEXT NOT NULL CHECK (
        json_valid(parameters_json) AND json_type(parameters_json) = 'object'
    ),
    correlation_id         TEXT NOT NULL CHECK (substr(correlation_id, 1, 4) = 'cor_'),
    status                 TEXT NOT NULL CHECK (
        status IN (
            'requested', 'accepted', 'satisfied', 'dispatched', 'rejected',
            'adapter_unhealthy', 'entity_unavailable', 'outcome_timeout',
            'entity_disabled', 'internal_failure', 'interrupted'
        )
    ),
    requested_at           TEXT NOT NULL,
    deadline_at            TEXT NOT NULL,
    accepted_at            TEXT,
    completed_at           TEXT,
    outcome_observation_id TEXT UNIQUE CHECK (
        outcome_observation_id IS NULL OR substr(outcome_observation_id, 1, 4) = 'obs_'
    ),
    failure_code           TEXT CHECK (
        failure_code IS NULL OR failure_code IN (
            'adapter_unhealthy', 'entity_unavailable', 'upstream_rejected',
            'outcome_timeout', 'entity_disabled', 'internal_error', 'core_restarted'
        )
    ),
    CHECK (
        (status IN ('requested', 'accepted') AND completed_at IS NULL)
        OR (status NOT IN ('requested', 'accepted') AND completed_at IS NOT NULL)
    ),
    CHECK (
        (status = 'satisfied' AND outcome_observation_id IS NOT NULL)
        OR (status <> 'satisfied' AND outcome_observation_id IS NULL)
    ),
    CHECK (
        (status IN ('requested', 'accepted', 'satisfied', 'dispatched') AND failure_code IS NULL)
        OR (
            failure_code IS NOT NULL AND (
                (status = 'rejected' AND failure_code = 'upstream_rejected')
                OR (status = 'adapter_unhealthy' AND failure_code = 'adapter_unhealthy')
                OR (status = 'entity_unavailable' AND failure_code = 'entity_unavailable')
                OR (status = 'outcome_timeout' AND failure_code = 'outcome_timeout')
                OR (status = 'entity_disabled' AND failure_code = 'entity_disabled')
                OR (status = 'internal_failure' AND failure_code = 'internal_error')
                OR (status = 'interrupted' AND failure_code = 'core_restarted')
            )
        )
    )
);
CREATE INDEX commands_entity_requested_idx
    ON commands(entity_id, requested_at DESC, id DESC);
CREATE TABLE adapter_bindings (
    adapter_id         TEXT NOT NULL,
    binding_key        TEXT NOT NULL,
    device_id          TEXT NOT NULL UNIQUE REFERENCES devices(id) ON DELETE CASCADE,
    external_device_id TEXT,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    PRIMARY KEY (adapter_id, binding_key),
    UNIQUE (adapter_id, external_device_id)
);
CREATE TABLE adapter_entity_mappings (
    adapter_id         TEXT NOT NULL,
    binding_key        TEXT NOT NULL,
    entity_key         TEXT NOT NULL,
    entity_id          TEXT NOT NULL UNIQUE REFERENCES entities(id) ON DELETE CASCADE,
    external_entity_id TEXT NOT NULL,
    created_at         TEXT NOT NULL,
    updated_at         TEXT NOT NULL,
    PRIMARY KEY (adapter_id, binding_key, entity_key),
    UNIQUE (adapter_id, external_entity_id),
    FOREIGN KEY (adapter_id, binding_key)
        REFERENCES adapter_bindings(adapter_id, binding_key)
        ON DELETE CASCADE
);
CREATE TABLE observations (
    receive_order       INTEGER PRIMARY KEY AUTOINCREMENT,
    observation_id      TEXT NOT NULL UNIQUE CHECK (substr(observation_id, 1, 4) = 'obs_'),
    adapter_id          TEXT NOT NULL,
    runtime_id          TEXT REFERENCES adapter_runtimes(runtime_id) ON DELETE RESTRICT,
    entity_id           TEXT NOT NULL,
    disposition         TEXT NOT NULL CHECK (
        disposition IN ('applied', 'unchanged', 'rejected')
    ),
    rejection_code      TEXT CHECK (
        rejection_code IS NULL OR rejection_code IN (
            'unknown_entity', 'wrong_adapter', 'entity_disabled',
            'invalid_value', 'stale_runtime'
        )
    ),
    state_value_json    TEXT CHECK (
        state_value_json IS NULL OR json_valid(state_value_json)
    ),
    adapter_received_at TEXT NOT NULL,
    source_updated_at   TEXT,
    -- Fixed-width UTC timestamps so the retention cutoff compares lexicographically.
    observed_at         TEXT NOT NULL,
    CHECK (
        (disposition = 'rejected'
            AND rejection_code IS NOT NULL
            AND state_value_json IS NULL)
        OR (disposition <> 'rejected'
            AND rejection_code IS NULL
            AND state_value_json IS NOT NULL)
    )
);
CREATE INDEX observations_observed_at_idx
    ON observations(observed_at);
CREATE INDEX observations_entity_history_idx
    ON observations(entity_id, receive_order DESC);
CREATE INDEX observations_entity_disposition_history_idx
    ON observations(entity_id, disposition, receive_order DESC);
CREATE INDEX observations_entity_updates_history_idx
    ON observations(entity_id, receive_order DESC)
    WHERE disposition IN ('applied', 'unchanged');
CREATE TABLE entity_states (
    entity_id           TEXT PRIMARY KEY REFERENCES entities(id) ON DELETE CASCADE,
    observation_id      TEXT NOT NULL UNIQUE REFERENCES observations(observation_id),
    value_json          TEXT NOT NULL CHECK (json_valid(value_json)),
    adapter_received_at TEXT NOT NULL,
    source_updated_at   TEXT,
    observed_at         TEXT NOT NULL,
    receive_order       INTEGER NOT NULL UNIQUE REFERENCES observations(receive_order)
);
CREATE TABLE entity_availability_current (
    entity_id            TEXT PRIMARY KEY REFERENCES entities(id) ON DELETE CASCADE,
    adapter_id           TEXT NOT NULL REFERENCES adapter_instances(adapter_id) ON DELETE RESTRICT,
    runtime_id           TEXT NOT NULL REFERENCES adapter_runtimes(runtime_id) ON DELETE RESTRICT,
    status               TEXT NOT NULL CHECK (status IN ('available', 'unavailable')),
    reason_code          TEXT CHECK (
        reason_code IS NULL OR (
            length(reason_code) BETWEEN 1 AND 128
            AND reason_code GLOB '*.*'
            AND reason_code NOT GLOB '*[^a-z0-9._-]*'
        )
    ),
    source_observed_at   TEXT NOT NULL,
    evidence_at          TEXT NOT NULL,
    current_since        TEXT NOT NULL,
    health_revision INTEGER NOT NULL DEFAULT 0 CHECK (typeof(health_revision) = 'integer' AND health_revision >= 0),
    CHECK (
        (status = 'available' AND reason_code IS NULL)
        OR (status = 'unavailable' AND reason_code IS NOT NULL)
    )
);
CREATE TABLE entity_availability_receipts (
    request_id  TEXT PRIMARY KEY CHECK (substr(request_id, 1, 4) = 'avl_'),
    fingerprint TEXT NOT NULL CHECK (length(fingerprint) = 64),
    reported_at TEXT NOT NULL
);
CREATE TABLE health_transitions (
    receive_order      INTEGER PRIMARY KEY AUTOINCREMENT,
    resource_kind     TEXT NOT NULL CHECK (resource_kind IN ('adapter', 'entity')),
    adapter_id        TEXT NOT NULL REFERENCES adapter_instances(adapter_id) ON DELETE RESTRICT,
    entity_id         TEXT REFERENCES entities(id) ON DELETE CASCADE,
    runtime_id        TEXT REFERENCES adapter_runtimes(runtime_id) ON DELETE RESTRICT,
    status            TEXT NOT NULL CHECK (
        status IN ('unknown', 'healthy', 'unhealthy', 'available', 'unavailable')
    ),
    source            TEXT NOT NULL CHECK (
        source IN ('core', 'adapter', 'adapter_health', 'entity_report')
    ),
    reason_code       TEXT CHECK (
        reason_code IS NULL OR (
            length(reason_code) BETWEEN 1 AND 128
            AND reason_code GLOB '*.*'
            AND reason_code NOT GLOB '*[^a-z0-9._-]*'
        )
    ),
    source_observed_at TEXT,
    observed_at       TEXT NOT NULL, source_health_revision INTEGER CHECK (source_health_revision IS NULL OR (typeof(source_health_revision) = 'integer' AND source_health_revision >= 1)), source_health_update_id TEXT,
    CHECK (
        (resource_kind = 'adapter' AND entity_id IS NULL
            AND status IN ('unknown', 'healthy', 'unhealthy')
            AND source IN ('core', 'adapter'))
        OR (resource_kind = 'entity' AND entity_id IS NOT NULL
            AND status IN ('unknown', 'available', 'unavailable')
            AND source IN ('core', 'adapter_health', 'entity_report'))
    ),
    CHECK (
        (status IN ('healthy', 'available') AND reason_code IS NULL)
        OR (status IN ('unknown', 'unhealthy', 'unavailable') AND reason_code IS NOT NULL)
    )
);
CREATE INDEX health_transitions_adapter_history_idx
    ON health_transitions(adapter_id, receive_order DESC)
    WHERE resource_kind = 'adapter';
CREATE INDEX health_transitions_entity_history_idx
    ON health_transitions(entity_id, receive_order DESC)
    WHERE resource_kind = 'entity';
CREATE TABLE entity_events (
    receive_order  INTEGER PRIMARY KEY AUTOINCREMENT,
    event_id       TEXT NOT NULL UNIQUE CHECK (
        length(event_id) = 40 AND substr(event_id, 1, 4) = 'evt_'
    ),
    adapter_id     TEXT NOT NULL CHECK (
        length(adapter_id) BETWEEN 1 AND 63
        AND substr(adapter_id, 1, 1) GLOB '[a-z0-9]'
        AND adapter_id NOT GLOB '*[^a-z0-9_-]*'
    ),
    runtime_id     TEXT NOT NULL CHECK (
        length(runtime_id) = 40 AND substr(runtime_id, 1, 4) = 'run_'
    ),
    entity_id      TEXT NOT NULL CHECK (
        length(entity_id) = 40 AND substr(entity_id, 1, 4) = 'ent_'
    ),
    correlation_id TEXT NOT NULL CHECK (
        length(correlation_id) = 40 AND substr(correlation_id, 1, 4) = 'cor_'
    ),
    name           TEXT NOT NULL CHECK (
        length(name) BETWEEN 1 AND 63
        AND substr(name, 1, 1) GLOB '[a-z0-9]'
        AND name NOT GLOB '*[^a-z0-9_-]*'
    ),
    -- Raw 32-byte SHA-256 of the immutable reported tuple; duplicate
    -- detection compares this hash, never mutable delivery metadata.
    fingerprint    BLOB NOT NULL CHECK (length(fingerprint) = 32),
    disposition    TEXT NOT NULL CHECK (disposition IN ('accepted', 'rejected')),
    rejection_code TEXT CHECK (
        rejection_code IS NULL OR rejection_code IN (
            'stale_runtime', 'unknown_entity', 'wrong_adapter',
            'entity_disabled', 'unsupported_event'
        )
    ),
    -- Fixed-width UTC timestamps so the retention cutoff compares lexicographically.
    emitted_at     TEXT NOT NULL,
    received_at    TEXT NOT NULL,
    recorded_at    TEXT NOT NULL,
    CHECK (
        (disposition = 'accepted' AND rejection_code IS NULL)
        OR (disposition = 'rejected' AND rejection_code IS NOT NULL)
    )
);
CREATE INDEX entity_events_entity_history_idx
    ON entity_events(entity_id, receive_order DESC);
CREATE INDEX entity_events_retention_idx
    ON entity_events(recorded_at, receive_order);
CREATE TABLE device_facts_outbox (
    enqueue_order    INTEGER PRIMARY KEY AUTOINCREMENT,
    fact_id          TEXT NOT NULL UNIQUE CHECK (
        length(fact_id) = 40 AND substr(fact_id, 1, 4) = 'fct_'
    ),
    family           TEXT NOT NULL CHECK (family IN ('observation', 'entity-event')),
    entity_id        TEXT NOT NULL CHECK (
        length(entity_id) = 40 AND substr(entity_id, 1, 4) = 'ent_'
    ),
    variant          TEXT NOT NULL CHECK (
        (family = 'observation' AND variant IN ('applied', 'unchanged'))
        OR (family = 'entity-event'
            AND length(variant) BETWEEN 1 AND 63
            AND substr(variant, 1, 1) GLOB '[a-z0-9]'
            AND variant NOT GLOB '*[^a-z0-9_-]*')
    ),
    source_id        TEXT NOT NULL CHECK (
        (family = 'observation' AND length(source_id) = 40 AND substr(source_id, 1, 4) = 'obs_')
        OR (family = 'entity-event' AND length(source_id) = 40 AND substr(source_id, 1, 4) = 'evt_')
    ),
    correlation_id   TEXT NOT NULL CHECK (
        length(correlation_id) = 40 AND substr(correlation_id, 1, 4) = 'cor_'
    ),
    created_at       TEXT NOT NULL,
    -- Inbound W3C trace context, empty when the report carried none. Only size
    -- and printability are bounded here: interpreting the values belongs to
    -- transport, so storage never has to model a wire header.
    traceparent      TEXT NOT NULL CHECK (
        length(traceparent) <= 128 AND traceparent NOT GLOB '*[^ -~]*'
    ),
    tracestate       TEXT NOT NULL CHECK (
        length(tracestate) <= 512 AND tracestate NOT GLOB '*[^ -~]*'
    ),
    value_json          TEXT CHECK (value_json IS NULL OR json_valid(value_json)),
    adapter_received_at TEXT,
    source_updated_at   TEXT,
    observed_at         TEXT,
    reported_at         TEXT,
    received_at         TEXT,
    recorded_at         TEXT, previous_value_json TEXT
CHECK (previous_value_json IS NULL OR json_valid(previous_value_json)),
    CHECK (
        (family = 'observation'
            AND value_json IS NOT NULL
            AND adapter_received_at IS NOT NULL
            AND observed_at IS NOT NULL
            AND reported_at IS NULL
            AND received_at IS NULL
            AND recorded_at IS NULL)
        OR (family = 'entity-event'
            AND value_json IS NULL
            AND adapter_received_at IS NULL
            AND source_updated_at IS NULL
            AND observed_at IS NULL
            AND reported_at IS NOT NULL
            AND received_at IS NOT NULL
            AND recorded_at IS NOT NULL)
    )
);
CREATE TABLE automation_fact_receipts (
    fact_id       TEXT NOT NULL CHECK (
        length(fact_id) = 40 AND substr(fact_id, 1, 4) = 'fct_'
    ),
    automation_id TEXT NOT NULL CHECK (
        length(automation_id) = 40 AND substr(automation_id, 1, 4) = 'aut_'
    ),
    PRIMARY KEY (fact_id, automation_id)
);
CREATE INDEX commands_requested_idx
    ON commands(requested_at DESC, id DESC);
CREATE TABLE agent_conversations(
    id         TEXT NOT NULL PRIMARY KEY CHECK (substr(id, 1, 6) = 'aconv_'),
    created_at TEXT NOT NULL
);
CREATE TABLE agent_messages(
    id              INTEGER NOT NULL PRIMARY KEY AUTOINCREMENT,
    conversation_id TEXT NOT NULL REFERENCES agent_conversations(id) ON DELETE CASCADE,
    role            TEXT NOT NULL CHECK (length(role) BETWEEN 1 AND 32),
    message_json    TEXT NOT NULL CHECK (json_valid(message_json)),
    created_at      TEXT NOT NULL
);
CREATE INDEX agent_messages_conversation_idx
    ON agent_messages(conversation_id, id);
CREATE INDEX agent_conversations_created_idx
    ON agent_conversations(created_at);
CREATE INDEX agent_messages_conversation_created_idx
    ON agent_messages(conversation_id, created_at);
CREATE TABLE automation_schedule_watermarks (
    id TEXT PRIMARY KEY CHECK (id = 'global'),
    highwater_at TEXT NOT NULL CHECK (length(highwater_at) = 30)
);
CREATE TABLE notification_destinations (
 id TEXT PRIMARY KEY,
 adapter_id TEXT NOT NULL,
 local_key TEXT NOT NULL,
 runtime_id TEXT NOT NULL,
 name TEXT NOT NULL,
 UNIQUE(adapter_id, local_key)
);
CREATE TABLE notification_attempts (
 id TEXT PRIMARY KEY,
 destination_id TEXT NOT NULL,
 destination_name TEXT NOT NULL,
 adapter_id TEXT NOT NULL,
 local_key TEXT NOT NULL,
 runtime_id TEXT NOT NULL,
 title TEXT NOT NULL,
 message TEXT NOT NULL,
 started_at TEXT NOT NULL,
 deadline TEXT NOT NULL,
 completed_at TEXT,
 outcome TEXT NOT NULL DEFAULT '',
 reason_code TEXT NOT NULL DEFAULT '',
 receipt TEXT NOT NULL DEFAULT '',
 CHECK ((outcome = '' AND completed_at IS NULL AND reason_code = '' AND receipt = '') OR
        (outcome IN ('accepted','rejected','not_sent','unknown') AND completed_at IS NOT NULL)),
 CHECK ((outcome = 'accepted' AND reason_code = '') OR (outcome != 'accepted' AND receipt = ''))
);
CREATE INDEX notification_attempts_history ON notification_attempts(started_at DESC,id DESC);
CREATE INDEX notification_attempts_destination_history ON notification_attempts(destination_id,started_at DESC,id DESC);
CREATE TABLE adapter_health_heads (
    adapter_id TEXT PRIMARY KEY REFERENCES adapter_instances(adapter_id),
    revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 1),
    snapshot_json TEXT NOT NULL CHECK (json_valid(snapshot_json) AND json_type(snapshot_json) = 'object'),
    traceparent TEXT NOT NULL DEFAULT '',
    tracestate TEXT NOT NULL DEFAULT ''
);
CREATE TABLE adapter_health_outbox (
    enqueue_order INTEGER PRIMARY KEY AUTOINCREMENT,
    message_id TEXT NOT NULL UNIQUE,
    adapter_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 1),
    snapshot_json TEXT NOT NULL CHECK (json_valid(snapshot_json) AND json_type(snapshot_json) = 'object'),
    enqueued_at TEXT NOT NULL,
    correlation_id TEXT NOT NULL,
    causation_id TEXT,
    traceparent TEXT NOT NULL DEFAULT '',
    tracestate TEXT NOT NULL DEFAULT ''
);
CREATE TABLE device_adapter_health_projection (
    adapter_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL CHECK (typeof(revision) = 'integer' AND revision >= 1),
    snapshot_json TEXT NOT NULL CHECK (json_valid(snapshot_json) AND json_type(snapshot_json) = 'object'),
    last_message_id TEXT NOT NULL,
    applied_at TEXT NOT NULL
);
CREATE TABLE entity_availability_effective (
    entity_id TEXT PRIMARY KEY REFERENCES entities(id),
    status TEXT NOT NULL CHECK (status IN ('unknown','available','unavailable')),
    source TEXT NOT NULL CHECK (source IN ('core','entity_report','adapter_health')),
    reason_code TEXT,
    current_since TEXT NOT NULL,
    evidence_at TEXT NOT NULL,
    source_observed_at TEXT,
    latest_transition_receive_order INTEGER REFERENCES health_transitions(receive_order)
);
CREATE VIEW entity_read_projection AS
SELECT e.id, e.device_id, m.adapter_id,
    CAST(COALESCE(e.name_override, e.name) AS TEXT) AS name,
    e.name AS adapter_name, e.name_override,
    e.type_id, e.support_json, e.enabled, e.created_at AS entity_created_at,
    s.observation_id, s.value_json, s.adapter_received_at, s.source_updated_at,
    s.observed_at, s.receive_order,
    effective.status AS availability_status,
    effective.source AS availability_source,
    effective.reason_code AS availability_reason_code,
    effective.current_since AS availability_since,
    effective.evidence_at AS availability_evidence_at,
    effective.source_observed_at AS availability_source_observed_at
FROM entities AS e
JOIN adapter_entity_mappings AS m ON m.entity_id = e.id
LEFT JOIN entity_states AS s ON s.entity_id = e.id
LEFT JOIN entity_availability_effective AS effective ON effective.entity_id = e.id;
CREATE TABLE adapter_function_catalogs (
    adapter_id TEXT PRIMARY KEY REFERENCES adapter_instances(adapter_id),
    catalog_revision TEXT NOT NULL UNIQUE,
    runtime_id TEXT NOT NULL REFERENCES adapter_runtimes(runtime_id),
    registered_at TEXT NOT NULL,
    functions_json TEXT NOT NULL CHECK (json_valid(functions_json))
);
CREATE TABLE adapter_function_invocations (
    id TEXT PRIMARY KEY,
    adapter_id TEXT NOT NULL,
    runtime_id TEXT NOT NULL,
    catalog_revision TEXT NOT NULL,
    function_key TEXT NOT NULL,
    descriptor_json TEXT NOT NULL CHECK (json_valid(descriptor_json)),
    arguments_json TEXT NOT NULL CHECK (json_valid(arguments_json)),
    started_at TEXT NOT NULL,
    deadline TEXT NOT NULL,
    status TEXT NOT NULL CHECK (status IN ('running','succeeded','failed','not_executed','unknown')),
    result_json TEXT,
    reason_code TEXT,
    completed_at TEXT,
    CHECK (
        (status = 'running' AND completed_at IS NULL AND result_json IS NULL AND reason_code IS NULL)
        OR (status = 'succeeded' AND completed_at IS NOT NULL
            AND result_json IS NOT NULL AND json_valid(result_json) AND reason_code IS NULL)
        OR (status IN ('failed','not_executed','unknown') AND completed_at IS NOT NULL
            AND result_json IS NULL AND reason_code IS NOT NULL)
    )
);
CREATE INDEX adapter_function_invocations_by_adapter
    ON adapter_function_invocations(adapter_id, started_at DESC, id DESC);
CREATE INDEX adapter_function_invocations_by_function
    ON adapter_function_invocations(adapter_id, function_key, started_at DESC, id DESC);
CREATE INDEX adapter_function_invocations_retention
    ON adapter_function_invocations(completed_at, id) WHERE status != 'running';
CREATE TABLE automations (
    id TEXT PRIMARY KEY CHECK (length(id) = 40 AND substr(id, 1, 4) = 'aut_'),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    FOREIGN KEY (id, revision) REFERENCES automation_definition_revisions(automation_id, revision)
);
CREATE TABLE automation_step_executions (
    run_id TEXT NOT NULL REFERENCES automation_history(id) ON DELETE CASCADE CHECK (length(run_id) = 40 AND substr(run_id, 1, 4) = 'arn_'),
    step_id TEXT NOT NULL CHECK (length(step_id) BETWEEN 1 AND 63 AND substr(step_id, 1, 1) GLOB '[a-z0-9]' AND step_id NOT GLOB '*[^a-z0-9_-]*'),
    sequence INTEGER NOT NULL CHECK (sequence BETWEEN 0 AND 63),
    kind TEXT NOT NULL CHECK (kind IN ('command', 'delay', 'notification', 'function', 'if', 'choose', 'read_state', 'set_variables', 'sub_automation')),
    phase TEXT NOT NULL CHECK (phase IN ('running', 'succeeded', 'failed', 'interrupted')),
    started_at TEXT NOT NULL, completed_at TEXT,
    evidence_json TEXT NOT NULL CHECK (json_valid(evidence_json) AND json_type(evidence_json) = 'object'),
    PRIMARY KEY (run_id, step_id), UNIQUE (run_id, sequence),
    CHECK ((phase = 'running') = (completed_at IS NULL)),
    CHECK ((kind IN ('command', 'notification', 'function', 'sub_automation') AND phase IN ('running', 'succeeded', 'failed', 'interrupted'))
        OR (kind = 'delay' AND phase IN ('running', 'succeeded', 'interrupted'))
        OR (kind IN ('if', 'choose', 'read_state', 'set_variables') AND phase IN ('succeeded', 'failed') AND completed_at = started_at)),
    CHECK (json_type(evidence_json, '$.value_failure') IS NULL OR (phase = 'failed' AND json_type(evidence_json, '$.value_failure') IS 'object' AND json_type(evidence_json, '$.value_failure.failure_code') IS 'text')),
    CHECK (kind <> 'notification' OR (phase = 'failed' AND json_type(evidence_json, '$.value_failure') IS 'object' AND json_type(evidence_json, '$.attempt_id') IS NULL)
        OR (json_type(evidence_json, '$.attempt_id') IS 'text' AND length(json_extract(evidence_json, '$.attempt_id')) = 40 AND substr(json_extract(evidence_json, '$.attempt_id'), 1, 4) = 'ntf_')),
    CHECK (kind <> 'function' OR (phase = 'failed' AND json_type(evidence_json, '$.value_failure') IS 'object' AND json_type(evidence_json, '$.invocation_id') IS NULL)
        OR (json_type(evidence_json, '$.invocation_id') IS 'text' AND length(json_extract(evidence_json, '$.invocation_id')) = 40 AND substr(json_extract(evidence_json, '$.invocation_id'), 1, 4) = 'afi_')),
    CHECK (kind <> 'command' OR ((phase = 'interrupted' AND json_type(evidence_json, '$.command_id') IS NULL AND json_type(evidence_json, '$.correlation_id') IS NULL AND json_type(evidence_json, '$.verified_command_id') IS NULL)
        OR (phase = 'failed' AND json_type(evidence_json, '$.value_failure') IS 'object' AND json_type(evidence_json, '$.command_id') IS NULL AND json_type(evidence_json, '$.correlation_id') IS NULL AND json_type(evidence_json, '$.verified_command_id') IS NULL)
        OR (json_type(evidence_json, '$.command_id') IS 'text' AND length(json_extract(evidence_json, '$.command_id')) = 40 AND substr(json_extract(evidence_json, '$.command_id'), 1, 4) = 'cmd_'
            AND json_type(evidence_json, '$.correlation_id') IS 'text' AND length(json_extract(evidence_json, '$.correlation_id')) = 40 AND substr(json_extract(evidence_json, '$.correlation_id'), 1, 4) = 'cor_'))),
    CHECK (kind <> 'command' OR phase <> 'succeeded' OR (json_type(evidence_json, '$.verified_command_id') IS 'text' AND json_extract(evidence_json, '$.verified_command_id') = json_extract(evidence_json, '$.command_id') AND COALESCE(json_extract(evidence_json, '$.command_outcome') IN ('satisfied', 'dispatched'), 0))),
    CHECK (phase NOT IN ('failed', 'interrupted') OR json_type(evidence_json, '$.value_failure') IS 'object' OR (kind IN ('if', 'choose') AND json_type(evidence_json, '$.failure_code') IS 'text')
        OR (kind NOT IN ('if', 'choose') AND json_type(evidence_json, '$.reason_code') IS 'text' AND length(json_extract(evidence_json, '$.reason_code')) > 0)),
    CHECK (kind <> 'notification' OR phase <> 'succeeded' OR json_extract(evidence_json, '$.outcome') IS 'accepted'),
    CHECK (kind <> 'function' OR phase <> 'succeeded' OR (json_type(evidence_json, '$.catalog_revision') IS 'text' AND json_extract(evidence_json, '$.invocation_outcome') IS 'succeeded')),
    CHECK (kind NOT IN ('if', 'choose') OR ((phase = 'succeeded' AND COALESCE(json_extract(evidence_json, '$.outcome') IN ('then', 'else', 'branch', 'default', 'no_match'), 0))
        OR (phase = 'failed' AND COALESCE(json_extract(evidence_json, '$.outcome') IN ('unknown', 'error'), 0)))),
    CHECK (kind <> 'sub_automation' OR COALESCE(((phase IN ('running', 'succeeded', 'interrupted') OR (phase = 'failed' AND json_type(evidence_json, '$.child_run_id') IS 'text'))
            AND json_type(evidence_json, '$.child_run_id') IS 'text' AND length(json_extract(evidence_json, '$.child_run_id')) = 40 AND substr(json_extract(evidence_json, '$.child_run_id'), 1, 4) = 'arn_'
            AND json_type(evidence_json, '$.skip_id') IS NULL
            AND ((phase IN ('running', 'succeeded') AND json_type(evidence_json, '$.reason_code') IS NULL AND json_type(evidence_json, '$.child_status') IS NULL AND json_type(evidence_json, '$.child_failure_code') IS NULL)
                OR (phase = 'interrupted' AND json_extract(evidence_json, '$.reason_code') IN ('core_stopping', 'core_restarted', 'executor_fault') AND json_type(evidence_json, '$.child_status') IS NULL AND json_type(evidence_json, '$.child_failure_code') IS NULL)
                OR (phase = 'failed' AND ((json_extract(evidence_json, '$.reason_code') = 'automation_run_failed' AND json_extract(evidence_json, '$.child_status') = 'failed') OR (json_extract(evidence_json, '$.reason_code') = 'automation_run_interrupted' AND json_extract(evidence_json, '$.child_status') = 'interrupted')) AND json_type(evidence_json, '$.child_failure_code') IS 'text' AND length(json_extract(evidence_json, '$.child_failure_code')) > 0)))
        OR (phase = 'failed' AND json_type(evidence_json, '$.child_run_id') IS NULL AND json_type(evidence_json, '$.child_status') IS NULL AND json_type(evidence_json, '$.child_failure_code') IS NULL
            AND ((json_extract(evidence_json, '$.reason_code') IN ('automation_not_found', 'automation_busy') AND json_type(evidence_json, '$.skip_id') IS NULL)
                OR (json_extract(evidence_json, '$.reason_code') IN ('conditions_false', 'conditions_unknown') AND json_type(evidence_json, '$.skip_id') IS 'text' AND length(json_extract(evidence_json, '$.skip_id')) = 40 AND substr(json_extract(evidence_json, '$.skip_id'), 1, 4) = 'ask_'))), 0))
    ,CHECK (kind <> 'sub_automation' OR json_type(evidence_json, '$.skip_id') IS NULL OR (
        substr(json_extract(evidence_json, '$.skip_id'), 5) NOT GLOB '*[^0-9a-f-]*'
        AND length(replace(substr(json_extract(evidence_json, '$.skip_id'), 5), '-', '')) = 32
        AND substr(json_extract(evidence_json, '$.skip_id'), 13, 1) = '-'
        AND substr(json_extract(evidence_json, '$.skip_id'), 18, 2) = '-7'
        AND substr(json_extract(evidence_json, '$.skip_id'), 23, 1) = '-'
        AND substr(json_extract(evidence_json, '$.skip_id'), 24, 1) GLOB '[89ab]'
        AND substr(json_extract(evidence_json, '$.skip_id'), 28, 1) = '-'))
    ,CHECK (kind <> 'sub_automation' OR json_type(evidence_json, '$.child_run_id') IS NULL OR (
        substr(json_extract(evidence_json, '$.child_run_id'), 5) NOT GLOB '*[^0-9a-f-]*'
        AND length(replace(substr(json_extract(evidence_json, '$.child_run_id'), 5), '-', '')) = 32
        AND substr(json_extract(evidence_json, '$.child_run_id'), 13, 1) = '-'
        AND substr(json_extract(evidence_json, '$.child_run_id'), 18, 2) = '-7'
        AND substr(json_extract(evidence_json, '$.child_run_id'), 23, 1) = '-'
        AND substr(json_extract(evidence_json, '$.child_run_id'), 24, 1) GLOB '[89ab]'
        AND substr(json_extract(evidence_json, '$.child_run_id'), 28, 1) = '-'))
);
CREATE UNIQUE INDEX automation_step_executions_one_running_idx ON automation_step_executions(run_id) WHERE phase = 'running';
CREATE UNIQUE INDEX automation_step_executions_notification_attempt_idx ON automation_step_executions(json_extract(evidence_json, '$.attempt_id')) WHERE kind = 'notification';
CREATE UNIQUE INDEX automation_step_executions_function_invocation_idx ON automation_step_executions(json_extract(evidence_json, '$.invocation_id')) WHERE kind = 'function';
CREATE UNIQUE INDEX automation_step_executions_child_run_idx ON automation_step_executions(json_extract(evidence_json, '$.child_run_id')) WHERE kind = 'sub_automation' AND json_type(evidence_json, '$.child_run_id') IS 'text';
CREATE TABLE dashboards (
    id TEXT PRIMARY KEY NOT NULL,
    revision INTEGER NOT NULL CHECK (revision > 0),
    definition_json TEXT NOT NULL CHECK (json_valid(definition_json)),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE observation_rollups (
    entity_id TEXT NOT NULL,
    field_path TEXT NOT NULL,
    cell_start INTEGER NOT NULL CHECK (cell_start % 60 = 0),
    sample_count INTEGER NOT NULL CHECK (sample_count >= 0),
    null_count INTEGER NOT NULL CHECK (null_count >= 0),
    invalid_count INTEGER NOT NULL CHECK (invalid_count >= 0),
    sum_value TEXT NOT NULL,
    min_value,
    max_value,
    CHECK ((sample_count = 0) = (min_value IS NULL)
       AND (sample_count = 0) = (max_value IS NULL)),
    PRIMARY KEY (entity_id, field_path, cell_start)
) WITHOUT ROWID;
CREATE INDEX observation_rollups_cell_start_idx ON observation_rollups(cell_start);
CREATE TABLE state_changes (
    entity_id TEXT NOT NULL,
    field_path TEXT NOT NULL,
    observed_at TEXT NOT NULL,
    receive_order INTEGER NOT NULL,
    value_json TEXT NOT NULL CHECK (json_valid(value_json)),
    PRIMARY KEY (entity_id, field_path, observed_at, receive_order)
) WITHOUT ROWID;
CREATE INDEX state_changes_observed_at_idx ON state_changes(observed_at);
CREATE TABLE labels (
    id TEXT PRIMARY KEY CHECK (substr(id, 1, 4) = 'lbl_'),
    name TEXT NOT NULL CHECK (length(name) BETWEEN 1 AND 128),
    -- Uniqueness key derived by devices.NormalizeLabelName; unique across kinds.
    name_key TEXT NOT NULL UNIQUE,
    kind TEXT NOT NULL CHECK (kind IN ('area', 'tag')),
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);
CREATE TABLE device_tags (
    device_id TEXT NOT NULL REFERENCES devices(id) ON DELETE CASCADE,
    label_id TEXT NOT NULL REFERENCES labels(id) ON DELETE CASCADE,
    PRIMARY KEY (device_id, label_id)
);
CREATE INDEX device_tags_label_idx ON device_tags(label_id);
CREATE TABLE entity_tags (
    entity_id TEXT NOT NULL REFERENCES entities(id) ON DELETE CASCADE,
    label_id TEXT NOT NULL REFERENCES labels(id) ON DELETE CASCADE,
    PRIMARY KEY (entity_id, label_id)
);
CREATE INDEX entity_tags_label_idx ON entity_tags(label_id);
CREATE VIEW entity_effective_labels AS
SELECT e.id AS entity_id,
    CAST(COALESCE(e.area_id, d.area_id) AS TEXT) AS label_id,
    'area' AS kind,
    CASE WHEN e.area_id IS NOT NULL THEN 'entity' ELSE 'device' END AS source
FROM entities AS e
JOIN devices AS d ON d.id = e.device_id
WHERE COALESCE(e.area_id, d.area_id) IS NOT NULL
UNION ALL
SELECT et.entity_id, et.label_id, 'tag', 'entity'
FROM entity_tags AS et
UNION ALL
SELECT e.id, dt.label_id, 'tag', 'device'
FROM entities AS e
JOIN device_tags AS dt ON dt.device_id = e.device_id;
CREATE TABLE "automation_definition_revisions" (
    automation_id TEXT NOT NULL CHECK (length(automation_id) = 40 AND substr(automation_id, 1, 4) = 'aut_'),
    revision INTEGER NOT NULL CHECK (revision >= 1),
    definition_json TEXT NOT NULL CHECK (json_valid(definition_json)
        AND json_type(definition_json) = 'object'
        AND length(CAST(definition_json AS BLOB)) <= 131424),
    PRIMARY KEY (automation_id, revision)
);
CREATE TRIGGER automation_definition_revision_immutable BEFORE UPDATE ON automation_definition_revisions
BEGIN
    SELECT RAISE(ABORT, 'Automation definition revisions are immutable');
END;
CREATE VIEW automation_definitions AS
    SELECT head.id, head.revision, artifact.definition_json, head.created_at, head.updated_at
    FROM automations AS head JOIN automation_definition_revisions AS artifact
      ON artifact.automation_id = head.id AND artifact.revision = head.revision;
CREATE TABLE automation_sequences (
    automation_id TEXT NOT NULL REFERENCES automations(id) ON DELETE CASCADE,
    revision INTEGER NOT NULL CHECK (revision >= 1),
    trigger_id TEXT NOT NULL CHECK (length(trigger_id) BETWEEN 1 AND 63
        AND substr(trigger_id, 1, 1) GLOB '[a-z0-9]' AND trigger_id NOT GLOB '*[^a-z0-9_-]*'),
    activated_at TEXT NOT NULL,
    completed_json TEXT NOT NULL CHECK (json_valid(completed_json)
        AND json_type(completed_json) = 'array' AND json_array_length(completed_json) BETWEEN 0 AND 7),
    started_at TEXT, due_at TEXT, deadline TEXT,
    last_receive_order INTEGER CHECK (last_receive_order > 0),
    rearming INTEGER NOT NULL DEFAULT 0 CHECK (rearming IN (0, 1)),
    PRIMARY KEY (automation_id, revision, trigger_id),
    CHECK (rearming = 0 OR (json_array_length(completed_json) = 0 AND started_at IS NULL AND deadline IS NULL)),
    CHECK ((started_at IS NULL AND due_at IS NULL)
        OR (started_at IS NOT NULL AND due_at IS NOT NULL AND due_at > started_at AND started_at > activated_at)),
    CHECK (deadline IS NULL OR (json_array_length(completed_json) > 0 AND deadline > activated_at))
);
CREATE INDEX automation_sequences_due_idx ON automation_sequences(due_at, automation_id, trigger_id)
    WHERE due_at IS NOT NULL;
CREATE INDEX automation_sequences_deadline_idx ON automation_sequences(deadline, automation_id, trigger_id)
    WHERE deadline IS NOT NULL;
CREATE TABLE automation_history (
    id TEXT PRIMARY KEY CHECK ((length(id) = 40 AND substr(id, 1, 4) = 'arn_') OR (length(id) = 40 AND substr(id, 1, 4) = 'ask_')),
    automation_id TEXT NOT NULL CHECK (length(automation_id) = 40 AND substr(automation_id, 1, 4) = 'aut_'),
    automation_name TEXT NOT NULL CHECK (length(automation_name) BETWEEN 1 AND 200),
    kind TEXT NOT NULL CHECK (kind IN ('run', 'skip')),
    revision INTEGER NOT NULL CHECK (revision >= 1), recorded_at TEXT NOT NULL,
    fact_id TEXT CHECK (fact_id IS NULL OR (length(fact_id) = 40 AND substr(fact_id, 1, 4) = 'fct_')),
    fact_family TEXT CHECK (fact_family IS NULL OR fact_family IN ('observation', 'entity_event')),
    fact_entity_id TEXT CHECK (fact_entity_id IS NULL OR (length(fact_entity_id) = 40 AND substr(fact_entity_id, 1, 4) = 'ent_')),
    fact_variant TEXT, fact_causation_id TEXT,
    fact_value_json TEXT CHECK (fact_value_json IS NULL OR json_valid(fact_value_json)), fact_emitted_at TEXT,
    fact_previous_value_json TEXT CHECK (fact_previous_value_json IS NULL OR json_valid(fact_previous_value_json)),
    definition_revision INTEGER,
    run_source TEXT CHECK (run_source IS NULL OR run_source IN ('device_fact', 'manual', 'schedule', 'invocation', 'sequence')),
    run_status TEXT CHECK (run_status IS NULL OR run_status IN ('running', 'succeeded', 'failed', 'interrupted')),
    run_failure_code TEXT, run_started_at TEXT, run_completed_at TEXT,
    run_matched_trigger_ids_json TEXT CHECK (run_matched_trigger_ids_json IS NULL OR (json_valid(run_matched_trigger_ids_json) AND json_type(run_matched_trigger_ids_json) = 'array')),
    skip_matched_triggers_json TEXT CHECK (skip_matched_triggers_json IS NULL OR (json_valid(skip_matched_triggers_json) AND json_type(skip_matched_triggers_json) = 'array')),
    skip_reason TEXT CHECK (skip_reason IS NULL OR skip_reason IN ('automation_busy', 'stale_fact', 'conditions_false', 'conditions_unknown')),
    skip_source TEXT CHECK (skip_source IS NULL OR skip_source IN ('device_fact', 'manual', 'schedule', 'invocation', 'sequence')),
    condition_decision_json TEXT NOT NULL CHECK (json_valid(condition_decision_json) AND json_type(condition_decision_json) = 'object'),
    condition_mode TEXT NOT NULL DEFAULT 'not_configured' CHECK (condition_mode IN ('not_configured', 'not_evaluated', 'bypassed', 'evaluated')),
    condition_bypassed INTEGER NOT NULL DEFAULT 0 CHECK (condition_bypassed IN (0, 1)),
    condition_result TEXT CHECK (condition_result IS NULL OR condition_result IN ('true', 'false', 'unknown')),
    data_evidence TEXT NOT NULL DEFAULT 'legacy_unavailable' CHECK (data_evidence IN ('recorded', 'legacy_unavailable')),
    value_initialization_json TEXT CHECK (value_initialization_json IS NULL OR (json_valid(value_initialization_json) AND json_type(value_initialization_json) = 'object' AND length(CAST(value_initialization_json AS BLOB)) <= 131072)),
    parent_automation_id TEXT, parent_run_id TEXT, parent_step_id TEXT,
    sequence_evidence_json TEXT CHECK (sequence_evidence_json IS NULL OR
        (json_valid(sequence_evidence_json) AND json_type(sequence_evidence_json) = 'object')),
    CHECK ((COALESCE(run_source, skip_source) = 'sequence') = (sequence_evidence_json IS NOT NULL)),
    CHECK (sequence_evidence_json IS NULL OR (fact_previous_value_json IS NULL AND condition_bypassed = 0)),
    FOREIGN KEY (automation_id, definition_revision) REFERENCES automation_definition_revisions(automation_id, revision),
    CHECK ((fact_id IS NULL AND fact_family IS NULL AND fact_entity_id IS NULL AND fact_variant IS NULL AND fact_causation_id IS NULL AND fact_value_json IS NULL AND fact_emitted_at IS NULL)
        OR (fact_id IS NOT NULL AND fact_family IS NOT NULL AND fact_entity_id IS NOT NULL AND fact_variant IS NOT NULL AND fact_causation_id IS NOT NULL AND fact_emitted_at IS NOT NULL
            AND (fact_family <> 'observation' OR fact_value_json IS NOT NULL) AND (fact_family <> 'entity_event' OR fact_value_json IS NULL))),
    CHECK ((kind = 'run' AND definition_revision IS NOT NULL AND definition_revision = revision
            AND run_source IS NOT NULL AND run_status IS NOT NULL AND run_started_at IS NOT NULL AND run_matched_trigger_ids_json IS NOT NULL
            AND skip_matched_triggers_json IS NULL AND skip_reason IS NULL AND skip_source IS NULL
            AND json_type(condition_decision_json, '$.snapshot') IS NULL
            AND (run_status = 'running') = (run_completed_at IS NULL)
            AND (run_status IN ('failed', 'interrupted')) = (run_failure_code IS NOT NULL)
            AND ((run_source = 'device_fact' AND fact_id IS NOT NULL)
                OR (run_source = 'manual' AND fact_id IS NULL)
                OR (run_source = 'invocation' AND fact_id IS NULL AND json_array_length(run_matched_trigger_ids_json) = 0)
                OR (run_source = 'sequence' AND fact_id IS NULL AND json_array_length(run_matched_trigger_ids_json) = 1)
                OR (run_source = 'schedule' AND fact_id IS NULL AND json_array_length(run_matched_trigger_ids_json) BETWEEN 1 AND 32)))
        OR (kind = 'skip' AND definition_revision IS NULL AND skip_matched_triggers_json IS NOT NULL AND skip_reason IS NOT NULL AND skip_source IS NOT NULL
            AND ((skip_source = 'device_fact' AND fact_id IS NOT NULL AND json_array_length(skip_matched_triggers_json) > 0)
                OR (skip_source IN ('manual', 'invocation') AND fact_id IS NULL AND json_array_length(skip_matched_triggers_json) = 0 AND skip_reason IN ('conditions_false', 'conditions_unknown'))
                OR (skip_source = 'sequence' AND fact_id IS NULL AND json_array_length(skip_matched_triggers_json) = 1 AND skip_reason IN ('automation_busy', 'conditions_false', 'conditions_unknown'))
                OR (skip_source = 'schedule' AND fact_id IS NULL AND json_array_length(skip_matched_triggers_json) BETWEEN 1 AND 32 AND skip_reason IN ('automation_busy', 'conditions_false', 'conditions_unknown')))
            AND run_source IS NULL AND run_status IS NULL AND run_failure_code IS NULL AND run_started_at IS NULL AND run_completed_at IS NULL AND run_matched_trigger_ids_json IS NULL)),
    CHECK (COALESCE(run_source, skip_source) <> 'invocation' OR (condition_bypassed = 0 AND fact_previous_value_json IS NULL
        AND json_extract(condition_decision_json, '$.bypass_requested') IS 0)),
    CHECK ((COALESCE(run_source, skip_source) = 'invocation' AND parent_automation_id IS NOT NULL AND length(parent_automation_id) = 40 AND substr(parent_automation_id, 1, 4) = 'aut_'
        AND parent_run_id IS NOT NULL AND length(parent_run_id) = 40 AND substr(parent_run_id, 1, 4) = 'arn_'
        AND parent_step_id IS NOT NULL AND length(parent_step_id) BETWEEN 1 AND 63 AND substr(parent_step_id, 1, 1) GLOB '[a-z0-9]' AND parent_step_id NOT GLOB '*[^a-z0-9_-]*')
        OR (COALESCE(run_source, skip_source) <> 'invocation' AND parent_automation_id IS NULL AND parent_run_id IS NULL AND parent_step_id IS NULL)),
    CHECK (COALESCE(run_source, skip_source) <> 'invocation' OR (
        substr(parent_automation_id, 5) NOT GLOB '*[^0-9a-f-]*' AND substr(parent_run_id, 5) NOT GLOB '*[^0-9a-f-]*'
        AND length(replace(substr(parent_automation_id, 5), '-', '')) = 32 AND length(replace(substr(parent_run_id, 5), '-', '')) = 32
        AND substr(parent_automation_id, 13, 1) = '-' AND substr(parent_automation_id, 18, 2) = '-7' AND substr(parent_automation_id, 23, 1) = '-' AND substr(parent_automation_id, 24, 1) GLOB '[89ab]' AND substr(parent_automation_id, 28, 1) = '-'
        AND substr(parent_run_id, 13, 1) = '-' AND substr(parent_run_id, 18, 2) = '-7' AND substr(parent_run_id, 23, 1) = '-' AND substr(parent_run_id, 24, 1) GLOB '[89ab]' AND substr(parent_run_id, 28, 1) = '-')),
    CHECK (COALESCE(run_source, skip_source) <> 'schedule' OR (
        fact_previous_value_json IS NULL AND condition_bypassed = 0 AND json_extract(condition_decision_json, '$.bypass_requested') IS 0
        AND json_extract(condition_decision_json, '$.mode') IS condition_mode AND condition_mode IN ('not_configured', 'not_evaluated', 'evaluated')
        AND ((kind = 'run' AND ((condition_mode = 'not_configured' AND condition_result IS NULL) OR (condition_mode = 'evaluated' AND condition_result IS NOT NULL AND condition_result = 'true')))
            OR (kind = 'skip' AND ((skip_reason = 'automation_busy' AND condition_mode IN ('not_configured', 'not_evaluated') AND condition_result IS NULL)
                OR (skip_reason = 'conditions_false' AND condition_mode = 'evaluated' AND condition_result IS NOT NULL AND condition_result = 'false')
                OR (skip_reason = 'conditions_unknown' AND condition_mode = 'evaluated' AND condition_result IS NOT NULL AND condition_result = 'unknown'))))))
);
CREATE INDEX automation_history_page_idx ON automation_history(automation_id, recorded_at DESC, id DESC);
CREATE UNIQUE INDEX automation_history_one_running_run_idx ON automation_history(automation_id) WHERE kind = 'run' AND run_status = 'running';
CREATE UNIQUE INDEX automation_history_fact_outcome_idx ON automation_history(fact_id, automation_id) WHERE fact_id IS NOT NULL;
CREATE INDEX automation_history_retention_idx ON automation_history(recorded_at, id) WHERE kind = 'skip' OR run_status <> 'running';
CREATE INDEX automation_history_definition_revision_idx ON automation_history(automation_id, definition_revision) WHERE definition_revision IS NOT NULL;
CREATE TRIGGER automation_schedule_history_insert BEFORE INSERT ON automation_history WHEN COALESCE(NEW.run_source, NEW.skip_source) = 'schedule'
BEGIN
    SELECT RAISE(ABORT, 'schedule history requires Cron Trigger provenance') WHERE
        (NEW.kind = 'skip' AND EXISTS (SELECT 1 FROM json_each(NEW.skip_matched_triggers_json) WHERE type <> 'object' OR json_extract(value, '$.kind') IS NOT 'cron'))
        OR (NEW.kind = 'run' AND EXISTS (SELECT 1 FROM json_each(NEW.run_matched_trigger_ids_json) AS matched WHERE matched.type <> 'text' OR NOT EXISTS
            (SELECT 1 FROM automation_definition_revisions AS artifact, json_each(artifact.definition_json, '$.triggers') AS trigger
             WHERE artifact.automation_id = NEW.automation_id AND artifact.revision = NEW.definition_revision AND json_extract(trigger.value, '$.id') = matched.value AND json_extract(trigger.value, '$.kind') = 'cron')));
END;
CREATE TRIGGER automation_schedule_history_update BEFORE UPDATE ON automation_history WHEN COALESCE(NEW.run_source, NEW.skip_source) = 'schedule'
BEGIN
    SELECT RAISE(ABORT, 'schedule history requires Cron Trigger provenance') WHERE
        (NEW.kind = 'skip' AND EXISTS (SELECT 1 FROM json_each(NEW.skip_matched_triggers_json) WHERE type <> 'object' OR json_extract(value, '$.kind') IS NOT 'cron'))
        OR (NEW.kind = 'run' AND EXISTS (SELECT 1 FROM json_each(NEW.run_matched_trigger_ids_json) AS matched WHERE matched.type <> 'text' OR NOT EXISTS
            (SELECT 1 FROM automation_definition_revisions AS artifact, json_each(artifact.definition_json, '$.triggers') AS trigger
             WHERE artifact.automation_id = NEW.automation_id AND artifact.revision = NEW.definition_revision AND json_extract(trigger.value, '$.id') = matched.value AND json_extract(trigger.value, '$.kind') = 'cron')));
END;
INSERT INTO "goose_db_version" ("id", "version_id", "is_applied", "tstamp") VALUES
  (1, 0, 1, '2026-01-01 00:00:00'),
  (2, 1, 1, '2026-01-01 00:00:00'),
  (3, 2, 1, '2026-01-01 00:00:00'),
  (4, 3, 1, '2026-01-01 00:00:00'),
  (5, 4, 1, '2026-01-01 00:00:00'),
  (6, 5, 1, '2026-01-01 00:00:00'),
  (7, 6, 1, '2026-01-01 00:00:00'),
  (8, 7, 1, '2026-01-01 00:00:00'),
  (9, 8, 1, '2026-01-01 00:00:00'),
  (10, 9, 1, '2026-01-01 00:00:00'),
  (11, 10, 1, '2026-01-01 00:00:00'),
  (12, 11, 1, '2026-01-01 00:00:00'),
  (13, 12, 1, '2026-01-01 00:00:00'),
  (14, 13, 1, '2026-01-01 00:00:00'),
  (15, 14, 1, '2026-01-01 00:00:00'),
  (16, 15, 1, '2026-01-01 00:00:00'),
  (17, 16, 1, '2026-01-01 00:00:00'),
  (18, 17, 1, '2026-01-01 00:00:00'),
  (19, 18, 1, '2026-01-01 00:00:00'),
  (20, 19, 1, '2026-01-01 00:00:00'),
  (21, 20, 1, '2026-01-01 00:00:00'),
  (22, 21, 1, '2026-01-01 00:00:00'),
  (23, 22, 1, '2026-01-01 00:00:00'),
  (24, 23, 1, '2026-01-01 00:00:00'),
  (25, 24, 1, '2026-01-01 00:00:00'),
  (26, 25, 1, '2026-01-01 00:00:00'),
  (27, 26, 1, '2026-01-01 00:00:00'),
  (28, 27, 1, '2026-01-01 00:00:00'),
  (29, 28, 1, '2026-01-01 00:00:00'),
  (30, 29, 1, '2026-01-01 00:00:00'),
  (31, 30, 1, '2026-01-01 00:00:00'),
  (32, 31, 1, '2026-01-01 00:00:00'),
  (33, 32, 1, '2026-01-01 00:00:00'),
  (34, 33, 1, '2026-01-01 00:00:00'),
  (35, 34, 1, '2026-01-01 00:00:00'),
  (36, 35, 1, '2026-01-01 00:00:00'),
  (37, 36, 1, '2026-01-01 00:00:00');
COMMIT;
