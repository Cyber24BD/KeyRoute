package backup

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"keyroute/internal/store"
)

type memSecrets struct {
	mu        sync.Mutex
	data      map[string]string
	failAfter int // when >0, Set fails once this many Sets have succeeded
	sets      int
}

func newMemSecrets() *memSecrets {
	return &memSecrets{data: map[string]string{}}
}

func (s *memSecrets) Get(ref string) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	v, ok := s.data[ref]
	if !ok {
		return "", errors.New("secret not found")
	}
	return v, nil
}

func (s *memSecrets) Set(ref, secret string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failAfter > 0 && s.sets >= s.failAfter {
		return errors.New("secret store failure")
	}
	s.sets++
	s.data[ref] = secret
	return nil
}

func (s *memSecrets) Delete(ref string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, ref)
	return nil
}

func (s *memSecrets) len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data)
}

func openTestStore(t *testing.T) *store.Store {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "keyroute-test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

type seedResult struct {
	provider   store.Provider
	model      store.Model
	apiKey     store.APIKey
	rawAPIKey  string
	rawProvKey string
	project    store.Project
}

func seedSource(t *testing.T, st *store.Store, sec *memSecrets) seedResult {
	t.Helper()
	out := seedResult{rawProvKey: "sk-provider-source-123", rawAPIKey: "kr_local_0123456789abcdefghij"}
	provRef := "provider_ref_1"
	if err := sec.Set(provRef, out.rawProvKey); err != nil {
		t.Fatalf("set provider secret: %v", err)
	}
	p := store.Provider{
		Name: "Source Provider", Protocol: "openai", BaseURL: "https://api.source.example/v1",
		KeyRef: provRef, Account: "acct-1", Tag: "primary", Enabled: true, Notes: "hello",
	}
	if err := st.CreateProvider(&p); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	out.provider = p

	m := store.Model{
		ProviderID: p.ID, UpstreamModelID: "source-model-1", DisplayName: "Source Model",
		Enabled: true, SupportsVision: true, SupportsThinking: true, SupportsTools: true,
		ThinkingLevel: "high", ContextLimit: 128000, OutputLimit: 8192,
		InputPrice: 1.5, OutputPrice: 4.5, CacheReadPrice: 0.5, CacheWritePrice: 1.0,
		Currency: "USD", MetadataSource: "manual",
	}
	if err := st.CreateModel(&m); err != nil {
		t.Fatalf("create model: %v", err)
	}
	out.model = m

	// A second model in the same provider that should keep its relative order.
	m2 := store.Model{
		ProviderID: p.ID, UpstreamModelID: "source-model-2", DisplayName: "Source Model 2",
		Enabled: true, SupportsTools: true, Currency: "USD", MetadataSource: "manual",
	}
	if err := st.CreateModel(&m2); err != nil {
		t.Fatalf("create model 2: %v", err)
	}

	if err := st.AddCredit(&store.Credit{ProviderID: p.ID, Amount: 25, Currency: "USD", Note: "top up"}); err != nil {
		t.Fatalf("add credit: %v", err)
	}

	keyRef := "apikey_ref_1"
	if err := sec.Set(keyRef, out.rawAPIKey); err != nil {
		t.Fatalf("set api key secret: %v", err)
	}
	k := store.APIKey{Name: "Source Client", Prefix: maskPrefix(out.rawAPIKey), KeyRef: keyRef, Enabled: true}
	if err := st.CreateAPIKey(&k); err != nil {
		t.Fatalf("create api key: %v", err)
	}
	out.apiKey = k

	pr := store.Project{
		Name: "Source Project", Folder: filepath.Join(t.TempDir(), "project"), APIKeyID: k.ID,
		DefaultModel: "auto", ModelIDs: []string{"source-model-1"},
	}
	if err := st.CreateProject(&pr); err != nil {
		t.Fatalf("create project: %v", err)
	}
	out.project = pr

	if err := st.SetSetting("theme", "dark"); err != nil {
		t.Fatalf("set setting: %v", err)
	}

	ev := store.UsageEvent{
		RequestID: "req-source-1", ProviderID: p.ID, ModelID: m.ID, ProviderName: p.Name, ModelName: m.UpstreamModelID,
		RequestedModel: "auto", Endpoint: "/v1/chat/completions", Stream: true,
		PromptTokens: 100, CompletionTokens: 50, CacheReadTokens: 10, ReasoningTokens: 5, TotalTokens: 165,
		UserMessages: 1, AssistantMessages: 1, ToolCalls: 2, CostEstimate: 0.01, Currency: "USD",
		Status: "success", APIKeyID: k.ID, APIKeyName: k.Name, DurationMS: 420,
	}
	if err := st.InsertUsageEvent(&ev); err != nil {
		t.Fatalf("insert usage event: %v", err)
	}
	if err := st.InsertRoutingAttempt(&store.RoutingAttempt{
		RequestID: "req-source-1", AttemptIndex: 0, ProviderID: p.ID, ModelID: m.ID,
		Status: "success", HTTPStatus: 200, Action: "success", ErrorKind: "", DurationMS: 420,
	}); err != nil {
		t.Fatalf("insert attempt: %v", err)
	}
	if err := st.InsertNotification(&store.Notification{
		Kind: "quota", Severity: "warning", Title: "Quota low", Message: "Top up soon",
		ProviderID: p.ID, ModelID: m.ID, Read: false,
	}); err != nil {
		t.Fatalf("insert notification: %v", err)
	}
	return out
}

func newTestManager(st *store.Store, sec *memSecrets) *Manager {
	return NewManager(st, sec, "test-version")
}

func TestExportImportRoundTrip(t *testing.T) {
	srcStore := openTestStore(t)
	srcSecrets := newMemSecrets()
	seed := seedSource(t, srcStore, srcSecrets)

	path := filepath.Join(t.TempDir(), "backup.krbak")
	srcMgr := newTestManager(srcStore, srcSecrets)
	exp, err := srcMgr.Export(path, "correct-horse-battery", AllSections())
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if exp.Bytes == 0 || exp.Counts.Providers != 1 || exp.Counts.Models != 2 || exp.Counts.APIKeys != 1 {
		t.Fatalf("unexpected export result: %+v", exp)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("backup not written: %v", err)
	}

	dstStore := openTestStore(t)
	dstSecrets := newMemSecrets()
	dstMgr := newTestManager(dstStore, dstSecrets)

	preview, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if preview.Token == "" {
		t.Fatal("preview token is empty")
	}
	if preview.Providers.Add != 1 || preview.Models.Add != 2 || preview.APIKeys.Add != 1 {
		t.Fatalf("unexpected preview: %+v", preview)
	}
	if preview.ModelPlacementDefault != "append" {
		t.Fatalf("default placement = %q, want append", preview.ModelPlacementDefault)
	}
	if !preview.SettingsPresent || preview.SettingsNote == "" {
		t.Fatalf("expected settings note, got %+v", preview)
	}

	// Preview must not touch the destination.
	if provs, _ := dstStore.ListProviders(); len(provs) != 0 {
		t.Fatalf("preview created %d providers", len(provs))
	}
	if dstSecrets.len() != 0 {
		t.Fatalf("preview wrote %d secrets", dstSecrets.len())
	}

	res, err := dstMgr.Apply(preview.Token, ImportOptions{Sections: preview.Present, ModelPlacement: "append"})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if res.Summary.Providers != 1 || res.Summary.Models != 2 || res.Summary.Credits != 1 ||
		res.Summary.APIKeys != 1 || res.Summary.Projects != 1 || res.Summary.Usage != 1 ||
		res.Summary.Logs != 1 || res.Summary.Attempts != 1 || res.Summary.Notifications != 1 {
		t.Fatalf("unexpected import summary: %+v", res.Summary)
	}

	provs, err := dstStore.ListProviders()
	if err != nil || len(provs) != 1 {
		t.Fatalf("providers = %v, %v", provs, err)
	}
	if provs[0].Name != seed.provider.Name || provs[0].Account != "acct-1" || provs[0].Tag != "primary" {
		t.Fatalf("provider not imported faithfully: %+v", provs[0])
	}
	gotKey, err := dstSecrets.Get(provs[0].KeyRef)
	if err != nil || gotKey != seed.rawProvKey {
		t.Fatalf("provider secret = %q, %v", gotKey, err)
	}

	models, err := dstStore.ListModels(0)
	if err != nil || len(models) != 2 {
		t.Fatalf("models = %v, %v", models, err)
	}
	if models[0].ProviderID != provs[0].ID || models[0].UpstreamModelID != "source-model-1" {
		t.Fatalf("model not mapped to provider: %+v", models[0])
	}
	if models[0].SupportsVision != true || models[0].ContextLimit != 128000 || models[0].InputPrice != 1.5 {
		t.Fatalf("model fields lost: %+v", models[0])
	}
	if models[0].SortOrder >= models[1].SortOrder {
		t.Fatalf("model order not preserved: %+v", models)
	}

	keys, err := dstStore.ListAPIKeys()
	if err != nil || len(keys) != 1 {
		t.Fatalf("api keys = %v, %v", keys, err)
	}
	gotLocal, err := dstSecrets.Get(keys[0].KeyRef)
	if err != nil || gotLocal != seed.rawAPIKey {
		t.Fatalf("local api key secret = %q, %v", gotLocal, err)
	}

	projects, err := dstStore.ListProjects()
	if err != nil || len(projects) != 1 {
		t.Fatalf("projects = %v, %v", projects, err)
	}
	if projects[0].APIKeyID != keys[0].ID {
		t.Fatalf("project api key not remapped: %+v", projects[0])
	}

	usage, err := dstStore.ListUsageEvents(100)
	if err != nil || len(usage) != 1 {
		t.Fatalf("usage = %v, %v", usage, err)
	}
	if usage[0].ProviderID != provs[0].ID || usage[0].ModelID != models[0].ID || usage[0].APIKeyID != keys[0].ID {
		t.Fatalf("usage IDs not remapped: %+v", usage[0])
	}

	logs, err := dstStore.ListRequestLogs(0, 100)
	if err != nil || len(logs.Items) != 1 {
		t.Fatalf("logs = %v, %v", logs, err)
	}
	attempts, err := dstStore.ListRoutingAttempts("req-source-1")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %v, %v", attempts, err)
	}
	if attempts[0].ProviderID != provs[0].ID || attempts[0].ModelID != models[0].ID {
		t.Fatalf("attempt IDs not remapped: %+v", attempts[0])
	}
	notifs, err := dstStore.ListNotifications(100)
	if err != nil || len(notifs) != 1 {
		t.Fatalf("notifications = %v, %v", notifs, err)
	}
	if notifs[0].ProviderID != provs[0].ID || notifs[0].ModelID != models[0].ID {
		t.Fatalf("notification IDs not remapped: %+v", notifs[0])
	}

	// Settings are never applied on import.
	if v, ok, _ := dstStore.GetSetting("theme"); ok {
		t.Fatalf("import overwrote settings: theme=%q", v)
	}
}

func TestImportIsIdempotentAndSkipsDuplicates(t *testing.T) {
	srcStore := openTestStore(t)
	srcSecrets := newMemSecrets()
	seed := seedSource(t, srcStore, srcSecrets)
	srcMgr := newTestManager(srcStore, srcSecrets)
	path := filepath.Join(t.TempDir(), "backup.krbak")
	if _, err := srcMgr.Export(path, "correct-horse-battery", AllSections()); err != nil {
		t.Fatalf("export: %v", err)
	}

	dstStore := openTestStore(t)
	dstSecrets := newMemSecrets()
	dstMgr := newTestManager(dstStore, dstSecrets)

	// First import.
	p1, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatalf("preview 1: %v", err)
	}
	if _, err := dstMgr.Apply(p1.Token, ImportOptions{Sections: p1.Present, ModelPlacement: "append"}); err != nil {
		t.Fatalf("apply 1: %v", err)
	}

	// Second import of the same file must add nothing.
	p2, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatalf("preview 2: %v", err)
	}
	if p2.Providers.Add != 0 || p2.Providers.Duplicate != 1 {
		t.Fatalf("provider should be duplicate: %+v", p2.Providers)
	}
	if p2.Models.Add != 0 || p2.Models.Duplicate != 2 {
		t.Fatalf("models should be duplicates: %+v", p2.Models)
	}
	if p2.Usage.Add != 0 || p2.Usage.Duplicate != 1 || p2.Logs.Add != 0 || p2.Attempts.Add != 0 || p2.Notifications.Add != 0 {
		t.Fatalf("history should be duplicates: usage=%+v logs=%+v attempts=%+v notifs=%+v",
			p2.Usage, p2.Logs, p2.Attempts, p2.Notifications)
	}
	res2, err := dstMgr.Apply(p2.Token, ImportOptions{Sections: p2.Present, ModelPlacement: "append"})
	if err != nil {
		t.Fatalf("apply 2: %v", err)
	}
	if res2.Summary.Providers != 0 || res2.Summary.Models != 0 || res2.Summary.Usage != 0 ||
		res2.Summary.Credits != 0 || res2.Summary.Projects != 0 || res2.Summary.APIKeys != 0 {
		t.Fatalf("second import added rows: %+v", res2.Summary)
	}
	if res2.Summary.Skipped == 0 {
		t.Fatal("second import should report skipped duplicates")
	}

	// A provider that uses the same base URL but a different API key is NOT a
	// duplicate: the provider identity key is the API key.
	if err := srcSecrets.Set("other_ref", "sk-provider-other-999"); err != nil {
		t.Fatalf("set other provider secret: %v", err)
	}
	second := store.Provider{
		Name: "Source Provider Renamed", Protocol: "openai", BaseURL: seed.provider.BaseURL,
		KeyRef: "other_ref", Enabled: true,
	}
	if err := srcStore.CreateProvider(&second); err != nil {
		t.Fatalf("create second provider: %v", err)
	}
	path2 := filepath.Join(t.TempDir(), "backup2.krbak")
	if _, err := srcMgr.Export(path2, "correct-horse-battery", AllSections()); err != nil {
		t.Fatalf("export 2: %v", err)
	}
	// Rebuild the destination index after the extra provider existed in source:
	// importing into dst should add the new provider (different key) while the
	// original provider is still a duplicate.
	p3, err := dstMgr.Preview(path2, "correct-horse-battery")
	if err != nil {
		t.Fatalf("preview 3: %v", err)
	}
	if p3.Providers.Add != 1 || p3.Providers.Duplicate != 1 {
		t.Fatalf("expected 1 new + 1 duplicate provider, got %+v", p3.Providers)
	}
	res3, err := dstMgr.Apply(p3.Token, ImportOptions{Sections: p3.Present, ModelPlacement: "append"})
	if err != nil {
		t.Fatalf("apply 3: %v", err)
	}
	if res3.Summary.Providers != 1 {
		t.Fatalf("expected 1 added provider, got %+v", res3.Summary)
	}
}

func TestModelPlacementAppendAndTop(t *testing.T) {
	makeSource := func(t *testing.T) (string, *memSecrets) {
		st := openTestStore(t)
		sec := newMemSecrets()
		sec.data["ref"] = "sk-source-key"
		p := store.Provider{Name: "Src", Protocol: "openai", BaseURL: "https://src.example/v1", KeyRef: "ref", Enabled: true}
		if err := st.CreateProvider(&p); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"new-a", "new-b"} {
			m := store.Model{ProviderID: p.ID, UpstreamModelID: id, DisplayName: id, Enabled: true, Currency: "USD"}
			if err := st.CreateModel(&m); err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(t.TempDir(), "models.krbak")
		secs := SectionSelection{Providers: true, Models: true}
		if _, err := NewManager(st, sec, "test").Export(path, "correct-horse-battery", secs); err != nil {
			t.Fatal(err)
		}
		return path, sec
	}
	seedExisting := func(t *testing.T) (*store.Store, *memSecrets) {
		st := openTestStore(t)
		sec := newMemSecrets()
		sec.data["existing_ref"] = "sk-existing-key"
		p := store.Provider{Name: "Existing", Protocol: "openai", BaseURL: "https://existing.example/v1", KeyRef: "existing_ref", Enabled: true}
		if err := st.CreateProvider(&p); err != nil {
			t.Fatal(err)
		}
		for _, id := range []string{"existing-1", "existing-2"} {
			m := store.Model{ProviderID: p.ID, UpstreamModelID: id, DisplayName: id, Enabled: true, Currency: "USD"}
			if err := st.CreateModel(&m); err != nil {
				t.Fatal(err)
			}
		}
		return st, sec
	}

	path, _ := makeSource(t)

	t.Run("append default", func(t *testing.T) {
		st, sec := seedExisting(t)
		mgr := newTestManager(st, sec)
		p, err := mgr.Preview(path, "correct-horse-battery")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mgr.Apply(p.Token, ImportOptions{Sections: p.Present}); err != nil {
			t.Fatal(err)
		}
		models, _ := st.ListModels(0)
		got := make([]string, len(models))
		for i, m := range models {
			got[i] = m.UpstreamModelID
		}
		want := []string{"existing-1", "existing-2", "new-a", "new-b"}
		if len(got) != len(want) {
			t.Fatalf("models = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("models = %v, want %v", got, want)
			}
		}
	})

	t.Run("insert at top", func(t *testing.T) {
		st, sec := seedExisting(t)
		mgr := newTestManager(st, sec)
		p, err := mgr.Preview(path, "correct-horse-battery")
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mgr.Apply(p.Token, ImportOptions{Sections: p.Present, ModelPlacement: "top"}); err != nil {
			t.Fatal(err)
		}
		models, _ := st.ListModels(0)
		got := make([]string, len(models))
		for i, m := range models {
			got[i] = m.UpstreamModelID
		}
		want := []string{"new-a", "new-b", "existing-1", "existing-2"}
		if len(got) != len(want) {
			t.Fatalf("models = %v, want %v", got, want)
		}
		for i := range want {
			if got[i] != want[i] {
				t.Fatalf("models = %v, want %v", got, want)
			}
		}
	})
}

func TestWrongPasswordAndTampering(t *testing.T) {
	st := openTestStore(t)
	sec := newMemSecrets()
	seedSource(t, st, sec)
	mgr := newTestManager(st, sec)
	path := filepath.Join(t.TempDir(), "backup.krbak")
	if _, err := mgr.Export(path, "correct-horse-battery", AllSections()); err != nil {
		t.Fatalf("export: %v", err)
	}

	if _, err := mgr.Preview(path, "wrong-password-123"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("wrong password error = %v, want ErrWrongPassword", err)
	}

	// Tamper with the ciphertext: authentication must fail.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	tampered := append([]byte(nil), raw...)
	tampered[len(tampered)-1] ^= 0xff
	tamperedPath := filepath.Join(t.TempDir(), "tampered.krbak")
	if err := os.WriteFile(tamperedPath, tampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Preview(tamperedPath, "correct-horse-battery"); !errors.Is(err, ErrWrongPassword) {
		t.Fatalf("tampered file error = %v, want ErrWrongPassword", err)
	}

	// Tamper with the authenticated header: must also fail.
	headerTampered := append([]byte(nil), raw...)
	// Flip a byte in the header JSON (after magic + 4 length bytes).
	headerTampered[len(fileMagic)+4+5] ^= 0x01
	headerPath := filepath.Join(t.TempDir(), "header-tampered.krbak")
	if err := os.WriteFile(headerPath, headerTampered, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Preview(headerPath, "correct-horse-battery"); err == nil {
		t.Fatal("tampered header was accepted")
	}

	// Not a backup.
	notBackup := filepath.Join(t.TempDir(), "random.bin")
	if err := os.WriteFile(notBackup, []byte("hello world"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := mgr.Preview(notBackup, "correct-horse-battery"); !errors.Is(err, ErrNotBackup) {
		t.Fatalf("not-backup error = %v, want ErrNotBackup", err)
	}

	// Short password is rejected on export.
	if _, err := mgr.Export(filepath.Join(t.TempDir(), "short.krbak"), "short", AllSections()); err == nil {
		t.Fatal("short password was accepted")
	}
}

func TestPreviewTokenIsSingleUseAndCancel(t *testing.T) {
	st := openTestStore(t)
	sec := newMemSecrets()
	seedSource(t, st, sec)
	mgr := newTestManager(st, sec)
	path := filepath.Join(t.TempDir(), "backup.krbak")
	if _, err := mgr.Export(path, "correct-horse-battery", AllSections()); err != nil {
		t.Fatal(err)
	}
	dst := openTestStore(t)
	dstSec := newMemSecrets()
	dstMgr := newTestManager(dst, dstSec)

	p, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	dstMgr.Cancel(p.Token)
	if _, err := dstMgr.Apply(p.Token, ImportOptions{Sections: p.Present}); err == nil {
		t.Fatal("cancelled token was accepted")
	}

	p2, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := dstMgr.Apply(p2.Token, ImportOptions{Sections: p2.Present}); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if _, err := dstMgr.Apply(p2.Token, ImportOptions{Sections: p2.Present}); err == nil {
		t.Fatal("preview token was reusable")
	}
}

func TestFailedImportRollsBackDatabaseAndSecrets(t *testing.T) {
	srcStore := openTestStore(t)
	srcSecrets := newMemSecrets()
	seedSource(t, srcStore, srcSecrets)
	srcMgr := newTestManager(srcStore, srcSecrets)
	path := filepath.Join(t.TempDir(), "backup.krbak")
	if _, err := srcMgr.Export(path, "correct-horse-battery", AllSections()); err != nil {
		t.Fatal(err)
	}

	dstStore := openTestStore(t)
	dstSecrets := newMemSecrets()
	// Allow the provider key to be stored, then fail on the local API key.
	dstSecrets.failAfter = 1
	dstMgr := newTestManager(dstStore, dstSecrets)

	p, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if _, err := dstMgr.Apply(p.Token, ImportOptions{Sections: p.Present}); err == nil {
		t.Fatal("expected apply to fail when the secret store fails")
	}
	provs, _ := dstStore.ListProviders()
	if len(provs) != 0 {
		t.Fatalf("provider rows leaked after failed import: %+v", provs)
	}
	if dstSecrets.len() != 0 {
		t.Fatalf("secrets leaked after failed import: %d", dstSecrets.len())
	}
}

func TestSectionsAndDependencies(t *testing.T) {
	srcStore := openTestStore(t)
	srcSecrets := newMemSecrets()
	seedSource(t, srcStore, srcSecrets)
	srcMgr := newTestManager(srcStore, srcSecrets)

	if _, err := srcMgr.Export(filepath.Join(t.TempDir(), "bad.krbak"), "correct-horse-battery",
		SectionSelection{Models: true}); err == nil {
		t.Fatal("models without providers should be rejected")
	}
	if _, err := srcMgr.Export(filepath.Join(t.TempDir(), "none.krbak"), "correct-horse-battery",
		SectionSelection{}); err == nil {
		t.Fatal("empty selection should be rejected")
	}

	path := filepath.Join(t.TempDir(), "partial.krbak")
	exp, err := srcMgr.Export(path, "correct-horse-battery", SectionSelection{Providers: true, Models: true})
	if err != nil {
		t.Fatalf("partial export: %v", err)
	}
	if exp.Counts.APIKeys != 0 || exp.Counts.Usage != 0 {
		t.Fatalf("unselected sections exported: %+v", exp.Counts)
	}

	dst := openTestStore(t)
	dstSec := newMemSecrets()
	dstMgr := newTestManager(dst, dstSec)
	p, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if p.APIKeys.Total != 0 || p.Usage.Total != 0 || p.Present.APIKeys {
		t.Fatalf("preview saw unselected sections: %+v", p)
	}
	if _, err := dstMgr.Apply(p.Token, ImportOptions{Sections: p.Present}); err != nil {
		t.Fatal(err)
	}
	provs, _ := dst.ListProviders()
	if len(provs) != 1 {
		t.Fatalf("providers = %d, want 1", len(provs))
	}
	keys, _ := dst.ListAPIKeys()
	if len(keys) != 0 {
		t.Fatalf("api keys = %d, want 0", len(keys))
	}
}

func TestExportMissingSecretWarnsAndImportSkipsKey(t *testing.T) {
	st := openTestStore(t)
	sec := newMemSecrets()
	seed := seedSource(t, st, sec)

	// Remove the local API key secret but keep the provider key.
	_ = sec.Delete(seed.apiKey.KeyRef)

	mgr := newTestManager(st, sec)
	path := filepath.Join(t.TempDir(), "missing.krbak")
	exp, err := mgr.Export(path, "correct-horse-battery", AllSections())
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	if len(exp.Warnings) != 1 {
		t.Fatalf("warnings = %v, want 1", exp.Warnings)
	}

	dst := openTestStore(t)
	dstSec := newMemSecrets()
	dstMgr := newTestManager(dst, dstSec)
	p, err := dstMgr.Preview(path, "correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	if p.APIKeys.Add != 0 || p.APIKeys.Skipped != 1 {
		t.Fatalf("api key plan = %+v, want skipped", p.APIKeys)
	}
	if len(p.Duplicates) == 0 || p.Duplicates[0].Section != "apiKeys" {
		t.Fatalf("expected api key skip report, got %+v", p.Duplicates)
	}
}
