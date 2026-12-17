-- +goose Up
-- A display name (shown instead of the username when set) and an avatar image. The avatar is
-- the name of a file in the image store, like items.cover_path.
ALTER TABLE users ADD COLUMN display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN avatar_path TEXT;

-- +goose Down
ALTER TABLE users DROP COLUMN avatar_path;
ALTER TABLE users DROP COLUMN display_name;
