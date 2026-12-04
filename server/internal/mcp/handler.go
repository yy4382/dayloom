package mcp

import (
	"encoding/json"
	"io"
	"net/http"

	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/journal"
	"github.com/yy4382/dayloom/server/internal/tasks"
)

type Handler struct {
	version string
	journal *journal.Service
	tasks   *tasks.Service
}

func NewHandler(version string, journalSvc *journal.Service, taskSvc *tasks.Service) *Handler {
	return &Handler{version: version, journal: journalSvc, tasks: taskSvc}
}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      any             `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcResponse struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id,omitempty"`
	Result  any       `json:"result,omitempty"`
	Error   *rpcError `json:"error,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var req rpcRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&req); err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", Error: &rpcError{Code: -32700, Message: "parse error"}})
		return
	}

	switch req.Method {
	case "initialize":
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"protocolVersion": "2025-03-26",
				"capabilities":    map[string]any{"tools": map[string]any{}},
				"serverInfo":      map[string]any{"name": "dayloom", "version": h.version},
			},
		})
	case "notifications/initialized":
		w.WriteHeader(http.StatusAccepted)
	case "tools/list":
		writeRPC(w, rpcResponse{
			JSONRPC: "2.0",
			ID:      req.ID,
			Result: map[string]any{
				"tools": append([]map[string]any{
					{
						"name":        "create_journal_card",
						"description": "Create a plain text journal card",
						"inputSchema": map[string]any{
							"type":     "object",
							"required": []string{"raw_content"},
							"properties": map[string]any{
								"raw_content":  map[string]any{"type": "string"},
								"logical_date": map[string]any{"type": "string", "description": "YYYY-MM-DD"},
								"tags":         map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
								"reason":       map[string]any{"type": "string"},
							},
						},
					},
					{
						"name":        "list_journal_cards",
						"description": "List recent journal cards",
						"inputSchema": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"logical_date": map[string]any{"type": "string", "description": "YYYY-MM-DD"},
								"limit":        map[string]any{"type": "integer"},
							},
						},
					},
				}, taskToolSchemas()...),
			},
		})
	case "tools/call":
		h.handleToolCall(w, r, req)
	default:
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32601, Message: "method not found"}})
	}
}

func (h *Handler) handleToolCall(w http.ResponseWriter, r *http.Request, req rpcRequest) {
	actor, _ := identity.ActorFromContext(r.Context())
	var params struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	}
	if err := json.Unmarshal(req.Params, &params); err != nil {
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid params"}})
		return
	}

	switch params.Name {
	case "create_journal_card":
		var arg protocol.CreateJournalCardRequest
		if err := json.Unmarshal(params.Arguments, &arg); err != nil {
			writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "invalid arguments"}})
			return
		}
		card, err := h.journal.Create(r.Context(), actor, arg)
		if err != nil {
			writeToolError(w, req.ID, err)
			return
		}
		writeToolJSON(w, req.ID, card)
	case "list_journal_cards":
		var arg struct {
			LogicalDate string `json:"logical_date"`
			Limit       int    `json:"limit"`
		}
		_ = json.Unmarshal(params.Arguments, &arg)
		items, err := h.journal.List(r.Context(), actor, arg.LogicalDate, arg.Limit)
		if err != nil {
			writeToolError(w, req.ID, err)
			return
		}
		writeToolJSON(w, req.ID, protocol.ListJournalCardsResponse{Items: items})
	default:
		if h.callTaskTool(w, r, req.ID, actor, params.Name, params.Arguments) {
			return
		}
		writeRPC(w, rpcResponse{JSONRPC: "2.0", ID: req.ID, Error: &rpcError{Code: -32602, Message: "unknown tool"}})
	}
}

func writeToolJSON(w http.ResponseWriter, id any, v any) {
	b, _ := json.Marshal(v)
	writeRPC(w, rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"content": []map[string]any{
				{"type": "text", "text": string(b)},
			},
		},
	})
}

func writeToolError(w http.ResponseWriter, id any, err error) {
	writeRPC(w, rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Result: map[string]any{
			"isError": true,
			"content": []map[string]any{
				{"type": "text", "text": err.Error()},
			},
		},
	})
}

func writeRPC(w http.ResponseWriter, resp rpcResponse) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(resp)
}
