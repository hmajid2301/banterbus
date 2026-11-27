package config

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"path/filepath"
	"strings"
	"time"

	"github.com/invopop/ctxi18n/i18n"
	"github.com/sethvargo/go-envconfig"
	"go.opentelemetry.io/contrib/processors/minsev"
)

// INFO: we need another struct for actual config values once we've passed the input ones
type Config struct {
	DB      Database
	Server  Server
	Redis   Redis
	App     App
	JWT     JWT
	OIDC    OIDC
	Timings Timings
	Scoring Scoring
}

type Database struct {
	URI string
}

type Server struct {
	Host string
	Port int
}

type Redis struct {
	Address string
}

type JWT struct {
	JWKSURL     string
	AdminGroup  string
	GroupsClaim string
	RoleMap     map[string][]string
	// Issuer/Audience are optional token claim checks used when OIDC is off
	// (bearer-token deployments).
	Issuer   string
	Audience string
}

// OIDC configures the browser login flow. When IssuerURL is empty the login
// routes are not registered and only bearer tokens are accepted.
type OIDC struct {
	IssuerURL    string
	ClientID     string
	ClientSecret string
	// Audience is validated when set.
	Audience string
	// RedirectURL overrides the request-derived callback URL.
	RedirectURL string
	// Scopes requested during the authorization-code flow.
	Scopes string
}

type App struct {
	Environment   string
	LogLevel      minsev.Severity
	DefaultLocale i18n.Code
	DefaultGame   string
	MaxRounds     int
	AutoReconnect bool
	Retries       int
	BaseDelay     time.Duration
	// PublicURL is the https origin phones use; it enables quiz mode.
	PublicURL string
	// QuizAudience is the aud every quiz host token must carry. Restrict who
	// can obtain such tokens at the identity provider (e.g. allowed groups).
	QuizAudience      string
	QuizAllowedOrigin string
}

type Timings struct {
	ShowQuestionScreenFor   time.Duration
	ShowVotingScreenFor     time.Duration
	AllReadyToNextScreenFor time.Duration
	ShowRevealScreenFor     time.Duration
	ShowScoreScreenFor      time.Duration
	ShowWinnerScreenFor     time.Duration
}

type Scoring struct {
	GuessFibber        int
	FibberEvadeCapture int
}

type In struct {
	DBUsername string `env:"BANTERBUS_DB_USERNAME"`
	DBPassword string `env:"BANTERBUS_DB_PASSWORD"`
	DBHost     string `env:"BANTERBUS_DB_HOST"`
	DBPort     string `env:"BANTERBUS_DB_PORT, default=5432"`
	DBName     string `env:"BANTERBUS_DB_NAME, default=banterbus"`

	RedisAddress string `env:"BANTERBUS_REDIS_ADDRESS"`

	Retries   int `env:"BANTERBUS_RETRIES, default=3"`
	BaseDelay int `env:"BANTERBUS_BASE_DELAY_IN_MS, default=100"`

	Environment       string `env:"BANTERBUS_ENVIRONMENT, default=production"`
	LogLevel          string `env:"BANTERBUS_LOG_LEVEL, default=info"`
	Host              string `env:"BANTERBUS_WEBSERVER_HOST, default=0.0.0.0"`
	Port              int    `env:"BANTERBUS_WEBSERVER_PORT, default=8080"`
	DefaultLocale     string `env:"BANTERBUS_DEFAULT_LOCALE, default=en-GB"`
	DefaultGame       string `env:"BANTERBUS_DEFAULT_GAME, default=fibbing_it"`
	MaxRounds         int    `env:"BANTERBUS_MAX_ROUNDS, default=3"`
	AutoReconnect     bool   `env:"BANTERBUS_AUTO_RECONNECT, default=false"`
	PublicURL         string `env:"BANTERBUS_PUBLIC_URL"`
	QuizAudience      string `env:"BANTERBUS_QUIZ_AUDIENCE"`
	QuizAllowedOrigin string `env:"BANTERBUS_QUIZ_ALLOWED_ORIGIN"`

	JWKSURL     string `env:"BANTERBUS_JWKS_URL"`
	AdminGroup  string `env:"BANTERBUS_JWT_ADMIN_GROUP, default=admin"`
	GroupsClaim string `env:"BANTERBUS_JWT_GROUPS_CLAIM, default=groups"`
	RoleMap     string `env:"BANTERBUS_ROLE_MAP"`
	Issuer      string `env:"BANTERBUS_JWT_ISSUER"`
	Audience    string `env:"BANTERBUS_JWT_AUDIENCE"`

	OIDCIssuerURL    string `env:"BANTERBUS_OIDC_ISSUER_URL"`
	OIDCClientID     string `env:"BANTERBUS_OIDC_CLIENT_ID"`
	OIDCClientSecret string `env:"BANTERBUS_OIDC_CLIENT_SECRET"`
	OIDCAudience     string `env:"BANTERBUS_OIDC_AUDIENCE"`
	OIDCRedirectURL  string `env:"BANTERBUS_OIDC_REDIRECT_URI"`
	OIDCScopes       string `env:"BANTERBUS_OIDC_SCOPES, default=openid email profile offline_access"`

	ShowQuestionScreenFor   time.Duration `env:"SHOW_QUESTION_SCREEN_FOR, default=45s"`
	ShowVotingScreenFor     time.Duration `env:"SHOW_VOTING_SCREEN_FOR, default=60s"`
	AllReadyToNextScreenFor time.Duration `env:"ALL_READY_TO_NEXT_SCREEN_FOR, default=2s"`
	ShowRevealScreenFor     time.Duration `env:"SHOW_REVEAL_SCREEN_FOR, default=15s"`
	ShowScoreScreenFor      time.Duration `env:"SHOW_SCORE_SCREEN_FOR, default=15s"`
	ShowWinnerScreenFor     time.Duration `env:"SHOW_WINNER_SCREEN_FOR, default=15s"`

	GuessFibber        int `env:"GUESS_FIBBER, default=100"`
	FibberEvadeCapture int `env:"FIBBER_EVADE_CAPTURE, default=150"`
}

func LoadConfig(ctx context.Context) (Config, error) {
	var input In
	if err := envconfig.Process(ctx, &input); err != nil {
		return Config{}, err
	}

	if err := validateServerConfig(input); err != nil {
		return Config{}, err
	}

	roleMap, err := parseRoleMap(input.RoleMap)
	if err != nil {
		return Config{}, fmt.Errorf("failed to parse role map: %w", err)
	}

	userinfo := url.UserPassword(input.DBUsername, input.DBPassword)

	var uri string
	if filepath.IsAbs(input.DBHost) {
		uri = fmt.Sprintf(
			"postgresql:///%s?host=%s",
			input.DBName,
			input.DBHost,
		)
	} else {
		uri = fmt.Sprintf(
			"postgresql://%s@%s:%s/%s",
			userinfo.String(),
			input.DBHost,
			input.DBPort,
			input.DBName,
		)
	}

	config := Config{
		DB: Database{
			URI: uri,
		},
		Server: Server{
			Host: input.Host,
			Port: input.Port,
		},
		Redis: Redis{
			Address: input.RedisAddress,
		},
		JWT: JWT{
			JWKSURL:     input.JWKSURL,
			AdminGroup:  input.AdminGroup,
			GroupsClaim: input.GroupsClaim,
			RoleMap:     roleMap,
			Issuer:      input.Issuer,
			Audience:    input.Audience,
		},
		OIDC: OIDC{
			IssuerURL:    input.OIDCIssuerURL,
			ClientID:     input.OIDCClientID,
			ClientSecret: input.OIDCClientSecret,
			Audience:     input.OIDCAudience,
			RedirectURL:  input.OIDCRedirectURL,
			Scopes:       input.OIDCScopes,
		},
		App: App{
			Environment:       input.Environment,
			LogLevel:          parseLogLevel(input.LogLevel),
			DefaultLocale:     i18n.Code(input.DefaultLocale),
			DefaultGame:       input.DefaultGame,
			MaxRounds:         input.MaxRounds,
			AutoReconnect:     input.AutoReconnect,
			PublicURL:         strings.TrimRight(input.PublicURL, "/"),
			QuizAudience:      input.QuizAudience,
			QuizAllowedOrigin: input.QuizAllowedOrigin,
			BaseDelay:         time.Millisecond * time.Duration(input.BaseDelay),
			Retries:           input.Retries,
		},
		Timings: Timings{
			ShowQuestionScreenFor:   input.ShowQuestionScreenFor,
			ShowVotingScreenFor:     input.ShowVotingScreenFor,
			AllReadyToNextScreenFor: input.AllReadyToNextScreenFor,
			ShowRevealScreenFor:     input.ShowRevealScreenFor,
			ShowScoreScreenFor:      input.ShowScoreScreenFor,
			ShowWinnerScreenFor:     input.ShowWinnerScreenFor,
		},
		Scoring: Scoring{
			GuessFibber:        input.GuessFibber,
			FibberEvadeCapture: input.FibberEvadeCapture,
		},
	}

	return config, nil
}

func validateServerConfig(cfg In) error {
	if cfg.Port < 1 || cfg.Port > 65535 {
		return fmt.Errorf("expected port to be between 1 and 65535 but received: %d", cfg.Port)
	}

	hostIP := net.ParseIP(cfg.Host)
	if hostIP == nil {
		return fmt.Errorf("expected valid IPv4 address but received: %v", hostIP)
	}

	if raw := cfg.QuizAllowedOrigin; raw != "" {
		u, err := url.Parse(raw)
		loopback := u != nil && (u.Hostname() == "localhost" || net.ParseIP(u.Hostname()).IsLoopback())
		if err != nil || (u.Scheme != "https" && !(u.Scheme == "http" && loopback)) ||
			u.Hostname() == "" || u.User != nil || raw != u.Scheme+"://"+u.Host || strings.Contains(u.Host, "*") {
			return fmt.Errorf("BANTERBUS_QUIZ_ALLOWED_ORIGIN must be one exact HTTPS origin (or loopback HTTP)")
		}
	}

	if cfg.PublicURL != "" {
		u, err := url.Parse(cfg.PublicURL)
		localHTTP := u != nil && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")
		if err != nil || (u.Scheme != "https" && !localHTTP) || u.Host == "" || u.User != nil ||
			strings.TrimRight(u.Path, "/") != "" || u.RawQuery != "" || u.Fragment != "" {
			return fmt.Errorf("BANTERBUS_PUBLIC_URL must be an https origin, got %q", cfg.PublicURL)
		}
		if cfg.QuizAudience == "" {
			return fmt.Errorf("BANTERBUS_QUIZ_AUDIENCE must be set when BANTERBUS_PUBLIC_URL enables quiz mode")
		}
	}

	return nil
}

func parseRoleMap(raw string) (map[string][]string, error) {
	roleMap := map[string][]string{}
	if strings.TrimSpace(raw) == "" {
		return roleMap, nil
	}

	if err := json.Unmarshal([]byte(raw), &roleMap); err != nil {
		return nil, err
	}

	return roleMap, nil
}

func parseLogLevel(logLevel string) minsev.Severity {
	switch strings.ToLower(logLevel) {
	case "debug":
		return minsev.SeverityDebug
	case "info":
		return minsev.SeverityInfo
	case "warn":
		return minsev.SeverityWarn
	case "error":
		return minsev.SeverityError
	default:
		return minsev.SeverityInfo
	}
}
