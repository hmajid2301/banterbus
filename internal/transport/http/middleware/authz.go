package middleware

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"gitlab.com/hmajid2301/banterbus/internal/identity"
)

const (
	PermissionQuestionsRead  = "questions:read"
	PermissionQuestionsWrite = "questions:write"
	PermissionGroupsRead     = "groups:read"
	PermissionGroupsWrite    = "groups:write"

	DefaultGroupsClaim = "groups"

	accessTokenCookie  = "access_token"
	refreshTokenCookie = "refresh_token"

	tokenRefreshLeeway = 5 * time.Minute
	// refreshTokenTTL is deliberately much longer than an access token so the
	// session survives past access-token expiry.
	refreshTokenTTL = 30 * 24 * time.Hour
)

// TokenRefresher exchanges a refresh token for a new access token. It is
// implemented by the OIDC auth handler and is optional.
type TokenRefresher interface {
	RefreshToken(ctx context.Context, refreshToken string) (accessToken, newRefreshToken string, expiresIn int, err error)
}

// RequirePermission builds middleware that allows the request only when the
// presented token's groups grant the permission (or a permission that implies
// it, i.e. a write permission implies the matching read permission).
func (m Middleware) RequirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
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

			if !m.hasPermission(m.groupsFromClaims(claims), permission) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}

			ctx := identity.SetInContext(r.Context(), m.identityFromClaims(claims))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// authenticate resolves and verifies a token from the Authorization header or
// the access_token cookie, transparently refreshing it when possible.
func (m Middleware) authenticate(w http.ResponseWriter, r *http.Request) (jwt.MapClaims, error) {
	token := extractToken(r)
	if token == "" {
		if refreshed, claims := m.tryRefresh(w, r); refreshed {
			return claims, nil
		}
		return nil, errors.New("no token presented")
	}

	claims, err := m.verify(token)
	if err == nil {
		if nearExpiry(claims) {
			if refreshed, newClaims := m.tryRefresh(w, r); refreshed {
				return newClaims, nil
			}
		}
		return claims, nil
	}

	if refreshed, newClaims := m.tryRefresh(w, r); refreshed {
		return newClaims, nil
	}

	return nil, err
}

func (m Middleware) verify(token string) (jwt.MapClaims, error) {
	options := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256", "ES256", "EdDSA"}),
	}
	if m.TokenIssuer != "" {
		options = append(options, jwt.WithIssuer(m.TokenIssuer))
	}
	if m.TokenAudience != "" {
		options = append(options, jwt.WithAudience(m.TokenAudience))
	}

	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(token, claims, m.Keyfunc, options...)
	if err != nil {
		return nil, err
	}
	if !parsed.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}

func (m Middleware) tryRefresh(w http.ResponseWriter, r *http.Request) (bool, jwt.MapClaims) {
	if m.TokenRefresher == nil {
		return false, nil
	}

	cookie, err := r.Cookie(refreshTokenCookie)
	if err != nil || cookie.Value == "" {
		return false, nil
	}

	accessToken, newRefresh, expiresIn, err := m.TokenRefresher.RefreshToken(r.Context(), cookie.Value)
	if err != nil {
		m.Logger.DebugContext(r.Context(), "token refresh failed", "error", err)
		return false, nil
	}

	claims, err := m.verify(accessToken)
	if err != nil {
		m.Logger.DebugContext(r.Context(), "refreshed token failed verification", "error", err)
		return false, nil
	}

	secure := requestIsSecure(r)
	//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     accessTokenCookie,
		Value:    accessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   expiresIn,
	})
	if newRefresh != "" {
		//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
		http.SetCookie(w, &http.Cookie{
			Name:     refreshTokenCookie,
			Value:    newRefresh,
			Path:     "/",
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   int(refreshTokenTTL.Seconds()),
		})
	}

	return true, claims
}

// unauthorized redirects htmx requests to the login page and returns 401 for
// everything else, so the admin UI can recover without a JSON error.
func (m Middleware) unauthorized(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusOK)
		return
	}

	http.Error(w, "Unauthorized", http.StatusUnauthorized)
}

func extractToken(r *http.Request) string {
	if bearer, err := getBearerToken(r.Header.Get("authorization")); err == nil {
		return bearer
	}

	if cookie, err := r.Cookie(accessTokenCookie); err == nil {
		return cookie.Value
	}

	return ""
}

func nearExpiry(claims jwt.MapClaims) bool {
	exp, ok := claims["exp"].(float64)
	if !ok {
		return false
	}
	return time.Until(time.Unix(int64(exp), 0)) <= tokenRefreshLeeway
}

func (m Middleware) identityFromClaims(claims jwt.MapClaims) identity.Claims {
	result := identity.Claims{Groups: groupsFromClaims(claims, m.groupsClaimName())}
	if subject, ok := claims["sub"].(string); ok {
		result.Subject = subject
	}
	if email, ok := claims["email"].(string); ok {
		result.Email = email
	}
	if name, ok := claims["name"].(string); ok {
		result.Name = name
	}
	return result
}

func (m Middleware) groupsFromClaims(claims jwt.MapClaims) []string {
	return groupsFromClaims(claims, m.groupsClaimName())
}

func (m Middleware) groupsClaimName() string {
	if m.GroupsClaim == "" {
		return DefaultGroupsClaim
	}
	return m.GroupsClaim
}

// groupsFromClaims reads the configured groups claim. It accepts a list of
// strings or a space-delimited string, matching the shape of common idP claims.
func groupsFromClaims(claims jwt.MapClaims, claimName string) []string {
	raw, ok := claims[claimName]
	if !ok {
		return nil
	}

	switch value := raw.(type) {
	case []any:
		groups := make([]string, 0, len(value))
		for _, item := range value {
			if group, ok := item.(string); ok {
				groups = append(groups, group)
			}
		}
		return groups
	case []string:
		return value
	case string:
		return strings.Fields(value)
	default:
		return nil
	}
}

func (m Middleware) hasPermission(groups []string, permission string) bool {
	permissions := map[string]bool{}
	for _, group := range groups {
		if m.AdminGroup != "" && group == m.AdminGroup {
			permissions[PermissionQuestionsRead] = true
			permissions[PermissionQuestionsWrite] = true
			permissions[PermissionGroupsRead] = true
			permissions[PermissionGroupsWrite] = true
		}
		for _, granted := range m.RoleMap[group] {
			permissions[granted] = true
		}
	}

	if permissions[permission] {
		return true
	}

	switch permission {
	case PermissionQuestionsRead:
		return permissions[PermissionQuestionsWrite]
	case PermissionGroupsRead:
		return permissions[PermissionGroupsWrite]
	default:
		return false
	}
}

func requestIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return !strings.HasPrefix(r.Host, "localhost:") && !strings.HasPrefix(r.Host, "127.0.0.1:")
}
