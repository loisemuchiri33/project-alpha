#!/usr/bin/env bash
# Bootstrap the first superadmin (CEO) account.
# Requires env vars — never commit real credentials.
#
# Usage (from monorepo root, API up, docker compose up):
#   export CEO_PHONE=2547XXXXXXXX
#   export CEO_PASSWORD='long-random-password'
#   export CEO_EMAIL=ceo@example.com   # REQUIRED for staff email OTP login
#   export CEO_FIRST=Zeni CEO_LAST=CEO # optional
#   ./scripts/create_ceo.sh
#
# Production usage:
#   COMPOSE_FILE=deploy/production.compose.yml \
#   COMPOSE_ENV_FILE=/etc/zeni/zeni.env DB_SERVICE=db \
#   API=https://api.example.co.ke ./scripts/create_ceo.sh

set -euo pipefail

API="${API:-http://127.0.0.1:8080}"
COMPOSE_FILE="${COMPOSE_FILE:-docker-compose.yml}"
COMPOSE_ENV_FILE="${COMPOSE_ENV_FILE:-}"
DB_SERVICE="${DB_SERVICE:-postgres}"
CEO_PHONE="${CEO_PHONE:-}"
CEO_PASSWORD="${CEO_PASSWORD:-}"
CEO_EMAIL="${CEO_EMAIL:-}"
CEO_FIRST="${CEO_FIRST:-Zeni}"
CEO_LAST="${CEO_LAST:-CEO}"

if [[ -z "$CEO_PHONE" || -z "$CEO_PASSWORD" || -z "$CEO_EMAIL" ]]; then
  echo "ERROR: set CEO_PHONE, CEO_PASSWORD and CEO_EMAIL." >&2
  echo "Example:" >&2
  echo "  CEO_PHONE=2547XXXXXXXX CEO_PASSWORD=\$(openssl rand -base64 24) $0" >&2
  exit 1
fi

if [[ ${#CEO_PASSWORD} -lt 12 ]]; then
  echo "ERROR: CEO_PASSWORD must be at least 12 characters." >&2
  exit 1
fi
if [[ ! -f "$COMPOSE_FILE" ]]; then
  echo "ERROR: compose file not found: $COMPOSE_FILE" >&2
  exit 1
fi

COMPOSE=(docker compose)
if [[ -n "$COMPOSE_ENV_FILE" ]]; then
  COMPOSE+=(--env-file "$COMPOSE_ENV_FILE")
fi
COMPOSE+=(-f "$COMPOSE_FILE")

BODY=$(python3 - <<'PY' "$CEO_PHONE" "$CEO_PASSWORD" "$CEO_FIRST" "$CEO_LAST" "$CEO_EMAIL"
import json, sys
phone, password, first, last, email = sys.argv[1:6]
payload = {
    "phone": phone,
    "password": password,
    "first_name": first,
    "last_name": last,
}
if email:
    payload["email"] = email
print(json.dumps(payload))
PY
)

echo "1) Registering CEO (or reusing existing phone)..."
curl -sS -X POST "$API/api/v1/auth/register" \
  -H "Content-Type: application/json" \
  -d "$BODY" || true

echo ""
echo "2) Promoting to superadmin..."
"${COMPOSE[@]}" exec -T "$DB_SERVICE" sh -c '
  exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -v ON_ERROR_STOP=1 \
    -v phone="$1" -v email="$2" -v first="$3" -v last="$4"
' _ "$CEO_PHONE" "$CEO_EMAIL" "$CEO_FIRST" "$CEO_LAST" <<'SQL'
UPDATE users
SET role = 'superadmin',
    email = lower(:'email'),
    first_name = :'first',
    last_name = :'last',
    is_active = true
WHERE phone = :'phone';
SQL

echo ""
echo "3) Verify:"
"${COMPOSE[@]}" exec -T "$DB_SERVICE" sh -c \
  'exec psql -U "$POSTGRES_USER" -d "$POSTGRES_DB" -c "SELECT phone, first_name, last_name, role, is_active FROM users WHERE role = '\''superadmin'\'';"'

echo ""
echo "Done. Login to admin with the phone/email and password you supplied (not printed)."
