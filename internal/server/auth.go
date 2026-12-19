package server

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"keyroute/internal/store"
)

type apiKeyCtxKey struct{}

// apiKeyFromContext returns the authenticated local API key (nil when the
// request was not authenticated or keys are not enforced).
func apiKeyFromContext(ctx context.Context) *store.APIKey {
	if v, ok := ctx.Value(apiKeyCtxKey{}).(*store.APIKey); ok {
		return v
	}
	return nil
}

func extractBearerOrAPIKey(r *http.Request) string {
	auth := strings.TrimSpace(r.Header.Get("Authorization"))
	if len(auth) > 7 && strings.EqualFold(auth[:7], "Bearer ") {
		return strings.TrimSpace(auth[7:])
	}
	if k := strings.TrimSpace(r.Header.Get("x-api-key")); k != "" {
		return k
	}
	return ""
}

// authenticate resolves the presented local API key against the configured
// keys using the resolver. If no keys are configured, authentication is open
// and it returns (nil, true, "").
func (s *Server) authenticate(r *http.Request) (*store.APIKey, bool, string) {
	if s.opts.Keys == nil || s.opts.Store == nil {
		return nil, true, ""
	}
	keys, err := s.opts.Store.EnabledAPIKeys()
	if err != nil || len(keys) == 0 {
		return nil, true, ""
	}
	presented := extractBearerOrAPIKey(r)
	if presented == "" {
		return nil, false, "missing API key: send Authorization: Bearer <keyroute-api-key>"
	}
	for i := range keys {
		raw, err := s.opts.Keys.APIKey(store.Provider{KeyRef: keys[i].KeyRef})
		if err == nil && raw != "" && raw == presented {
			key := keys[i]
			return &key, true, ""
		}
	}
	return nil, false, "invalid API key"
}

// requireKey wraps a handler with optional local API key authentication.
// When at least one enabled key exists, requests without a valid key receive
// an OpenAI-compatible 401. On success the matched key is attached to the
// request context for per-key usage attribution.
func (s *Server) requireKey(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok, msg := s.authenticate(r)
		if !ok {
			if r.Method == http.MethodPost && r.URL.Path == "/v1/chat/completions" && s.opts.Store != nil {
				_ = s.opts.Store.InsertUsageEvent(&store.UsageEvent{
					RequestID:    newRequestID(),
					Endpoint:     r.URL.Path,
					Currency:     "USD",
					Status:       "error",
					ErrorCode:    fmt.Sprintf("http_%d", http.StatusUnauthorized),
					ErrorMessage: msg,
				})
			}
			writeOpenAIError(w, http.StatusUnauthorized, "invalid_api_key", msg)
			return
		}
		if key != nil {
			_ = s.opts.Store.TouchAPIKey(key.ID)
			r = r.WithContext(context.WithValue(r.Context(), apiKeyCtxKey{}, key))
		}
		next(w, r)
	}
}
