package service

import (
	"time"

	"github.com/gofrs/uuid/v5"
)

type Lobby struct {
	Code    string
	Players []LobbyPlayer
}

type LobbyCreationResult struct {
	Lobby       Lobby
	NewPlayerID uuid.UUID
}

type LobbyJoinResult struct {
	Lobby       Lobby
	NewPlayerID uuid.UUID
}

type LobbyPlayer struct {
	ID       uuid.UUID
	Nickname string
	Avatar   string
	IsReady  bool
	IsHost   bool
}
type NewHostPlayer struct {
	ID       uuid.UUID
	Nickname string
}

type NewPlayer struct {
	ID       uuid.UUID
	Nickname string
	Avatar   string
}

type NewRoom struct {
	GameName string
}

type PlayerWithRole struct {
	ID              uuid.UUID
	Role            string
	Question        string
	IsAnswerReady   bool
	PossibleAnswers []string
	CurrentAnswer   string
	IsHost          bool
}

// TODO: could just be a single player
type QuestionState struct {
	GameStateID          uuid.UUID
	Players              []PlayerWithRole
	Round                int
	RoundType            string
	Deadline             time.Duration
	IsPaused             bool
	PauseTimeRemainingMs int32
}

type UpdateVotingState struct {
	GameStateID uuid.UUID
	Players     []PlayerWithRole
	Deadline    time.Time
	Round       int
}

type VotingState struct {
	Players              []PlayerWithVoting
	Question             string
	Round                int
	RoundType            string
	GameStateID          uuid.UUID
	Deadline             time.Duration
	IsPaused             bool
	PauseTimeRemainingMs int32
}

type PlayerWithVoting struct {
	ID         uuid.UUID
	Nickname   string
	Avatar     string
	Votes      int
	Answer     string
	IsReady    bool
	IsHost     bool
	Role       string
	VotedForID uuid.UUID
}

type RevealRoleState struct {
	VotedForPlayerNickname string
	VotedForPlayerAvatar   string
	VotedForPlayerRole     string
	ShouldReveal           bool
	Deadline               time.Duration
	Round                  int
	RoundType              string
	PlayerIDs              []uuid.UUID
	Reactions              []Reaction
	Question               string
	Players                []PlayerWithVoting
}

type Reaction struct {
	PlayerID  uuid.UUID
	Emoji     string
	Timestamp time.Time
}

type ScoreState struct {
	GameStateID  uuid.UUID
	Players      []PlayerWithScoring
	Deadline     time.Duration
	RoundType    string
	RoundNumber  int
	TotalRounds  int
	FibberCaught bool
}

type PlayerWithScoring struct {
	ID       uuid.UUID
	Nickname string
	Avatar   string
	Score    int
}

type Scoring struct {
	GuessedFibber      int
	FibberEvadeCapture int
}

type Question struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	GroupName string `json:"group_name"`
	Locale    string `json:"locale"`
	RoundType string `json:"round_type"`
	Enabled   bool   `json:"enabled"`
}

type Group struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Type string `json:"type"`
}

type QuestionTranslation struct {
	Text   string
	Locale string
}

type QuestionDetail struct {
	ID           string
	GroupID      string
	GroupName    string
	GroupType    string
	RoundType    string
	Enabled      bool
	Translations []QuestionTranslation
}

type DeleteQuestionResult struct {
	Deleted  bool
	Disabled bool
}

type WinnerState struct {
	Players []PlayerWithScoring
}

type NewRoundState struct {
	Round     int
	RoundType string
	Deadline  time.Duration
}
