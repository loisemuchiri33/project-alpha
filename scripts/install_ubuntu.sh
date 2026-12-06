#!/usr/bin/env bash
set -Eeuo pipefail
umask 077

PROJECT_ROOT="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
COMPOSE_FILE="$PROJECT_ROOT/deploy/production.compose.yml"
ZENI_ENV_FILE="/etc/zeni/zeni.env"
POSTGRES_TLS_DIR="/etc/zeni/postgres-tls"

fail() {
  printf 'ERROR: %s\n' "$*" >&2
  exit 1
}

prompt() {
  local name="$1" label="$2" default="${3-}" value
  if [[ -n "$default" ]]; then
    read -r -p "$label [$default]: " value
    value="${value:-$default}"
  else
    read -r -p "$label: " value
  fi
  printf -v "$name" '%s' "$value"
}

prompt_secret() {
  local name="$1" label="$2" value
  read -r -s -p "$label: " value
  printf '\n'
  printf -v "$name" '%s' "$value"
}

confirm() {
  local answer
  read -r -p "$1 [y/N]: " answer
  [[ "$answer" =~ ^[Yy]$ ]]
}

dotenv_quote() {
  local value="$1"
  value="${value//\\/\\\\}"
  value="${value//\'/\\\'}"
  printf "'%s'" "$value"
}

write_env() {
  local key="$1" value="$2"
  printf '%s=' "$key" >> "$ZENI_ENV_FILE"
  dotenv_quote "$value" >> "$ZENI_ENV_FILE"
  printf '\n' >> "$ZENI_ENV_FILE"
}

valid_domain() {
  [[ "$1" =~ ^[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)+$ ]]
}

valid_identifier() {
  [[ "$1" =~ ^[A-Za-z_][A-Za-z0-9_]*$ ]]
}

[[ "$EUID" -eq 0 ]] || fail "Run as root, for example: sudo bash scripts/install_ubuntu.sh"
[[ -f "$COMPOSE_FILE" && -f "$PROJECT_ROOT/backend/Dockerfile" ]] || fail "Run this script from a ZENI project checkout."
[[ ! -e "$ZENI_ENV_FILE" ]] || fail "$ZENI_ENV_FILE already exists; refusing to overwrite the existing production configuration."
[[ -r /etc/os-release ]] || fail "Cannot identify this operating system."
# shellcheck disable=SC1091
source /etc/os-release
[[ "${ID:-}" == "ubuntu" ]] || fail "This installer supports Ubuntu only (detected: ${ID:-unknown})."

printf '\nZENI Ubuntu VPS installer\n'
printf 'Project source: %s\n\n' "$PROJECT_ROOT"
printf 'Before continuing, point the site, admin, API and www DNS records at this VPS.\n'
printf 'Ports 80 and 443 must be reachable from the public internet for automatic HTTPS.\n\n'
confirm "Continue with production installation?" || exit 0

prompt SITE_DOMAIN "Marketing site domain (for example example.co.ke)"
valid_domain "$SITE_DOMAIN" || fail "Enter a domain only, without scheme, port, path, or wildcard."
prompt ADMIN_DOMAIN "Admin portal domain" "admin.$SITE_DOMAIN"
prompt API_DOMAIN "API domain" "api.$SITE_DOMAIN"
valid_domain "$ADMIN_DOMAIN" && valid_domain "$API_DOMAIN" || fail "Admin and API hostnames must be valid domains."
[[ "$SITE_DOMAIN" != "$ADMIN_DOMAIN" && "$SITE_DOMAIN" != "$API_DOMAIN" && "$ADMIN_DOMAIN" != "$API_DOMAIN" ]] || fail "Site, admin, and API domains must be different hostnames."

prompt SSH_PORT "SSH port to preserve in the firewall" "22"
[[ "$SSH_PORT" =~ ^[0-9]{1,5}$ ]] && (( SSH_PORT >= 1 && SSH_PORT <= 65535 )) || fail "SSH port must be between 1 and 65535."

prompt DB_USER "PostgreSQL application username" "zeni_app"
prompt DB_NAME "PostgreSQL database name" "zeni"
valid_identifier "$DB_USER" && valid_identifier "$DB_NAME" || fail "Database user/name may contain only letters, digits and underscores and must start with a letter or underscore."

prompt SMTP_HOST "SMTP host (required for staff OTP)"
[[ -n "$SMTP_HOST" ]] || fail "SMTP host is required in production."
prompt SMTP_PORT "SMTP port" "587"
[[ "$SMTP_PORT" =~ ^[0-9]{1,5}$ ]] && (( SMTP_PORT >= 1 && SMTP_PORT <= 65535 )) || fail "SMTP port must be between 1 and 65535."
prompt SMTP_USER "SMTP username"
[[ -n "$SMTP_USER" ]] || fail "SMTP username is required."
prompt_secret SMTP_PASSWORD "SMTP password/app password"
[[ -n "$SMTP_PASSWORD" ]] || fail "SMTP password is required."
prompt SMTP_FROM "SMTP from address" "$SMTP_USER"

if confirm "Configure M-Pesa Daraja credentials now?"; then
  prompt MPESA_ENV "M-Pesa environment (sandbox or live)" "sandbox"
  [[ "$MPESA_ENV" == "sandbox" || "$MPESA_ENV" == "live" ]] || fail "Choose sandbox or live."
  prompt MPESA_CONSUMER_KEY "M-Pesa consumer key"
  prompt_secret MPESA_CONSUMER_SECRET "M-Pesa consumer secret"
  prompt_secret MPESA_PASSKEY "M-Pesa passkey"
  [[ -n "$MPESA_CONSUMER_KEY" && -n "$MPESA_CONSUMER_SECRET" && -n "$MPESA_PASSKEY" ]] || fail "All three M-Pesa credentials are required when enabling Daraja."
  prompt MPESA_SHORTCODE "M-Pesa shortcode" "174379"
  prompt MPESA_INITIATOR_NAME "M-Pesa initiator name" "testapi"
  prompt MPESA_CERT_PATH "Optional path to M-Pesa certificate PEM (leave blank if unused)" ""
  if [[ -n "$MPESA_CERT_PATH" ]]; then
    [[ -f "$MPESA_CERT_PATH" && -r "$MPESA_CERT_PATH" ]] || fail "M-Pesa certificate file does not exist or is unreadable."
    MPESA_CERTIFICATE="$(< "$MPESA_CERT_PATH")"
  else
    MPESA_CERTIFICATE=""
  fi
  if [[ "$MPESA_ENV" == "live" ]]; then
    MPESA_BASE_URL="https://api.safaricom.co.ke"
  else
    MPESA_BASE_URL="https://sandbox.safaricom.co.ke"
  fi
else
  MPESA_ENV="sandbox"
  MPESA_CONSUMER_KEY=""
  MPESA_CONSUMER_SECRET=""
  MPESA_PASSKEY=""
  MPESA_SHORTCODE="174379"
  MPESA_INITIATOR_NAME="testapi"
  MPESA_CERTIFICATE=""
  MPESA_BASE_URL="https://sandbox.safaricom.co.ke"
fi

if confirm "Configure SMS provider credentials now?"; then
  prompt SMS_PROVIDER "SMS provider" "africastalking"
  prompt SMS_USERNAME "SMS account username"
  prompt_secret SMS_API_KEY "SMS API key"
  prompt SMS_SENDER_ID "SMS sender ID" "ZENI"
  prompt SMS_BASE_URL "SMS API base URL" "https://api.africastalking.com"
else
  SMS_PROVIDER="africastalking"
  SMS_USERNAME=""
  SMS_API_KEY=""
  SMS_SENDER_ID="ZENI"
  SMS_BASE_URL="https://api.africastalking.com"
fi

if confirm "Configure external object storage (optional)?"; then
  prompt STORAGE_ENDPOINT "Storage endpoint (host:port)"
  prompt STORAGE_ACCESS_KEY "Storage access key"
  prompt_secret STORAGE_SECRET_KEY "Storage secret key"
  prompt STORAGE_BUCKET "Storage bucket" "zeni-documents"
  if confirm "Use TLS for the storage endpoint?"; then STORAGE_USE_SSL="true"; else STORAGE_USE_SSL="false"; fi
else
  STORAGE_ENDPOINT="localhost:9000"
  STORAGE_ACCESS_KEY=""
  STORAGE_SECRET_KEY=""
  STORAGE_BUCKET="zeni-documents"
  STORAGE_USE_SSL="false"
fi

prompt CEO_ALERT_EMAIL "Optional security alert email" ""
prompt CEO_ALERT_PHONE "Optional security alert phone (254...)" ""
prompt CORS_ORIGINS "Additional browser origins, comma-separated (optional)" "https://$ADMIN_DOMAIN"

printf '\nConfiguration is ready. Secrets will be written with root-only permissions to %s.\n' "$ZENI_ENV_FILE"
confirm "Install Docker, configure UFW, and start ZENI?" || exit 0

export DEBIAN_FRONTEND=noninteractive
apt-get update
apt-get install -y ca-certificates curl gnupg openssl ufw unattended-upgrades

if ! command -v docker >/dev/null 2>&1 || ! docker compose version >/dev/null 2>&1; then
  install -m 0755 -d /etc/apt/keyrings
  curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
  chmod a+r /etc/apt/keyrings/docker.asc
  printf 'deb [arch=%s signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu %s stable\n' \
    "$(dpkg --print-architecture)" "$VERSION_CODENAME" > /etc/apt/sources.list.d/docker.list
  apt-get update
  apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
fi
systemctl enable --now docker
systemctl enable --now apt-daily-upgrade.timer

install -d -m 0700 /etc/zeni "$POSTGRES_TLS_DIR"
chmod 0755 "$POSTGRES_TLS_DIR"
openssl req -x509 -newkey rsa:3072 -nodes -days 3650 \
  -subj "/CN=zeni-postgres" \
  -keyout "$POSTGRES_TLS_DIR/server.key.new" \
  -out "$POSTGRES_TLS_DIR/server.crt.new" >/dev/null 2>&1
POSTGRES_UID="$(docker run --rm postgres:16-alpine id -u postgres)"
[[ "$POSTGRES_UID" =~ ^[0-9]+$ ]] || fail "Could not determine the PostgreSQL container user ID."
chown "$POSTGRES_UID:$POSTGRES_UID" "$POSTGRES_TLS_DIR/server.key.new" "$POSTGRES_TLS_DIR/server.crt.new"
mv "$POSTGRES_TLS_DIR/server.key.new" "$POSTGRES_TLS_DIR/server.key"
mv "$POSTGRES_TLS_DIR/server.crt.new" "$POSTGRES_TLS_DIR/server.crt"
chmod 0600 "$POSTGRES_TLS_DIR/server.key"
chmod 0644 "$POSTGRES_TLS_DIR/server.crt"

: > "$ZENI_ENV_FILE"
write_env SITE_DOMAIN "$SITE_DOMAIN"
write_env ADMIN_DOMAIN "$ADMIN_DOMAIN"
write_env API_DOMAIN "$API_DOMAIN"
write_env ZENI_ENV_FILE "$ZENI_ENV_FILE"
write_env POSTGRES_TLS_DIR "$POSTGRES_TLS_DIR"
write_env GIN_MODE "release"
write_env SERVER_PORT "8080"
write_env SERVER_TIMEOUT "30"
write_env SERVER_READ_TIMEOUT "10"
write_env SERVER_WRITE_TIMEOUT "30"
write_env DB_HOST "db"
write_env DB_PORT "5432"
write_env DB_NAME "$DB_NAME"
write_env DB_USER "$DB_USER"
write_env DB_PASSWORD "$(openssl rand -hex 32)"
write_env DB_SSLMODE "require"
write_env DB_MAX_OPEN_CONNS "25"
write_env DB_MAX_IDLE_CONNS "5"
write_env DB_CONN_MAX_LIFETIME "30"
write_env DB_MIGRATIONS_PATH "migrations"
write_env REDIS_HOST "redis"
write_env REDIS_PORT "6379"
write_env REDIS_PASSWORD "$(openssl rand -hex 32)"
write_env REDIS_DB "0"
write_env REDIS_POOL_SIZE "20"
write_env REDIS_MIN_IDLE "5"
write_env JWT_SECRET "$(openssl rand -hex 64)"
write_env JWT_ACCESS_TTL "900"
write_env JWT_REFRESH_TTL "604800"
write_env JWT_ISSUER "zeni-lending"
write_env MPESA_CALLBACK_SECRET "$(openssl rand -hex 32)"
write_env MPESA_CONSUMER_KEY "$MPESA_CONSUMER_KEY"
write_env MPESA_CONSUMER_SECRET "$MPESA_CONSUMER_SECRET"
write_env MPESA_PASSKEY "$MPESA_PASSKEY"
write_env MPESA_SHORTCODE "$MPESA_SHORTCODE"
write_env MPESA_INITIATOR_NAME "$MPESA_INITIATOR_NAME"
write_env MPESA_CERTIFICATE "$MPESA_CERTIFICATE"
write_env MPESA_BASE_URL "$MPESA_BASE_URL"
write_env MPESA_CALLBACK_URL "https://$API_DOMAIN/api/v1/payments/callback"
write_env MPESA_TIMEOUT_URL "https://$API_DOMAIN/api/v1/payments/timeout"
write_env MPESA_RESULT_URL "https://$API_DOMAIN/api/v1/payments/result"
write_env SMTP_HOST "$SMTP_HOST"
write_env SMTP_PORT "$SMTP_PORT"
write_env SMTP_USER "$SMTP_USER"
write_env SMTP_PASSWORD "$SMTP_PASSWORD"
write_env SMTP_FROM "$SMTP_FROM"
write_env SMS_PROVIDER "$SMS_PROVIDER"
write_env SMS_USERNAME "$SMS_USERNAME"
write_env SMS_API_KEY "$SMS_API_KEY"
write_env SMS_SENDER_ID "$SMS_SENDER_ID"
write_env SMS_BASE_URL "$SMS_BASE_URL"
write_env STORAGE_ENDPOINT "$STORAGE_ENDPOINT"
write_env STORAGE_ACCESS_KEY "$STORAGE_ACCESS_KEY"
write_env STORAGE_SECRET_KEY "$STORAGE_SECRET_KEY"
write_env STORAGE_BUCKET "$STORAGE_BUCKET"
write_env STORAGE_USE_SSL "$STORAGE_USE_SSL"
write_env CEO_ALERT_EMAIL "$CEO_ALERT_EMAIL"
write_env CEO_ALERT_PHONE "$CEO_ALERT_PHONE"
write_env CORS_ORIGINS "$CORS_ORIGINS"
write_env ALLOW_INSECURE_HTTP "false"
chmod 0600 "$ZENI_ENV_FILE"

ufw allow "$SSH_PORT/tcp"
ufw allow 80/tcp
ufw allow 443/tcp
ufw default deny incoming
ufw default allow outgoing
ufw --force enable

cd "$PROJECT_ROOT"
docker compose --env-file "$ZENI_ENV_FILE" -f "$COMPOSE_FILE" config --quiet
docker compose --env-file "$ZENI_ENV_FILE" -f "$COMPOSE_FILE" up -d --build

printf '\nWaiting for API, website, admin, and HTTPS health checks'
for attempt in $(seq 1 60); do
  if docker compose --env-file "$ZENI_ENV_FILE" -f "$COMPOSE_FILE" ps --status running --services | grep -qx api \
    && docker compose --env-file "$ZENI_ENV_FILE" -f "$COMPOSE_FILE" exec -T api wget -qO- http://127.0.0.1:8080/health >/dev/null 2>&1 \
    && curl -fsS --max-time 10 "https://$API_DOMAIN/health" >/dev/null 2>&1 \
    && curl -fsS --max-time 10 "https://$ADMIN_DOMAIN/" >/dev/null 2>&1 \
    && curl -fsS --max-time 10 "https://$SITE_DOMAIN/" >/dev/null 2>&1; then
    printf ' ready\n'
    break
  fi
  if [[ "$attempt" -eq 60 ]]; then
    printf '\n'
    docker compose --env-file "$ZENI_ENV_FILE" -f "$COMPOSE_FILE" logs --tail=100 api db redis web >&2
    fail "Services did not become healthy. Review the logs above."
  fi
  printf '.'
  sleep 5
done

printf '\nInstallation complete.\n'
printf 'Website: https://%s\nAdmin:   https://%s\nAPI:     https://%s/health\n' "$SITE_DOMAIN" "$ADMIN_DOMAIN" "$API_DOMAIN"
printf 'Mobile API base URL: https://%s/api/v1\n' "$API_DOMAIN"
printf 'Secrets/config: %s (root-readable only)\n' "$ZENI_ENV_FILE"
printf 'Compose file: %s\n' "$COMPOSE_FILE"
printf '\nCreate the first CEO account using the project bootstrap procedure after verifying the DNS/TLS endpoints.\n'
