package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/yy4382/dayloom/pkg/protocol"
)

type Client struct {
	baseURL    string
	token      string
	httpClient *http.Client
}

func New(baseURL, token string) *Client {
	return &Client{
		baseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		token:   strings.TrimSpace(token),
		httpClient: &http.Client{
			Timeout: 15 * time.Second,
		},
	}
}

func (c *Client) Health(ctx context.Context) (protocol.HealthResponse, error) {
	var out protocol.HealthResponse
	if err := c.do(ctx, http.MethodGet, "/healthz", nil, &out, ""); err != nil {
		return out, err
	}
	return out, nil
}

func (c *Client) ListJournalCards(ctx context.Context, logicalDate string, limit int) ([]protocol.JournalCard, error) {
	q := url.Values{}
	if logicalDate != "" {
		q.Set("logical_date", logicalDate)
	}
	if limit > 0 {
		q.Set("limit", fmt.Sprintf("%d", limit))
	}
	path := "/api/v1/journal/cards"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out protocol.ListJournalCardsResponse
	if err := c.do(ctx, http.MethodGet, path, nil, &out, ""); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) CreateJournalCard(ctx context.Context, req protocol.CreateJournalCardRequest, idempotencyKey string) (protocol.JournalCard, error) {
	var out protocol.JournalCard
	if err := c.do(ctx, http.MethodPost, "/api/v1/journal/cards", req, &out, idempotencyKey); err != nil {
		return out, err
	}
	return out, nil
}

func (c *Client) UpdateJournalCard(ctx context.Context, id string, req protocol.UpdateJournalCardRequest) (protocol.JournalCard, error) {
	var out protocol.JournalCard
	if err := c.do(ctx, http.MethodPatch, "/api/v1/journal/cards/"+url.PathEscape(id), req, &out, ""); err != nil {
		return out, err
	}
	return out, nil
}

func (c *Client) DeleteJournalCard(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/journal/cards/"+url.PathEscape(id), nil, nil, "")
}

func (c *Client) do(ctx context.Context, method, path string, body any, out any, idempotencyKey string) error {
	if c.baseURL == "" {
		return fmt.Errorf("server URL is empty")
	}
	var reqBody io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
		reqBody = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reqBody)
	if err != nil {
		return fmt.Errorf("new request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return fmt.Errorf("read response: %w", err)
	}
	if resp.StatusCode >= 400 {
		var errResp protocol.ErrorResponse
		if json.Unmarshal(respBytes, &errResp) == nil && errResp.Error != "" {
			return fmt.Errorf("http %d: %s", resp.StatusCode, errResp.Error)
		}
		return fmt.Errorf("http %d: %s", resp.StatusCode, strings.TrimSpace(string(respBytes)))
	}
	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("decode response: %w", err)
		}
	}
	return nil
}
