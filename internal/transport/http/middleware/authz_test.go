package middleware_test

import (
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
