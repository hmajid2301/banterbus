-- name: AddPlayer :one
INSERT INTO players (id, avatar, nickname, locale) VALUES (
    $1, $2, $3, $4
)
ON CONFLICT (id) DO UPDATE
    SET
        avatar = excluded.avatar,
        nickname = excluded.nickname,
        locale = excluded.locale,
        is_ready = FALSE
RETURNING *;


-- name: AddRoomPlayer :one
INSERT INTO rooms_players (room_id, player_id) VALUES ($1, $2) RETURNING *;


-- name: RemovePlayerFromRoom :one
DELETE FROM rooms_players
WHERE player_id = $1 RETURNING *;


-- name: GetPlayerByID :one
SELECT * FROM players
WHERE id = $1;


-- name: GetPlayersByIDs :many
SELECT * FROM players
WHERE id = ANY($1::uuid[]);


-- name: UpdateNickname :one
UPDATE players SET nickname = $1
WHERE id = $2 RETURNING *;


-- name: UpdateAvatar :one
UPDATE players SET avatar = $1
WHERE id = $2 RETURNING *;


-- name: UpdateLocale :one
UPDATE players SET locale = $1
WHERE id = $2 RETURNING *;


-- name: TogglePlayerIsReady :one
UPDATE players
SET
    is_ready = NOT is_ready,
    updated_at = CURRENT_TIMESTAMP
WHERE id = $1 RETURNING *;


-- name: GetAllPlayersInRoom :many
SELECT
    p.id,
    p.nickname,
    p.avatar,
    p.locale,
    p.is_ready,
    r.host_player,
    r.room_code
FROM players AS p
JOIN rooms_players AS rp ON p.id = rp.player_id
JOIN rooms AS r ON rp.room_id = r.id
JOIN rooms_players AS rp_lookup ON rp.room_id = rp_lookup.room_id
WHERE rp_lookup.player_id = $1
ORDER BY p.created_at ASC;


-- name: GetAllPlayersByGameStateID :many
SELECT
    p.id,
    p.nickname,
    p.avatar,
    p.locale
FROM players AS p
JOIN rooms_players AS rp ON p.id = rp.player_id
JOIN game_state AS gs ON rp.room_id = gs.room_id
WHERE gs.id = $1
ORDER BY p.created_at;


-- name: GetAllPlayerByRoomCode :many
SELECT
    p.id,
    p.created_at,
    p.updated_at,
    p.avatar,
    p.nickname,
    p.is_ready,
    r.room_code,
    r.host_player
FROM players AS p
JOIN rooms_players AS rp ON p.id = rp.player_id
JOIN rooms AS r ON rp.room_id = r.id
WHERE
    rp.room_id = (
        SELECT r_inner.id
        FROM rooms r_inner
        WHERE
            r_inner.room_code = $1
            AND (
                r_inner.room_state = 'Created' OR r_inner.room_state = 'Playing'
            )
    )
ORDER BY p.created_at;
