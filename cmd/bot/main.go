package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"sync"
	"time"
)

func main() {
	cfg := RunConfig{}
	flag.StringVar(&cfg.URL, "url", "ws://localhost:8081/ws", "websocket URL of the banterbus server")
	flag.IntVar(&cfg.Players, "players", 4, "number of bots in the room")
	mode := flag.String("mode", "chaos", "normal or chaos")
	flag.Float64Var(&cfg.ChaosRate, "chaos-rate", 0.15, "probability of a chaos action per decision point")
	flag.Int64Var(&cfg.Seed, "seed", time.Now().UnixNano(), "random seed")
	flag.DurationVar(&cfg.MaxRuntime, "max-runtime", 12*time.Minute, "give up after this long")
	flag.DurationVar(&cfg.ActionDelay, "action-delay", 1200*time.Millisecond, "base delay before acting (jittered)")
	flag.DurationVar(&cfg.Timings.Question, "question-screen", 15*time.Second, "server SHOW_QUESTION_SCREEN_FOR")
	flag.DurationVar(&cfg.Timings.Voting, "voting-screen", 60*time.Second, "server SHOW_VOTING_SCREEN_FOR")
	flag.Parse()

	cfg.Mode = RunMode(*mode)
	if cfg.Mode != RunModeChaos {
		cfg.Mode = RunModeNormal
		cfg.ChaosRate = 0
	}
	if cfg.Players < 2 {
		fmt.Fprintln(os.Stderr, "need at least 2 players")
		os.Exit(1)
	}

	logger := slog.New(slog.NewTextHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelDebug})).
		With("seed", cfg.Seed)

	rng := rand.New(rand.NewSource(cfg.Seed))
	names := botNicknames(cfg.Players, rng)

	room := newRoom(&cfg, logger)
	ctx, cancel := context.WithTimeout(context.Background(), cfg.MaxRuntime)
	defer cancel()

	logger.Info("starting room", "players", cfg.Players, "mode", cfg.Mode, "url", cfg.URL)

	var wg sync.WaitGroup
	runBot := func(name string, first func() map[string]any) *Bot {
		bot := newBot(name, cfg.URL, &cfg, rand.New(rand.NewSource(rng.Int63())), room, logger)
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := bot.Run(ctx, first); err != nil {
				logger.Warn("bot exited", "bot", name, "error", err)
			}
		}()
		return bot
	}

	host := runBot(names[0], func() map[string]any {
		return map[string]any{
			"message_type":    "create_room",
			"game_name":       "fibbing_it",
			"player_nickname": names[0],
		}
	})

	joiners := make([]*Bot, 0, cfg.Players-1)
	for _, name := range names[1:] {
		name := name
		joiners = append(joiners, runBot(name, nil))
	}
	code := waitForCode(ctx, room)
	if code == "" {
		logger.Error("timed out waiting for room code")
		cancel()
		wg.Wait()
		os.Exit(1)
	}
	logger.Info("room code", "code", code)
	for _, j := range joiners {
		joiner := j
		go func() {
			if err := joiner.client.Send(map[string]any{
				"message_type":    "join_lobby",
				"player_nickname": joiner.nickname,
				"room_code":       code,
			}); err != nil {
				logger.Warn("join failed", "bot", joiner.nickname, "error", err)
			}
		}()
	}

	if cfg.Mode == RunModeChaos {
		go func() {
			time.Sleep(8 * time.Second)
			late := newBot("Latecomer", cfg.URL, &cfg, rand.New(rand.NewSource(rng.Int63())), room, logger)
			go late.Run(ctx, func() map[string]any {
				return map[string]any{
					"message_type":    "join_lobby",
					"player_nickname": "Latecomer",
					"room_code":       code,
				}
			})
			time.Sleep(3 * time.Second)
			room.record(Finding{
				Kind:   "chaos_join_after_start",
				Room:   code,
				Detail: "Latecomer sent join_lobby after game start; server should reject it",
				At:     time.Now(),
			})
		}()
	}

	if err := room.waitLobbyReady(ctx, cfg.Players, 20*time.Second); err != nil {
		logger.Warn("not all bots saw the lobby; starting anyway", "error", err)
	}
	time.Sleep(2 * time.Second)
	logger.Info("host starting game", "code", code)
	if err := host.client.Send(map[string]any{
		"message_type": "start_game",
		"room_code":    code,
	}); err != nil {
		logger.Warn("start_game failed", "error", err)
	}

	select {
	case <-room.overCh:
		logger.Info("winner screen reached, game finished cleanly")
	case <-ctx.Done():
		logger.Warn("run timed out before winner screen",
			"last_state", room.stateLog())
	}

	summary(room, cfg)
	cancel()
	wg.Wait()
}

func waitForCode(ctx context.Context, room *Room) string {
	code, err := room.waitCode(ctx)
	if err != nil {
		return ""
	}
	return code
}

func summary(room *Room, cfg RunConfig) {
	fmt.Println("\n=== RUN SUMMARY ===")
	fmt.Printf("mode=%s players=%d room=%s\n", cfg.Mode, cfg.Players, room.code())

	fmt.Println("\nstates seen:")
	for state, at := range room.stateLog() {
		fmt.Printf("  %-8s at %s\n", state, at.Format("15:04:05"))
	}

	findings := room.snapshotFindings()
	fmt.Printf("\nfindings (%d):\n", len(findings))
	for _, f := range findings {
		fmt.Printf("  [%s] bot=%s state=%s room=%s detail=%s\n",
			f.Kind, f.Bot, f.State, f.Room, f.Detail)
	}
	if len(findings) == 0 {
		fmt.Println("  none")
	}
}
