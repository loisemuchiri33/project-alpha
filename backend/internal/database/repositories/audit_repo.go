package repositories

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

type AuditEntry struct {
	ID         uuid.UUID       `json:"id"`
	UserID     *uuid.UUID      `json:"user_id,omitempty"`
	WorkerName string          `json:"worker_name,omitempty"`
	Action     string          `json:"action"`
	Resource   string          `json:"resource"`
	ResourceID string          `json:"resource_id,omitempty"`
	IPAddress  string          `json:"ip_address,omitempty"`
	UserAgent  string          `json:"user_agent,omitempty"`
	Details    json.RawMessage `json:"details,omitempty"`
	CreatedAt  time.Time       `json:"created_at"`
	// RiskLevel is computed at read time for the security desk (not stored).
	RiskLevel string `json:"risk_level,omitempty"` // low | medium | high | critical
}

// AuditFilter lets the CEO/security desk narrow down what a possible intruder did.
type AuditFilter struct {
	Limit        int
	Action       string // exact match, e.g. "login_failed"
	UserID       *uuid.UUID
	IPAddress    string
	From         *time.Time
	To           *time.Time
	SecurityOnly bool // only high-signal intrusion / privilege events
}

// High-signal actions that help reconstruct an intrusion.
var securityActions = map[string]string{
	"login_failed":            "high",
	"staff_otp_failed":        "high",
	"staff_otp_sent":          "medium",
	"staff_otp_verified":      "medium",
	"login":                   "medium",
	"logout":                  "low",
	"password_changed":        "high",
	"create_worker":           "critical",
	"deactivate_worker":       "critical",
	"approve_loan":            "high",
	"reject_loan":             "medium",
	"disburse_loan_initiated": "critical",
	"disburse_loan_failed":    "high",
	"review_kyc":              "high",
	"api_access_sensitive":    "medium",
}

type AuditRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewAuditRepo(pool *pgxpool.Pool, log *logger.Logger) *AuditRepo {
	return &AuditRepo{pool: pool, logger: log}
}

func (r *AuditRepo) Log(ctx context.Context, e *AuditEntry) error {
	if r.pool == nil {
		return nil
	}
	if e.ID == uuid.Nil {
		e.ID = uuid.New()
	}
	if e.CreatedAt.IsZero() {
		e.CreatedAt = time.Now()
	}
	q := `INSERT INTO audit_logs (id, user_id, action, resource, resource_id, ip_address, user_agent, details, created_at)
		VALUES ($1,$2,$3,$4,$5,$6::inet,$7,$8,$9)`
	var uid interface{}
	if e.UserID != nil {
		uid = *e.UserID
	}
	var details interface{}
	if len(e.Details) > 0 {
		details = e.Details
	}
	ip := e.IPAddress
	if ip == "" {
		ip = "0.0.0.0"
	}
	_, err := r.pool.Exec(ctx, q, e.ID, uid, e.Action, e.Resource, nullStr(e.ResourceID), ip, nullStr(e.UserAgent), details, e.CreatedAt)
	return err
}

// List is kept for backward compatibility (simple recent feed).
func (r *AuditRepo) List(ctx context.Context, limit int) ([]AuditEntry, error) {
	return r.ListFiltered(ctx, AuditFilter{Limit: limit})
}

func (r *AuditRepo) ListFiltered(ctx context.Context, f AuditFilter) ([]AuditEntry, error) {
	if r.pool == nil {
		return []AuditEntry{}, nil
	}
	if f.Limit <= 0 || f.Limit > 1000 {
		f.Limit = 200
	}

	args := make([]interface{}, 0, 8)
	conds := []string{"1=1"}
	argN := 1

	if f.Action != "" {
		conds = append(conds, "a.action = $"+itoa(argN))
		args = append(args, f.Action)
		argN++
	}
	if f.UserID != nil {
		conds = append(conds, "a.user_id = $"+itoa(argN))
		args = append(args, *f.UserID)
		argN++
	}
	if f.IPAddress != "" {
		conds = append(conds, "host(a.ip_address) = $"+itoa(argN))
		args = append(args, f.IPAddress)
		argN++
	}
	if f.From != nil {
		conds = append(conds, "a.created_at >= $"+itoa(argN))
		args = append(args, *f.From)
		argN++
	}
	if f.To != nil {
		conds = append(conds, "a.created_at <= $"+itoa(argN))
		args = append(args, *f.To)
		argN++
	}
	if f.SecurityOnly {
		conds = append(conds, "a.action = ANY($"+itoa(argN)+"::text[])")
		keys := make([]string, 0, len(securityActions))
		for k := range securityActions {
			keys = append(keys, k)
		}
		args = append(args, keys)
		argN++
	}

	args = append(args, f.Limit)
	limitPlaceholder := "$" + itoa(argN)

	q := `
		SELECT a.id, a.user_id, COALESCE(u.first_name || ' ' || u.last_name, ''), a.action, a.resource,
			COALESCE(a.resource_id,''), COALESCE(host(a.ip_address)::text,''), COALESCE(a.user_agent,''),
			COALESCE(a.details, '{}'::jsonb), a.created_at
		FROM audit_logs a
		LEFT JOIN users u ON u.id = a.user_id
		WHERE ` + strings.Join(conds, " AND ") + `
		ORDER BY a.created_at DESC
		LIMIT ` + limitPlaceholder

	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var uid *uuid.UUID
		var details []byte
		if err := rows.Scan(&e.ID, &uid, &e.WorkerName, &e.Action, &e.Resource, &e.ResourceID, &e.IPAddress, &e.UserAgent, &details, &e.CreatedAt); err != nil {
			return nil, err
		}
		e.UserID = uid
		e.Details = details
		e.RiskLevel = riskForAction(e.Action)
		out = append(out, e)
	}
	if out == nil {
		out = []AuditEntry{}
	}
	return out, rows.Err()
}

func riskForAction(action string) string {
	if r, ok := securityActions[action]; ok {
		return r
	}
	return "low"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [12]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

func nullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}
