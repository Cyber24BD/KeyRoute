package sync

// Collections stored in Supabase's keyroute_records table.
const (
	cProvider        = "provider"
	cModel           = "model"
	cCredit          = "credit"
	cAPIKey          = "api_key"
	cProject         = "project"
	cSetting         = "setting"
	cNotification    = "notification"
	cUsageEvent      = "usage_event"
	cRequestLog      = "request_log"
	cRoutingAttempt  = "routing_attempt"
)

func isConfigCollection(c string) bool {
	switch c {
	case cProvider, cModel, cCredit, cAPIKey, cProject, cSetting, cNotification:
		return true
	}
	return false
}

func isAppendOnlyCollection(c string) bool {
	return c == cUsageEvent || c == cRequestLog || c == cRoutingAttempt
}

type ProviderPayload struct {
	Name        string `json:"name"`
	Protocol    string `json:"protocol"`
	BaseURL     string `json:"baseUrl"`
	Account     string `json:"account"`
	Tag         string `json:"tag"`
	ManualRetry bool   `json:"manualRetry"`
	Enabled     bool   `json:"enabled"`
	Notes       string `json:"notes"`
	HasKey      bool   `json:"hasKey"`
	APIKeySealed string `json:"apiKeySealed,omitempty"`
	CreatedAt   string `json:"createdAt"`
	UpdatedAt   string `json:"updatedAt"`
}

type ModelPayload struct {
	ProviderSyncID    string  `json:"providerSyncId"`
	UpstreamModelID   string  `json:"upstreamModelId"`
	DisplayName       string  `json:"displayName"`
	Enabled           bool    `json:"enabled"`
	SortOrder         int     `json:"sortOrder"`
	SupportsVision    bool    `json:"supportsVision"`
	SupportsThinking  bool    `json:"supportsThinking"`
	SupportsTools     bool    `json:"supportsTools"`
	ThinkingLevel     string  `json:"thinkingLevel"`
	ContextLimit      int     `json:"contextLimit"`
	OutputLimit       int     `json:"outputLimit"`
	InputPrice        float64 `json:"inputPrice"`
	OutputPrice       float64 `json:"outputPrice"`
	CacheReadPrice    float64 `json:"cacheReadPrice"`
	CacheWritePrice   float64 `json:"cacheWritePrice"`
	Currency          string  `json:"currency"`
	MetadataSource    string  `json:"metadataSource"`
	ManualRetry       bool    `json:"manualRetry"`
	AutoDisabledAt    string  `json:"autoDisabledAt"`
	AutoDisableReason string  `json:"autoDisableReason"`
	CreatedAt         string  `json:"createdAt"`
	UpdatedAt         string  `json:"updatedAt"`
}

type CreditPayload struct {
	ProviderSyncID string  `json:"providerSyncId"`
	Amount         float64 `json:"amount"`
	Currency       string  `json:"currency"`
	Note           string  `json:"note"`
	CreatedAt      string  `json:"createdAt"`
	UpdatedAt      string  `json:"updatedAt"`
}

type APIKeyPayload struct {
	Name      string `json:"name"`
	Prefix    string `json:"prefix"`
	Enabled   bool   `json:"enabled"`
	HasKey    bool   `json:"hasKey"`
	KeySealed string `json:"keySealed,omitempty"`
	CreatedAt string `json:"createdAt"`
	LastUsedAt string `json:"lastUsedAt"`
	UpdatedAt string `json:"updatedAt"`
}

type ProjectPayload struct {
	Name        string   `json:"name"`
	Folder      string   `json:"folder"`
	APIKeySyncID string  `json:"apiKeySyncId,omitempty"`
	DefaultModel string  `json:"defaultModel"`
	ModelIDs    []string `json:"modelIds"`
	CreatedAt   string   `json:"createdAt"`
	UpdatedAt   string   `json:"updatedAt"`
}

type SettingPayload struct {
	Key       string `json:"key"`
	Value     string `json:"value"`
	UpdatedAt string `json:"updatedAt"`
}

type NotificationPayload struct {
	Kind          string `json:"kind"`
	Severity      string `json:"severity"`
	Title         string `json:"title"`
	Message       string `json:"message"`
	ProviderSyncID string `json:"providerSyncId,omitempty"`
	ModelSyncID   string `json:"modelSyncId,omitempty"`
	Read          bool   `json:"read"`
	CreatedAt     string `json:"createdAt"`
	UpdatedAt     string `json:"updatedAt"`
}

type UsagePayload struct {
	RequestID         string  `json:"requestId"`
	ProviderSyncID    string  `json:"providerSyncId,omitempty"`
	ModelSyncID       string  `json:"modelSyncId,omitempty"`
	APIKeySyncID      string  `json:"apiKeySyncId,omitempty"`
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
	APIKeyName        string  `json:"apiKeyName"`
	DurationMS        int64   `json:"durationMs"`
	CreatedAt         string  `json:"createdAt"`
	DeviceID          string  `json:"deviceId"`
	DeviceName        string  `json:"deviceName"`
	SessionID         string  `json:"sessionId"`
}

type RoutingAttemptPayload struct {
	RequestID      string `json:"requestId"`
	AttemptIndex   int    `json:"attemptIndex"`
	ProviderSyncID string `json:"providerSyncId,omitempty"`
	ModelSyncID    string `json:"modelSyncId,omitempty"`
	Status         string `json:"status"`
	HTTPStatus     int    `json:"httpStatus"`
	Error          string `json:"error"`
	Action         string `json:"action"`
	ErrorKind      string `json:"errorKind"`
	WaitMS         int64  `json:"waitMs"`
	DurationMS     int64  `json:"durationMs"`
	CreatedAt      string `json:"createdAt"`
	DeviceID       string `json:"deviceId"`
	DeviceName     string `json:"deviceName"`
	SessionID      string `json:"sessionId"`
}
