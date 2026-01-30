package auth

import (
	"context"
	"net/http"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/store"
)

// Context keys for request context
type contextKey string

const (
	contextKeySession  contextKey = "session"
	contextKeyOperator contextKey = "operator"
	contextKeyToken    contextKey = "api_token"
)

// Middleware provides authentication middleware for HTTP handlers.
type Middleware struct {
	auth *Authenticator
}

// NewMiddleware creates a new auth Middleware.
func NewMiddleware(auth *Authenticator) *Middleware {
	return &Middleware{auth: auth}
}

// RequireSession is middleware that requires a valid session.
func (m *Middleware) RequireSession(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		session, err := m.auth.ValidateSession(r)
		if err != nil {
			http.Redirect(w, r, "/login", http.StatusSeeOther)
			return
		}

		// Add session to context
		ctx := context.WithValue(r.Context(), contextKeySession, session)
		ctx = context.WithValue(ctx, contextKeyOperator, session.OperatorName)

		next(w, r.WithContext(ctx))
	}
}

// RequireAPIToken is middleware that requires a valid API token.
func (m *Middleware) RequireAPIToken(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, err := m.auth.ValidateAPIToken(r)
		if err != nil {
			http.Error(w, err.Error(), http.StatusUnauthorized)
			return
		}

		// Add token to context
		ctx := context.WithValue(r.Context(), contextKeyToken, token)
		ctx = context.WithValue(ctx, contextKeyOperator, "api:"+token.Name)

		next(w, r.WithContext(ctx))
	}
}

// RequirePermission is middleware that requires a specific permission.
func (m *Middleware) RequirePermission(permission string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token := GetAPITokenFromContext(r.Context())
		if token == nil {
			http.Error(w, "no API token", http.StatusUnauthorized)
			return
		}

		if !token.HasPermission(permission) {
			http.Error(w, "insufficient permissions", http.StatusForbidden)
			return
		}

		next(w, r)
	}
}

// RequireAuth is middleware that requires either a session or API token.
func (m *Middleware) RequireAuth(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Try session first
		session, err := m.auth.ValidateSession(r)
		if err == nil && session != nil {
			ctx := context.WithValue(r.Context(), contextKeySession, session)
			ctx = context.WithValue(ctx, contextKeyOperator, session.OperatorName)
			next(w, r.WithContext(ctx))
			return
		}

		// Try API token
		token, err := m.auth.ValidateAPIToken(r)
		if err == nil && token != nil {
			ctx := context.WithValue(r.Context(), contextKeyToken, token)
			ctx = context.WithValue(ctx, contextKeyOperator, "api:"+token.Name)
			next(w, r.WithContext(ctx))
			return
		}

		// Check if it's an API request or browser request
		if r.Header.Get("Accept") == "application/json" || r.Header.Get(APITokenHeader) != "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}

		// Redirect to login for browser requests
		http.Redirect(w, r, "/login", http.StatusSeeOther)
	}
}

// GetSessionFromContext retrieves the session from the request context.
func GetSessionFromContext(ctx context.Context) *store.Session {
	if session, ok := ctx.Value(contextKeySession).(*store.Session); ok {
		return session
	}
	return nil
}

// GetOperatorFromContext retrieves the operator name from the request context.
func GetOperatorFromContext(ctx context.Context) string {
	if operator, ok := ctx.Value(contextKeyOperator).(string); ok {
		return operator
	}
	return ""
}

// GetAPITokenFromContext retrieves the API token from the request context.
func GetAPITokenFromContext(ctx context.Context) *store.APIToken {
	if token, ok := ctx.Value(contextKeyToken).(*store.APIToken); ok {
		return token
	}
	return nil
}
