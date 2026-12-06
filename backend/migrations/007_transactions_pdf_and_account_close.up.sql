-- 007: Transaction PDFs for audit trail + borrower account close/suspend

ALTER TABLE transactions
  ADD COLUMN IF NOT EXISTS pdf_path TEXT,
  ADD COLUMN IF NOT EXISTS pdf_generated_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS created_by UUID REFERENCES users(id);

CREATE INDEX IF NOT EXISTS idx_transactions_reference ON transactions(reference);
CREATE INDEX IF NOT EXISTS idx_transactions_mpesa ON transactions(mpesa_receipt);

-- Account closure / investigation freeze (borrowers)
ALTER TABLE users
  ADD COLUMN IF NOT EXISTS account_status VARCHAR(20) NOT NULL DEFAULT 'active',
  -- active | closed | suspended
  ADD COLUMN IF NOT EXISTS closed_at TIMESTAMPTZ,
  ADD COLUMN IF NOT EXISTS closed_by UUID REFERENCES users(id),
  ADD COLUMN IF NOT EXISTS close_reason TEXT;

CREATE INDEX IF NOT EXISTS idx_users_account_status ON users(account_status)
  WHERE deleted_at IS NULL;

COMMENT ON COLUMN users.account_status IS 'active|suspended|closed — workers can suspend/close during fraud investigation or maintenance';
COMMENT ON COLUMN transactions.pdf_path IS 'Server path or storage key for immutable transaction receipt PDF';
