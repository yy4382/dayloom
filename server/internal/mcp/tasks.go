package mcp

import (
	"encoding/json"
	"net/http"

	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
)

func taskToolSchemas() []map[string]any {
	str := map[string]any{"type": "string"}
	integer := map[string]any{"type": "integer"}
	strings := map[string]any{"type": "array", "items": str}
	fields := map[string]any{"title": str, "description": str, "status": str, "lifecycle": str, "parent_ids": strings, "scheduled_date": map[string]any{"type": []string{"string", "null"}, "format": "date"}, "due_at": map[string]any{"type": []string{"string", "null"}, "format": "date-time"}, "priority": integer, "tags": strings, "ref_ids": strings, "external_id": str}
	edit := map[string]any{"id": str, "expected_version": integer}
	for k, v := range fields {
		if k != "external_id" {
			edit[k] = v
		}
	}
	query := map[string]any{"type": "object", "properties": map[string]any{"statuses": strings, "parent_id": str, "available_only": map[string]any{"type": "boolean"}}}
	tool := func(name, desc string, fields map[string]any, required ...string) map[string]any {
		schema := map[string]any{"type": "object", "properties": fields}
		if len(required) > 0 {
			schema["required"] = required
		}
		return map[string]any{"name": name, "description": desc, "inputSchema": schema}
	}
	return []map[string]any{
		tool("create_task", "Capture a task or project", fields, "title"),
		tool("update_task", "Edit, organize or complete a task", edit, "id"),
		tool("delete_task", "Delete a task", map[string]any{"id": str}, "id"),
		tool("query_tasks", "List tasks by status, lifecycle or direct parent", map[string]any{"statuses": strings, "lifecycle": str, "parent_id": str, "limit": integer}),
		tool("link_task_parent", "Add a task to another project", map[string]any{"id": str, "parent_id": str, "expected_version": integer}, "id", "parent_id"),
		tool("unlink_task_parent", "Remove a task from one project", map[string]any{"id": str, "parent_id": str}, "id", "parent_id"),
		tool("list_task_views", "List saved task lists and the selection for Today", map[string]any{}),
		tool("create_task_view", "Create a named task list", map[string]any{"name": str, "query_spec": query}, "name", "query_spec"),
		tool("update_task_view", "Replace a saved list definition", map[string]any{"id": str, "name": str, "query_spec": query}, "id", "name", "query_spec"),
		tool("delete_task_view", "Delete a saved list", map[string]any{"id": str}, "id"),
		tool("run_task_view", "Run a saved list for a logical date", map[string]any{"id": str, "logical_date": str}, "id", "logical_date"),
		tool("set_today_task_view", "Select a saved list for Today. Empty ID restores Next.", map[string]any{"id": str}, "id"),
	}
}

func (h *Handler) callTaskTool(w http.ResponseWriter, r *http.Request, requestID any, actor identity.Actor, name string, raw json.RawMessage) bool {
	var ids struct {
		ID          string `json:"id"`
		ParentID    string `json:"parent_id"`
		LogicalDate string `json:"logical_date"`
	}
	if len(raw) == 0 {
		raw = json.RawMessage("{}")
	}
	decode := func(out any) bool {
		if json.Unmarshal(raw, out) != nil {
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: requestID, Error: &rpcError{Code: -32602, Message: "invalid arguments"}})
			return false
		}
		return true
	}
	if !decode(&ids) {
		return true
	}
	ctx := r.Context()
	var result any
	var err error
	switch name {
	case "query_tasks":
		var in struct {
			Statuses  []string `json:"statuses"`
			Lifecycle string   `json:"lifecycle"`
			ParentID  string   `json:"parent_id"`
			Limit     int      `json:"limit"`
		}
		if !decode(&in) {
			return true
		}
		result, err = h.tasks.List(ctx, actor, protocol.ListTasksRequest{Statuses: in.Statuses, Lifecycle: in.Lifecycle, ParentID: in.ParentID, Limit: in.Limit})
	case "create_task":
		var in protocol.CreateTaskRequest
		if !decode(&in) {
			return true
		}
		result, err = h.tasks.Create(ctx, actor, in)
	case "update_task":
		var fields map[string]json.RawMessage
		if !decode(&fields) {
			return true
		}
		delete(fields, "id")
		raw, _ = json.Marshal(fields)
		var in protocol.UpdateTaskRequest
		if !decode(&in) {
			return true
		}
		result, err = h.tasks.Update(ctx, actor, ids.ID, in)
	case "delete_task":
		err = h.tasks.Delete(ctx, actor, ids.ID, "")
	case "link_task_parent":
		var in protocol.LinkTaskParentRequest
		if !decode(&in) {
			return true
		}
		result, err = h.tasks.LinkParent(ctx, actor, ids.ID, in)
	case "unlink_task_parent":
		result, err = h.tasks.UnlinkParent(ctx, actor, ids.ID, ids.ParentID, "")
	case "list_task_views":
		result, err = h.tasks.Views(ctx, actor)
	case "create_task_view", "update_task_view":
		var in protocol.TaskView
		if !decode(&in) {
			return true
		}
		if name == "update_task_view" && ids.ID == "" {
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: requestID, Error: &rpcError{Code: -32602, Message: "missing id"}})
			return true
		}
		id := ""
		if name == "update_task_view" {
			id = ids.ID
		}
		result, err = h.tasks.SaveView(ctx, actor, id, in)
	case "delete_task_view":
		err = h.tasks.DeleteView(ctx, actor, ids.ID)
	case "run_task_view":
		result, err = h.tasks.RunView(ctx, actor, ids.ID, ids.LogicalDate)
	case "set_today_task_view":
		var in struct {
			ID *string `json:"id"`
		}
		if !decode(&in) {
			return true
		}
		if in.ID == nil {
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: requestID, Error: &rpcError{Code: -32602, Message: "missing id"}})
			return true
		}
		err = h.tasks.SetTodayView(ctx, actor, *in.ID)
	default:
		return false
	}
	if err != nil {
		writeToolError(w, requestID, err)
	} else {
		writeToolJSON(w, requestID, result)
	}
	return true
}
