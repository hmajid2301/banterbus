package service

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/gofrs/uuid/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
)

const (
	RoundTypeFreeForm       = "free_form"
	RoundTypeMultipleChoice = "multiple_choice"
	RoundTypeMostLikely     = "most_likely"
	DefaultMaxRounds        = 3
	MaxAnswerLength         = 500 // Maximum characters allowed in an answer
)

type RoundStore interface {
	GetGameState(ctx context.Context, id uuid.UUID) (db.GameState, error)
	GetGameStateByPlayerID(ctx context.Context, playerID uuid.UUID) (db.GameState, error)
	UpdateGameState(ctx context.Context, arg db.UpdateGameStateParams) (db.GameState, error)
	GetLatestRoundByPlayerID(ctx context.Context, playerID uuid.UUID) (db.GetLatestRoundByPlayerIDRow, error)
	GetLatestRoundByGameStateID(ctx context.Context, id uuid.UUID) (db.GetLatestRoundByGameStateIDRow, error)
	CountTotalRoundsByGameStateID(ctx context.Context, gameStateID uuid.UUID) (int64, error)
	GetFibberByRoundID(ctx context.Context, roundID uuid.UUID) (db.FibbingItPlayerRole, error)
	GetAllPlayersByGameStateID(ctx context.Context, id uuid.UUID) ([]db.GetAllPlayersByGameStateIDRow, error)
	GetAllPlayersInRoom(ctx context.Context, playerID uuid.UUID) ([]db.GetAllPlayersInRoomRow, error)
	GetAllPlayersQuestionStateByGameStateID(ctx context.Context, id uuid.UUID) ([]db.GetAllPlayersQuestionStateByGameStateIDRow, error)
	UpsertFibbingItAnswer(ctx context.Context, arg db.UpsertFibbingItAnswerParams) (db.FibbingItAnswer, error)
	GetAnswerIsReadyByPlayerID(ctx context.Context, playerID uuid.UUID) (bool, error)
	ToggleAnswerIsReady(ctx context.Context, playerID uuid.UUID) (db.FibbingItAnswer, error)
	GetAllPlayerAnswerIsReady(ctx context.Context, id uuid.UUID) (bool, error)
	GetAllPlayerAnswerIsReadyByPlayerID(ctx context.Context, playerID uuid.UUID) (bool, error)
	GetCurrentQuestionByPlayerID(ctx context.Context, id uuid.UUID) (db.GetCurrentQuestionByPlayerIDRow, error)
	GetQuestionWithLocalesById(ctx context.Context, id uuid.UUID) ([]db.GetQuestionWithLocalesByIdRow, error)
	UpsertFibbingItVote(ctx context.Context, arg db.UpsertFibbingItVoteParams) (db.FibbingItVote, error)
	GetVoteIsReadyByPlayerID(ctx context.Context, playerID uuid.UUID) (bool, error)
	ToggleVotingIsReady(ctx context.Context, playerID uuid.UUID) (db.FibbingItVote, error)
	GetAllPlayersVotingIsReady(ctx context.Context, id uuid.UUID) (bool, error)
	GetAllPlayersVotingIsReadyByPlayerID(ctx context.Context, playerID uuid.UUID) (bool, error)
	GetVotingState(ctx context.Context, roundID uuid.UUID) ([]db.GetVotingStateRow, error)
	GetAllVotesForRoundByGameStateID(ctx context.Context, arg db.GetAllVotesForRoundByGameStateIDParams) ([]db.GetAllVotesForRoundByGameStateIDRow, error)
	GetTotalScoresByGameStateID(ctx context.Context, arg db.GetTotalScoresByGameStateIDParams) ([]db.GetTotalScoresByGameStateIDRow, error)
	GetRoomByPlayerID(ctx context.Context, playerID uuid.UUID) (db.Room, error)
	UpdateRoomState(ctx context.Context, arg db.UpdateRoomStateParams) (db.Room, error)
	FinishRoom(ctx context.Context, roomID uuid.UUID) (int64, error)
	UpdateStateToVoting(ctx context.Context, arg db.UpdateStateToVotingArgs) (db.UpdateStateToVotingResult, error)
	UpdateStateToReveal(ctx context.Context, arg db.UpdateStateToRevealArgs) (db.UpdateStateToRevealResult, error)
	UpdateStateToScore(ctx context.Context, arg db.UpdateStateToScoreArgs) (db.UpdateStateToScoreResult, error)
	UpdateStateToQuestion(ctx context.Context, arg db.UpdateStateToQuestionArgs) (db.UpdateStateToQuestionResult, error)
	GetRandomQuestionByRound(ctx context.Context, arg db.GetRandomQuestionByRoundParams) ([]db.GetRandomQuestionByRoundRow, error)
	GetRandomQuestionInGroup(ctx context.Context, arg db.GetRandomQuestionInGroupParams) ([]db.GetRandomQuestionInGroupRow, error)
	PauseGame(ctx context.Context, arg db.PauseGameParams) (db.GameState, error)
	ResumeGame(ctx context.Context, id uuid.UUID) (db.GameState, error)
	GetPauseStatus(ctx context.Context, id uuid.UUID) (db.GetPauseStatusRow, error)
}

type RoundService struct {
	store         RoundStore
	randomizer    Randomizer
	defaultLocale string
	metrics       *telemetry.Recorder
}

func NewRoundService(store RoundStore, randomizer Randomizer, defaultLocale string) *RoundService {
	return &RoundService{
		store:         store,
		randomizer:    randomizer,
		defaultLocale: defaultLocale,
		metrics:       telemetry.NewRecorder(),
	}
}

var ErrMustSubmitAnswer = errors.New("must submit answer first")
var ErrInvalidAnswer = errors.New("answer must be one of the allowed answers")
var ErrMustSubmitVote = errors.New("must submit vote first")
var ErrGameCompleted = errors.New("game completed - no more round types available")
var ErrNoNormalQuestions = errors.New("no normal questions available")
var ErrNoFibberQuestions = errors.New("no fibber questions available")
var ErrNotInQuestionState = errors.New("game state is not in FIBBING_IT_QUESTION state")
var ErrNotInVotingState = errors.New("game state is not in FIBBING_IT_VOTING state")
var ErrNotInRevealState = errors.New("game state is not in FIBBING_IT_REVEAL state")
var ErrNotInScoringState = errors.New("game state is not in FIBBING_IT_SCORING_STATE state")
var ErrAlreadyInQuestionState = errors.New("game state is already in FIBBING_IT_QUESTION state")
var ErrNotHost = errors.New("only host can pause/resume game")
var ErrGameAlreadyPaused = errors.New("game is already paused")
var ErrGameNotPaused = errors.New("game is not paused")
var ErrNoPauseTimeRemaining = errors.New("no pause time remaining (5 minute limit reached)")
var ErrGameNotStarted = errors.New("cannot pause game that has not started")
var ErrGamePaused = errors.New("game is paused")

// MaxPauseDuration caps how long a single pause can last, independent of the
// remaining pause budget. A host freezing a live party game for longer than
// this is hostile to everyone else in the room, and the abandoned-pause reaper
// only runs once a minute, so this also bounds the worst-case stall to the cap
// plus one sweep. Three minutes covers a real break without letting one pause
// swallow the whole five-minute budget.
// ponytail: fixed product value; make it configurable if players ask for longer breaks.
const MaxPauseDuration = 3 * time.Minute

// rejectIfPaused is the single pause gate for player actions that can mutate
// game progress. Each caller already loads the game state (which carries
// paused_at), so this adds no query: a paused game rejects every player action
// and therefore cannot advance through one.
func rejectIfPaused(gameState db.GameState) error {
	if gameState.PausedAt.Valid {
		return ErrGamePaused
	}
	return nil
}

func (r *RoundService) SubmitAnswer(
	ctx context.Context,
	playerID uuid.UUID,
	answer string,
	submittedAt time.Time,
) error {
	// Validate answer length to prevent memory exhaustion
	if len(answer) > MaxAnswerLength {
		return fmt.Errorf("answer too long: %d characters (max %d)", len(answer), MaxAnswerLength)
	}

	// Validate answer is not empty after trimming
	trimmedAnswer := fmt.Sprintf("%s", answer)
	if len(trimmedAnswer) == 0 {
		return errors.New("answer cannot be empty")
	}

	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		return err
	}

	if room.RoomState != db.Playing.String() {
		return errors.New("room is not in PLAYING state")
	}

	// INFO: Answers only belong to the question phase. Read the phase and its
	// deadline from the same game_state row, because game_state.submit_deadline is
	// overwritten on every phase transition. Reading it through the round alias let
	// an answer pass the deadline check against the voting deadline.
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return err
	}

	if err := rejectIfPaused(gameState); err != nil {
		return err
	}

	if gameState.State != db.FibbingITQuestion.String() {
		return ErrNotInQuestionState
	}

	if submittedAt.After(gameState.SubmitDeadline.Time) {
		return errors.New("answer submission deadline has passed")
	}

	round, err := r.store.GetLatestRoundByPlayerID(ctx, playerID)
	if err != nil {
		return err
	}

	answers, err := r.getValidAnswers(ctx, round.RoundType, playerID)
	if err != nil {
		return err
	}

	if len(answers) > 0 {
		isAnswerValid := false
		for _, validAnswer := range answers {
			if answer == validAnswer {
				isAnswerValid = true
			}
		}

		if !isAnswerValid {
			return ErrInvalidAnswer
		}
	}

	answerReady, err := r.store.GetAnswerIsReadyByPlayerID(ctx, playerID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if answerReady {
		return errors.New("answer is locked after readying up")
	}

	answerID, err := r.randomizer.GetID()
	if err != nil {
		return err
	}
	_, err = r.store.UpsertFibbingItAnswer(ctx, db.UpsertFibbingItAnswerParams{
		ID:       answerID,
		RoundID:  round.ID,
		PlayerID: playerID,
		Answer:   answer,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNotInQuestionState
	}

	return err
}

func (r *RoundService) ToggleAnswerIsReady(
	ctx context.Context,
	playerID uuid.UUID,
	submittedAt time.Time,
) (bool, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return false, err
	}

	if err := rejectIfPaused(gameState); err != nil {
		return false, err
	}

	if gameState.State != db.FibbingITQuestion.String() {
		return false, ErrNotInQuestionState
	}

	if submittedAt.After(gameState.SubmitDeadline.Time) {
		return false, errors.New("toggle ready deadline has passed")
	}

	_, err = r.store.ToggleAnswerIsReady(ctx, playerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrMustSubmitAnswer
		}
		return false, err
	}

	allReady, err := r.store.GetAllPlayerAnswerIsReadyByPlayerID(ctx, playerID)
	return allReady, err
}

func (r *RoundService) UpdateStateToVoting(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
) (VotingState, error) {
	result, err := r.store.UpdateStateToVoting(ctx, db.UpdateStateToVotingArgs{
		GameStateID: gameStateID,
		Deadline:    deadline,
	})
	if err != nil {
		return VotingState{}, err
	}

	votingState, err := r.getVotingState(ctx, result.RoundID, result.Round)
	return votingState, err
}

func (r *RoundService) SubmitVote(
	ctx context.Context,
	playerID uuid.UUID,
	votedNickname string,
	submittedAt time.Time,
) (VotingState, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return VotingState{}, err
	}

	if gameState.State != db.FibbingItVoting.String() {
		return VotingState{}, ErrNotInVotingState
	}

	players, err := r.store.GetAllPlayersInRoom(ctx, playerID)
	if err != nil {
		return VotingState{}, err
	}

	var votedPlayerID uuid.UUID
	for _, p := range players {
		if p.Nickname == votedNickname {
			if p.ID == playerID {
				return VotingState{}, errors.New("cannot vote for yourself")
			}

			votedPlayerID = p.ID
		}
	}

	if votedPlayerID == uuid.Nil {
		return VotingState{}, ErrPlayerNotFound
	}

	round, err := r.store.GetLatestRoundByPlayerID(ctx, playerID)
	if err != nil {
		return VotingState{}, err
	}

	// INFO: Use the deadline read together with the state guard. The round alias
	// returns the same mutable game_state.submit_deadline in a later query, so a
	// voting->reveal transition between the two reads could compare a late vote
	// against the reveal deadline.
	if submittedAt.After(gameState.SubmitDeadline.Time) {
		return VotingState{}, errors.New("answer submission deadline has passed")
	}

	voteReady, err := r.store.GetVoteIsReadyByPlayerID(ctx, playerID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return VotingState{}, err
	}
	if voteReady {
		return VotingState{}, errors.New("vote is locked after readying up")
	}

	voteID, err := r.randomizer.GetID()
	if err != nil {
		return VotingState{}, err
	}
	_, err = r.store.UpsertFibbingItVote(ctx, db.UpsertFibbingItVoteParams{
		ID:               voteID,
		RoundID:          round.ID,
		PlayerID:         playerID,
		VotedForPlayerID: votedPlayerID,
	})
	if errors.Is(err, sql.ErrNoRows) {
		return VotingState{}, ErrNotInVotingState
	}
	if err != nil {
		return VotingState{}, err
	}

	// INFO: Rebuild the full voting state through the same path used for the
	// state machine publish so every broadcast renders identical data:
	// deterministic card order, ready flags, host flags and game state ID.
	// Hand-rolling the state here reshuffled the vote cards and reset
	// ready badges for every player on each vote.
	return r.getVotingState(ctx, round.ID, round.Round)
}

func (r *RoundService) GetVotingState(ctx context.Context, playerID uuid.UUID) (VotingState, error) {
	round, err := r.store.GetLatestRoundByPlayerID(ctx, playerID)
	if err != nil {
		return VotingState{}, err
	}

	votingState, err := r.getVotingState(ctx, round.ID, round.Round)
	return votingState, err
}

func (r *RoundService) getVotingStateByGameStateID(ctx context.Context, gameStateID uuid.UUID) (VotingState, error) {
	round, err := r.store.GetLatestRoundByGameStateID(ctx, gameStateID)
	if err != nil {
		return VotingState{}, err
	}

	votingState, err := r.getVotingState(ctx, round.ID, round.Round)
	return votingState, err
}

func (r *RoundService) getVotingState(ctx context.Context, roundID uuid.UUID, round int32) (VotingState, error) {
	votes, err := r.store.GetVotingState(ctx, roundID)
	if err != nil {
		return VotingState{}, err
	}

	if len(votes) == 0 {
		return VotingState{}, errors.New("no players in room")
	}

	gameState, err := r.store.GetGameState(ctx, votes[0].GameStateID)
	if err != nil {
		return VotingState{}, fmt.Errorf("failed to get game state: %w", err)
	}

	allPlayers, err := r.store.GetAllPlayersByGameStateID(ctx, votes[0].GameStateID)
	if err != nil {
		return VotingState{}, fmt.Errorf("failed to get players: %w", err)
	}

	var hostPlayerID uuid.UUID
	if len(allPlayers) > 0 {
		room, err := r.store.GetRoomByPlayerID(ctx, allPlayers[0].ID)
		if err != nil {
			return VotingState{}, fmt.Errorf("failed to get room: %w", err)
		}
		hostPlayerID = room.HostPlayer
	}

	var normalQuestion string
	var votingPlayers []PlayerWithVoting
	for _, p := range votes {
		voteCount := int(p.Votes)

		if p.Role.String != FibberRole {
			normalQuestion = p.Question
		}

		votingPlayers = append(votingPlayers, PlayerWithVoting{
			ID:         p.PlayerID,
			Nickname:   p.Nickname,
			Avatar:     p.Avatar,
			Votes:      voteCount,
			Answer:     p.Answer.String,
			IsReady:    p.IsReady,
			IsHost:     p.PlayerID == hostPlayerID,
			Role:       p.Role.String,
			VotedForID: p.VotedForID,
		})
	}

	sort.Slice(votingPlayers, func(i, j int) bool {
		return votingPlayers[i].Nickname > votingPlayers[j].Nickname
	})

	votingState := VotingState{
		GameStateID:          votes[0].GameStateID,
		Round:                int(round),
		RoundType:            votes[0].RoundType,
		Players:              votingPlayers,
		Question:             normalQuestion,
		Deadline:             time.Until(votes[0].SubmitDeadline.Time),
		IsPaused:             gameState.PausedAt.Valid,
		PauseTimeRemainingMs: gameState.PauseTimeRemainingMs.Int32,
	}
	return votingState, nil
}

func (r *RoundService) ToggleVotingIsReady(
	ctx context.Context,
	playerID uuid.UUID,
	submittedAt time.Time,
) (bool, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return false, err
	}

	if err := rejectIfPaused(gameState); err != nil {
		return false, err
	}

	if gameState.State != db.FibbingItVoting.String() {
		return false, ErrNotInVotingState
	}

	if submittedAt.After(gameState.SubmitDeadline.Time) {
		return false, errors.New("toggle ready deadline has passed")
	}

	_, err = r.store.ToggleVotingIsReady(ctx, playerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return false, ErrMustSubmitVote
		}
		return false, err
	}

	allReady, err := r.store.GetAllPlayersVotingIsReadyByPlayerID(ctx, playerID)
	return allReady, err
}

func (r *RoundService) AreAllPlayersAnswerReady(ctx context.Context, gameStateID uuid.UUID) (bool, error) {
	game, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		return false, err
	}

	// If game is not in question state, return false without error
	// This is expected during state transitions and not an error condition
	if game.State != db.FibbingITQuestion.String() {
		return false, nil
	}

	allReady, err := r.store.GetAllPlayerAnswerIsReady(ctx, gameStateID)
	return allReady, err
}

func (r *RoundService) AreAllPlayersVotingReady(ctx context.Context, gameStateID uuid.UUID) (bool, error) {
	game, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		return false, err
	}

	if game.State != db.FibbingItVoting.String() {
		return false, ErrNotInVotingState
	}

	allReady, err := r.store.GetAllPlayersVotingIsReady(ctx, gameStateID)
	return allReady, err
}

func (r *RoundService) UpdateStateToReveal(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
) (RevealRoleState, error) {
	_, err := r.store.UpdateStateToReveal(ctx, db.UpdateStateToRevealArgs{
		GameStateID: gameStateID,
		Deadline:    deadline,
	})
	if err != nil {
		return RevealRoleState{}, err
	}

	revealState, err := r.getRevealState(ctx, gameStateID, deadline)
	return revealState, err
}

func (r *RoundService) GetRevealState(ctx context.Context, playerID uuid.UUID) (RevealRoleState, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return RevealRoleState{}, err
	}

	revealState, err := r.getRevealState(ctx, gameState.ID, gameState.SubmitDeadline.Time)
	return revealState, err
}

func (r *RoundService) getRevealState(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
) (RevealRoleState, error) {
	round, err := r.store.GetLatestRoundByGameStateID(ctx, gameStateID)
	if err != nil {
		return RevealRoleState{}, err
	}

	votingState, err := r.getVotingState(ctx, round.ID, round.Round)
	if err != nil {
		return RevealRoleState{}, err
	}

	reveal := RevealRoleState{
		Deadline:     time.Until(deadline),
		Round:        votingState.Round,
		RoundType:    round.RoundType,
		ShouldReveal: false,
		Question:     votingState.Question,
		Players:      votingState.Players,
	}
	playerIDs := []uuid.UUID{}
	playersLen := len(votingState.Players)
	maxVotes := 0
	votedForIdx := -1

	for i, p := range votingState.Players {
		playerIDs = append(playerIDs, p.ID)
		if p.Votes > maxVotes {
			maxVotes = p.Votes
			votedForIdx = i
		}
	}

	if votedForIdx >= 0 && maxVotes*2 > playersLen-1 {
		votedFor := votingState.Players[votedForIdx]
		reveal.VotedForPlayerNickname = votedFor.Nickname
		reveal.VotedForPlayerAvatar = votedFor.Avatar
		reveal.VotedForPlayerRole = votedFor.Role
		reveal.ShouldReveal = true
	}

	reveal.PlayerIDs = playerIDs
	return reveal, nil
}

// TODO: see if we can use this in start game lobbyservice
func (r *RoundService) UpdateStateToQuestion(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
	nextRound bool,
) (QuestionState, error) {
	round, err := r.store.GetLatestRoundByGameStateID(ctx, gameStateID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return QuestionState{}, errors.New("no rounds found for game state")
		}
		return QuestionState{}, err
	}

	players, err := r.store.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		return QuestionState{}, err
	}

	roundType := round.RoundType
	roundNumber := round.Round + 1

	var maxRounds int32 = DefaultMaxRounds
	if roundNumber == maxRounds+1 || nextRound {
		nextRoundType := getNextRoundType(roundType)
		if nextRoundType == "" {
			return QuestionState{}, ErrGameCompleted
		}
		roundType = nextRoundType
		roundNumber = 1
	}

	prevFibber, err := r.store.GetFibberByRoundID(ctx, round.ID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get fibber in round: %w", err)
	}

	fibberLoc := r.randomizer.GetFibberIndex(len(players))
	for i, player := range players {
		if player.ID == prevFibber.PlayerID {
			if i == fibberLoc && len(players) > 1 {
				fibberLoc = (i + 1) % len(players)
			}
			break
		}
	}

	normalsQuestions, fibberQuestions, err := getQuestions(ctx, r.store, "fibbing_it", roundType, gameStateID)
	if err != nil {
		return QuestionState{}, errors.New(err.Error())
	}

	if len(normalsQuestions) == 0 {
		return QuestionState{}, ErrNoNormalQuestions
	}

	if len(fibberQuestions) == 0 {
		return QuestionState{}, ErrNoFibberQuestions
	}

	if fibberLoc == -1 {
		return QuestionState{}, errors.New("failed to set fibber location in players slice")
	}

	result, err := r.store.UpdateStateToQuestion(ctx, db.UpdateStateToQuestionArgs{
		GameStateID:       gameStateID,
		Deadline:          deadline,
		NextRound:         nextRound,
		NormalsQuestionID: normalsQuestions[0].QuestionID,
		FibberQuestionID:  fibberQuestions[0].QuestionID,
		RoundType:         roundType,
		RoundNumber:       roundNumber,
		Players:           players,
		FibberLoc:         fibberLoc,
	})
	if err != nil {
		if strings.Contains(err.Error(), "game state is already in FIBBING_IT_QUESTION") {
			return r.getQuestionStateByGameStateID(ctx, gameStateID)
		}
		return QuestionState{}, err
	}

	if result.AlreadyInQuestionState {
		return r.getQuestionStateByGameStateID(ctx, gameStateID)
	}

	playersWithRole := []PlayerWithRole{}
	for i, player := range result.Players {
		role := NormalRole

		var question string
		for _, localeQuestion := range normalsQuestions {
			if localeQuestion.Locale == player.Locale.String {
				question = localeQuestion.Question
			} else if question == "" && localeQuestion.Locale == r.defaultLocale {
				question = localeQuestion.Question
			}
		}

		if i == fibberLoc {
			role = FibberRole
			question = ""
			for _, localeQuestion := range fibberQuestions {
				if localeQuestion.Locale == player.Locale.String {
					question = localeQuestion.Question
				} else if question == "" && localeQuestion.Locale == r.defaultLocale {
					question = localeQuestion.Question
				}
			}
		}
		answers := []string{}
		if roundType == RoundTypeMultipleChoice {
			answers = []string{"Strongly Agree", "Agree", "Neutral", "Disagree", "Strongly Disagree"}
		} else if roundType == RoundTypeMostLikely {
			for _, p := range result.Players {
				answers = append(answers, p.Nickname)
			}
			slices.Sort(answers)
		}

		playersWithRole = append(playersWithRole, PlayerWithRole{
			ID:              player.ID,
			Role:            role,
			Question:        question,
			IsAnswerReady:   false,
			PossibleAnswers: answers,
		})
	}

	timeLeft := time.Until(deadline)

	questionState := QuestionState{
		GameStateID: gameStateID,
		Players:     playersWithRole,
		Round:       int(result.RoundNumber),
		RoundType:   result.RoundType,
		Deadline:    timeLeft,
	}

	return questionState, nil
}

func (r *RoundService) GetQuestionState(ctx context.Context, playerID uuid.UUID) (QuestionState, error) {
	g, err := r.store.GetCurrentQuestionByPlayerID(ctx, playerID)
	if err != nil {
		return QuestionState{}, err
	}

	gameState, err := r.store.GetGameState(ctx, g.GameStateID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get game state: %w", err)
	}

	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get room: %w", err)
	}

	answers, err := r.getValidAnswers(ctx, g.RoundType, playerID)
	if err != nil {
		return QuestionState{}, err
	}

	players := []PlayerWithRole{
		{
			ID:              g.PlayerID,
			Role:            g.Role.String,
			Question:        g.Question.String,
			IsAnswerReady:   g.IsAnswerReady,
			PossibleAnswers: answers,
			CurrentAnswer:   g.CurrentAnswer,
			IsHost:          g.PlayerID == room.HostPlayer,
		},
	}

	questionState := QuestionState{
		GameStateID:          g.GameStateID,
		Players:              players,
		Round:                int(g.Round),
		RoundType:            g.RoundType,
		Deadline:             time.Until(g.SubmitDeadline.Time),
		IsPaused:             gameState.PausedAt.Valid,
		PauseTimeRemainingMs: gameState.PauseTimeRemainingMs.Int32,
	}

	return questionState, nil
}

func (r *RoundService) getQuestionStateByGameStateID(ctx context.Context, gameStateID uuid.UUID) (QuestionState, error) {
	playersData, err := r.store.GetAllPlayersQuestionStateByGameStateID(ctx, gameStateID)
	if err != nil {
		return QuestionState{}, err
	}

	if len(playersData) == 0 {
		return QuestionState{}, errors.New("no players in game")
	}

	firstPlayer := playersData[0]

	gameState, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get game state: %w", err)
	}

	allPlayers, err := r.store.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get players: %w", err)
	}

	var hostPlayerID uuid.UUID
	if len(allPlayers) > 0 {
		room, err := r.store.GetRoomByPlayerID(ctx, allPlayers[0].ID)
		if err != nil {
			return QuestionState{}, fmt.Errorf("failed to get room: %w", err)
		}
		hostPlayerID = room.HostPlayer
	}

	normalsQuestions, err := r.store.GetQuestionWithLocalesById(ctx, firstPlayer.NormalQuestionID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get normal question: %w", err)
	}

	fibberQuestions, err := r.store.GetQuestionWithLocalesById(ctx, firstPlayer.FibberQuestionID)
	if err != nil {
		return QuestionState{}, fmt.Errorf("failed to get fibber question: %w", err)
	}

	playersWithRole := []PlayerWithRole{}
	for _, playerData := range playersData {
		role := NormalRole
		questionsToSearch := normalsQuestions

		if playerData.Role.Valid && playerData.Role.String == FibberRole {
			role = FibberRole
			questionsToSearch = fibberQuestions
		}

		var question string
		for _, localeQuestion := range questionsToSearch {
			if playerData.Locale.Valid && localeQuestion.Locale == playerData.Locale.String {
				question = localeQuestion.Question
				break
			} else if question == "" && localeQuestion.Locale == r.defaultLocale {
				question = localeQuestion.Question
			}
		}

		answers, err := r.getValidAnswers(ctx, playerData.RoundType, playerData.PlayerID)
		if err != nil {
			return QuestionState{}, err
		}

		playersWithRole = append(playersWithRole, PlayerWithRole{
			ID:              playerData.PlayerID,
			Role:            role,
			Question:        question,
			IsAnswerReady:   playerData.IsAnswerReady,
			PossibleAnswers: answers,
			CurrentAnswer:   playerData.CurrentAnswer,
			IsHost:          playerData.PlayerID == hostPlayerID,
		})
	}

	return QuestionState{
		GameStateID:          gameStateID,
		Players:              playersWithRole,
		Round:                int(firstPlayer.Round),
		RoundType:            firstPlayer.RoundType,
		Deadline:             time.Until(firstPlayer.SubmitDeadline.Time),
		IsPaused:             gameState.PausedAt.Valid,
		PauseTimeRemainingMs: gameState.PauseTimeRemainingMs.Int32,
	}, nil
}

func (r *RoundService) UpdateStateToScore(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
	scoring Scoring,
) (ScoreState, error) {
	scoreState, dbPlayerScores, err := r.getScoreState(ctx, scoring, gameStateID, deadline)
	if err != nil {
		return ScoreState{}, err
	}

	_, err = r.store.UpdateStateToScore(ctx, db.UpdateStateToScoreArgs{
		GameStateID: gameStateID,
		Deadline:    deadline,
		Scores:      dbPlayerScores,
	})
	if err != nil {
		if strings.Contains(err.Error(), "game state is not in FIBBING_IT_REVEAL") {
			return ScoreState{}, ErrNotInRevealState
		}
		return ScoreState{}, err
	}

	return scoreState, nil
}

func (r *RoundService) GetGameState(ctx context.Context, playerID uuid.UUID) (db.FibbingItGameState, error) {
	game, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return db.FibbingITQuestion, err
	}

	gameState, err := db.ParseFibbingItGameState(game.State)
	return gameState, err
}

func (r *RoundService) GetGameStateByID(ctx context.Context, gameStateID uuid.UUID) (db.FibbingItGameState, error) {
	game, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		return db.FibbingITQuestion, err
	}

	gameState, err := db.ParseFibbingItGameState(game.State)
	return gameState, err
}

func (r *RoundService) GetScoreState(ctx context.Context, scoring Scoring, playerID uuid.UUID) (ScoreState, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return ScoreState{}, err
	}

	scoreState, _, err := r.getScoreState(ctx, scoring, gameState.ID, gameState.SubmitDeadline.Time)
	return scoreState, err
}

func (r *RoundService) getScoreState(
	ctx context.Context,
	scoring Scoring,
	gameStateID uuid.UUID,
	deadline time.Time,
) (ScoreState, []db.AddFibbingItScoreParams, error) {
	playerScoreMap := map[uuid.UUID]PlayerWithScoring{}
	allPlayers, err := r.store.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		return ScoreState{}, nil, err
	}
	round, err := r.store.GetLatestRoundByGameStateID(ctx, gameStateID)
	if err != nil {
		return ScoreState{}, nil, err
	}

	allVotesInRoundType, err := r.store.GetAllVotesForRoundByGameStateID(ctx, db.GetAllVotesForRoundByGameStateIDParams{
		GameStateID: gameStateID,
		RoundType:   round.RoundType,
	})
	if err != nil {
		return ScoreState{}, nil, err
	}

	totalRounds, err := r.store.CountTotalRoundsByGameStateID(ctx, gameStateID)
	if err != nil {
		return ScoreState{}, nil, err
	}

	scoredByPlayerID, err := r.store.GetTotalScoresByGameStateID(ctx, db.GetTotalScoresByGameStateIDParams{
		ID:   gameStateID,
		ID_2: round.ID,
	})
	if err != nil {
		return ScoreState{}, nil, err
	}

	currentScoreMap := map[uuid.UUID]int{}
	for _, p := range scoredByPlayerID {
		currentScoreMap[p.PlayerID] = int(p.TotalScore)
	}

	fibberCaught := false
	typeRoundPoints := map[uuid.UUID]int{}
	roundFibberVotes := map[uuid.UUID]int{}
	roundFibber := map[uuid.UUID]uuid.UUID{}

	for _, p := range allVotesInRoundType {
		roundFibber[p.RoundID] = p.FibberID
		if p.VoterID == p.FibberID {
			continue // the fibber's own vote never counts toward catching them
		}

		player, ok := playerScoreMap[p.VoterID]
		if !ok {
			player = PlayerWithScoring{
				ID:       p.VoterID,
				Avatar:   p.VoterAvatar,
				Nickname: p.VoterNickname,
				Score:    0,
			}
		}

		if p.VotedForID == p.FibberID {
			player.Score += scoring.GuessedFibber
			roundFibberVotes[p.RoundID]++
		}

		typeRoundPoints[p.VoterID] = player.Score
		playerScoreMap[p.VoterID] = player
	}

	nonFibberPlayers := len(allPlayers) - 1
	fibberSurvivedByPlayer := map[uuid.UUID]int{}

	if len(allVotesInRoundType) == 0 {
		// Abandoned round with no votes: nobody caught the fibber, so the
		// current round's fibber survives by default. Without this the scoring
		// transition errors and recovery wedges the room forever.
		fibber, err := r.store.GetFibberByRoundID(ctx, round.ID)
		if err != nil {
			return ScoreState{}, nil, err
		}
		fibberSurvivedByPlayer[fibber.PlayerID]++
	} else {
		for roundID, fibber := range roundFibber {
			if roundFibberVotes[roundID]*2 > nonFibberPlayers {
				if roundID == round.ID {
					fibberCaught = true
				}
			} else {
				fibberSurvivedByPlayer[fibber]++
			}
		}
	}

	playersScore := []PlayerWithScoring{}
	dbPlayerScores := []db.AddFibbingItScoreParams{}
	for _, p := range allPlayers {
		score := currentScoreMap[p.ID] + typeRoundPoints[p.ID]

		if survived := fibberSurvivedByPlayer[p.ID]; survived > 0 {
			score += scoring.FibberEvadeCapture * survived
		}

		player := PlayerWithScoring{
			ID:       p.ID,
			Avatar:   p.Avatar,
			Nickname: p.Nickname,
			Score:    score,
		}
		playersScore = append(playersScore, player)

		scoreID, err := uuid.NewV7()
		if err != nil {
			return ScoreState{}, nil, err
		}

		dbPlayerScores = append(dbPlayerScores, db.AddFibbingItScoreParams{
			ID:       scoreID,
			RoundID:  round.ID,
			PlayerID: p.ID,
			//nolint:gosec // disable G115
			Score: int32(score),
		})
	}

	sort.SliceStable(playersScore, func(i, j int) bool {
		if playersScore[i].Score == playersScore[j].Score {
			return playersScore[i].Nickname < playersScore[j].Nickname
		}
		return playersScore[i].Score > playersScore[j].Score
	})

	timeLeft := time.Until(deadline)
	scoringState := ScoreState{
		GameStateID:  gameStateID,
		Players:      playersScore,
		Deadline:     timeLeft,
		RoundType:    round.RoundType,
		RoundNumber:  int(round.Round),
		TotalRounds:  int(totalRounds),
		FibberCaught: fibberCaught,
	}

	return scoringState, dbPlayerScores, nil
}

func (r *RoundService) UpdateStateToWinner(
	ctx context.Context,
	gameStateID uuid.UUID,
	deadline time.Time,
) (WinnerState, error) {
	game, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		return WinnerState{}, err
	}

	gameState, err := db.ParseFibbingItGameState(game.State)
	if err != nil {
		return WinnerState{}, err
	} else if gameState != db.FibbingItReveal && gameState != db.FibbingItScoring && gameState != db.FibbingItWinner {
		return WinnerState{}, errors.New("game state must be in FIBBING_IT_REVEAL, FIBBING_IT_SCORING or FIBBING_IT_WINNER state")
	}

	// Re-entering the winner state (recovery or a duplicate start) refreshes the
	// deadline so the finish timer runs again; it must not be rejected.
	_, err = r.store.UpdateGameState(ctx, db.UpdateGameStateParams{
		ID:             gameStateID,
		SubmitDeadline: pgtype.Timestamp{Time: deadline, Valid: true},
		State:          db.FibbingItWinner.String(),
	})
	if err != nil {
		return WinnerState{}, err
	}

	return r.getWinnerState(ctx, gameStateID)
}

func (r *RoundService) GetWinnerState(ctx context.Context, playerID uuid.UUID) (WinnerState, error) {
	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return WinnerState{}, err
	}

	return r.getWinnerState(ctx, gameState.ID)
}

func (r *RoundService) getWinnerState(ctx context.Context, gameStateID uuid.UUID) (WinnerState, error) {
	// INFO: Query adds all scored that don't include a certain round ID, so we use a fake round ID, so it adds
	// all player scores.
	fakeRoundID, err := r.randomizer.GetID()
	if err != nil {
		return WinnerState{}, err
	}
	scoredByPlayerID, err := r.store.GetTotalScoresByGameStateID(ctx, db.GetTotalScoresByGameStateIDParams{
		ID:   gameStateID,
		ID_2: fakeRoundID,
	})
	if err != nil {
		return WinnerState{}, err
	}

	sort.SliceStable(scoredByPlayerID, func(i, j int) bool {
		if scoredByPlayerID[i].TotalScore == scoredByPlayerID[j].TotalScore {
			return scoredByPlayerID[i].Nickname < scoredByPlayerID[j].Nickname
		}
		return scoredByPlayerID[i].TotalScore > scoredByPlayerID[j].TotalScore
	})

	players := []PlayerWithScoring{}
	for _, p := range scoredByPlayerID {
		player := PlayerWithScoring{
			ID:       p.PlayerID,
			Score:    int(p.TotalScore),
			Avatar:   p.Avatar,
			Nickname: p.Nickname,
		}

		players = append(players, player)
	}

	return WinnerState{
		Players: players,
	}, nil
}

func getNextRoundType(roundType string) string {
	nextRoundMap := map[string]string{
		RoundTypeFreeForm:       RoundTypeMultipleChoice,
		RoundTypeMultipleChoice: RoundTypeMostLikely,
		RoundTypeMostLikely:     "", // No next round type - game should end
	}

	return nextRoundMap[roundType]
}

func (r *RoundService) getValidAnswers(ctx context.Context, roundType string, playerID uuid.UUID) ([]string, error) {
	answers := []string{}
	if roundType == RoundTypeMultipleChoice {
		answers = []string{"Strongly Agree", "Agree", "Neutral", "Disagree", "Strongly Disagree"}
	} else if roundType == RoundTypeMostLikely {
		players, err := r.store.GetAllPlayersInRoom(ctx, playerID)
		if err != nil {
			return nil, err
		}

		for _, player := range players {
			answers = append(answers, player.Nickname)
		}
		slices.Sort(answers)
	}
	return answers, nil
}

func (r *RoundService) FinishGame(ctx context.Context, gameStateID uuid.UUID) error {
	start := time.Now()
	game, err := r.store.GetGameState(ctx, gameStateID)
	if err != nil {
		r.metrics.RecordGameCompletion(ctx, false, 0, 0)
		return err
	}

	// Get player count for metrics - use any player ID from the room
	players, err := r.store.GetAllPlayersByGameStateID(ctx, gameStateID)
	if err != nil {
		r.metrics.RecordGameCompletion(ctx, false, 0, 0)
		return err
	}

	// Only the first caller flips the room out of Playing; a re-entry after the
	// game finished is a no-op so finish stays idempotent across retries.
	finished, err := r.store.FinishRoom(ctx, game.RoomID)
	if err != nil {
		r.metrics.RecordGameCompletion(ctx, false, time.Since(start).Seconds(), len(players))
		return err
	}

	if finished == 0 {
		return nil
	}

	r.metrics.RecordGameCompletion(ctx, true, time.Since(start).Seconds(), len(players))
	return nil
}

type PauseStatus struct {
	IsPaused             bool
	PausedAt             *time.Time
	PauseTimeRemainingMs int32
	PauseDeadline        *time.Time
	SubmitDeadline       time.Time
	State                string
}

func (r *RoundService) PauseGame(ctx context.Context, playerID uuid.UUID) (PauseStatus, error) {
	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		return PauseStatus{}, err
	}
	if room.HostPlayer != playerID {
		return PauseStatus{}, ErrNotHost
	}

	if room.RoomState != db.Playing.String() {
		return PauseStatus{}, ErrGameNotStarted
	}

	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return PauseStatus{}, err
	}

	if gameState.PausedAt.Valid {
		return PauseStatus{}, ErrGameAlreadyPaused
	}

	if gameState.PauseTimeRemainingMs.Int32 <= 0 {
		return PauseStatus{}, ErrNoPauseTimeRemaining
	}

	now := time.Now().UTC()
	pauseDuration := time.Duration(gameState.PauseTimeRemainingMs.Int32) * time.Millisecond
	if pauseDuration > MaxPauseDuration {
		pauseDuration = MaxPauseDuration
	}
	pauseDeadline := now.Add(pauseDuration)

	updatedState, err := r.store.PauseGame(ctx, db.PauseGameParams{
		ID:            gameState.ID,
		PausedAt:      pgtype.Timestamp{Time: now, Valid: true},
		PauseDeadline: pgtype.Timestamp{Time: pauseDeadline, Valid: true},
	})
	if err != nil {
		return PauseStatus{}, err
	}

	return PauseStatus{
		IsPaused:             true,
		PausedAt:             &now,
		PauseTimeRemainingMs: updatedState.PauseTimeRemainingMs.Int32,
		PauseDeadline:        &pauseDeadline,
		SubmitDeadline:       updatedState.SubmitDeadline.Time,
		State:                updatedState.State,
	}, nil
}

func (r *RoundService) ResumeGame(ctx context.Context, playerID uuid.UUID) (PauseStatus, error) {
	room, err := r.store.GetRoomByPlayerID(ctx, playerID)
	if err != nil {
		return PauseStatus{}, err
	}
	if room.HostPlayer != playerID {
		return PauseStatus{}, ErrNotHost
	}

	if room.RoomState != db.Playing.String() {
		return PauseStatus{}, ErrGameNotStarted
	}

	gameState, err := r.store.GetGameStateByPlayerID(ctx, playerID)
	if err != nil {
		return PauseStatus{}, err
	}

	if !gameState.PausedAt.Valid {
		return PauseStatus{}, ErrGameNotPaused
	}

	updatedState, err := r.store.ResumeGame(ctx, gameState.ID)
	if err != nil {
		return PauseStatus{}, err
	}

	return PauseStatus{
		IsPaused:             false,
		PausedAt:             nil,
		PauseTimeRemainingMs: updatedState.PauseTimeRemainingMs.Int32,
		PauseDeadline:        nil,
		SubmitDeadline:       updatedState.SubmitDeadline.Time,
		State:                updatedState.State,
	}, nil
}

func (r *RoundService) GetPauseStatus(ctx context.Context, gameStateID uuid.UUID) (PauseStatus, error) {
	row, err := r.store.GetPauseStatus(ctx, gameStateID)
	if err != nil {
		return PauseStatus{}, err
	}

	status := PauseStatus{
		IsPaused:             row.PausedAt.Valid,
		PauseTimeRemainingMs: row.PauseTimeRemainingMs.Int32,
		SubmitDeadline:       row.SubmitDeadline.Time,
		State:                row.State,
	}

	if row.PausedAt.Valid {
		status.PausedAt = &row.PausedAt.Time
	}
	if row.PauseDeadline.Valid {
		status.PauseDeadline = &row.PauseDeadline.Time
	}

	return status, nil
}

func (r *RoundService) GetAllPlayersByGameStateID(ctx context.Context, gameStateID uuid.UUID) ([]db.GetAllPlayersByGameStateIDRow, error) {
	return r.store.GetAllPlayersByGameStateID(ctx, gameStateID)
}
