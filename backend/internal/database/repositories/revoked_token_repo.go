package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

// RevokedTokenRepo persists JWT denylist entries so logout works across API replicas
// and survives process restarts.
type RevokedTokenRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewRevokedTokenRepo(pool *pgxpool.Pool, log *logger.Logger) *RevokedTokenRepo {
	return &RevokedTokenRepo{pool: pool, logger: log}
}

func (r *RevokedTokenRepo) Revoke(ctx context.Context, jti string, userID *uuid.UUID, expiresAt time.Time, reason string) error {
	if r.pool == nil || jti == "" {
		return nil
	}
	if reason == "" {
		reason = "logout"
	}
	if expiresAt.IsZero() {
		expiresAt = time.Now().Add(24 * time.Hour)
	}
	var uid interface{}
	if userID != nil {
		uid = *userID
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO revoked_tokens (jti, user_id, expires_at, reason, created_at)
		VALUES ($1, $2, $3, $4, NOW())
		ON CONFLICT (jti) DO UPDATE SET expires_at = EXCLUDED.expires_at, reason = EXCLUDED.reason
	`, jti, uid, expiresAt, reason)
	return err
}

func (r *RevokedTokenRepo) IsRevoked(ctx context.Context, jti string) (bool, error) {
	if r.pool == nil || jti == "" {
		return false, nil
	}
	var exists bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM revoked_tokens
			WHERE jti = $1 AND expires_at > NOW()
		)
	`, jti).Scan(&exists)
	return exists, err
}

// PurgeExpired removes old rows (call periodically from a worker if desired).
func (r *RevokedTokenRepo) PurgeExpired(ctx context.Context) (int64, error) {
	if r.pool == nil {
		return 0, nil
	}
	tag, err := r.pool.Exec(ctx, `DELETE FROM revoked_tokens WHERE expires_at < NOW()`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
