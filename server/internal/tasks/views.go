package tasks

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/platform"
)

func (s *Service) Views(ctx context.Context, actor identity.Actor) (protocol.TaskViews, error) {
	out := protocol.TaskViews{Items: []protocol.TaskView{}}
	if !actor.HasScope("tasks:read") {
		return out, ErrForbidden
	}
	rows, err := s.db.Query(ctx, `SELECT id::text,name,query_spec FROM task_views ORDER BY created_at,id`)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var v protocol.TaskView
		if err := rows.Scan(&v.ID, &v.Name, &v.Query); err != nil {
			return out, err
		}
		out.Items = append(out.Items, v)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = s.db.QueryRow(ctx, `SELECT value #>> '{}' FROM user_preferences WHERE key='today.task_view_id'`).Scan(&out.TodayViewID)
	if errors.Is(err, pgx.ErrNoRows) {
		err = nil
	}
	return out, err
}

func (s *Service) SaveView(ctx context.Context, actor identity.Actor, id string, v protocol.TaskView) (protocol.TaskView, error) {
	if !actor.HasScope("tasks:write") {
		return v, ErrForbidden
	}
	v.Name = strings.TrimSpace(v.Name)
	if v.Name == "" {
		return v, fmt.Errorf("%w: list needs a name", ErrBadRequest)
	}
	for _, status := range v.Query.Statuses {
		if !validStatus(status) {
			return v, fmt.Errorf("%w: invalid status", ErrBadRequest)
		}
	}
	if v.Query.ParentID != "" {
		if _, err := uuid.Parse(v.Query.ParentID); err != nil {
			return v, ErrBadRequest
		}
	}
	if v.Query.Statuses == nil {
		v.Query.Statuses = []string{}
	}
	spec, err := json.Marshal(v.Query)
	if err != nil {
		return v, err
	}
	if id == "" {
		v.ID = platform.NewID().String()
		_, err = s.db.Exec(ctx, `INSERT INTO task_views(id,name,query_spec,created_by_actor_id,updated_by_actor_id) VALUES($1,$2,$3,$4,$4)`, v.ID, v.Name, spec, actor.ID)
	} else {
		if _, err := uuid.Parse(id); err != nil {
			return v, ErrBadRequest
		}
		v.ID = id
		err = s.db.QueryRow(ctx, `UPDATE task_views SET name=$2,query_spec=$3,updated_by_actor_id=$4,updated_at=now() WHERE id=$1 RETURNING id::text`, id, v.Name, spec, actor.ID).Scan(&v.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			err = ErrNotFound
		}
	}
	return v, err
}

func (s *Service) DeleteView(ctx context.Context, actor identity.Actor, id string) error {
	if !actor.HasScope("tasks:write") {
		return ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrBadRequest
	}
	result, err := s.db.Exec(ctx, `DELETE FROM task_views WHERE id=$1`, id)
	if err == nil && result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) SetTodayView(ctx context.Context, actor identity.Actor, id string) error {
	if !actor.HasScope("tasks:write") {
		return ErrForbidden
	}
	if id == "" {
		_, err := s.db.Exec(ctx, `DELETE FROM user_preferences WHERE key='today.task_view_id'`)
		return err
	}
	if _, err := uuid.Parse(id); err != nil {
		return ErrBadRequest
	}
	result, err := s.db.Exec(ctx, `INSERT INTO user_preferences(key,value) SELECT 'today.task_view_id',to_jsonb(id::text) FROM task_views WHERE id=$1 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=now()`, id)
	if err == nil && result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func (s *Service) RunView(ctx context.Context, actor identity.Actor, id, logicalDate string) ([]protocol.Task, error) {
	if !actor.HasScope("tasks:read") {
		return nil, ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrBadRequest
	}
	if _, err := time.Parse(time.DateOnly, logicalDate); err != nil {
		return nil, fmt.Errorf("%w: logical_date must be YYYY-MM-DD", ErrBadRequest)
	}
	var query protocol.TaskViewQuery
	err := s.db.QueryRow(ctx, `SELECT query_spec FROM task_views WHERE id=$1`, id).Scan(&query)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	request := protocol.ListTasksRequest{Statuses: query.Statuses, ParentID: query.ParentID}
	if query.AvailableOnly {
		request.LogicalDate = logicalDate
	}
	return s.List(ctx, actor, request)
}
