package websockets

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/gofrs/uuid/v5"

	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
)

type SendReaction struct {
	Emoji string `json:"emoji"`
}

func (r *SendReaction) Validate() error {
	if r.Emoji == "" {
		return errors.New("emoji is required")
	}
	return nil
}

func (r *SendReaction) Handle(ctx context.Context, client *Client, sub *Subscriber) error {
	return sub.handleSendReaction(ctx, client, r.Emoji)
}

var allowedEmojis = map[string]bool{
	"😂": true, "😱": true, "🤯": true, "💀": true,
	"👏": true, "🔥": true, "😭": true, "🤔": true,
	"😏": true, "❤️": true, "👎": true, "🎉": true,
}

type ReactionLimiter struct {
	reactions map[uuid.UUID]int
	mu        sync.RWMutex
	gameState uuid.UUID
}

var reactionLimiters = struct {
	sync.RWMutex
	limiters map[uuid.UUID]*ReactionLimiter
}{
	limiters: make(map[uuid.UUID]*ReactionLimiter),
}

func getOrCreateLimiter(gameStateID uuid.UUID) *ReactionLimiter {
	reactionLimiters.RLock()
	limiter, exists := reactionLimiters.limiters[gameStateID]
	reactionLimiters.RUnlock()

	if exists {
		return limiter
	}

	reactionLimiters.Lock()
	defer reactionLimiters.Unlock()

	limiter, exists = reactionLimiters.limiters[gameStateID]
	if exists {
		return limiter
	}

	limiter = &ReactionLimiter{
		reactions: make(map[uuid.UUID]int),
		gameState: gameStateID,
	}
	reactionLimiters.limiters[gameStateID] = limiter
	return limiter
}

func cleanupLimiter(gameStateID uuid.UUID) {
	reactionLimiters.Lock()
	defer reactionLimiters.Unlock()
	delete(reactionLimiters.limiters, gameStateID)
}

func (rl *ReactionLimiter) CanReact(playerID uuid.UUID) bool {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.reactions[playerID] < 3
}

func (rl *ReactionLimiter) IncrementReaction(playerID uuid.UUID) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.reactions[playerID]++
}

func (rl *ReactionLimiter) Reset() {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.reactions = make(map[uuid.UUID]int)
}

func (sub *Subscriber) handleSendReaction(ctx context.Context, client *Client, emoji string) error {
	if !allowedEmojis[emoji] {
		sub.logger.WarnContext(ctx, "invalid emoji received",
			slog.String("emoji", emoji),
			slog.String("player_id", client.playerID.String()))
		return errors.New("invalid emoji")
	}

	gameState, err := sub.roundService.GetGameState(ctx, client.playerID)
	if err != nil {
		sub.logger.ErrorContext(ctx, "failed to get game state",
			slog.Any("error", err),
			slog.String("player_id", client.playerID.String()))
		return err
	}

	if gameState != db.FibbingItReveal {
		return errors.New("can only send reactions during reveal phase")
	}

	roomState, err := sub.lobbyService.GetRoomState(ctx, client.playerID)
	if err != nil {
		return err
	}

	if roomState != db.Playing {
		return errors.New("game is not in playing state")
	}

	lobby, err := sub.lobbyService.GetLobby(ctx, client.playerID)
	if err != nil {
		return err
	}

	limiter := getOrCreateLimiter(uuid.Nil)

	if !limiter.CanReact(client.playerID) {
		return errors.New("reaction limit reached (max 3 per reveal phase)")
	}

	limiter.IncrementReaction(client.playerID)

	reaction := service.Reaction{
		PlayerID:  client.playerID,
		Emoji:     emoji,
		Timestamp: time.Now().UTC(),
	}

	var playerNickname string
	for _, p := range lobby.Players {
		if p.ID == client.playerID {
			playerNickname = p.Nickname
			break
		}
	}

	for _, player := range lobby.Players {
		go func(playerID uuid.UUID) {
			updateCtx := context.WithoutCancel(ctx)
			if err := sub.updateClientAboutReaction(updateCtx, playerID, reaction, playerNickname); err != nil {
				sub.logger.ErrorContext(ctx, "failed to send reaction update",
					slog.Any("error", err),
					slog.String("target_player_id", playerID.String()))
			}
		}(player.ID)
	}

	sub.logger.DebugContext(ctx, "reaction sent successfully",
		slog.String("player_id", client.playerID.String()),
		slog.String("emoji", emoji),
		slog.String("game_state", gameState.String()))

	return nil
}
