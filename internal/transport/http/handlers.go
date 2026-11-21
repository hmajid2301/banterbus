package http

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/invopop/ctxi18n/i18n"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"

	"gitlab.com/hmajid2301/banterbus/internal/transport/http/middleware"
)

type Server struct {
	Logger          *slog.Logger
	Websocket       websocketer
	Config          ServerConfig
	Server          *http.Server
	QuestionService QuestionServicer
}

type ServerConfig struct {
	Host          string
	Port          int
	Environment   string
	DefaultLocale i18n.Code
	AuthDisabled  bool
	AdminGroup    string
	GroupsClaim   string
	RoleMap       map[string][]string
	TokenIssuer   string
	TokenAudience string
	// QuizHost enables the presenter quiz API when set.
	QuizHost *QuizHost
}

type websocketer interface {
	Subscribe(r *http.Request, w http.ResponseWriter) (err error)
}

func NewServer(
	websocketer websocketer,
	logger *slog.Logger,
	staticFS http.FileSystem,
	keyfunc jwt.Keyfunc,
	questionService QuestionServicer,
	authHandler *AuthHandler,
	config ServerConfig,

) *Server {
	s := &Server{
		Websocket:       websocketer,
		Logger:          logger,
		Config:          config,
		QuestionService: questionService,
	}

	handler := s.setupHTTPRoutes(config, keyfunc, staticFS, authHandler)
	writeTimeout := 10
	httpServer := &http.Server{
		Addr:         fmt.Sprintf("%s:%d", s.Config.Host, s.Config.Port),
		ReadTimeout:  time.Second,
		WriteTimeout: time.Duration(writeTimeout) * time.Second,
		Handler:      handler,
	}
	s.Server = httpServer

	return s
}

func (s *Server) setupHTTPRoutes(
	config ServerConfig,
	keyfunc jwt.Keyfunc,
	staticFS http.FileSystem,
	authHandler *AuthHandler,
) http.Handler {
	m := middleware.Middleware{
		DefaultLocale: config.DefaultLocale.String(),
		Logger:        s.Logger,
		Keyfunc:       keyfunc,
		DisableAuth:   config.AuthDisabled,
		AdminGroup:    config.AdminGroup,
		GroupsClaim:   config.GroupsClaim,
		RoleMap:       config.RoleMap,
		TokenIssuer:   config.TokenIssuer,
		TokenAudience: config.TokenAudience,
	}
	if authHandler != nil {
		m.TokenRefresher = authHandler
	}

	router := middleware.NewRouter()
	csrfMiddleware := middleware.NewCSRFMiddleware()

	// Public routes (no middleware)
	publicGroup := router.Group("public")
	publicGroup.HandleFunc("/health", s.healthHandler)
	publicGroup.HandleFunc("/readiness", s.readinessHandler)
	publicGroup.Handle("/static/", http.StripPrefix("/static", http.FileServer(staticFS)))

	// Browser login flow (OIDC authorization code). Only registered when OIDC
	// is configured; otherwise clients must send a bearer token.
	if authHandler != nil {
		publicGroup.HandleFunc("GET /login", authHandler.Login)
		publicGroup.HandleFunc("GET /callback", authHandler.Callback)
		authGroup := router.Group("auth", csrfMiddleware.CSRF)
		authGroup.HandleFunc("POST /logout", authHandler.Logout)
	}

	// Game routes (with locale middleware)
	gameGroup := router.Group("game", m.Locale)
	gameGroup.HandleFunc("/", s.indexHandler)
	gameGroup.HandleFunc("/join/{room_code}", s.joinHandler)
	gameGroup.Handle("/play-again", s.methodHandler(http.MethodPost, s.playAgainHandler))

	// API routes (with locale + auth + CSRF middleware). Read-only for the game.
	apiGroup := router.Group("api", m.Locale, m.ValidateJWT, csrfMiddleware.CSRF)
	apiGroup.Handle("GET /question", http.HandlerFunc(s.getQuestionsHandler))

	// Admin routes (with locale + CSRF middleware). The router does not prefix
	// routes by group name, so every path carries an explicit /admin prefix, and
	// each route declares the permission it needs (reads included).
	adminGroup := router.Group("admin", m.Locale, csrfMiddleware.CSRF)
	questionsRead := adminGroup.With(m.RequirePermission(middleware.PermissionQuestionsRead))
	questionsWrite := adminGroup.With(m.RequirePermission(middleware.PermissionQuestionsWrite))
	groupsRead := adminGroup.With(m.RequirePermission(middleware.PermissionGroupsRead))
	groupsWrite := adminGroup.With(m.RequirePermission(middleware.PermissionGroupsWrite))
	// The admin page and its forms read groups as well as questions.
	pageRead := adminGroup.With(
		m.RequirePermission(middleware.PermissionQuestionsRead),
		m.RequirePermission(middleware.PermissionGroupsRead),
	)
	pageWrite := adminGroup.With(
		m.RequirePermission(middleware.PermissionQuestionsWrite),
		m.RequirePermission(middleware.PermissionGroupsRead),
	)

	questionsRead.Handle("GET /admin/questions", http.HandlerFunc(s.getQuestionsHandler))
	questionsWrite.Handle("POST /admin/questions", http.HandlerFunc(s.addQuestionHandler))
	questionsRead.Handle("GET /admin/questions/{id}", http.HandlerFunc(s.getQuestionByIDHandler))
	questionsWrite.Handle("PUT /admin/questions/{id}", http.HandlerFunc(s.updateQuestionHandler))
	questionsWrite.Handle("PATCH /admin/questions/{id}", http.HandlerFunc(s.patchQuestionHandler))
	questionsWrite.Handle("DELETE /admin/questions/{id}", http.HandlerFunc(s.deleteQuestionHandler))
	questionsWrite.Handle(
		"PUT /admin/questions/{id}/translations/{locale}",
		http.HandlerFunc(s.updateTranslationHandler),
	)
	questionsWrite.Handle(
		"DELETE /admin/questions/{id}/translations/{locale}",
		http.HandlerFunc(s.deleteTranslationHandler),
	)
	questionsWrite.Handle("POST /admin/questions/{id}/enable", http.HandlerFunc(s.enableQuestionHandler))
	questionsWrite.Handle("POST /admin/questions/{id}/disable", http.HandlerFunc(s.disableQuestionHandler))

	groupsRead.Handle("GET /admin/groups", http.HandlerFunc(s.adminGroupsPageHandler))
	groupsWrite.Handle("POST /admin/groups", http.HandlerFunc(s.addGroupHandler))
	groupsWrite.Handle("PUT /admin/groups/{id}", http.HandlerFunc(s.updateGroupHandler))
	groupsWrite.Handle("DELETE /admin/groups/{id}", http.HandlerFunc(s.deleteGroupHandler))

	// Admin UI (server-rendered htmx fragments).
	pageRead.Handle("GET /admin", http.HandlerFunc(s.adminPageHandler))
	questionsRead.Handle("GET /admin/questions/list", http.HandlerFunc(s.adminQuestionsTableHandler))
	groupsRead.Handle("GET /admin/questions/new", http.HandlerFunc(s.adminNewQuestionFormHandler))
	pageRead.Handle("GET /admin/questions/{id}/edit", http.HandlerFunc(s.adminEditQuestionFormHandler))
	questionsWrite.Handle("POST /admin/questions/save", http.HandlerFunc(s.adminSaveQuestionHandler))
	questionsWrite.Handle("POST /admin/questions/{id}/delete", http.HandlerFunc(s.adminDeleteQuestionHandler))
	questionsWrite.Handle("POST /admin/questions/{id}/toggle", http.HandlerFunc(s.adminToggleQuestionHandler))
	pageWrite.Handle("POST /admin/questions/{id}/translation", http.HandlerFunc(s.adminSaveTranslationHandler))
	groupsWrite.Handle("POST /admin/groups/save", http.HandlerFunc(s.adminSaveGroupHandler))
	groupsWrite.Handle("POST /admin/groups/{id}/delete", http.HandlerFunc(s.adminDeleteGroupHandler))

	// Quiz host API: bearer token only (no cookies, so no CSRF). Access tokens
	// carry no groups, so the host is anyone holding a token for the quiz
	// audience; the identity provider limits who can get one.
	if config.QuizHost != nil {
		quizAuth := m
		quizAuth.TokenAudience = config.QuizHost.Audience
		quizAuth.TokenRefresher = nil
		quizGroup := router.Group("quiz-host", bearerOnly, quizAuth.ValidateJWT)
		config.QuizHost.register(quizGroup)
	}

	s.registerDebugRoutes(router)

	httpSpanName := func(_ string, r *http.Request) string {
		return fmt.Sprintf("HTTP %s %s", r.Method, r.URL.Path)
	}

	otelFilters := func(r *http.Request) bool {
		return r.URL.Path != "/health" && r.URL.Path != "/readiness" && !strings.HasPrefix(r.URL.Path, "/static")
	}

	routes := m.Tracing(router)
	routes = m.Logging(routes)
	routes = m.Metrics(routes)

	handler := otelhttp.NewHandler(
		routes,
		"/",
		otelhttp.WithFilter(otelFilters),
		otelhttp.WithSpanNameFormatter(httpSpanName),
	)

	finalMux := http.NewServeMux()
	finalMux.Handle("/ws", http.HandlerFunc(s.subscribeHandler))
	finalMux.Handle("/", handler)

	return finalMux
}

// methodHandler restricts a handler to a specific HTTP method.
func (s *Server) methodHandler(method string, handler http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == method {
			handler(w, r)
		} else {
			http.Error(w, "Method not allowed", http.StatusMethodNotAllowed)
		}
	})
}

func (s *Server) Serve(ctx context.Context) error {
	s.Logger.InfoContext(ctx, "serving server")
	err := s.Server.ListenAndServe()
	if err != nil {
		return err
	}

	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	s.Logger.InfoContext(ctx, "shutting down server")
	err := s.Server.Shutdown(ctx)
	return err
}
