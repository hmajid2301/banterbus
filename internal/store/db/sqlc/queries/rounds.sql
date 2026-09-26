-- name: AddFibbingItRound :one
INSERT INTO fibbing_it_rounds (
    id, round_type, round, fibber_question_id, normal_question_id, game_state_id
) VALUES ($1, $2, $3, $4, $5, $6) RETURNING *;


-- name: AddFibbingItRole :one
INSERT INTO fibbing_it_player_roles (
    id, player_role, round_id, player_id
) VALUES ($1, $2, $3, $4) RETURNING *;


-- name: GetLatestRoundByPlayerID :one
SELECT
    fir.*,
    gs.submit_deadline
FROM fibbing_it_rounds AS fir
JOIN game_state AS gs ON fir.game_state_id = gs.id
JOIN rooms_players AS rp ON gs.room_id = rp.room_id
WHERE rp.player_id = $1
ORDER BY fir.created_at DESC
LIMIT 1;


-- name: GetLatestRoundByGameStateID :one
SELECT
    fir.*,
    gs.submit_deadline
FROM fibbing_it_rounds AS fir
JOIN game_state AS gs ON fir.game_state_id = gs.id
WHERE gs.id = $1
ORDER BY fir.created_at DESC
LIMIT 1;


-- name: CountTotalRoundsByGameStateID :one
SELECT COUNT(*) AS total_rounds
FROM fibbing_it_rounds
WHERE game_state_id = $1;


-- name: GetFibberByRoundID :one
SELECT *
FROM fibbing_it_player_roles
WHERE round_id = $1 AND player_role = 'fibber';
