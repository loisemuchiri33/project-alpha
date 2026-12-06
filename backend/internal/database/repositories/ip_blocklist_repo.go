package repositories

import (
	"context"
	"net"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

type IPBlocklistRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewIPBlocklistRepo(pool *pgxpool.Pool, log *logger.Logger) *IPBlocklistRepo {
	return &IPBlocklistRepo{pool: pool, logger: log}
}

func (r *IPBlocklistRepo) IsBlocked(ctx context.Context, ip string) (bool, time.Time, error) {
	if r == nil || r.pool == nil || ip == "" {
		return false, time.Time{}, nil
	}
	if net.ParseIP(ip) == nil {
		return false, time.Time{}, nil
	}
	var until time.Time
	err := r.pool.QueryRow(ctx, `
		SELECT blocked_until FROM ip_blocklist
		WHERE host(ip_address) = $1 AND blocked_until > NOW()
	`, ip).Scan(&until)
	if err != nil {
		// no rows or other — treat as not blocked
		return false, time.Time{}, nil
	}
	return true, until, nil
}

// RecordAbuse increments hits; when threshold exceeded, extends block.
func (r *IPBlocklistRepo) RecordAbuse(ctx context.Context, ip, reason string, blockFor time.Duration) error {
	if r == nil || r.pool == nil || ip == "" {
		return nil
	}
	if reason == "" {
		reason = "abuse"
	}
	if blockFor <= 0 {
		blockFor = time.Hour
	}
	until := time.Now().Add(blockFor)
	_, err := r.pool.Exec(ctx, `
		INSERT INTO ip_blocklist (ip_address, reason, hits, blocked_until, created_at, updated_at)
		VALUES ($1::inet, $2, 1, $3, NOW(), NOW())
		ON CONFLICT (ip_address) DO UPDATE SET
			hits = ip_blocklist.hits + 1,
			reason = EXCLUDED.reason,
			blocked_until = GREATEST(ip_blocklist.blocked_until, EXCLUDED.blocked_until),
			updated_at = NOW()
	`, ip, reason, until)
	return err
}
