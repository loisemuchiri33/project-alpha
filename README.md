# ZENI — Smart Loans. Secure Future.

Production-oriented digital lending platform for Kenya (Tala-class architecture).
Designed for high concurrency, CBK-aligned security controls, and M-Pesa payment rails.

> The root Docker Compose stack is development-only (PostgreSQL, Redis, and MinIO).
> **Never** expose it or use its default passwords on a public host; use the Ubuntu VPS installer below for production.

## Ubuntu VPS installer

The production installer deploys the API, PostgreSQL, Redis, Flutter admin portal,
and marketing website behind Caddy-managed HTTPS. It writes generated secrets and
operator-provided settings to `/etc/zeni/zeni.env` (root-only), keeps database and
Redis ports private, enables UFW for the selected SSH port plus HTTP/HTTPS, and
creates an encrypted PostgreSQL connection.

1. Point the site, `www`, `admin`, and `api` DNS records to the VPS IPv4 address.
   Ensure inbound ports 80 and 443 are reachable.
2. Copy/clone this repository onto an Ubuntu VPS.
3. From the project root, run:

   ```bash
   sudo bash scripts/install_ubuntu.sh
   ```

The installer asks for the domains, SSH port, SMTP settings, and optional M-Pesa,
SMS, storage, and security-alert settings. SMTP is required for staff OTP in
release mode. Review `/etc/zeni/zeni.env` securely when changing settings; never
copy it into the repository or share it. The installer does not create the
initial CEO account. Once DNS/HTTPS is healthy, bootstrap it using the production
compose configuration:

```bash
COMPOSE_FILE=deploy/production.compose.yml \
COMPOSE_ENV_FILE=/etc/zeni/zeni.env DB_SERVICE=db \
API=https://api.example.co.ke ./scripts/create_ceo.sh
```

The script prompts for the initial CEO phone, email, name, and password. Replace
`api.example.co.ke` with the API domain entered during installation.
For mobile release builds, use that API URL as `API_BASE_URL`, for example:
`flutter build apk --release --dart-define=API_BASE_URL=https://api.example.co.ke/api/v1`.
Production services can be managed with:

```bash
sudo docker compose --env-file /etc/zeni/zeni.env -f deploy/production.compose.yml ps
sudo docker compose --env-file /etc/zeni/zeni.env -f deploy/production.compose.yml logs -f
sudo docker compose --env-file /etc/zeni/zeni.env -f deploy/production.compose.yml pull
sudo docker compose --env-file /etc/zeni/zeni.env -f deploy/production.compose.yml up -d --build
```

The final command rebuilds project images from the checkout; `pull` alone only
updates the PostgreSQL/Redis base images. Back up the PostgreSQL volume and
`/etc/zeni/zeni.env` separately and securely.

## Stack

| Layer | Technology |
|-------|------------|
| Mobile | Flutter (Android / iOS) |
| Admin | Flutter Web |
| API | Go 1.22 + Gin |
| DB | PostgreSQL 16 |
| Cache | Redis 7 |
| Objects | MinIO |
| Payments | Safaricom M-Pesa Daraja (STK / callbacks) |
| Infra | Docker Compose, Nginx, Kubernetes manifests, Prometheus, GitHub Actions |

## Quick start

```bash
# 1. Infrastructure (ports bound to 127.0.0.1 only)
docker compose up -d

# 2. Backend
cd backend
cp .env.example .env
# REQUIRED before any real traffic:
#   openssl rand -hex 32   → JWT_SECRET, MPESA_CALLBACK_SECRET
#   32-byte ASCII key      → ENCRYPTION_KEY (when wired)
# Set GIN_MODE=release for production (fails closed on weak JWT).
go mod tidy
go run ./cmd/api/

# Optional worker
go run ./cmd/worker/

# 3. Mobile
cd mobile/zeni_app
flutter pub get
flutter run

# 4. Admin web
cd admin/zeni_admin
flutter pub get
flutter run -d chrome --dart-define=API_BASE=http://localhost:8080/api/v1
```

Health: `GET http://localhost:8080/health`

## Bootstrap first CEO (superadmin)

```bash
export CEO_PHONE=2547XXXXXXXX
export CEO_PASSWORD="$(openssl rand -base64 24)"
export CEO_EMAIL=ceo@yourdomain.example   # required for staff OTP login
./scripts/create_ceo.sh
# Login to admin with those values — script does not print the password.
```

## Repository layout

```
zeni/
  backend/           # Go API + worker
  admin/zeni_admin/  # Flutter web ops desk
  mobile/zeni_app/   # Flutter borrower app
  infrastructure/    # k8s, nginx, prometheus
  scripts/           # ops helpers (no hardcoded secrets)
  docs/              # security notes + architecture
  docker-compose.yml # local deps only (loopback binds)
```

## Product notes

Loan ladder (KES):

5,000 → 10,000 → 15,000 → 20,000 → 25,000 → 30,000 → 35,000

Phone numbers normalize to `254XXXXXXXXX`.

## Security highlights

- Argon2id passwords, AES-256-GCM field encryption helper
- JWT access/refresh; release mode rejects weak/missing `JWT_SECRET`
- Admin routes behind `Auth` + `AdminRequired` RBAC
- Payment intents bind STK to loans; M-Pesa callback requires header secret in release
- Rate limits + security headers + CORS allowlist
- Staff/activity audit tables (migration `003_staff_and_activity`)
- See `docs/SECURITY.md`, `docs/SECURITY_FIXES.md`, `docs/SECURITY_ASSESSMENT_2026-08-13.md`

## Local infrastructure defaults (dev only)

Compose falls back to **dev-only** passwords if env vars are unset. Override via environment
or a gitignored `.env` next to `docker-compose.yml`:

| Service | Env vars | Notes |
|---------|----------|--------|
| Postgres | `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | Bound `127.0.0.1:5432` |
| Redis | `REDIS_PASSWORD` | Bound `127.0.0.1:6379` |
| MinIO | `MINIO_ROOT_USER`, `MINIO_ROOT_PASSWORD` | Bound `127.0.0.1:9000/9001` |

**Do not use compose defaults outside a private laptop.** K8s `infrastructure/k8s/secrets.yaml` is a placeholder template only.

## Makefile

```bash
make up          # docker compose up -d
make down
make api         # run API
make worker
make test        # go test ./...
```
