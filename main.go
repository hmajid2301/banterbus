package main

import (
	"context"

	"embed"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/MicahParks/jwkset"
	"github.com/MicahParks/keyfunc/v3"
	"github.com/golang-jwt/jwt/v5"
	_ "github.com/jackc/pgx/v5/stdlib"

	"gitlab.com/hmajid2301/banterbus/internal"
	"gitlab.com/hmajid2301/banterbus/internal/config"
	"gitlab.com/hmajid2301/banterbus/internal/quiz"
	"gitlab.com/hmajid2301/banterbus/internal/recovery"
	"gitlab.com/hmajid2301/banterbus/internal/service"
	"gitlab.com/hmajid2301/banterbus/internal/service/randomizer"
	"gitlab.com/hmajid2301/banterbus/internal/store/db"
	"gitlab.com/hmajid2301/banterbus/internal/store/pubsub"
	"gitlab.com/hmajid2301/banterbus/internal/telemetry"
	transporthttp "gitlab.com/hmajid2301/banterbus/internal/transport/http"
	"gitlab.com/hmajid2301/banterbus/internal/transport/websockets"
	"gitlab.com/hmajid2301/banterbus/internal/views"
	"go.opentelemetry.io/contrib/processors/minsev"
)

//go:embed static
var staticFiles embed.FS

func main() {
	var exitCode int

	err := mainLogic()
	if err != nil {
		logger := telemetry.NewLogger(minsev.SeverityInfo)
		logger.ErrorContext(context.Background(), "failed to start app", slog.Any("error", err))
		exitCode = 1
	}
	defer func() { os.Exit(exitCode) }()
}

func mainLogic() error {
	// INFO: separate shutdown context allows canceling state machines before HTTP shutdown
	shutdownCtx, shutdownCancel := context.WithCancel(context.Background())
	defer shutdownCancel()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	conf, err := config.LoadConfig(ctx)
	if err != nil {
		return fmt.Errorf("failed to load config: %w", err)
	}

	telemtryShtudown, err := telemetry.Setup(ctx, conf.App.Environment, conf.App.LogLevel)
	if err != nil {
		return fmt.Errorf("failed to setup otel: %w", err)
	}

	defer func() {
		err = errors.Join(err, telemtryShtudown(ctx))
	}()

	if err := telemetry.InitializeMetrics(ctx); err != nil {
		return fmt.Errorf("failed to initialize metrics: %w", err)
	}

	logger := telemetry.NewLogger(conf.App.LogLevel)

	pool, err := db.NewPool(ctx, conf.DB.URI)
	if err != nil {
		return fmt.Errorf("failed to setup database pool: %w", err)
	}
	defer pool.Close()

	database := db.NewDB(pool, conf.App.Retries, conf.App.BaseDelay)

	err = internal.LoadLocales(conf.App.DefaultLocale)
	if err != nil {
		return fmt.Errorf("error loading locales: %w", err)
	}

	userRandomizer := randomizer.NewUserRandomizer()
	lobbyService := service.NewLobbyService(database, userRandomizer, conf.App.DefaultLocale.String())
	playerService := service.NewPlayerService(database, userRandomizer)
	roundService := service.NewRoundService(database, userRandomizer, conf.App.DefaultLocale.String())
	questionService := service.NewQuestionService(database, userRandomizer, conf.App.DefaultLocale.String())

	fsys, err := fs.Sub(staticFiles, "static")
	if err != nil {
		return fmt.Errorf("failed to create embed file system: %w", err)
	}

	redisClient, err := pubsub.NewRedisClient(conf.Redis.Address, conf.App.Retries)
	if err != nil {
		return fmt.Errorf("failed to create redis client: %w", err)
	}

	rules, err := views.RuleMarkdown(conf.App.DefaultGame)
	if err != nil {
		return fmt.Errorf("failed to convert rules MD to HTML: %w", err)
	}

	subscriber := websockets.NewSubscriber(
		lobbyService,
		playerService,
		roundService,
		logger,
		&redisClient,
		conf,
		rules,
		shutdownCtx,
	)

	recoveryManager := recovery.NewManager(database, subscriber, subscriber, roundService, logger)
	go func() {
		if err := recoveryManager.RecoverActiveGames(ctx); err != nil {
			logger.WarnContext(ctx, "failed to recover active games", slog.Any("error", err))
		}
	}()

	// INFO: recover games that wedged after startup (e.g. all players left and the
	// state machine timer never advanced them). Only games past their deadline
	// are touched so live games are never disturbed. The same tick first reaps
	// abandoned pauses: a host who pauses and closes their laptop must not leave
	// the room stuck in Playing forever.
	go func() {
		ticker := time.NewTicker(1 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := recoveryManager.ReapExpiredPauses(ctx); err != nil {
					logger.WarnContext(ctx, "periodic pause reaper failed", slog.Any("error", err))
				}
				if err := recoveryManager.RecoverExpiredActiveGames(ctx); err != nil {
					logger.WarnContext(ctx, "periodic recovery failed", slog.Any("error", err))
				}
			}
		}
	}()

	var authHandler *transporthttp.AuthHandler
	tokenIssuer := conf.OIDC.IssuerURL
	jwksURL := conf.JWT.JWKSURL
	if conf.OIDC.IssuerURL != "" {
		provider, err := transporthttp.DiscoverOIDC(ctx, conf.OIDC.IssuerURL)
		if err != nil {
			return fmt.Errorf("failed to discover OIDC provider: %w", err)
		}
		// Discovery is authoritative for the JWKS location and issuer.
		jwksURL = provider.JWKSURL
		if provider.IssuerURL != "" {
			tokenIssuer = provider.IssuerURL
		}
		authHandler = transporthttp.NewAuthHandler(
			logger,
			provider,
			conf.OIDC.ClientID,
			conf.OIDC.ClientSecret,
		)
		authHandler.RedirectURL = conf.OIDC.RedirectURL
		authHandler.Scopes = conf.OIDC.Scopes
		authHandler.EndSessionURL = provider.EndSessionURL
	}

	if conf.OIDC.IssuerURL == "" {
		if tokenIssuer == "" {
			tokenIssuer = conf.JWT.Issuer
		}
		if conf.OIDC.Audience == "" {
			conf.OIDC.Audience = conf.JWT.Audience
		}
	}

	if conf.OIDC.IssuerURL != "" && conf.OIDC.RedirectURL == "" && !isLocalEnvironment(conf.App.Environment) {
		return fmt.Errorf(
			"BANTERBUS_OIDC_REDIRECT_URI must be set when OIDC is configured outside local development",
		)
	}

	var k keyfunc.Keyfunc
	if jwksURL != "" {
		storage, err := jwkset.NewStorageFromHTTP(jwksURL, jwkset.HTTPClientStorageOptions{Ctx: ctx})
		if err != nil {
			logger.WarnContext(ctx, "failed to setup jwkset storage, JWT validation disabled", slog.Any("error", err))
		} else {
			k, err = keyfunc.New(keyfunc.Options{
				Storage: storage,
			})
			if err != nil {
				logger.WarnContext(ctx, "failed to create keyfunc, JWT validation disabled", slog.Any("error", err))
			}
		}
	}

	tokenAudience := conf.OIDC.Audience
	if conf.OIDC.IssuerURL != "" && tokenAudience == "" {
		tokenAudience = conf.OIDC.ClientID
	}

	// INFO: quiz sessions live in memory and are written through to Redis so they survive a restart.
	// They still assume a single instance per environment.
	var quizHost *transporthttp.QuizHost
	if conf.App.PublicURL != "" {
		quizStore := quiz.NewStore()
		quizStore.SetPersister(quiz.RedisPersister{Client: redisClient.Redis})
		restored, err := quizStore.Load(ctx, time.Now())
		if err != nil {
			logger.WarnContext(ctx, "failed to restore some quiz sessions", slog.Any("error", err))
		}
		logger.InfoContext(ctx, "restored quiz sessions", slog.Int("count", restored))
		subscriber.EnableQuiz(quizStore)
		quizHost = &transporthttp.QuizHost{
			Store:         quizStore,
			Broadcast:     subscriber,
			PublicURL:     conf.App.PublicURL,
			Audience:      conf.App.QuizAudience,
			AllowedOrigin: conf.App.QuizAllowedOrigin,
			Logger:        logger,
		}
		go func() {
			ticker := time.NewTicker(time.Minute)
			defer ticker.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case now := <-ticker.C:
					quizStore.Expire(now)
				}
			}
		}()
	}

	serverConfig := transporthttp.ServerConfig{
		Host:          conf.Server.Host,
		Port:          conf.Server.Port,
		DefaultLocale: conf.App.DefaultLocale,
		Environment:   conf.App.Environment,
		AdminGroup:    conf.JWT.AdminGroup,
		GroupsClaim:   conf.JWT.GroupsClaim,
		RoleMap:       conf.JWT.RoleMap,
		TokenIssuer:   tokenIssuer,
		TokenAudience: tokenAudience,
		QuizHost:      quizHost,
	}
	var keyFunc func(token *jwt.Token) (interface{}, error)
	if k != nil {
		keyFunc = k.Keyfunc
	}
	if authHandler != nil {
		authHandler.SetTokenVerifier(keyFunc, tokenIssuer)
	}
	server := transporthttp.NewServer(
		subscriber,
		logger,
		http.FS(fsys),
		keyFunc,
		questionService,
		authHandler,
		serverConfig,
	)

	go func() {
		logger.InfoContext(
			ctx,
			"starting server",
			slog.String("host", conf.Server.Host),
			slog.Int("port", conf.Server.Port),
		)
		if err := server.Serve(ctx); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("failed to serve server", "error", err)
		}
	}()

	terminateHandler(shutdownCtx, shutdownCancel, logger, server, subscriber)

	return nil
}

func isLocalEnvironment(environment string) bool {
	switch environment {
	case "local", "test", "development":
		return true
	default:
		return false
	}
}

func terminateHandler(
	shutdownCtx context.Context,
	shutdownCancel context.CancelFunc,
	logger *slog.Logger,
	srv *transporthttp.Server,
	subscriber *websockets.Subscriber,
) {
	ctx, stop := signal.NotifyContext(shutdownCtx, syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	<-ctx.Done()
	stop()
	shutdownStart := time.Now()
	logger.InfoContext(ctx, "received shutdown signal, starting graceful shutdown")

	shutdownCancel()
	logger.InfoContext(ctx, "signaled all state machines to stop")

	stateMachineTimeout := 5 * time.Second
	stateMachineStart := time.Now()
	allCompleted := subscriber.WaitForStateMachines(ctx, stateMachineTimeout)
	stateMachineDuration := time.Since(stateMachineStart)

	if !allCompleted {
		logger.WarnContext(ctx, "forcing cancellation of remaining state machines")
		subscriber.CancelAllStateMachines(ctx)
	}

	totalTimeout := 25 * time.Second
	elapsed := time.Since(shutdownStart)
	remainingTimeout := totalTimeout - elapsed
	if remainingTimeout < 1*time.Second {
		remainingTimeout = 1 * time.Second
	}

	httpShutdownCtx, cancel := context.WithTimeout(context.Background(), remainingTimeout)
	defer cancel()

	logger.InfoContext(ctx, "shutting down HTTP server",
		slog.Duration("timeout", remainingTimeout))

	if err := srv.Shutdown(httpShutdownCtx); err != nil {
		logger.ErrorContext(ctx, "unexpected error while shutting down server", slog.Any("error", err))
	} else {
		logger.InfoContext(ctx, "server shutdown completed successfully")
	}

	totalDuration := time.Since(shutdownStart)
	logger.InfoContext(ctx, "shutdown completed",
		slog.Bool("graceful", allCompleted),
		slog.Duration("state_machine_duration", stateMachineDuration),
		slog.Duration("total_duration", totalDuration))
}
