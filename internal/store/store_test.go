package store

import (
	"path/filepath"
	"testing"
	"time"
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
	if v != 10 {
		t.Fatalf("schema version = %d, want 10", v)
	}
}

func TestMigrationRepairsFalseNegativeToolsFlag(t *testing.T) {
	st := openTestStore(t)
	p := &Provider{Name: "P", BaseURL: "http://x/v1", Enabled: true}
	if err := st.CreateProvider(p); err != nil {
		t.Fatal(err)
	}
	chat := &Model{ProviderID: p.ID, UpstreamModelID: "deepseek-v4.1-flash-1214", Enabled: true, MetadataSource: "provider_metadata"}
	embed := &Model{ProviderID: p.ID, UpstreamModelID: "some-embed-model", Enabled: true, MetadataSource: "provider_metadata"}
	if err := st.CreateModel(chat); err != nil {
		t.Fatal(err)
	}
	if err := st.CreateModel(embed); err != nil {
		t.Fatal(err)
	}
	// Simulate rows written before the detection fix, then roll schema version
	// back so migration 9 re-runs.
	if _, err := st.DB().Exec(`UPDATE models SET supports_tools = 0`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`PRAGMA user_version = 8`); err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	gotChat, _ := st.GetModel(chat.ID)
	gotEmbed, _ := st.GetModel(embed.ID)
	if !gotChat.SupportsTools {
		t.Fatal("chat model's tools flag was not repaired")
	}
	if gotEmbed.SupportsTools {
		t.Fatal("embedding model should keep tools disabled")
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

func TestMoveModelPositionSemantics(t *testing.T) {
	st := openTestStore(t)
	p := &Provider{Name: "P", BaseURL: "http://x/v1", Enabled: true}
	if err := st.CreateProvider(p); err != nil {
		t.Fatal(err)
	}
	ids := map[string]int64{}
	for _, name := range []string{"a", "b", "c", "d", "e"} {
		m := &Model{ProviderID: p.ID, UpstreamModelID: name, Enabled: true}
		if err := st.CreateModel(m); err != nil {
			t.Fatal(err)
		}
		ids[name] = m.ID
	}
	orderNames := func() []string {
		list, err := st.ListModels(0)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, 0, len(list))
		for _, m := range list {
			out = append(out, m.UpstreamModelID)
		}
		return out
	}

	// Move "e" (position 5) up to position 2: a, e, b, c, d
	if err := st.MoveModel(ids["e"], 2); err != nil {
		t.Fatal(err)
	}
	if got := join(orderNames()); got != "a,e,b,c,d" {
		t.Fatalf("move up: got %s", got)
	}

	// Move "a" (position 1) down to position 4: e, b, c, a, d
	if err := st.MoveModel(ids["a"], 4); err != nil {
		t.Fatal(err)
	}
	if got := join(orderNames()); got != "e,b,c,a,d" {
		t.Fatalf("move down: got %s", got)
	}

	// Position beyond end clamps to last: e, b, c, d, a
	if err := st.MoveModel(ids["a"], 99); err != nil {
		t.Fatal(err)
	}
	if got := join(orderNames()); got != "e,b,c,d,a" {
		t.Fatalf("clamp high: got %s", got)
	}

	// Position below 1 clamps to first: a, e, b, c, d
	if err := st.MoveModel(ids["a"], 0); err != nil {
		t.Fatal(err)
	}
	if got := join(orderNames()); got != "a,e,b,c,d" {
		t.Fatalf("clamp low: got %s", got)
	}

	// Unknown model errors.
	if err := st.MoveModel(99999, 1); err == nil {
		t.Fatal("expected error for unknown model")
	}

	// sort_order is dense 1..n.
	list, _ := st.ListModels(0)
	for i, m := range list {
		if m.SortOrder != i+1 {
			t.Fatalf("sort_order not dense: index %d has %d", i, m.SortOrder)
		}
	}
}

func join(in []string) string {
	out := ""
	for i, s := range in {
		if i > 0 {
			out += ","
		}
		out += s
	}
	return out
}

func TestRequestLogCapAndCursorPagination(t *testing.T) {
	st := openTestStore(t)
	for i := 0; i < 505; i++ {
		e := &UsageEvent{RequestID: "r", RequestedModel: "auto", Status: "success", TotalTokens: 1}
		if err := st.InsertUsageEvent(e); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
		_ = st.InsertRoutingAttempt(&RoutingAttempt{RequestID: e.RequestID, AttemptIndex: 1, Status: "success"})
	}

	// Lifetime analytics keep all 505 events.
	totals, err := st.Totals()
	if err != nil {
		t.Fatal(err)
	}
	if totals.Requests != 505 {
		t.Fatalf("lifetime totals requests = %d, want 505", totals.Requests)
	}

	// Rolling request_logs table is capped at 500.
	var count int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM request_logs`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != MaxRequestLogs {
		t.Fatalf("request_logs count = %d, want %d", count, MaxRequestLogs)
	}

	// Cursor pagination, newest first, walks all 500 rows exactly once.
	seen := map[int64]bool{}
	var cursor int64
	pages := 0
	for {
		page, err := st.ListRequestLogs(cursor, 120)
		if err != nil {
			t.Fatalf("page: %v", err)
		}
		pages++
		for _, it := range page.Items {
			if seen[it.ID] {
				t.Fatalf("duplicate id %d across pages", it.ID)
			}
			seen[it.ID] = true
		}
		// Newest first within the page.
		for i := 1; i < len(page.Items); i++ {
			if page.Items[i-1].ID <= page.Items[i].ID {
				t.Fatalf("not newest-first: %d then %d", page.Items[i-1].ID, page.Items[i].ID)
			}
		}
		if !page.HasMore || page.NextCursor == 0 {
			break
		}
		cursor = page.NextCursor
		if pages > 10 {
			t.Fatal("pagination did not terminate")
		}
	}
	if len(seen) != MaxRequestLogs {
		t.Fatalf("walked %d rows, want %d", len(seen), MaxRequestLogs)
	}

	// Newest row is the one just inserted.
	first, _ := st.ListRequestLogs(0, 1)
	if len(first.Items) != 1 || first.Items[0].ID != 505 {
		t.Fatalf("expected newest id 505, got %+v", first.Items)
	}
}

func TestPrunedRequestsLoseRoutingAttempts(t *testing.T) {
	st := openTestStore(t)
	first := &UsageEvent{RequestID: "oldest", RequestedModel: "auto", Status: "success"}
	if err := st.InsertUsageEvent(first); err != nil {
		t.Fatal(err)
	}
	_ = st.InsertRoutingAttempt(&RoutingAttempt{RequestID: "oldest", AttemptIndex: 1, Status: "success"})
	for i := 0; i < MaxRequestLogs; i++ {
		e := &UsageEvent{RequestID: "r", RequestedModel: "auto", Status: "success"}
		if err := st.InsertUsageEvent(e); err != nil {
			t.Fatal(err)
		}
	}
	var attempts int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM routing_attempts WHERE request_id = 'oldest'`).Scan(&attempts); err != nil {
		t.Fatal(err)
	}
	if attempts != 0 {
		t.Fatalf("routing attempts of pruned request remain: %d", attempts)
	}
	// The pruned log is gone from request_logs but still in lifetime analytics.
	var inLogs int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM request_logs WHERE request_id = 'oldest'`).Scan(&inLogs)
	if inLogs != 0 {
		t.Fatal("oldest log should be pruned from request_logs")
	}
	var inUsage int
	_ = st.DB().QueryRow(`SELECT COUNT(*) FROM usage_events WHERE request_id = 'oldest'`).Scan(&inUsage)
	if inUsage != 1 {
		t.Fatal("oldest event should remain for lifetime analytics")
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
	if err != nil || len(days) != 7 {
		t.Fatalf("by day: %+v %v", days, err)
	}
	today := time.Now().UTC().Format("2006-01-02")
	for i := 0; i < 6; i++ {
		if days[i].Requests != 0 || days[i].TotalTokens != 0 {
			t.Fatalf("empty day %d should be zero-filled: %+v", i, days[i])
		}
		if days[i].Day >= days[i+1].Day {
			t.Fatalf("days not chronological: %+v", days)
		}
	}
	if days[6].Day != today || days[6].Requests != 3 || days[6].TotalTokens != 2000 {
		t.Fatalf("today bucket: %+v", days[6])
	}
}
