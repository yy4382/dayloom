package identity

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/yy4382/dayloom/server/internal/platform"
)

type Actor struct {
	ID     uuid.UUID
	Name   string
	Kind   string
	Scopes []string
}

func (a Actor) HasScope(scope string) bool {
	return slices.Contains(a.Scopes, "*") || slices.Contains(a.Scopes, scope)
}

type ctxKey struct{}

func WithActor(ctx context.Context, a Actor) context.Context {
	return context.WithValue(ctx, ctxKey{}, a)
}

func ActorFromContext(ctx context.Context) (Actor, bool) {
	a, ok := ctx.Value(ctxKey{}).(Actor)
	return a, ok
}

func HashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

type Service struct {
	db *pgxpool.Pool
}

func NewService(db *pgxpool.Pool) *Service {
	return &Service{db: db}
}

// EnsureBootstrapToken idempotently ensures a default owner actor and token exist.
func (s *Service) EnsureBootstrapToken(ctx context.Context, rawToken string) error {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return nil
	}
	hash := HashToken(rawToken)
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM api_tokens WHERE token_hash = $1)`, hash).Scan(&exists); err != nil {
		return fmt.Errorf("check bootstrap token: %w", err)
	}
	if exists {
		return nil
	}

	prefix := rawToken
	if len(prefix) > 8 {
		prefix = prefix[:8]
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)

	var actorID uuid.UUID
	err = tx.QueryRow(ctx, `SELECT id FROM actors WHERE name = 'owner' AND kind = 'human_client' LIMIT 1`).Scan(&actorID)
	if errors.Is(err, pgx.ErrNoRows) {
		actorID = platform.NewID()
		_, err = tx.Exec(ctx, `
			INSERT INTO actors (id, name, kind, is_active)
			VALUES ($1, 'owner', 'human_client', TRUE)
		`, actorID)
	}
	if err != nil {
		return fmt.Errorf("ensure owner actor: %w", err)
	}

	_, err = tx.Exec(ctx, `
		INSERT INTO api_tokens (id, actor_id, token_hash, token_prefix, scopes)
		VALUES ($1, $2, $3, $4, $5)
	`, platform.NewID(), actorID, hash, prefix, []string{"*"})
	if err != nil {
		return fmt.Errorf("insert bootstrap token: %w", err)
	}
	return tx.Commit(ctx)
}

func (s *Service) Authenticate(ctx context.Context, rawToken string) (Actor, error) {
	rawToken = strings.TrimSpace(rawToken)
	if rawToken == "" {
		return Actor{}, errors.New("missing bearer token")
	}
	hash := HashToken(rawToken)

	var a Actor
	err := s.db.QueryRow(ctx, `
		SELECT a.id, a.name, a.kind, t.scopes
		FROM api_tokens t
		JOIN actors a ON a.id = t.actor_id
		WHERE t.token_hash = $1
		  AND t.revoked_at IS NULL
		  AND (t.expires_at IS NULL OR t.expires_at > NOW())
		  AND a.is_active = TRUE
	`, hash).Scan(&a.ID, &a.Name, &a.Kind, &a.Scopes)
	if err != nil {
		return Actor{}, errors.New("invalid or revoked token")
	}

	_, _ = s.db.Exec(ctx, `UPDATE api_tokens SET last_used_at = NOW() WHERE token_hash = $1`, hash)
	return a, nil
}

func (s *Service) AuthMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authz := r.Header.Get("Authorization")
		if !strings.HasPrefix(authz, "Bearer ") {
			http.Error(w, `{"error":"missing bearer token"}`, http.StatusUnauthorized)
			return
		}
		actor, err := s.Authenticate(r.Context(), strings.TrimPrefix(authz, "Bearer "))
		if err != nil {
			http.Error(w, `{"error":"unauthorized"}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(WithActor(r.Context(), actor)))
	})
}
