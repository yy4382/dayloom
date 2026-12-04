package journal

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yy4382/dayloom/pkg/protocol"
	"github.com/yy4382/dayloom/server/internal/identity"
	"github.com/yy4382/dayloom/server/internal/platform"
)

var (
	ErrForbidden  = errors.New("forbidden")
	ErrNotFound   = errors.New("journal card not found")
	ErrBadRequest = errors.New("invalid request")
)

type Service struct {
	db         *pgxpool.Pool
	cutoffHour int
}

func NewService(db *pgxpool.Pool, cutoffHour int) *Service {
	return &Service{db: db, cutoffHour: cutoffHour}
}

func (s *Service) Create(ctx context.Context, actor identity.Actor, req protocol.CreateJournalCardRequest) (protocol.JournalCard, error) {
	if !actor.HasScope("journal:write") {
		return protocol.JournalCard{}, ErrForbidden
	}
	content := strings.TrimSpace(req.RawContent)
	if content == "" {
		return protocol.JournalCard{}, fmt.Errorf("%w: raw_content is required", ErrBadRequest)
	}
	occurredAt := time.Now().UTC()
	if req.OccurredAt != nil {
		occurredAt = req.OccurredAt.UTC()
	}
	logicalDate := strings.TrimSpace(req.LogicalDate)
	if logicalDate == "" {
		logicalDate = platform.LogicalDate(occurredAt, s.cutoffHour)
	} else if _, err := time.Parse("2006-01-02", logicalDate); err != nil {
		return protocol.JournalCard{}, fmt.Errorf("%w: logical_date must be YYYY-MM-DD", ErrBadRequest)
	}

	tags := req.Tags
	if tags == nil {
		tags = []string{}
	}
	var externalID *string
	if trimmed := strings.TrimSpace(req.ExternalID); trimmed != "" {
		externalID = &trimmed
	}

	id := platform.NewID()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return protocol.JournalCard{}, err
	}
	defer tx.Rollback(ctx)

	var card protocol.JournalCard
	var logicalDateTime time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO journal_cards (
			id, logical_date, occurred_at, card_type, raw_content, tags,
			external_id, created_by_actor_id, updated_by_actor_id, source_kind
		)
		VALUES ($1, $2, $3, 'text', $4, $5, $6, $7, $7, $8)
		RETURNING id::text, logical_date, occurred_at, card_type, raw_content, tags,
		          created_by_actor_id::text, updated_by_actor_id::text, source_kind, created_at, updated_at
	`, id, logicalDate, occurredAt, content, tags, externalID, actor.ID, actor.Kind).Scan(
		&card.ID, &logicalDateTime, &card.OccurredAt, &card.CardType, &card.RawContent, &card.Tags,
		&card.CreatedByActorID, &card.UpdatedByActorID, &card.SourceKind, &card.CreatedAt, &card.UpdatedAt,
	)
	if err != nil {
		return protocol.JournalCard{}, err
	}
	card.LogicalDate = logicalDateTime.Format("2006-01-02")

	if err := writeAudit(ctx, tx, actor.ID, "create", id, req.Reason, nil, card); err != nil {
		return protocol.JournalCard{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return protocol.JournalCard{}, err
	}
	return card, nil
}

func (s *Service) List(ctx context.Context, actor identity.Actor, logicalDate string, limit int) ([]protocol.JournalCard, error) {
	if !actor.HasScope("journal:read") {
		return nil, ErrForbidden
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	var (
		rows pgx.Rows
		err  error
	)
	if strings.TrimSpace(logicalDate) != "" {
		if _, err := time.Parse("2006-01-02", logicalDate); err != nil {
			return nil, fmt.Errorf("%w: logical_date must be YYYY-MM-DD", ErrBadRequest)
		}
		rows, err = s.db.Query(ctx, `
			SELECT id::text, logical_date, occurred_at, card_type, raw_content, tags,
			       created_by_actor_id::text, updated_by_actor_id::text, source_kind, created_at, updated_at
			FROM journal_cards
			WHERE deleted_at IS NULL AND logical_date = $1
			ORDER BY occurred_at DESC, id DESC
			LIMIT $2
		`, logicalDate, limit)
	} else {
		rows, err = s.db.Query(ctx, `
			SELECT id::text, logical_date, occurred_at, card_type, raw_content, tags,
			       created_by_actor_id::text, updated_by_actor_id::text, source_kind, created_at, updated_at
			FROM journal_cards
			WHERE deleted_at IS NULL
			ORDER BY logical_date DESC, occurred_at DESC, id DESC
			LIMIT $1
		`, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	items := make([]protocol.JournalCard, 0)
	for rows.Next() {
		var card protocol.JournalCard
		var logicalDateTime time.Time
		if err := rows.Scan(
			&card.ID, &logicalDateTime, &card.OccurredAt, &card.CardType, &card.RawContent, &card.Tags,
			&card.CreatedByActorID, &card.UpdatedByActorID, &card.SourceKind, &card.CreatedAt, &card.UpdatedAt,
		); err != nil {
			return nil, err
		}
		card.LogicalDate = logicalDateTime.Format("2006-01-02")
		items = append(items, card)
	}
	return items, rows.Err()
}

func (s *Service) Update(ctx context.Context, actor identity.Actor, idStr string, req protocol.UpdateJournalCardRequest) (protocol.JournalCard, error) {
	if !actor.HasScope("journal:write") {
		return protocol.JournalCard{}, ErrForbidden
	}
	cardID, err := uuid.Parse(idStr)
	if err != nil {
		return protocol.JournalCard{}, fmt.Errorf("%w: invalid id", ErrBadRequest)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return protocol.JournalCard{}, err
	}
	defer tx.Rollback(ctx)

	before, err := getCardTx(ctx, tx, cardID)
	if err != nil {
		return protocol.JournalCard{}, err
	}

	newContent := before.RawContent
	if req.RawContent != nil {
		trimmed := strings.TrimSpace(*req.RawContent)
		if trimmed == "" {
			return protocol.JournalCard{}, fmt.Errorf("%w: raw_content cannot be empty", ErrBadRequest)
		}
		newContent = trimmed
	}
	newLogicalDate := before.LogicalDate
	if req.LogicalDate != nil {
		if _, err := time.Parse("2006-01-02", *req.LogicalDate); err != nil {
			return protocol.JournalCard{}, fmt.Errorf("%w: logical_date must be YYYY-MM-DD", ErrBadRequest)
		}
		newLogicalDate = *req.LogicalDate
	}
	newTags := before.Tags
	if req.Tags != nil {
		newTags = req.Tags
	}

	var after protocol.JournalCard
	var logicalDateTime time.Time
	err = tx.QueryRow(ctx, `
		UPDATE journal_cards
		SET raw_content = $2,
		    logical_date = $3,
		    tags = $4,
		    updated_by_actor_id = $5,
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
		RETURNING id::text, logical_date, occurred_at, card_type, raw_content, tags,
		          created_by_actor_id::text, updated_by_actor_id::text, source_kind, created_at, updated_at
	`, cardID, newContent, newLogicalDate, newTags, actor.ID).Scan(
		&after.ID, &logicalDateTime, &after.OccurredAt, &after.CardType, &after.RawContent, &after.Tags,
		&after.CreatedByActorID, &after.UpdatedByActorID, &after.SourceKind, &after.CreatedAt, &after.UpdatedAt,
	)
	if err != nil {
		return protocol.JournalCard{}, err
	}
	after.LogicalDate = logicalDateTime.Format("2006-01-02")

	if err := writeAudit(ctx, tx, actor.ID, "update", cardID, req.Reason, before, after); err != nil {
		return protocol.JournalCard{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return protocol.JournalCard{}, err
	}
	return after, nil
}

func (s *Service) Delete(ctx context.Context, actor identity.Actor, idStr string, reason string) error {
	if !actor.HasScope("journal:write") {
		return ErrForbidden
	}
	cardID, err := uuid.Parse(idStr)
	if err != nil {
		return fmt.Errorf("%w: invalid id", ErrBadRequest)
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	before, err := getCardTx(ctx, tx, cardID)
	if err != nil {
		return err
	}

	_, err = tx.Exec(ctx, `
		UPDATE journal_cards
		SET deleted_at = NOW(), updated_by_actor_id = $2, updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
	`, cardID, actor.ID)
	if err != nil {
		return err
	}

	if err := writeAudit(ctx, tx, actor.ID, "delete", cardID, reason, before, nil); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func getCardTx(ctx context.Context, tx pgx.Tx, cardID uuid.UUID) (protocol.JournalCard, error) {
	var card protocol.JournalCard
	var logicalDateTime time.Time
	err := tx.QueryRow(ctx, `
		SELECT id::text, logical_date, occurred_at, card_type, raw_content, tags,
		       created_by_actor_id::text, updated_by_actor_id::text, source_kind, created_at, updated_at
		FROM journal_cards
		WHERE id = $1 AND deleted_at IS NULL
	`, cardID).Scan(
		&card.ID, &logicalDateTime, &card.OccurredAt, &card.CardType, &card.RawContent, &card.Tags,
		&card.CreatedByActorID, &card.UpdatedByActorID, &card.SourceKind, &card.CreatedAt, &card.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return protocol.JournalCard{}, ErrNotFound
	}
	if err != nil {
		return protocol.JournalCard{}, err
	}
	card.LogicalDate = logicalDateTime.Format("2006-01-02")
	return card, nil
}

func writeAudit(ctx context.Context, tx pgx.Tx, actorID uuid.UUID, action string, entityID uuid.UUID, reason string, before, after any) error {
	var beforeJSON, afterJSON []byte
	var err error
	if before != nil {
		if beforeJSON, err = json.Marshal(before); err != nil {
			return err
		}
	}
	if after != nil {
		if afterJSON, err = json.Marshal(after); err != nil {
			return err
		}
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO audit_events (id, actor_id, module, action, entity_type, entity_id, reason, before_snapshot, after_snapshot)
		VALUES ($1, $2, 'journal', $3, 'journal_card', $4, NULLIF($5, ''), $6, $7)
	`, platform.NewID(), actorID, action, entityID, strings.TrimSpace(reason), beforeJSON, afterJSON)
	return err
}
