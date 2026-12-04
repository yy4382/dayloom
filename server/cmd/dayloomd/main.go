package main

import (
	"context"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/yy4382/dayloom/server/internal/api"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/journal"
	"github.com/yy4382/dayloom/server/internal/mcp"
	"github.com/yy4382/dayloom/server/internal/platform"
	"github.com/yy4382/dayloom/server/internal/tasks"
	"github.com/yy4382/dayloom/server/migrations"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		log.Fatal("DATABASE_URL is required")
	}
	listenAddr := os.Getenv("LISTEN_ADDR")
	if listenAddr == "" {
		listenAddr = ":8080"
	}
	cutoffHour := 4
	if raw := os.Getenv("DAYLOOM_CUTOFF_HOUR"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 && n <= 12 {
			cutoffHour = n
		}
	}

	db, err := platform.OpenDB(ctx, databaseURL)
	if err != nil {
		log.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := platform.Migrate(ctx, db, migrations.FS); err != nil {
		log.Fatalf("migrate db: %v", err)
	}

	idSvc := identity.NewService(db)
	if err := idSvc.EnsureBootstrapToken(ctx, os.Getenv("DAYLOOM_BOOTSTRAP_TOKEN")); err != nil {
		log.Fatalf("bootstrap token: %v", err)
	}

	journalSvc := journal.NewService(db, cutoffHour)
	mcpHandler := mcp.NewHandler(version, journalSvc, tasks.NewService(db))
	router := api.New(version, db, idSvc, journalSvc, mcpHandler)

	srv := &http.Server{
		Addr:              listenAddr,
		Handler:           router,
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("dayloomd %s listening on %s", version, listenAddr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
}
