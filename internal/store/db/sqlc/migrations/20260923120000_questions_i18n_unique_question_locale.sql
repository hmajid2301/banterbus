-- +goose Up
-- +goose StatementBegin

-- The original constraint was UNIQUE (question, locale) on the translated text,
-- which forbids the same text across different questions and permits duplicate
-- locales for one question. Replace it with the intended key.
ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_locale_key;

-- The old constraint permitted duplicate locales for one question. Drop the
-- duplicates deterministically (keep the newest row per question/locale)
-- before adding the new key, or the ADD CONSTRAINT below aborts the migration.
DELETE FROM questions_i18n duplicates
USING questions_i18n originals
WHERE duplicates.question_id = originals.question_id
    AND duplicates.locale = originals.locale
    AND (duplicates.created_at, duplicates.ctid) < (originals.created_at, originals.ctid);

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_id_locale_key UNIQUE (question_id, locale);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE questions_i18n
    DROP CONSTRAINT IF EXISTS questions_i18n_question_id_locale_key;

-- The new regime allows identical text across questions, which the old key
-- rejects. Dedupe before restoring it so a rollback cannot abort.
DELETE FROM questions_i18n duplicates
USING questions_i18n originals
WHERE duplicates.question = originals.question
    AND duplicates.locale = originals.locale
    AND (duplicates.created_at, duplicates.ctid) < (originals.created_at, originals.ctid);

ALTER TABLE questions_i18n
    ADD CONSTRAINT questions_i18n_question_locale_key UNIQUE (question, locale);

-- +goose StatementEnd
