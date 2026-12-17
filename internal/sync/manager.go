package sync

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"keyroute/internal/secrets"
	"keyroute/internal/store"
)

const (
	setURL        = "sync_url"
	setAnonKey    = "sync_anon_key"
	setEmail      = "sync_email"
	setUserID     = "sync_user_id"
	setSalt       = "sync_workspace_salt"
	setConnected  = "sync_connected"
	setDeviceID   = "sync_device_id"
	setDeviceName = "sync_device_name"

	setSessionID   = "sync_active_session_id"
	setSessionCode = "sync_active_session_code"
	setSessionName = "sync_active_session_name"
	setSessionMax  = "sync_active_session_max"

	metaLastSync    = "last_sync_at"
	metaLastAttempt = "last_attempt_at"
	metaLastError   = "last_error"
	metaLastSeq     = "last_remote_seq"
	metaTokenExpiry = "token_expires_at"

	secretAccess     = "sync_access_token"
	secretRefresh    = "sync_refresh_token"
	secretPassphrase = "sync_passphrase"

	collectionKey = "keyroute-setup"
)

// Manager handles Supabase authentication, encrypted sync, PC/session
// attribution and the background auto-sync loop.
type Manager struct {
	st      *store.Store
	secrets *secrets.Manager

	mu         sync.RWMutex
	client     *apiClient
	key        []byte
	deviceID   string
	deviceName string
	email      string
	userID     string
	url        string

	lastSyncAt    string
	lastAttemptAt string
	lastError     string
	syncing       bool
	started       bool
	closed        bool
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	triggerCh     chan struct{}

	connectMu sync.Mutex
	syncMu    sync.Mutex
}

// NewManager creates the sync manager and loads any saved configuration. Call
// Start to begin automatic background syncing.
func NewManager(st *store.Store, secretMgr *secrets.Manager) *Manager {
	m := &Manager{
		st:        st,
		secrets:   secretMgr,
		triggerCh: make(chan struct{}, 1),
	}
	m.initDevice()
	m.loadState()
	return m
}

func (m *Manager) initDevice() {
	id, ok, _ := m.st.GetSetting(setDeviceID)
	if !ok || strings.TrimSpace(id) == "" {
		id = store.NewUUID()
		_ = m.st.SetSetting(setDeviceID, id)
	}
	name, ok, _ := m.st.GetSetting(setDeviceName)
	if !ok || strings.TrimSpace(name) == "" {
		host, _ := os.Hostname()
		host = strings.TrimSpace(host)
		if host == "" {
			host = "PC"
		}
		name = host
		_ = m.st.SetSetting(setDeviceName, name)
	}
	m.deviceID = id
	m.deviceName = name
}

func (m *Manager) setting(key string) string {
	v, _, _ := m.st.GetSetting(key)
	return v
}

func (m *Manager) loadState() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.deviceID = m.setting(setDeviceID)
	m.deviceName = m.setting(setDeviceName)
	m.url = m.setting(setURL)
	m.email = m.setting(setEmail)
	m.userID = m.setting(setUserID)
	m.lastSyncAt, _, _ = m.st.GetSyncMeta(metaLastSync)
	m.lastAttemptAt, _, _ = m.st.GetSyncMeta(metaLastAttempt)
	m.lastError, _, _ = m.st.GetSyncMeta(metaLastError)

	connected := m.setting(setConnected) == "1"
	pass, _ := m.secrets.Get(secretPassphrase)
	salt := m.setting(setSalt)
	if connected && pass != "" && salt != "" {
		if key, err := deriveKey(pass, salt); err == nil {
			m.key = key
		}
		client := newAPIClient(m.url, m.setting(setAnonKey))
		client.refreshToken, _ = m.secrets.Get(secretRefresh)
		client.accessToken, _ = m.secrets.Get(secretAccess)
		if exp := m.setting(metaTokenExpiry); exp != "" {
			if sec, err := parseInt64(exp); err == nil && sec > 0 {
				client.expiresAt = time.Unix(sec, 0)
			}
		}
		m.wireTokens(client)
		if m.key != nil {
			m.client = client
		}
	}
	m.applyStoreContextLocked()
}

func (m *Manager) wireTokens(client *apiClient) {
	client.onTokens = func(access, refresh string, expiresAt time.Time) {
		if access != "" {
			_ = m.secrets.Set(secretAccess, access)
		}
		if refresh != "" {
			_ = m.secrets.Set(secretRefresh, refresh)
		}
		if !expiresAt.IsZero() {
			_ = m.st.SetSetting(metaTokenExpiry, fmt.Sprintf("%d", expiresAt.Unix()))
		}
	}
}

func (m *Manager) applyStoreContextLocked() {
	m.st.SetSyncContext(store.SyncContext{
		DeviceID:   m.deviceID,
		DeviceName: m.deviceName,
		SessionID:  m.setting(setSessionID),
	})
}

func (m *Manager) configuredLocked() bool {
	return m.client != nil && m.key != nil && m.setting(setConnected) == "1"
}

// Configured reports whether a Supabase account is connected.
func (m *Manager) Configured() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.configuredLocked()
}

// Start launches the background auto-sync loop.
func (m *Manager) Start() {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.ctx, m.cancel = ctx, cancel
	m.started = true
	m.wg.Add(1)
	configured := m.configuredLocked()
	m.mu.Unlock()
	go m.loop(ctx)
	if configured {
		m.requestSync()
	}
}

func (m *Manager) loop(ctx context.Context) {
	defer m.wg.Done()
	changeTicker := time.NewTicker(3 * time.Second)
	periodicTicker := time.NewTicker(20 * time.Second)
	defer changeTicker.Stop()
	defer periodicTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-m.triggerCh:
			if m.Configured() {
				_, _ = m.SyncNow()
			}
		case <-changeTicker.C:
			if !m.Configured() {
				continue
			}
			if m.st.JournalCount() > 0 {
				if !m.recentAttempt(4 * time.Second) {
					_, _ = m.SyncNow()
				}
			}
		case <-periodicTicker.C:
			if m.Configured() {
				_, _ = m.SyncNow()
			}
		}
	}
}

func (m *Manager) recentAttempt(window time.Duration) bool {
	m.mu.RLock()
	ts := m.lastAttemptAt
	m.mu.RUnlock()
	if ts == "" {
		return false
	}
	t, err := parseTime(ts)
	if err != nil {
		return false
	}
	return time.Since(t) < window
}

func (m *Manager) requestSync() {
	select {
	case m.triggerCh <- struct{}{}:
	default:
	}
}

// Shutdown flushes pending changes and leaves the active session, if any.
func (m *Manager) Shutdown() {
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		return
	}
	m.closed = true
	if m.cancel != nil {
		m.cancel()
	}
	started := m.started
	m.mu.Unlock()
	if started {
		done := make(chan struct{})
		go func() {
			m.wg.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(12 * time.Second):
		}
	}
	if m.Configured() {
		_, _ = m.SyncNow()
		_ = m.LeaveSession()
	}
}

// ---------------------------------------------------------------------------
// Connection management
// ---------------------------------------------------------------------------

type workspaceRow struct {
	UserID   string `json:"user_id"`
	KDFSalt  string `json:"kdf_salt"`
	Verifier string `json:"verifier"`
}

// Connect signs in with email/password, verifies or creates the encrypted
// workspace, and starts auto-syncing.
func (m *Manager) Connect(in ConnectInput) (SyncStatus, error) {
	m.connectMu.Lock()
	defer m.connectMu.Unlock()

	baseURL, err := normalizeSupabaseURL(in.URL)
	if err != nil {
		return SyncStatus{}, err
	}
	anonKey := strings.TrimSpace(in.AnonKey)
	email := strings.TrimSpace(in.Email)
	password := in.Password
	passphrase := in.Passphrase
	if anonKey == "" {
		return SyncStatus{}, errors.New("Supabase anon key is required")
	}
	if email == "" || password == "" {
		return SyncStatus{}, errors.New("Supabase email and password are required")
	}
	if len(strings.TrimSpace(passphrase)) < 8 {
		return SyncStatus{}, errors.New("sync passphrase must be at least 8 characters")
	}

	client := newAPIClient(baseURL, anonKey)
	auth, err := client.signIn(email, password)
	if err != nil {
		return SyncStatus{}, err
	}
	client.setTokens(auth)
	userID := auth.User.ID
	if userID == "" {
		return SyncStatus{}, errors.New("Supabase did not return a user ID")
	}

	ws, found, err := m.fetchWorkspace(client, userID)
	if err != nil {
		return SyncStatus{}, err
	}
	var salt string
	if found {
		salt = ws.KDFSalt
	} else {
		salt, err = newSalt()
		if err != nil {
			return SyncStatus{}, err
		}
		key, err := deriveKey(passphrase, salt)
		if err != nil {
			return SyncStatus{}, err
		}
		verifier, err := makeVerifier(key)
		if err != nil {
			return SyncStatus{}, err
		}
		body := []map[string]any{{
			"user_id":  userID,
			"kdf_salt": salt,
			"verifier": verifier,
		}}
		if _, err := client.rest("POST", "/rest/v1/keyroute_workspaces", nil, body, "resolution=merge-duplicates,return=minimal"); err != nil {
			// Another PC may have created the workspace at the same moment.
			ws2, found2, getErr := m.fetchWorkspace(client, userID)
			if getErr != nil || !found2 {
				return SyncStatus{}, err
			}
			salt = ws2.KDFSalt
			key2, keyErr := deriveKey(passphrase, salt)
			if keyErr != nil || !checkVerifier(key2, ws2.Verifier) {
				return SyncStatus{}, errors.New("sync passphrase is incorrect for this Supabase account")
			}
		}
	}
	key, err := deriveKey(passphrase, salt)
	if err != nil {
		return SyncStatus{}, err
	}
	if found && !checkVerifier(key, ws.Verifier) {
		return SyncStatus{}, errors.New("sync passphrase is incorrect for this Supabase account")
	}
	if !found {
		ws2, found2, getErr := m.fetchWorkspace(client, userID)
		if getErr != nil {
			return SyncStatus{}, getErr
		}
		if found2 && !checkVerifier(key, ws2.Verifier) {
			return SyncStatus{}, errors.New("sync passphrase is incorrect for this Supabase account")
		}
	}

	// Persist credentials only after the passphrase is verified.
	_ = m.st.SetSetting(setURL, baseURL)
	_ = m.st.SetSetting(setAnonKey, anonKey)
	_ = m.st.SetSetting(setEmail, email)
	_ = m.st.SetSetting(setUserID, userID)
	_ = m.st.SetSetting(setSalt, salt)
	_ = m.st.SetSetting(setSessionID, "")
	_ = m.st.SetSetting(setSessionCode, "")
	_ = m.st.SetSetting(setSessionName, "")
	_ = m.st.SetSetting(setSessionMax, "0")
	if err := m.secrets.Set(secretPassphrase, passphrase); err != nil {
		return SyncStatus{}, err
	}
	if err := m.secrets.Set(secretAccess, client.accessToken); err != nil {
		return SyncStatus{}, err
	}
	if err := m.secrets.Set(secretRefresh, client.refreshToken); err != nil {
		return SyncStatus{}, err
	}
	m.wireTokens(client)
	client.onTokens(client.accessToken, client.refreshToken, client.expiresAt)
	_ = m.st.SetSetting(metaTokenExpiry, fmt.Sprintf("%d", client.expiresAt.Unix()))
	_ = m.st.SetSyncMeta(metaLastSeq, "0")
	_ = m.st.SetSyncMeta(metaLastError, "")
	_ = m.st.SetSetting(setConnected, "1")

	m.mu.Lock()
	m.url = baseURL
	m.email = email
	m.userID = userID
	m.key = key
	m.client = client
	m.lastError = ""
	m.applyStoreContextLocked()
	m.mu.Unlock()

	m.requestSync()
	return m.Status(), nil
}

func (m *Manager) fetchWorkspace(client *apiClient, userID string) (workspaceRow, bool, error) {
	q := url.Values{}
	q.Set("user_id", "eq."+userID)
	q.Set("select", "user_id,kdf_salt,verifier")
	data, err := client.rest("GET", "/rest/v1/keyroute_workspaces", q, nil, "")
	if err != nil {
		return workspaceRow{}, false, err
	}
	var rows []workspaceRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return workspaceRow{}, false, fmt.Errorf("parse Supabase workspace: %w", err)
	}
	if len(rows) == 0 {
		return workspaceRow{}, false, nil
	}
	return rows[0], true, nil
}

// Disconnect stops syncing and clears saved Supabase credentials from this PC.
func (m *Manager) Disconnect() error {
	m.syncMu.Lock()
	defer m.syncMu.Unlock()
	m.connectMu.Lock()
	defer m.connectMu.Unlock()
	if _, err := m.leaveSession(false); err != nil {
		_ = err
	}
	_ = m.st.SetSetting(setConnected, "0")
	_ = m.st.SetSetting(setUserID, "")
	_ = m.st.SetSetting(setSalt, "")
	_ = m.st.SetSetting(metaTokenExpiry, "")
	_ = m.st.SetSetting(setSessionID, "")
	_ = m.st.SetSetting(setSessionCode, "")
	_ = m.st.SetSetting(setSessionName, "")
	_ = m.st.SetSetting(setSessionMax, "0")
	_ = m.st.SetSyncMeta(metaLastSeq, "0")
	_ = m.st.SetSyncMeta(metaLastError, "")
	_ = m.secrets.Delete(secretAccess)
	_ = m.secrets.Delete(secretRefresh)
	_ = m.secrets.Delete(secretPassphrase)

	m.mu.Lock()
	m.client = nil
	m.key = nil
	m.userID = ""
	m.lastError = ""
	m.applyStoreContextLocked()
	m.mu.Unlock()
	return nil
}

// TriggerSync asks the background loop to run a sync cycle soon. It is a
// no-op when sync is not connected.
func (m *Manager) TriggerSync() {
	if m.Configured() {
		m.requestSync()
	}
}

// WipeCloudRecords marks every remote record for this account as deleted.
// Remote clients remove them on their next pull. RLS scopes the update to the
// signed-in user.
func (m *Manager) WipeCloudRecords() error {
	if !m.Configured() {
		return errors.New("Supabase sync is not connected")
	}
	m.mu.RLock()
	client := m.client
	userID := m.userID
	m.mu.RUnlock()
	if client == nil || userID == "" {
		return errors.New("Supabase sync is not connected")
	}
	q := url.Values{}
	q.Set("user_id", "eq."+userID)
	q.Set("deleted", "eq.false")
	body := map[string]any{
		"deleted":    true,
		"payload":    map[string]any{},
		"updated_at": nowStored(),
	}
	_, err := client.rest("PATCH", "/rest/v1/keyroute_records", q, body, "return=minimal")
	return err
}

// Reload re-reads sync state from the store after an external reset.
func (m *Manager) Reload() {
	m.mu.Lock()
	m.client = nil
	m.key = nil
	m.url = ""
	m.email = ""
	m.userID = ""
	m.lastSyncAt = ""
	m.lastAttemptAt = ""
	m.lastError = ""
	m.mu.Unlock()
	m.initDevice()
	m.loadState()
}

// ---------------------------------------------------------------------------
// Session rooms
// ---------------------------------------------------------------------------

func (m *Manager) activeSession() *SessionInfo {
	id := m.setting(setSessionID)
	if id == "" {
		return nil
	}
	maxDevices, _ := parseInt(m.setting(setSessionMax))
	return &SessionInfo{
		ID:         id,
		Code:       m.setting(setSessionCode),
		Name:       m.setting(setSessionName),
		MaxDevices: maxDevices,
		Status:     "active",
	}
}

func (m *Manager) saveActiveSession(s SessionInfo) {
	_ = m.st.SetSetting(setSessionID, s.ID)
	_ = m.st.SetSetting(setSessionCode, s.Code)
	_ = m.st.SetSetting(setSessionName, s.Name)
	_ = m.st.SetSetting(setSessionMax, fmt.Sprintf("%d", s.MaxDevices))
	m.mu.Lock()
	m.applyStoreContextLocked()
	m.mu.Unlock()
	m.requestSync()
}

func (m *Manager) clearActiveSession() {
	_ = m.st.SetSetting(setSessionID, "")
	_ = m.st.SetSetting(setSessionCode, "")
	_ = m.st.SetSetting(setSessionName, "")
	_ = m.st.SetSetting(setSessionMax, "0")
	m.mu.Lock()
	m.applyStoreContextLocked()
	m.mu.Unlock()
}

type sessionRow struct {
	ID         string `json:"id"`
	Code       string `json:"code"`
	Name       string `json:"name"`
	MaxDevices int    `json:"max_devices"`
	Status     string `json:"status"`
	CreatedAt  string `json:"created_at"`
	ClosedAt   string `json:"closed_at"`
}

func decodeSessionRPC(data []byte) (sessionRow, error) {
	var row sessionRow
	trimmed := strings.TrimSpace(string(data))
	if trimmed == "" {
		return row, errors.New("Supabase returned an empty session response")
	}
	if strings.HasPrefix(trimmed, "[") {
		var rows []sessionRow
		if err := json.Unmarshal(data, &rows); err != nil {
			return row, err
		}
		if len(rows) == 0 {
			return row, errors.New("Supabase returned no session")
		}
		return rows[0], nil
	}
	if err := json.Unmarshal(data, &row); err != nil {
		return row, err
	}
	return row, nil
}

func randomSessionCode() string {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, 8)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(alphabet))))
		if err != nil {
			b[i] = alphabet[i%len(alphabet)]
			continue
		}
		b[i] = alphabet[n.Int64()]
	}
	return string(b)
}

// CreateSession starts a named sync session room and joins this PC to it.
func (m *Manager) CreateSession(name string, maxDevices int) (SessionInfo, error) {
	if !m.Configured() {
		return SessionInfo{}, errors.New("connect Supabase sync first")
	}
	if m.activeSession() != nil {
		return SessionInfo{}, errors.New("leave or close the current session first")
	}
	if maxDevices < 1 || maxDevices > 16 {
		return SessionInfo{}, errors.New("session PC limit must be between 1 and 16")
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "Sync session"
	}
	m.mu.RLock()
	client := m.client
	deviceID, deviceName := m.deviceID, m.deviceName
	m.mu.RUnlock()
	var lastErr error
	for attempt := 0; attempt < 4; attempt++ {
		code := randomSessionCode()
		body := map[string]any{
			"p_name":        name,
			"p_code":        code,
			"p_max_devices": maxDevices,
			"p_device_id":   deviceID,
			"p_device_name": deviceName,
		}
		data, err := client.rest("POST", "/rest/v1/rpc/keyroute_create_session", nil, body, "")
		if err != nil {
			lastErr = err
			if strings.Contains(strings.ToLower(err.Error()), "code already in use") {
				continue
			}
			return SessionInfo{}, err
		}
		row, err := decodeSessionRPC(data)
		if err != nil {
			return SessionInfo{}, err
		}
		info := SessionInfo{
			ID: row.ID, Code: row.Code, Name: row.Name, MaxDevices: row.MaxDevices,
			Status: row.Status, CreatedAt: row.CreatedAt,
			Members: []SessionMember{{DeviceID: deviceID, DeviceName: deviceName, Active: true, IsThisPC: true}},
		}
		m.saveActiveSession(info)
		return info, nil
	}
	return SessionInfo{}, lastErr
}

// JoinSession joins an existing active session by its code. Supabase enforces
// the PC limit atomically so a 2-PC session never accepts a third PC.
func (m *Manager) JoinSession(code string) (SessionInfo, error) {
	if !m.Configured() {
		return SessionInfo{}, errors.New("connect Supabase sync first")
	}
	if m.activeSession() != nil {
		return SessionInfo{}, errors.New("leave or close the current session first")
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return SessionInfo{}, errors.New("session code is required")
	}
	m.mu.RLock()
	client := m.client
	deviceID, deviceName := m.deviceID, m.deviceName
	m.mu.RUnlock()
	body := map[string]any{
		"p_code":        code,
		"p_device_id":   deviceID,
		"p_device_name": deviceName,
	}
	data, err := client.rest("POST", "/rest/v1/rpc/keyroute_join_session", nil, body, "")
	if err != nil {
		return SessionInfo{}, err
	}
	row, err := decodeSessionRPC(data)
	if err != nil {
		return SessionInfo{}, err
	}
	info := SessionInfo{
		ID: row.ID, Code: row.Code, Name: row.Name, MaxDevices: row.MaxDevices,
		Status: row.Status, CreatedAt: row.CreatedAt,
		Members: []SessionMember{{DeviceID: deviceID, DeviceName: deviceName, Active: true, IsThisPC: true}},
	}
	m.saveActiveSession(info)
	return info, nil
}

// LeaveSession frees this PC's slot. When the last member leaves, Supabase
// closes the session automatically.
func (m *Manager) LeaveSession() error {
	_, err := m.leaveSession(true)
	return err
}

func (m *Manager) leaveSession(remote bool) (bool, error) {
	sess := m.activeSession()
	if sess == nil {
		return false, nil
	}
	if remote && m.Configured() {
		m.mu.RLock()
		client := m.client
		deviceID := m.deviceID
		m.mu.RUnlock()
		body := map[string]any{"p_session_id": sess.ID, "p_device_id": deviceID}
		if _, err := client.rest("POST", "/rest/v1/rpc/keyroute_leave_session", nil, body, ""); err != nil {
			low := strings.ToLower(err.Error())
			if !strings.Contains(low, "not found") && !strings.Contains(low, "closed") {
				return false, err
			}
		}
	}
	m.clearActiveSession()
	return true, nil
}

// CloseSession closes the session for every member and clears this PC's slot.
func (m *Manager) CloseSession() error {
	sess := m.activeSession()
	if sess == nil {
		return errors.New("no active sync session")
	}
	if !m.Configured() {
		return errors.New("connect Supabase sync first")
	}
	m.mu.RLock()
	client := m.client
	m.mu.RUnlock()
	body := map[string]any{"p_session_id": sess.ID}
	if _, err := client.rest("POST", "/rest/v1/rpc/keyroute_close_session", nil, body, ""); err != nil {
		low := strings.ToLower(err.Error())
		if !strings.Contains(low, "not found") && !strings.Contains(low, "closed") {
			return err
		}
	}
	m.clearActiveSession()
	m.requestSync()
	return nil
}

type sessionMemberRow struct {
	DeviceID   string  `json:"device_id"`
	DeviceName string  `json:"device_name"`
	JoinedAt   string  `json:"joined_at"`
	LeftAt     *string `json:"left_at"`
}

// SessionMembers lists the PCs that joined the active session.
func (m *Manager) SessionMembers() ([]SessionMember, error) {
	sess := m.activeSession()
	if sess == nil {
		return []SessionMember{}, nil
	}
	m.mu.RLock()
	client := m.client
	m.mu.RUnlock()
	if client == nil {
		return []SessionMember{}, nil
	}
	q := url.Values{}
	q.Set("session_id", "eq."+sess.ID)
	q.Set("select", "device_id,device_name,joined_at,left_at")
	q.Set("order", "joined_at.asc")
	data, err := client.rest("GET", "/rest/v1/keyroute_session_members", q, nil, "")
	if err != nil {
		return nil, err
	}
	var rows []sessionMemberRow
	if err := json.Unmarshal(data, &rows); err != nil {
		return nil, err
	}
	deviceID := m.DeviceID()
	out := make([]SessionMember, 0, len(rows))
	for _, r := range rows {
		left := ""
		if r.LeftAt != nil {
			left = *r.LeftAt
		}
		out = append(out, SessionMember{
			DeviceID: r.DeviceID, DeviceName: r.DeviceName, JoinedAt: r.JoinedAt, LeftAt: left,
			Active: left == "", IsThisPC: r.DeviceID == deviceID,
		})
	}
	return out, nil
}

// refreshSessionState checks whether another PC closed the active session.
func (m *Manager) refreshSessionState() {
	sess := m.activeSession()
	if sess == nil || !m.Configured() {
		return
	}
	m.mu.RLock()
	client := m.client
	m.mu.RUnlock()
	q := url.Values{}
	q.Set("id", "eq."+sess.ID)
	q.Set("select", "id,status,max_devices,name,code,created_at,closed_at")
	data, err := client.rest("GET", "/rest/v1/keyroute_sessions", q, nil, "")
	if err != nil {
		return
	}
	var rows []sessionRow
	if json.Unmarshal(data, &rows) != nil {
		return
	}
	if len(rows) == 0 || rows[0].Status != "active" {
		m.clearActiveSession()
	}
}

// SetDeviceName renames this PC for sync attribution and future session joins.
func (m *Manager) SetDeviceName(name string) error {
	name = strings.TrimSpace(name)
	if name == "" {
		return errors.New("device name cannot be empty")
	}
	if len(name) > 80 {
		name = name[:80]
	}
	if err := m.st.SetSetting(setDeviceName, name); err != nil {
		return err
	}
	m.mu.Lock()
	m.deviceName = name
	m.applyStoreContextLocked()
	m.mu.Unlock()
	return nil
}

// DeviceID returns this PC's stable sync device ID.
func (m *Manager) DeviceID() string {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.deviceID
}

// ---------------------------------------------------------------------------
// Status
// ---------------------------------------------------------------------------

// Status returns the current sync state for the UI.
func (m *Manager) Status() SyncStatus {
	m.mu.RLock()
	st := SyncStatus{
		Configured:    m.configuredLocked(),
		Syncing:       m.syncing,
		URL:           m.url,
		Email:         m.email,
		UserID:        m.userID,
		DeviceID:      m.deviceID,
		DeviceName:    m.deviceName,
		LastSyncAt:    m.lastSyncAt,
		LastAttemptAt: m.lastAttemptAt,
		LastError:     m.lastError,
	}
	sessionID := ""
	if sess := m.activeSession(); sess != nil {
		st.Session = sess
		sessionID = sess.ID
	}
	m.mu.RUnlock()
	st.PendingChanges = m.st.SyncPendingCount()
	if st.Configured {
		if byDevice, err := m.st.UsageByDevice(""); err == nil {
			st.LifetimeByDevice = byDevice
		}
		if sessionID != "" {
			if sessionUsage, err := m.st.UsageByDevice(sessionID); err == nil {
				st.SessionUsage = sessionUsage
			}
		}
	}
	return st
}
