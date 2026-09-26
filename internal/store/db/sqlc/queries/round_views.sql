-- name: GetCurrentQuestionByPlayerID :one
SELECT
    gs.id AS game_state_id,
    fr.round,
    fr.round_type,
    r.room_code,
    gs.submit_deadline,
    p.id AS player_id,
    p.nickname,
    fpr.player_role AS role,
    qi.question AS question,
    p.avatar,
    COALESCE(fia.answer, '') AS current_answer,
    COALESCE(fia.is_ready, FALSE) AS is_answer_ready
FROM players AS p
JOIN rooms_players AS rp ON p.id = rp.player_id
JOIN rooms AS r ON rp.room_id = r.id
JOIN game_state AS gs ON gs.room_id = r.id
JOIN fibbing_it_rounds AS fr ON fr.game_state_id = gs.id
LEFT JOIN
    fibbing_it_player_roles AS fpr
    ON p.id = fpr.player_id AND fr.id = fpr.round_id
LEFT JOIN questions AS q
    ON q.id = CASE
        WHEN fpr.player_role = 'fibber' THEN fr.fibber_question_id
        ELSE fr.normal_question_id
    END
LEFT JOIN questions_i18n AS qi ON q.id = qi.question_id AND qi.locale = 'en-GB'
LEFT JOIN
    fibbing_it_answers AS fia
    ON p.id = fia.player_id AND fr.id = fia.round_id
WHERE p.id = $1
-- INFO: round restarts for every round type (free_form 1-3, then multiple_choice 1-3),
-- so only created_at identifies the current round.
ORDER BY fr.created_at DESC
LIMIT 1;


-- name: GetAllPlayersQuestionStateByGameStateID :many
SELECT
    gs.id AS game_state_id,
    fr.id AS round_id,
    fr.round,
    fr.round_type,
    gs.submit_deadline,
    p.id AS player_id,
    p.nickname,
    p.locale,
    p.avatar,
    fpr.player_role AS role,
    COALESCE(fia.answer, '') AS current_answer,
    COALESCE(fia.is_ready, FALSE) AS is_answer_ready,
    fr.normal_question_id,
    fr.fibber_question_id
FROM game_state AS gs
JOIN fibbing_it_rounds AS fr
    ON
        fr.game_state_id = gs.id
        AND fr.id = (
            SELECT id FROM fibbing_it_rounds
            WHERE game_state_id = gs.id
            ORDER BY created_at DESC LIMIT 1
        )
JOIN rooms AS r ON gs.room_id = r.id
JOIN rooms_players AS rp ON rp.room_id = r.id
JOIN players AS p ON p.id = rp.player_id
LEFT JOIN
    fibbing_it_player_roles AS fpr
    ON p.id = fpr.player_id AND fr.id = fpr.round_id
LEFT JOIN
    fibbing_it_answers AS fia
    ON p.id = fia.player_id AND fr.id = fia.round_id
WHERE gs.id = $1
ORDER BY p.nickname ASC;


-- name: GetVotingState :many
SELECT
    fir.round AS round,
    fir.round_type AS round_type,
    gs.id AS game_state_id,
    qi.question,
    gs.submit_deadline,
    p.id AS player_id,
    p.nickname,
    p.avatar,
    COALESCE(vote_counts.votes, 0) AS votes,
    fia.answer,
    COALESCE(voter_ready.is_ready, FALSE) AS is_ready,
    fpr.player_role AS role,
    COALESCE(own_vote.voted_for_player_id, '00000000-0000-0000-0000-000000000000') AS voted_for_id
FROM fibbing_it_rounds AS fir
JOIN questions AS q ON fir.normal_question_id = q.id
JOIN questions_i18n AS qi ON q.id = qi.question_id AND qi.locale = 'en-GB'
JOIN game_state AS gs ON fir.game_state_id = gs.id
JOIN rooms_players AS rp ON rp.room_id = gs.room_id
JOIN players AS p ON p.id = rp.player_id
LEFT JOIN
    fibbing_it_answers AS fia
    ON fia.round_id = fir.id AND fia.player_id = p.id
LEFT JOIN (
    SELECT
        voted_for_player_id,
        COUNT(*) AS votes
    FROM fibbing_it_votes
    WHERE fibbing_it_votes.round_id = $1
    GROUP BY voted_for_player_id
) vote_counts ON vote_counts.voted_for_player_id = p.id
LEFT JOIN (
    SELECT
        player_id,
        BOOL_OR(is_ready) AS is_ready
    FROM fibbing_it_votes
    WHERE fibbing_it_votes.round_id = $1
    GROUP BY player_id
) voter_ready ON voter_ready.player_id = p.id
LEFT JOIN
    fibbing_it_player_roles AS fpr
    ON p.id = fpr.player_id AND fir.id = fpr.round_id
LEFT JOIN
    fibbing_it_votes AS own_vote
    ON own_vote.round_id = fir.id AND own_vote.player_id = p.id
WHERE fir.id = $1
ORDER BY p.created_at ASC;
