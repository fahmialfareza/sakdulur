-- Spanish ("es") joins "en" and "id" as an interface language.

-- +goose Up
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_locale_check;
ALTER TABLE users ADD CONSTRAINT users_locale_check CHECK (locale IN ('en', 'id', 'es'));

-- +goose Down
UPDATE users SET locale = NULL WHERE locale = 'es';
ALTER TABLE users DROP CONSTRAINT IF EXISTS users_locale_check;
ALTER TABLE users ADD CONSTRAINT users_locale_check CHECK (locale IN ('en', 'id'));
