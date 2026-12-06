-- +goose Up
-- +goose StatementBegin
--
-- 004 — Security & schema hardening
-- Goal: make the DB safe for production ops + intrusion investigation.
-- All statements are idempotent (IF NOT EXISTS / IF EXISTS) so this is safe
-- to run even if earlier migrations partially applied the same objects.
--

-- ---------------------------------------------------------------------------
-- 1. Users: ensure staff-critical columns & constraints exist
-- ---------------------------------------------------------------------------
ALTER TABLE users ADD COLUMN IF NOT EXISTS role VARCHAR(20) NOT NULL DEFAULT 'user';
ALTER TABLE users ADD COLUMN IF NOT EXISTS last_login_at TIMESTAMPTZ;

-- Unique email for staff lookup (case-insensitive). Borrowers may leave email empty.
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_email_unique
  ON users (lower(email))
  WHERE email IS NOT NULL AND email <> '' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_users_role
  ON users(role) WHERE deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_users_active_staff
  ON users(role, is_active)
  WHERE deleted_at IS NULL AND role IN ('agent', 'admin', 'superadmin');

COMMENT ON COLUMN users.role IS 'user | agent | admin | superadmin';

-- ---------------------------------------------------------------------------
-- 2. Loans: rejection + lifecycle documentation
-- ---------------------------------------------------------------------------
ALTER TABLE loans ADD COLUMN IF NOT EXISTS rejection_reason TEXT;
ALTER TABLE loans ADD COLUMN IF NOT EXISTS rejected_at TIMESTAMPTZ;
ALTER TABLE loans ADD COLUMN IF NOT EXISTS rejected_by UUID REFERENCES users(id);
ALTER TABLE loans ADD COLUMN IF NOT EXISTS approved_at TIMESTAMPTZ;

-- Status lifecycle used by the engine:
-- pending → approved → disbursement_pending → active
--                    ↘ disbursement_failed (retryable)
--          ↘ rejected
-- active → overdue → completed | written_off
COMMENT ON COLUMN loans.status IS
  'pending | approved | disbursement_pending | disbursement_failed | active | overdue | completed | rejected | written_off';

CREATE INDEX IF NOT EXISTS idx_loans_status_created
  ON loans(status, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_loans_approved_by
  ON loans(approved_by) WHERE approved_by IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 3. Audit logs — optimised for "what did the intruder do?" queries
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_audit_resource
  ON audit_logs(resource);

CREATE INDEX IF NOT EXISTS idx_audit_user_created
  ON audit_logs(user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_action_created
  ON audit_logs(action, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_ip_created
  ON audit_logs(ip_address, created_at DESC);

-- Fast filter for security desk: failed logins / OTP failures / privilege changes
CREATE INDEX IF NOT EXISTS idx_audit_security_actions
  ON audit_logs(created_at DESC)
  WHERE action IN (
    'login_failed', 'staff_otp_failed', 'staff_otp_sent', 'staff_otp_verified',
    'login', 'logout', 'password_changed',
    'create_worker', 'deactivate_worker',
    'approve_loan', 'reject_loan', 'disburse_loan_initiated', 'disburse_loan_failed',
    'review_kyc'
  );

-- ---------------------------------------------------------------------------
-- 4. Payment intents (STK Push binding) — ensure table exists
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS payment_intents (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id),
    loan_id UUID NOT NULL REFERENCES loans(id),
    amount DECIMAL(15,2) NOT NULL,
    phone_number VARCHAR(15) NOT NULL,
    checkout_request_id VARCHAR(80) UNIQUE,
    merchant_request_id VARCHAR(80),
    status VARCHAR(20) NOT NULL DEFAULT 'pending',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    completed_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS idx_payment_intents_loan ON payment_intents(loan_id);
CREATE INDEX IF NOT EXISTS idx_payment_intents_status ON payment_intents(status);
CREATE INDEX IF NOT EXISTS idx_payment_intents_checkout
  ON payment_intents(checkout_request_id) WHERE checkout_request_id IS NOT NULL;

COMMENT ON COLUMN payment_intents.status IS 'pending | completed | failed | expired';

-- ---------------------------------------------------------------------------
-- 5. Durable token denylist (replaces pure in-memory denylist for multi-instance)
--    Logout / forced revoke writes here; auth middleware checks Redis first,
--    falls back to this table.
-- ---------------------------------------------------------------------------
CREATE TABLE IF NOT EXISTS revoked_tokens (
    jti         VARCHAR(64) PRIMARY KEY,
    user_id     UUID REFERENCES users(id),
    expires_at  TIMESTAMPTZ NOT NULL,
    reason      VARCHAR(50) NOT NULL DEFAULT 'logout',
    created_at  TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_revoked_tokens_expires
  ON revoked_tokens(expires_at);

CREATE INDEX IF NOT EXISTS idx_revoked_tokens_user
  ON revoked_tokens(user_id) WHERE user_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 6. Transactions hardening
-- ---------------------------------------------------------------------------
CREATE UNIQUE INDEX IF NOT EXISTS idx_transactions_mpesa_receipt
  ON transactions(mpesa_receipt)
  WHERE mpesa_receipt IS NOT NULL AND mpesa_receipt <> '';

CREATE INDEX IF NOT EXISTS idx_transactions_checkout
  ON transactions(checkout_request_id)
  WHERE checkout_request_id IS NOT NULL;

-- ---------------------------------------------------------------------------
-- 7. KYC documents
-- ---------------------------------------------------------------------------
CREATE INDEX IF NOT EXISTS idx_kyc_status
  ON kyc_documents(verification_status);

CREATE INDEX IF NOT EXISTS idx_kyc_user_type
  ON kyc_documents(user_id, document_type);

-- +goose StatementEnd
