package referral

import (
	"context"
	"crypto/rand"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

const RewardPercent = 0.10

type Service struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewService(pool *pgxpool.Pool, log *logger.Logger) *Service {
	return &Service{pool: pool, logger: log}
}

func (s *Service) ApplyCodeOnRegister(ctx context.Context, newUserID uuid.UUID, referralCode string) error {
	if s.pool == nil {
		return nil
	}
	code := strings.ToUpper(strings.TrimSpace(referralCode))
	if code == "" {
		return nil
	}
	var referrerID uuid.UUID
	err := s.pool.QueryRow(ctx, `
		SELECT id FROM users
		WHERE upper(referral_code) = $1 AND deleted_at IS NULL AND is_active = true
		LIMIT 1`, code).Scan(&referrerID)
	if err != nil {
		if err == pgx.ErrNoRows {
			return fmt.Errorf("invalid referral code")
		}
		return err
	}
	if referrerID == newUserID {
		return fmt.Errorf("cannot use your own referral code")
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE users SET referred_by = $2, updated_at = NOW()
		WHERE id = $1 AND referred_by IS NULL`, newUserID, referrerID)
	return err
}

func (s *Service) EnsureCodeAfterFirstLoan(ctx context.Context, userID uuid.UUID) (string, error) {
	if s.pool == nil {
		return "", nil
	}
	var existing *string
	err := s.pool.QueryRow(ctx, `SELECT referral_code FROM users WHERE id = $1`, userID).Scan(&existing)
	if err != nil {
		return "", err
	}
	if existing != nil && strings.TrimSpace(*existing) != "" {
		return strings.TrimSpace(*existing), nil
	}
	var n int
	_ = s.pool.QueryRow(ctx, `
		SELECT COUNT(*) FROM loans
		WHERE user_id = $1 AND status IN ('active','completed','approved')`, userID).Scan(&n)
	if n < 1 {
		return "", nil
	}
	for attempt := 0; attempt < 12; attempt++ {
		code, err := generateCode(8)
		if err != nil {
			return "", err
		}
		tag, err := s.pool.Exec(ctx, `
			UPDATE users SET referral_code = $2, updated_at = NOW()
			WHERE id = $1 AND (referral_code IS NULL OR referral_code = '')`, userID, code)
		if err == nil && tag.RowsAffected() > 0 {
			if s.logger != nil {
				s.logger.Info("referral code issued", "user_id", userID, "code", code)
			}
			return code, nil
		}
	}
	return "", fmt.Errorf("could not allocate referral code")
}

func (s *Service) OnLoanFullyPaid(ctx context.Context, loanID, borrowerID uuid.UUID, principal, interestRate float64, durationDays int, totalRepayment, amountPaid float64) error {
	if s.pool == nil {
		return nil
	}
	interest := principal * interestRate * float64(durationDays) / 365.0
	if interest <= 0 {
		interest = math.Max(0, totalRepayment-principal)
	}
	interest = math.Round(interest*100) / 100
	reward := math.Round(interest*RewardPercent*100) / 100
	if reward <= 0 {
		return nil
	}
	var referrerID *uuid.UUID
	err := s.pool.QueryRow(ctx, `SELECT referred_by FROM users WHERE id = $1`, borrowerID).Scan(&referrerID)
	if err != nil || referrerID == nil {
		return nil
	}
	if *referrerID == borrowerID {
		return nil
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO referral_rewards (
			id, referrer_id, referred_user_id, loan_id,
			principal, interest_amount, reward_amount, reward_percent, status, paid_at, created_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'credited',NOW(),NOW())
		ON CONFLICT (loan_id) DO NOTHING`,
		uuid.New(), *referrerID, borrowerID, loanID,
		principal, interest, reward, RewardPercent,
	)
	if err != nil {
		if s.logger != nil {
			s.logger.Error("referral reward insert failed", "loan_id", loanID, "error", err)
		}
		return err
	}
	if s.logger != nil {
		s.logger.Info("referral reward credited", "referrer_id", *referrerID, "loan_id", loanID, "reward", reward)
	}
	return nil
}

type Summary struct {
	Code          string      `json:"code"`
	HasCode       bool        `json:"has_code"`
	Message       string      `json:"message,omitempty"`
	TotalEarned   float64     `json:"total_earned"`
	FriendsCount  int         `json:"friends_referred"`
	RewardsCount  int         `json:"rewards_count"`
	RewardPercent float64     `json:"reward_percent"`
	Recent        []RewardRow `json:"recent_rewards"`
}

type RewardRow struct {
	ID            uuid.UUID `json:"id"`
	LoanID        uuid.UUID `json:"loan_id"`
	Interest      float64   `json:"interest_amount"`
	Reward        float64   `json:"reward_amount"`
	Status        string    `json:"status"`
	CreatedAt     time.Time `json:"created_at"`
	ReferredPhone string    `json:"referred_phone,omitempty"`
}

func (s *Service) GetSummary(ctx context.Context, userID uuid.UUID) (*Summary, error) {
	out := &Summary{RewardPercent: RewardPercent, Recent: []RewardRow{}}
	if s.pool == nil {
		return out, nil
	}
	var code *string
	_ = s.pool.QueryRow(ctx, `SELECT referral_code FROM users WHERE id = $1`, userID).Scan(&code)
	if code != nil && strings.TrimSpace(*code) != "" {
		out.Code = strings.TrimSpace(*code)
		out.HasCode = true
	} else {
		out.Message = "Your referral code unlocks after you take your first loan."
	}
	_ = s.pool.QueryRow(ctx, `SELECT COUNT(*) FROM users WHERE referred_by = $1 AND deleted_at IS NULL`, userID).Scan(&out.FriendsCount)
	_ = s.pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(reward_amount),0), COUNT(*) FROM referral_rewards
		WHERE referrer_id = $1 AND status = 'credited'`, userID).Scan(&out.TotalEarned, &out.RewardsCount)
	rows, err := s.pool.Query(ctx, `
		SELECT r.id, r.loan_id, r.interest_amount, r.reward_amount, r.status, r.created_at, COALESCE(u.phone,'')
		FROM referral_rewards r
		LEFT JOIN users u ON u.id = r.referred_user_id
		WHERE r.referrer_id = $1
		ORDER BY r.created_at DESC LIMIT 20`, userID)
	if err != nil {
		return out, nil
	}
	defer rows.Close()
	for rows.Next() {
		var rr RewardRow
		if err := rows.Scan(&rr.ID, &rr.LoanID, &rr.Interest, &rr.Reward, &rr.Status, &rr.CreatedAt, &rr.ReferredPhone); err == nil {
			out.Recent = append(out.Recent, rr)
		}
	}
	return out, nil
}

func generateCode(n int) (string, error) {
	const alphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return string(b), nil
}
