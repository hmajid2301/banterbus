package http

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func testLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func testProvider(tokenURL string) OIDCProvider {
	return OIDCProvider{
		IssuerURL:        "https://idp.example.com",
		AuthorizationURL: "https://idp.example.com/authorize",
		TokenURL:         tokenURL,
		JWKSURL:          "https://idp.example.com/jwks",
	}
}

func TestDiscoverOIDC(t *testing.T) {
	t.Parallel()

	t.Run("Should parse a discovery document", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"issuer":"https://idp.example.com",
				"authorization_endpoint":"https://idp.example.com/authorize",
				"token_endpoint":"https://idp.example.com/token",
				"jwks_uri":"https://idp.example.com/jwks"
			}`)
		}))
		t.Cleanup(server.Close)

		provider, err := DiscoverOIDC(t.Context(), server.URL)
		require.NoError(t, err)
		assert.Equal(t, "https://idp.example.com/authorize", provider.AuthorizationURL)
		assert.Equal(t, "https://idp.example.com/jwks", provider.JWKSURL)
	})

	t.Run("Should error when endpoints are missing", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"issuer":"https://idp.example.com"}`)
		}))
		t.Cleanup(server.Close)

		_, err := DiscoverOIDC(t.Context(), server.URL)
		assert.Error(t, err)
	})

	t.Run("Should error on a non-200 response", func(t *testing.T) {
		t.Parallel()

		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}))
		t.Cleanup(server.Close)

		_, err := DiscoverOIDC(t.Context(), server.URL)
		assert.Error(t, err)
	})
}

func TestAuthHandlerLogin(t *testing.T) {
	t.Parallel()

	handler := NewAuthHandler(testLogger(), testProvider("https://idp.example.com/token"), "cid", "secret")

	req := httptest.NewRequest(http.MethodGet, "/login", nil)
	req.Host = "banterbus.test"
	rec := httptest.NewRecorder()
	handler.Login(rec, req)

	require.Equal(t, http.StatusFound, rec.Code)

	stateCookie := findCookie(t, rec, "oauth_state")
	require.NotEmpty(t, stateCookie)

	location, err := url.Parse(rec.Header().Get("Location"))
	require.NoError(t, err)
	assert.Equal(t, "/authorize", location.Path)
	assert.Equal(t, "cid", location.Query().Get("client_id"))
	assert.Equal(t, "code", location.Query().Get("response_type"))
	assert.Equal(t, "https://banterbus.test/callback", location.Query().Get("redirect_uri"))
	assert.Equal(t, stateCookie, location.Query().Get("state"))
	assert.Contains(t, location.Query().Get("scope"), "openid")
}

func TestAuthHandlerCallback(t *testing.T) {
	t.Parallel()

	t.Run("Should reject a state mismatch", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(testLogger(), testProvider("https://idp.example.com/token"), "cid", "secret")

		req := httptest.NewRequest(http.MethodGet, "/callback?state=other&code=abc", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "expected"})
		rec := httptest.NewRecorder()
		handler.Callback(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("Should reject a missing code", func(t *testing.T) {
		t.Parallel()

		handler := NewAuthHandler(testLogger(), testProvider("https://idp.example.com/token"), "cid", "secret")

		req := httptest.NewRequest(http.MethodGet, "/callback?state=expected", nil)
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "expected"})
		rec := httptest.NewRecorder()
		handler.Callback(rec, req)

		assert.Equal(t, http.StatusBadRequest, rec.Code)
	})

	t.Run("Should exchange the code and set token cookies", func(t *testing.T) {
		t.Parallel()

		var sawBasicAuth bool
		tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _, sawBasicAuth = r.BasicAuth()
			assert.NoError(t, r.ParseForm())
			assert.Equal(t, "authorization_code", r.Form.Get("grant_type"))
			assert.Equal(t, "abc", r.Form.Get("code"))

			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"access_token":"access-token",
				"token_type":"Bearer",
				"expires_in":3600,
				"refresh_token":"refresh-token"
			}`)
		}))
		t.Cleanup(tokenServer.Close)

		handler := NewAuthHandler(testLogger(), testProvider(tokenServer.URL), "cid", "secret")

		req := httptest.NewRequest(http.MethodGet, "/callback?state=expected&code=abc", nil)
		req.Host = "banterbus.test"
		req.AddCookie(&http.Cookie{Name: "oauth_state", Value: "expected"})
		rec := httptest.NewRecorder()
		handler.Callback(rec, req)

		require.Equal(t, http.StatusFound, rec.Code)
		assert.Equal(t, "/", rec.Header().Get("Location"))
		assert.True(t, sawBasicAuth, "token exchange should use client credentials")
		assert.Equal(t, "access-token", findCookie(t, rec, "access_token"))
		assert.Equal(t, "refresh-token", findCookie(t, rec, "refresh_token"))
	})
}

func TestAuthHandlerLogout(t *testing.T) {
	t.Parallel()

	handler := NewAuthHandler(testLogger(), testProvider("https://idp.example.com/token"), "cid", "secret")

	req := httptest.NewRequest(http.MethodGet, "/logout", nil)
	rec := httptest.NewRecorder()
	handler.Logout(rec, req)

	assert.Equal(t, http.StatusFound, rec.Code)
	assert.Equal(t, "/login", rec.Header().Get("Location"))
	for _, name := range []string{"access_token", "refresh_token", "oauth_state"} {
		assert.Empty(t, findCookie(t, rec, name), "cookie %s should be cleared", name)
	}
}

func TestAuthHandlerRefreshToken(t *testing.T) {
	t.Parallel()

	tokenServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.NoError(t, r.ParseForm())
		assert.Equal(t, "refresh_token", r.Form.Get("grant_type"))
		assert.Equal(t, "old-refresh", r.Form.Get("refresh_token"))

		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{
			"access_token":"new-access",
			"token_type":"Bearer",
			"expires_in":120,
			"refresh_token":"new-refresh"
		}`)
	}))
	t.Cleanup(tokenServer.Close)

	handler := NewAuthHandler(testLogger(), testProvider(tokenServer.URL), "cid", "secret")

	access, refresh, expiresIn, err := handler.RefreshToken(t.Context(), "old-refresh")
	require.NoError(t, err)
	assert.Equal(t, "new-access", access)
	assert.Equal(t, "new-refresh", refresh)
	assert.Equal(t, 120, expiresIn)
}

func findCookie(t *testing.T, rec *httptest.ResponseRecorder, name string) string {
	t.Helper()

	for _, cookie := range rec.Result().Cookies() {
		if cookie.Name == name {
			return cookie.Value
		}
	}
	return ""
}
