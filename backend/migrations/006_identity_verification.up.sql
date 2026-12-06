-- 006: Anti–fake-ID identity stack
-- national_id uniqueness, selfie/liveness artifacts, device binding, IPRS/face-match results

ALTER TABLE users
  ADD COLUMN IF NOT EXISTS national_id VARCHAR(20),
  ADD COLUMN IF NOT EXISTS national_id_hash VARCHAR(64),
  ADD COLUMN IF NOT EXISTS id_document_url TEXT,
  ADD COLUMN IF NOT EXISTS selfie_url TEXT,
  ADD COLUMN IF NOT EXISTS liveness_session_id VARCHAR(100),
  ADD COLUMN IF NOT EXISTS liveness_passed BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS face_match_score DOUBLE PRECISION,
  ADD COLUMN IF NOT EXISTS face_match_passed BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS iprs_checked BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS iprs_matched BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS iprs_response JSONB,
  ADD COLUMN IF NOT EXISTS device_fingerprint VARCHAR(128),
  ADD COLUMN IF NOT EXISTS sim_phone_verified BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS identity_risk_score DOUBLE PRECISION NOT NULL DEFAULT 0,
  ADD COLUMN IF NOT EXISTS identity_flags JSONB NOT NULL DEFAULT '[]'::jsonb;

-- One person = one national ID (when provided)
CREATE UNIQUE INDEX IF NOT EXISTS idx_users_national_id_unique
  ON users (national_id)
  WHERE national_id IS NOT NULL AND national_id <> '' AND deleted_at IS NULL;

CREATE UNIQUE INDEX IF NOT EXISTS idx_users_national_id_hash_unique
  ON users (national_id_hash)
  WHERE national_id_hash IS NOT NULL AND national_id_hash <> '' AND deleted_at IS NULL;

CREATE INDEX IF NOT EXISTS idx_users_device_fp
  ON users (device_fingerprint)
  WHERE device_fingerprint IS NOT NULL AND device_fingerprint <> '';

-- Device ↔ account binding history
CREATE TABLE IF NOT EXISTS device_bindings (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id),
    device_fingerprint VARCHAR(128) NOT NULL,
    platform VARCHAR(30),
    app_version VARCHAR(30),
    first_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    last_seen_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    is_trusted BOOLEAN NOT NULL DEFAULT false,
    risk_flags JSONB NOT NULL DEFAULT '[]'::jsonb,
    UNIQUE (user_id, device_fingerprint)
);

CREATE INDEX IF NOT EXISTS idx_device_bindings_fp ON device_bindings(device_fingerprint);
CREATE INDEX IF NOT EXISTS idx_device_bindings_user ON device_bindings(user_id);

-- Identity verification attempts (liveness, face match, IPRS)
CREATE TABLE IF NOT EXISTS identity_checks (
    id UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id UUID NOT NULL REFERENCES users(id),
    check_type VARCHAR(40) NOT NULL, -- liveness | face_match | iprs | device | staff_review
    provider VARCHAR(40) NOT NULL DEFAULT 'internal',
    status VARCHAR(20) NOT NULL DEFAULT 'pending', -- pending | passed | failed | error
    score DOUBLE PRECISION,
    details JSONB,
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_identity_checks_user ON identity_checks(user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_identity_checks_type ON identity_checks(check_type, status);

-- Enrich KYC documents for ID card + selfie
ALTER TABLE kyc_documents
  ADD COLUMN IF NOT EXISTS is_live_capture BOOLEAN NOT NULL DEFAULT false,
  ADD COLUMN IF NOT EXISTS national_id VARCHAR(20),
  ADD COLUMN IF NOT EXISTS face_match_score DOUBLE PRECISION,
  ADD COLUMN IF NOT EXISTS liveness_score DOUBLE PRECISION;

COMMENT ON COLUMN users.national_id IS 'Kenya national ID number; unique when set';
COMMENT ON COLUMN users.liveness_passed IS 'True only after live selfie (not gallery) passes provider check';
COMMENT ON COLUMN users.iprs_matched IS 'True when IPRS (or equivalent) confirms ID+name';
