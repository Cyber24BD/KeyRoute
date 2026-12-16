// Package network provides a background internet connectivity monitor.
package network

import (
	"context"
	"net"
	"net/http"
	"sync"
	"time"
)

// Monitor tracks whether the machine has internet access by probing a
// lightweight endpoint on an interval, and lets callers wait until
// connectivity is restored.
type Monitor struct {
	probeURL string
	interval time.Duration
	timeout  time.Duration
	client   *http.Client

	mu        sync.RWMutex
	online    bool
	checked   bool
	waiters   chan struct{}
	stopCh    chan struct{}
	started   bool
	lastCheck time.Time
}

// NewMonitor creates a Monitor that probes probeURL every interval.
func NewMonitor(probeURL string, interval, timeout time.Duration) *Monitor {
	if probeURL == "" {
		probeURL = "https://api.openai.com/v1/models"
	}
	if interval <= 0 {
		interval = 5 * time.Second
	}
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	return &Monitor{
		probeURL: probeURL,
		interval: interval,
		timeout:  timeout,
		client: &http.Client{
			Timeout: timeout,
			Transport: &http.Transport{
				Proxy:                 http.ProxyFromEnvironment,
				DialContext:           (&net.Dialer{Timeout: timeout}).DialContext,
				ResponseHeaderTimeout: timeout,
			},
		},
		waiters: make(chan struct{}),
		stopCh:  make(chan struct{}),
	}
}

// Start begins background probing. Safe to call once.
func (m *Monitor) Start(ctx context.Context) {
	m.mu.Lock()
	if m.started {
		m.mu.Unlock()
		return
	}
	m.started = true
	m.mu.Unlock()

	go func() {
		// Probe immediately, then on the interval.
		m.check(ctx)
		t := time.NewTicker(m.interval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				m.check(ctx)
			case <-m.stopCh:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
}

// Stop stops background probing.
func (m *Monitor) Stop() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.started {
		close(m.stopCh)
		m.started = false
	}
}

// Online reports the last known connectivity state.
func (m *Monitor) Online() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.online
}

// Checked reports whether at least one probe has completed.
func (m *Monitor) Checked() bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.checked
}

// CheckNow runs one probe immediately and returns the result.
func (m *Monitor) CheckNow(ctx context.Context) bool {
	m.check(ctx)
	return m.Online()
}

func (m *Monitor) check(ctx context.Context) {
	wasOnline := m.Online()
	reqCtx, cancel := context.WithTimeout(ctx, m.timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, m.probeURL, nil)
	online := false
	if err == nil {
		resp, doErr := m.client.Do(req)
		if doErr == nil {
			_ = resp.Body.Close()
			// Any HTTP response (even 401) means the internet is reachable.
			online = true
		}
	}
	m.mu.Lock()
	m.online = online
	m.checked = true
	m.lastCheck = time.Now()
	if online && wasOnline == false {
		// Wake all waiters when connectivity returns.
		old := m.waiters
		m.waiters = make(chan struct{})
		close(old)
	}
	m.mu.Unlock()
}

// WaitOnline blocks until the monitor reports online, or ctx is cancelled.
// If already online it returns immediately.
func (m *Monitor) WaitOnline(ctx context.Context) error {
	for {
		m.mu.RLock()
		if m.online {
			m.mu.RUnlock()
			return nil
		}
		ch := m.waiters
		m.mu.RUnlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ch:
			// Connectivity state changed; loop to confirm.
		case <-m.stopCh:
			return ctx.Err()
		}
	}
}
