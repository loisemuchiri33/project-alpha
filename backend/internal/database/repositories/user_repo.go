package repositories

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/internal/auth"
	"github.com/zeni-lending/backend/pkg/logger"
)

type UserRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewUserRepo(pool *pgxpool.Pool, log *logger.Logger) *UserRepo {
	return &UserRepo{pool: pool, logger: log}
}

func (r *UserRepo) Create(ctx context.Context, user *auth.User) error {
	if user.Role == "" {
		user.Role = "user"
	}
	q := `INSERT INTO users (id, phone, email, first_name, last_name, password_hash, role,
		kyc_status, credit_score, risk_level, loan_limit, is_active, is_phone_verified, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)`
	_, err := r.pool.Exec(ctx, q,
		user.ID, user.Phone, user.Email, user.FirstName, user.LastName, user.PasswordHash, user.Role,
		user.KYCStatus, user.CreditScore, user.RiskLevel, user.LoanLimit, user.IsActive,
		user.IsPhoneVerified, user.CreatedAt, user.UpdatedAt,
	)
	return err
}

func (r *UserRepo) FindByPhone(ctx context.Context, phone string) (*auth.User, error) {
	q := `SELECT id, phone, email, first_name, last_name, password_hash, COALESCE(role,'user'), kyc_status, credit_score,
		risk_level, loan_limit, is_active, is_phone_verified, created_at, updated_at
		FROM users WHERE phone=$1 AND deleted_at IS NULL`
	var u auth.User
	err := r.pool.QueryRow(ctx, q, phone).Scan(
		&u.ID, &u.Phone, &u.Email, &u.FirstName, &u.LastName, &u.PasswordHash, &u.Role,
		&u.KYCStatus, &u.CreditScore, &u.RiskLevel, &u.LoanLimit, &u.IsActive,
		&u.IsPhoneVerified, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrUserNotFound
	}
	return &u, err
}

func (r *UserRepo) FindByID(ctx context.Context, id uuid.UUID) (*auth.User, error) {
	q := `SELECT id, phone, email, first_name, last_name, password_hash, COALESCE(role,'user'), kyc_status, credit_score,
		risk_level, loan_limit, is_active, is_phone_verified, created_at, updated_at
		FROM users WHERE id=$1 AND deleted_at IS NULL`
	var u auth.User
	err := r.pool.QueryRow(ctx, q, id).Scan(
		&u.ID, &u.Phone, &u.Email, &u.FirstName, &u.LastName, &u.PasswordHash, &u.Role,
		&u.KYCStatus, &u.CreditScore, &u.RiskLevel, &u.LoanLimit, &u.IsActive,
		&u.IsPhoneVerified, &u.CreatedAt, &u.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, auth.ErrUserNotFound
	}
	return &u, err
}

func (r *UserRepo) Update(ctx context.Context, user *auth.User) error {
	user.UpdatedAt = time.Now()
	q := `UPDATE users SET email=$2, first_name=$3, last_name=$4, kyc_status=$5, credit_score=$6,
		risk_level=$7, loan_limit=$8, is_active=$9, is_phone_verified=$10, role=$11, updated_at=$12
		WHERE id=$1 AND deleted_at IS NULL`
	_, err := r.pool.Exec(ctx, q, user.ID, user.Email, user.FirstName, user.LastName,
		user.KYCStatus, user.CreditScore, user.RiskLevel, user.LoanLimit, user.IsActive,
		user.IsPhoneVerified, user.Role, user.UpdatedAt)
	return err
}

func (r *UserRepo) UpdatePassword(ctx context.Context, userID uuid.UUID, hash string) error {
	_, err := r.pool.Exec(ctx, `UPDATE users SET password_hash=$2, updated_at=$3 WHERE id=$1`,
		userID, hash, time.Now())
	return err
}

func (r *UserRepo) CountActiveUsers(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE is_active=true AND deleted_at IS NULL`).Scan(&n)
	return n, err
}

func (r *UserRepo) CountPendingKYC(ctx context.Context) (int, error) {
	var n int
	err := r.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE kyc_status IN ('pending','submitted') AND deleted_at IS NULL`).Scan(&n)
	return n, err
}

// BorrowerRow is a contact card for ops (workers portal).
type BorrowerRow struct {
	ID              uuid.UUID  `json:"id"`
	Phone           string     `json:"phone"`
	Email           string     `json:"email"`
	FirstName       string     `json:"first_name"`
	LastName        string     `json:"last_name"`
	KYCStatus       string     `json:"kyc_status"`
	IsActive        bool       `json:"is_active"`
	LoanLimit       float64    `json:"loan_limit"`
	ActiveLoans     int        `json:"active_loans"`
	OverdueLoans    int        `json:"overdue_loans"`
	PendingLoans    int        `json:"pending_loans"`
	LatestLoanID    *uuid.UUID `json:"latest_loan_id,omitempty"`
	LatestLoanStatus string    `json:"latest_loan_status,omitempty"`
	CreatedAt       time.Time  `json:"created_at"`
}

// ListBorrowers returns borrowers (role=user) with optional filter:
// all | active | pending_kyc | active_loans | overdue | pending_loans
func (r *UserRepo) ListBorrowers(ctx context.Context, filter string, limit int) ([]BorrowerRow, error) {
	if r.pool == nil {
		return []BorrowerRow{}, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	filter = strings.TrimSpace(strings.ToLower(filter))
	if filter == "" {
		filter = "all"
	}

	where := `u.deleted_at IS NULL AND COALESCE(u.role,'user') = 'user'`
	switch filter {
	case "active":
		where += ` AND u.is_active = true`
	case "pending_kyc":
		where += ` AND u.kyc_status IN ('pending','submitted','not_submitted')`
	case "active_loans":
		where += ` AND EXISTS (SELECT 1 FROM loans l WHERE l.user_id = u.id AND l.status = 'active')`
	case "overdue":
		where += ` AND EXISTS (SELECT 1 FROM loans l WHERE l.user_id = u.id AND l.status = 'overdue')`
	case "pending_loans":
		where += ` AND EXISTS (SELECT 1 FROM loans l WHERE l.user_id = u.id AND l.status = 'pending')`
	case "all":
		// no extra filter
	default:
		where += ` AND u.is_active = true`
	}

	q := `
		SELECT u.id, u.phone, COALESCE(u.email,''), u.first_name, u.last_name,
			COALESCE(u.kyc_status,''), u.is_active, COALESCE(u.loan_limit,0),
			(SELECT COUNT(*) FROM loans l WHERE l.user_id = u.id AND l.status = 'active'),
			(SELECT COUNT(*) FROM loans l WHERE l.user_id = u.id AND l.status = 'overdue'),
			(SELECT COUNT(*) FROM loans l WHERE l.user_id = u.id AND l.status = 'pending'),
			(SELECT l.id FROM loans l WHERE l.user_id = u.id ORDER BY l.created_at DESC LIMIT 1),
			(SELECT l.status FROM loans l WHERE l.user_id = u.id ORDER BY l.created_at DESC LIMIT 1),
			u.created_at
		FROM users u
		WHERE ` + where + `
		ORDER BY u.created_at DESC
		LIMIT $1`

	rows, err := r.pool.Query(ctx, q, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BorrowerRow
	for rows.Next() {
		var b BorrowerRow
		var latestID *uuid.UUID
		var latestStatus *string
		if err := rows.Scan(
			&b.ID, &b.Phone, &b.Email, &b.FirstName, &b.LastName,
			&b.KYCStatus, &b.IsActive, &b.LoanLimit,
			&b.ActiveLoans, &b.OverdueLoans, &b.PendingLoans,
			&latestID, &latestStatus, &b.CreatedAt,
		); err != nil {
			return nil, err
		}
		b.LatestLoanID = latestID
		if latestStatus != nil {
			b.LatestLoanStatus = *latestStatus
		}
		out = append(out, b)
	}
	if out == nil {
		out = []BorrowerRow{}
	}
	return out, rows.Err()
}

// CloseAccount suspends or closes a borrower account (fraud investigation / maintenance).
func (r *UserRepo) CloseAccount(ctx context.Context, userID, actorID uuid.UUID, status, reason string) error {
	if r.pool == nil {
		return errors.New("database unavailable")
	}
	status = strings.ToLower(strings.TrimSpace(status))
	if status != "closed" && status != "suspended" {
		status = "closed"
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE users SET
			account_status = $2,
			is_active = false,
			closed_at = NOW(),
			closed_by = $3,
			close_reason = $4,
			updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL AND COALESCE(role,'user') = 'user'`,
		userID, status, actorID, reason)
	return err
}

// ReopenAccount restores a closed/suspended borrower.
func (r *UserRepo) ReopenAccount(ctx context.Context, userID uuid.UUID) error {
	if r.pool == nil {
		return errors.New("database unavailable")
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE users SET
			account_status = 'active',
			is_active = true,
			closed_at = NULL,
			closed_by = NULL,
			close_reason = NULL,
			updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL`, userID)
	return err
}

// AccountStatus returns account_status for login/apply gates.
func (r *UserRepo) AccountStatus(ctx context.Context, userID uuid.UUID) (string, error) {
	if r.pool == nil {
		return "active", nil
	}
	var s string
	err := r.pool.QueryRow(ctx, `
		SELECT COALESCE(account_status,'active') FROM users WHERE id=$1 AND deleted_at IS NULL`, userID).Scan(&s)
	if err != nil {
		return "", err
	}
	return s, nil
}
