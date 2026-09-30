package http

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	oauthStateTTL        = 300
	oauthScope           = "openid email profile offline_access"
	oauthStateCookieName = "oauth_state"
	accessTokenCookie    = "access_token"
	refreshTokenCookie   = "refresh_token"
	stateTokenBytes      = 32

	refreshTokenCookieTTL = 30 * 24 * 3600
)

// OIDCProvider is the subset of the OIDC discovery document we need.
type OIDCProvider struct {
	IssuerURL        string `json:"issuer"`
	AuthorizationURL string `json:"authorization_endpoint"`
	TokenURL         string `json:"token_endpoint"`
	JWKSURL          string `json:"jwks_uri"`
	EndSessionURL    string `json:"end_session_endpoint"`
}

// DiscoverOIDC fetches the provider metadata from the issuer's well-known
// endpoint. It mirrors the discovery lettucego performs with go-oidc, without
// pulling in the extra dependency.
func DiscoverOIDC(ctx context.Context, issuerURL string) (OIDCProvider, error) {
	wellKnown := strings.TrimSuffix(issuerURL, "/") + "/.well-known/openid-configuration"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, wellKnown, nil)
	if err != nil {
		return OIDCProvider{}, fmt.Errorf("failed to build discovery request: %w", err)
	}

	resp, err := http.DefaultClient.Do(req)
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

	return provider, nil
}

// AuthHandler implements the OIDC authorization-code flow with tokens stored in
// HttpOnly cookies, matching the lettucego reference implementation.
type AuthHandler struct {
	logger       *slog.Logger
	provider     OIDCProvider
	clientID     string
	clientSecret string
	// RedirectURL is the registered OAuth callback URL. When empty it is
	// derived from the request (dev only).
	RedirectURL string
}

func NewAuthHandler(logger *slog.Logger, provider OIDCProvider, clientID, clientSecret string) *AuthHandler {
	return &AuthHandler{
		logger:       logger,
		provider:     provider,
		clientID:     clientID,
		clientSecret: clientSecret,
	}
}

// Login starts the authorization-code flow.
func (h *AuthHandler) Login(w http.ResponseWriter, r *http.Request) {
	state, err := generateState()
	if err != nil {
		h.logger.ErrorContext(r.Context(), "failed to generate oauth state", slog.Any("error", err))
		http.Error(w, "Internal Server Error", http.StatusInternalServerError)
		return
	}

	//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    state,
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   oauthStateTTL,
	})

	query := url.Values{
		"client_id":     {h.clientID},
		"response_type": {"code"},
		"redirect_uri":  {h.callbackURL(r)},
		"state":         {state},
		"scope":         {oauthScope},
	}

	http.Redirect(w, r, h.provider.AuthorizationURL+"?"+query.Encode(), http.StatusFound)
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

	tokens, err := h.exchangeCode(ctx, code, h.callbackURL(r))
	if err != nil {
		h.logger.ErrorContext(ctx, "failed to exchange code", slog.Any("error", err))
		http.Error(w, "failed to exchange code", http.StatusInternalServerError)
		return
	}

	h.setTokenCookies(w, r, tokens)

	// Clear the one-time state cookie.
	//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     oauthStateCookieName,
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		Secure:   isSecureRequest(r),
		SameSite: http.SameSiteLaxMode,
		MaxAge:   -1,
	})

	http.Redirect(w, r, "/", http.StatusFound)
}

// Logout clears the session cookies and, when the issuer supports it, ends the
// IdP session too.
func (h *AuthHandler) Logout(w http.ResponseWriter, r *http.Request) {
	for _, name := range []string{accessTokenCookie, refreshTokenCookie, oauthStateCookieName} {
		//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			HttpOnly: true,
			Secure:   isSecureRequest(r),
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}

	if h.provider.EndSessionURL != "" {
		query := url.Values{
			"client_id":                {h.clientID},
			"post_logout_redirect_uri": {baseURL(r) + "/login"},
		}
		http.Redirect(w, r, h.provider.EndSessionURL+"?"+query.Encode(), http.StatusFound)
		return
	}

	http.Redirect(w, r, "/login", http.StatusFound)
}

type tokenResponse struct {
	AccessToken  string `json:"access_token"`
	TokenType    string `json:"token_type"`
	ExpiresIn    int    `json:"expires_in"`
	RefreshToken string `json:"refresh_token"`
	IDToken      string `json:"id_token"`
}

// RefreshToken exchanges a refresh token for a new access token. It satisfies
// middleware.TokenRefresher.
func (h *AuthHandler) RefreshToken(
	ctx context.Context,
	refreshToken string,
) (accessToken, newRefreshToken string, expiresIn int, err error) {
	form := url.Values{
		"grant_type":    {"refresh_token"},
		"refresh_token": {refreshToken},
		"client_id":     {h.clientID},
		"scope":         {oauthScope},
	}
	tokens, err := h.tokenRequest(ctx, form)
	if err != nil {
		return "", "", 0, err
	}

	return tokens.AccessToken, tokens.RefreshToken, accessTokenMaxAge(tokens), nil
}

func (h *AuthHandler) exchangeCode(ctx context.Context, code, redirect string) (tokenResponse, error) {
	form := url.Values{
		"grant_type":   {"authorization_code"},
		"code":         {code},
		"redirect_uri": {redirect},
	}
	return h.tokenRequest(ctx, form)
}

func (h *AuthHandler) tokenRequest(ctx context.Context, form url.Values) (tokenResponse, error) {
	req, err := http.NewRequestWithContext(
		ctx,
		http.MethodPost,
		h.provider.TokenURL,
		strings.NewReader(form.Encode()),
	)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("failed to build token request: %w", err)
	}

	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.SetBasicAuth(h.clientID, h.clientSecret)

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return tokenResponse{}, fmt.Errorf("failed to call token endpoint: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		h.logger.ErrorContext(ctx, "token endpoint returned an error",
			slog.Int("status", resp.StatusCode), slog.String("body", string(body)))
		return tokenResponse{}, fmt.Errorf("token endpoint returned status %d", resp.StatusCode)
	}

	var tokens tokenResponse
	if err := json.NewDecoder(resp.Body).Decode(&tokens); err != nil {
		return tokenResponse{}, fmt.Errorf("failed to decode token response: %w", err)
	}
	if tokens.AccessToken == "" {
		return tokenResponse{}, fmt.Errorf("token response did not include an access token")
	}

	return tokens, nil
}

func (h *AuthHandler) setTokenCookies(w http.ResponseWriter, r *http.Request, tokens tokenResponse) {
	maxAge := accessTokenMaxAge(tokens)
	secure := isSecureRequest(r)

	//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
	http.SetCookie(w, &http.Cookie{
		Name:     accessTokenCookie,
		Value:    tokens.AccessToken,
		Path:     "/",
		HttpOnly: true,
		Secure:   secure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   maxAge,
	})

	if tokens.RefreshToken != "" {
		//nolint:gosec // Secure is derived from the request scheme to support local HTTP development.
		http.SetCookie(w, &http.Cookie{
			Name:     refreshTokenCookie,
			Value:    tokens.RefreshToken,
			Path:     "/",
			HttpOnly: true,
			Secure:   secure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   refreshTokenCookieTTL,
		})
	}
}

// accessTokenMaxAge prefers the token's own exp claim, falling back to expires_in.
func accessTokenMaxAge(tokens tokenResponse) int {
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	claims := jwt.MapClaims{}
	if _, _, err := parser.ParseUnverified(tokens.AccessToken, claims); err == nil {
		if exp, ok := claims["exp"].(float64); ok {
			if seconds := int(time.Until(time.Unix(int64(exp), 0)).Seconds()); seconds > 0 {
				return seconds
			}
		}
	}

	if tokens.ExpiresIn > 0 {
		return tokens.ExpiresIn
	}

	return accessTokenTTLFallback
}

const accessTokenTTLFallback = 3600

func redirectURL(r *http.Request) string {
	return baseURL(r) + "/callback"
}

func baseURL(r *http.Request) string {
	scheme := "https"
	if !isSecureRequest(r) {
		scheme = "http"
	}
	return fmt.Sprintf("%s://%s", scheme, r.Host)
}

// callbackURL prefers the configured redirect URI so a reverse proxy's Host
// header can never influence it.
func (h *AuthHandler) callbackURL(r *http.Request) string {
	if h.RedirectURL != "" {
		return h.RedirectURL
	}
	return redirectURL(r)
}

func isSecureRequest(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return !strings.HasPrefix(r.Host, "localhost:") && !strings.HasPrefix(r.Host, "127.0.0.1:")
}

func generateState() (string, error) {
	bytes := make([]byte, stateTokenBytes)
	if _, err := rand.Read(bytes); err != nil {
		return "", err
	}
	return base64.URLEncoding.EncodeToString(bytes), nil
}
