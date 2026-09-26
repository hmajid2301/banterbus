package main

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"regexp"
	"strings"
	"sync"
	"time"
)

type gameState int

const (
	stateUnknown gameState = iota
	stateLobby
	stateQuestion
	stateVoting
	stateReveal
	stateScore
	stateWinner
)

func (s gameState) String() string {
	switch s {
	case stateLobby:
		return "lobby"
	case stateQuestion:
		return "question"
	case stateVoting:
		return "voting"
	case stateReveal:
		return "reveal"
	case stateScore:
		return "score"
	case stateWinner:
		return "winner"
	default:
		return "unknown"
	}
}

type Bot struct {
	nickname string
	client   *WSClient
	log      *slog.Logger
	rng      *rand.Rand

	cfg *RunConfig

	mu          sync.Mutex
	state       gameState
	roomCode    string
	role        string
	answered    bool
	voted       bool
	readyTicked bool

	room *Room
}

var (
	reRoomCode = regexp.MustCompile(`name="room_code" value="([A-Z0-9]+)"`)
	reRole     = regexp.MustCompile(`data-player-role="([a-z]+)"`)

	reAnswers = regexp.MustCompile(`name="answer" value="([^"]*)"`)

	reVoteTargets = regexp.MustCompile(`name="voted_player_nickname" value="([^"]*)"`)
)

var fakeAnswers = []string{
	"eats cereal with orange juice",
	"owns 47 identical spoons",
	"whispers to pigeons",
	"cries at pizza adverts",
	"sleeps standing in the kitchen",
	"collects broken umbrellas",
	"runs backwards to work",
	"argues with the toaster",
}

func newBot(nickname, url string, cfg *RunConfig, rng *rand.Rand, room *Room, log *slog.Logger) *Bot {
	blog := slog.New(log.Handler()).With("bot", nickname)
	return &Bot{
		nickname: nickname,
		client:   NewWSClient(url, blog),
		log:      blog,
		rng:      rng,
		cfg:      cfg,
		room:     room,
	}
}

func (b *Bot) Run(ctx context.Context, firstMsg func() map[string]any) error {
	if err := b.client.Dial(ctx); err != nil {
		return fmt.Errorf("dial: %w", err)
	}

	if firstMsg != nil {
		if msg := firstMsg(); msg != nil {
			if err := b.client.Send(msg); err != nil {
				return fmt.Errorf("send first message: %w", err)
			}
			b.log.Debug("sent opening message", "type", msg["message_type"])
		}
	}

	for {
		select {
		case <-ctx.Done():
			b.client.Close()
			return nil
		case data, ok := <-b.client.Messages():
			if !ok {
				return nil
			}
			b.handle(ctx, data)
		}
	}
}

func (b *Bot) handle(ctx context.Context, data []byte) {
	text := string(data)
	newState := classify(text)
	if newState != stateUnknown {
		b.mu.Lock()
		prev := b.state
		b.state = newState
		switch newState {
		case stateLobby:
			if m := reRoomCode.FindStringSubmatch(text); m != nil {
				b.roomCode = m[1]
				b.room.codeOnce(m[1])
			}
		case stateQuestion:
			b.readyTicked = false
			if m := reRole.FindStringSubmatch(text); m != nil {
				b.role = m[1]
			}
			if prev != stateQuestion {

				b.answered = false
			}
		case stateVoting:
			b.readyTicked = false
			if prev != stateVoting {
				b.voted = false
			}
		}
		state := b.state
		role := b.role
		b.mu.Unlock()

		if state == stateLobby && b.room.inGame() {
			b.room.record(Finding{
				Kind:   "stale_lobby_screen",
				Bot:    b.nickname,
				State:  state.String(),
				Room:   b.room.code(),
				Detail: "lobby screen published while room is mid-game",
				At:     time.Now(),
			})
			b.log.Warn("stale lobby screen while room mid-game")
			return
		}

		b.log.Info("screen", "state", state.String(), "role", role)
		b.room.setState(state)

		switch state {
		case stateLobby:
			b.lobbyAction(ctx)
		case stateQuestion:
			b.questionAction(ctx, text)
		case stateVoting:
			b.votingAction(ctx, text)
		case stateWinner:
			b.room.gameOver()
		}
		return
	}

	if looksLikeError(text) {
		f := Finding{
			Kind:   "error_fragment",
			Bot:    b.nickname,
			State:  b.state.String(),
			Detail: firstLine(text),
			Room:   b.room.code(),
			At:     time.Now(),
		}
		b.log.Warn("server error fragment", "detail", f.Detail)
		b.room.record(f)
	} else {
		b.log.Debug("message", "len", len(text), "head", head(text, 120))
	}
}

func classify(text string) gameState {
	switch {
	case strings.Contains(text, "submit_answer_form"):
		return stateQuestion
	case strings.Contains(text, "vote_for_player"):
		return stateVoting
	case strings.Contains(text, "start_game_form"),
		strings.Contains(text, "update_nickname_form"):
		return stateLobby
	case strings.Contains(text, "The winner is"):
		return stateWinner
	case strings.Contains(text, "reveal"):
		return stateReveal
	case strings.Contains(text, "Scoreboard"), strings.Contains(text, "scoreboard"):
		return stateScore
	}
	return stateUnknown
}

func (b *Bot) lobbyAction(ctx context.Context) {

	sleepJitter(b.rng, b.cfg, b.log)

	if b.cfg.Mode != RunModeChaos && b.readyTickedOnce() {
		return
	}

	b.send(ctx, map[string]any{"message_type": "toggle_player_is_ready"})
	if b.cfg.Mode == RunModeChaos && b.rng.Float64() < b.cfg.ChaosRate {
		b.send(ctx, map[string]any{"message_type": "toggle_player_is_ready"})
		b.send(ctx, map[string]any{"message_type": "toggle_player_is_ready"})
	}
}

func (b *Bot) questionAction(ctx context.Context, text string) {
	if b.answeredOnce() {
		return
	}
	if b.rng.Float64() < b.cfg.ChaosRate {
		b.chaosQuestion(ctx, text)
	}
	b.answer(ctx, pickAnswer(b.rng, text, fakeAnswers))
}

func (b *Bot) answer(ctx context.Context, answer string) {
	sleepJitter(b.rng, b.cfg, b.log)
	if err := b.client.Send(map[string]any{"message_type": "submit_answer", "answer": answer}); err != nil {
		b.log.Debug("submit_answer failed", "error", err)
	} else {
		b.log.Info("answered", "answer", head(answer, 40))
	}
	b.send(ctx, map[string]any{"message_type": "toggle_answer_is_ready"})
}

func (b *Bot) votingAction(ctx context.Context, text string) {
	if b.votedOnce() {
		return
	}
	if b.rng.Float64() < b.cfg.ChaosRate {
		b.chaosVote(ctx, text)
	}

	target := b.pickVoteTarget(text)
	if target == "" {
		b.log.Warn("no vote target found, skipping vote")
		return
	}
	sleepJitter(b.rng, b.cfg, b.log)
	b.send(ctx, map[string]any{
		"message_type":          "submit_vote",
		"voted_player_nickname": target,
	})
	b.log.Info("voted", "target", target)
	b.send(ctx, map[string]any{"message_type": "toggle_voting_is_ready"})
}

func (b *Bot) pickVoteTarget(text string) string {
	targets := reVoteTargets.FindAllStringSubmatch(text, -1)
	others := make([]string, 0, len(targets))
	for _, m := range targets {
		if m[1] != b.nickname {
			others = append(others, m[1])
		}
	}
	if len(others) == 0 {
		return ""
	}
	return others[b.rng.Intn(len(others))]
}

func (b *Bot) send(ctx context.Context, msg map[string]any) {
	if err := b.client.Send(msg); err != nil {
		b.log.Debug("send failed", "type", msg["message_type"], "error", err)
	}
}

func (b *Bot) answeredOnce() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.answered {
		return true
	}
	b.answered = true
	return false
}

func (b *Bot) votedOnce() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.voted {
		return true
	}
	b.voted = true
	return false
}

func (b *Bot) readyTickedOnce() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.readyTicked {
		return true
	}
	b.readyTicked = true
	return false
}

func pickAnswer(rng *rand.Rand, screen string, fallback []string) string {

	if m := reAnswers.FindAllStringSubmatch(screen, -1); len(m) > 0 {
		opts := make([]string, 0, len(m))
		for _, match := range m {
			if match[1] != "" {
				opts = append(opts, match[1])
			}
		}
		if len(opts) > 0 {
			return opts[rng.Intn(len(opts))]
		}
	}
	return fallback[rng.Intn(len(fallback))]
}

func sleepJitter(rng *rand.Rand, cfg *RunConfig, log *slog.Logger) {
	d := time.Duration(float64(cfg.ActionDelay) * (0.5 + rng.Float64()))
	if d > 0 {
		time.Sleep(d)
	}
}
