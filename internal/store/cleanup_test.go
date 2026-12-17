package store

import "testing"

func seedCleanupData(t *testing.T, st *Store) (providerKeyRef, apiKeyRef string) {
	t.Helper()
	providerKeyRef = "kr_key_provider_test"
	apiKeyRef = "kr_key_local_test"
	p := &Provider{Name: "P", Protocol: "openai", BaseURL: "http://x/v1", KeyRef: providerKeyRef, Enabled: true}
	if err := st.CreateProvider(p); err != nil {
		t.Fatal(err)
	}
	m := &Model{ProviderID: p.ID, UpstreamModelID: "m1", DisplayName: "M1", Enabled: true}
	if err := st.CreateModel(m); err != nil {
		t.Fatal(err)
	}
	if err := st.AddCredit(&Credit{ProviderID: p.ID, Amount: 5, Currency: "USD", Note: "topup"}); err != nil {
		t.Fatal(err)
	}
	k := &APIKey{Name: "Local", Prefix: "kr_local_a", KeyRef: apiKeyRef, Enabled: true}
	if err := st.CreateAPIKey(k); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateProject(&Project{Name: "Proj", Folder: `C:\proj`, APIKeyID: k.ID}); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertNotification(&Notification{Kind: "test", Severity: "warning", Title: "Hi", Message: "There"}); err != nil {
		t.Fatal(err)
	}
	e := &UsageEvent{RequestID: "req-clean", ProviderID: p.ID, ModelID: m.ID, RequestedModel: "auto", Status: "success", TotalTokens: 42, PromptTokens: 42}
	if err := st.InsertUsageEvent(e); err != nil {
		t.Fatal(err)
	}
	if err := st.InsertRoutingAttempt(&RoutingAttempt{RequestID: "req-clean", AttemptIndex: 1, ProviderID: p.ID, ModelID: m.ID, Status: "success"}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("theme", "dark"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("auto_mode", "fallback"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("port", "12345"); err != nil {
		t.Fatal(err)
	}
	if err := st.SetSetting("sync_connected", "1"); err != nil {
		t.Fatal(err)
	}
	return providerKeyRef, apiKeyRef
}

func TestCleanupCountsAndSelectiveSections(t *testing.T) {
	st := openTestStore(t)
	seedCleanupData(t, st)

	counts, err := st.CleanupCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts.Providers != 1 || counts.Models != 1 || counts.Credits != 1 || counts.APIKeys != 1 ||
		counts.Projects != 1 || counts.Notifications != 1 || counts.Usage != 1 || counts.Logs != 1 ||
		counts.Attempts != 1 || counts.Settings != 2 {
		t.Fatalf("unexpected counts: %+v", counts)
	}

	// Delete models only: provider and everything else stay, a model
	// tombstone is queued.
	res, err := st.Cleanup(CleanupSelection{Models: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.Models != 1 || res.Deleted.Providers != 0 {
		t.Fatalf("unexpected result: %+v", res.Deleted)
	}
	if models, _ := st.ListModels(0); len(models) != 0 {
		t.Fatal("models were not deleted")
	}
	if provs, _ := st.ListProviders(); len(provs) != 1 {
		t.Fatal("provider should remain after model-only cleanup")
	}
	var tombCount int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sync_tombstones WHERE collection = 'model' AND pushed = 0`).Scan(&tombCount); err != nil || tombCount != 1 {
		t.Fatalf("model tombstone count = %d, err %v", tombCount, err)
	}

	// Delete API keys only: project remains but is detached from the key.
	res, err = st.Cleanup(CleanupSelection{APIKeys: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.APIKeys != 1 || len(res.SecretRefs) != 1 || res.SecretRefs[0] != "kr_key_local_test" {
		t.Fatalf("unexpected api key cleanup result: %+v", res)
	}
	projects, _ := st.ListProjects()
	if len(projects) != 1 || projects[0].APIKeyID != 0 {
		t.Fatalf("project should remain detached: %+v", projects)
	}

	// Reset settings only: theme/auto_mode removed, port and sync_* kept.
	res, err = st.Cleanup(CleanupSelection{Settings: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.Settings != 2 {
		t.Fatalf("settings deleted = %d, want 2", res.Deleted.Settings)
	}
	if _, ok, _ := st.GetSetting("theme"); ok {
		t.Fatal("theme should be reset")
	}
	if v, ok, _ := st.GetSetting("port"); !ok || v != "12345" {
		t.Fatalf("port should be kept, got %q %v", v, ok)
	}
	if v, ok, _ := st.GetSetting("sync_connected"); !ok || v != "1" {
		t.Fatalf("sync setting should be kept, got %q %v", v, ok)
	}
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sync_tombstones WHERE collection = 'setting' AND record_id IN ('theme','auto_mode')`).Scan(&tombCount); err != nil || tombCount != 2 {
		t.Fatalf("setting tombstones = %d, err %v", tombCount, err)
	}
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sync_tombstones WHERE collection = 'setting' AND record_id IN ('port','sync_connected')`).Scan(&tombCount); err != nil || tombCount != 0 {
		t.Fatalf("local settings should not be tombstoned, count %d, err %v", tombCount, err)
	}

	// Delete providers: provider + credits (no models left) plus secret ref.
	res, err = st.Cleanup(CleanupSelection{Providers: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.Providers != 1 || res.Deleted.Credits != 1 || len(res.SecretRefs) != 1 || res.SecretRefs[0] != "kr_key_provider_test" {
		t.Fatalf("unexpected provider cleanup result: %+v", res)
	}
	if provs, _ := st.ListProviders(); len(provs) != 0 {
		t.Fatal("providers not deleted")
	}

	// History and notifications.
	res, err = st.Cleanup(CleanupSelection{Usage: true, Logs: true, Attempts: true, Notifications: true, Projects: true})
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.Usage != 1 || res.Deleted.Logs != 1 || res.Deleted.Attempts != 1 || res.Deleted.Notifications != 1 || res.Deleted.Projects != 1 {
		t.Fatalf("unexpected history cleanup result: %+v", res.Deleted)
	}
	if totals, _ := st.Totals(); totals.Requests != 0 {
		t.Fatalf("totals after usage cleanup = %+v", totals)
	}
	if projects, _ := st.ListProjects(); len(projects) != 0 {
		t.Fatal("projects not deleted")
	}

	// Empty selection is rejected.
	if _, err := st.Cleanup(CleanupSelection{}); err == nil {
		t.Fatal("expected empty selection error")
	}
}

func TestFactoryResetWipesEverything(t *testing.T) {
	st := openTestStore(t)
	pRef, aRef := seedCleanupData(t, st)
	if err := st.SetSyncMeta("last_remote_seq", "42"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.Cleanup(CleanupSelection{Notifications: true}); err != nil {
		t.Fatal(err)
	}

	res, err := st.FactoryReset()
	if err != nil {
		t.Fatal(err)
	}
	if res.Deleted.Providers != 1 || res.Deleted.Models != 1 || res.Deleted.Usage != 1 {
		t.Fatalf("unexpected reset counts: %+v", res.Deleted)
	}
	foundP, foundA := false, false
	for _, ref := range res.SecretRefs {
		if ref == pRef {
			foundP = true
		}
		if ref == aRef {
			foundA = true
		}
	}
	if !foundP || !foundA {
		t.Fatalf("secret refs missing from reset result: %v", res.SecretRefs)
	}

	counts, err := st.CleanupCounts()
	if err != nil {
		t.Fatal(err)
	}
	if counts.Total() != 0 {
		t.Fatalf("counts after factory reset: %+v", counts)
	}
	var settings, meta, tombstones, journal int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM settings`).Scan(&settings)
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM sync_meta`).Scan(&meta)
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM sync_tombstones`).Scan(&tombstones)
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM sync_journal`).Scan(&journal)
	if settings != 0 || meta != 0 || tombstones != 0 || journal != 0 {
		t.Fatalf("sync/reset leftovers: settings=%d meta=%d tombstones=%d journal=%d", settings, meta, tombstones, journal)
	}
	if err := st.Compact(); err != nil {
		t.Fatalf("compact: %v", err)
	}

	// The database remains usable after reset and generates fresh IDs.
	p := &Provider{Name: "New", Protocol: "openai", BaseURL: "http://x/v1", Enabled: true}
	if err := st.CreateProvider(p); err != nil {
		t.Fatal(err)
	}
	if p.ID != 1 {
		t.Fatalf("provider id after reset = %d, want 1", p.ID)
	}
}
