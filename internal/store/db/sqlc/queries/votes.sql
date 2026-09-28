-- name: UpsertFibbingItVote :one
INSERT INTO fibbing_it_votes (id, player_id, voted_for_player_id, round_id)
SELECT
    $1,
    $2,
    $3,
    $4
FROM fibbing_it_rounds AS fir
JOIN game_state AS gs ON fir.game_state_id = gs.id
WHERE
    fir.id = $4
    AND gs.state = 'FibbingItVoting'
ON CONFLICT (player_id, round_id) DO UPDATE
    SET
        updated_at = CURRENT_TIMESTAMP,
        player_id = excluded.player_id,
        voted_for_player_id = excluded.voted_for_player_id,
        round_id = excluded.round_id
RETURNING *;


-- name: GetVoteIsReadyByPlayerID :one
SELECT COALESCE(fv.is_ready, FALSE) AS is_ready
FROM fibbing_it_votes fv
WHERE
    fv.player_id = $1
    AND fv.round_id = (
        SELECT fir.id
        FROM fibbing_it_rounds fir
        JOIN game_state gs ON fir.game_state_id = gs.id
        JOIN rooms_players rp ON gs.room_id = rp.room_id
        WHERE rp.player_id = $1
        ORDER BY fir.created_at DESC
        LIMIT 1
    );


-- name: ToggleVotingIsReady :one
UPDATE fibbing_it_votes AS fv SET is_ready = NOT is_ready
WHERE
    fv.player_id = $1
    AND fv.round_id = (
        SELECT fir.id
        FROM fibbing_it_rounds fir
        JOIN game_state gs ON fir.game_state_id = gs.id
        JOIN rooms_players rp ON gs.room_id = rp.room_id
        WHERE rp.player_id = $1
        ORDER BY fir.created_at DESC
        LIMIT 1
    )
RETURNING *;


-- name: GetAllPlayersVotingIsReady :one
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

SELECT COUNT(rp.*) = SUM(CASE WHEN COALESCE(fv.is_ready, FALSE) THEN 1 ELSE 0 END) AS all_players_ready
FROM rooms_players rp
CROSS JOIN latest_round lr
LEFT JOIN fibbing_it_votes fv ON fv.player_id = rp.player_id AND fv.round_id = lr.round_id
WHERE rp.room_id = lr.room_id;


-- name: GetAllPlayersVotingIsReadyByPlayerID :one
SELECT
    COUNT(*)
    = SUM(CASE WHEN COALESCE(fa.is_ready, FALSE) THEN 1 ELSE 0 END)
        AS all_players_ready
FROM rooms_players rp
LEFT JOIN fibbing_it_votes fa
    ON fa.player_id = rp.player_id AND fa.round_id = (
        SELECT fir.id
        FROM fibbing_it_rounds fir
        JOIN game_state gs ON fir.game_state_id = gs.id
        WHERE gs.room_id = rp.room_id
        ORDER BY fir.created_at DESC
        LIMIT 1
    )
JOIN game_state gs ON gs.room_id = rp.room_id
WHERE rp.room_id = (
    SELECT room_id
    FROM rooms_players rp
    WHERE rp.player_id = $1
    LIMIT 1
);
