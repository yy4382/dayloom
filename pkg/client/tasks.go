package client

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/yy4382/dayloom/pkg/protocol"
)

func (c *Client) ListTasks(ctx context.Context, req protocol.ListTasksRequest) ([]protocol.Task, error) {
	q := url.Values{}
	if len(req.Statuses) > 0 {
		q.Set("status", strings.Join(req.Statuses, ","))
	}
	if req.Lifecycle != "" {
		q.Set("lifecycle", req.Lifecycle)
	}
	if req.ParentID != "" {
		q.Set("parent_id", req.ParentID)
	}
	if req.LogicalDate != "" {
		q.Set("logical_date", req.LogicalDate)
	}
	if req.Limit > 0 {
		q.Set("limit", strconv.Itoa(req.Limit))
	}
	path := "/api/v1/tasks"
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	var out protocol.ListTasksResponse
	if err := c.do(ctx, http.MethodGet, path, nil, &out, ""); err != nil {
		return nil, err
	}
	return out.Items, nil
}

func (c *Client) GetTask(ctx context.Context, id string) (protocol.Task, error) {
	var out protocol.Task
	err := c.do(ctx, http.MethodGet, "/api/v1/tasks/"+url.PathEscape(id), nil, &out, "")
	return out, err
}

func (c *Client) CreateTask(ctx context.Context, req protocol.CreateTaskRequest, key string) (protocol.Task, error) {
	var out protocol.Task
	err := c.do(ctx, http.MethodPost, "/api/v1/tasks", req, &out, key)
	return out, err
}

func (c *Client) UpdateTask(ctx context.Context, id string, req protocol.UpdateTaskRequest) (protocol.Task, error) {
	var out protocol.Task
	err := c.do(ctx, http.MethodPatch, "/api/v1/tasks/"+url.PathEscape(id), req, &out, "")
	return out, err
}

func (c *Client) DeleteTask(ctx context.Context, id string) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+url.PathEscape(id), nil, nil, "")
}

func (c *Client) DeleteTaskAtVersion(ctx context.Context, id string, version int64) error {
	return c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+url.PathEscape(id)+"?expected_version="+strconv.FormatInt(version, 10), nil, nil, "")
}

func (c *Client) LinkTaskParent(ctx context.Context, id string, req protocol.LinkTaskParentRequest) (protocol.Task, error) {
	var out protocol.Task
	err := c.do(ctx, http.MethodPost, "/api/v1/tasks/"+url.PathEscape(id)+"/parents", req, &out, "")
	return out, err
}

func (c *Client) UnlinkTaskParent(ctx context.Context, id, parentID string) (protocol.Task, error) {
	var out protocol.Task
	err := c.do(ctx, http.MethodDelete, "/api/v1/tasks/"+url.PathEscape(id)+"/parents/"+url.PathEscape(parentID), nil, &out, "")
	return out, err
}
