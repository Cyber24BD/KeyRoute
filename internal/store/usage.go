package store

import (
	"database/sql"
	"strings"
	"time"
)

// UsageEvent is one proxied request record.
type UsageEvent struct {
	ID                int64   `json:"id"`
	RequestID         string  `json:"requestId"`
	ProviderID        int64   `json:"providerId"`
	ProviderName      string  `json:"providerName"`
	ModelID           int64   `json:"modelId"`
	ModelName         string  `json:"modelName"`
	RequestedModel    string  `json:"requestedModel"`
	Endpoint          string  `json:"endpoint"`
	Stream            bool    `json:"stream"`
	PromptTokens      int     `json:"promptTokens"`
	CompletionTokens  int     `json:"completionTokens"`
	CacheReadTokens   int     `json:"cacheReadTokens"`
	CacheWriteTokens  int     `json:"cacheWriteTokens"`
	ReasoningTokens   int     `json:"reasoningTokens"`
	TotalTokens       int     `json:"totalTokens"`
	UserMessages      int     `json:"userMessages"`
	AssistantMessages int     `json:"assistantMessages"`
	SystemMessages    int     `json:"systemMessages"`
	ToolCalls         int     `json:"toolCalls"`
	CostEstimate      float64 `json:"costEstimate"`
	Currency          string  `json:"currency"`
	Status            string  `json:"status"`
	ErrorCode         string  `json:"errorCode"`
	ErrorMessage      string  `json:"errorMessage"`
	StreamError       string  `json:"streamError"`
	Aborted           bool    `json:"aborted"`
	CacheSavings      float64 `json:"cacheSavings"`
	APIKeyID          int64   `json:"apiKeyId"`
	APIKeyName        string  `json:"apiKeyName"`
	DurationMS        int64   `json:"durationMs"`
	CreatedAt         string  `json:"createdAt"`
	// Sync attribution (not shown directly in the UI list).
	SyncID     string `json:"-"`
	DeviceID   string `json:"deviceId,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	SessionID  string `json:"sessionId,omitempty"`
}

// MaxRequestLogs is the maximum number of request-log entries kept in the
// rolling request_logs table (used by the Logs screen). Lifetime analytics in
// usage_events are kept forever.
const MaxRequestLogs = 500

// InsertUsageEvent stores a usage event (kept forever for analytics) and a
// corresponding rolling request-log entry (trimmed to the newest 500, oldest
// deleted, plus their routing attempts).
func (s *Store) InsertUsageEvent(e *UsageEvent) error {
	if e.Currency == "" {
		e.Currency = "USD"
	}
	if e.CreatedAt == "" {
		e.CreatedAt = now()
	}
	if e.SyncID == "" {
		e.SyncID = NewUUID()
	}
	ctx := s.syncContext()
	if e.DeviceID == "" {
		e.DeviceID = ctx.DeviceID
	}
	if e.DeviceName == "" {
		e.DeviceName = ctx.DeviceName
	}
	if e.SessionID == "" {
		e.SessionID = ctx.SessionID
	}
	res, err := s.db.Exec(`INSERT INTO usage_events(
		request_id, provider_id, model_id, requested_model, endpoint, stream,
		prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
		user_messages, assistant_messages, system_messages, tool_calls,
		cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
		api_key_id, api_key_name, duration_ms, created_at,
		sync_id, device_id, device_name, session_id)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.RequestID, nullableID(e.ProviderID), nullableID(e.ModelID), e.RequestedModel, e.Endpoint, boolInt(e.Stream),
		e.PromptTokens, e.CompletionTokens, e.CacheReadTokens, e.CacheWriteTokens, e.ReasoningTokens, e.TotalTokens,
		e.UserMessages, e.AssistantMessages, e.SystemMessages, e.ToolCalls,
		e.CostEstimate, e.Currency, e.Status, e.ErrorCode, e.ErrorMessage, e.StreamError, boolInt(e.Aborted), e.CacheSavings,
		nullableID(e.APIKeyID), e.APIKeyName, e.DurationMS, e.CreatedAt,
		e.SyncID, e.DeviceID, e.DeviceName, e.SessionID)
	if err != nil {
		return err
	}
	e.ID, err = res.LastInsertId()
	if err != nil {
		return err
	}
	s.insertRequestLog(e)
	return nil
}

// insertRequestLog appends to the rolling request_logs table and prunes entries
// beyond MaxRequestLogs together with their routing attempts.
func (s *Store) insertRequestLog(e *UsageEvent) {
	_, err := s.db.Exec(`INSERT INTO request_logs(
		request_id, provider_id, model_id, requested_model, endpoint, stream,
		prompt_tokens, completion_tokens, cache_read_tokens, cache_write_tokens, reasoning_tokens, total_tokens,
		user_messages, assistant_messages, system_messages, tool_calls,
		cost_estimate, currency, status, error_code, error_message, stream_error, aborted, cache_savings,
		api_key_id, api_key_name, duration_ms, created_at,
		sync_id, device_id, device_name, session_id)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		e.RequestID, nullableID(e.ProviderID), nullableID(e.ModelID), e.RequestedModel, e.Endpoint, boolInt(e.Stream),
		e.PromptTokens, e.CompletionTokens, e.CacheReadTokens, e.CacheWriteTokens, e.ReasoningTokens, e.TotalTokens,
		e.UserMessages, e.AssistantMessages, e.SystemMessages, e.ToolCalls,
		e.CostEstimate, e.Currency, e.Status, e.ErrorCode, e.ErrorMessage, e.StreamError, boolInt(e.Aborted), e.CacheSavings,
		nullableID(e.APIKeyID), e.APIKeyName, e.DurationMS, e.CreatedAt,
		e.SyncID, e.DeviceID, e.DeviceName, e.SessionID)
	if err != nil {
		return
	}
	s.pruneRequestLogs()
}

// pruneRequestLogs deletes request-log rows beyond the newest MaxRequestLogs
// entries plus routing attempts belonging to the removed requests.
func (s *Store) pruneRequestLogs() {
	var count int
	if err := s.db.QueryRow(`SELECT COUNT(*) FROM request_logs`).Scan(&count); err != nil || count <= MaxRequestLogs {
		return
	}
	excess := count - MaxRequestLogs
	_, _ = s.db.Exec(`DELETE FROM routing_attempts WHERE request_id IN (
		SELECT request_id FROM request_logs ORDER BY id ASC LIMIT ?
	)`, excess)
	_, _ = s.db.Exec(`DELETE FROM request_logs WHERE id IN (
		SELECT id FROM request_logs ORDER BY id ASC LIMIT ?
	)`, excess)
}

// RequestLogPage is a newest-first page of request logs for cursor pagination.
type RequestLogPage struct {
	Items      []UsageEvent `json:"items"`
	NextCursor int64        `json:"nextCursor"`
	HasMore    bool         `json:"hasMore"`
}

// ListRequestLogs returns a newest-first page of the rolling request logs.
// Pass cursor 0 for the first page; pass the previous page's NextCursor to
// fetch older entries. NextCursor is 0 when there are no older entries.
func (s *Store) ListRequestLogs(cursor int64, limit int) (RequestLogPage, error) {
	if limit <= 0 || limit > MaxRequestLogs {
		limit = 100
	}
	args := []any{}
	filter := ""
	if cursor > 0 {
		filter = ` WHERE e.id < ?`
		args = append(args, cursor)
	}
	args = append(args, limit+1)
	rows, err := s.db.Query(`SELECT e.id, e.request_id, COALESCE(e.provider_id, 0), COALESCE(p.name, ''),
		COALESCE(e.model_id, 0), COALESCE(m.upstream_model_id, ''), e.requested_model, e.endpoint, e.stream,
		e.prompt_tokens, e.completion_tokens, e.cache_read_tokens, e.cache_write_tokens, e.reasoning_tokens, e.total_tokens,
		e.user_messages, e.assistant_messages, e.system_messages, e.tool_calls,
		e.cost_estimate, e.currency, e.status, e.error_code, e.error_message, e.stream_error, e.aborted, e.cache_savings,
		COALESCE(e.api_key_id, 0), e.api_key_name, e.duration_ms, e.created_at
		FROM request_logs e
		LEFT JOIN providers p ON p.id = e.provider_id
		LEFT JOIN models m ON m.id = e.model_id`+filter+`
		ORDER BY e.id DESC LIMIT ?`, args...)
	if err != nil {
		return RequestLogPage{}, err
	}
	defer rows.Close()
	var items []UsageEvent
	for rows.Next() {
		var e UsageEvent
		var stream, aborted int
		if err := rows.Scan(&e.ID, &e.RequestID, &e.ProviderID, &e.ProviderName,
			&e.ModelID, &e.ModelName, &e.RequestedModel, &e.Endpoint, &stream,
			&e.PromptTokens, &e.CompletionTokens, &e.CacheReadTokens, &e.CacheWriteTokens, &e.ReasoningTokens, &e.TotalTokens,
			&e.UserMessages, &e.AssistantMessages, &e.SystemMessages, &e.ToolCalls,
			&e.CostEstimate, &e.Currency, &e.Status, &e.ErrorCode, &e.ErrorMessage, &e.StreamError, &aborted, &e.CacheSavings,
			&e.APIKeyID, &e.APIKeyName, &e.DurationMS, &e.CreatedAt); err != nil {
			return RequestLogPage{}, err
		}
		e.Stream = stream != 0
		e.Aborted = aborted != 0
		items = append(items, e)
	}
	if err := rows.Err(); err != nil {
		return RequestLogPage{}, err
	}
	page := RequestLogPage{Items: items}
	if len(items) > limit {
		page.Items = items[:limit]
		page.HasMore = true
		page.NextCursor = page.Items[len(page.Items)-1].ID
	}
	if page.Items == nil {
		page.Items = []UsageEvent{}
	}
	return page, nil
}

// RoutingAttempt records one upstream attempt made by the router.
type RoutingAttempt struct {
	ID           int64  `json:"id"`
	RequestID    string `json:"requestId"`
	AttemptIndex int    `json:"attemptIndex"`
	ProviderID   int64  `json:"providerId"`
	ProviderName string `json:"providerName"`
	ModelID      int64  `json:"modelId"`
	ModelName    string `json:"modelName"`
	Status       string `json:"status"`
	HTTPStatus   int    `json:"httpStatus"`
	Error        string `json:"error"`
	Action       string `json:"action"`    // retry_same | wait_network | fallback | success
	ErrorKind    string `json:"errorKind"` // auth | quota | rate_limit | server | network | slow | invalid_response | ...
	WaitMS       int64  `json:"waitMs"`
	DurationMS   int64  `json:"durationMs"`
	CreatedAt    string `json:"createdAt"`
	SyncID       string `json:"-"`
	DeviceID     string `json:"-"`
	DeviceName   string `json:"-"`
	SessionID    string `json:"-"`
}

// InsertRoutingAttempt stores one routing attempt.
func (s *Store) InsertRoutingAttempt(a *RoutingAttempt) error {
	if a.CreatedAt == "" {
		a.CreatedAt = now()
	}
	ctx := s.syncContext()
	if a.SyncID == "" {
		a.SyncID = NewUUID()
	}
	if a.DeviceID == "" {
		a.DeviceID = ctx.DeviceID
	}
	if a.DeviceName == "" {
		a.DeviceName = ctx.DeviceName
	}
	if a.SessionID == "" {
		a.SessionID = ctx.SessionID
	}
	res, err := s.db.Exec(`INSERT INTO routing_attempts(
		request_id, attempt_index, provider_id, model_id, status, http_status, error, action, error_kind, wait_ms, duration_ms, created_at,
		sync_id, device_id, device_name, session_id)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		a.RequestID, a.AttemptIndex, nullableID(a.ProviderID), nullableID(a.ModelID), a.Status, a.HTTPStatus, a.Error, a.Action, a.ErrorKind, a.WaitMS, a.DurationMS, a.CreatedAt,
		a.SyncID, a.DeviceID, a.DeviceName, a.SessionID)
	if err != nil {
		return err
	}
	a.ID, err = res.LastInsertId()
	return err
}

// ListRoutingAttempts returns all attempts for a request in order.
func (s *Store) ListRoutingAttempts(requestID string) ([]RoutingAttempt, error) {
	rows, err := s.db.Query(`SELECT a.id, a.request_id, a.attempt_index, COALESCE(a.provider_id, 0), COALESCE(p.name, ''),
		COALESCE(a.model_id, 0), COALESCE(m.upstream_model_id, ''), a.status, a.http_status, a.error, a.action, a.error_kind, a.wait_ms, a.duration_ms, a.created_at
		FROM routing_attempts a
		LEFT JOIN providers p ON p.id = a.provider_id
		LEFT JOIN models m ON m.id = a.model_id
		WHERE a.request_id = ? ORDER BY a.attempt_index ASC, a.id ASC`, requestID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RoutingAttempt
	for rows.Next() {
		var a RoutingAttempt
		if err := rows.Scan(&a.ID, &a.RequestID, &a.AttemptIndex, &a.ProviderID, &a.ProviderName,
			&a.ModelID, &a.ModelName, &a.Status, &a.HTTPStatus, &a.Error, &a.Action, &a.ErrorKind, &a.WaitMS, &a.DurationMS, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// SpendByProvider returns estimated spend grouped by provider ID.
func (s *Store) SpendByProvider() (map[int64]float64, error) {
	rows, err := s.db.Query(`SELECT provider_id, COALESCE(SUM(cost_estimate), 0) FROM usage_events WHERE provider_id IS NOT NULL GROUP BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int64]float64{}
	for rows.Next() {
		var id int64
		var total float64
		if err := rows.Scan(&id, &total); err != nil {
			return nil, err
		}
		out[id] = total
	}
	return out, rows.Err()
}

// ListUsageEvents returns recent usage events, newest first.
func (s *Store) ListUsageEvents(limit int) ([]UsageEvent, error) {
	if limit <= 0 || limit > MaxRequestLogs {
		limit = MaxRequestLogs
	}
	rows, err := s.db.Query(`SELECT e.id, e.request_id, COALESCE(e.provider_id, 0), COALESCE(p.name, ''),
		COALESCE(e.model_id, 0), COALESCE(m.upstream_model_id, ''), e.requested_model, e.endpoint, e.stream,
		e.prompt_tokens, e.completion_tokens, e.cache_read_tokens, e.cache_write_tokens, e.reasoning_tokens, e.total_tokens,
		e.user_messages, e.assistant_messages, e.system_messages, e.tool_calls,
		e.cost_estimate, e.currency, e.status, e.error_code, e.error_message, e.stream_error, e.aborted, e.cache_savings,
		COALESCE(e.api_key_id, 0), e.api_key_name, e.duration_ms, e.created_at
		FROM usage_events e
		LEFT JOIN providers p ON p.id = e.provider_id
		LEFT JOIN models m ON m.id = e.model_id
		ORDER BY e.id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []UsageEvent
	for rows.Next() {
		var e UsageEvent
		var stream, aborted int
		if err := rows.Scan(&e.ID, &e.RequestID, &e.ProviderID, &e.ProviderName,
			&e.ModelID, &e.ModelName, &e.RequestedModel, &e.Endpoint, &stream,
			&e.PromptTokens, &e.CompletionTokens, &e.CacheReadTokens, &e.CacheWriteTokens, &e.ReasoningTokens, &e.TotalTokens,
			&e.UserMessages, &e.AssistantMessages, &e.SystemMessages, &e.ToolCalls,
			&e.CostEstimate, &e.Currency, &e.Status, &e.ErrorCode, &e.ErrorMessage, &e.StreamError, &aborted, &e.CacheSavings,
			&e.APIKeyID, &e.APIKeyName, &e.DurationMS, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.Stream = stream != 0
		e.Aborted = aborted != 0
		out = append(out, e)
	}
	return out, rows.Err()
}

// Totals is the lifetime aggregate of usage events.
type Totals struct {
	Requests          int64   `json:"requests"`
	Successful        int64   `json:"successful"`
	Failed            int64   `json:"failed"`
	PromptTokens      int64   `json:"promptTokens"`
	CompletionTokens  int64   `json:"completionTokens"`
	CacheReadTokens   int64   `json:"cacheReadTokens"`
	CacheWriteTokens  int64   `json:"cacheWriteTokens"`
	ReasoningTokens   int64   `json:"reasoningTokens"`
	TotalTokens       int64   `json:"totalTokens"`
	UserMessages      int64   `json:"userMessages"`
	AssistantMessages int64   `json:"assistantMessages"`
	SystemMessages    int64   `json:"systemMessages"`
	ToolCalls         int64   `json:"toolCalls"`
	CostEstimate      float64 `json:"costEstimate"`
	CacheSavings      float64 `json:"cacheSavings"`
}

// Totals computes lifetime totals across all usage events.
func (s *Store) Totals() (Totals, error) {
	var t Totals
	err := s.db.QueryRow(`SELECT
		COUNT(*),
		COALESCE(SUM(CASE WHEN status = 'success' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(CASE WHEN status != 'success' THEN 1 ELSE 0 END), 0),
		COALESCE(SUM(prompt_tokens), 0),
		COALESCE(SUM(completion_tokens), 0),
		COALESCE(SUM(cache_read_tokens), 0),
		COALESCE(SUM(cache_write_tokens), 0),
		COALESCE(SUM(reasoning_tokens), 0),
		COALESCE(SUM(total_tokens), 0),
		COALESCE(SUM(user_messages), 0),
		COALESCE(SUM(assistant_messages), 0),
		COALESCE(SUM(system_messages), 0),
		COALESCE(SUM(tool_calls), 0),
		COALESCE(SUM(cost_estimate), 0),
		COALESCE(SUM(cache_savings), 0)
		FROM usage_events`).Scan(&t.Requests, &t.Successful, &t.Failed,
		&t.PromptTokens, &t.CompletionTokens, &t.CacheReadTokens, &t.CacheWriteTokens, &t.ReasoningTokens, &t.TotalTokens,
		&t.UserMessages, &t.AssistantMessages, &t.SystemMessages, &t.ToolCalls, &t.CostEstimate, &t.CacheSavings)
	if err != nil && err != sql.ErrNoRows {
		return t, err
	}
	return t, nil
}

// ProviderUsage aggregates usage for a single provider.
type ProviderUsage struct {
	ProviderID        int64   `json:"providerId"`
	ProviderName      string  `json:"providerName"`
	Requests          int64   `json:"requests"`
	PromptTokens      int64   `json:"promptTokens"`
	CompletionTokens  int64   `json:"completionTokens"`
	CacheReadTokens   int64   `json:"cacheReadTokens"`
	TotalTokens       int64   `json:"totalTokens"`
	CostEstimate      float64 `json:"costEstimate"`
	Credits           float64 `json:"credits"`
	RemainingEstimate float64 `json:"remainingEstimate"`
	TokensPerDollar   float64 `json:"tokensPerDollar"`
	CacheHitRate      float64 `json:"cacheHitRate"`
	CacheSavings      float64 `json:"cacheSavings"`
	ToolCalls         int64   `json:"toolCalls"`
}

// UsageByProvider returns per-provider aggregates joined with credits.
func (s *Store) UsageByProvider() ([]ProviderUsage, error) {
	rows, err := s.db.Query(`SELECT p.id, p.name,
		COALESCE(u.requests, 0), COALESCE(u.prompt_tokens, 0), COALESCE(u.completion_tokens, 0),
		COALESCE(u.cache_read_tokens, 0), COALESCE(u.total_tokens, 0), COALESCE(u.cost, 0),
		COALESCE(c.credits, 0), COALESCE(u.cache_savings, 0), COALESCE(u.tool_calls, 0)
		FROM providers p
		LEFT JOIN (
			SELECT provider_id, COUNT(*) requests, SUM(prompt_tokens) prompt_tokens,
				SUM(completion_tokens) completion_tokens, SUM(cache_read_tokens) cache_read_tokens,
				SUM(total_tokens) total_tokens, SUM(cost_estimate) cost,
				SUM(cache_savings) cache_savings, SUM(tool_calls) tool_calls
			FROM usage_events GROUP BY provider_id
		) u ON u.provider_id = p.id
		LEFT JOIN (
			SELECT provider_id, SUM(amount) credits FROM provider_credits GROUP BY provider_id
		) c ON c.provider_id = p.id
		ORDER BY p.name COLLATE NOCASE`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProviderUsage
	for rows.Next() {
		var u ProviderUsage
		if err := rows.Scan(&u.ProviderID, &u.ProviderName, &u.Requests, &u.PromptTokens, &u.CompletionTokens,
			&u.CacheReadTokens, &u.TotalTokens, &u.CostEstimate, &u.Credits, &u.CacheSavings, &u.ToolCalls); err != nil {
			return nil, err
		}
		if u.PromptTokens > 0 {
			u.CacheHitRate = float64(u.CacheReadTokens) / float64(u.PromptTokens)
		}
		u.RemainingEstimate = u.Credits - u.CostEstimate
		if u.Credits > 0 {
			u.TokensPerDollar = float64(u.TotalTokens) / u.Credits
		} else if u.CostEstimate > 0 {
			u.TokensPerDollar = float64(u.TotalTokens) / u.CostEstimate
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// ModelUsage aggregates usage per model.
type ModelUsage struct {
	ModelID          int64   `json:"modelId"`
	ModelName        string  `json:"modelName"`
	ProviderName     string  `json:"providerName"`
	Requests         int64   `json:"requests"`
	PromptTokens     int64   `json:"promptTokens"`
	CompletionTokens int64   `json:"completionTokens"`
	TotalTokens      int64   `json:"totalTokens"`
	CostEstimate     float64 `json:"costEstimate"`
}

// UsageByModel returns per-model aggregates.
func (s *Store) UsageByModel() ([]ModelUsage, error) {
	rows, err := s.db.Query(`SELECT COALESCE(e.model_id, 0), COALESCE(m.upstream_model_id, e.requested_model), COALESCE(p.name, ''),
		COUNT(*), COALESCE(SUM(e.prompt_tokens), 0), COALESCE(SUM(e.completion_tokens), 0),
		COALESCE(SUM(e.total_tokens), 0), COALESCE(SUM(e.cost_estimate), 0)
		FROM usage_events e
		LEFT JOIN models m ON m.id = e.model_id
		LEFT JOIN providers p ON p.id = e.provider_id
		GROUP BY COALESCE(e.model_id, 0), COALESCE(m.upstream_model_id, e.requested_model), COALESCE(p.name, '')
		ORDER BY COUNT(*) DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ModelUsage
	for rows.Next() {
		var u ModelUsage
		if err := rows.Scan(&u.ModelID, &u.ModelName, &u.ProviderName, &u.Requests, &u.PromptTokens,
			&u.CompletionTokens, &u.TotalTokens, &u.CostEstimate); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

// DailyUsage is a time-series bucket.
type DailyUsage struct {
	Day         string  `json:"day"`
	Requests    int64   `json:"requests"`
	TotalTokens int64   `json:"totalTokens"`
	Cost        float64 `json:"cost"`
}

// UsageByDay returns daily aggregates for the last n calendar days, oldest
// first. Days without usage are included with zero values so charts always
// have a continuous time axis.
func (s *Store) UsageByDay(days int) ([]DailyUsage, error) {
	if days <= 0 || days > 365 {
		days = 30
	}
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	start := today.AddDate(0, 0, -(days - 1))
	startDay := start.Format("2006-01-02")
	todayStr := today.Format("2006-01-02")

	rows, err := s.db.Query(`SELECT substr(created_at, 1, 10) AS day, COUNT(*),
		COALESCE(SUM(total_tokens), 0), COALESCE(SUM(cost_estimate), 0)
		FROM usage_events
		WHERE substr(created_at, 1, 10) BETWEEN ? AND ?
		GROUP BY day ORDER BY day ASC`, startDay, todayStr)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	byDay := make(map[string]DailyUsage, days)
	for rows.Next() {
		var d DailyUsage
		if err := rows.Scan(&d.Day, &d.Requests, &d.TotalTokens, &d.Cost); err != nil {
			return nil, err
		}
		byDay[d.Day] = d
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	out := make([]DailyUsage, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		if d, ok := byDay[day]; ok {
			out = append(out, d)
		} else {
			out = append(out, DailyUsage{Day: day})
		}
	}
	return out, nil
}

func nullableID(id int64) any {
	if id <= 0 {
		return nil
	}
	return id
}

// NormalizeCurrency upper-cases a currency code.
func NormalizeCurrency(c string) string {
	c = strings.ToUpper(strings.TrimSpace(c))
	if c == "" {
		return "USD"
	}
	return c
}
