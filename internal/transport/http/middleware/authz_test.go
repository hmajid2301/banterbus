package middleware_test

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"gitlab.com/hmajid2301/banterbus/internal/transport/http/middleware"
)

func signedToken(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()

	if _, ok := claims["exp"]; !ok {
		claims["exp"] = time.Now().Add(time.Hour).Unix()
	}

	signed, err := jwt.NewWithClaims(jwt.SigningMethodRS256, claims).SignedString(key)
	require.NoError(t, err)
	return signed
}

func TestRequirePermission(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	m := middleware.Middleware{
		Keyfunc:     func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		GroupsClaim: "groups",
		AdminGroup:  "admin",
		RoleMap: map[string][]string{
			"question-readers": {"questions:read"},
			"question-editors": {"questions:write"},
			"group-editors":    {"groups:write"},
		},
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	call := func(permission string, token string) int {
		req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		m.RequirePermission(permission)(okHandler).ServeHTTP(rec, req)
		return rec.Code
	}

	tests := []struct {
		name       string
		permission string
		token      string
		want       int
	}{
		{"missing token", middleware.PermissionQuestionsRead, "", http.StatusUnauthorized},
		{"malformed token", middleware.PermissionQuestionsRead, "not.a.jwt", http.StatusUnauthorized},
		{"no groups claim", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"sub": "u"}), http.StatusForbidden},
		{"unrelated group", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"groups": []any{"viewers"}}), http.StatusForbidden},
		{"read granted", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"groups": []any{"question-readers"}}), http.StatusOK},
		{"write implies read", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"groups": []any{"question-editors"}}), http.StatusOK},
		{"group permission is not a question permission", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"groups": []any{"group-editors"}}), http.StatusForbidden},
		{"admin group alias grants everything", middleware.PermissionGroupsWrite, signedToken(t, key, jwt.MapClaims{"groups": []any{"admin"}}), http.StatusOK},
		{"space delimited groups claim", middleware.PermissionQuestionsWrite, signedToken(t, key, jwt.MapClaims{"groups": "viewers question-editors"}), http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, call(tt.permission, tt.token))
		})
	}
}

func TestRequirePermissionScopes(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	m := middleware.Middleware{
		Keyfunc: func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		RoleMap: map[string][]string{"question-readers": {"questions:read"}},
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	call := func(permission string, token string) int {
		req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		m.RequirePermission(permission)(okHandler).ServeHTTP(rec, req)
		return rec.Code
	}

	tests := []struct {
		name       string
		permission string
		token      string
		want       int
	}{
		{"scope grants permission directly", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"scope": "openid questions:read"}), http.StatusOK},
		{"scope write implies read", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"scope": "questions:write"}), http.StatusOK},
		{"scope array grants permission", middleware.PermissionQuestionsWrite, signedToken(t, key, jwt.MapClaims{"scope": []any{"questions:write"}}), http.StatusOK},
		{"unrelated scope is forbidden", middleware.PermissionQuestionsRead, signedToken(t, key, jwt.MapClaims{"scope": "openid profile"}), http.StatusForbidden},
		{"scope and group combine", middleware.PermissionGroupsRead, signedToken(t, key, jwt.MapClaims{"groups": []any{"question-readers"}, "scope": "groups:read"}), http.StatusOK},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, call(tt.permission, tt.token))
		})
	}
}

func TestRequirePermissionCustomGroupsClaim(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	m := middleware.Middleware{
		Keyfunc:     func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		GroupsClaim: "roles",
		RoleMap:     map[string][]string{"editors": {"questions:read"}},
	}

	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	token := signedToken(t, key, jwt.MapClaims{"roles": []any{"editors"}})
	req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	m.RequirePermission(middleware.PermissionQuestionsRead)(okHandler).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestRequirePermissionDisabledAuth(t *testing.T) {
	t.Parallel()

	m := middleware.Middleware{DisableAuth: true}
	okHandler := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	})

	req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
	rec := httptest.NewRecorder()
	m.RequirePermission(middleware.PermissionQuestionsWrite)(okHandler).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

type stubRefresher struct {
	access    string
	refresh   string
	expiresIn int
	err       error
}

func (s stubRefresher) RefreshToken(
	context.Context,
	string,
) (string, string, int, error) {
	return s.access, s.refresh, s.expiresIn, s.err
}

func TestRequirePermissionAcceptsAccessTokenCookie(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	m := middleware.Middleware{
		Keyfunc:     func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		GroupsClaim: "groups",
		RoleMap:     map[string][]string{"question-readers": {"questions:read"}},
	}

	token := signedToken(t, key, jwt.MapClaims{"groups": []any{"question-readers"}})
	req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: token})
	rec := httptest.NewRecorder()
	m.RequirePermission(middleware.PermissionQuestionsRead)(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
}

func TestRequirePermissionRefreshesExpiredCookie(t *testing.T) {
	t.Parallel()

	key, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)

	expired := signedToken(t, key, jwt.MapClaims{
		"groups": []any{"question-readers"},
		"exp":    time.Now().Add(-time.Hour).Unix(),
	})
	fresh := signedToken(t, key, jwt.MapClaims{"groups": []any{"question-readers"}})

	m := middleware.Middleware{
		Keyfunc:        func(*jwt.Token) (any, error) { return &key.PublicKey, nil },
		GroupsClaim:    "groups",
		RoleMap:        map[string][]string{"question-readers": {"questions:read"}},
		TokenRefresher: stubRefresher{access: fresh, refresh: "new-refresh", expiresIn: 60},
	}

	req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
	req.AddCookie(&http.Cookie{Name: "access_token", Value: expired})
	req.AddCookie(&http.Cookie{Name: "refresh_token", Value: "old-refresh"})
	rec := httptest.NewRecorder()
	m.RequirePermission(middleware.PermissionQuestionsRead)(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	var refreshed string
	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == "access_token" {
			refreshed = cookie.Value
		}
	}
	assert.Equal(t, fresh, refreshed)
}

func TestRequirePermissionRedirectsHTMXToLogin(t *testing.T) {
	t.Parallel()

	m := middleware.Middleware{}
	req := httptest.NewRequest(http.MethodGet, "/admin/questions", nil)
	req.Header.Set("HX-Request", "true")
	rec := httptest.NewRecorder()
	m.RequirePermission(middleware.PermissionQuestionsRead)(
		http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }),
	).ServeHTTP(rec, req)

	assert.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "/login", rec.Header().Get("HX-Redirect"))
}
