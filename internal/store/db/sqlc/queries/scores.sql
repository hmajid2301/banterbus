-- name: AddFibbingItScore :one
INSERT INTO fibbing_it_scores (id, player_id, score, round_id) VALUES (
    $1, $2, $3, $4
) RETURNING *;


-- name: GetAllVotesForRoundByGameStateID :many
SELECT
    v.player_id AS voter_id,
    p1.nickname AS voter_nickname,
    p1.avatar AS voter_avatar,
    v.voted_for_player_id AS voted_for_id,
    p2.nickname AS voted_for_nickname,
    r.player_id AS fibber_id,
    p3.nickname AS fibber_nickname,
    v.round_id
FROM fibbing_it_votes v
JOIN players p1 ON v.player_id = p1.id
JOIN players p2 ON v.voted_for_player_id = p2.id
JOIN fibbing_it_rounds fr ON v.round_id = fr.id
JOIN fibbing_it_player_roles r ON fr.id = r.round_id AND r.player_role = 'fibber'
JOIN players p3 ON r.player_id = p3.id
WHERE fr.game_state_id = $1 AND fr.round_type = $2
ORDER BY v.round_id DESC;


-- name: GetTotalScoresByGameStateID :many
SELECT
    s.player_id,
    p.avatar,
    p.nickname,
    MAX(s.score)::int AS total_score
FROM
    fibbing_it_scores s
JOIN
    fibbing_it_rounds r
    ON s.round_id = r.id
JOIN
    game_state gs
    ON r.game_state_id = gs.id
JOIN
    players p
    ON s.player_id = p.id
WHERE
    gs.id = $1 AND r.id != $2
GROUP BY
    s.player_id,
    p.avatar,
    p.nickname;
