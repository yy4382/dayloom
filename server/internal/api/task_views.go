package api

import (
	"net/http"

	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/tasks"
)

func (s *Server) registerTaskViews(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/tasks/views", func(w http.ResponseWriter, r *http.Request) {
		actor, _ := identity.ActorFromContext(r.Context())
		views, err := s.tasks.Views(r.Context(), actor)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, views)
	})
	save := func(w http.ResponseWriter, r *http.Request) {
		actor, _ := identity.ActorFromContext(r.Context())
		var v protocol.TaskView
		if !decodeTaskRequest(w, r, &v) {
			return
		}
		v, err := s.tasks.SaveView(r.Context(), actor, r.PathValue("id"), v)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			status = http.StatusCreated
		}
		writeJSON(w, status, v)
	}
	mux.HandleFunc("POST /api/v1/tasks/views", save)
	mux.HandleFunc("PATCH /api/v1/tasks/views/{id}", save)
	mux.HandleFunc("DELETE /api/v1/tasks/views/{id}", func(w http.ResponseWriter, r *http.Request) {
		actor, _ := identity.ActorFromContext(r.Context())
		if err := s.tasks.DeleteView(r.Context(), actor, r.PathValue("id")); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /api/v1/tasks/views/{id}/run", func(w http.ResponseWriter, r *http.Request) {
		actor, _ := identity.ActorFromContext(r.Context())
		var in struct {
			LogicalDate string `json:"logical_date"`
		}
		if !decodeTaskRequest(w, r, &in) {
			return
		}
		items, err := s.tasks.RunView(r.Context(), actor, r.PathValue("id"), in.LogicalDate)
		if err != nil {
			writeServiceError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": items})
	})
	mux.HandleFunc("PUT /api/v1/preferences/today/task-view", func(w http.ResponseWriter, r *http.Request) {
		actor, _ := identity.ActorFromContext(r.Context())
		var in struct {
			ID *string `json:"id"`
		}
		if !decodeTaskRequest(w, r, &in) {
			return
		}
		if in.ID == nil {
			writeServiceError(w, tasks.ErrBadRequest)
			return
		}
		if err := s.tasks.SetTodayView(r.Context(), actor, *in.ID); err != nil {
			writeServiceError(w, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
}
