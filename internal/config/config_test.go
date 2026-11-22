package config_test

import (
	"os"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.opentelemetry.io/contrib/processors/minsev"

	"gitlab.com/hmajid2301/banterbus/internal/config"
)

func TestLoadConfig(t *testing.T) {
	t.Parallel()

	t.Run("Should load config with default values", func(t *testing.T) {

		envVars := []string{
			"BANTERBUS_DB_USERNAME", "BANTERBUS_DB_PASSWORD", "BANTERBUS_DB_HOST",
			"BANTERBUS_DB_PORT", "BANTERBUS_DB_NAME", "BANTERBUS_REDIS_ADDRESS",
			"BANTERBUS_RETRIES", "BANTERBUS_BASE_DELAY_IN_MS", "BANTERBUS_ENVIRONMENT",
			"BANTERBUS_LOG_LEVEL", "BANTERBUS_WEBSERVER_HOST", "BANTERBUS_WEBSERVER_PORT",
			"BANTERBUS_DEFAULT_LOCALE", "BANTERBUS_DEFAULT_GAME", "BANTERBUS_MAX_ROUNDS",
			"BANTERBUS_AUTO_RECONNECT", "BANTERBUS_DISABLE_TELEMETRY",
			"BANTERBUS_JWKS_URL", "BANTERBUS_JWT_ADMIN_GROUP", "BANTERBUS_JWT_GROUPS_CLAIM", "BANTERBUS_OIDC_ISSUER_URL", "BANTERBUS_OIDC_CLIENT_ID", "BANTERBUS_OIDC_CLIENT_SECRET", "BANTERBUS_OIDC_SCOPES",
			"BANTERBUS_ROLE_MAP", "SHOW_QUESTION_SCREEN_FOR",
			"SHOW_VOTING_SCREEN_FOR", "ALL_READY_TO_NEXT_SCREEN_FOR", "SHOW_REVEAL_SCREEN_FOR",
			"SHOW_SCORE_SCREEN_FOR", "SHOW_WINNER_SCREEN_FOR", "GUESS_FIBBER", "FIBBER_EVADE_CAPTURE",
		}

		originalValues := make(map[string]string)
		for _, envVar := range envVars {
			originalValues[envVar] = os.Getenv(envVar)
			os.Unsetenv(envVar)
		}

		t.Cleanup(func() {
			for envVar, originalValue := range originalValues {
				if originalValue != "" {
					os.Setenv(envVar, originalValue)
				} else {
					os.Unsetenv(envVar)
				}
			}
		})

		ctx := t.Context()
		actualCfg, err := config.LoadConfig(ctx)
		assert.NoError(t, err)

		expectedCfg := config.Config{
			App: config.App{
				Environment:   "production",
				LogLevel:      minsev.SeverityInfo,
				DefaultLocale: "en-GB",
				DefaultGame:   "fibbing_it",
				MaxRounds:     3,
				BaseDelay:     100 * time.Millisecond,
				Retries:       3,
			},
			Server: config.Server{
				Host: "0.0.0.0",
				Port: 8080,
			},
			DB: config.Database{
				URI: "postgresql://:@:5432/banterbus",
			},
			JWT: config.JWT{
				JWKSURL:     "",
				AdminGroup:  "admin",
				GroupsClaim: "groups",
				RoleMap:     map[string][]string{},
			},
			OIDC: config.OIDC{
				Scopes: "openid email profile offline_access",
			},
			Timings: config.Timings{
				ShowQuestionScreenFor:   time.Second * 45,
				ShowVotingScreenFor:     time.Second * 60,
				AllReadyToNextScreenFor: time.Second * 2,
				ShowRevealScreenFor:     time.Second * 15,
				ShowScoreScreenFor:      time.Second * 15,
				ShowWinnerScreenFor:     time.Second * 15,
			},
			Scoring: config.Scoring{
				GuessFibber:        100,
				FibberEvadeCapture: 150,
			},
		}

		assert.Equal(t, expectedCfg, actualCfg)
	})

	t.Run("Should load config with Unix socket", func(t *testing.T) {

		envVars := []string{
			"BANTERBUS_DB_USERNAME", "BANTERBUS_DB_PASSWORD", "BANTERBUS_DB_HOST",
			"BANTERBUS_DB_PORT", "BANTERBUS_DB_NAME", "BANTERBUS_REDIS_ADDRESS",
			"BANTERBUS_RETRIES", "BANTERBUS_BASE_DELAY_IN_MS", "BANTERBUS_ENVIRONMENT",
			"BANTERBUS_LOG_LEVEL", "BANTERBUS_WEBSERVER_HOST", "BANTERBUS_WEBSERVER_PORT",
			"BANTERBUS_DEFAULT_LOCALE", "BANTERBUS_DEFAULT_GAME", "BANTERBUS_MAX_ROUNDS",
			"BANTERBUS_AUTO_RECONNECT", "BANTERBUS_DISABLE_TELEMETRY",
			"BANTERBUS_JWKS_URL", "BANTERBUS_JWT_ADMIN_GROUP", "BANTERBUS_JWT_GROUPS_CLAIM", "BANTERBUS_OIDC_ISSUER_URL", "BANTERBUS_OIDC_CLIENT_ID", "BANTERBUS_OIDC_CLIENT_SECRET", "BANTERBUS_OIDC_SCOPES",
			"BANTERBUS_ROLE_MAP", "SHOW_QUESTION_SCREEN_FOR",
			"SHOW_VOTING_SCREEN_FOR", "ALL_READY_TO_NEXT_SCREEN_FOR", "SHOW_REVEAL_SCREEN_FOR",
			"SHOW_SCORE_SCREEN_FOR", "SHOW_WINNER_SCREEN_FOR", "GUESS_FIBBER", "FIBBER_EVADE_CAPTURE",
		}

		originalValues := make(map[string]string)
		for _, envVar := range envVars {
			originalValues[envVar] = os.Getenv(envVar)
			os.Unsetenv(envVar)
		}

		t.Cleanup(func() {
			for envVar, originalValue := range originalValues {
				if originalValue != "" {
					os.Setenv(envVar, originalValue)
				} else {
					os.Unsetenv(envVar)
				}
			}
		})

		os.Setenv("BANTERBUS_DB_HOST", "/run/postgresql")

		ctx := t.Context()
		actualCfg, err := config.LoadConfig(ctx)
		assert.NoError(t, err)

		expectedUnixCfg := config.Config{
			App: config.App{
				Environment:   "production",
				LogLevel:      minsev.SeverityInfo,
				DefaultLocale: "en-GB",
				DefaultGame:   "fibbing_it",
				MaxRounds:     3,
				BaseDelay:     100 * time.Millisecond,
				Retries:       3,
			},
			Server: config.Server{
				Host: "0.0.0.0",
				Port: 8080,
			},
			DB: config.Database{
				URI: "postgresql:///banterbus?host=/run/postgresql",
			},
			JWT: config.JWT{
				JWKSURL:     "",
				AdminGroup:  "admin",
				GroupsClaim: "groups",
				RoleMap:     map[string][]string{},
			},
			OIDC: config.OIDC{
				Scopes: "openid email profile offline_access",
			},
			Timings: config.Timings{
				ShowQuestionScreenFor:   time.Second * 45,
				ShowVotingScreenFor:     time.Second * 60,
				AllReadyToNextScreenFor: time.Second * 2,
				ShowRevealScreenFor:     time.Second * 15,
				ShowScoreScreenFor:      time.Second * 15,
				ShowWinnerScreenFor:     time.Second * 15,
			},
			Scoring: config.Scoring{
				GuessFibber:        100,
				FibberEvadeCapture: 150,
			},
		}

		assert.Equal(t, expectedUnixCfg, actualCfg)
	})
}

func TestLoadConfigRoleMap(t *testing.T) {
	t.Run("Should parse a role map from JSON", func(t *testing.T) {
		t.Setenv("BANTERBUS_ROLE_MAP", `{"admins":["questions:read","questions:write"]}`)

		cfg, err := config.LoadConfig(t.Context())
		assert.NoError(t, err)
		assert.Equal(t, []string{"questions:read", "questions:write"}, cfg.JWT.RoleMap["admins"])
	})

	t.Run("Should reject an invalid role map", func(t *testing.T) {
		t.Setenv("BANTERBUS_ROLE_MAP", "not-json")

		_, err := config.LoadConfig(t.Context())
		assert.Error(t, err)
	})
}

func TestLoadConfigWinnerTiming(t *testing.T) {
	t.Run("Should read winner duration separately from score duration", func(t *testing.T) {
		t.Setenv("SHOW_SCORE_SCREEN_FOR", "5s")
		t.Setenv("SHOW_WINNER_SCREEN_FOR", "30s")

		cfg, err := config.LoadConfig(t.Context())
		assert.NoError(t, err)
		assert.Equal(t, 5*time.Second, cfg.Timings.ShowScoreScreenFor)
		assert.Equal(t, 30*time.Second, cfg.Timings.ShowWinnerScreenFor)
	})
}
