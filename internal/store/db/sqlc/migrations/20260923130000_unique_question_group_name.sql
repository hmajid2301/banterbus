-- +goose Up
-- +goose StatementBegin

-- Group names are resolved by name (`GetGroupByName`), so duplicates make
-- lookups ambiguous. Repoint questions at the earliest group with each name,
-- then drop the later duplicates before enforcing uniqueness.
UPDATE questions q
SET group_id = keeper.id
FROM questions_groups duplicate
JOIN LATERAL (
    SELECT id
    FROM questions_groups candidate
    WHERE candidate.group_name = duplicate.group_name
    ORDER BY candidate.created_at, candidate.ctid
    LIMIT 1
) keeper ON true
WHERE q.group_id = duplicate.id
    AND duplicate.id <> keeper.id;

DELETE FROM questions_groups duplicate
USING questions_groups keeper
WHERE duplicate.group_name = keeper.group_name
    AND (duplicate.created_at, duplicate.ctid) > (keeper.created_at, keeper.ctid);

ALTER TABLE questions_groups
    ADD CONSTRAINT questions_groups_group_name_key UNIQUE (group_name);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

ALTER TABLE questions_groups
    DROP CONSTRAINT IF EXISTS questions_groups_group_name_key;

-- +goose StatementEnd
