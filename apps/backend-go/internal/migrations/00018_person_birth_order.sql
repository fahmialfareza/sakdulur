-- "Anak ke-… dari … bersaudara": a person's birth order among their parents' children and how many children
-- there were, typed by hand. For relatives whose birth date is unknown, and for families only partly in the
-- tree. NULL = not set; the order is then worked out from the tree.

-- +goose Up
ALTER TABLE people
    ADD COLUMN birth_order smallint CHECK (birth_order BETWEEN 1 AND 99),
    ADD COLUMN birth_order_total smallint CHECK (birth_order_total BETWEEN 1 AND 99),
    ADD CONSTRAINT people_birth_order_within_total CHECK (birth_order IS NULL OR birth_order_total IS NULL OR birth_order <= birth_order_total);

-- +goose Down
ALTER TABLE people
    DROP CONSTRAINT IF EXISTS people_birth_order_within_total,
    DROP COLUMN birth_order_total,
    DROP COLUMN birth_order;
