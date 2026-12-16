// Command keyserver runs KeyRoute's local OpenAI-compatible HTTP server without
// the desktop shell. Useful for headless servers, tests, and local development.
package main

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"keyroute/internal/app"
)

func main() {
	portFlag := flag.Int("port", 0, "override listening port (default: settings value, or 11435)")
	dataDirFlag := flag.String("data", "", "override data directory")
	flag.Parse()

	cfg := app.Config{PortOverride: *portFlag, DataDirOverride: *dataDirFlag}
	rt, err := app.Start(cfg)
	if err != nil {
		log.Fatalf("keyroute: %v", err)
	}

	log.Printf("KeyRoute %s", app.Version)
	log.Printf("Data directory: %s", rt.Paths.DataDir)
	log.Printf("Local endpoint: %s", rt.Server.BaseURL())
	log.Printf("OpenAI-compatible base URL: %s/v1", rt.Server.BaseURL())

	errCh := make(chan error, 1)
	go func() {
		errCh <- rt.Server.Start()
	}()

	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)

	select {
	case err := <-errCh:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("keyroute server: %v", err)
		}
	case <-stop:
		log.Printf("shutting down...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = rt.Server.Shutdown(ctx)
		_ = rt.Close()
	}
}
