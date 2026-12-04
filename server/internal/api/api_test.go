package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/yy4382/dayloom/pkg/client"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/api"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/journal"
	"github.com/yy4382/dayloom/server/internal/mcp"
	"github.com/yy4382/dayloom/server/internal/platform"
	"github.com/yy4382/dayloom/server/internal/tasks"
	"github.com/yy4382/dayloom/server/migrations"
)

func TestLogicalDateCutoff(t *testing.T) {
	beforeCutoff := time.Date(2026, 12, 4, 3, 59, 0, 0, time.UTC)
	if got := platform.LogicalDate(beforeCutoff, 4); got != "2026-12-03" {
		t.Fatalf("before cutoff: got %s, want 2026-12-03", got)
	}
	atCutoff := time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC)
	if got := platform.LogicalDate(atCutoff, 4); got != "2026-12-04" {
		t.Fatalf("at cutoff: got %s, want 2026-12-04", got)
	}
}

func TestJournalRESTAndMCP(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}

	ctx := context.Background()
	db, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	defer db.Close()

	if err := platform.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	token := "test-bootstrap-token-" + platform.NewID().String()
	idSvc := identity.NewService(db)
	if err := idSvc.EnsureBootstrapToken(ctx, token); err != nil {
		t.Fatalf("bootstrap token: %v", err)
	}

	jSvc := journal.NewService(db, 4)
	router := api.New("test", db, idSvc, jSvc, mcp.NewHandler("test", jSvc, tasks.NewService(db)))
	ts := httptest.NewServer(router)
	defer ts.Close()

	// Unauthenticated request must fail.
	unauthClient := client.New(ts.URL, "")
	if _, err := unauthClient.ListJournalCards(ctx, "", 10); err == nil {
		t.Fatal("expected unauthenticated list to fail")
	}

	c := client.New(ts.URL, token)
	health, err := c.Health(ctx)
	if err != nil || health.Status != "ok" {
		t.Fatalf("health: %+v, err=%v", health, err)
	}

	// Create with idempotency key and replay.
	idemKey := "idem-" + platform.NewID().String()
	created, err := c.CreateJournalCard(ctx, protocol.CreateJournalCardRequest{
		RawContent:  "hello dayloom",
		LogicalDate: "2026-12-04",
	}, idemKey)
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	replayed, err := c.CreateJournalCard(ctx, protocol.CreateJournalCardRequest{
		RawContent:  "hello dayloom",
		LogicalDate: "2026-12-04",
	}, idemKey)
	if err != nil {
		t.Fatalf("replay create: %v", err)
	}
	if created.ID != replayed.ID {
		t.Fatalf("idempotency mismatch: %s != %s", created.ID, replayed.ID)
	}

	// Update
	updatedText := "hello dayloom updated"
	updated, err := c.UpdateJournalCard(ctx, created.ID, protocol.UpdateJournalCardRequest{
		RawContent: &updatedText,
	})
	if err != nil || updated.RawContent != updatedText {
		t.Fatalf("update: %+v, err=%v", updated, err)
	}

	// List
	items, err := c.ListJournalCards(ctx, "2026-12-04", 20)
	if err != nil || len(items) == 0 {
		t.Fatalf("list: len=%d err=%v", len(items), err)
	}

	// Delete
	if err := c.DeleteJournalCard(ctx, created.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// MCP tools/call create_journal_card
	mcpBody := map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "tools/call",
		"params": map[string]any{
			"name": "create_journal_card",
			"arguments": map[string]any{
				"raw_content":  "from mcp",
				"logical_date": "2026-12-04",
			},
		},
	}
	b, _ := json.Marshal(mcpBody)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, ts.URL+"/mcp", bytes.NewReader(b))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("mcp request: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("mcp status: %d", resp.StatusCode)
	}
}
