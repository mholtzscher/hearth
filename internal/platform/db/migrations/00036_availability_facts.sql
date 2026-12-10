-- +goose Up
-- Availability Facts join the Device Fact stream. SQLite cannot alter a CHECK
-- constraint, so the pending set is rebuilt with the same columns plus the
-- availability family's evidence and the same durable pending-set semantics.
CREATE TABLE device_facts_outbox_new (
    enqueue_order    INTEGER PRIMARY KEY AUTOINCREMENT,
    fact_id          TEXT NOT NULL UNIQUE CHECK (
        length(fact_id) = 40 AND substr(fact_id, 1, 4) = 'fct_'
    ),
    family           TEXT NOT NULL CHECK (family IN ('observation', 'entity-event', 'availability')),
    entity_id        TEXT NOT NULL CHECK (
        length(entity_id) = 40 AND substr(entity_id, 1, 4) = 'ent_'
    ),
    variant          TEXT NOT NULL CHECK (
        (family = 'observation' AND variant IN ('applied', 'unchanged'))
        OR (family = 'entity-event'
            AND length(variant) BETWEEN 1 AND 63
            AND substr(variant, 1, 1) GLOB '[a-z0-9]'
            AND variant NOT GLOB '*[^a-z0-9_-]*')
        OR (family = 'availability' AND variant IN ('available', 'unavailable', 'unknown'))
    ),
    source_id        TEXT NOT NULL CHECK (
        (family = 'observation' AND length(source_id) = 40 AND substr(source_id, 1, 4) = 'obs_')
        OR (family = 'entity-event' AND length(source_id) = 40 AND substr(source_id, 1, 4) = 'evt_')
        OR (family = 'availability'
            AND substr(source_id, 1, 4) = 'hlt_'
            AND length(source_id) > 4
            AND substr(source_id, 5, 1) GLOB '[1-9]'
            AND substr(source_id, 5) NOT GLOB '*[^0-9]*')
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
    recorded_at         TEXT,
    previous_value_json TEXT CHECK (previous_value_json IS NULL OR json_valid(previous_value_json)),
    -- Availability evidence. One row carries the effective status in variant,
    -- the transition identity in source_id, and the remaining published data
    -- fields here; the other families leave every one of these NULL.
    availability_previous_status TEXT CHECK (
        availability_previous_status IS NULL
        OR availability_previous_status IN ('available', 'unavailable', 'unknown')
    ),
    availability_source TEXT CHECK (
        availability_source IS NULL
        OR availability_source IN ('core', 'entity_report', 'adapter_health')
    ),
    availability_reason_code TEXT CHECK (
        availability_reason_code IS NULL OR (
            length(availability_reason_code) BETWEEN 1 AND 128
            AND availability_reason_code GLOB '*.*'
            AND availability_reason_code NOT GLOB '*[^a-z0-9._-]*'
        )
    ),
    availability_receive_order INTEGER CHECK (
        availability_receive_order IS NULL OR availability_receive_order > 0
    ),
    CHECK (
        (family = 'observation'
            AND value_json IS NOT NULL
            AND adapter_received_at IS NOT NULL
            AND observed_at IS NOT NULL
            AND reported_at IS NULL
            AND received_at IS NULL
            AND recorded_at IS NULL
            AND availability_previous_status IS NULL
            AND availability_source IS NULL
            AND availability_reason_code IS NULL
            AND availability_receive_order IS NULL)
        OR (family = 'entity-event'
            AND value_json IS NULL
            AND adapter_received_at IS NULL
            AND source_updated_at IS NULL
            AND observed_at IS NULL
            AND reported_at IS NOT NULL
            AND received_at IS NOT NULL
            AND recorded_at IS NOT NULL
            AND availability_previous_status IS NULL
            AND availability_source IS NULL
            AND availability_reason_code IS NULL
            AND availability_receive_order IS NULL)
        OR (family = 'availability'
            AND value_json IS NULL
            AND previous_value_json IS NULL
            AND adapter_received_at IS NULL
            AND source_updated_at IS NULL
            AND observed_at IS NOT NULL
            AND reported_at IS NULL
            AND received_at IS NULL
            AND recorded_at IS NULL
            AND availability_source IS NOT NULL
            AND availability_receive_order IS NOT NULL)
    )
);
INSERT INTO device_facts_outbox_new (
    enqueue_order, fact_id, family, entity_id, variant, source_id, correlation_id, created_at,
    traceparent, tracestate, value_json, previous_value_json, adapter_received_at, source_updated_at,
    observed_at, reported_at, received_at, recorded_at
)
SELECT enqueue_order, fact_id, family, entity_id, variant, source_id, correlation_id, created_at,
    traceparent, tracestate, value_json, previous_value_json, adapter_received_at, source_updated_at,
    observed_at, reported_at, received_at, recorded_at
FROM device_facts_outbox;
DROP TABLE device_facts_outbox;
ALTER TABLE device_facts_outbox_new RENAME TO device_facts_outbox;

-- +goose Down
-- A downgraded binary cannot publish an availability fact, so the pending rows
-- for that family are dropped with the columns. Observation and Entity Event
-- pending facts survive.
CREATE TABLE device_facts_outbox_old (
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
    recorded_at         TEXT,
    previous_value_json TEXT CHECK (previous_value_json IS NULL OR json_valid(previous_value_json)),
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
INSERT INTO device_facts_outbox_old (
    enqueue_order, fact_id, family, entity_id, variant, source_id, correlation_id, created_at,
    traceparent, tracestate, value_json, previous_value_json, adapter_received_at, source_updated_at,
    observed_at, reported_at, received_at, recorded_at
)
SELECT enqueue_order, fact_id, family, entity_id, variant, source_id, correlation_id, created_at,
    traceparent, tracestate, value_json, previous_value_json, adapter_received_at, source_updated_at,
    observed_at, reported_at, received_at, recorded_at
FROM device_facts_outbox
WHERE family <> 'availability';
DROP TABLE device_facts_outbox;
ALTER TABLE device_facts_outbox_old RENAME TO device_facts_outbox;
