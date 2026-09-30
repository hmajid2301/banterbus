package middleware

import (
	"net/http"
	"strings"

	"github.com/golang-jwt/jwt/v5"
)

const (
	PermissionQuestionsRead  = "questions:read"
	PermissionQuestionsWrite = "questions:write"
	PermissionGroupsRead     = "groups:read"
	PermissionGroupsWrite    = "groups:write"

	DefaultGroupsClaim = "groups"
)

// RequirePermission builds middleware that allows the request only when the
// bearer token's groups grant the permission (or a permission that implies it,
// i.e. a write permission implies the matching read permission).
func (m Middleware) RequirePermission(permission string) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if m.DisableAuth {
				next.ServeHTTP(w, r)
				return
			}

			bearerToken, err := getBearerToken(r.Header.Get("authorization"))
			if err != nil {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			claims := jwt.MapClaims{}
			token, err := jwt.ParseWithClaims(bearerToken, claims, m.Keyfunc)
			if err != nil || !token.Valid {
				http.Error(w, "Unauthorized", http.StatusUnauthorized)
				return
			}

			if !m.hasPermission(m.groupsFromClaims(claims), permission) {
				http.Error(w, "Forbidden", http.StatusForbidden)
				return
			}

			next.ServeHTTP(w, r)
		})
	}
}

// groupsFromClaims reads the configured groups claim. It accepts a list of
// strings or a space-delimited string, matching the shape of common idP claims.
func (m Middleware) groupsFromClaims(claims jwt.MapClaims) []string {
	claimName := m.GroupsClaim
	if claimName == "" {
		claimName = DefaultGroupsClaim
	}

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
