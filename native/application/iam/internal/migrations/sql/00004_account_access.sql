-- +goose Up
ALTER TABLE s_user ADD COLUMN session_version bigint NOT NULL DEFAULT 0;
ALTER TABLE s_role ALTER COLUMN data_scope SET DEFAULT 5;
-- +goose Down
ALTER TABLE s_role ALTER COLUMN data_scope SET DEFAULT 1;
ALTER TABLE s_user DROP COLUMN session_version;
