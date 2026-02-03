// Package server provides HTTP routing for the MESHX Manager.
package server

import (
	"net/http"
	"strings"
)

// HandlerFunc is an HTTP handler function (alias for http.HandlerFunc).
type HandlerFunc = http.HandlerFunc

// Middleware is a function that wraps a handler.
type Middleware func(http.HandlerFunc) http.HandlerFunc

// Router is a simple HTTP router.
// It supports method-based routing and middleware.
type Router struct {
	routes      map[string]map[string]HandlerFunc // method -> pattern -> handler
	middleware  []Middleware
	notFound    HandlerFunc
	methodNotOK HandlerFunc
}

// NewRouter creates a new Router.
func NewRouter() *Router {
	return &Router{
		routes: make(map[string]map[string]HandlerFunc),
		notFound: func(w http.ResponseWriter, r *http.Request) {
			http.NotFound(w, r)
		},
		methodNotOK: func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "Method Not Allowed", http.StatusMethodNotAllowed)
		},
	}
}

// Use adds middleware to the router.
func (rt *Router) Use(mw Middleware) {
	rt.middleware = append(rt.middleware, mw)
}

// Get registers a GET handler.
func (rt *Router) Get(pattern string, handler HandlerFunc) {
	rt.handle("GET", pattern, handler)
}

// Post registers a POST handler.
func (rt *Router) Post(pattern string, handler HandlerFunc) {
	rt.handle("POST", pattern, handler)
}

// Put registers a PUT handler.
func (rt *Router) Put(pattern string, handler HandlerFunc) {
	rt.handle("PUT", pattern, handler)
}

// Delete registers a DELETE handler.
func (rt *Router) Delete(pattern string, handler HandlerFunc) {
	rt.handle("DELETE", pattern, handler)
}

// Patch registers a PATCH handler.
func (rt *Router) Patch(pattern string, handler HandlerFunc) {
	rt.handle("PATCH", pattern, handler)
}

// handle registers a handler for a method and pattern.
func (rt *Router) handle(method, pattern string, handler HandlerFunc) {
	if rt.routes[method] == nil {
		rt.routes[method] = make(map[string]HandlerFunc)
	}
	rt.routes[method][pattern] = handler
}

// SetNotFound sets the handler for 404 responses.
func (rt *Router) SetNotFound(handler HandlerFunc) {
	rt.notFound = handler
}

// SetMethodNotAllowed sets the handler for 405 responses.
func (rt *Router) SetMethodNotAllowed(handler HandlerFunc) {
	rt.methodNotOK = handler
}

// ServeHTTP implements http.Handler.
func (rt *Router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// Find matching handler
	handler := rt.findHandler(r.Method, r.URL.Path)
	if handler == nil {
		// Check if path exists for other methods
		if rt.pathExists(r.URL.Path) {
			rt.methodNotOK(w, r)
			return
		}
		rt.notFound(w, r)
		return
	}

	// Apply middleware (in reverse order)
	for i := len(rt.middleware) - 1; i >= 0; i-- {
		handler = rt.middleware[i](handler)
	}

	handler(w, r)
}

// findHandler finds a handler for a method and path.
// It prefers more specific patterns over less specific ones.
func (rt *Router) findHandler(method, path string) HandlerFunc {
	routes := rt.routes[method]
	if routes == nil {
		return nil
	}

	// Exact match - highest priority
	if handler, ok := routes[path]; ok {
		return handler
	}

	// Collect all matching wildcard patterns and choose the most specific
	var bestPattern string
	var bestHandler HandlerFunc
	bestScore := -1

	for pattern, handler := range routes {
		if matchWildcard(pattern, path) {
			score := patternSpecificity(pattern, path)
			if score > bestScore {
				bestScore = score
				bestPattern = pattern
				bestHandler = handler
			}
		}
	}

	_ = bestPattern // Suppress unused variable warning (useful for debugging)
	return bestHandler
}

// patternSpecificity returns a score indicating how specific a pattern is for a path.
// Higher score = more specific match.
// - Patterns with exact segment count get higher scores than trailing wildcard patterns
// - Patterns with more literal (non-wildcard) segments get higher scores
func patternSpecificity(pattern, path string) int {
	patternParts := strings.Split(pattern, "/")
	pathParts := strings.Split(path, "/")

	score := 0

	// Patterns that match exact segment count are more specific
	// than patterns ending with /* that match any trailing segments
	if !strings.HasSuffix(pattern, "/*") && len(patternParts) == len(pathParts) {
		score += 1000 // Big bonus for exact segment count match
	}

	// Count literal (non-wildcard) segments - more literals = more specific
	for _, part := range patternParts {
		if part != "*" && part != "" {
			score += 10
		}
	}

	// Longer patterns (more segments) are generally more specific
	score += len(patternParts)

	return score
}

// matchWildcard checks if a path matches a pattern with wildcards.
// Supports * anywhere in the pattern (e.g., /nodes/*/delete, /api/nodes/*).
func matchWildcard(pattern, path string) bool {
	if !strings.Contains(pattern, "*") {
		return false
	}

	// Split pattern and path into segments
	patternParts := strings.Split(pattern, "/")
	pathParts := strings.Split(path, "/")

	// Pattern ending with /* can match any number of trailing segments
	if strings.HasSuffix(pattern, "/*") {
		// Remove trailing empty part from pattern
		if patternParts[len(patternParts)-1] == "*" {
			patternParts = patternParts[:len(patternParts)-1]
		}
		// Path must have at least as many parts as pattern (minus the *)
		if len(pathParts) < len(patternParts) {
			return false
		}
		// Match all pattern parts
		for i, part := range patternParts {
			if part != "*" && part != pathParts[i] {
				return false
			}
		}
		return true
	}

	// For patterns with * in the middle, must have same number of parts
	if len(patternParts) != len(pathParts) {
		return false
	}

	// Match each part
	for i, part := range patternParts {
		if part != "*" && part != pathParts[i] {
			return false
		}
	}
	return true
}

// pathExists checks if a path exists for any method.
func (rt *Router) pathExists(path string) bool {
	for _, routes := range rt.routes {
		if _, ok := routes[path]; ok {
			return true
		}
		// Check wildcard patterns
		for pattern := range routes {
			if matchWildcard(pattern, path) {
				return true
			}
		}
	}
	return false
}

// Group creates a route group with a prefix.
func (rt *Router) Group(prefix string) *RouteGroup {
	return &RouteGroup{
		router: rt,
		prefix: prefix,
	}
}

// RouteGroup is a group of routes with a common prefix.
type RouteGroup struct {
	router     *Router
	prefix     string
	middleware []Middleware
}

// Use adds middleware to the group.
func (g *RouteGroup) Use(mw Middleware) {
	g.middleware = append(g.middleware, mw)
}

// Get registers a GET handler in the group.
func (g *RouteGroup) Get(pattern string, handler HandlerFunc) {
	g.router.Get(g.prefix+pattern, g.wrapHandler(handler))
}

// Post registers a POST handler in the group.
func (g *RouteGroup) Post(pattern string, handler HandlerFunc) {
	g.router.Post(g.prefix+pattern, g.wrapHandler(handler))
}

// Put registers a PUT handler in the group.
func (g *RouteGroup) Put(pattern string, handler HandlerFunc) {
	g.router.Put(g.prefix+pattern, g.wrapHandler(handler))
}

// Delete registers a DELETE handler in the group.
func (g *RouteGroup) Delete(pattern string, handler HandlerFunc) {
	g.router.Delete(g.prefix+pattern, g.wrapHandler(handler))
}

// Patch registers a PATCH handler in the group.
func (g *RouteGroup) Patch(pattern string, handler HandlerFunc) {
	g.router.Patch(g.prefix+pattern, g.wrapHandler(handler))
}

// wrapHandler applies group middleware to a handler.
func (g *RouteGroup) wrapHandler(handler HandlerFunc) HandlerFunc {
	for i := len(g.middleware) - 1; i >= 0; i-- {
		handler = g.middleware[i](handler)
	}
	return handler
}
