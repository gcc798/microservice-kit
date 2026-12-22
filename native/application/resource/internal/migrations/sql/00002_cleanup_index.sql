-- +goose Up
CREATE INDEX idx_attachment_cleanup ON biz_attachment (id)
WHERE status = 2 OR (status = 0 AND expire_time IS NOT NULL);

-- +goose Down
DROP INDEX idx_attachment_cleanup;
