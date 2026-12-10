-- +goose Up
-- Hold kinds beyond held_state store cause evidence beside the shared hold window.
ALTER TABLE automation_history ADD COLUMN hold_evidence_json TEXT CHECK (
    hold_evidence_json IS NULL OR (
        json_valid(hold_evidence_json) AND json_type(hold_evidence_json) = 'object'
    )
);

-- +goose Down
ALTER TABLE automation_history DROP COLUMN hold_evidence_json;
