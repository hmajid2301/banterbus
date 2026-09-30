-- +goose Up
-- +goose StatementBegin

-- The original constraint was UNIQUE (question, locale) on the translated text,
-- which forbids the same text across different questions and permits duplicate
-- locales for one question. Replace it with the intended key.
ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_locale_key;

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_id_locale_key UNIQUE (question_id, locale);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_id_locale_key;

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_locale_key UNIQUE (question, locale);

-- +goose StatementEnd
