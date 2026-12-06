package repositories

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/zeni-lending/backend/pkg/logger"
)

type Transaction struct {
	ID                uuid.UUID  `json:"id"`
	UserID            uuid.UUID  `json:"user_id"`
	LoanID            *uuid.UUID `json:"loan_id,omitempty"`
	Amount            float64    `json:"amount"`
	Type              string     `json:"type"`
	Status            string     `json:"status"`
	PaymentMethod     string     `json:"payment_method,omitempty"`
	MpesaReceipt      string     `json:"mpesa_receipt,omitempty"`
	CheckoutRequestID string     `json:"checkout_request_id,omitempty"`
	PhoneNumber       string     `json:"phone_number,omitempty"`
	Reference         string     `json:"reference,omitempty"`
	Description       string     `json:"description,omitempty"`
	PDFPath           string     `json:"pdf_path,omitempty"`
	PDFGeneratedAt    *time.Time `json:"pdf_generated_at,omitempty"`
	CompletedAt       *time.Time `json:"completed_at,omitempty"`
	CreatedAt         time.Time  `json:"created_at"`
	// Joined
	BorrowerName  string `json:"borrower_name,omitempty"`
	BorrowerPhone string `json:"borrower_phone,omitempty"`
}

type TransactionRepo struct {
	pool   *pgxpool.Pool
	logger *logger.Logger
}

func NewTransactionRepo(pool *pgxpool.Pool, log *logger.Logger) *TransactionRepo {
	return &TransactionRepo{pool: pool, logger: log}
}

func (r *TransactionRepo) Insert(ctx context.Context, t *Transaction) error {
	if r.pool == nil {
		return nil
	}
	if t.ID == uuid.Nil {
		t.ID = uuid.New()
	}
	if t.CreatedAt.IsZero() {
		t.CreatedAt = time.Now()
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO transactions (
			id, user_id, loan_id, amount, type, status, payment_method, mpesa_receipt,
			checkout_request_id, phone_number, reference, description, pdf_path, pdf_generated_at,
			completed_at, created_at, updated_at
		) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,NOW())`,
		t.ID, t.UserID, t.LoanID, t.Amount, t.Type, t.Status, txNullStr(t.PaymentMethod), txNullStr(t.MpesaReceipt),
		txNullStr(t.CheckoutRequestID), txNullStr(t.PhoneNumber), txNullStr(t.Reference), txNullStr(t.Description),
		txNullStr(t.PDFPath), t.PDFGeneratedAt, t.CompletedAt, t.CreatedAt,
	)
	return err
}

func txNullStr(s string) interface{} {
	if s == "" {
		return nil
	}
	return s
}

func (r *TransactionRepo) SetPDF(ctx context.Context, id uuid.UUID, path string) error {
	if r.pool == nil {
		return nil
	}
	now := time.Now()
	_, err := r.pool.Exec(ctx, `
		UPDATE transactions SET pdf_path=$2, pdf_generated_at=$3, updated_at=NOW() WHERE id=$1`,
		id, path, now)
	return err
}

func (r *TransactionRepo) FindByID(ctx context.Context, id uuid.UUID) (*Transaction, error) {
	if r.pool == nil {
		return nil, nil
	}
	var t Transaction
	err := r.pool.QueryRow(ctx, `
		SELECT t.id, t.user_id, t.loan_id, t.amount, t.type, t.status,
			COALESCE(t.payment_method,''), COALESCE(t.mpesa_receipt,''), COALESCE(t.checkout_request_id,''),
			COALESCE(t.phone_number,''), COALESCE(t.reference,''), COALESCE(t.description,''),
			COALESCE(t.pdf_path,''), t.pdf_generated_at, t.completed_at, t.created_at,
			COALESCE(u.first_name,'') || ' ' || COALESCE(u.last_name,''), COALESCE(u.phone,'')
		FROM transactions t
		JOIN users u ON u.id = t.user_id
		WHERE t.id = $1`, id).Scan(
		&t.ID, &t.UserID, &t.LoanID, &t.Amount, &t.Type, &t.Status,
		&t.PaymentMethod, &t.MpesaReceipt, &t.CheckoutRequestID,
		&t.PhoneNumber, &t.Reference, &t.Description,
		&t.PDFPath, &t.PDFGeneratedAt, &t.CompletedAt, &t.CreatedAt,
		&t.BorrowerName, &t.BorrowerPhone,
	)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *TransactionRepo) List(ctx context.Context, userID *uuid.UUID, limit int) ([]Transaction, error) {
	if r.pool == nil {
		return []Transaction{}, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `
		SELECT t.id, t.user_id, t.loan_id, t.amount, t.type, t.status,
			COALESCE(t.payment_method,''), COALESCE(t.mpesa_receipt,''), COALESCE(t.checkout_request_id,''),
			COALESCE(t.phone_number,''), COALESCE(t.reference,''), COALESCE(t.description,''),
			COALESCE(t.pdf_path,''), t.pdf_generated_at, t.completed_at, t.created_at,
			COALESCE(u.first_name,'') || ' ' || COALESCE(u.last_name,''), COALESCE(u.phone,'')
		FROM transactions t
		JOIN users u ON u.id = t.user_id`
	args := []interface{}{}
	if userID != nil {
		q += ` WHERE t.user_id = $1`
		args = append(args, *userID)
		q += ` ORDER BY t.created_at DESC LIMIT $2`
		args = append(args, limit)
	} else {
		q += ` ORDER BY t.created_at DESC LIMIT $1`
		args = append(args, limit)
	}
	rows, err := r.pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Transaction
	for rows.Next() {
		var t Transaction
		if err := rows.Scan(
			&t.ID, &t.UserID, &t.LoanID, &t.Amount, &t.Type, &t.Status,
			&t.PaymentMethod, &t.MpesaReceipt, &t.CheckoutRequestID,
			&t.PhoneNumber, &t.Reference, &t.Description,
			&t.PDFPath, &t.PDFGeneratedAt, &t.CompletedAt, &t.CreatedAt,
			&t.BorrowerName, &t.BorrowerPhone,
		); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if out == nil {
		out = []Transaction{}
	}
	return out, rows.Err()
}
