// Package server exposes KeyRoute's local OpenAI-compatible HTTP API.
package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"keyroute/internal/network"
	"keyroute/internal/router"
	"keyroute/internal/store"
)

// KeyResolver resolves secrets by reference: provider API keys and local
// API-key secrets both live in the secrets manager (KeyRef field).
type KeyResolver interface {
	APIKey(p store.Provider) (string, error)
}

// Options configures a Server.
type Options struct {
	Host     string
	Port     int
	Store    *store.Store
	Keys     KeyResolver
	Version  string
	Started  time.Time
	Logger   *log.Logger
	// Policy overrides the default retry-then-fallback policy.
	Policy *router.Policy
	// PolicySleep overrides the wait function (used by tests).
	PolicySleep func(ctx context.Context, d time.Duration) error
	// Network is the internet connectivity monitor used to wait for
	// connectivity before retrying network failures.
	Network *network.Monitor
}

// Server wraps the HTTP listener and its routes.
type Server struct {
	opts   Options
	http   *http.Server
	logger *log.Logger

	mu     sync.RWMutex
	actual int
	ln     net.Listener

	notifyMu   sync.Mutex
	notifyLast map[string]time.Time
}

// New creates a Server with routes registered.
func New(opts Options) *Server {
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Port < 0 {
		opts.Port = 11435
	}
	if opts.Logger == nil {
		opts.Logger = log.Default()
	}
	if opts.Started.IsZero() {
		opts.Started = time.Now()
	}
	s := &Server{opts: opts, logger: opts.Logger}
	mux := http.NewServeMux()
	s.registerRoutes(mux)
	s.http = &http.Server{
		Handler:           s.withLogging(mux),
		ReadHeaderTimeout: 15 * time.Second,
	}
	return s
}

func (s *Server) registerRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /health", s.handleHealth)
	mux.HandleFunc("GET /v1/models", s.requireKey(s.handleListModels))
	mux.HandleFunc("GET /v1/models/{id}", s.requireKey(s.handleGetModel))
	mux.HandleFunc("POST /v1/chat/completions", s.requireKey(s.handleChatCompletions))
	mux.HandleFunc("GET /", s.handleRoot)
}

// Start listens on the configured address and serves until Shutdown is called.
func (s *Server) Start() error {
	addr := net.JoinHostPort(s.opts.Host, fmt.Sprintf("%d", s.opts.Port))
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("listen on %s: %w (is another KeyRoute or app using port %d?)", addr, err, s.opts.Port)
	}
	s.mu.Lock()
	s.ln = ln
	if tcp, ok := ln.Addr().(*net.TCPAddr); ok {
		s.actual = tcp.Port
	}
	s.mu.Unlock()
	err = s.http.Serve(ln)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

// Port returns the port actually bound (useful when Port 0 was requested).
func (s *Server) Port() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.actual != 0 {
		return s.actual
	}
	return s.opts.Port
}

// Host returns the bind host.
func (s *Server) Host() string { return s.opts.Host }

// BaseURL returns the local endpoint root, e.g. http://127.0.0.1:11435.
func (s *Server) BaseURL() string {
	return fmt.Sprintf("http://%s:%d", s.opts.Host, s.Port())
}

// Shutdown gracefully stops the server.
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil || s.http == nil {
		return nil
	}
	return s.http.Shutdown(ctx)
}

func (s *Server) withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		// Do not log bodies or headers: they may contain API keys or prompts.
		s.logger.Printf("%s %s (%s)", r.Method, r.URL.Path, time.Since(start).Round(time.Millisecond))
	})
}

func (s *Server) handleRoot(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" {
		writeOpenAIError(w, http.StatusNotFound, "not_found", "unknown endpoint: "+r.URL.Path)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"name":    "KeyRoute",
		"version": s.opts.Version,
		"status":  "ok",
		"endpoints": map[string]string{
			"health":           "/health",
			"models":           "/v1/models",
			"chat_completions": "/v1/chat/completions",
		},
		"base_url": strings.TrimRight(s.BaseURL(), "/") + "/v1",
	})
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	var models int
	if s.opts.Store != nil {
		if list, err := s.opts.Store.ListModels(0); err == nil {
			for _, m := range list {
				if m.Enabled {
					models++
				}
			}
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"status":         "ok",
		"version":        s.opts.Version,
		"base_url":       s.BaseURL(),
		"uptime_seconds": int64(time.Since(s.opts.Started).Seconds()),
		"enabled_models": models,
	})
}
