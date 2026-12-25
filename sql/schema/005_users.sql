-- +goose Up
ALTER TABLE users
ADD is_chirpy_red BOOLEAN NOT NULL
CONSTRAINT DF_Red DEFAULT (FALSE);

-- +goose Down
ALTER TABLE users
DROP COLUMN is_chirpy_red;