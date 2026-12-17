package app

import (
	"context"
	"time"

	"keyroute/internal/backup"
	"keyroute/internal/network"
	"keyroute/internal/providers"
	"keyroute/internal/secrets"
	"keyroute/internal/server"
	"keyroute/internal/store"
	syncpkg "keyroute/internal/sync"
)

// Version is the application version shown in the UI and logs.
const Version = "0.1.0"

// DefaultPort is KeyRoute's fixed local port.
const DefaultPort = 11435

// Config controls how the runtime is created.
type Config struct {
	PortOverride    int
	DataDirOverride string
	// SkipNetwork disables integration-level network calls if needed by tests.
	SkipNetwork bool
}

// Runtime bundles all long-lived KeyRoute services.
type Runtime struct {
	Paths     Paths
	Store     *store.Store
	Secrets   *secrets.Manager
	Providers *providers.Manager
	Backup    *backup.Manager
	Network   *network.Monitor
	Server    *server.Server
	Sync      *syncpkg.Manager
}

// Start resolves paths, opens the database, runs migrations, and prepares the
// local server. Call Server.Start to actually listen.
func Start(cfg Config) (*Runtime, error) {
	paths, err := ResolvePaths(cfg.DataDirOverride)
	if err != nil {
		return nil, err
	}

	st, err := store.Open(paths.Database)
	if err != nil {
		return nil, err
	}
	if err := st.Migrate(); err != nil {
		_ = st.Close()
		return nil, err
	}

	port := cfg.PortOverride
	if port <= 0 {
		port = st.Settings().Port
	}
	if port <= 0 {
		port = DefaultPort
	}

	secretMgr := secrets.NewManager(paths.Fallback)
	providerMgr := providers.NewManager(st, secretMgr)
	backupMgr := backup.NewManager(st, secretMgr, Version)
	syncMgr := syncpkg.NewManager(st, secretMgr)
	syncMgr.Start()

	// Background connectivity monitor: probes every 5 seconds so requests that
	// fail with network errors can wait for connectivity to return.
	monitor := network.NewMonitor("", 5*time.Second, 3*time.Second)
	monitor.Start(context.Background())

	srv := server.New(server.Options{
		Host:    "127.0.0.1",
		Port:    port,
		Store:   st,
		Keys:    providerMgr,
		Version: Version,
		Started: time.Now(),
		Network: monitor,
	})

	return &Runtime{
		Paths:     paths,
		Store:     st,
		Secrets:   secretMgr,
		Providers: providerMgr,
		Backup:    backupMgr,
		Network:   monitor,
		Server:    srv,
		Sync:      syncMgr,
	}, nil
}

// Close releases resources held by the runtime.
func (r *Runtime) Close() error {
	if r == nil {
		return nil
	}
	var err error
	if r.Sync != nil {
		r.Sync.Shutdown()
	}
	if r.Network != nil {
		r.Network.Stop()
	}
	if r.Server != nil {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_ = r.Server.Shutdown(ctx)
		cancel()
	}
	if r.Store != nil {
		err = r.Store.Close()
	}
	return err
}
