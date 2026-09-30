package middleware

import (
	"fmt"
	"net/http"
	"strings"

	"gitlab.com/hmajid2301/banterbus/internal/identity"
)

// ValidateJWT requires a verified token but no particular permission. It
// accepts a bearer token or the access_token cookie and populates the identity
// in the request context.
func (m Middleware) ValidateJWT(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if m.DisableAuth {
			next.ServeHTTP(w, r)
			return
		}

		claims, err := m.authenticate(w, r)
		if err != nil {
			m.unauthorized(w, r)
			return
		}

		ctx := identity.SetInContext(r.Context(), m.identityFromClaims(claims))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func getBearerToken(authHeader string) (string, error) {
	if authHeader == "" {
		return "", fmt.Errorf("no authorization header")
	}

	if !strings.HasPrefix(authHeader, "Bearer ") {
		return "", fmt.Errorf("no bearer prefix in authorization header")
	}

	bearerToken := strings.TrimPrefix(authHeader, "Bearer ")
	if bearerToken == "" {
		return "", fmt.Errorf("no jwt in authorization header")
	}
	return bearerToken, nil
}
