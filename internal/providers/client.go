package providers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// ErrorKind classifies upstream failures for routing decisions and logging.
type ErrorKind string

const (
	ErrNetwork    ErrorKind = "network"
	ErrCanceled   ErrorKind = "canceled"
	ErrAuth       ErrorKind = "auth"
	ErrQuota      ErrorKind = "quota"
	ErrRateLimit  ErrorKind = "rate_limit"
	ErrServer     ErrorKind = "server"
	ErrBadRequest ErrorKind = "bad_request"
	ErrNotFound   ErrorKind = "not_found"
	ErrInvalid    ErrorKind = "invalid_response"
	ErrSlow       ErrorKind = "slow"
)

// UpstreamError carries a classified provider failure.
type UpstreamError struct {
	Kind       ErrorKind
	HTTPStatus int
	Message    string
	// RetryAfter is the wait hint parsed from Retry-After or rate-limit reset
	// headers, if the provider supplied one. Zero means unknown.
	RetryAfter time.Duration
}

func (e *UpstreamError) Error() string {
	if e.HTTPStatus > 0 {
		return fmt.Sprintf("%s (HTTP %d): %s", e.Kind, e.HTTPStatus, e.Message)
	}
	return fmt.Sprintf("%s: %s", e.Kind, e.Message)
}

// ClassifyStatus maps an HTTP status to an ErrorKind.
func ClassifyStatus(status int) ErrorKind {
	switch {
	case status == 401 || status == 403:
		return ErrAuth
	case status == 402:
		return ErrQuota
	case status == 404:
		return ErrNotFound
	case status == 429:
		return ErrRateLimit
	case status >= 500:
		return ErrServer
	case status >= 400:
		return ErrBadRequest
	default:
		return ErrServer
	}
}

// ClassifyFailure refines the error kind using status code, response body and
// response headers so the router can distinguish quota/billing blocks from
// retryable rate limits and pull provider retry hints.
func ClassifyFailure(status int, headers http.Header, body []byte) *UpstreamError {
	kind := ClassifyStatus(status)
	msg := errorMessageFromBody(body)
	lowered := strings.ToLower(msg)
	if status == 429 {
		// Quota/billing exhaustion is not transient: waiting will not help.
		if containsAny(lowered, "insufficient_quota", "insufficient quota", "quota exceeded", "billing_hard_limit", "billing hard limit", "out of credits", "insufficient balance", "payment required", "exceeded your current quota") {
			kind = ErrQuota
		}
	}
	return &UpstreamError{
		Kind:       kind,
		HTTPStatus: status,
		Message:    msg,
		RetryAfter: retryAfterFromHeaders(headers),
	}
}

func containsAny(s string, subs ...string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// retryAfterFromHeaders reads standard and vendor rate-limit reset hints.
func retryAfterFromHeaders(h http.Header) time.Duration {
	if h == nil {
		return 0
	}
	if v := strings.TrimSpace(h.Get("Retry-After")); v != "" {
		if secs, err := strconv.Atoi(v); err == nil && secs >= 0 {
			return time.Duration(secs) * time.Second
		}
		if t, err := http.ParseTime(v); err == nil {
			if d := time.Until(t); d > 0 {
				return d
			}
		}
	}
	// Seconds-scale reset headers.
	for _, key := range []string{
		"x-ratelimit-reset-requests", "x-ratelimit-reset-tokens",
		"anthropic-ratelimit-requests-reset", "anthropic-ratelimit-tokens-reset",
	} {
		if v := strings.TrimSpace(h.Get(key)); v != "" {
			if d, err := parseResetDuration(v); err == nil && d > 0 {
				return d
			}
		}
	}
	// Unix-timestamp reset headers (common OpenAI style, seconds since epoch).
	for _, key := range []string{"x-ratelimit-reset-requests", "x-ratelimit-reset-tokens", "ratelimit-reset"} {
		if v := strings.TrimSpace(h.Get(key)); v != "" {
			if ts, err := strconv.ParseFloat(v, 64); err == nil {
				if ts > 1_000_000_000 {
					if d := time.Until(time.Unix(int64(ts), 0)); d > 0 {
						return d
					}
				}
			}
		}
	}
	return 0
}

// parseResetDuration parses Go-style duration text like "1s", "6m0s", "250ms".
func parseResetDuration(v string) (time.Duration, error) {
	if d, err := time.ParseDuration(v); err == nil {
		return d, nil
	}
	if secs, err := strconv.ParseFloat(v, 64); err == nil {
		return time.Duration(secs * float64(time.Second)), nil
	}
	return 0, errors.New("unrecognised reset duration")
}

// Retryable reports whether the router should try the next candidate model for
// this error kind. Classified retry policy lives in the router; every kind can
// still fall back to the next candidate eventually.
func (e *UpstreamError) Retryable() bool { return true }

// Usage holds normalized token usage from an upstream response.
type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	CacheReadTokens  int `json:"cache_read_tokens"`
	CacheWriteTokens int `json:"cache_write_tokens"`
	ReasoningTokens  int `json:"reasoning_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// ChatTarget is everything needed to send a request to one upstream model.
type ChatTarget struct {
	Protocol   string
	BaseURL    string
	APIKey     string
	UpstreamID string
}

// NewSlowError builds a classified slow-model error for a call that produced
// no response within the per-attempt time budget.
func NewSlowError(timeout time.Duration) *UpstreamError {
	return &UpstreamError{
		Kind:    ErrSlow,
		Message: fmt.Sprintf("no response within %s", timeout.Round(time.Second)),
	}
}

// isTimeoutErr reports whether an HTTP client error was caused by a timeout.
func isTimeoutErr(err error) bool {
	if err == nil {
		return false
	}
	var ne interface{ Timeout() bool }
	if errors.As(err, &ne) && ne.Timeout() {
		return true
	}
	return errors.Is(err, context.DeadlineExceeded)
}

// NewCanceledError classifies a request cancelled by the caller (client
// disconnect, shutdown, or caller-imposed deadline). Cancellation is not an
// upstream failure and must not trigger retries, fallback or alerts.
func NewCanceledError(err error) *UpstreamError {
	msg := "request canceled"
	if err != nil {
		msg = err.Error()
	}
	return &UpstreamError{Kind: ErrCanceled, Message: msg}
}

// wrapTransportError classifies a transport error. Caller cancellation is
// reported as ErrCanceled; expiry of the local per-attempt budget as ErrSlow;
// everything else is a network failure.
func wrapTransportError(parent, attempt context.Context, err error, timeout time.Duration) error {
	if parent != nil && parent.Err() != nil {
		return NewCanceledError(parent.Err())
	}
	if errors.Is(err, context.Canceled) {
		return NewCanceledError(err)
	}
	if attempt != nil && errors.Is(attempt.Err(), context.DeadlineExceeded) {
		return NewSlowError(timeout)
	}
	if err != nil && (errors.Is(err, context.DeadlineExceeded) || isTimeoutErr(err)) {
		return NewSlowError(timeout)
	}
	msg := "transport error"
	if err != nil {
		msg = err.Error()
	}
	return &UpstreamError{Kind: ErrNetwork, Message: msg}
}

// ChatResult is a non-streaming upstream response in OpenAI format.
type ChatResult struct {
	Body       []byte
	Usage      Usage
	HTTPStatus int
}

type chatMessage struct {
	Role       string          `json:"role"`
	Content    json.RawMessage `json:"content,omitempty"`
	ToolCallID string          `json:"tool_call_id,omitempty"`
	ToolCalls  json.RawMessage `json:"tool_calls,omitempty"`
	Name       string          `json:"name,omitempty"`
}

func parseMessages(raw json.RawMessage) ([]chatMessage, error) {
	var msgs []chatMessage
	if len(raw) == 0 {
		return nil, nil
	}
	if err := json.Unmarshal(raw, &msgs); err != nil {
		return nil, fmt.Errorf("invalid messages: %w", err)
	}
	return msgs, nil
}

// ContentToText extracts plain text from an OpenAI message content field,
// which may be a string or an array of content parts.
func ContentToText(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(raw, &parts); err == nil {
		var b strings.Builder
		for _, p := range parts {
			if p.Type == "text" || p.Type == "input_text" || p.Text != "" {
				if p.Text != "" {
					if b.Len() > 0 {
						b.WriteString("\n")
					}
					b.WriteString(p.Text)
				}
			}
		}
		return b.String()
	}
	return ""
}

// ContentHasImage reports whether an OpenAI content field contains an image.
func ContentHasImage(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var parts []map[string]any
	if err := json.Unmarshal(raw, &parts); err != nil {
		return false
	}
	for _, p := range parts {
		if t, _ := p["type"].(string); t == "image_url" || t == "image" || t == "input_image" {
			return true
		}
		if _, ok := p["image_url"]; ok {
			return true
		}
	}
	return false
}

// DefaultAttemptTimeout bounds a single upstream attempt before it is
// classified as a slow-model failure.
const DefaultAttemptTimeout = 5 * time.Minute

// DoChatNonStream sends a non-streaming chat completion to one upstream,
// bounding the whole attempt by DefaultAttemptTimeout.
func DoChatNonStream(ctx context.Context, target ChatTarget, body map[string]any) (*ChatResult, error) {
	return DoChatNonStreamTimeout(ctx, target, body, DefaultAttemptTimeout)
}

// DoChatNonStreamTimeout is DoChatNonStream with an explicit per-attempt bound.
func DoChatNonStreamTimeout(ctx context.Context, target ChatTarget, body map[string]any, timeout time.Duration) (*ChatResult, error) {
	if timeout <= 0 {
		timeout = DefaultAttemptTimeout
	}
	attemptCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	protocol := normalizeProtocol(target.Protocol)
	if protocol == ProtocolAnthropic {
		return doAnthropicChat(attemptCtx, ctx, target, body, timeout)
	}
	return doOpenAIChat(attemptCtx, ctx, target, body, timeout)
}

func doOpenAIChat(ctx, parent context.Context, target ChatTarget, body map[string]any, timeout time.Duration) (*ChatResult, error) {
	forward := shallowCopy(body)
	forward["model"] = target.UpstreamID
	delete(forward, "stream")
	forward["stream"] = false

	payload, err := json.Marshal(forward)
	if err != nil {
		return nil, &UpstreamError{Kind: ErrBadRequest, Message: err.Error()}
	}

	url := EndpointURL(target.BaseURL, "chat/completions")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, &UpstreamError{Kind: ErrNetwork, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if target.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+target.APIKey)
	}

	resp, err := upstreamHTTPClient.Do(req)
	if err != nil {
		return nil, wrapTransportError(parent, ctx, err, timeout)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, wrapTransportError(parent, ctx, err, timeout)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ClassifyFailure(resp.StatusCode, resp.Header, respBody)
	}
	usage, err := parseOpenAIUsage(respBody)
	if err != nil {
		return nil, &UpstreamError{Kind: ErrInvalid, HTTPStatus: resp.StatusCode, Message: err.Error()}
	}
	if !looksLikeOpenAIChat(respBody) {
		return nil, &UpstreamError{Kind: ErrInvalid, HTTPStatus: resp.StatusCode, Message: "response is not a chat completion: " + truncate(string(respBody), 160)}
	}
	return &ChatResult{Body: respBody, Usage: usage, HTTPStatus: resp.StatusCode}, nil
}

// ExtractResponseText returns the assistant text from an OpenAI chat
// completion body, or an empty string if none is present.
func ExtractResponseText(body []byte) string {
	var probe struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := json.Unmarshal(body, &probe); err != nil || len(probe.Choices) == 0 {
		return ""
	}
	return strings.TrimSpace(ContentToText(probe.Choices[0].Message.Content))
}

func looksLikeOpenAIChat(body []byte) bool {
	var probe struct {
		Choices []json.RawMessage `json:"choices"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	return len(probe.Choices) > 0
}

func parseOpenAIUsage(body []byte) (Usage, error) {
	var probe struct {
		Usage *struct {
			PromptTokens        int `json:"prompt_tokens"`
			CompletionTokens    int `json:"completion_tokens"`
			TotalTokens         int `json:"total_tokens"`
			PromptTokensDetails *struct {
				CachedTokens int `json:"cached_tokens"`
			} `json:"prompt_tokens_details"`
			CompletionTokensDetails *struct {
				ReasoningTokens int `json:"reasoning_tokens"`
			} `json:"completion_tokens_details"`
			PromptCacheHitTokens  int `json:"prompt_cache_hit_tokens"`
			PromptCacheMissTokens int `json:"prompt_cache_miss_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return Usage{}, nil
	}
	var u Usage
	if probe.Usage != nil {
		u.PromptTokens = probe.Usage.PromptTokens
		u.CompletionTokens = probe.Usage.CompletionTokens
		u.TotalTokens = probe.Usage.TotalTokens
		if probe.Usage.PromptTokensDetails != nil {
			u.CacheReadTokens = probe.Usage.PromptTokensDetails.CachedTokens
		}
		if probe.Usage.CompletionTokensDetails != nil {
			u.ReasoningTokens = probe.Usage.CompletionTokensDetails.ReasoningTokens
		}
		if probe.Usage.PromptCacheHitTokens > 0 {
			u.CacheReadTokens = probe.Usage.PromptCacheHitTokens
		}
		u.CacheWriteTokens = probe.Usage.PromptCacheMissTokens
	}
	if u.TotalTokens == 0 {
		u.TotalTokens = u.PromptTokens + u.CompletionTokens
	}
	return u, nil
}

func errorMessageFromBody(body []byte) string {
	var probe struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal(body, &probe); err == nil && probe.Error != nil {
		switch v := probe.Error.(type) {
		case string:
			return v
		case map[string]any:
			if msg, ok := v["message"].(string); ok && msg != "" {
				return msg
			}
		}
	}
	return truncate(string(body), 400)
}

func shallowCopy(m map[string]any) map[string]any {
	out := make(map[string]any, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

// ---------------------------------------------------------------------------
// Anthropic-compatible adapter
// ---------------------------------------------------------------------------

func doAnthropicChat(ctx, parent context.Context, target ChatTarget, body map[string]any, timeout time.Duration) (*ChatResult, error) {
	payload, err := convertOpenAIToAnthropicRequest(target.UpstreamID, body)
	if err != nil {
		return nil, err
	}
	url := EndpointURL(target.BaseURL, "messages")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, &UpstreamError{Kind: ErrNetwork, Message: err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("anthropic-version", "2023-06-01")
	if target.APIKey != "" {
		req.Header.Set("x-api-key", target.APIKey)
	}

	resp, err := upstreamHTTPClient.Do(req)
	if err != nil {
		return nil, wrapTransportError(parent, ctx, err, timeout)
	}
	defer resp.Body.Close()
	respBody, err := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if err != nil {
		return nil, wrapTransportError(parent, ctx, err, timeout)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, ClassifyFailure(resp.StatusCode, resp.Header, respBody)
	}
	converted, usage, err := convertAnthropicResponseToOpenAI(respBody, target.UpstreamID)
	if err != nil {
		return nil, &UpstreamError{Kind: ErrInvalid, HTTPStatus: resp.StatusCode, Message: err.Error()}
	}
	return &ChatResult{Body: converted, Usage: usage, HTTPStatus: resp.StatusCode}, nil
}

func convertOpenAIToAnthropicRequest(model string, body map[string]any) ([]byte, error) {
	var systemParts []string
	type antMessage struct {
		Role    string `json:"role"`
		Content any    `json:"content"`
	}
	var messages []antMessage
	var antTools []map[string]any
	var toolChoice any

	rawMsgs, _ := body["messages"].([]any)
	for _, rm := range rawMsgs {
		m, ok := rm.(map[string]any)
		if !ok {
			continue
		}
		role, _ := m["role"].(string)
		rawContent, _ := m["content"]
		switch role {
		case "system", "developer":
			if txt := ContentToText(mustJSON(rawContent)); txt != "" {
				systemParts = append(systemParts, txt)
			}
		case "tool":
			content := ContentToText(mustJSON(rawContent))
			toolCallID, _ := m["tool_call_id"].(string)
			messages = append(messages, antMessage{Role: "user", Content: []map[string]any{{
				"type": "tool_result", "tool_use_id": toolCallID, "content": content,
			}}})
		case "assistant":
			blocks := convertAssistantContentToAnthropic(rawContent, m["tool_calls"])
			if len(blocks) == 0 {
				continue
			}
			messages = append(messages, antMessage{Role: "assistant", Content: blocks})
		default: // user
			blocks := convertUserContentToAnthropic(rawContent)
			if len(blocks) == 0 {
				continue
			}
			messages = append(messages, antMessage{Role: "user", Content: blocks})
		}
	}

	if toolsRaw, ok := body["tools"].([]any); ok {
		for _, rt := range toolsRaw {
			tm, ok := rt.(map[string]any)
			if !ok {
				continue
			}
			fn, _ := tm["function"].(map[string]any)
			if fn == nil {
				continue
			}
			name, _ := fn["name"].(string)
			desc, _ := fn["description"].(string)
			params := fn["parameters"]
			if params == nil {
				params = map[string]any{"type": "object", "properties": map[string]any{}}
			}
			antTools = append(antTools, map[string]any{
				"name": name, "description": desc, "input_schema": params,
			})
		}
	}
	if tc, ok := body["tool_choice"]; ok {
		switch v := tc.(type) {
		case string:
			switch v {
			case "auto":
				toolChoice = map[string]any{"type": "auto"}
			case "required":
				toolChoice = map[string]any{"type": "any"}
			}
		case map[string]any:
			if fn, ok := v["function"].(map[string]any); ok {
				if name, _ := fn["name"].(string); name != "" {
					toolChoice = map[string]any{"type": "tool", "name": name}
				}
			}
		}
	}

	maxTokens := 4096
	if v, ok := body["max_tokens"].(float64); ok && v > 0 {
		maxTokens = int(v)
	} else if v, ok := body["max_completion_tokens"].(float64); ok && v > 0 {
		maxTokens = int(v)
	}

	req := map[string]any{
		"model":      model,
		"max_tokens": maxTokens,
		"messages":   messages,
		"stream":     false,
	}
	if len(systemParts) > 0 {
		req["system"] = strings.Join(systemParts, "\n\n")
	}
	if len(antTools) > 0 {
		req["tools"] = antTools
	}
	if toolChoice != nil {
		req["tool_choice"] = toolChoice
	}
	if temp, ok := body["temperature"].(float64); ok {
		req["temperature"] = temp
	}
	if topP, ok := body["top_p"].(float64); ok {
		req["top_p"] = topP
	}
	if stop, ok := body["stop"]; ok {
		if s, ok := stop.(string); ok && s != "" {
			req["stop_sequences"] = []string{s}
		} else if arr, ok := stop.([]any); ok && len(arr) > 0 {
			req["stop_sequences"] = arr
		}
	}
	return json.Marshal(req)
}

func mustJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

func convertUserContentToAnthropic(raw any) []map[string]any {
	if s, ok := raw.(string); ok {
		if s == "" {
			return nil
		}
		return []map[string]any{{"type": "text", "text": s}}
	}
	arr, ok := raw.([]any)
	if !ok {
		return nil
	}
	var blocks []map[string]any
	for _, item := range arr {
		part, ok := item.(map[string]any)
		if !ok {
			continue
		}
		ptype, _ := part["type"].(string)
		switch ptype {
		case "text", "input_text":
			if txt, _ := part["text"].(string); txt != "" {
				blocks = append(blocks, map[string]any{"type": "text", "text": txt})
			}
		case "image_url", "image", "input_image":
			imgURL := ""
			switch v := part["image_url"].(type) {
			case string:
				imgURL = v
			case map[string]any:
				imgURL, _ = v["url"].(string)
			}
			if imgURL == "" {
				if u, _ := part["image_url"].(string); u != "" {
					imgURL = u
				}
			}
			if imgURL != "" {
				blocks = append(blocks, anthropicImageBlock(imgURL))
			}
		}
	}
	return blocks
}

func anthropicImageBlock(url string) map[string]any {
	if strings.HasPrefix(url, "data:") {
		// data:<media-type>;base64,<data>
		rest := strings.TrimPrefix(url, "data:")
		parts := strings.SplitN(rest, ",", 2)
		mediaType := "image/png"
		if len(parts) > 0 {
			mediaType = strings.SplitN(parts[0], ";", 2)[0]
		}
		data := ""
		if len(parts) == 2 {
			data = parts[1]
		}
		return map[string]any{
			"type": "image",
			"source": map[string]any{
				"type": "base64", "media_type": mediaType, "data": data,
			},
		}
	}
	return map[string]any{
		"type":   "image",
		"source": map[string]any{"type": "url", "url": url},
	}
}

func convertAssistantContentToAnthropic(raw any, toolCalls any) []map[string]any {
	var blocks []map[string]any
	if txt := ContentToText(mustJSON(raw)); txt != "" {
		blocks = append(blocks, map[string]any{"type": "text", "text": txt})
	}
	if arr, ok := toolCalls.([]any); ok {
		for _, tc := range arr {
			tcm, ok := tc.(map[string]any)
			if !ok {
				continue
			}
			id, _ := tcm["id"].(string)
			fn, _ := tcm["function"].(map[string]any)
			if fn == nil {
				continue
			}
			name, _ := fn["name"].(string)
			argsRaw, _ := fn["arguments"].(string)
			var input any = map[string]any{}
			if argsRaw != "" {
				_ = json.Unmarshal([]byte(argsRaw), &input)
			}
			blocks = append(blocks, map[string]any{
				"type": "tool_use", "id": id, "name": name, "input": input,
			})
		}
	}
	return blocks
}

func convertAnthropicResponseToOpenAI(body []byte, model string) ([]byte, Usage, error) {
	var resp struct {
		ID      string `json:"id"`
		Content []struct {
			Type  string          `json:"type"`
			Text  string          `json:"text"`
			ID    string          `json:"id"`
			Name  string          `json:"name"`
			Input json.RawMessage `json:"input"`
		} `json:"content"`
		StopReason string `json:"stop_reason"`
		Usage      struct {
			InputTokens              int `json:"input_tokens"`
			OutputTokens             int `json:"output_tokens"`
			CacheReadInputTokens     int `json:"cache_read_input_tokens"`
			CacheCreationInputTokens int `json:"cache_creation_input_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
			Type    string `json:"type"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, Usage{}, fmt.Errorf("invalid anthropic response: %w", err)
	}
	if resp.Error != nil && resp.Error.Message != "" {
		return nil, Usage{}, errors.New(resp.Error.Message)
	}

	var text strings.Builder
	var toolCalls []map[string]any
	for _, c := range resp.Content {
		switch c.Type {
		case "text":
			text.WriteString(c.Text)
		case "tool_use":
			toolCalls = append(toolCalls, map[string]any{
				"id":   c.ID,
				"type": "function",
				"function": map[string]any{
					"name":      c.Name,
					"arguments": string(c.Input),
				},
			})
		}
	}

	finish := "stop"
	switch resp.StopReason {
	case "max_tokens":
		finish = "length"
	case "tool_use":
		finish = "tool_calls"
	}
	message := map[string]any{"role": "assistant", "content": text.String()}
	if len(toolCalls) > 0 {
		message["tool_calls"] = toolCalls
	}
	usage := Usage{
		PromptTokens:     resp.Usage.InputTokens,
		CompletionTokens: resp.Usage.OutputTokens,
		CacheReadTokens:  resp.Usage.CacheReadInputTokens,
		CacheWriteTokens: resp.Usage.CacheCreationInputTokens,
	}
	usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens

	out := map[string]any{
		"id":      resp.ID,
		"object":  "chat.completion",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       message,
			"finish_reason": finish,
		}},
		"usage": map[string]any{
			"prompt_tokens":     usage.PromptTokens,
			"completion_tokens": usage.CompletionTokens,
			"total_tokens":      usage.TotalTokens,
			"prompt_tokens_details": map[string]any{
				"cached_tokens": usage.CacheReadTokens,
			},
		},
	}
	b, err := json.Marshal(out)
	return b, usage, err
}

// upstreamHTTPClient is shared by discovery and non-streaming proxy calls.
// Timeouts are enforced per attempt via context so slow responses classify as
// slow-model failures rather than generic network errors.
var upstreamHTTPClient = &http.Client{Timeout: 0}
