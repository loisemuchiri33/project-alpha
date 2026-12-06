# ZENI Workers Portal (full package)

## Contents
- `lib/main.dart` — Ops shell, Portfolio, Queue, Contacts, Ledger (500+ demo users), Workers, Activity, Health
- `lib/login_premium.dart` — Premium login + OTP flow hooks
- `lib/theme.dart` — Light/dark theme
- `lib/workers_activity_pages.dart` — Activity views
- `assets/zeni_mark_dark.png` / `zeni_mark_light.png` — Theme logos
- `web/` — Flutter web host + icons

## Run (from this folder = zeni_admin)

```bash
cd admin/zeni_admin   # or extract path
flutter pub get
flutter run -d web-server --web-hostname=localhost --web-port=8085 \
  --dart-define=API_BASE=http://localhost:8080/api/v1
```

Open http://localhost:8085

- For offline sample data (ledger ~700 rows, 520 users): **Enter demo mode**
- For real API: start backend on :8080 and log in with staff account

## Notes
- Dark/light logos switch with the theme toggle
- Ledger demo generates 520+ borrowers for testing
- Keep API_BASE pointed at your machine IP when testing from another device
