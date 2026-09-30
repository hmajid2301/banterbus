package middleware

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"net/http"
	"time"
)

const (
	csrfTokenName   = "csrf_token"
	csrfHeaderName  = "X-CSRF-Token"
	csrfTokenLength = 32
)

type CSRFMiddleware struct {
	tokenGenerator func() (string, error)
}

func NewCSRFMiddleware() *CSRFMiddleware {
	return &CSRFMiddleware{
		tokenGenerator: generateCSRFToken,
	}
}

func (c *CSRFMiddleware) CSRF(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			// Safe methods - just ensure token is set
			c.ensureCSRFToken(w, r)
			next.ServeHTTP(w, r)
		case http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodPatch:
			// Unsafe methods - validate token
			if !c.validateCSRFToken(r) {
				http.Error(w, "CSRF token validation failed", http.StatusForbidden)
				return
			}
			next.ServeHTTP(w, r)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func (c *CSRFMiddleware) ensureCSRFToken(w http.ResponseWriter, r *http.Request) {
	// Check if token already exists in cookie
	cookie, err := r.Cookie(csrfTokenName)
	if err != nil || cookie.Value == "" {
		// Generate new token
		token, err := c.tokenGenerator()
		if err != nil {
			return
		}

		//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
		http.SetCookie(w, &http.Cookie{
			Name:     csrfTokenName,
			Value:    token,
			Path:     "/",
			HttpOnly: false, // Need to be accessible to JavaScript
			Secure:   RequestIsSecure(r),
			SameSite: http.SameSiteStrictMode,
			Expires:  time.Now().Add(24 * time.Hour),
		})
	}
}

func (c *CSRFMiddleware) validateCSRFToken(r *http.Request) bool {
	// Get token from cookie
	cookie, err := r.Cookie(csrfTokenName)
	if err != nil || cookie.Value == "" {
		return false
	}

	cookieToken := cookie.Value

	// Get token from header or form
	headerToken := r.Header.Get(csrfHeaderName)
	formToken := r.FormValue(csrfTokenName)

	submittedToken := headerToken
	if submittedToken == "" {
		submittedToken = formToken
	}

	if submittedToken == "" {
		return false
	}

	// Constant-time comparison to prevent timing attacks
	return subtle.ConstantTimeCompare([]byte(cookieToken), []byte(submittedToken)) == 1
}

func generateCSRFToken() (string, error) {
	bytes := make([]byte, csrfTokenLength)
	if _, err := rand.Read(bytes); err != nil {
		return "", fmt.Errorf("failed to generate CSRF token: %w", err)
	}
	return base64.URLEncoding.EncodeToString(bytes), nil
}

// GetCSRFToken extracts the CSRF token from the request for use in templates
func GetCSRFToken(r *http.Request) string {
	cookie, err := r.Cookie(csrfTokenName)
	if err != nil {
		return ""
	}
	return cookie.Value
}
