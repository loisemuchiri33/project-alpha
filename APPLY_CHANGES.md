# ZENI — how to apply the hardened backend + workers portal

All changes from this session live under `zeni/backend/` and `zeni/admin/zeni_admin/`.

## 1. Copy into your real project

Replace these paths in your repo with the ones from this package:

```
backend/                    ← entire folder (Go API)
admin/zeni_admin/lib/       ← especially login_premium.dart, workers_activity_pages.dart
backend/migrations/         ← includes 004 + 005
backend/.env.example        ← new env vars documented
```

If you only want diffs, the important new/changed files are:

**New**
- `backend/migrations/004_security_and_schema_hardening.up.sql`
- `backend/migrations/005_extreme_security.up.sql`
- `backend/migrations/README.md`
- `backend/internal/database/repositories/revoked_token_repo.go`
- `backend/internal/database/repositories/refresh_token_repo.go`
- `backend/internal/database/repositories/ip_blocklist_repo.go`
- `backend/internal/middleware/lockout.go`
- `backend/internal/middleware/ip_block.go`
- `backend/internal/middleware/admin_audit.go`
- `backend/internal/auth/alerter.go`

**Heavily updated**
- `backend/internal/auth/service.go`
- `backend/internal/auth/login_email.go`
- `backend/internal/handlers/auth_handler.go`
- `backend/internal/handlers/admin_handler.go`
- `backend/internal/middleware/token_deny.go`
- `backend/internal/router/router.go`
- `backend/cmd/api/main.go`
- `backend/internal/config/config.go`
- `backend/internal/database/repositories/audit_repo.go`
- `admin/zeni_admin/lib/login_premium.dart`
- `admin/zeni_admin/lib/workers_activity_pages.dart`

## 2. Configure environment

```bash
cd backend
cp .env.example .env
# edit .env
```

**Required for production (`GIN_MODE=release`):**

```bash
GIN_MODE=release
JWT_SECRET=<random string at least 64 characters>
MPESA_CALLBACK_SECRET=<at least 16 characters>
DB_* and REDIS_* as usual
SMTP_HOST / SMTP_PORT / SMTP_USER / SMTP_PASSWORD / SMTP_FROM   # staff OTP emails
CEO_ALERT_EMAIL=you@company.com    # optional but recommended
CEO_ALERT_PHONE=2547...            # optional SMS alert
```

Generate a strong JWT secret:

```bash
openssl rand -base64 48
```

## 3. Run database migrations

Migrations run automatically when the API starts (goose).  
Or run manually:

```bash
cd backend
export DATABASE_URL="postgres://USER:PASS@HOST:5432/zeni?sslmode=require"
goose -dir migrations postgres "$DATABASE_URL" up
goose -dir migrations postgres "$DATABASE_URL" status
```

You should see versions **001 → 005** applied.

## 4. Start backend

```bash
cd backend
go mod tidy
go run ./cmd/api
```

Or Docker if you already use it.

Confirm logs show:
- PostgreSQL connected
- Redis connected (recommended for lockout/OTP)
- `login lockout enabled`

## 5. Workers web (admin Flutter)

```bash
cd admin/zeni_admin
flutter pub get
flutter run -d chrome --dart-define=API_BASE=https://YOUR_API_HOST/api/v1
```

Login flow:
1. Email + password  
2. **Email OTP screen** (code valid 2 minutes)  
3. Dashboard  

CEO → Activity tab defaults to **security** events.

## 6. Quick security checklist

- [ ] `GIN_MODE=release`
- [ ] `JWT_SECRET` ≥ 64 chars, not a placeholder
- [ ] SMTP works (staff receive OTP email)
- [ ] Redis up (shared lockout across instances)
- [ ] Migrations 004 + 005 applied
- [ ] CEO can open `/admin/activity?security=1`
- [ ] Test logout → old token rejected
- [ ] Test 3 wrong passwords → temporary lock

## 7. If something fails

| Symptom | Fix |
|--------|-----|
| API exits on start | Weak/missing `JWT_SECRET` or `MPESA_CALLBACK_SECRET` in release |
| OTP never arrives | Configure SMTP; in debug without SMTP, code is logged server-side only |
| Migration error on 005 | Need Postgres 12+; triggers need superuser/table owner rights |
| Lockout not shared | Start Redis and set `REDIS_HOST` |
| Login UI skips OTP | Ensure you deployed the new `login_premium.dart` |

