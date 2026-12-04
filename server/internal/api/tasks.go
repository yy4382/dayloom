package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
)

func (s *Server) registerTasks(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/tasks", s.handleListTasks)
	mux.HandleFunc("POST /api/v1/tasks", s.handleCreateTask)
	mux.HandleFunc("GET /api/v1/tasks/{id}", s.handleGetTask)
	mux.HandleFunc("PATCH /api/v1/tasks/{id}", s.handleUpdateTask)
	mux.HandleFunc("DELETE /api/v1/tasks/{id}", s.handleDeleteTask)
	mux.HandleFunc("POST /api/v1/tasks/{id}/parents", s.handleLinkTaskParent)
	mux.HandleFunc("DELETE /api/v1/tasks/{id}/parents/{parent_id}", s.handleUnlinkTaskParent)
}

func (s *Server) handleListTasks(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	q := r.URL.Query()
	req := protocol.ListTasksRequest{Lifecycle: q.Get("lifecycle"), ParentID: q.Get("parent_id"), LogicalDate: q.Get("logical_date")}
	if value := q.Get("status"); value != "" {
		req.Statuses = strings.Split(value, ",")
	}
	if value := q.Get("limit"); value != "" {
		limit, err := strconv.Atoi(value)
		if err != nil || limit <= 0 {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "limit must be a positive integer"})
			return
		}
		req.Limit = limit
	}
	items, err := s.tasks.List(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, protocol.ListTasksResponse{Items: items})
}

func (s *Server) handleGetTask(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	item, err := s.tasks.Get(r.Context(), actor, r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleCreateTask(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	var req protocol.CreateTaskRequest
	if !decodeTaskRequest(w, r, &req) {
		return
	}
	item, err := s.tasks.CreateWithKey(r.Context(), actor, req, r.Header.Get("Idempotency-Key"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleUpdateTask(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	var req protocol.UpdateTaskRequest
	if !decodeTaskRequest(w, r, &req) {
		return
	}
	item, err := s.tasks.Update(r.Context(), actor, r.PathValue("id"), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeleteTask(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	var expected *int64
	if raw := r.URL.Query().Get("expected_version"); raw != "" {
		version, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || version < 1 {
			writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "expected_version must be a positive integer"})
			return
		}
		expected = &version
	}
	if err := s.tasks.DeleteWithVersion(r.Context(), actor, r.PathValue("id"), r.URL.Query().Get("reason"), expected); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleLinkTaskParent(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	var req protocol.LinkTaskParentRequest
	if !decodeTaskRequest(w, r, &req) {
		return
	}
	item, err := s.tasks.LinkParent(r.Context(), actor, r.PathValue("id"), req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleUnlinkTaskParent(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	item, err := s.tasks.UnlinkParent(r.Context(), actor, r.PathValue("id"), r.PathValue("parent_id"), r.URL.Query().Get("reason"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func decodeTaskRequest(w http.ResponseWriter, r *http.Request, out any) bool {
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "invalid json"})
		return false
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "body must contain one JSON object"})
		return false
	}
	return true
}
