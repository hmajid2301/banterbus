// Package identity carries the authenticated principal through the request
// context so handlers and views can read it without re-parsing the token.
package identity

import "context"

type contextKey string

var claimsContextKey = contextKey("identity.claims")

// Claims is the subset of the verified token used by the application.
type Claims struct {
	Subject string
	Email   string
	Name    string
	Groups  []string
}

// SetInContext returns a context carrying the verified claims.
func SetInContext(ctx context.Context, claims Claims) context.Context {
	return context.WithValue(ctx, claimsContextKey, claims)
}

// GetFromContext returns the verified claims, if the request was authenticated.
func GetFromContext(ctx context.Context) (Claims, bool) {
	value := ctx.Value(claimsContextKey)
	if value == nil {
		return Claims{}, false
	}

	claims, ok := value.(Claims)
	return claims, ok
}
