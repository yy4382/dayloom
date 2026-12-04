package tasks

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/platform"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrNotFound   = errors.New("task not found")
	ErrBadRequest = errors.New("invalid request")
	ErrConflict   = errors.New("task changed; reload before saving")
)

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service { return &Service{db: db} }

const taskColumns = `t.id::text, t.title, t.description, t.lifecycle, t.status, t.priority,
	t.scheduled_date::text, t.due_at, t.completed_at, t.tags, t.ref_ids::text[],
	ARRAY(SELECT e.parent_id::text FROM task_edges e JOIN tasks p ON p.id=e.parent_id
	      WHERE e.child_id=t.id AND p.deleted_at IS NULL ORDER BY e.sort_order, e.parent_id),
	t.external_id, t.created_by_actor_id::text, t.updated_by_actor_id::text, t.source_kind,
	t.created_at, t.updated_at, t.version`

func scanTask(row pgx.Row) (protocol.Task, error) {
	var item protocol.Task
	err := row.Scan(&item.ID, &item.Title, &item.Description, &item.Lifecycle, &item.Status,
		&item.Priority, &item.ScheduledDate, &item.DueAt, &item.CompletedAt, &item.Tags,
		&item.RefIDs, &item.ParentIDs, &item.ExternalID, &item.CreatedByActorID,
		&item.UpdatedByActorID, &item.SourceKind, &item.CreatedAt, &item.UpdatedAt, &item.Version)
	if errors.Is(err, pgx.ErrNoRows) {
		return item, ErrNotFound
	}
	return item, err
}

func (s *Service) Get(ctx context.Context, actor identity.Actor, id string) (protocol.Task, error) {
	if !actor.HasScope("tasks:read") {
		return protocol.Task{}, ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return protocol.Task{}, bad("invalid task id")
	}
	return scanTask(s.db.QueryRow(ctx, `SELECT `+taskColumns+` FROM tasks t WHERE t.id=$1 AND t.deleted_at IS NULL`, id))
}

func (s *Service) List(ctx context.Context, actor identity.Actor, req protocol.ListTasksRequest) ([]protocol.Task, error) {
	if !actor.HasScope("tasks:read") {
		return nil, ErrForbidden
	}
	if req.Limit < 0 || req.Limit > 10000 {
		return nil, bad("limit must be between 0 and 10000")
	}
	conditions := []string{"t.deleted_at IS NULL"}
	args := []any{}
	add := func(sql string, value any) {
		args = append(args, value)
		conditions = append(conditions, fmt.Sprintf(sql, len(args)))
	}
	if len(req.Statuses) > 0 {
		for _, status := range req.Statuses {
			if !validStatus(status) {
				return nil, bad("invalid status")
			}
		}
		add("t.status = ANY($%d::text[])", req.Statuses)
	}
	if req.Lifecycle != "" {
		if req.Lifecycle != "finite" && req.Lifecycle != "ongoing" {
			return nil, bad("invalid lifecycle")
		}
		add("t.lifecycle=$%d", req.Lifecycle)
	}
	if req.ParentID != "" {
		if _, err := uuid.Parse(req.ParentID); err != nil {
			return nil, bad("invalid parent_id")
		}
		add("EXISTS (SELECT 1 FROM task_edges e JOIN tasks p ON p.id=e.parent_id WHERE e.child_id=t.id AND p.deleted_at IS NULL AND e.parent_id=$%d)", req.ParentID)
	}
	if req.LogicalDate != "" {
		if err := validateDate(&req.LogicalDate); err != nil {
			return nil, err
		}
		add("(t.scheduled_date IS NULL OR t.scheduled_date <= $%d::date)", req.LogicalDate)
	}
	query := `SELECT ` + taskColumns + ` FROM tasks t WHERE ` + strings.Join(conditions, " AND ") + ` ORDER BY t.created_at, t.id`
	if req.Limit > 0 {
		args = append(args, req.Limit)
		query += fmt.Sprintf(` LIMIT $%d`, len(args))
	}
	rows, err := s.db.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make([]protocol.Task, 0)
	for rows.Next() {
		item, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

func (s *Service) Create(ctx context.Context, actor identity.Actor, req protocol.CreateTaskRequest) (protocol.Task, error) {
	return s.CreateWithKey(ctx, actor, req, "")
}

// The task, its parents, audit event and retry response commit together.
func (s *Service) CreateWithKey(ctx context.Context, actor identity.Actor, req protocol.CreateTaskRequest, key string) (protocol.Task, error) {
	if !actor.HasScope("tasks:write") {
		return protocol.Task{}, ErrForbidden
	}
	item := protocol.Task{ID: platform.NewID().String(), Title: strings.TrimSpace(req.Title), Description: req.Description,
		Lifecycle: req.Lifecycle, Status: req.Status, Priority: req.Priority, ScheduledDate: req.ScheduledDate,
		DueAt: req.DueAt, Tags: nonNil(req.Tags), RefIDs: nonNil(req.RefIDs), ParentIDs: nonNil(req.ParentIDs)}
	if item.Lifecycle == "" {
		item.Lifecycle = "finite"
	}
	if item.Status == "" {
		item.Status = "inbox"
		if item.Lifecycle == "ongoing" {
			item.Status = "active"
		} else if item.ScheduledDate != nil {
			item.Status = "todo"
		}
	}
	if value := strings.TrimSpace(req.ExternalID); value != "" {
		item.ExternalID = &value
	}
	if err := validateTask(&item); err != nil {
		return protocol.Task{}, err
	}
	if item.Status == "done" {
		now := time.Now().UTC()
		item.CompletedAt = &now
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return protocol.Task{}, err
	}
	defer tx.Rollback(ctx)
	key = strings.TrimSpace(key)
	if len(key) > 200 {
		return protocol.Task{}, bad("idempotency key is too long")
	}
	requestJSON, err := json.Marshal(req)
	if err != nil {
		return protocol.Task{}, err
	}
	hash := sha256.Sum256(append([]byte("POST /api/v1/tasks\n"), requestJSON...))
	requestHash := hex.EncodeToString(hash[:])
	if key != "" {
		var savedHash string
		var saved []byte
		err := tx.QueryRow(ctx, `SELECT request_hash, response_body FROM idempotency_records WHERE actor_id=$1 AND idempotency_key=$2`, actor.ID, key).Scan(&savedHash, &saved)
		if err == nil {
			if savedHash != requestHash {
				return protocol.Task{}, fmt.Errorf("%w: idempotency key reused with different payload", ErrConflict)
			}
			if err := json.Unmarshal(saved, &item); err != nil {
				return protocol.Task{}, err
			}
			return item, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return protocol.Task{}, err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO tasks (id,title,description,lifecycle,status,priority,scheduled_date,due_at,completed_at,tags,ref_ids,external_id,created_by_actor_id,updated_by_actor_id,source_kind)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::uuid[],$12,$13,$13,$14)`,
		item.ID, item.Title, item.Description, item.Lifecycle, item.Status, item.Priority, item.ScheduledDate, item.DueAt, item.CompletedAt, item.Tags, item.RefIDs, item.ExternalID, actor.ID, actor.Kind)
	if err != nil {
		return protocol.Task{}, mapDBError(err)
	}
	if err := replaceParents(ctx, tx, item.ID, item.ParentIDs); err != nil {
		return protocol.Task{}, err
	}
	after, err := getTaskTx(ctx, tx, item.ID)
	if err != nil {
		return protocol.Task{}, err
	}
	if err := writeAudit(ctx, tx, actor.ID, "create", item.ID, req.Reason, nil, after); err != nil {
		return protocol.Task{}, err
	}
	if key != "" {
		response, err := json.Marshal(after)
		if err != nil {
			return protocol.Task{}, err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO idempotency_records (actor_id,idempotency_key,request_hash,response_status,response_body) VALUES ($1,$2,$3,201,$4)`, actor.ID, key, requestHash, response); err != nil {
			return protocol.Task{}, mapDBError(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return protocol.Task{}, err
	}
	return after, nil
}

func (s *Service) Update(ctx context.Context, actor identity.Actor, id string, req protocol.UpdateTaskRequest) (protocol.Task, error) {
	if !actor.HasScope("tasks:write") {
		return protocol.Task{}, ErrForbidden
	}
	taskID, err := uuid.Parse(id)
	if err != nil {
		return protocol.Task{}, bad("invalid task id")
	}
	id = taskID.String()
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return protocol.Task{}, err
	}
	defer tx.Rollback(ctx)
	before, err := getTaskTx(ctx, tx, id)
	if err != nil {
		return protocol.Task{}, err
	}
	if req.ExpectedVersion != nil && *req.ExpectedVersion != before.Version {
		return protocol.Task{}, ErrConflict
	}
	after := before
	if req.Title != nil {
		after.Title = strings.TrimSpace(*req.Title)
	}
	if req.Description != nil {
		after.Description = *req.Description
	}
	if req.Lifecycle != nil {
		after.Lifecycle = *req.Lifecycle
	}
	if req.Status != nil {
		after.Status = *req.Status
	}
	if req.Priority != nil {
		after.Priority = *req.Priority
	}
	if req.ScheduledDate != nil {
		after.ScheduledDate = req.ScheduledDate
	}
	if req.ClearScheduledDate {
		after.ScheduledDate = nil
	}
	if req.DueAt != nil {
		after.DueAt = req.DueAt
	}
	if req.ClearDueAt {
		after.DueAt = nil
	}
	if req.Tags != nil {
		after.Tags = req.Tags
	}
	if req.RefIDs != nil {
		after.RefIDs = req.RefIDs
	}
	if req.ParentIDs != nil {
		after.ParentIDs = req.ParentIDs
	}
	if req.Status == nil && before.Status == "inbox" && req.ScheduledDate != nil && !req.ClearScheduledDate {
		after.Status = "todo"
	}
	if err := validateTask(&after); err != nil {
		return protocol.Task{}, err
	}
	if after.Status == "done" {
		if before.CompletedAt == nil {
			now := time.Now().UTC()
			after.CompletedAt = &now
		}
	} else {
		after.CompletedAt = nil
	}
	_, err = tx.Exec(ctx, `UPDATE tasks SET title=$2,description=$3,lifecycle=$4,status=$5,priority=$6,scheduled_date=$7,due_at=$8,completed_at=$9,tags=$10,ref_ids=$11::uuid[],updated_by_actor_id=$12,updated_at=clock_timestamp(),version=version+1 WHERE id=$1`,
		id, after.Title, after.Description, after.Lifecycle, after.Status, after.Priority, after.ScheduledDate, after.DueAt, after.CompletedAt, after.Tags, after.RefIDs, actor.ID)
	if err != nil {
		return protocol.Task{}, mapDBError(err)
	}
	if req.ParentIDs != nil {
		if err := replaceParents(ctx, tx, id, after.ParentIDs); err != nil {
			return protocol.Task{}, err
		}
	}
	after, err = getTaskTx(ctx, tx, id)
	if err != nil {
		return protocol.Task{}, err
	}
	if err := writeAudit(ctx, tx, actor.ID, "update", id, req.Reason, before, after); err != nil {
		return protocol.Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return protocol.Task{}, err
	}
	return after, nil
}

func (s *Service) Delete(ctx context.Context, actor identity.Actor, id, reason string) error {
	return s.DeleteWithVersion(ctx, actor, id, reason, nil)
}

func (s *Service) DeleteWithVersion(ctx context.Context, actor identity.Actor, id, reason string, expected *int64) error {
	if !actor.HasScope("tasks:write") {
		return ErrForbidden
	}
	if _, err := uuid.Parse(id); err != nil {
		return bad("invalid task id")
	}
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	before, err := getTaskTx(ctx, tx, id)
	if err != nil {
		return err
	}
	if expected != nil && *expected != before.Version {
		return ErrConflict
	}
	if _, err := tx.Exec(ctx, `UPDATE tasks SET deleted_at=NOW(),updated_at=clock_timestamp(),updated_by_actor_id=$2,version=version+1 WHERE id=$1`, id, actor.ID); err != nil {
		return err
	}
	if err := writeAudit(ctx, tx, actor.ID, "delete", id, reason, before, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Service) LinkParent(ctx context.Context, actor identity.Actor, id string, req protocol.LinkTaskParentRequest) (protocol.Task, error) {
	return s.changeParent(ctx, actor, id, req.ParentID, req.ExpectedVersion, req.Reason, false)
}

func (s *Service) UnlinkParent(ctx context.Context, actor identity.Actor, id, parentID, reason string) (protocol.Task, error) {
	return s.changeParent(ctx, actor, id, parentID, nil, reason, true)
}

func (s *Service) changeParent(ctx context.Context, actor identity.Actor, id, parentID string, expected *int64, reason string, remove bool) (protocol.Task, error) {
	if !actor.HasScope("tasks:write") {
		return protocol.Task{}, ErrForbidden
	}
	child, err := uuid.Parse(id)
	if err != nil {
		return protocol.Task{}, bad("invalid task id")
	}
	id = child.String()
	parent, err := uuid.Parse(parentID)
	if err != nil {
		return protocol.Task{}, bad("invalid parent id")
	}
	parentID = parent.String()
	tx, err := s.beginWrite(ctx)
	if err != nil {
		return protocol.Task{}, err
	}
	defer tx.Rollback(ctx)
	before, err := getTaskTx(ctx, tx, id)
	if err != nil {
		return protocol.Task{}, err
	}
	if expected != nil && *expected != before.Version {
		return protocol.Task{}, ErrConflict
	}
	parents := slices.Clone(before.ParentIDs)
	if remove {
		parents = slices.DeleteFunc(parents, func(value string) bool { return value == parentID })
	} else if !slices.Contains(parents, parentID) {
		parents = append(parents, parentID)
	}
	if err := replaceParents(ctx, tx, id, parents); err != nil {
		return protocol.Task{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE tasks SET updated_at=clock_timestamp(),updated_by_actor_id=$2,version=version+1 WHERE id=$1`, id, actor.ID); err != nil {
		return protocol.Task{}, err
	}
	after, err := getTaskTx(ctx, tx, id)
	if err != nil {
		return protocol.Task{}, err
	}
	action := "link_parent"
	if remove {
		action = "unlink_parent"
	}
	if err := writeAudit(ctx, tx, actor.ID, action, id, reason, before, after); err != nil {
		return protocol.Task{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return protocol.Task{}, err
	}
	return after, nil
}

func (s *Service) beginWrite(ctx context.Context) (pgx.Tx, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	// All graph mutations share one transaction lock so opposing links cannot both pass the cycle check.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1684109676, 1952543595)`); err != nil {
		_ = tx.Rollback(ctx)
		return nil, err
	}
	return tx, nil
}

func getTaskTx(ctx context.Context, tx pgx.Tx, id string) (protocol.Task, error) {
	return scanTask(tx.QueryRow(ctx, `SELECT `+taskColumns+` FROM tasks t WHERE t.id=$1 AND t.deleted_at IS NULL FOR UPDATE OF t`, id))
}

func replaceParents(ctx context.Context, tx pgx.Tx, id string, parents []string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM task_edges WHERE child_id=$1`, id); err != nil {
		return err
	}
	for order, parentID := range parents {
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM tasks WHERE id=$1 AND deleted_at IS NULL)`, parentID).Scan(&exists); err != nil {
			return err
		}
		if !exists {
			return bad("parent task does not exist")
		}
		if parentID == id {
			return bad("a task cannot contain itself")
		}
		var cycle bool
		err := tx.QueryRow(ctx, `WITH RECURSIVE descendants(id) AS (
			SELECT child_id FROM task_edges WHERE parent_id=$1
			UNION SELECT e.child_id FROM task_edges e JOIN descendants d ON e.parent_id=d.id
		) SELECT EXISTS(SELECT 1 FROM descendants WHERE id=$2)`, id, parentID).Scan(&cycle)
		if err != nil {
			return err
		}
		if cycle {
			return bad("parent relationship would create a cycle")
		}
		if _, err := tx.Exec(ctx, `INSERT INTO task_edges(parent_id,child_id,sort_order) VALUES ($1,$2,$3)`, parentID, id, order); err != nil {
			return mapDBError(err)
		}
	}
	return nil
}

func validateTask(item *protocol.Task) error {
	if item.Title == "" {
		return bad("title is required")
	}
	if len(item.Title) > 10000 {
		return bad("title is too long")
	}
	if (item.Lifecycle == "finite" && !slices.Contains([]string{"inbox", "todo", "next", "waiting", "someday", "done", "canceled"}, item.Status)) ||
		(item.Lifecycle == "ongoing" && !slices.Contains([]string{"active", "archived"}, item.Status)) ||
		(item.Lifecycle != "finite" && item.Lifecycle != "ongoing") {
		return bad("status is invalid for lifecycle")
	}
	if item.Priority < 0 || item.Priority > 3 {
		return bad("priority must be between 0 and 3")
	}
	if err := validateDate(item.ScheduledDate); err != nil {
		return err
	}
	if len(item.Tags) > 100 {
		return bad("at most 100 tags are allowed")
	}
	var err error
	if item.RefIDs, err = normalizeIDs(item.RefIDs); err != nil {
		return err
	}
	if item.ParentIDs, err = normalizeIDs(item.ParentIDs); err != nil {
		return err
	}
	return nil
}

func normalizeIDs(values []string) ([]string, error) {
	if len(values) > 1000 {
		return nil, bad("at most 1000 references are allowed")
	}
	result := make([]string, 0, len(values))
	for _, value := range values {
		id, err := uuid.Parse(value)
		if err != nil {
			return nil, bad("invalid referenced id")
		}
		if !slices.Contains(result, id.String()) {
			result = append(result, id.String())
		}
	}
	return result, nil
}

func validateDate(value *string) error {
	if value != nil {
		if _, err := time.Parse("2006-01-02", *value); err != nil {
			return bad("scheduled_date must be YYYY-MM-DD")
		}
	}
	return nil
}

func validStatus(status string) bool {
	return slices.Contains([]string{"inbox", "todo", "next", "waiting", "someday", "done", "canceled", "active", "archived"}, status)
}

func nonNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return slices.Clone(values)
}

func bad(message string) error { return fmt.Errorf("%w: %s", ErrBadRequest, message) }

func mapDBError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return fmt.Errorf("%w: external_id or relationship already exists", ErrConflict)
	}
	return err
}

func writeAudit(ctx context.Context, tx pgx.Tx, actorID uuid.UUID, action, id, reason string, before, after any) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		beforeJSON, err = json.Marshal(before)
		if err != nil {
			return err
		}
	}
	if after != nil {
		afterJSON, err = json.Marshal(after)
		if err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO audit_events (id,actor_id,module,action,entity_type,entity_id,reason,before_snapshot,after_snapshot)
		VALUES ($1,$2,'tasks',$3,'task',$4,NULLIF($5,''),$6,$7)`, platform.NewID(), actorID, action, id, strings.TrimSpace(reason), beforeJSON, afterJSON)
	return err
}
