package middleware

import (
	"log/slog"

	"github.com/golang-jwt/jwt/v5"
)

type Middleware struct {
	DefaultLocale  string
	Logger         *slog.Logger
	Keyfunc        jwt.Keyfunc
	DisableAuth    bool
	AdminGroup     string
	GroupsClaim    string
	RoleMap        map[string][]string
	TokenRefresher TokenRefresher
	// TokenIssuer and TokenAudience are optional token claim checks. When set,
	// a verified token must match them.
	TokenIssuer   string
	TokenAudience string
}
