-- +goose Up
-- Retirement is a reversible marker: a later claim clears it. Nothing is deleted.
ALTER TABLE adapter_instances ADD COLUMN retired_at TEXT;

-- +goose Down
-- Downgrade forgets every retirement.
ALTER TABLE adapter_instances DROP COLUMN retired_at;
