# Zeni production hardening

Goal: a remote attacker without company credentials should not reach borrower money or staff tools.
Remaining risk is mainly a **malicious or phished worker** who already has a valid staff login + OTP mailbox access.

## Must do before real customers

1. **TLS**
   - Put API behind HTTPS (Caddy/nginx).
   - Workers portal and marketing on HTTPS only.
   - Mobile `API_BASE=https://api.yourdomain.com/api/v1` (no http://).

2. **Run API in release**
   ```bash
   export GIN_MODE=release
   export JWT_SECRET="$(openssl rand -base64 64)"
   export DB_PASSWORD="$(openssl rand -base64 24)"
   export REDIS_PASSWORD="$(openssl rand -base64 24)"
   export DB_SSLMODE=require
   export MPESA_CALLBACK_SECRET="$(openssl rand -base64 24)"
   export SMTP_HOST=smtp.gmail.com
   export SMTP_PORT=587
   export SMTP_USER=...
   export SMTP_PASSWORD=...   # app password, no spaces
   export CORS_ORIGINS=https://admin.yourdomain.com
   ```
   Do **not** set `ALLOW_INSECURE_HTTP=true` in production.

3. **Network**
   - Public ports: 443 only (and SSH locked down).
   - Postgres/Redis **not** published to 0.0.0.0 — Docker bind `127.0.0.1` only or private VPC.

4. **Secrets hygiene**
   - Never commit `.env`.
   - Rotate any secret that appeared in chat, screenshots, or git history.
   - Separate secrets for staging vs production.

5. **Staff accounts**
   - Only CEO creates workers.
   - Each worker has unique email for OTP.
   - Deactivate leavers immediately (revokes sessions).

6. **M-Pesa**
   - Callback URL HTTPS only.
   - `X-Callback-Secret` required and verified with constant-time compare.
   - Monitor failed callback auth.

## What the code now enforces in `GIN_MODE=release`

| Control | Behavior |
|--------|----------|
| JWT secret | Reject weak/short secrets |
| DB password | Reject known defaults / short passwords |
| DB SSL | `disable` / `allow` rejected |
| Redis | Password required; process exits if Redis down |
| SMTP | Required (staff OTP) |
| M-Pesa callback secret | Required when going live |
| HTTP | `RequireHTTPS` — cleartext rejected unless emergency flag |
| CORS | No localhost origins; only product domains + `CORS_ORIGINS` |
| OTP codes | Never logged in release |
| Ledger download | Admin/CEO only |
| Worker activity PDF | CEO only |

## Residual risk (honest)

Even after this, **someone inside the company** who:

- has a staff password, and  
- can read the staff OTP email, and  
- is allowed that role  

can still act as that worker. Mitigate with: least privilege roles, CEO audit PDF, fast deactivation, device hygiene, and optional future hardware 2FA.

External anonymous attackers should not pass TLS + secrets + lockout + OTP + role gates.
