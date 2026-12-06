-- +goose Up
-- +goose StatementBegin
--
-- 005 — Extreme security
-- Audit immutability, server-side refresh tokens, anomaly indexes.
--

-- 1) Audit logs: append-only (no UPDATE / DELETE by app roles)
CREATE OR REPLACE FUNCTION audit_logs_deny_mutation()
RETURNS trigger AS $$
BEGIN
  RAISE EXCEPTION 'audit_logs is append-only: % not allowed', TG_OP;
END;
$$ LANGUAGE plpgsql;

DROP TRIGGER IF EXISTS trg_audit_logs_no_update ON audit_logs;
CREATE TRIGGER trg_audit_logs_no_update
  BEFORE UPDATE ON audit_logs
  FOR EACH ROW EXECUTE PROCEDURE audit_logs_deny_mutation();

DROP TRIGGER IF EXISTS trg_audit_logs_no_delete ON audit_logs;
CREATE TRIGGER trg_audit_logs_no_delete
  BEFORE DELETE ON audit_logs
  FOR EACH ROW EXECUTE PROCEDURE audit_logs_deny_mutation();

-- 2) Server-side refresh tokens (rotation + reuse detection)
CREATE TABLE IF NOT EXISTS refresh_tokens (
    id              UUID PRIMARY KEY DEFAULT uuid_generate_v4(),
    user_id         UUID NOT NULL REFERENCES users(id),
    token_hash      VARCHAR(64) NOT NULL UNIQUE,  -- SHA-256 hex of refresh JWT
    family_id       UUID NOT NULL,                -- rotation family
    expires_at      TIMESTAMPTZ NOT NULL,
    revoked_at      TIMESTAMPTZ,
    replaced_by     UUID REFERENCES refresh_tokens(id),
    user_agent      TEXT,
    ip_address      INET,
    created_at      TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_refresh_tokens_user
  ON refresh_tokens(user_id) WHERE revoked_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_family
  ON refresh_tokens(family_id);
CREATE INDEX IF NOT EXISTS idx_refresh_tokens_expires
  ON refresh_tokens(expires_at) WHERE revoked_at IS NULL;

-- 3) IP blocklist for severe abuse (credential stuffing)
CREATE TABLE IF NOT EXISTS ip_blocklist (
    ip_address   INET PRIMARY KEY,
    reason       VARCHAR(100) NOT NULL DEFAULT 'abuse',
    hits         INTEGER NOT NULL DEFAULT 1,
    blocked_until TIMESTAMPTZ NOT NULL,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_ip_blocklist_until
  ON ip_blocklist(blocked_until);

-- 4) Extra audit indexes for intrusion timelines
CREATE INDEX IF NOT EXISTS idx_audit_details_gin
  ON audit_logs USING GIN (details);

-- +goose StatementEnd
