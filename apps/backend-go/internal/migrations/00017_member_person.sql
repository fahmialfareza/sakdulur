-- "This is me": the person in the tree that a member is. One member per person. People are soft-deleted, so
-- deletePersonRepo clears the link itself (the foreign key covers hard deletes only).

-- +goose Up
ALTER TABLE tree_members ADD COLUMN person_id text REFERENCES people (id) ON DELETE SET NULL;
CREATE UNIQUE INDEX idx_tree_members_person ON tree_members (tree_id, person_id) WHERE person_id IS NOT NULL;

-- +goose Down
DROP INDEX IF EXISTS idx_tree_members_person;
ALTER TABLE tree_members DROP COLUMN person_id;
