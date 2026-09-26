-- name: AddGameState :one
INSERT INTO game_state (id, room_id, submit_deadline, state) VALUES (
    $1, $2, $3, $4
) RETURNING *;


-- name: UpdateGameState :one
UPDATE game_state SET state = $1, submit_deadline = $2
WHERE id = $3 RETURNING *;


-- name: GetGameStateByPlayerID :one
SELECT
    gs.id,
    gs.created_at,
    gs.updated_at,
    gs.room_id,
    gs.submit_deadline,
    gs.state,
    gs.pause_time_remaining_ms,
    gs.paused_at,
    gs.pause_deadline
FROM game_state AS gs
JOIN rooms_players AS rp ON gs.room_id = rp.room_id
WHERE rp.player_id = $1;


-- name: GetGameState :one
SELECT
    gs.id,
    gs.created_at,
    gs.updated_at,
    gs.room_id,
    gs.submit_deadline,
    gs.state,
    gs.pause_time_remaining_ms,
    gs.paused_at,
    gs.pause_deadline
FROM game_state gs
WHERE gs.id = $1;


-- name: GetGameStateForUpdate :one
SELECT
    gs.id,
    gs.created_at,
    gs.updated_at,
    gs.room_id,
    gs.submit_deadline,
    gs.state
FROM game_state gs
WHERE gs.id = $1
FOR UPDATE NOWAIT;


-- name: UpdateGameStateIfInState :one
UPDATE game_state
SET state = $1, submit_deadline = $2
WHERE id = $3 AND state = $4
RETURNING *;


-- name: TryAcquireGameLock :one
SELECT PG_TRY_ADVISORY_LOCK(
    HASHTEXT($1::text)
) AS acquired;


-- name: ReleaseGameLock :exec
SELECT PG_ADVISORY_UNLOCK(
    HASHTEXT($1::text)
);


-- name: PauseGame :one
UPDATE game_state
SET
    paused_at = $2,
    pause_deadline = $3
WHERE
    id = $1
    AND paused_at IS NULL
    AND pause_time_remaining_ms > 0
RETURNING *;


-- name: ResumeGame :one
UPDATE game_state
SET
    paused_at = NULL,
    pause_deadline = NULL,
    pause_time_remaining_ms = GREATEST(
        0,
        pause_time_remaining_ms - EXTRACT(EPOCH FROM (CURRENT_TIMESTAMP - paused_at))::integer * 1000
    ),
    submit_deadline = submit_deadline + (CURRENT_TIMESTAMP - paused_at)
WHERE
    id = $1
    AND paused_at IS NOT NULL
RETURNING *;

-- name: GetPauseStatus :one
SELECT
    id,
    paused_at,
    pause_time_remaining_ms,
    pause_deadline,
    submit_deadline,
    state
FROM game_state
WHERE id = $1;

-- name: ForceResumeExpiredPauses :many
UPDATE game_state
SET
    paused_at = NULL,
    pause_deadline = NULL,
    pause_time_remaining_ms = 0
WHERE
    paused_at IS NOT NULL
    AND pause_deadline < CURRENT_TIMESTAMP
RETURNING id;
