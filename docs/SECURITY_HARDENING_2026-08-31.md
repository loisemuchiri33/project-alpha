# Security hardening (2026-08-31)

## Rate limiting
- Global: 120 req/min per IP
- Auth group: 10/min IP; register 5; login 10; OTP send 5; staff OTP verify 8; resend 3
- Protected (borrower): 100/min per IP **and** per user
- STK push: 15/min IP+user; KYC submit: 10/min
- Admin: 90/min IP+user; SMS remind: 20/min
- M-Pesa callback: 60/min IP
- 429 responses include `Retry-After`, `retry_after`, and clear message

## Input validation
- Max JSON body 64 KiB
- `BindJSONStrict`: rejects unknown fields
- Auth register/login: length limits + sanitization
- Loan apply: amount 1000–35000, purpose max 200 chars, unknown fields rejected

## Secrets
- No client-side API keys (admin/mobile use `API_BASE` only)
- Secrets via environment (`.env` / orchestrator secrets)
- Release mode: strong JWT required; `MPESA_CALLBACK_SECRET` required (≥16 chars)
- Weak default JWT secrets blocked by denylist

## Website
- Static marketing site — no API keys, no auth cookies
