package http

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/oauth2"

	"gitlab.com/hmajid2301/banterbus/internal/transport/http/middleware"
)

const (
	oauthStateTTL           = 300
	oauthStateCookieName    = "oauth_state"
	oauthVerifierCookieName = "oauth_verifier"
	oauthNonceCookieName    = "oauth_nonce"
	stateTokenBytes         = 32
	oauthScope              = "openid email profile offline_access"
	accessTokenTTLFallback  = 3600
)

// OIDCProvider is the subset of the OIDC discovery document the app needs.
type OIDCProvider struct {
	IssuerURL        string `json:"issuer"`
	AuthorizationURL string `json:"authorization_endpoint"`
	TokenURL         string `json:"token_endpoint"`
	JWKSURL          string `json:"jwks_uri"`
	EndSessionURL    string `json:"end_session_endpoint"`
}

var oidcHTTPClient = &http.Client{Timeout: 10 * time.Second}

// DiscoverOIDC fetches the provider metadata from the issuer's well-known
// endpoint.
func DiscoverOIDC(ctx context.Context, issuerURL string) (OIDCProvider, error) {
	wellKnown := strings.TrimSuffix(issuerURL, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return OIDCProvider{}, fmt.Errorf("failed to build discovery request: %w", err)
	}

	resp, err := oidcHTTPClient.Do(req)
	if err != nil {
		return OIDCProvider{}, fmt.Errorf("failed to fetch OIDC discovery document: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return OIDCProvider{}, fmt.Errorf("OIDC discovery returned status %d", resp.StatusCode)
	}

	var provider OIDCProvider
	if err := json.NewDecoder(resp.Body).Decode(&provider); err != nil {
		return OIDCProvider{}, fmt.Errorf("failed to decode OIDC discovery document: %w", err)
	}

	if provider.AuthorizationURL == "" || provider.TokenURL == "" || provider.JWKSURL == "" {
		return OIDCProvider{}, fmt.Errorf("OIDC discovery document is missing required endpoints")
	}

	if provider.IssuerURL != "" && strings.TrimSuffix(provider.IssuerURL, "/") != strings.TrimSuffix(issuerURL, "/") {
		return OIDCProvider{}, fmt.Errorf("OIDC issuer mismatch: discovered %q, configured %q", provider.IssuerURL, issuerURL)
	}

	return provider, nil
}

// AuthHandler implements the OIDC authorization-code flow with tokens stored in
// HttpOnly cookies.
type AuthHandler struct {
	logger       *slog.Logger
	oauth2Config oauth2.Config
	keyfunc      jwt.Keyfunc
	issuer       string
	// RedirectURL overrides the request-derived callback URL.
	RedirectURL string
	// EndSessionURL is the IdP end-session endpoint, used by Logout when set.
	EndSessionURL string
	// Scopes are requested during the authorization-code flow. When empty the
	// default OIDC scopes are used.
	Scopes string
}

func NewAuthHandler(logger *slog.Logger, provider OIDCProvider, clientID, clientSecret string) *AuthHandler {
	return &AuthHandler{
		logger: logger,
		oauth2Config: oauth2.Config{
			ClientID:     clientID,
			ClientSecret: clientSecret,
			Endpoint: oauth2.Endpoint{
				AuthURL:  provider.AuthorizationURL,
				TokenURL: provider.TokenURL,
			},
		},
		issuer: provider.IssuerURL,
	}
}

// SetTokenVerifier configures the keyfunc and issuer used to verify id_tokens.
func (h *AuthHandler) SetTokenVerifier(keyfunc jwt.Keyfunc, issuer string) {
	h.keyfunc = keyfunc
	if issuer != "" {
		h.issuer = issuer
	}
}

// configFor returns a per-request oauth2 config with the derived redirect URL
// and requested scopes applied.
func (h *AuthHandler) configFor(r *http.Request) *oauth2.Config {
	cfg := h.oauth2Config
	cfg.RedirectURL = h.redirectURL(r)
	cfg.Scopes = h.scopes()
	return &cfg
}

func (h *AuthHandler) scopes() []string {
	if h.Scopes != "" {
		return strings.Fields(h.Scopes)
	}
	return strings.Fields(oauthScope)
}

func (h *AuthHandler) redirectURL(r *http.Request) string {
	if h.RedirectURL != "" {
		return h.RedirectURL
	}
	return baseURL(r) + "/callback"
}

// Login starts the authorization-code flow.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	state, err := generateToken()
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to generate oauth state", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	verifier, err := generateToken()
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to generate code verifier", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	nonce, err := generateToken()
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to generate nonce", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	for name, value := range map[string]string{
		oauthStateCookieName:    state,
		oauthVerifierCookieName: verifier,
		oauthNonceCookieName:    nonce,
	} {
		middleware.SetAuthCookie(w, r, name, value, oauthStateTTL)
	}

	authURL := h.configFor(r).AuthCodeURL(
		state,
		oauth2.S256ChallengeOption(verifier),
		oauth2.SetAuthURLParam("nonce", nonce),
	)

	http.Redirect(w, r, authURL, http.StatusFound)
}

// Callback validates the state, exchanges the code and stores the tokens.
func (h *AuthHandler) Callback(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()

	stateCookie, err := r.Cookie(oauthStateCookieName)
	if err != nil || stateCookie.Value == "" {
		http.Error(w, "missing state cookie", http.StatusBadRequest)
		return
	}

	if subtle.ConstantTimeCompare([]byte(r.URL.Query().Get("state")), []byte(stateCookie.Value)) != 1 {
		http.Error(w, "state mismatch", http.StatusBadRequest)
		return
	}

	code := r.URL.Query().Get("code")
	if code == "" {
		http.Error(w, "missing code", http.StatusBadRequest)
		return
	}

	verifierCookie, err := r.Cookie(oauthVerifierCookieName)
	if err != nil || verifierCookie.Value == "" {
		http.Error(w, "missing code verifier", http.StatusBadRequest)
		return
	}

	nonce := ""
	if nonceCookie, err := r.Cookie(oauthNonceCookieName); err == nil {
		nonce = nonceCookie.Value
	}

	token, err := h.configFor(r).Exchange(ctx, code, oauth2.VerifierOption(verifierCookie.Value))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to exchange code", slog.Any("error", err))
		http.Error(w, "failed to exchange code", http.StatusInternalServerError)
		return
	}

	// A missing id_token is tolerated because authorization uses the access token.
	if rawIDToken, ok := token.Extra("id_token").(string); ok && rawIDToken != "" {
		if err := h.verifyIDToken(ctx, rawIDToken, nonce); err != nil {
			h.logger.ErrorContext(ctx, "id_token verification failed", slog.Any("error", err))
			http.Error(w, "invalid id token", http.StatusUnauthorized)
			return
		}
	}

	h.setTokenCookies(w, r, token)

	for _, name := range []string{oauthStateCookieName, oauthVerifierCookieName, oauthNonceCookieName} {
		middleware.SetAuthCookie(w, r, name, "", -1)
	}

	http.Redirect(w, r, "/", http.StatusFound)
}

func (h *AuthHandler) verifyIDToken(ctx context.Context, rawIDToken, nonce string) error {
	if h.keyfunc == nil {
		return errors.New("no keyfunc configured")
	}

	options := []jwt.ParserOption{
		jwt.WithValidMethods([]string{"RS256", "ES256", "EdDSA"}),
		jwt.WithAudience(h.oauth2Config.ClientID),
	}
	if h.issuer != "" {
		options = append(options, jwt.WithIssuer(h.issuer))
	}

	claims := jwt.MapClaims{}
	parsed, err := jwt.ParseWithClaims(rawIDToken, claims, h.keyfunc, options...)
	if err != nil {
		return err
	}
	if !parsed.Valid {
		return errors.New("invalid id token")
	}
	if nonce == "" {
		return errors.New("missing nonce")
	}
	if got, _ := claims["nonce"].(string); got != nonce {
		return errors.New("nonce mismatch")
	}
	return nil
}

// Logout clears the session and ends the IdP session when supported.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{
		oauthStateCookieName,
		oauthVerifierCookieName,
		oauthNonceCookieName,
		middleware.AccessTokenCookie,
		middleware.RefreshTokenCookie,
	} {
		middleware.SetAuthCookie(w, r, name, "", -1)
	}

	target := "/login"
	if h.EndSessionURL != "" {
		query := url.Values{
			"client_id":                {h.oauth2Config.ClientID},
			"post_logout_redirect_uri": {baseURL(r) + "/"},
		}
		target = h.EndSessionURL + "?" + query.Encode()
	}

	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", target)
		w.WriteHeader(http.StatusOK)
		return
	}

	http.Redirect(w, r, target, http.StatusFound)
}

// RefreshToken exchanges a refresh token for a new access token.
func (h *AuthHandler) RefreshToken(
	ctx context.Context,
	refreshToken string,
) (accessToken, newRefreshToken string, expiresIn int, err error) {
	token, err := h.oauth2Config.TokenSource(ctx, &oauth2.Token{RefreshToken: refreshToken}).Token()
	if err != nil {
		return "", "", 0, err
	}

	return token.AccessToken, token.RefreshToken, accessTokenMaxAge(token), nil
}

func (h *AuthHandler) setTokenCookies(w http.ResponseWriter, r *http.Request, token *oauth2.Token) {
	middleware.SetAuthCookie(w, r, middleware.AccessTokenCookie, token.AccessToken, accessTokenMaxAge(token))
	if token.RefreshToken != "" {
		middleware.SetAuthCookie(w, r, middleware.RefreshTokenCookie, token.RefreshToken, int(middleware.RefreshTokenTTL.Seconds()))
	}
}

func accessTokenMaxAge(token *oauth2.Token) int {
	seconds := int(time.Until(token.Expiry).Seconds())
	if seconds <= 0 {
		return accessTokenTTLFallback
	}
	return seconds
}

func baseURL(r *http.Request) string {
	scheme := "https"
	if !middleware.RequestIsSecure(r) {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

func generateToken() (string, error) {
	bytes := make([]byte, stateTokenBytes)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes), nil
}
