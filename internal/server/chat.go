package server

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"keyroute/internal/providers"
	"keyroute/internal/router"
	"keyroute/internal/store"
	"keyroute/internal/usage"
)

const maxRequestBody = 32 << 20 // 32 MiB

type chatRequest struct {
	raw   map[string]any
	model string
	needs router.Needs
	counts usage.MessageCounts
}

func decodeChatRequest(r *http.Request) (*chatRequest, error) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBody+1))
	if err != nil {
		return nil, fmt.Errorf("read request body: %w", err)
	}
	if len(body) > maxRequestBody {
		return nil, errors.New("request body too large")
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, fmt.Errorf("invalid JSON body: %w", err)
	}
	model, _ := raw["model"].(string)
	req := &chatRequest{
		raw:    raw,
		model:  strings.TrimSpace(model),
		needs:  router.AnalyzeRequest(raw),
		counts: usage.CountMessages(raw),
	}
	return req, nil
}

func isAutoModel(model string) bool {
	return model == "" || strings.EqualFold(model, "auto")
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	req, err := decodeChatRequest(r)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	if msgs, ok := req.raw["messages"].([]any); ok && len(msgs) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", "messages must not be empty")
		return
	}

	candidates, err := s.resolveCandidates(req)
	if err != nil {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found", err.Error())
		return
	}
	if len(candidates) == 0 {
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found",
			"no enabled model can serve this request (check providers, enabled models, and capability filters)")
		return
	}

	requestID := newRequestID()
	started := time.Now()
	endpoint := "/v1/chat/completions"

	var lastErr error
	var lastStatus int
	for i, cand := range candidates {
		attemptStart := time.Now()
		apiKey, keyErr := s.resolveKey(cand.Provider)
		if keyErr != nil {
			lastErr = fmt.Errorf("provider %s: %w", cand.Provider.Name, keyErr)
			lastStatus = http.StatusUnauthorized
			s.recordAttempt(requestID, i+1, cand, "error", http.StatusUnauthorized, lastErr.Error(), time.Since(attemptStart))
			continue
		}
		target := cand.Target(apiKey)

		if req.needs.Stream {
			handle, streamErr := providers.StartChatStream(r.Context(), target, req.raw)
			if streamErr != nil {
				lastErr = streamErr
				lastStatus = statusFromErr(streamErr)
				s.recordAttempt(requestID, i+1, cand, "error", lastStatus, streamErr.Error(), time.Since(attemptStart))
				continue
			}
			s.recordAttempt(requestID, i+1, cand, "success", http.StatusOK, "", time.Since(attemptStart))
			s.finishStream(w, r, req, cand, handle, requestID, endpoint, i+1, started)
			return
		}

		result, chatErr := providers.DoChatNonStream(r.Context(), target, req.raw)
		if chatErr != nil {
			lastErr = chatErr
			lastStatus = statusFromErr(chatErr)
			s.recordAttempt(requestID, i+1, cand, "error", lastStatus, chatErr.Error(), time.Since(attemptStart))
			continue
		}
		s.recordAttempt(requestID, i+1, cand, "success", result.HTTPStatus, "", time.Since(attemptStart))
		s.recordSuccess(req, cand, result.Usage, usage.CountResponseToolCalls(result.Body), requestID, endpoint, i+1, time.Since(started), false)
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("X-KeyRoute-Request-Id", requestID)
		w.Header().Set("X-KeyRoute-Model", cand.Model.UpstreamModelID)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(result.Body)
		return
	}

	// Every candidate failed.
	msg := "all candidates failed"
	if lastErr != nil {
		msg = "all candidates failed; last error: " + lastErr.Error()
	}
	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	s.recordFailure(req, requestID, endpoint, len(candidates), time.Since(started), lastStatus, lastErr)
	status := http.StatusBadGateway
	writeOpenAIError(w, status, "upstream_error", msg)
}

func (s *Server) finishStream(
	w http.ResponseWriter,
	r *http.Request,
	req *chatRequest,
	cand router.Candidate,
	handle *providers.StreamHandle,
	requestID, endpoint string,
	attempts int,
	started time.Time,
) {
	defer handle.Close()

	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-KeyRoute-Request-Id", requestID)
	w.Header().Set("X-KeyRoute-Model", cand.Model.UpstreamModelID)
	w.WriteHeader(http.StatusOK)

	acc := &usage.StreamAccumulator{}
	writeSSE := func(payload []byte) bool {
		if _, err := w.Write([]byte("data: ")); err != nil {
			return false
		}
		if _, err := w.Write(payload); err != nil {
			return false
		}
		if _, err := w.Write([]byte("\n\n")); err != nil {
			return false
		}
		if flusher != nil {
			flusher.Flush()
		}
		return true
	}

	for evt := range handle.Events {
		acc.Add(evt)
		if !writeSSE(evt) {
			// Client disconnected; stop reading.
			break
		}
	}
	if flusher != nil {
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	}

	u := acc.Finalize()
	streamErr := ""
	aborted := false
	if err := handle.Err(); err != nil {
		streamErr = err.Error()
		aborted = true
	}
	if streamErr == "" && r.Context().Err() != nil {
		streamErr = r.Context().Err().Error()
		aborted = true
	}
	s.recordSuccess(req, cand, u, acc.ToolCalls, requestID, endpoint, attempts, time.Since(started), aborted || streamErr != "")
	if streamErr != "" {
		s.logger.Printf("request %s: stream ended early: %s", requestID, streamErr)
	}
	_ = streamErr
}

func (s *Server) resolveCandidates(req *chatRequest) ([]router.Candidate, error) {
	models, err := s.opts.Store.ListModels(0)
	if err != nil {
		return nil, err
	}
	provs, err := s.opts.Store.ListProviders()
	if err != nil {
		return nil, err
	}
	byID := make(map[int64]store.Provider, len(provs))
	for _, p := range provs {
		byID[p.ID] = p
	}
	if isAutoModel(req.model) {
		enabledRouting, err := s.opts.Store.EnabledRoutingModels()
		if err != nil {
			return nil, err
		}
		return router.BuildCandidates(enabledRouting, byID, req.needs), nil
	}
	cand, err := router.SelectExplicit(req.model, models, byID)
	if err != nil {
		return nil, err
	}
	return []router.Candidate{*cand}, nil
}

func (s *Server) resolveKey(p store.Provider) (string, error) {
	if p.KeyRef == "" {
		return "", nil
	}
	if s.opts.Keys == nil {
		return "", errors.New("no secret resolver configured for provider key")
	}
	return s.opts.Keys.APIKey(p)
}

func statusFromErr(err error) int {
	var ue *providers.UpstreamError
	if errors.As(err, &ue) && ue.HTTPStatus > 0 {
		return ue.HTTPStatus
	}
	return http.StatusBadGateway
}

func (s *Server) recordAttempt(requestID string, index int, cand router.Candidate, status string, httpStatus int, errMsg string, dur time.Duration) {
	if s.opts.Store == nil {
		return
	}
	_ = s.opts.Store.InsertRoutingAttempt(&store.RoutingAttempt{
		RequestID:    requestID,
		AttemptIndex: index,
		ProviderID:   cand.Provider.ID,
		ModelID:      cand.Model.ID,
		Status:       status,
		HTTPStatus:   httpStatus,
		Error:        errMsg,
		DurationMS:   dur.Milliseconds(),
	})
}

func (s *Server) recordSuccess(
	req *chatRequest,
	cand router.Candidate,
	u providers.Usage,
	responseToolCalls int,
	requestID, endpoint string,
	attempts int,
	dur time.Duration,
	streamInterrupted bool,
) {
	if s.opts.Store == nil {
		return
	}
	cost := usage.Cost(cand.Model, u)
	savings := usage.CacheSavings(cand.Model, u)
	status := "success"
	if streamInterrupted {
		status = "error"
	}
	ev := &store.UsageEvent{
		RequestID:         requestID,
		ProviderID:        cand.Provider.ID,
		ModelID:           cand.Model.ID,
		RequestedModel:    req.model,
		Endpoint:          endpoint,
		Stream:            req.needs.Stream,
		PromptTokens:      u.PromptTokens,
		CompletionTokens:  u.CompletionTokens,
		CacheReadTokens:   u.CacheReadTokens,
		CacheWriteTokens:  u.CacheWriteTokens,
		ReasoningTokens:   u.ReasoningTokens,
		TotalTokens:       u.TotalTokens,
		UserMessages:      req.counts.User,
		AssistantMessages: req.counts.Assistant,
		SystemMessages:    req.counts.System,
		ToolCalls:         req.counts.ToolCalls + responseToolCalls,
		CostEstimate:      cost,
		CacheSavings:      savings,
		Currency:          cand.Model.Currency,
		Status:            status,
		DurationMS:        dur.Milliseconds(),
	}
	if streamInterrupted {
		ev.ErrorCode = "stream_interrupted"
		ev.ErrorMessage = "stream ended before completion"
		ev.Aborted = true
		ev.StreamError = "stream ended before completion"
	}
	_ = s.opts.Store.InsertUsageEvent(ev)
}

func (s *Server) recordFailure(req *chatRequest, requestID, endpoint string, attempts int, dur time.Duration, status int, err error) {
	if s.opts.Store == nil {
		return
	}
	code := fmt.Sprintf("http_%d", status)
	msg := ""
	if err != nil {
		msg = err.Error()
	}
	_ = s.opts.Store.InsertUsageEvent(&store.UsageEvent{
		RequestID:         requestID,
		RequestedModel:    req.model,
		Endpoint:          endpoint,
		Stream:            req.needs.Stream,
		UserMessages:      req.counts.User,
		AssistantMessages: req.counts.Assistant,
		SystemMessages:    req.counts.System,
		ToolCalls:         req.counts.ToolCalls,
		Currency:          "USD",
		Status:            "error",
		ErrorCode:         code,
		ErrorMessage:      msg,
		DurationMS:        dur.Milliseconds(),
	})
}

func newRequestID() string {
	b := make([]byte, 12)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("req_%d", time.Now().UnixNano())
	}
	return "req_" + hex.EncodeToString(b)
}
