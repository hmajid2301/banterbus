-- name: AddQuestion :one
INSERT INTO questions (id, game_name, group_id, round_type) VALUES (
    $1, $2, $3, $4
) RETURNING *;


-- name: AddQuestionTranslation :one
INSERT INTO questions_i18n (id, question, locale, question_id) VALUES (
    $1, $2, $3, $4
) RETURNING *;


-- name: GetRandomQuestionByRound :many
SELECT
    qi.*,
    random_question.group_id,
    random_question.id
FROM questions_i18n qi
JOIN (
    SELECT
        q.id,
        q.group_id
    FROM questions q
    WHERE
        q.game_name = $1
        AND q.round_type = $2
        AND q.enabled = TRUE
        AND q.id NOT IN (
            SELECT normal_question_id FROM fibbing_it_rounds
            WHERE game_state_id = $3
        )
    ORDER BY RANDOM()
    LIMIT 1
) random_question ON qi.question_id = random_question.id;


-- name: GetRandomQuestionInGroup :many
SELECT
    qi.*,
    random_question.id
FROM questions_i18n qi
JOIN (
    SELECT q.id
    FROM questions q
    JOIN questions_groups qg ON q.group_id = qg.id
    WHERE
        (sqlc.arg(group_type)::text = '' OR qg.group_type = sqlc.arg(group_type))
        AND q.group_id = sqlc.arg(group_id)
        AND q.enabled = TRUE
        AND q.id != sqlc.arg(excluded_question_id)
        AND q.round_type = sqlc.arg(round_type)
        AND q.id NOT IN (
            SELECT fibber_question_id FROM fibbing_it_rounds
            WHERE game_state_id = sqlc.arg(game_state_id)
        )
    ORDER BY RANDOM()
    LIMIT 1
) random_question ON qi.question_id = random_question.id;


-- name: GetQuestionWithLocalesById :many
SELECT
    qi.*,
    q.group_id,
    q.id
FROM questions_i18n qi
JOIN questions q ON qi.question_id = q.id
WHERE q.id = $1;


-- name: DisableQuestion :one
UPDATE questions SET enabled = FALSE
WHERE id = $1 RETURNING *;


-- name: EnableQuestion :one
UPDATE questions SET enabled = TRUE
WHERE id = $1 RETURNING *;


-- name: AddGroup :one
INSERT INTO questions_groups (id, group_name, group_type)
VALUES ($1, $2, $3)
RETURNING *;


-- name: GetGroups :many
SELECT *
FROM
    questions_groups
ORDER BY group_name DESC;


-- name: GetGroupByName :one
SELECT *
FROM
    questions_groups
WHERE
    group_name = $1;


-- name: GetQuestions :many
SELECT
    q.*,
    qi.question,
    qi.locale,
    qg.group_name,
    qg.group_type
FROM questions q
JOIN questions_i18n qi ON q.id = qi.question_id
JOIN questions_groups qg ON q.group_id = qg.id
WHERE
    ($1::text = '' OR qi.locale = $1)
    AND ($2::text = '' OR q.round_type = $2)
    AND ($3::text = '' OR qg.group_name = $3)
    AND q.enabled = COALESCE(sqlc.narg(enabled)::boolean, q.enabled)
ORDER BY q.created_at DESC
LIMIT sqlc.arg(limit_count) OFFSET sqlc.arg(offset_count);


-- name: GetQuestionByID :one
SELECT
    q.id, q.created_at, q.updated_at, q.game_name, q.round_type, q.enabled, q.group_id,
    qg.group_name,
    qg.group_type
FROM questions q
JOIN questions_groups qg ON q.group_id = qg.id
WHERE q.id = $1;


-- name: GetQuestionTranslations :many
SELECT id, created_at, updated_at, question, locale, question_id
FROM questions_i18n
WHERE question_id = $1
ORDER BY locale;


-- name: UpdateQuestion :one
UPDATE questions
SET round_type = $2, group_id = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, created_at, updated_at, game_name, round_type, enabled, group_id;


-- name: DeleteQuestionCascade :execrows
WITH deleted_translations AS (
    DELETE FROM questions_i18n WHERE question_id = sqlc.arg(question_id)
)
DELETE FROM questions WHERE questions.id = sqlc.arg(question_id);


-- name: CountRoundsByQuestion :one
SELECT count(*)
FROM fibbing_it_rounds
WHERE normal_question_id = sqlc.arg(question_id) OR fibber_question_id = sqlc.arg(question_id);


-- name: UpsertQuestionTranslation :one
INSERT INTO questions_i18n (id, question, locale, question_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT (question_id, locale)
DO UPDATE SET question = EXCLUDED.question, updated_at = CURRENT_TIMESTAMP
RETURNING id, created_at, updated_at, question, locale, question_id;


-- name: DeleteQuestionTranslation :execrows
DELETE FROM questions_i18n
WHERE question_id = sqlc.arg(question_id) AND locale = sqlc.arg(locale);


-- name: GetGroupByID :one
SELECT id, created_at, updated_at, group_name, group_type
FROM questions_groups
WHERE id = $1;


-- name: UpdateGroup :one
UPDATE questions_groups
SET group_name = $2, group_type = $3, updated_at = CURRENT_TIMESTAMP
WHERE id = $1
RETURNING id, created_at, updated_at, group_name, group_type;


-- name: DeleteGroup :execrows
DELETE FROM questions_groups WHERE id = $1;


-- name: CountQuestionsByGroup :one
SELECT count(*) FROM questions WHERE group_id = sqlc.arg(group_id);
