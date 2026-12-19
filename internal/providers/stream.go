package providers

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"
)

// StreamHandle is an open upstream stream. The caller reads Events until it is
// closed and must call Close when finished. Err reports any terminal error
// observed while producing the stream.
type StreamHandle struct {
	Events <-chan []byte
	done   <-chan struct{}
	cancel context.CancelFunc
	errMu  sync.Mutex
	err    error
}

func (h *StreamHandle) setErr(err error) {
	if err == nil {
		return
	}
	h.errMu.Lock()
	if h.err == nil {
		h.err = err
	}
	h.errMu.Unlock()
}

// Err returns the terminal stream error, if any. It is safe to call after the
// Events channel has closed.
func (h *StreamHandle) Err() error {
	h.errMu.Lock()
	defer h.errMu.Unlock()
	return h.err
}

// Close cancels the upstream request and waits for the pump to finish.
func (h *StreamHandle) Close() {
	if h == nil {
		return
	}
	if h.cancel != nil {
		h.cancel()
	}
	<-h.done
}

// StartChatStream opens a streaming chat completion against one upstream.
// It returns an error only if the upstream fails before the first event is
// ready to forward, which lets the router fall back cleanly. A slow upstream
// that produces no first event within DefaultAttemptTimeout is reported as a
// slow-model error.
func StartChatStream(ctx context.Context, target ChatTarget, body map[string]any) (*StreamHandle, error) {
	return StartChatStreamTimeout(ctx, target, body, DefaultAttemptTimeout)
}

// StartChatStreamTimeout is StartChatStream with an explicit time-to-first-
// event bound. Once the first event arrives, generation may continue for as
// long as the client keeps the connection open.
func StartChatStreamTimeout(parent context.Context, target ChatTarget, body map[string]any, timeout time.Duration) (*StreamHandle, error) {
	if timeout <= 0 {
		timeout = DefaultAttemptTimeout
	}
	reqCtx, cancel := context.WithCancel(parent)
	protocol := normalizeProtocol(target.Protocol)
	var handle *StreamHandle
	var err error
	if protocol == ProtocolAnthropic {
		handle, err = startStream(reqCtx, parent, target, body, timeout, cancel, buildAnthropicStreamRequest, convertAnthropicStreamEvent)
	} else {
		handle, err = startStream(reqCtx, parent, target, body, timeout, cancel, buildOpenAIStreamRequest, openAIStreamEvent)
	}
	if err != nil {
		cancel()
		return nil, err
	}
	handle.cancel = cancel
	return handle, nil
}

func buildOpenAIStreamRequest(target ChatTarget, body map[string]any) (string, map[string]string, []byte, error) {
	forward := shallowCopy(body)
	forward["model"] = target.UpstreamID
	forward["stream"] = true
	if _, ok := forward["stream_options"]; !ok {
		forward["stream_options"] = map[string]any{"include_usage": true}
	}
	payload, err := json.Marshal(forward)
	if err != nil {
		return "", nil, nil, &UpstreamError{Kind: ErrBadRequest, Message: err.Error()}
	}
	headers := map[string]string{
		"Content-Type": "application/json",
		"Accept":       "text/event-stream",
	}
	if target.APIKey != "" {
		headers["Authorization"] = "Bearer " + target.APIKey
	}
	return EndpointURL(target.BaseURL, "chat/completions"), headers, payload, nil
}

func buildAnthropicStreamRequest(target ChatTarget, body map[string]any) (string, map[string]string, []byte, error) {
	payload, err := convertOpenAIToAnthropicRequest(target.UpstreamID, body)
	if err != nil {
		return "", nil, nil, err
	}
	var reqMap map[string]any
	if err := json.Unmarshal(payload, &reqMap); err != nil {
		return "", nil, nil, &UpstreamError{Kind: ErrBadRequest, Message: err.Error()}
	}
	reqMap["stream"] = true
	payload, _ = json.Marshal(reqMap)
	headers := map[string]string{
		"Content-Type":      "application/json",
		"Accept":            "text/event-stream",
		"anthropic-version": "2023-06-01",
	}
	if target.APIKey != "" {
		headers["x-api-key"] = target.APIKey
	}
	return EndpointURL(target.BaseURL, "messages"), headers, payload, nil
}

func openAIStreamEvent(data string, _ string) ([]byte, error) {
	// The OpenAI format is already the local wire format.
	return []byte(data), nil
}

type streamConverter func(data, model string) ([]byte, error)

func startStream(
	reqCtx, parent context.Context,
	target ChatTarget,
	body map[string]any,
	timeout time.Duration,
	cancel context.CancelFunc,
	build func(ChatTarget, map[string]any) (string, map[string]string, []byte, error),
	convert func(data, model string) ([]byte, error),
) (*StreamHandle, error) {
	url, headers, payload, err := build(target, body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return nil, &UpstreamError{Kind: ErrNetwork, Message: err.Error()}
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := streamHTTPClient.Do(req)
	if err != nil {
		return nil, wrapTransportError(parent, reqCtx, err, timeout)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		defer resp.Body.Close()
		errBody, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		return nil, ClassifyFailure(resp.StatusCode, resp.Header, errBody)
	}

	events := make(chan []byte, 64)
	upstreamDone := make(chan struct{})
	handle := &StreamHandle{done: upstreamDone}

	go func() {
		defer close(upstreamDone)
		defer close(events)
		defer resp.Body.Close()
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 8*1024*1024)
		emitted := false
		failed := false
		send := func(evt []byte) bool {
			select {
			case events <- evt:
				return true
			case <-reqCtx.Done():
				return false
			}
		}
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if !strings.HasPrefix(line, "data:") {
				continue
			}
			data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
			if data == "" {
				continue
			}
			if data == "[DONE]" {
				break
			}
			evt, err := convert(data, target.UpstreamID)
			if err != nil || evt == nil {
				continue
			}
			if !emitted && isStreamErrorPayload(evt) {
				// First event is already an upstream error: surface it as a
				// pre-first-byte failure so the router can fall back.
				failed = true
				break
			}
			emitted = true
			if !send(evt) {
				failed = true
				break
			}
		}
		if err := scanner.Err(); err != nil {
			if parent.Err() != nil {
				handle.setErr(NewCanceledError(parent.Err()))
			} else if !errors.Is(err, context.Canceled) {
				handle.setErr(&UpstreamError{Kind: ErrNetwork, Message: err.Error()})
			}
			return
		}
		_ = failed
	}()

	// Peek the first event so failures before any output can trigger fallback.
	// A timer enforces the slow-model bound until the first event arrives.
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	var first []byte
	select {
	case ev, ok := <-events:
		if !ok {
			<-upstreamDone
			if parent.Err() != nil {
				return nil, NewCanceledError(parent.Err())
			}
			return nil, &UpstreamError{Kind: ErrInvalid, Message: "upstream returned an empty stream"}
		}
		first = ev
	case <-timer.C:
		// Per-attempt time budget expired before any content: slow model.
		return nil, NewSlowError(timeout)
	case <-parent.Done():
		return nil, NewCanceledError(parent.Err())
	}

	out := make(chan []byte, 64)
	handle.Events = out

	go func() {
		defer close(out)
		select {
		case out <- first:
		case <-parent.Done():
			handle.setErr(NewCanceledError(parent.Err()))
			return
		}
		for ev := range events {
			select {
			case out <- ev:
			case <-parent.Done():
				handle.setErr(NewCanceledError(parent.Err()))
				return
			}
		}
	}()

	return handle, nil
}

func isStreamErrorPayload(data []byte) bool {
	var probe struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal(data, &probe); err != nil {
		return false
	}
	return probe.Error != nil
}

// convertAnthropicStreamEvent converts one Anthropic SSE payload into an
// OpenAI-compatible chat.completion.chunk payload. Returns nil for events that
// do not map to content (e.g. ping).
func convertAnthropicStreamEvent(data, model string) ([]byte, error) {
	var evt struct {
		Type         string `json:"type"`
		Index        int    `json:"index"`
		ContentBlock *struct {
			Type string `json:"type"`
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"content_block"`
		Delta *struct {
			Type        string `json:"type"`
			Text        string `json:"text"`
			PartialJSON string `json:"partial_json"`
			StopReason  string `json:"stop_reason"`
		} `json:"delta"`
		Usage *struct {
			InputTokens          int `json:"input_tokens"`
			OutputTokens         int `json:"output_tokens"`
			CacheReadInputTokens int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	}
	if err := json.Unmarshal([]byte(data), &evt); err != nil {
		return nil, err
	}
	chunk := map[string]any{
		"id":      "chatcmpl",
		"object":  "chat.completion.chunk",
		"created": time.Now().Unix(),
		"model":   model,
		"choices": []map[string]any{},
	}
	switch evt.Type {
	case "content_block_start":
		if evt.ContentBlock != nil && evt.ContentBlock.Type == "tool_use" {
			chunk["choices"] = []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"tool_calls": []map[string]any{{
						"index": evt.Index,
						"id":    evt.ContentBlock.ID,
						"type":  "function",
						"function": map[string]any{
							"name":      evt.ContentBlock.Name,
							"arguments": "",
						},
					}},
				},
				"finish_reason": nil,
			}}
		} else {
			return nil, nil
		}
	case "content_block_delta":
		if evt.Delta == nil {
			return nil, nil
		}
		switch evt.Delta.Type {
		case "text_delta":
			chunk["choices"] = []map[string]any{{
				"index":         0,
				"delta":         map[string]any{"content": evt.Delta.Text},
				"finish_reason": nil,
			}}
		case "input_json_delta":
			chunk["choices"] = []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"tool_calls": []map[string]any{{
						"index":    evt.Index,
						"function": map[string]any{"arguments": evt.Delta.PartialJSON},
					}},
				},
				"finish_reason": nil,
			}}
		default:
			return nil, nil
		}
	case "message_delta":
		finish := "stop"
		if evt.Delta != nil && evt.Delta.StopReason != "" {
			switch evt.Delta.StopReason {
			case "max_tokens":
				finish = "length"
			case "tool_use":
				finish = "tool_calls"
			}
		}
		chunk["choices"] = []map[string]any{{
			"index":         0,
			"delta":         map[string]any{},
			"finish_reason": finish,
		}}
		if evt.Usage != nil {
			chunk["usage"] = map[string]any{
				"prompt_tokens":     evt.Usage.InputTokens,
				"completion_tokens": evt.Usage.OutputTokens,
				"total_tokens":      evt.Usage.InputTokens + evt.Usage.OutputTokens,
				"prompt_tokens_details": map[string]any{
					"cached_tokens": evt.Usage.CacheReadInputTokens,
				},
			}
		}
	case "message_start":
		if evt.Usage != nil {
			chunk["usage"] = map[string]any{
				"prompt_tokens":     evt.Usage.InputTokens,
				"completion_tokens": evt.Usage.OutputTokens,
				"total_tokens":      evt.Usage.InputTokens + evt.Usage.OutputTokens,
			}
		} else {
			return nil, nil
		}
	case "error":
		// Surface Anthropic stream errors through the same probe path.
		return []byte(fmt.Sprintf(`{"error":%s}`, data)), nil
	default:
		return nil, nil
	}
	return json.Marshal(chunk)
}

var streamHTTPClient = &http.Client{
	Timeout: 0,
	Transport: &http.Transport{
		ResponseHeaderTimeout: 5 * time.Minute,
		Proxy:                 http.ProxyFromEnvironment,
	},
}
