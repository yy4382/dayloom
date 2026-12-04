package api_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yy4382/dayloom/pkg/client"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/api"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/journal"
	"github.com/yy4382/dayloom/server/internal/platform"
	"github.com/yy4382/dayloom/server/migrations"
)

func TestTasksRESTWorkflow(t *testing.T) {
	ctx := context.Background()
	db, server, token := tasksTestServer(t)
	c := client.New(server.URL, token)
	if _, err := client.New(server.URL, "").ListTasks(ctx, protocol.ListTasksRequest{}); err == nil {
		t.Fatal("unauthenticated task list succeeded")
	}
	project, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "秋季画册", Status: "todo"}, "")
	if err != nil {
		t.Fatal(err)
	}
	domain, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "出版", Lifecycle: "ongoing"}, "")
	if err != nil || domain.Status != "active" {
		t.Fatalf("domain: %+v, %v", domain, err)
	}
	key := "capture-" + platform.NewID().String()
	item, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "给印厂发封面"}, key)
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != "inbox" || item.Version != 1 || item.Tags == nil || item.RefIDs == nil || item.ParentIDs == nil {
		t.Fatalf("capture did not return canonical default state: %+v", item)
	}
	replay, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "给印厂发封面"}, key)
	if err != nil || replay.ID != item.ID {
		t.Fatalf("idempotent replay: %+v, %v", replay, err)
	}
	if _, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "different"}, key); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("different retry payload should conflict: %v", err)
	}
	date := "2026-12-04"
	due := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	status := "next"
	organized, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{Status: &status, ScheduledDate: &date, DueAt: &due, ParentIDs: []string{project.ID, domain.ID}, ExpectedVersion: &item.Version})
	if err != nil {
		t.Fatal(err)
	}
	if organized.Status != "next" || len(organized.ParentIDs) != 2 || organized.Version != 2 || organized.ScheduledDate == nil || *organized.ScheduledDate != date {
		t.Fatalf("organized task: %+v", organized)
	}
	for _, parentID := range []string{project.ID, domain.ID} {
		items, err := c.ListTasks(ctx, protocol.ListTasksRequest{ParentID: parentID})
		if err != nil || len(items) != 1 || items[0].ID != item.ID {
			t.Fatalf("shared task under %s: %+v %v", parentID, items, err)
		}
	}
	done := "done"
	completed, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{Status: &done, ExpectedVersion: &organized.Version})
	if err != nil || completed.CompletedAt == nil {
		t.Fatalf("complete: %+v %v", completed, err)
	}
	if _, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{Status: &status, ExpectedVersion: &organized.Version}); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("stale completion undo should conflict: %v", err)
	}
	restored, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{Status: &status, ExpectedVersion: &completed.Version})
	if err != nil || restored.Status != "next" || restored.CompletedAt != nil || len(restored.ParentIDs) != 2 {
		t.Fatalf("undo: %+v %v", restored, err)
	}
	cleared, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{ClearScheduledDate: true, ClearDueAt: true, ParentIDs: []string{}, Tags: []string{}})
	if err != nil || cleared.ScheduledDate != nil || cleared.DueAt != nil || len(cleared.ParentIDs) != 0 {
		t.Fatalf("clear dates and parents: %+v %v", cleared, err)
	}
	updatedTitle := "must roll back"
	if _, err := c.UpdateTask(ctx, item.ID, protocol.UpdateTaskRequest{Title: &updatedTitle, ParentIDs: []string{platform.NewID().String()}}); err == nil {
		t.Fatal("update accepted missing parent")
	}
	unchanged, err := c.GetTask(ctx, item.ID)
	if err != nil || unchanged.Title != item.Title || unchanged.Version != cleared.Version {
		t.Fatalf("failed update was not atomic: %+v %v", unchanged, err)
	}
	if _, err := c.LinkTaskParent(ctx, item.ID, protocol.LinkTaskParentRequest{ParentID: project.ID}); err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteTaskAtVersion(ctx, item.ID, item.Version); err == nil || !strings.Contains(err.Error(), "409") {
		t.Fatalf("stale delete should conflict: %v", err)
	}
	projectDone, err := c.UpdateTask(ctx, project.ID, protocol.UpdateTaskRequest{Status: &done})
	if err != nil || projectDone.Status != "done" {
		t.Fatalf("complete parent: %+v %v", projectDone, err)
	}
	child, err := c.GetTask(ctx, item.ID)
	if err != nil || child.Status != "next" {
		t.Fatalf("parent completion changed child: %+v %v", child, err)
	}
	if err := c.DeleteTask(ctx, project.ID); err != nil {
		t.Fatal(err)
	}
	child, err = c.GetTask(ctx, item.ID)
	if err != nil || len(child.ParentIDs) != 0 || child.Status != "next" {
		t.Fatalf("deleted parent affected child: %+v %v", child, err)
	}
	if _, err := c.GetTask(ctx, project.ID); err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("deleted task remained readable: %v", err)
	}
	var creates, updates int
	if err := db.QueryRow(ctx, `SELECT count(*) FILTER (WHERE action='create'),count(*) FILTER (WHERE action='update') FROM audit_events WHERE module='tasks' AND entity_id=$1`, item.ID).Scan(&creates, &updates); err != nil {
		t.Fatal(err)
	}
	if creates != 1 || updates != 4 {
		t.Fatalf("audit events: create=%d update=%d", creates, updates)
	}
}

func TestTasksConcurrentCyclesAndRetries(t *testing.T) {
	ctx := context.Background()
	_, server, token := tasksTestServer(t)
	c := client.New(server.URL, token)
	a, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "A"}, "")
	if err != nil {
		t.Fatal(err)
	}
	b, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "B"}, "")
	if err != nil {
		t.Fatal(err)
	}
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, edge := range [][2]string{{a.ID, b.ID}, {b.ID, a.ID}} {
		go func(child, parent string) {
			<-start
			_, err := c.LinkTaskParent(ctx, child, protocol.LinkTaskParentRequest{ParentID: parent})
			results <- err
		}(edge[0], edge[1])
	}
	close(start)
	succeeded := 0
	for range 2 {
		err := <-results
		if err == nil {
			succeeded++
		} else if !strings.Contains(err.Error(), "400") {
			t.Fatalf("unexpected link error: %v", err)
		}
	}
	if succeeded != 1 {
		t.Fatalf("opposing links succeeded %d times", succeeded)
	}
	key := "concurrent-" + platform.NewID().String()
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for range 8 {
		wg.Go(func() {
			item, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "one capture"}, key)
			if err != nil {
				errs <- err
			} else {
				ids <- item.ID
			}
		})
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		t.Error(err)
	}
	var first string
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Errorf("retry created multiple tasks: %s and %s", first, id)
		}
	}
	items, err := c.ListTasks(ctx, protocol.ListTasksRequest{})
	if err != nil || len(items) != 3 {
		t.Fatalf("all live collection: %+v %v", items, err)
	}
}

func TestTasksValidationAndScopes(t *testing.T) {
	ctx := context.Background()
	db, server, token := tasksTestServer(t)
	c := client.New(server.URL, token)
	for _, req := range []protocol.CreateTaskRequest{{Title: " "}, {Title: "invalid", Lifecycle: "ongoing", Status: "done"}, {Title: "invalid", Priority: 4}, {Title: "invalid", ParentIDs: []string{"bad"}}} {
		if _, err := c.CreateTask(ctx, req, ""); err == nil || !strings.Contains(err.Error(), "400") {
			t.Fatalf("invalid task accepted: %+v %v", req, err)
		}
	}
	date := "2026-12-04"
	item, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "scheduled", ScheduledDate: &date}, "")
	if err != nil || item.Status != "todo" {
		t.Fatalf("scheduled capture: %+v %v", item, err)
	}
	readToken := "tasks-read-test-" + platform.NewID().String()
	actorID := platform.NewID()
	if _, err := db.Exec(ctx, `INSERT INTO actors(id,name,kind) VALUES($1,'scope-test','agent')`, actorID); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `INSERT INTO api_tokens(id,actor_id,token_hash,token_prefix,scopes) VALUES($1,$2,$3,'scope-test',$4)`, platform.NewID(), actorID, identity.HashToken(readToken), []string{"tasks:read"}); err != nil {
		t.Fatal(err)
	}
	readClient := client.New(server.URL, readToken)
	items, err := readClient.ListTasks(ctx, protocol.ListTasksRequest{})
	if err != nil || !slices.ContainsFunc(items, func(t protocol.Task) bool { return t.ID == item.ID }) {
		t.Fatalf("read scope: %+v %v", items, err)
	}
	if _, err := readClient.CreateTask(ctx, protocol.CreateTaskRequest{Title: "forbidden"}, ""); err == nil || !strings.Contains(err.Error(), "403") {
		t.Fatalf("read-only token wrote task: %v", err)
	}
	body := []byte(`{"scheduled_date":null,"due_at":null,"parent_ids":[]}`)
	req, _ := http.NewRequest(http.MethodPatch, server.URL+"/api/v1/tasks/"+item.ID, bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var cleared protocol.Task
	if err := json.NewDecoder(resp.Body).Decode(&cleared); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != 200 || cleared.ScheduledDate != nil {
		t.Fatalf("raw JSON null did not clear schedule: %d %+v", resp.StatusCode, cleared)
	}
	for _, body := range []string{`null`, `{"unexpected":true}`, `{"title":"not saved"} {}`} {
		req, _ := http.NewRequest(http.MethodPatch, server.URL+"/api/v1/tasks/"+item.ID, strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_ = resp.Body.Close()
		if resp.StatusCode != 400 {
			t.Fatalf("malformed PATCH %q returned %d", body, resp.StatusCode)
		}
	}
	if _, err := c.LinkTaskParent(ctx, strings.ToUpper(item.ID), protocol.LinkTaskParentRequest{ParentID: item.ID}); err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("self-link should fail even with UUID casing: %v", err)
	}
}

func TestTasksListHasNoImplicitLimit(t *testing.T) {
	ctx := context.Background()
	db, server, token := tasksTestServer(t)
	actor, err := identity.NewService(db).Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(ctx, `INSERT INTO tasks(id,title,created_by_actor_id,updated_by_actor_id,source_kind)
		SELECT md5('list-fixture-' || n)::uuid,'fixture ' || n,$1,$1,'human_client' FROM generate_series(1,1100) n`, actor.ID)
	if err != nil {
		t.Fatal(err)
	}
	c := client.New(server.URL, token)
	items, err := c.ListTasks(ctx, protocol.ListTasksRequest{})
	if err != nil || len(items) != 1100 {
		t.Fatalf("complete collection: count=%d err=%v", len(items), err)
	}
	limited, err := c.ListTasks(ctx, protocol.ListTasksRequest{Limit: 2})
	if err != nil || len(limited) != 2 {
		t.Fatalf("explicit limit: count=%d err=%v", len(limited), err)
	}
}

func tasksTestServer(t *testing.T) (*pgxpool.Pool, *httptest.Server, string) {
	t.Helper()
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	admin, err := platform.OpenDB(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	schema := "tasks_test_" + strings.ReplaceAll(platform.NewID().String(), "-", "")
	if _, err := admin.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		admin.Close()
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = admin.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); admin.Close() })
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.RuntimeParams["search_path"] = schema
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := platform.Migrate(ctx, db, migrations.FS); err != nil {
		t.Fatal(err)
	}
	token := fmt.Sprintf("tasks-test-%s", platform.NewID())
	idSvc := identity.NewService(db)
	if err := idSvc.EnsureBootstrapToken(ctx, token); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(api.New("tasks-test", db, idSvc, journal.NewService(db, 4), nil))
	t.Cleanup(server.Close)
	return db, server, token
}
