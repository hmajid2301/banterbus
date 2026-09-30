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

	// AccessTokenCookie and RefreshTokenCookie are the shared session cookie
	// names written by the OIDC handler and read by this middleware.
	AccessTokenCookie  = "access_token"
	RefreshTokenCookie = "refresh_token"

	tokenRefreshLeeway = 5 * time.Minute
	// RefreshTokenTTL outlives access tokens so sessions survive expiry.
	RefreshTokenTTL = 30 * 24 * time.Hour
)

type ctxKey int

const (
	claimsContextKey ctxKey = iota
	permissionsContextKey
)

func claimsFromContext(ctx context.Context) (jwt.MapClaims, bool) {
	claims, ok := ctx.Value(claimsContextKey).(jwt.MapClaims)
	return claims, ok
}

// PermissionsFromContext returns the permission set granted to the current
// request, or nil when no authorization middleware has run.
func PermissionsFromContext(ctx context.Context) map[string]bool {
	permissions, _ := ctx.Value(permissionsContextKey).(map[string]bool)
	return permissions
}

// TokenRefresher exchanges a refresh token for a new access token. It is
// implemented by the OIDC auth handler and is optional.
type TokenRefresher interface {
	RefreshToken(ctx context.Context, refreshToken string) (accessToken, newRefreshToken string, expiresIn int, err error)
}

// RequirePermission requires a token whose groups or OAuth scopes grant the
// permission (a write permission implies its matching read permission).
func (m Middleware) RequirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if m.DisableAuth {
				next.ServeHTTP(w, r)
				return
			}

			claims, ok := claimsFromContext(r.Context())
			if !ok {
				var err error
				claims, err = m.authenticate(w, r)
				if err != nil {
					m.unauthorized(w, r)
					return
				}
				r = r.WithContext(context.WithValue(r.Context(), claimsContextKey, claims))
			}

			permissions := m.grantedPermissions(claims)
			r = r.WithContext(context.WithValue(r.Context(), permissionsContextKey, permissions))

			if !m.hasPermission(permissions, permission) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}

			ctx := identity.SetInContext(r.Context(), m.identityFromClaims(claims))
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// authenticate verifies the request token, refreshing it when possible.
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

	cookie, err := r.Cookie(RefreshTokenCookie)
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

	SetAuthCookie(w, r, AccessTokenCookie, accessToken, expiresIn)
	if newRefresh != "" {
		SetAuthCookie(w, r, RefreshTokenCookie, newRefresh, int(RefreshTokenTTL.Seconds()))
	}

	return true, claims
}

// unauthorized redirects htmx requests to login and 401s everything else.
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

	if cookie, err := r.Cookie(AccessTokenCookie); err == nil {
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
	result := identity.Claims{}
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
	return claimStringList(claims, m.groupsClaimName())
}

func (m Middleware) groupsClaimName() string {
	if m.GroupsClaim == "" {
		return DefaultGroupsClaim
	}
	return m.GroupsClaim
}

// scopesFromClaims reads the OAuth `scope` claim. Scopes are treated as literal
// permissions, so an idP can grant `questions:read` directly via scope.
func scopesFromClaims(claims jwt.MapClaims) []string {
	return claimStringList(claims, "scope")
}

// claimStringList reads a claim that is a list of strings or a space-delimited
// string, matching the shapes common idPs emit.
func claimStringList(claims jwt.MapClaims, claimName string) []string {
	raw, ok := claims[claimName]
	if !ok {
		return nil
	}

	switch value := raw.(type) {
	case []any:
		items := make([]string, 0, len(value))
		for _, item := range value {
			if group, ok := item.(string); ok {
				items = append(items, group)
			}
		}
		return items
	case []string:
		return value
	case string:
		return strings.Fields(value)
	default:
		return nil
	}
}

// grantedPermissions collects every permission a token grants: group
// membership (mapped through RoleMap, with AdminGroup as super-user) plus
// OAuth scopes, which are treated as literal permissions.
func (m Middleware) grantedPermissions(claims jwt.MapClaims) map[string]bool {
	permissions := map[string]bool{}

	for _, group := range m.groupsFromClaims(claims) {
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

	for _, scope := range scopesFromClaims(claims) {
		permissions[scope] = true
	}

	return permissions
}

func (m Middleware) hasPermission(permissions map[string]bool, permission string) bool {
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

// SetAuthCookie writes a session cookie using the shared contract.
func SetAuthCookie(w http.ResponseWriter, r *http.Request, name, value string, maxAge int) {
	//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     name,
		Value:    value,
		Path:     "/",
		HttpOnly: true,
		Secure:   RequestIsSecure(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})
}

// RequestIsSecure reports whether the request arrived over TLS.
func RequestIsSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return r.Header.Get("X-Forwarded-Proto") == "https"
}
