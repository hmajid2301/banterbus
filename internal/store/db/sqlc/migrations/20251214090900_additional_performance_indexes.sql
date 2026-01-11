-- +goose Up
-- +goose StatementBegin

-- Composite index for frequent room + player queries
CREATE INDEX IF NOT EXISTS idx_rooms_players_composite
ON rooms_players (room_id, player_id);

-- Index for rounds filtering with game state and round number
CREATE INDEX IF NOT EXISTS idx_fibbing_it_rounds_state_deadline
ON fibbing_it_rounds (game_state_id, round DESC);

-- Index for game state pause operations
CREATE INDEX IF NOT EXISTS idx_game_state_paused
ON game_state (paused_at) WHERE paused_at IS NOT null;

-- Index for questions locale lookups
CREATE INDEX IF NOT EXISTS idx_questions_locale_enabled
ON questions_i18n (locale, question_id);

-- Index for scoring queries by player
CREATE INDEX IF NOT EXISTS idx_fibbing_it_scores_player
ON fibbing_it_scores (player_id);

-- Index for fibbing it votes by round with player ID for faster aggregations
CREATE INDEX IF NOT EXISTS idx_fibbing_it_votes_round_player
ON fibbing_it_votes (round_id, player_id);

-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin

DROP INDEX IF EXISTS idx_fibbing_it_votes_round_player;
DROP INDEX IF EXISTS idx_fibbing_it_scores_player;
DROP INDEX IF EXISTS idx_questions_locale_enabled;
DROP INDEX IF EXISTS idx_game_state_paused;
DROP INDEX IF EXISTS idx_fibbing_it_rounds_state_deadline;
DROP INDEX IF EXISTS idx_rooms_players_composite;

-- +goose StatementEnd
