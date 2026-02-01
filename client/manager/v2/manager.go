// Package v2 provides the MESHX Manager v2 API.
//
// This is the main entry point for the MESHX Manager, which provides
// a local-only web panel for orchestrating node enrollment and management.
package v2

import (
	"context"

	"github.com/iRavenIO/MESHX/client/manager/v2/internal/config"
	"github.com/iRavenIO/MESHX/client/manager/v2/internal/server"
)

// Config holds the manager configuration.
type Config = config.Config

// DefaultConfig returns a Config with default values.
func DefaultConfig() Config {
	return config.Default()
}

// ConfigFromEnv loads configuration from environment variables.
func ConfigFromEnv() Config {
	return config.FromEnv()
}

// Server is the MESHX Manager server.
type Server struct {
	srv *server.Server
}

// NewServer creates a new manager server.
func NewServer(cfg Config) (*Server, error) {
	srv, err := server.New(cfg)
	if err != nil {
		return nil, err
	}
	return &Server{srv: srv}, nil
}

// Run starts the HTTP server and blocks until it's shut down.
func (s *Server) Run() error {
	return s.srv.Run()
}

// Shutdown gracefully shuts down the server.
func (s *Server) Shutdown(ctx context.Context) error {
	return s.srv.Shutdown(ctx)
}
