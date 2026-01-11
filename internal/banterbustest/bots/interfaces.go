package bots

import (
	"context"
	"time"

	"github.com/gofrs/uuid/v5"
)

// AIProvider abstracts different AI backends
type AIProvider interface {
	GenerateResponse(ctx context.Context, prompt string, opts ...Option) (string, error)
	Name() string
	IsAvailable(ctx context.Context) bool
}

// BotPlayer represents an AI-controlled game player
type BotPlayer interface {
	GetNickname() string
	GetID() uuid.UUID

	// Game actions
	GenerateAnswer(ctx context.Context, question string, isFibber bool) (string, error)
	ChooseVote(ctx context.Context, players []Player, answers []Answer) (string, error)
	DecideReadyDelay() time.Duration

	// Connection management
	Connect(ctx context.Context, gameURL string) error
	Disconnect() error
	IsConnected() bool
}

// BotStrategy defines different playing behaviors
type BotStrategy interface {
	GetPersonality() string
	GeneratePrompt(action ActionType, context GameContext) string
	ShouldUseAI(action ActionType) bool
}

// ActionType represents different game actions
type ActionType int

const (
	ActionAnswer ActionType = iota
	ActionVote
	ActionReady
)

// Player represents a game player
type Player struct {
	ID       uuid.UUID
	Nickname string
	Avatar   string
	IsReady  bool
	IsHost   bool
}

// Answer represents a player's answer
type Answer struct {
	PlayerID uuid.UUID
	Content  string
}

// GameContext provides context for AI decision making
type GameContext struct {
	Question string
	IsFibber bool
	Players  []Player
	Answers  []Answer
	Action   ActionType
}

// Option for configuring AI requests
type Option func(*RequestOptions)

// RequestOptions for AI provider requests
type RequestOptions struct {
	MaxTokens   int
	Temperature float64
	Timeout     time.Duration
	SystemMsg   string
}

// Option constructors
func WithMaxTokens(tokens int) Option {
	return func(opts *RequestOptions) {
		opts.MaxTokens = tokens
	}
}

func WithTemperature(temp float64) Option {
	return func(opts *RequestOptions) {
		opts.Temperature = temp
	}
}

func WithSystemMessage(msg string) Option {
	return func(opts *RequestOptions) {
		opts.SystemMsg = msg
	}
}

func WithTimeout(timeout time.Duration) Option {
	return func(opts *RequestOptions) {
		opts.Timeout = timeout
	}
}
