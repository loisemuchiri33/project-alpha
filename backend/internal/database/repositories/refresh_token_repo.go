package repositories

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

type RefreshTokenRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewRefreshTokenRepo(pool *pgxpool.Pool, log *logger.Logger) *RefreshTokenRepo {
	return &RefreshTokenRepo{pool: pool, logger: log}
}

func HashRefreshToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Store saves a new refresh token in a family (rotation chain).
func (r *RefreshTokenRepo) Store(ctx context.Context, userID, familyID uuid.UUID, rawToken string, expiresAt time.Time, ip, ua string) error {
	if r.pool == nil {
		return nil
	}
	hash := HashRefreshToken(rawToken)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO refresh_tokens (id, user_id, token_hash, family_id, expires_at, user_agent, ip_address, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::inet, NOW())
	`, uuid.New(), userID, hash, familyID, expiresAt, nullStr(ua), nullStrIP(ip))
	return err
}

type RefreshRow struct {
	ID        uuid.UUID
	UserID    uuid.UUID
	FamilyID  uuid.UUID
	ExpiresAt time.Time
	RevokedAt *time.Time
}

// GetByHash returns the row for a refresh token hash.
func (r *RefreshTokenRepo) GetByHash(ctx context.Context, hash string) (*RefreshRow, error) {
	if r.pool == nil {
		return nil, nil
	}
	var row RefreshRow
	err := r.pool.QueryRow(ctx, `
		SELECT id, user_id, family_id, expires_at, revoked_at
		FROM refresh_tokens WHERE token_hash = $1
	`, hash).Scan(&row.ID, &row.UserID, &row.FamilyID, &row.ExpiresAt, &row.RevokedAt)
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// Rotate marks old token revoked, links replacement, stores new token.
func (r *RefreshTokenRepo) Rotate(ctx context.Context, oldID, userID, familyID uuid.UUID, newRaw string, expiresAt time.Time, ip, ua string) error {
	if r.pool == nil {
		return nil
	}
	newID := uuid.New()
	hash := HashRefreshToken(newRaw)
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	_, err = tx.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW(), replaced_by = $2
		WHERE id = $1 AND revoked_at IS NULL
	`, oldID, newID)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO refresh_tokens (id, user_id, token_hash, family_id, expires_at, user_agent, ip_address, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7::inet, NOW())
	`, newID, userID, hash, familyID, expiresAt, nullStr(ua), nullStrIP(ip))
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RevokeFamily invalidates an entire rotation family (reuse detection / theft response).
func (r *RefreshTokenRepo) RevokeFamily(ctx context.Context, familyID uuid.UUID) error {
	if r.pool == nil {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW()
		WHERE family_id = $1 AND revoked_at IS NULL
	`, familyID)
	return err
}

// RevokeUser revokes all refresh tokens for a user (password change / deactivate).
func (r *RefreshTokenRepo) RevokeUser(ctx context.Context, userID uuid.UUID) error {
	if r.pool == nil {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE refresh_tokens SET revoked_at = NOW()
		WHERE user_id = $1 AND revoked_at IS NULL
	`, userID)
	return err
}

func nullStrIP(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}


// Adapter for auth.RefreshTokenStore
func (r *RefreshTokenRepo) Lookup(ctx context.Context, hash string) (id, userID, familyID uuid.UUID, expiresAt time.Time, revoked bool, err error) {
	row, e := r.GetByHash(ctx, hash)
	if e != nil || row == nil {
		return uuid.Nil, uuid.Nil, uuid.Nil, time.Time{}, false, e
	}
	rev := row.RevokedAt != nil
	return row.ID, row.UserID, row.FamilyID, row.ExpiresAt, rev, nil
}
