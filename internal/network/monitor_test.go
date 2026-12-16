package network

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestMonitorReportsOfflineForUnreachableEndpoint(t *testing.T) {
	closed := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	closedURL := closed.URL
	closed.Close()

	m := NewMonitor(closedURL, 20*time.Millisecond, 200*time.Millisecond)
	m.Start(context.Background())
	defer m.Stop()

	deadline := time.Now().Add(2 * time.Second)
	for !m.Checked() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
	}
	if !m.Checked() {
		t.Fatal("monitor never completed a probe")
	}
	if m.Online() {
		t.Fatal("expected offline state for unreachable endpoint")
	}

	// WaitOnline must block while offline and return when context is cancelled.
	ctx, cancel := context.WithTimeout(context.Background(), 150*time.Millisecond)
	defer cancel()
	if err := m.WaitOnline(ctx); err == nil {
		t.Fatal("WaitOnline should not succeed while offline")
	}
}

func TestMonitorReportsOnlineForLiveEndpoint(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401) // auth errors still mean the internet is reachable
	}))
	defer srv.Close()

	m := NewMonitor(srv.URL, 20*time.Millisecond, 200*time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if !m.CheckNow(ctx) {
		t.Fatal("expected online for live endpoint")
	}
	if !m.Online() {
		t.Fatal("Online() should report true after CheckNow")
	}
	if err := m.WaitOnline(ctx); err != nil {
		t.Fatalf("WaitOnline should return immediately when online: %v", err)
	}
}
