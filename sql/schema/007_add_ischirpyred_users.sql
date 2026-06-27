-- +goose Up
ALTER TABLE users ADD COLUMN is_chirpy BOOLEAN DEFAULT FALSE;

-- +goose Down
ALTER TABLE users DROP COLUMN is_chirpy;