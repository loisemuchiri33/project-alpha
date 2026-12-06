package loan

import (
	"context"

	"github.com/google/uuid"
)

// ReferralHook is implemented by *referral.Service.
type ReferralHook interface {
	EnsureCodeAfterFirstLoan(ctx context.Context, userID uuid.UUID) (string, error)
	OnLoanFullyPaid(ctx context.Context, loanID, borrowerID uuid.UUID, principal, interestRate float64, durationDays int, totalRepayment, amountPaid float64) error
}
