# Zeni referral program

## Rules
1. Referral **code is created after the user’s first loan** (active / approved / completed).
2. Friend signs up with that code → stored as `users.referred_by`.
3. When that friend **fully pays** a loan, referrer earns **10% of the interest** on that loan.
4. One reward per loan (`referral_rewards`, unique on `loan_id`).

## Install
```bash
cd ~/OneDrive/Desktop/New\ folder/zeni
unzip -o ~/Downloads/zeni-referral.zip -d /tmp/zeni-ref
cp /tmp/zeni-ref/backend/migrations/008_referral_rewards.up.sql backend/migrations/
cp -R /tmp/zeni-ref/backend/internal/referral backend/internal/
cp /tmp/zeni-ref/backend/internal/handlers/referral_handler.go backend/internal/handlers/
cp /tmp/zeni-ref/backend/internal/loan/referral_hook.go backend/internal/loan/
cp /tmp/zeni-ref/REFERRAL.md .

docker exec -i zeni-postgres psql -U zeni -d zeni < backend/migrations/008_referral_rewards.up.sql
```

## Wire (small edits)

### RegisterRequest (`internal/auth/service.go`)
```go
ReferralCode string `json:"referral_code"`
```
After creating the user, call `ApplyCodeOnRegister`.

### Loan payment (`RecordPayment`)
When `loan.Status == "completed"`, call `OnLoanFullyPaid(...)`.

### After disburse / active loan
Call `EnsureCodeAfterFirstLoan(ctx, userID)`.

### Router
```go
user.GET("/referral", refHandler.GetMine)
```

## Example
Loan 10,000 KES @ 15% for 30 days → interest ≈ 123.29 → referrer gets ≈ **12.33 KES** after full repayment.
