package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCSRFMiddleware_GET_Request(t *testing.T) {
	t.Parallel()

	middleware := NewCSRFMiddleware()
	handler := middleware.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/test", nil)
	req.Header.Set("X-Forwarded-Proto", "https")
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)

	// Check that CSRF token cookie was set
	cookies := w.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, cookie := range cookies {
		if cookie.Name == csrfTokenName {
			csrfCookie = cookie
			break
		}
	}

	assert.NotNil(t, csrfCookie)
	assert.NotEmpty(t, csrfCookie.Value)
	assert.True(t, csrfCookie.Secure)
	assert.Equal(t, http.SameSiteStrictMode, csrfCookie.SameSite)
}

func TestCSRFMiddleware_POST_WithValidToken(t *testing.T) {
	t.Parallel()

	middleware := NewCSRFMiddleware()
	handler := middleware.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// First, get a token
	getReq := httptest.NewRequest(http.MethodGet, "/test", nil)
	getW := httptest.NewRecorder()
	handler.ServeHTTP(getW, getReq)

	// Extract token from cookie
	cookies := getW.Result().Cookies()
	var token string
	for _, cookie := range cookies {
		if cookie.Name == csrfTokenName {
			token = cookie.Value
			break
		}
	}

	// Now make POST request with token
	form := url.Values{}
	form.Add(csrfTokenName, token)
	postReq := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(form.Encode()))
	postReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	postReq.AddCookie(&http.Cookie{Name: csrfTokenName, Value: token})

	postW := httptest.NewRecorder()
	handler.ServeHTTP(postW, postReq)

	assert.Equal(t, http.StatusOK, postW.Code)
}

func TestCSRFMiddleware_POST_WithInvalidToken(t *testing.T) {
	t.Parallel()

	middleware := NewCSRFMiddleware()
	handler := middleware.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Make POST request with invalid token
	form := url.Values{}
	form.Add(csrfTokenName, "invalid-token")
	req := httptest.NewRequest(http.MethodPost, "/test", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.AddCookie(&http.Cookie{Name: csrfTokenName, Value: "different-token"})

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestCSRFMiddleware_POST_WithHeaderToken(t *testing.T) {
	t.Parallel()

	middleware := NewCSRFMiddleware()
	handler := middleware.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	token := "test-token-value"

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	req.Header.Set(csrfHeaderName, token)
	req.AddCookie(&http.Cookie{Name: csrfTokenName, Value: token})

	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestCSRFMiddleware_POST_NoToken(t *testing.T) {
	t.Parallel()

	middleware := NewCSRFMiddleware()
	handler := middleware.CSRF(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodPost, "/test", nil)
	w := httptest.NewRecorder()

	handler.ServeHTTP(w, req)

	assert.Equal(t, http.StatusForbidden, w.Code)
}

func TestGenerateCSRFToken(t *testing.T) {
	t.Parallel()

	token1, err1 := generateCSRFToken()
	token2, err2 := generateCSRFToken()

	assert.NoError(t, err1)
	assert.NoError(t, err2)
	assert.NotEmpty(t, token1)
	assert.NotEmpty(t, token2)
	assert.NotEqual(t, token1, token2) // Should be unique
}
