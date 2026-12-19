package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"keyroute/internal/network"
	"keyroute/internal/providers"
	"keyroute/internal/router"
	"keyroute/internal/store"
	"keyroute/internal/usage"
)

const maxRequestBody = 32 << 20 // 32 MiB

type chatRequest struct {
	raw    map[string]any
	model  string
	needs  router.Needs
	counts usage.MessageCounts
	// apiKeyID/apiKeyName identify the local API key that authenticated the
	// request, for per-key usage attribution. Zero/empty when keys are not
	// enforced or the request came without one.
	apiKeyID   int64
	apiKeyName string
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

func (s *Server) attachRequestKey(r *http.Request, req *chatRequest) {
	if key := apiKeyFromContext(r.Context()); key != nil {
		req.apiKeyID = key.ID
		req.apiKeyName = key.Name
	}
}

// notifyDedup prevents repeated identical alerts from spamming the list.
type notifyDedup struct {
	mu   sync.Mutex
	last map[string]time.Time
}

func (s *Server) emitNotification(kind, severity, title, message string, cand router.Candidate) {
	if s.opts.Store == nil {
		return
	}
	key := fmt.Sprintf("%s|%d|%d", kind, cand.Provider.ID, cand.Model.ID)
	s.notifyMu.Lock()
	if s.notifyLast == nil {
		s.notifyLast = map[string]time.Time{}
	}
	if t, ok := s.notifyLast[key]; ok && time.Since(t) < 5*time.Minute {
		s.notifyMu.Unlock()
		return
	}
	s.notifyLast[key] = time.Now()
	s.notifyMu.Unlock()

	_ = s.opts.Store.InsertNotification(&store.Notification{
		Kind:       kind,
		Severity:   severity,
		Title:      title,
		Message:    message,
		ProviderID: cand.Provider.ID,
		ModelID:    cand.Model.ID,
	})
}

func (s *Server) policy() router.Policy {
	if s.opts.Policy != nil {
		return *s.opts.Policy
	}
	return router.DefaultPolicy()
}

// callOutcome captures one upstream call attempt.
type callOutcome struct {
	result *providers.ChatResult
	handle *providers.StreamHandle
	err    error
}

func (s *Server) handleChatCompletions(w http.ResponseWriter, r *http.Request) {
	requestID := newRequestID()
	started := time.Now()
	endpoint := "/v1/chat/completions"

	req, err := decodeChatRequest(r)
	if err != nil {
		failReq := &chatRequest{}
		s.attachRequestKey(r, failReq)
		if ctxErr := r.Context().Err(); ctxErr != nil {
			s.recordFailure(failReq, requestID, endpoint, 0, time.Since(started), 499, providers.NewCanceledError(ctxErr))
			return
		}
		s.recordFailure(failReq, requestID, endpoint, 0, time.Since(started), http.StatusBadRequest, err)
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}
	s.attachRequestKey(r, req)
	if msgs, ok := req.raw["messages"].([]any); ok && len(msgs) == 0 {
		err := errors.New("messages must not be empty")
		s.recordFailure(req, requestID, endpoint, 0, time.Since(started), http.StatusBadRequest, err)
		writeOpenAIError(w, http.StatusBadRequest, "invalid_request_error", err.Error())
		return
	}

	candidates, err := s.resolveCandidates(req)
	if err != nil {
		s.recordFailure(req, requestID, endpoint, 0, time.Since(started), http.StatusBadRequest, err)
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found", err.Error())
		return
	}
	if len(candidates) == 0 {
		err := errors.New("no enabled model can serve this request (check providers, enabled models, and capability filters)")
		s.recordFailure(req, requestID, endpoint, 0, time.Since(started), http.StatusBadRequest, err)
		writeOpenAIError(w, http.StatusBadRequest, "model_not_found", err.Error())
		return
	}
	policy := s.policy()

	var lastErr error
	var lastStatus int
	attemptIndex := 0
	attemptTotal := 0
	aborted := false

	for _, cand := range candidates {
		if r.Context().Err() != nil {
			lastErr = providers.NewCanceledError(r.Context().Err())
			lastStatus = 499
			aborted = true
			break
		}
		pinSameModel := cand.Model.ManualRetry || cand.Provider.ManualRetry
		apiKey, keyErr := s.resolveKey(cand.Provider)
		if keyErr != nil {
			lastErr = fmt.Errorf("provider %s: %w", cand.Provider.Name, keyErr)
			lastStatus = http.StatusUnauthorized
			attemptIndex++
			attemptTotal++
			s.recordAttempt(requestID, attemptIndex, cand, "error", http.StatusUnauthorized, "auth", lastErr.Error(), "fallback", 0, time.Since(started))
			s.emitNotification("auth", "error", "Provider key error",
				fmt.Sprintf("%s: %s", cand.Provider.Name, keyErr.Error()), cand)
			if pinSameModel {
				break
			}
			continue
		}
		target := cand.Target(apiKey)

		counts := router.Counts{}

		for {
			attemptStart := time.Now()
			attemptTotal++

			var callErr error
			var result *providers.ChatResult
			if req.needs.Stream {
				handle, streamErr := providers.StartChatStreamTimeout(r.Context(), target, req.raw, policy.AttemptTimeout)
				if streamErr == nil {
					attemptIndex++
					streamErrText := s.finishStream(w, r, req, cand, handle, requestID, endpoint, attemptIndex, started)
					if streamErrText == "" {
						s.recordAttempt(requestID, attemptIndex, cand, "success", http.StatusOK, "", "", "success", 0, time.Since(attemptStart))
					} else if r.Context().Err() != nil {
						s.recordAttempt(requestID, attemptIndex, cand, "error", 499, string(providers.ErrCanceled), streamErrText, "aborted", 0, time.Since(attemptStart))
					} else {
						s.recordAttempt(requestID, attemptIndex, cand, "error", http.StatusBadGateway, "stream", streamErrText, "stream_error", 0, time.Since(attemptStart))
					}
					return
				}
				callErr = streamErr
			} else {
				res, chatErr := providers.DoChatNonStreamTimeout(r.Context(), target, req.raw, policy.AttemptTimeout)
				if chatErr == nil {
					attemptIndex++
					s.recordAttempt(requestID, attemptIndex, cand, "success", res.HTTPStatus, "", "", "success", 0, time.Since(attemptStart))
					s.recordSuccess(req, cand, res.Usage, usage.CountResponseToolCalls(res.Body), requestID, endpoint, attemptIndex, time.Since(started), "")
					w.Header().Set("Content-Type", "application/json")
					w.Header().Set("X-KeyRoute-Request-Id", requestID)
					w.Header().Set("X-KeyRoute-Model", cand.Model.UpstreamModelID)
					w.WriteHeader(http.StatusOK)
					_, _ = w.Write(res.Body)
					return
				}
				callErr = chatErr
				result = res
			}
			_ = result
			decision := policy.NextFailureEx(callErr, counts)
			lastErr = callErr
			lastStatus = statusFromErr(callErr)
			attemptIndex++
			act := actionName(decision.Action)
			if decision.Action == router.ActionFallback && pinSameModel {
				act = "pinned_error"
			}
			if decision.AutoDisable {
				act = "auto_disable"
			}
			if decision.Action == router.ActionAbort {
				lastStatus = 499
			}
			s.recordAttempt(requestID, attemptIndex, cand, "error", lastStatus, errorKind(callErr), callErr.Error(), act, decision.Wait.Milliseconds(), time.Since(attemptStart))

			if decision.Action == router.ActionAbort {
				aborted = true
				break
			}
			if decision.Action == router.ActionFallback {
				if decision.AutoDisable {
					s.autoDisableModel(cand, callErr)
				} else {
					s.notifyForFailure(callErr, cand)
				}
				if pinSameModel {
					lastErr = fmt.Errorf("manual retry pinned to %s/%s: %w", cand.Provider.Name, cand.Model.UpstreamModelID, callErr)
					break
				}
				break
			}
			if decision.Action == router.ActionWaitNetwork {
				counts.TransientRetries++
				if err := s.waitForNetwork(r.Context(), requestID); err != nil {
					if r.Context().Err() != nil {
						lastErr = providers.NewCanceledError(err)
						lastStatus = 499
						aborted = true
					} else {
						lastErr = err
						lastStatus = http.StatusBadGateway
					}
					break
				}
				continue
			}
			// ActionRetrySameModel
			switch decision.Kind {
			case providers.ErrRateLimit:
				counts.RateLimitWaits++
			case providers.ErrQuota:
				counts.QuotaRetries++
			default:
				counts.TransientRetries++
			}
			if err := s.sleep(r.Context(), decision.Wait); err != nil {
				s.recordFailure(req, requestID, endpoint, attemptTotal, time.Since(started), 499, err)
				return
			}
		}
		if aborted {
			break
		}
		if pinSameModel {
			break
		}
	}

	// Every candidate failed (or the caller cancelled the request).
	if lastStatus == 0 {
		lastStatus = http.StatusBadGateway
	}
	s.recordFailure(req, requestID, endpoint, attemptTotal, time.Since(started), lastStatus, lastErr)
	if aborted || r.Context().Err() != nil {
		return
	}
	msg := "all candidates failed"
	if lastErr != nil {
		msg = "all candidates failed; last error: " + lastErr.Error()
	}
	writeOpenAIError(w, http.StatusBadGateway, "upstream_error", msg)
}

func actionName(a router.Action) string {
	switch a {
	case router.ActionRetrySameModel:
		return "retry_same"
	case router.ActionWaitNetwork:
		return "wait_network"
	case router.ActionAbort:
		return "aborted"
	default:
		return "fallback"
	}
}

// autoDisableModel disables a model that stayed quota-exhausted after the retry
// schedule, keeping its position, and records an alert.
func (s *Server) autoDisableModel(cand router.Candidate, err error) {
	if s.opts.Store == nil {
		return
	}
	msg := ""
	var ue *providers.UpstreamError
	if errors.As(err, &ue) {
		msg = ue.Message
	} else if err != nil {
		msg = err.Error()
	}
	_ = s.opts.Store.AutoDisableModel(cand.Model.ID, "quota: "+msg)
	s.logger.Printf("model auto-disabled (quota): %s / %s", cand.Provider.Name, cand.Model.UpstreamModelID)
	title := "Model auto-disabled: quota exhausted"
	body := fmt.Sprintf("%s / %s failed quota retries and was disabled without changing its position. You can check it later from Models.", cand.Provider.Name, cand.Model.UpstreamModelID)
	_ = s.opts.Store.InsertNotification(&store.Notification{
		Kind:       "auto_disable",
		Severity:   "error",
		Title:      title,
		Message:    body,
		ProviderID: cand.Provider.ID,
		ModelID:    cand.Model.ID,
	})
}

func errorKind(err error) string {
	var ue *providers.UpstreamError
	if errors.As(err, &ue) {
		return string(ue.Kind)
	}
	return "other"
}

func (s *Server) notifyForFailure(err error, cand router.Candidate) {
	var ue *providers.UpstreamError
	if !errors.As(err, &ue) {
		return
	}
	target := fmt.Sprintf("%s / %s", cand.Provider.Name, cand.Model.UpstreamModelID)
	switch ue.Kind {
	case providers.ErrQuota:
		s.emitNotification("quota", "error", "Insufficient quota",
			fmt.Sprintf("%s has no remaining credits/quota: %s", target, ue.Message), cand)
	case providers.ErrAuth:
		s.emitNotification("auth", "error", "Authentication failed",
			fmt.Sprintf("%s rejected the API key: %s", target, ue.Message), cand)
	case providers.ErrSlow:
		s.emitNotification("slow", "warning", "Slow or unresponsive model",
			fmt.Sprintf("%s did not respond within %s and was skipped", target, s.policy().AttemptTimeout.Round(time.Second)), cand)
	case providers.ErrRateLimit:
		s.emitNotification("rate_limit", "warning", "Rate limit reached",
			fmt.Sprintf("%s stayed rate-limited after retries: %s", target, ue.Message), cand)
	}
}

func (s *Server) sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	if s.opts.PolicySleep != nil {
		return s.opts.PolicySleep(ctx, d)
	}
	if p := s.policy(); p.Sleep != nil {
		return p.Sleep(ctx, d)
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// waitForNetwork blocks until the network monitor reports connectivity back.
func (s *Server) waitForNetwork(ctx context.Context, requestID string) error {
	if s.opts.Network == nil {
		// No monitor configured: behave like a short transient wait.
		return s.sleep(ctx, 5*time.Second)
	}
	s.logger.Printf("request %s: network unavailable, waiting for connectivity", requestID)
	s.emitNetworkNotification()
	if err := s.opts.Network.WaitOnline(ctx); err != nil {
		return err
	}
	s.logger.Printf("request %s: network restored, retrying same model", requestID)
	return nil
}

func (s *Server) emitNetworkNotification() {
	if s.opts.Store == nil {
		return
	}
	s.notifyMu.Lock()
	if s.notifyLast == nil {
		s.notifyLast = map[string]time.Time{}
	}
	if t, ok := s.notifyLast["network"]; ok && time.Since(t) < 5*time.Minute {
		s.notifyMu.Unlock()
		return
	}
	s.notifyLast["network"] = time.Now()
	s.notifyMu.Unlock()
	_ = s.opts.Store.InsertNotification(&store.Notification{
		Kind:     "network",
		Severity: "warning",
		Title:    "Internet connection lost",
		Message:  "Requests are waiting until connectivity is restored, then will retry the same model.",
	})
}

var _ = network.Monitor{}

func (s *Server) finishStream(
	w http.ResponseWriter,
	r *http.Request,
	req *chatRequest,
	cand router.Candidate,
	handle *providers.StreamHandle,
	requestID, endpoint string,
	attempts int,
	started time.Time,
) string {
	defer handle.Close()

	flusher, _ := w.(http.Flusher)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-KeyRoute-Request-Id", requestID)
	w.Header().Set("X-KeyRoute-Model", cand.Model.UpstreamModelID)
	w.WriteHeader(http.StatusOK)

	acc := &usage.StreamAccumulator{}
	writeFailed := false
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
			writeFailed = true
			break
		}
	}

	streamErr := ""
	if err := handle.Err(); err != nil {
		streamErr = err.Error()
	}
	if streamErr == "" && r.Context().Err() != nil {
		streamErr = r.Context().Err().Error()
	}
	if streamErr == "" && writeFailed {
		streamErr = "client disconnected"
	}
	if streamErr == "" && flusher != nil {
		_, _ = w.Write([]byte("data: [DONE]\n\n"))
		flusher.Flush()
	}

	u := acc.Finalize()
	s.recordSuccess(req, cand, u, acc.ToolCalls, requestID, endpoint, attempts, time.Since(started), streamErr)
	if streamErr != "" {
		s.logger.Printf("request %s: stream ended early: %s", requestID, streamErr)
	}
	return streamErr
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

func (s *Server) recordAttempt(requestID string, index int, cand router.Candidate, status string, httpStatus int, errKind, errMsg, action string, waitMS int64, dur time.Duration) {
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
		Action:       action,
		ErrorKind:    errKind,
		WaitMS:       waitMS,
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
	streamErr string,
) {
	if s.opts.Store == nil {
		return
	}
	cost := usage.Cost(cand.Model, u)
	savings := usage.CacheSavings(cand.Model, u)
	status := "success"
	if streamErr != "" {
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
		APIKeyID:          req.apiKeyID,
		APIKeyName:        req.apiKeyName,
		DurationMS:        dur.Milliseconds(),
	}
	if streamErr != "" {
		ev.ErrorCode = "stream_interrupted"
		ev.ErrorMessage = streamErr
		ev.Aborted = true
		ev.StreamError = streamErr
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
		APIKeyID:          req.apiKeyID,
		APIKeyName:        req.apiKeyName,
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
