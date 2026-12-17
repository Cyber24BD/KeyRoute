package sync

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"keyroute/internal/secrets"
	"keyroute/internal/store"
)

// ---------------------------------------------------------------------------
// Crypto
// ---------------------------------------------------------------------------

func TestSealOpenAndVerifier(t *testing.T) {
	salt, err := newSalt()
	if err != nil {
		t.Fatal(err)
	}
	key, err := deriveKey("correct horse battery", salt)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := sealString(key, "sk-super-secret")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(sealed, sealPrefix) || strings.Contains(sealed, "sk-super-secret") {
		t.Fatalf("sealed value did not look encrypted: %q", sealed)
	}
	plain, err := openString(key, sealed)
	if err != nil || plain != "sk-super-secret" {
		t.Fatalf("open = %q, %v", plain, err)
	}
	wrong, _ := deriveKey("wrong passphrase", salt)
	if _, err := openString(wrong, sealed); err == nil {
		t.Fatal("wrong key decrypted sealed secret")
	}
	verifier, err := makeVerifier(key)
	if err != nil {
		t.Fatal(err)
	}
	if !checkVerifier(key, verifier) {
		t.Fatal("verifier rejected correct key")
	}
	if checkVerifier(wrong, verifier) {
		t.Fatal("verifier accepted wrong key")
	}
}

// ---------------------------------------------------------------------------
// Fake Supabase REST server
// ---------------------------------------------------------------------------

type fakeSupabase struct {
	mu         sync.Mutex
	users      map[string]string // email -> password
	workspaces map[string]workspaceRow
	records    map[string]*remoteRecord
	pushed     int
}

func newFakeSupabase() *fakeSupabase {
	return &fakeSupabase{
		users:      map[string]string{"user@example.com": "hunter2!"},
		workspaces: map[string]workspaceRow{},
		records:    map[string]*remoteRecord{},
	}
}

func (f *fakeSupabase) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/auth/v1/token", func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		_ = json.NewDecoder(r.Body).Decode(&body)
		if r.URL.Query().Get("grant_type") == "password" {
			if f.users[body["email"]] != body["password"] {
				w.WriteHeader(http.StatusBadRequest)
				_, _ = w.Write([]byte(`{"error":"invalid_grant","error_description":"Invalid login credentials"}`))
				return
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token":  "access-token",
			"refresh_token": "refresh-token",
			"expires_in":    3600,
			"user":          map[string]any{"id": "11111111-1111-4111-8111-111111111111"},
		})
	})
	mux.HandleFunc("/rest/v1/keyroute_workspaces", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodGet {
			uid := strings.TrimPrefix(r.URL.Query().Get("user_id"), "eq.")
			ws, ok := f.workspaces[uid]
			if !ok {
				_, _ = w.Write([]byte(`[]`))
				return
			}
			_ = json.NewEncoder(w).Encode([]workspaceRow{ws})
			return
		}
		var rows []workspaceRow
		_ = json.NewDecoder(r.Body).Decode(&rows)
		for _, row := range rows {
			f.workspaces[row.UserID] = row
		}
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("/rest/v1/keyroute_records", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method == http.MethodPatch {
			var body struct {
				Deleted   bool            `json:"deleted"`
				Payload   json.RawMessage `json:"payload"`
				UpdatedAt string          `json:"updated_at"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			maxSeq := int64(0)
			for _, rec := range f.records {
				if rec.Seq > maxSeq {
					maxSeq = rec.Seq
				}
			}
			for _, rec := range f.records {
				if rec.Deleted {
					continue
				}
				maxSeq++
				rec.Deleted = body.Deleted
				rec.Payload = append(json.RawMessage(nil), body.Payload...)
				rec.UpdatedAt = normalizeTime(body.UpdatedAt)
				rec.Seq = maxSeq
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		cursor := int64(0)
		if raw := r.URL.Query().Get("seq"); strings.HasPrefix(raw, "gt.") {
			cursor, _ = parseInt64(strings.TrimPrefix(raw, "gt."))
		}
		var out []remoteRecord
		for _, rec := range f.records {
			if rec.Seq > cursor {
				out = append(out, *rec)
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Seq < out[j].Seq })
		_ = json.NewEncoder(w).Encode(out)
	})
	mux.HandleFunc("/rest/v1/rpc/keyroute_push_records", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var body struct {
			Records []struct {
				Collection   string          `json:"collection"`
				RecordID     string          `json:"record_id"`
				Payload      json.RawMessage `json:"payload"`
				UpdatedAt    string          `json:"updated_at"`
				Deleted      bool            `json:"deleted"`
				OriginDevice string          `json:"origin_device"`
			} `json:"p_records"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		maxSeq := int64(0)
		for _, rec := range f.records {
			if rec.Seq > maxSeq {
				maxSeq = rec.Seq
			}
		}
		for _, in := range body.Records {
			key := in.Collection + "|" + in.RecordID
			incomingTS := normalizeTime(in.UpdatedAt)
			if existing := f.records[key]; existing != nil {
				newer := remoteNewer(incomingTS, existing.UpdatedAt)
				equalTombstone := !newer && !remoteNewer(existing.UpdatedAt, incomingTS) && !existing.Deleted && in.Deleted
				if !newer && !equalTombstone {
					continue
				}
				existing.Payload = append(json.RawMessage(nil), in.Payload...)
				existing.UpdatedAt = incomingTS
				existing.Deleted = in.Deleted
				existing.OriginDevice = in.OriginDevice
				maxSeq++
				existing.Seq = maxSeq
				f.pushed++
				continue
			}
			maxSeq++
			f.records[key] = &remoteRecord{
				Seq:          maxSeq,
				Collection:   in.Collection,
				RecordID:     in.RecordID,
				Payload:      append(json.RawMessage(nil), in.Payload...),
				UpdatedAt:    incomingTS,
				Deleted:      in.Deleted,
				OriginDevice: in.OriginDevice,
			}
			f.pushed++
		}
		w.WriteHeader(http.StatusNoContent)
	})
	return mux
}

func (f *fakeSupabase) count(collection string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, rec := range f.records {
		if rec.Collection == collection && !rec.Deleted {
			n++
		}
	}
	return n
}

func newTestManager(t *testing.T, serverURL string, connect bool) *Manager {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	secretMgr := secrets.NewManager(filepath.Join(dir, "secrets.json"))
	m := NewManager(st, secretMgr)
	if connect {
		if _, err := m.Connect(ConnectInput{
			URL:        serverURL,
			AnonKey:    "anon-key",
			Email:      "user@example.com",
			Password:   "hunter2!",
			Passphrase: "sync-passphrase-123",
		}); err != nil {
			t.Fatalf("connect: %v", err)
		}
	}
	return m
}

func TestEndToEndSyncMergeIdempotencyAndDeletes(t *testing.T) {
	fake := newFakeSupabase()
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	a := newTestManager(t, srv.URL, true)
	if err := a.SetDeviceName("PC-A"); err != nil {
		t.Fatal(err)
	}

	// Seed PC-A with config, secrets and usage.
	keyRef := secrets.NewRef()
	if err := a.secrets.Set(keyRef, "sk-provider-secret"); err != nil {
		t.Fatal(err)
	}
	provider := &store.Provider{Name: "OpenAI", Protocol: "openai", BaseURL: "https://api.example/v1", KeyRef: keyRef, Enabled: true, Notes: "initial"}
	if err := a.st.CreateProvider(provider); err != nil {
		t.Fatal(err)
	}
	model := &store.Model{ProviderID: provider.ID, UpstreamModelID: "gpt-test", DisplayName: "GPT Test", Enabled: true, SupportsTools: true, InputPrice: 1, OutputPrice: 2}
	if err := a.st.CreateModel(model); err != nil {
		t.Fatal(err)
	}
	localKeyRef := secrets.NewRef()
	if err := a.secrets.Set(localKeyRef, "kr-local-secret"); err != nil {
		t.Fatal(err)
	}
	apiKey := &store.APIKey{Name: "OpenCode", Prefix: "kr_abc", KeyRef: localKeyRef, Enabled: true}
	if err := a.st.CreateAPIKey(apiKey); err != nil {
		t.Fatal(err)
	}
	project := &store.Project{Name: "Proj", Folder: `C:\proj`, APIKeyID: apiKey.ID}
	if err := a.st.CreateProject(project); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SetSetting("theme", "dark"); err != nil {
		t.Fatal(err)
	}
	evA := &store.UsageEvent{RequestID: "req-a", ProviderID: provider.ID, ModelID: model.ID, TotalTokens: 100, PromptTokens: 60, CompletionTokens: 40, Status: "success", CreatedAt: "2026-12-17T10:00:00Z"}
	if err := a.st.InsertUsageEvent(evA); err != nil {
		t.Fatal(err)
	}
	if err := a.st.InsertRoutingAttempt(&store.RoutingAttempt{RequestID: "req-a", AttemptIndex: 1, ProviderID: provider.ID, ModelID: model.ID, Status: "success"}); err != nil {
		t.Fatal(err)
	}

	res, err := a.SyncNow()
	if err != nil {
		t.Fatalf("A sync: %v", err)
	}
	if res.Pushed == 0 {
		t.Fatal("expected PC-A to push records")
	}
	if got := a.st.SyncPendingCount(); got != 0 {
		t.Fatalf("PC-A pending after sync = %d, want 0", got)
	}

	// PC-B joins the same account and pulls everything.
	b := newTestManager(t, srv.URL, true)
	if err := b.SetDeviceName("PC-B"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatalf("B sync: %v", err)
	}
	providers, err := b.st.ListProviders()
	if err != nil || len(providers) != 1 {
		t.Fatalf("B providers = %d, %v", len(providers), err)
	}
	if providers[0].Name != "OpenAI" || providers[0].Notes != "initial" || !providers[0].HasKey {
		t.Fatalf("B provider not synced: %+v", providers[0])
	}
	gotKey, err := b.secrets.Get(providers[0].KeyRef)
	if err != nil || gotKey != "sk-provider-secret" {
		t.Fatalf("B provider secret = %q, %v", gotKey, err)
	}
	models, _ := b.st.ListModels(0)
	if len(models) != 1 || models[0].UpstreamModelID != "gpt-test" {
		t.Fatalf("B models = %+v", models)
	}
	keys, _ := b.st.ListAPIKeys()
	if len(keys) != 1 || keys[0].Name != "OpenCode" {
		t.Fatalf("B api keys = %+v", keys)
	}
	if got, err := b.secrets.Get(keys[0].KeyRef); err != nil || got != "kr-local-secret" {
		t.Fatalf("B api key secret = %q, %v", got, err)
	}
	projects, _ := b.st.ListProjects()
	if len(projects) != 1 || projects[0].Name != "Proj" || projects[0].APIKeyID != keys[0].ID {
		t.Fatalf("B projects = %+v", projects)
	}
	if v, ok, _ := b.st.GetSetting("theme"); !ok || v != "dark" {
		t.Fatalf("B theme = %q %v", v, ok)
	}
	if bm, _ := b.st.GetModel(models[0].ID); bm.ProviderID != providers[0].ID {
		t.Fatalf("B model not remapped to B provider id: %+v", bm)
	}
	if totals, _ := b.st.Totals(); totals.Requests != 1 || totals.TotalTokens != 100 {
		t.Fatalf("B totals = %+v", totals)
	}
	byDev, _ := b.st.UsageByDevice("")
	if len(byDev) != 1 || byDev[0].TotalTokens != 100 {
		t.Fatalf("B usage by device = %+v", byDev)
	}

	// PC-B records session-tagged usage and syncs back.
	b.st.SetSyncContext(store.SyncContext{DeviceID: b.DeviceID(), DeviceName: "PC-B", SessionID: "session-1"})
	evB := &store.UsageEvent{RequestID: "req-b", TotalTokens: 50, PromptTokens: 20, CompletionTokens: 30, Status: "success", CreatedAt: "2026-12-17T11:00:00Z", SessionID: "session-1"}
	if err := b.st.InsertUsageEvent(evB); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatalf("B sync 2: %v", err)
	}
	if _, err := a.SyncNow(); err != nil {
		t.Fatalf("A sync 2: %v", err)
	}
	if totals, _ := a.st.Totals(); totals.Requests != 2 || totals.TotalTokens != 150 {
		t.Fatalf("A totals after B usage = %+v", totals)
	}
	byDev, _ = a.st.UsageByDevice("")
	if len(byDev) != 2 {
		t.Fatalf("A usage by device = %+v", byDev)
	}
	sessionUsage, _ := a.st.UsageByDevice("session-1")
	if len(sessionUsage) != 1 || sessionUsage[0].TotalTokens != 50 {
		t.Fatalf("A session usage = %+v", sessionUsage)
	}

	// Repeated syncs must be idempotent and never double count.
	for i := 0; i < 3; i++ {
		if _, err := a.SyncNow(); err != nil {
			t.Fatalf("A idempotent sync %d: %v", i, err)
		}
		if _, err := b.SyncNow(); err != nil {
			t.Fatalf("B idempotent sync %d: %v", i, err)
		}
	}
	if totals, _ := a.st.Totals(); totals.Requests != 2 || totals.TotalTokens != 150 {
		t.Fatalf("A totals after repeated syncs = %+v", totals)
	}
	if totals, _ := b.st.Totals(); totals.Requests != 2 || totals.TotalTokens != 150 {
		t.Fatalf("B totals after repeated syncs = %+v", totals)
	}
	if got := fake.count(cUsageEvent); got != 2 {
		t.Fatalf("remote usage event count = %d, want 2", got)
	}

	// Last-write-wins update propagates.
	bp, err := b.st.ListProviders()
	if err != nil || len(bp) == 0 {
		t.Fatal("B provider missing")
	}
	bProvider := bp[0]
	bProvider.Notes = "updated on B"
	if err := b.st.UpdateProvider(&bProvider); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	ap, _ := a.st.ListProviders()
	if len(ap) != 1 || ap[0].Notes != "updated on B" {
		t.Fatalf("A provider after LWW update = %+v", ap)
	}

	// Soft delete on A propagates to B; usage keeps lifetime totals.
	if err := a.st.DeleteModel(models[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if bm, _ := b.st.ListModels(0); len(bm) != 0 {
		t.Fatalf("B models after remote delete = %+v", bm)
	}
	if totals, _ := b.st.Totals(); totals.TotalTokens != 150 {
		t.Fatalf("usage totals changed after model delete: %+v", totals)
	}
}

func TestCleanupTombstonesPropagateToOtherPCs(t *testing.T) {
	fake := newFakeSupabase()
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()

	a := newTestManager(t, srv.URL, true)
	if err := a.SetDeviceName("PC-A"); err != nil {
		t.Fatal(err)
	}
	provider := &store.Provider{Name: "OpenAI", Protocol: "openai", BaseURL: "https://api.example/v1", Enabled: true}
	if err := a.st.CreateProvider(provider); err != nil {
		t.Fatal(err)
	}
	ev := &store.UsageEvent{RequestID: "clean-req-1", ProviderID: provider.ID, RequestedModel: "auto", Status: "success", TotalTokens: 70, PromptTokens: 70}
	if err := a.st.InsertUsageEvent(ev); err != nil {
		t.Fatal(err)
	}
	if err := a.st.InsertRoutingAttempt(&store.RoutingAttempt{RequestID: "clean-req-1", AttemptIndex: 1, ProviderID: provider.ID, Status: "success"}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}

	b := newTestManager(t, srv.URL, true)
	if err := b.SetDeviceName("PC-B"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if totals, _ := b.st.Totals(); totals.TotalTokens != 70 {
		t.Fatalf("B totals before cleanup = %+v", totals)
	}

	// PC-A cleans usage history: the tombstones must remove usage, logs and
	// attempts on PC-B too (append-only history has no local edits).
	if _, err := a.st.Cleanup(store.CleanupSelection{Usage: true, Logs: true, Attempts: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := a.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatal(err)
	}
	if totals, _ := b.st.Totals(); totals.Requests != 0 || totals.TotalTokens != 0 {
		t.Fatalf("B totals after remote cleanup = %+v", totals)
	}
	if page, _ := b.st.ListRequestLogs(0, 10); len(page.Items) != 0 {
		t.Fatalf("B logs after remote cleanup = %+v", page.Items)
	}
	if attempts, _ := b.st.ListRoutingAttempts("clean-req-1"); len(attempts) != 0 {
		t.Fatalf("B attempts after remote cleanup = %+v", attempts)
	}
	for _, coll := range []string{cUsageEvent, cRequestLog, cRoutingAttempt} {
		if got := fake.count(coll); got != 0 {
			t.Fatalf("remote %s count after cleanup = %d, want 0", coll, got)
		}
	}

	// Cloud-wide wipe marks all remaining records deleted; PC-B clears its
	// provider on the next pull.
	if err := a.WipeCloudRecords(); err != nil {
		t.Fatalf("wipe cloud: %v", err)
	}
	if _, err := b.SyncNow(); err != nil {
		t.Fatalf("B sync after wipe: %v", err)
	}
	if provs, _ := b.st.ListProviders(); len(provs) != 0 {
		t.Fatalf("B providers after cloud wipe = %+v", provs)
	}
	if got := fake.count(cProvider); got != 0 {
		t.Fatalf("remote provider count after wipe = %d, want 0", got)
	}
}

func TestConnectRejectsWrongPassphrase(t *testing.T) {
	fake := newFakeSupabase()
	srv := httptest.NewServer(fake.handler())
	defer srv.Close()
	_ = newTestManager(t, srv.URL, true)

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	m := NewManager(st, secrets.NewManager(filepath.Join(dir, "secrets.json")))
	_, err = m.Connect(ConnectInput{
		URL:        srv.URL,
		AnonKey:    "anon-key",
		Email:      "user@example.com",
		Password:   "hunter2!",
		Passphrase: "different-passphrase",
	})
	if err == nil || !strings.Contains(err.Error(), "passphrase is incorrect") {
		t.Fatalf("expected wrong passphrase error, got %v", err)
	}
	if m.Configured() {
		t.Fatal("manager should not be configured after failed passphrase")
	}
	// Bad credentials should surface a useful auth error.
	_, err = m.Connect(ConnectInput{
		URL:        srv.URL,
		AnonKey:    "anon-key",
		Email:      "user@example.com",
		Password:   "wrong",
		Passphrase: "sync-passphrase-123",
	})
	if err == nil || !strings.Contains(err.Error(), "Invalid login credentials") {
		t.Fatalf("expected login error, got %v", err)
	}
}

func TestParseTimeFormats(t *testing.T) {
	cases := []string{
		"2026-12-17T10:00:00Z",
		"2026-12-17T10:00:00.123456Z",
		"2026-12-17T10:00:00.123456+00:00",
		"2026-12-17 10:00:00+00",
	}
	for _, in := range cases {
		if _, err := parseTime(in); err != nil {
			t.Fatalf("parseTime(%q): %v", in, err)
		}
	}
	if remoteNewer("2026-12-17T10:00:00Z", "2026-12-17T10:00:01Z") {
		t.Fatal("older timestamp reported newer")
	}
	if !remoteNewer("2026-12-17T10:00:00.5Z", "2026-12-17T10:00:00Z") {
		t.Fatal("fractional newer timestamp not detected")
	}
	_ = fmt.Sprint(time.Now())
}
