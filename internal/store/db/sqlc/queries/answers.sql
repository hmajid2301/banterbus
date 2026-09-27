-- name: UpsertFibbingItAnswer :one
INSERT INTO fibbing_it_answers (id, answer, round_id, player_id)
SELECT
    $1,
    $2,
    $3,
    $4
FROM fibbing_it_rounds AS fir
JOIN game_state AS gs ON fir.game_state_id = gs.id
WHERE
    fir.id = $3
    AND gs.state = 'FibbingITQuestion'
ON CONFLICT (player_id, round_id) DO UPDATE
    SET
        answer = excluded.answer,
        updated_at = CURRENT_TIMESTAMP
RETURNING *;


-- name: GetAnswerIsReadyByPlayerID :one
SELECT COALESCE(fa.is_ready, FALSE) AS is_ready
FROM fibbing_it_answers fa
WHERE
    fa.player_id = $1
    AND fa.round_id = (
        SELECT fir.id
        FROM fibbing_it_rounds fir
        JOIN game_state gs ON fir.game_state_id = gs.id
        JOIN rooms_players rp ON gs.room_id = rp.room_id
        WHERE rp.player_id = $1
        ORDER BY fir.created_at DESC
        LIMIT 1
    );


-- name: ToggleAnswerIsReady :one
UPDATE fibbing_it_answers AS fa SET is_ready = NOT is_ready
WHERE
    fa.player_id = $1
    AND fa.round_id = (
        SELECT fir.id
        FROM fibbing_it_rounds fir
        JOIN game_state gs ON fir.game_state_id = gs.id
        JOIN rooms_players rp ON gs.room_id = rp.room_id
        WHERE rp.player_id = $1
        ORDER BY fir.created_at DESC
        LIMIT 1
    )
RETURNING *;


-- name: GetAllPlayerAnswerIsReady :one
WITH latest_round AS (
    SELECT
        fir.id AS round_id,
        gs.room_id
    FROM game_state gs
    JOIN fibbing_it_rounds fir ON fir.game_state_id = gs.id
    WHERE gs.id = $1
    ORDER BY fir.created_at DESC
    LIMIT 1
)

SELECT COUNT(rp.*) = SUM(CASE WHEN COALESCE(fa.is_ready, FALSE) THEN 1 ELSE 0 END) AS all_players_ready
FROM rooms_players rp
CROSS JOIN latest_round lr
LEFT JOIN fibbing_it_answers fa ON fa.player_id = rp.player_id AND fa.round_id = lr.round_id
WHERE rp.room_id = lr.room_id;


-- name: GetAllPlayerAnswerIsReadyByPlayerID :one
WITH latest_round AS (
    SELECT
        fir.id AS round_id,
        gs.room_id
    FROM game_state gs
    JOIN fibbing_it_rounds fir ON fir.game_state_id = gs.id
    JOIN rooms_players rp_lookup ON gs.room_id = rp_lookup.room_id
    WHERE rp_lookup.player_id = $1
    ORDER BY gs.created_at DESC, fir.created_at DESC
    LIMIT 1
)

SELECT COUNT(rp.*) = SUM(CASE WHEN COALESCE(fa.is_ready, FALSE) THEN 1 ELSE 0 END) AS all_players_ready
FROM rooms_players rp
CROSS JOIN latest_round lr
LEFT JOIN fibbing_it_answers fa ON fa.player_id = rp.player_id AND fa.round_id = lr.round_id
WHERE rp.room_id = lr.room_id;
