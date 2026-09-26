package main

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand"
	"strings"
	"sync"
	"time"
)

type Timing struct {
	Question time.Duration
	Voting   time.Duration
}

type RunMode string

const (
	RunModeNormal RunMode = "normal"
	RunModeChaos  RunMode = "chaos"
)

type RunConfig struct {
	URL         string
	Players     int
	Mode        RunMode
	ChaosRate   float64
	Seed        int64
	MaxRuntime  time.Duration
	ActionDelay time.Duration
	Timings     Timing
}

type Finding struct {
	Kind   string
	Bot    string
	State  string
	Room   string
	Detail string
	At     time.Time
}

type Room struct {
	log       *slog.Logger
	cfg       *RunConfig
	mu        sync.Mutex
	roomCode  string
	codeCh    chan string
	state     gameState
	over      bool
	overCh    chan struct{}
	stateAt   map[gameState]time.Time
	lobbySeen int
	findings  []Finding
}

func newRoom(cfg *RunConfig, log *slog.Logger) *Room {
	return &Room{
		log:     log,
		cfg:     cfg,
		codeCh:  make(chan string, 1),
		overCh:  make(chan struct{}),
		stateAt: make(map[gameState]time.Time),
	}
}

func (r *Room) codeOnce(code string) {
	r.mu.Lock()
	if r.roomCode == "" {
		r.roomCode = code
	}
	r.mu.Unlock()
	select {
	case r.codeCh <- code:
	default:
	}
}

func (r *Room) code() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.roomCode
}

func (r *Room) waitCode(ctx context.Context) (string, error) {
	select {
	case code := <-r.codeCh:
		select {
		case r.codeCh <- code:
		default:
		}
		return code, nil
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

func (r *Room) setState(s gameState) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if _, seen := r.stateAt[s]; !seen {
		r.stateAt[s] = now
		r.log.Info("room state", "state", s.String())
	}
	r.state = s
	if s == stateLobby {
		r.lobbySeen++
	}
}

func (r *Room) lobbySeenCount() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.lobbySeen
}

func (r *Room) waitLobbyReady(ctx context.Context, n int, timeout time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(200 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
			if r.lobbySeenCount() >= n {
				return nil
			}
		}
	}
}

func (r *Room) snapshotFindings() []Finding {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Finding, len(r.findings))
	copy(out, r.findings)
	return out
}

func (r *Room) inGame() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	switch r.state {
	case stateQuestion, stateVoting, stateReveal, stateScore:
		return true
	}
	return false
}

func (r *Room) gameOver() {
	r.mu.Lock()
	defer r.mu.Unlock()
	if !r.over {
		r.over = true
		close(r.overCh)
		r.log.Info("game over")
	}
}

func (r *Room) record(f Finding) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.findings = append(r.findings, f)
}

func (r *Room) stateLog() map[string]time.Time {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]time.Time, len(r.stateAt))
	for k, v := range r.stateAt {
		out[k.String()] = v
	}
	return out
}

func botNicknames(n int, rng *rand.Rand) []string {
	prefixes := []string{"Zappy", "Grumpy", "Sneaky", "Wobbly", "Spicy", "Turbo", "Mellow", "Fuzzy", "Rowdy", "Sleepy"}
	suffixes := []string{"Falcon", "Badger", "Otter", "Moose", "Gecko", "Puma", "Ferret", "Heron", "Lynx", "Toad"}
	names := make([]string, 0, n)
	seen := make(map[string]bool)
	for len(names) < n {
		name := prefixes[rng.Intn(len(prefixes))] + suffixes[rng.Intn(len(suffixes))] + fmt.Sprint(rng.Intn(90)+10)
		if !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	return names
}

func contextWithTimeout(d time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), d)
}

func looksLikeError(text string) bool {
	if len(text) > 2000 {
		return false
	}
	if strings.Contains(text, "message") && strings.Contains(text, "error") {
		return true
	}
	if strings.Contains(text, `"type"`) && strings.Contains(text, `"error"`) {
		return true
	}
	return false
}

func firstLine(text string) string {
	s := strings.TrimSpace(text)
	if i := strings.IndexByte(s, '\n'); i > 0 {
		s = s[:i]
	}
	if len(s) > 160 {
		s = s[:160]
	}
	return s
}

func head(text string, n int) string {
	if len(text) <= n {
		return text
	}
	return text[:n]
}
