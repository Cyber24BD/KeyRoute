package store

import (
	"path/filepath"
	"testing"
)

func openTestStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestMigrateIsIdempotent(t *testing.T) {
	st := openTestStore(t)
	if err := st.Migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	v, err := st.SchemaVersion()
	if err != nil {
		t.Fatalf("schema version: %v", err)
	}
	if v != 3 {
		t.Fatalf("schema version = %d, want 3", v)
	}
}

func TestProviderAndModelLifecycle(t *testing.T) {
	st := openTestStore(t)

	p := &Provider{Name: "DeepSeek", Protocol: "openai", BaseURL: "https://api.deepseek.com/v1", KeyRef: "ref1", Enabled: true}
	if err := st.CreateProvider(p); err != nil {
		t.Fatalf("create provider: %v", err)
	}
	if p.ID == 0 {
		t.Fatal("provider ID not assigned")
	}

	m1 := &Model{ProviderID: p.ID, UpstreamModelID: "deepseek-chat", DisplayName: "DeepSeek Chat", Enabled: true, SupportsTools: true}
	m2 := &Model{ProviderID: p.ID, UpstreamModelID: "deepseek-reasoner", DisplayName: "DeepSeek Reasoner", Enabled: true, SupportsThinking: true}
	if err := st.CreateModel(m1); err != nil {
		t.Fatalf("create model 1: %v", err)
	}
	if err := st.CreateModel(m2); err != nil {
		t.Fatalf("create model 2: %v", err)
	}
	if m1.SortOrder != 1 || m2.SortOrder != 2 {
		t.Fatalf("unexpected sort orders: %d, %d", m1.SortOrder, m2.SortOrder)
	}

	// Upsert of existing model must not create a duplicate.
	if _, created, err := st.UpsertModel(&Model{ProviderID: p.ID, UpstreamModelID: "deepseek-chat"}); err != nil || created {
		t.Fatalf("upsert existing: created=%v err=%v", created, err)
	}
	if _, created, err := st.UpsertModel(&Model{ProviderID: p.ID, UpstreamModelID: "deepseek-new"}); err != nil || !created {
		t.Fatalf("upsert new: created=%v err=%v", created, err)
	}

	// Reorder: put m2 first.
	if err := st.ReorderModels([]int64{m2.ID, m1.ID}); err != nil {
		t.Fatalf("reorder: %v", err)
	}
	routing, err := st.EnabledRoutingModels()
	if err != nil {
		t.Fatalf("routing models: %v", err)
	}
	var order []string
	for _, m := range routing {
		if m.UpstreamModelID == "deepseek-new" {
			continue
		}
		order = append(order, m.UpstreamModelID)
	}
	if len(order) != 2 || order[0] != "deepseek-reasoner" || order[1] != "deepseek-chat" {
		t.Fatalf("unexpected routing order: %v", order)
	}

	// Disabled provider hides models from routing.
	p.Enabled = false
	if err := st.UpdateProvider(p); err != nil {
		t.Fatalf("disable provider: %v", err)
	}
	routing, _ = st.EnabledRoutingModels()
	if len(routing) != 0 {
		t.Fatalf("expected no routing models from disabled provider, got %d", len(routing))
	}
}

func TestUsageAggregates(t *testing.T) {
	st := openTestStore(t)
	p := &Provider{Name: "P", BaseURL: "http://x/v1", Enabled: true}
	_ = st.CreateProvider(p)
	_ = st.AddCredit(&Credit{ProviderID: p.ID, Amount: 10, Currency: "USD"})

	events := []*UsageEvent{
		{RequestID: "r1", ProviderID: p.ID, ModelID: 0, RequestedModel: "auto", Status: "success", PromptTokens: 1000, CompletionTokens: 500, CacheReadTokens: 200, TotalTokens: 1500, CostEstimate: 0.5, ToolCalls: 2},
		{RequestID: "r2", ProviderID: p.ID, RequestedModel: "auto", Status: "success", PromptTokens: 300, CompletionTokens: 200, TotalTokens: 500, CostEstimate: 0.25},
		{RequestID: "r3", RequestedModel: "auto", Status: "error", ErrorCode: "http_502", ErrorMessage: "boom"},
	}
	for _, e := range events {
		if err := st.InsertUsageEvent(e); err != nil {
			t.Fatalf("insert event: %v", err)
		}
	}
	totals, err := st.Totals()
	if err != nil {
		t.Fatalf("totals: %v", err)
	}
	if totals.Requests != 3 || totals.Successful != 2 || totals.Failed != 1 {
		t.Fatalf("unexpected totals: %+v", totals)
	}
	if totals.TotalTokens != 2000 || totals.ToolCalls != 2 {
		t.Fatalf("unexpected token/tool totals: %+v", totals)
	}
	if totals.CostEstimate < 0.749 || totals.CostEstimate > 0.751 {
		t.Fatalf("unexpected cost: %v", totals.CostEstimate)
	}

	byProvider, err := st.UsageByProvider()
	if err != nil || len(byProvider) != 1 {
		t.Fatalf("by provider: %v %v", byProvider, err)
	}
	u := byProvider[0]
	if u.Credits != 10 || u.CostEstimate < 0.749 {
		t.Fatalf("unexpected provider usage: %+v", u)
	}
	if u.TokensPerDollar < 199 || u.TokensPerDollar > 201 {
		t.Fatalf("tokens per dollar = %v, want ~200", u.TokensPerDollar)
	}

	days, err := st.UsageByDay(7)
	if err != nil || len(days) != 1 || days[0].Requests != 3 {
		t.Fatalf("by day: %+v %v", days, err)
	}
}
