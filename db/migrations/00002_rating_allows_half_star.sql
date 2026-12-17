-- +goose Up
-- Ratings are stored in half-star units. Allow 1 (= 0.5 stars) as well as 2..10, so the
-- left half of the first star in the UI is a valid rating.
ALTER TABLE items DROP CONSTRAINT items_rating_check;
ALTER TABLE items ADD CONSTRAINT items_rating_check CHECK (rating BETWEEN 1 AND 10);

-- +goose Down
UPDATE items SET rating = NULL WHERE rating = 1;
ALTER TABLE items DROP CONSTRAINT items_rating_check;
ALTER TABLE items ADD CONSTRAINT items_rating_check CHECK (rating BETWEEN 2 AND 10);
