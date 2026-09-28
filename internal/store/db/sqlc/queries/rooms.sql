-- name: AddRoom :one
INSERT INTO rooms (id, game_name, host_player, room_code, room_state) VALUES (
    $1, $2, $3, $4, $5
) RETURNING *;


-- name: UpdateRoomState :one
UPDATE rooms SET room_state = $1
WHERE id = $2 RETURNING *;

-- name: FinishRoom :execrows
UPDATE rooms SET room_state = 'Finished'
WHERE id = $1 AND room_state = 'Playing';


-- name: GetRoomByPlayerID :one
SELECT r.*
FROM rooms AS r
JOIN rooms_players AS rp ON r.id = rp.room_id
WHERE rp.player_id = $1;


-- name: GetRoomByPlayerIDForUpdate :one
SELECT r.*
FROM rooms AS r
JOIN rooms_players AS rp ON r.id = rp.room_id
WHERE rp.player_id = $1
FOR UPDATE OF r NOWAIT;


-- name: GetRoomByCode :one
SELECT * FROM rooms
WHERE room_code = $1;


-- name: ReassignHostPlayer :one
UPDATE rooms
SET host_player = $2
WHERE id = $1
RETURNING *;


-- name: GetActiveGames :many
SELECT DISTINCT
    gs.id AS game_state_id,
    gs.state,
    gs.submit_deadline,
    gs.room_id,
    r.room_code,
    r.room_state,
    gs.created_at
FROM game_state gs
JOIN rooms r ON gs.room_id = r.id
WHERE
    r.room_state = 'Playing'
    AND gs.paused_at IS NULL
ORDER BY gs.created_at ASC;
