# Database migrations (goose)

Tool: [pressly/goose](https://github.com/pressly/goose)  
Applied automatically on API startup from `DB_MIGRATIONS_PATH` (default `migrations/`).

## Current versions

| # | File | Purpose |
|---|------|---------|
| 001 | `001_initial_schema.up.sql` | Core tables: users, loans, transactions, kyc_documents, audit_logs |
| 002 | `002_roles_and_admin.up.sql` | Staff roles + loan rejection fields |
| 003 | `003_staff_and_activity.up.sql` | Email uniqueness, audit indexes, payment_intents (some overlap with 002) |
| 004 | `004_security_and_schema_hardening.up.sql` | Production hardening — indexes, revoked_tokens |
| 005 | `005_extreme_security.up.sql` | **Extreme** — audit append-only, refresh_tokens, ip_blocklist |

## Why only a few files?

Early development folded several concerns into 001–003. That left:

- Duplicated `role` / `last_login_at` adds between 002 and 003
- Missing indexes needed for intrusion investigation (IP, action, security subset)
- No durable token denylist (logout was in-memory only)
- Loan status values not documented

**004 is intentionally idempotent** (`IF NOT EXISTS`) so it is safe whether 002/003 fully ran or not.

## Rules going forward

1. **Never edit an already-applied migration** in production. Add `005_...up.sql` instead.
2. Prefer `IF NOT EXISTS` / `ADD COLUMN IF NOT EXISTS` for additive changes.
3. One logical concern per migration (easier roll-forward).
4. Document allowed enum-like values with `COMMENT ON COLUMN`.
5. For destructive changes, write a matching `.down.sql` and test on a staging restore.

## Useful commands

```bash
# Status
goose -dir migrations postgres "$DATABASE_URL" status

# Apply all pending
goose -dir migrations postgres "$DATABASE_URL" up

# Create next migration
goose -dir migrations create describe_change sql
```

## Security desk queries (after 004)

```sql
-- Failed logins last 24h
SELECT * FROM audit_logs
WHERE action = 'login_failed'
  AND created_at > NOW() - INTERVAL '24 hours'
ORDER BY created_at DESC;

-- Everything from a suspicious IP
SELECT * FROM audit_logs
WHERE host(ip_address) = '41.90.x.x'
ORDER BY created_at DESC;

-- Privilege changes + money movement
SELECT * FROM audit_logs
WHERE action IN (
  'create_worker','deactivate_worker',
  'disburse_loan_initiated','approve_loan','password_changed'
)
ORDER BY created_at DESC
LIMIT 200;
```
