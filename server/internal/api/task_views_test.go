package api_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/yy4382/dayloom/pkg/client"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/mcp"
	"github.com/yy4382/dayloom/server/internal/tasks"
)

func TestSavedTaskViewAcrossRESTAndMCP(t *testing.T) {
	db, server, token := tasksTestServer(t)
	ctx := context.Background()
	c := client.New(server.URL, token)
	date := "2026-12-05"
	item, err := c.CreateTask(ctx, protocol.CreateTaskRequest{Title: "Send cover", Status: "next", ScheduledDate: &date}, "")
	if err != nil {
		t.Fatal(err)
	}
	actor, err := identity.NewService(db).Authenticate(ctx, token)
	if err != nil {
		t.Fatal(err)
	}
	handler := mcp.NewHandler("test", nil, tasks.NewService(db))
	rpc := func(name string, args any, out any) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"jsonrpc": "2.0", "method": "tools/call", "id": 1, "params": map[string]any{"name": name, "arguments": args}})
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(string(body))).WithContext(identity.WithActor(ctx, actor))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		var response struct {
			Result struct {
				IsError bool
				Content []struct{ Text string }
			}
		}
		if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || response.Result.IsError || len(response.Result.Content) != 1 {
			t.Fatalf("tool %s: %s", name, w.Body.String())
		}
		if out != nil {
			if err := json.Unmarshal([]byte(response.Result.Content[0].Text), out); err != nil {
				t.Fatal(err)
			}
		}
	}
	var view protocol.TaskView
	rpc("create_task_view", map[string]any{"name": "Print", "query_spec": map[string]any{"statuses": []string{"next"}, "available_only": true}}, &view)
	rpc("set_today_task_view", map[string]string{"id": view.ID}, nil)
	request, err := http.NewRequest(http.MethodGet, server.URL+"/api/v1/tasks/views", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := server.Client().Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var collection protocol.TaskViews
	if err := json.NewDecoder(response.Body).Decode(&collection); err != nil || collection.TodayViewID != view.ID || len(collection.Items) != 1 {
		t.Fatalf("view selection: %+v, %v", collection, err)
	}
	var rows []protocol.Task
	run := func(day string) { rpc("run_task_view", map[string]string{"id": view.ID, "logical_date": day}, &rows) }
	run("2026-12-04")
	if len(rows) != 0 {
		t.Fatalf("future task appeared early: %+v", rows)
	}
	run(date)
	if len(rows) != 1 || rows[0].ID != item.ID {
		t.Fatalf("expected scheduled task: %+v", rows)
	}
	rpc("update_task", map[string]any{"id": item.ID, "status": "done", "expected_version": item.Version}, nil)
	run(date)
	if len(rows) != 0 {
		t.Fatalf("completed task remained in saved list: %+v", rows)
	}
	rpc("delete_task_view", map[string]string{"id": view.ID}, nil)
	rpc("list_task_views", map[string]any{}, &collection)
	if len(collection.Items) != 0 || collection.TodayViewID != view.ID {
		t.Fatalf("missing view must allow Today to prompt for replacement: %+v", collection)
	}
}
