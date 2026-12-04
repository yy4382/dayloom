package api

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/journal"
	"github.com/yy4382/dayloom/server/internal/tasks"
)

type Server struct {
	version string
	db      *pgxpool.Pool
	idSvc   *identity.Service
	journal *journal.Service
	tasks   *tasks.Service
	mcp     http.Handler
}

func New(version string, db *pgxpool.Pool, idSvc *identity.Service, journalSvc *journal.Service, mcpHandler http.Handler) http.Handler {
	s := &Server{
		version: version,
		db:      db,
		idSvc:   idSvc,
		journal: journalSvc,
		tasks:   tasks.NewService(db),
		mcp:     mcpHandler,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.handleHealth)

	authed := http.NewServeMux()
	authed.HandleFunc("GET /api/v1/journal/cards", s.handleListJournalCards)
	authed.HandleFunc("POST /api/v1/journal/cards", s.handleCreateJournalCard)
	authed.HandleFunc("PATCH /api/v1/journal/cards/{id}", s.handleUpdateJournalCard)
	authed.HandleFunc("DELETE /api/v1/journal/cards/{id}", s.handleDeleteJournalCard)
	s.registerTasks(authed)
	s.registerTaskViews(authed)
	if s.mcp != nil {
		authed.Handle("/mcp", s.mcp)
	}

	mux.Handle("/api/", s.idSvc.AuthMiddleware(authed))
	if s.mcp != nil {
		mux.Handle("/mcp", s.idSvc.AuthMiddleware(authed))
	}
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, protocol.HealthResponse{
		Status:  "ok",
		Version: s.version,
	})
}

func (s *Server) handleListJournalCards(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	logicalDate := r.URL.Query().Get("logical_date")
	limit := 50
	if raw := r.URL.Query().Get("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil {
			limit = n
		}
	}
	items, err := s.journal.List(r.Context(), actor, logicalDate, limit)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, protocol.ListJournalCardsResponse{Items: items})
}

func (s *Server) handleCreateJournalCard(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "failed to read body"})
		return
	}

	idemKey := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	reqHash := hashBytes(bodyBytes)
	if idemKey != "" {
		var savedHash string
		var savedStatus int
		var savedBody []byte
		err := s.db.QueryRow(r.Context(), `
			SELECT request_hash, response_status, response_body
			FROM idempotency_records
			WHERE actor_id = $1 AND idempotency_key = $2
		`, actor.ID, idemKey).Scan(&savedHash, &savedStatus, &savedBody)
		if err == nil {
			if savedHash != reqHash {
				writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: "idempotency key reused with different payload"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(savedStatus)
			_, _ = w.Write(savedBody)
			return
		} else if !errors.Is(err, pgx.ErrNoRows) {
			writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Error: "idempotency lookup failed"})
			return
		}
	}

	var req protocol.CreateJournalCardRequest
	if err := json.Unmarshal(bodyBytes, &req); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "invalid json"})
		return
	}

	card, err := s.journal.Create(r.Context(), actor, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}

	respBytes, _ := json.Marshal(card)
	if idemKey != "" {
		_, _ = s.db.Exec(r.Context(), `
			INSERT INTO idempotency_records (actor_id, idempotency_key, request_hash, response_status, response_body)
			VALUES ($1, $2, $3, $4, $5)
			ON CONFLICT (actor_id, idempotency_key) DO NOTHING
		`, actor.ID, idemKey, reqHash, http.StatusCreated, respBytes)
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	_, _ = w.Write(respBytes)
}

func (s *Server) handleUpdateJournalCard(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	id := r.PathValue("id")
	var req protocol.UpdateJournalCardRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: "invalid json"})
		return
	}
	card, err := s.journal.Update(r.Context(), actor, id, req)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, card)
}

func (s *Server) handleDeleteJournalCard(w http.ResponseWriter, r *http.Request) {
	actor, _ := identity.ActorFromContext(r.Context())
	id := r.PathValue("id")
	if err := s.journal.Delete(r.Context(), actor, id, r.URL.Query().Get("reason")); err != nil {
		writeServiceError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeServiceError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, journal.ErrBadRequest), errors.Is(err, tasks.ErrBadRequest):
		writeJSON(w, http.StatusBadRequest, protocol.ErrorResponse{Error: err.Error()})
	case errors.Is(err, journal.ErrForbidden), errors.Is(err, tasks.ErrForbidden):
		writeJSON(w, http.StatusForbidden, protocol.ErrorResponse{Error: err.Error()})
	case errors.Is(err, journal.ErrNotFound), errors.Is(err, tasks.ErrNotFound):
		writeJSON(w, http.StatusNotFound, protocol.ErrorResponse{Error: err.Error()})
	case errors.Is(err, tasks.ErrConflict):
		writeJSON(w, http.StatusConflict, protocol.ErrorResponse{Error: err.Error()})
	default:
		writeJSON(w, http.StatusInternalServerError, protocol.ErrorResponse{Error: "internal server error"})
	}
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func hashBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
