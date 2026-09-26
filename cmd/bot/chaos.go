package main

import (
	"context"
	"fmt"
	"strings"
	"time"
)

func (b *Bot) chaosQuestion(ctx context.Context, screen string) {
	actions := []func(){
		b.chaosEmptyAnswer,
		b.chaosOversizeAnswer,
		b.chaosDoubleAnswer,
		b.chaosAnswerAfterDeadline,
		b.chaosMalformedJSON,
		b.chaosUnknownMessageType,
		b.chaosDisconnectReconnect,
		b.chaosNicknameChange,
		b.chaosPauseSpam,
	}
	actions[b.rng.Intn(len(actions))]()
}

func (b *Bot) chaosVote(ctx context.Context, screen string) {
	actions := []func(){
		b.chaosVoteSelf,
		b.chaosVoteNonexistent,
		b.chaosDoubleVote,
		b.chaosMalformedJSON,
		b.chaosUnknownMessageType,
		b.chaosDisconnectReconnect,
		b.chaosVoteAfterDeadline,
		b.chaosPauseSpam,
	}
	actions[b.rng.Intn(len(actions))]()
}

func (b *Bot) chaosEmptyAnswer() {
	b.log.Info("chaos: empty answer")
	_ = b.client.Send(map[string]any{"message_type": "submit_answer", "answer": ""})
}

func (b *Bot) chaosOversizeAnswer() {
	b.log.Info("chaos: oversize answer (600 chars)")
	big := strings.Repeat("z", 600)
	_ = b.client.Send(map[string]any{"message_type": "submit_answer", "answer": big})
}

func (b *Bot) chaosDoubleAnswer() {
	b.log.Info("chaos: double answer")
	_ = b.client.Send(map[string]any{"message_type": "submit_answer", "answer": "first answer"})
	_ = b.client.Send(map[string]any{"message_type": "submit_answer", "answer": "second answer"})
}

func (b *Bot) chaosAnswerAfterDeadline() {

	d := b.cfg.Timings.Question + 3*time.Second
	b.log.Info("chaos: answer after deadline", "wait", d.String())
	time.Sleep(d)
	_ = b.client.Send(map[string]any{"message_type": "submit_answer", "answer": "too late"})
	b.room.record(Finding{
		Kind:   "chaos_answer_after_deadline",
		Bot:    b.nickname,
		Room:   b.room.code(),
		Detail: fmt.Sprintf("answered %s after question deadline", d),
		At:     time.Now(),
	})
}

func (b *Bot) chaosMalformedJSON() {
	b.log.Info("chaos: malformed JSON")
	_ = b.client.SendRaw([]byte(`{"message_type": "submit_answer", "answer`))
}

func (b *Bot) chaosUnknownMessageType() {
	b.log.Info("chaos: unknown message type")
	_ = b.client.Send(map[string]any{"message_type": "definitely_not_a_real_type"})
}

func (b *Bot) chaosDisconnectReconnect() {

	b.log.Info("chaos: disconnect + reconnect")
	b.client.abruptClose()

	time.Sleep(2 * time.Second)
	ctx, cancel := contextWithTimeout(30 * time.Second)
	defer cancel()
	if err := b.client.Dial(ctx); err != nil {
		b.log.Warn("reconnect failed", "error", err)
	}
}

func (b *Bot) chaosNicknameChange() {
	b.log.Info("chaos: nickname change mid-game")
	_ = b.client.Send(map[string]any{
		"message_type":    "update_player_nickname",
		"player_nickname": b.nickname + "_renamed",
	})
}

func (b *Bot) chaosPauseSpam() {
	b.log.Info("chaos: pause/resume spam")
	_ = b.client.Send(map[string]any{"message_type": "pause_game"})
	_ = b.client.Send(map[string]any{"message_type": "resume_game"})
	_ = b.client.Send(map[string]any{"message_type": "pause_game"})
	_ = b.client.Send(map[string]any{"message_type": "resume_game"})
}

func (b *Bot) chaosVoteSelf() {
	b.log.Info("chaos: vote for self")
	_ = b.client.Send(map[string]any{
		"message_type":          "submit_vote",
		"voted_player_nickname": b.nickname,
	})
}

func (b *Bot) chaosVoteNonexistent() {
	b.log.Info("chaos: vote for nonexistent player")
	_ = b.client.Send(map[string]any{
		"message_type":          "submit_vote",
		"voted_player_nickname": "ghost_player_42",
	})
}

func (b *Bot) chaosDoubleVote() {
	b.log.Info("chaos: double vote")
	targets := []string{"a", "b"}
	for _, t := range targets {
		_ = b.client.Send(map[string]any{
			"message_type":          "submit_vote",
			"voted_player_nickname": t,
		})
	}
}

func (b *Bot) chaosVoteAfterDeadline() {
	d := b.cfg.Timings.Voting + 3*time.Second
	b.log.Info("chaos: vote after deadline", "wait", d.String())
	time.Sleep(d)
	_ = b.client.Send(map[string]any{
		"message_type":          "submit_vote",
		"voted_player_nickname": b.nickname + "_late",
	})
	b.room.record(Finding{
		Kind:   "chaos_vote_after_deadline",
		Bot:    b.nickname,
		Room:   b.room.code(),
		Detail: fmt.Sprintf("voted %s after voting deadline", d),
		At:     time.Now(),
	})
}
